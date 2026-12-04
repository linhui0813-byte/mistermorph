//! The backend the app talks to: the bundled `morph` binary running `console serve` on a random
//! loopback port, as the Wails app did.
use std::{
    io::Read,
    net::TcpListener,
    path::PathBuf,
    process::{Child, Command, Stdio},
    sync::{Arc, mpsc},
    time::{Duration, Instant},
};

use crate::desktop_log::DesktopLog;

#[cfg(not(target_os = "macos"))]
use std::path::Path;

#[cfg(not(target_os = "macos"))]
pub const BACKEND_BIN_ENV: &str = "MISTERMORPH_DESKTOP_BACKEND_BIN";
#[cfg(not(target_os = "macos"))]
pub const AUTO_DOWNLOAD_ENV: &str = "MISTERMORPH_DESKTOP_BACKEND_AUTO_DOWNLOAD";
#[cfg(not(target_os = "macos"))]
pub const BACKEND_VERSION_ENV: &str = "MISTERMORPH_DESKTOP_BACKEND_VERSION";
#[cfg(not(target_os = "macos"))]
const APP_DIR_ENV: &str = "APPDIR";

pub const DEFAULT_BASE_PATH: &str = "/";
const STARTUP_TIMEOUT: Duration = Duration::from_secs(25);
const HEALTH_INTERVAL: Duration = Duration::from_millis(350);

#[derive(Debug, Clone)]
pub struct BackendConfig {
    /// Forwarded as `--config` to `console serve`.
    pub config_path: Option<PathBuf>,
    pub base_path: String,
    pub startup_timeout: Duration,
    pub health_interval: Duration,
    /// The backend's environment, built once at launch from the inherited snapshot
    /// (`proxy::Launch::backend_env`); none while the saved network proxy blocks the start.
    pub env: Option<crate::proxy::Env>,
}

impl BackendConfig {
    pub fn new(config_path: Option<PathBuf>) -> BackendConfig {
        BackendConfig {
            config_path,
            base_path: DEFAULT_BASE_PATH.to_owned(),
            startup_timeout: STARTUP_TIMEOUT,
            health_interval: HEALTH_INTERVAL,
            env: Some(std::env::vars_os().collect()),
        }
    }

    /// The environment every backend of this run gets; none refuses to start one.
    pub fn with_env(mut self, env: Option<crate::proxy::Env>) -> BackendConfig {
        self.env = env;
        self
    }
}

/// Why a start is refused while the saved network proxy could not be loaded.
pub const BLOCKED: &str = "the saved network proxy could not be loaded: the backend is not started";

/// A running backend.
pub struct Backend {
    child: Child,
    /// `127.0.0.1:<port>`.
    pub addr: String,
}

