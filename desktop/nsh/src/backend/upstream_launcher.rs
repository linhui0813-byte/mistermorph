//! Non-Mac distributions retain their upstream lookup and download policy.
use super::*;
pub(super) fn resolve_launcher(exe: &Path, log: &DesktopLog) -> Result<PathBuf, String> {
    let explicit = std::env::var(BACKEND_BIN_ENV).ok();
    for candidate in backend_candidates(exe, explicit.as_deref()) {
        if same_path(&candidate, exe) || !is_executable(&candidate) {
            continue;
        }
        return Ok(candidate);
    }
    if auto_download_enabled() {
        match download_backend(&backend_version()) {
            Ok(path) if is_executable(&path) => return Ok(path),
            Ok(_) => {}
            Err(err) => log.line(&format!("warning: download mistermorph backend failed: {err}")),
        }
    }
    Err(format!(
        "cannot find runnable mistermorph backend binary; set {BACKEND_BIN_ENV} or place {} next to the desktop app",
        binary_name()
    ))
}

/// Where the backend may be, best first.
pub fn backend_candidates(exe: &Path, explicit: Option<&str>) -> Vec<PathBuf> {
    let mut out: Vec<PathBuf> = Vec::new();
    let mut add = |raw: PathBuf| {
        if raw.as_os_str().is_empty() {
            return;
        }
        let clean = normalize_path(&raw);
        if !out.contains(&clean) {
            out.push(clean);
        }
    };
    if let Some(explicit) = explicit.map(str::trim).filter(|s| !s.is_empty()) {
        add(PathBuf::from(explicit));
    }
    let add_dir = |add: &mut dyn FnMut(PathBuf), dir: &Path| {
        for name in candidate_names() {
            add(dir.join(name));
        }
    };
    if let Ok(app_dir) = std::env::var(APP_DIR_ENV)
        && !app_dir.trim().is_empty()
    {
        let app_dir = PathBuf::from(app_dir.trim());
        add_dir(&mut add, &app_dir.join("usr").join("bin"));
        add_dir(&mut add, &app_dir);
    }
    if let Some(exe_dir) = exe.parent() {
        add_dir(&mut add, exe_dir);
        if search_child_bin(exe_dir) {
            add_dir(&mut add, &exe_dir.join("bin"));
        }
    }
    if let Ok(wd) = std::env::current_dir() {
        add_dir(&mut add, &wd.join("bin"));
    }
    if let Some(path) = look_path(binary_name()) {
        add(path);
    }
    out
}

fn search_child_bin(exe_dir: &Path) -> bool {
    let base = exe_dir.file_name().map(|n| n.to_string_lossy().to_lowercase()).unwrap_or_default();
    !matches!(base.as_str(), "bin" | "macos")
}

pub fn binary_name() -> &'static str {
    if cfg!(windows) { "morph.exe" } else { "morph" }
}

/// `morph`, then the legacy names.
fn candidate_names() -> Vec<String> {
    let ext = if cfg!(windows) { ".exe" } else { "" };
    let mut names = vec![binary_name().to_owned()];
    if !cfg!(target_os = "linux") {
        names.push(format!("mistermorphc{ext}"));
    }
    names.push(format!("mistermorph{ext}"));
    names.push(format!("mistermorph-backend{ext}"));
    names
}

fn look_path(name: &str) -> Option<PathBuf> {
    let paths = std::env::var_os("PATH")?;
    std::env::split_paths(&paths).map(|dir| dir.join(name)).find(|p| is_executable(p))
}

/// Symlinks resolved, also below a part that does not exist yet.
pub(super) fn normalize_path(path: &Path) -> PathBuf {
    if let Ok(resolved) = path.canonicalize() {
        return resolved;
    }
    let mut existing = path.to_path_buf();
    let mut rest = Vec::new();
    while !existing.exists() {
        match (existing.parent(), existing.file_name()) {
            (Some(parent), Some(name)) => {
                rest.push(name.to_owned());
                existing = parent.to_path_buf();
            }
            _ => return path.to_path_buf(),
        }
    }
    let mut out = existing.canonicalize().unwrap_or(existing);
    for part in rest.iter().rev() {
        out.push(part);
    }
    out
}

fn same_path(a: &Path, b: &Path) -> bool {
    normalize_path(a) == normalize_path(b)
}

pub fn is_executable(path: &Path) -> bool {
    let Ok(meta) = std::fs::metadata(path) else {
        return false;
    };
    if !meta.is_file() {
        return false;
    }
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        meta.permissions().mode() & 0o111 != 0
    }
    #[cfg(not(unix))]
    true
}

fn auto_download_enabled() -> bool {
    std::env::var(AUTO_DOWNLOAD_ENV)
        .ok()
        .and_then(|v| crate::config::parse_go_bool(&v))
        .unwrap_or(true)
}

fn backend_version() -> String {
    match std::env::var(BACKEND_VERSION_ENV) {
        Ok(v) if !v.trim().is_empty() => v.trim().to_owned(),
        _ => "latest".to_owned(),
    }
}

#[derive(serde::Deserialize, Default)]
struct ReleaseIndex {
    #[serde(default)]
    latest: String,
}

#[derive(serde::Deserialize, Default)]
struct Release {
    #[serde(default)]
    tag: String,
    #[serde(default)]
    files: Vec<ReleaseFile>,
}

#[derive(serde::Deserialize, Default, Clone, Debug, PartialEq)]
pub struct ReleaseFile {
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub url: String,
}

