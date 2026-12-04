//! Standalone Mac app: never discover an installed backend or use the real HOME for Go's
//! implicit config import, workspace, provider logins or databases.
use std::{
    fs,
    path::{Path, PathBuf},
    process::Command,
};

pub const APP_ID: &str = "io.github.linhui0813byte.morphhui.work";
pub const NAME: &str = "MorphHui";
pub const UPDATE_DISABLED: &str =
    "MorphHui uses owner-installed updates, not the upstream updater.";

pub fn bundled_backend(exe: &Path) -> Result<PathBuf, String> {
    use std::os::unix::fs::PermissionsExt;
    let path = exe.with_file_name("morphhui-backend");
    if fs::symlink_metadata(&path).is_ok_and(|m| m.is_file() && m.permissions().mode() & 0o111 != 0)
    {
        Ok(path)
    } else {
        Err(format!(
            "missing or non-executable bundled MorphHui backend: {}",
            path.display()
        ))
    }
}

pub fn prepare_child(command: &mut Command, base: crate::proxy::Env) -> Result<(), String> {
    let root = crate::paths::config_root().ok_or("cannot resolve MorphHui data directory")?;
    let home = root.join("backend-home");
    let cache = crate::paths::cache_root()
        .ok_or("cannot resolve MorphHui cache directory")?
        .join("backend");
    fs::create_dir_all(&home)
        .and_then(|_| fs::create_dir_all(&cache))
        .map_err(|e| format!("create MorphHui backend directories: {e}"))?;
    // Do not inherit state-dir, config, provider credentials or endpoint overrides.
    command
        .env_clear()
        .envs(base.into_iter().filter(|(k, _)| {
            k.to_str().is_some_and(|s| {
                matches!(
                    s,
                    "PATH"
                        | "LANG"
                        | "LC_ALL"
                        | "LC_CTYPE"
                        | "TZ"
                        | "REQUEST_METHOD"
                        | "HTTP_PROXY"
                        | "HTTPS_PROXY"
                        | "ALL_PROXY"
                        | "NO_PROXY"
                        | "http_proxy"
                        | "https_proxy"
                        | "all_proxy"
                        | "no_proxy"
                ) || s == crate::proxy::MARKER_ENV
            })
        }))
        .env("HOME", &home)
        .env("MISTER_MORPH_FILE_STATE_DIR", home.join(".morph"))
        .env("MISTER_MORPH_FILE_CACHE_DIR", cache)
        .current_dir(home);
    if let Some(support) = root.parent() {
        for (agent, name) in [
            ("Caesar", "MORPHHUI_CAESAR_RUNTIME_TOKEN"),
            ("Antony", "MORPHHUI_ANTONY_RUNTIME_TOKEN"),
        ] {
            let path = support.join("agents").join(agent).join("runtime-token");
            if let Some(token) = private_runtime_token(&path)? {
                command.env(name, token);
            }
        }
    }
    Ok(())
}

fn private_runtime_token(path: &Path) -> Result<Option<String>, String> {
    use std::os::unix::fs::PermissionsExt;
    let meta = match fs::symlink_metadata(path) {
        Ok(meta) => meta,
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => return Ok(None),
        Err(error) => return Err(format!("inspect MorphHui runtime token: {error}")),
    };
    if !meta.is_file() || meta.permissions().mode() & 0o077 != 0 {
        return Err("MorphHui runtime token must be a private regular file".into());
    }
    let token = fs::read_to_string(path)
        .map_err(|error| format!("read MorphHui runtime token: {error}"))?;
    let token = token.trim();
    if token.is_empty() {
        return Err("MorphHui runtime token is empty".into());
    }
    Ok(Some(token.to_owned()))
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::os::unix::fs::{PermissionsExt, symlink};
    #[test]
    fn only_regular_bundled_sidecar_is_runnable() {
        let tmp = tempfile::tempdir().unwrap();
        let exe = tmp.path().join(NAME);
        let official = tmp.path().join("morph");
        fs::write(&official, "not a backend").unwrap();
        fs::set_permissions(&official, fs::Permissions::from_mode(0o700)).unwrap();
        assert!(bundled_backend(&exe).is_err());
        let own = tmp.path().join("morphhui-backend");
        symlink(&official, &own).unwrap();
        assert!(bundled_backend(&exe).is_err());
        fs::remove_file(&own).unwrap();
        fs::write(&own, "test").unwrap();
        assert!(bundled_backend(&exe).is_err());
        fs::set_permissions(&own, fs::Permissions::from_mode(0o700)).unwrap();
        assert_eq!(bundled_backend(&exe).unwrap(), own);
    }
}