impl Backend {
    /// Finds the binary, starts `console serve` and waits until `/health` answers.
    pub fn start(cfg: &BackendConfig, log: &Arc<DesktopLog>) -> Result<Backend, String> {
        // Before anything else: a blocked start looks for no binary and downloads none.
        let env = cfg.env.clone().ok_or_else(|| BLOCKED.to_owned())?;
        let addr = reserve_loopback_addr()?;
        let exe = std::env::current_exe().map_err(|e| format!("resolve executable path: {e}"))?;
        #[cfg(target_os = "macos")]
        let binary = crate::macos_standalone::bundled_backend(&exe)?;
        #[cfg(not(target_os = "macos"))]
        let binary = resolve_launcher(&exe, log)?;
        let args = serve_args(cfg, &addr);
        log.line(&format!("desktop host launching backend: {} {}", binary.display(), args.join(" ")));
        let mut command = Command::new(&binary);
        command
            .args(&args)
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped());
        #[cfg(target_os = "macos")]
        crate::macos_standalone::prepare_child(&mut command, env)?;
        #[cfg(not(target_os = "macos"))]
        command.env_clear().envs(child_env(env));
        #[cfg(not(target_os = "macos"))]
        if let Ok(dir) = std::env::current_dir() {
            command.current_dir(dir);
        }
        apply_child_attrs(&mut command);
        let mut child = command.spawn().map_err(|e| format!("start desktop console host: {e}"))?;
        pipe_output(child.stdout.take(), false, log);
        pipe_output(child.stderr.take(), true, log);
        let mut backend = Backend { child, addr };
        if let Err(err) = backend.wait_until_ready(cfg) {
            backend.stop();
            return Err(err);
        }
        Ok(backend)
    }

    fn wait_until_ready(&mut self, cfg: &BackendConfig) -> Result<(), String> {
        let deadline = Instant::now() + cfg.startup_timeout;
        let health = format!("http://{}/health", self.addr);
        // The app's own backend: never through a proxy.
        let agent = crate::http::local_agent(Some(Duration::from_secs(2)));
        loop {
            if Instant::now() >= deadline {
                return Err(format!(
                    "desktop console host did not become ready before timeout ({}s)",
                    cfg.startup_timeout.as_secs()
                ));
            }
            std::thread::sleep(cfg.health_interval);
            match self.child.try_wait() {
                Ok(Some(status)) if status.success() => {
                    return Err("desktop console host exited before readiness".to_owned());
                }
                Ok(Some(status)) => {
                    return Err(format!("desktop console host exited before readiness: {}", exit_text(status)));
                }
                _ => {}
            }
            if let Ok(response) = agent.get(&health).call()
                && response.status().as_u16() == 200
            {
                return Ok(());
            }
        }
    }

    /// Interrupts the backend, and kills it when it has not stopped 4 seconds later.
    pub fn stop(mut self) {
        let pid = self.child.id();
        #[cfg(unix)]
        unsafe {
            libc::kill(pid as libc::pid_t, libc::SIGINT);
        }
        #[cfg(not(unix))]
        let _ = pid;
        if !cfg!(unix) || !wait_for(&mut self.child, Duration::from_secs(4)) {
            let _ = self.child.kill();
            wait_for(&mut self.child, Duration::from_secs(2));
        }
    }
}

fn wait_for(child: &mut Child, limit: Duration) -> bool {
    let deadline = Instant::now() + limit;
    while Instant::now() < deadline {
        if let Ok(Some(_)) = child.try_wait() {
            return true;
        }
        std::thread::sleep(Duration::from_millis(50));
    }
    false
}

/// `exit status 2` / `signal: 9`, as Go prints an `*exec.ExitError`.
fn exit_text(status: std::process::ExitStatus) -> String {
    if let Some(code) = status.code() {
        return format!("exit status {code}");
    }
    #[cfg(unix)]
    {
        use std::os::unix::process::ExitStatusExt;
        if let Some(signal) = status.signal() {
            return format!("signal: {signal}");
        }
    }
    status.to_string()
}

/// The backend's output goes to the terminal and the desktop log, through the log's filter: with
/// a proxy password running it is written on whole lines, so that a secret split across two reads
/// is still found.
fn pipe_output(stream: Option<impl Read + Send + 'static>, stderr: bool, log: &Arc<DesktopLog>) -> Option<std::thread::JoinHandle<()>> {
    let mut stream = stream?;
    let log = log.clone();
    Some(std::thread::spawn(move || {
        let mut lines = log.redactor().lines();
        let mut buf = [0u8; 8192];
        loop {
            match stream.read(&mut buf) {
                Ok(0) | Err(_) => break,
                Ok(n) => {
                    let ready = lines.push(&buf[..n]);
                    if !ready.is_empty() {
                        log.output(&ready, stderr);
                    }
                }
            }
        }
        let rest = lines.finish();
        if !rest.is_empty() {
            log.output(&rest, stderr);
        }
    }))
}

#[cfg(target_os = "linux")]
fn apply_child_attrs(command: &mut Command) {
    use std::os::unix::process::CommandExt;
    // The backend goes when the app goes, however it goes. The supervisor thread that spawns it
    // lives as long as the app (the signal follows the thread that forked).
    unsafe {
        command.pre_exec(|| {
            libc::prctl(libc::PR_SET_PDEATHSIG, libc::SIGTERM);
            Ok(())
        });
    }
}