fn fetch_json<T: serde::de::DeserializeOwned>(url: &str) -> Result<T, String> {
    let agent = crate::http::agent_for(url, Some(Duration::from_secs(60)));
    let mut response = agent.get(url).header("Accept", "application/json").call().map_err(|e| e.to_string())?;
    let status = response.status().as_u16();
    if !(200..300).contains(&status) {
        return Err(format!("http status {status}"));
    }
    let body = response.body_mut().with_config().limit(4 << 20).read_to_vec().map_err(|e| e.to_string())?;
    serde_json::from_slice(&body).map_err(|e| e.to_string())
}

/// A backend from the release server, of the channel the app was built for.
fn download_backend(version: &str) -> Result<PathBuf, String> {
    use crate::update::{BUILD_CHANNEL, DEFAULT_BASE_URL, go_arch, go_os, sanitize_tag};
    let base = format!("{DEFAULT_BASE_URL}/{BUILD_CHANNEL}");
    let mut tag = version.trim().to_owned();
    if tag.is_empty() || tag.eq_ignore_ascii_case("latest") {
        let index: ReleaseIndex = fetch_json(&format!("{base}/releases/index.json"))
            .map_err(|e| format!("fetch {BUILD_CHANNEL} release index: {e}"))?;
        if index.latest.trim().is_empty() {
            return Err(format!("{BUILD_CHANNEL} release index has no stable release"));
        }
        tag = index.latest;
    } else if !tag.starts_with('v') {
        tag = format!("v{tag}");
    }
    let release: Release = fetch_json(&format!("{base}/releases/{}/release.json", url_escape(&tag)))
        .map_err(|e| format!("fetch {BUILD_CHANNEL} release {tag}: {e}"))?;
    let (goos, goarch) = (go_os(), go_arch());
    let asset = pick_release_asset(&release.files, &goos, &goarch)?;
    let cache = crate::paths::backend_cache_dir().ok_or("resolve cache dir: no cache directory")?;
    let tag = if release.tag.trim().is_empty() { "latest".to_owned() } else { release.tag.trim().to_owned() };
    let mut name = format!("morph-{}-{goos}-{goarch}", sanitize_tag(&tag));
    if cfg!(windows) {
        name.push_str(".exe");
    }
    let dst = cache.join(BUILD_CHANNEL).join(name);
    std::fs::create_dir_all(dst.parent().unwrap()).map_err(|e| format!("create cache dir: {e}"))?;
    if is_executable(&dst) {
        return Ok(dst);
    }
    let archive = dst.parent().unwrap().join(&asset.name);
    crate::update::download_file(&archive, &asset.url, &[]).map_err(|e| format!("download asset {}: {e}", asset.name))?;
    extract_binary(&archive, &dst, binary_name())?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let _ = std::fs::set_permissions(&dst, std::fs::Permissions::from_mode(0o755));
    }
    Ok(dst)
}

fn url_escape(segment: &str) -> String {
    url::form_urlencoded::byte_serialize(segment.as_bytes()).collect::<String>().replace('+', "%20")
}

pub fn pick_release_asset(assets: &[ReleaseFile], goos: &str, goarch: &str) -> Result<ReleaseFile, String> {
    let suffix = format!("_{goos}_{goarch}");
    assets
        .iter()
        .find(|a| {
            let name = a.name.trim();
            !name.is_empty()
                && !a.url.trim().is_empty()
                && name.contains(&suffix)
                && !name.to_lowercase().contains("checksum")
                && (name.ends_with(".tar.gz") || name.ends_with(".zip"))
        })
        .cloned()
        .ok_or_else(|| format!("no release asset found for {goos}/{goarch}"))
}

pub(super) fn extract_binary(archive: &Path, dst: &Path, binary: &str) -> Result<(), String> {
    let lower = archive.to_string_lossy().to_lowercase();
    let file = std::fs::File::open(archive).map_err(|e| e.to_string())?;
    if lower.ends_with(".zip") {
        let mut zip = zip::ZipArchive::new(file).map_err(|e| e.to_string())?;
        for i in 0..zip.len() {
            let mut entry = zip.by_index(i).map_err(|e| e.to_string())?;
            if entry.is_file() && Path::new(entry.name()).file_name().is_some_and(|n| n == binary) {
                return write_extracted(dst, &mut entry);
            }
        }
        return Err(format!("binary {binary} not found in zip"));
    }
    if lower.ends_with(".tar.gz") {
        let mut tar = tar::Archive::new(flate2::read::GzDecoder::new(file));
        for entry in tar.entries().map_err(|e| e.to_string())? {
            let mut entry = entry.map_err(|e| e.to_string())?;
            let is_file = entry.header().entry_type().is_file();
            let matches = entry.path().ok().and_then(|p| p.file_name().map(|n| n == binary)).unwrap_or(false);
            if is_file && matches {
                return write_extracted(dst, &mut entry);
            }
        }
        return Err(format!("binary {binary} not found in tar.gz"));
    }
    Err(format!("unsupported archive format: {}", archive.display()))
}

fn write_extracted(dst: &Path, reader: &mut dyn Read) -> Result<(), String> {
    let mut tmp = dst.as_os_str().to_owned();
    tmp.push(".tmp");
    let tmp = PathBuf::from(tmp);
    let result = (|| {
        let mut file = std::fs::File::create(&tmp).map_err(|e| e.to_string())?;
        std::io::copy(reader, &mut file).map_err(|e| e.to_string())?;
        drop(file);
        std::fs::rename(&tmp, dst).map_err(|e| e.to_string())
    })();
    if result.is_err() {
        let _ = std::fs::remove_file(&tmp);
    }
    result
}