#[cfg(windows)]
fn apply_child_attrs(command: &mut Command) {
    use std::os::windows::process::CommandExt;
    const CREATE_NO_WINDOW: u32 = 0x0800_0000;
    command.creation_flags(CREATE_NO_WINDOW);
}

#[cfg(not(any(target_os = "linux", windows)))]
fn apply_child_attrs(_command: &mut Command) {}

pub fn serve_args(cfg: &BackendConfig, addr: &str) -> Vec<String> {
    let mut args = vec![
        "console".to_owned(),
        "serve".to_owned(),
        "--console-listen".to_owned(),
        addr.to_owned(),
        "--console-base-path".to_owned(),
        normalize_base_path(&cfg.base_path),
    ];
    if let Some(path) = &cfg.config_path {
        args.push("--config".to_owned());
        args.push(path.display().to_string());
    }
    args
}

pub fn normalize_base_path(raw: &str) -> String {
    let base = raw.trim();
    if base.is_empty() {
        return DEFAULT_BASE_PATH.to_owned();
    }
    let base = if base.starts_with('/') { base.to_owned() } else { format!("/{base}") };
    let base = base.trim_end_matches('/');
    if base.is_empty() { DEFAULT_BASE_PATH.to_owned() } else { base.to_owned() }
}

/// The backend's environment; inside an AppImage without the loader state the AppImage runtime set.
#[cfg(any(not(target_os = "macos"), test))]
pub fn child_env(base: crate::proxy::Env) -> crate::proxy::Env {
    let in_appimage = base.iter().any(|(k, _)| k == "APPDIR" || k == "APPIMAGE");
    if !in_appimage {
        return base;
    }
    const BLOCKED: [&str; 7] = ["APPDIR", "APPIMAGE", "APPDIR_EXEC_PATH", "ARGV0", "OWD", "LD_LIBRARY_PATH", "LD_PRELOAD"];
    base.into_iter().filter(|(k, _)| !BLOCKED.iter().any(|blocked| k == blocked)).collect()
}

/// A free loopback address (`127.0.0.1:<port>`): bound, read and released for the backend.
pub fn reserve_loopback_addr() -> Result<String, String> {
    let listener = TcpListener::bind("127.0.0.1:0").map_err(|e| format!("reserve loopback listen addr: {e}"))?;
    let addr = listener.local_addr().map_err(|e| format!("reserve loopback listen addr: {e}"))?;
    Ok(addr.to_string())
}

/* ---------- the backend binary ---------- */

#[cfg(not(target_os = "macos"))]
use upstream_launcher::*;
#[cfg(not(target_os = "macos"))]
mod upstream_launcher;

/* ---------- the supervisor ---------- */

enum Request {
    Start(mpsc::Sender<Result<String, String>>),
    Stop(mpsc::Sender<()>),
}

/// Owns the backend on a thread of its own that lives as long as the app: starts, stops and
/// restarts it on request.
#[derive(Clone)]
pub struct Supervisor {
    tx: mpsc::Sender<Request>,
}

impl Supervisor {
    pub fn spawn(cfg: BackendConfig, log: Arc<DesktopLog>) -> Supervisor {
        let (tx, rx) = mpsc::channel::<Request>();
        std::thread::Builder::new()
            .name("backend".into())
            .spawn(move || {
                let mut running: Option<Backend> = None;
                while let Ok(request) = rx.recv() {
                    match request {
                        Request::Start(reply) => {
                            let result = match &running {
                                Some(backend) => Ok(backend.addr.clone()),
                                None => Backend::start(&cfg, &log).map(|backend| {
                                    let addr = backend.addr.clone();
                                    running = Some(backend);
                                    addr
                                }),
                            };
                            let _ = reply.send(result);
                        }
                        Request::Stop(reply) => {
                            if let Some(backend) = running.take() {
                                backend.stop();
                            }
                            let _ = reply.send(());
                        }
                    }
                }
                if let Some(backend) = running.take() {
                    backend.stop();
                }
            })
            .expect("spawn the backend thread");
        Supervisor { tx }
    }

    /// Starts the backend (or keeps the running one) and waits until it is ready: its address.
    pub fn start(&self) -> Result<String, String> {
        let (tx, rx) = mpsc::channel();
        self.tx.send(Request::Start(tx)).map_err(|_| "the backend thread stopped".to_owned())?;
        rx.recv().map_err(|_| "the backend thread stopped".to_owned())?
    }

    /// Stops the backend and waits until it has stopped.
    pub fn stop(&self) {
        let (tx, rx) = mpsc::channel();
        if self.tx.send(Request::Stop(tx)).is_ok() {
            let _ = rx.recv();
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reserves_free_loopback_ports() {
        let a = reserve_loopback_addr().unwrap();
        assert!(a.starts_with("127.0.0.1:"), "{a}");
        let port: u16 = a.rsplit(':').next().unwrap().parse().unwrap();
        assert!(port > 0);
        // Released: the backend can bind it.
        TcpListener::bind(&a).unwrap();
    }

    #[test]
    fn builds_serve_args() {
        let mut cfg = BackendConfig::new(None);
        assert_eq!(
            serve_args(&cfg, "127.0.0.1:1"),
            ["console", "serve", "--console-listen", "127.0.0.1:1", "--console-base-path", "/"]
        );
        cfg.config_path = Some(PathBuf::from("/c/config.yaml"));
        cfg.base_path = "console/".into();
        let args = serve_args(&cfg, "127.0.0.1:1");
        assert_eq!(&args[4..], ["--console-base-path", "/console", "--config", "/c/config.yaml"]);
    }

    #[test]
    fn normalizes_base_paths() {
        assert_eq!(normalize_base_path(""), "/");
        assert_eq!(normalize_base_path("///"), "/");
        assert_eq!(normalize_base_path("console"), "/console");
    }

    #[test]
    fn cleans_the_environment_inside_an_appimage() {
        let env = |pairs: &[(&str, &str)]| pairs.iter().map(|(k, v)| (k.into(), v.into())).collect::<crate::proxy::Env>();
        let plain = env(&[("PATH", "/bin"), ("LD_LIBRARY_PATH", "/x")]);
        assert_eq!(child_env(plain.clone()), plain);
        let appimage = env(&[("PATH", "/bin"), ("APPIMAGE", "/a"), ("APPDIR", "/d"), ("LD_PRELOAD", "x"), ("HOME", "/h")]);
        assert_eq!(child_env(appimage), env(&[("PATH", "/bin"), ("HOME", "/h")]));
    }

    #[test]
    #[cfg(not(target_os = "macos"))]
    fn lists_candidates() {
        // The expected paths go through normalize_path as the candidates do: on Windows
        // `/explicit/morph` resolves against the current drive (`\\?\D:\explicit\morph`), and the
        // backend is `morph.exe`.
        let expect = |path: &str| normalize_path(Path::new(path));
        let exe_dir = Path::new("/opt/mistermorph");
        let list = backend_candidates(&exe_dir.join("MrMorph"), Some("/explicit/morph"));
        assert_eq!(list[0], expect("/explicit/morph"));
        assert!(list.contains(&normalize_path(&exe_dir.join(binary_name()))));
        assert!(list.contains(&normalize_path(&exe_dir.join("bin").join(binary_name()))));
        let in_bin = backend_candidates(Path::new("/usr/x/bin/MrMorph"), None);
        assert!(!in_bin.contains(&normalize_path(&Path::new("/usr/x/bin/bin").join(binary_name()))));
    }

    #[test]
    #[cfg(not(target_os = "macos"))]
    fn picks_release_assets() {
        let files = vec![
            ReleaseFile { name: "mistermorph_checksums.txt".into(), url: "u".into() },
            ReleaseFile { name: "mistermorph_linux_amd64_checksum.tar.gz".into(), url: "u".into() },
            ReleaseFile { name: "mistermorph_0.2.0_linux_amd64.tar.gz".into(), url: "u1".into() },
            ReleaseFile { name: "mistermorph_0.2.0_windows_amd64.zip".into(), url: "u2".into() },
        ];
        assert_eq!(pick_release_asset(&files, "linux", "amd64").unwrap().url, "u1");
        assert_eq!(pick_release_asset(&files, "windows", "amd64").unwrap().url, "u2");
        assert!(pick_release_asset(&files, "darwin", "arm64").is_err());
    }

    #[cfg(unix)]
    #[test]
    #[cfg(not(target_os = "macos"))]
    fn extracts_from_tar_gz() {
        let dir = std::env::temp_dir().join(format!("morph-extract-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let archive = dir.join("a.tar.gz");
        {
            let gz = flate2::write::GzEncoder::new(std::fs::File::create(&archive).unwrap(), flate2::Compression::fast());
            let mut builder = tar::Builder::new(gz);
            let mut header = tar::Header::new_gnu();
            header.set_size(4);
            header.set_mode(0o755);
            header.set_cksum();
            builder.append_data(&mut header, "pkg/morph", &b"bin!"[..]).unwrap();
            builder.into_inner().unwrap().finish().unwrap();
        }
        let dst = dir.join("morph-out");
        extract_binary(&archive, &dst, "morph").unwrap();
        assert_eq!(std::fs::read(&dst).unwrap(), b"bin!");
        assert!(extract_binary(&archive, &dst, "other").unwrap_err().contains("not found"));
        std::fs::remove_dir_all(dir).unwrap();
    }

    #[cfg(unix)]
    #[test]
    #[cfg(not(target_os = "macos"))]
    fn reports_a_backend_that_exits() {
        // A "backend" that exits at once: the start fails with the exit status.
        let dir = std::env::temp_dir().join(format!("morph-fake-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let script = dir.join("morph");
        std::fs::write(&script, "#!/bin/sh\necho fake backend \"$@\" >&2\nexit 3\n").unwrap();
        use std::os::unix::fs::PermissionsExt;
        std::fs::set_permissions(&script, std::fs::Permissions::from_mode(0o755)).unwrap();
        // SAFETY: tests touching this variable run in this test only.
        unsafe { std::env::set_var(BACKEND_BIN_ENV, &script) };
        let mut cfg = BackendConfig::new(None);
        cfg.health_interval = Duration::from_millis(50);
        let err = Backend::start(&cfg, &Arc::new(DesktopLog::none())).err().unwrap();
        assert_eq!(err, "desktop console host exited before readiness: exit status 3");
        unsafe { std::env::remove_var(BACKEND_BIN_ENV) };
        std::fs::remove_dir_all(dir).unwrap();
    }

    /// A reader that hands out the chunks it was given, one per read.
    struct Chunks(std::collections::VecDeque<Vec<u8>>);

    impl Read for Chunks {
        fn read(&mut self, buf: &mut [u8]) -> std::io::Result<usize> {
            let Some(mut chunk) = self.0.pop_front() else {
                return Ok(0);
            };
            let n = chunk.len().min(buf.len());
            buf[..n].copy_from_slice(&chunk[..n]);
            if n < chunk.len() {
                self.0.push_front(chunk.split_off(n));
            }
            Ok(n)
        }
    }

    #[test]
    fn keeps_the_proxy_password_out_of_the_log() {
        use base64::Engine;
        // Regression rows 7 to 9: the backend writes the password as typed, percent-encoded,
        // inside a proxy URL and as a Proxy-Authorization value; in two writes split inside the
        // secret; and in a line longer than one read.
        const USER: &str = "morph";
        const SECRET: &str = "S3ntinel p@ss:w%rd";
        let encoded = crate::redact::percent_encode(SECRET);
        let basic = base64::engine::general_purpose::STANDARD.encode(format!("{USER}:{SECRET}"));
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("desktop.log");
        let redactor = crate::redact::Redactor::for_credentials(USER, SECRET);
        let log = Arc::new(DesktopLog::at(path.clone(), redactor.clone()));

        let long = format!("{}{SECRET}{}\n", "a".repeat(20_000), "b".repeat(20_000));
        let chunks: Vec<Vec<u8>> = vec![
            format!("raw {SECRET}\nencoded {encoded}\n").into_bytes(),
            format!("url http://{USER}:{encoded}@127.0.0.1:8080 failed\nProxy-Authorization: Basic {basic}\n").into_bytes(),
            b"split S3nti".to_vec(),
            b"nel p@ss:w%rd end\n".to_vec(),
            long.into_bytes(),
            format!("no newline at the end {SECRET}").into_bytes(),
        ];
        pipe_output(Some(Chunks(chunks.into())), true, &log).unwrap().join().unwrap();
        // The shell's own lines and the startup diagnostics go through the same filter.
        log.line(&format!("failed to start desktop host: proxyconnect http://{USER}:{encoded}@127.0.0.1:8080"));
        log.file_line(&format!("desktop_window upload failed: {SECRET}"));
        let detail = redactor.text(&format!("start desktop console host: dial http://{USER}:{encoded}@127.0.0.1:8080: {SECRET} / {basic}"));
        let diagnostics = crate::startup_error::StartupError::classify(&detail, Some(&path))
            .with_proxy(Some("HTTP 127.0.0.1:8080".to_owned()))
            .diagnostics();

        let written = std::fs::read_to_string(&path).unwrap();
        for text in [&written, &diagnostics] {
            for form in [SECRET, encoded.as_str(), basic.as_str(), "S3ntinel", "w%rd", "w%25rd"] {
                assert!(!text.contains(form), "{form} is in: {text}");
            }
        }
        assert_eq!(written.matches("[redacted]").count(), 9, "{written}");
        assert!(written.contains("url http://[redacted]@127.0.0.1:8080 failed\n"));
        assert!(written.contains("split [redacted] end\n"));
        assert!(written.contains(&format!("{}[redacted]{}\n", "a".repeat(20_000), "b".repeat(20_000))));
        assert!(written.contains("no newline at the end [redacted]"));
        assert!(diagnostics.contains("HTTP 127.0.0.1:8080"));
    }

    #[test]
    fn passes_output_through_without_a_password() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("desktop.log");
        let log = Arc::new(DesktopLog::at(path.clone(), crate::redact::Redactor::none()));
        let chunks: Vec<Vec<u8>> = vec![b"half ".to_vec(), b"a line\nand more".to_vec()];
        pipe_output(Some(Chunks(chunks.into())), false, &log).unwrap().join().unwrap();
        assert_eq!(std::fs::read_to_string(&path).unwrap(), "half a line\nand more");
    }

    /// Restarts a real backend: `MORPH_TEST_BACKEND=/path/to/morph cargo test -- --ignored`.
    /// Run it with an isolated HOME: the backend creates `~/.morph`.
    #[test]
    #[ignore]
    #[cfg(not(target_os = "macos"))]
    fn restarts_a_real_backend() {
        let Ok(bin) = std::env::var("MORPH_TEST_BACKEND") else {
            return;
        };
        unsafe { std::env::set_var(BACKEND_BIN_ENV, &bin) };
        let supervisor = Supervisor::spawn(BackendConfig::new(None), Arc::new(DesktopLog::none()));
        let health = |addr: &str| {
            crate::http::local_agent(Some(Duration::from_secs(2)))
                .get(&format!("http://{addr}/health"))
                .call()
                .map(|r| r.status().as_u16())
                .unwrap_or(0)
        };
        let first = supervisor.start().unwrap();
        assert_eq!(health(&first), 200);
        assert_eq!(supervisor.start().unwrap(), first, "a running backend is kept");
        supervisor.stop();
        assert_eq!(health(&first), 0, "stopped");
        let second = supervisor.start().unwrap();
        assert_eq!(health(&second), 200);
        supervisor.stop();
        assert_eq!(health(&second), 0);
    }
}
