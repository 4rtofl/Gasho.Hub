//! Keeping the Gasho server running: a systemd user service on Linux (~/.config/systemd/user/gasho-hub.service), a
//! launchd agent on macOS (~/Library/LaunchAgents/local.gasho.hub.plist), the same files as the TypeScript gasho-hub's
//! (service.ts of 4rtofl/Gasho 3cbef57). They run SERVICE_SCRIPT (install.rs), which starts the version `current` links
//! to; systemd starts it again when it ends with a failure (an update ends with 75), without giving up. Settings go in
//! hub.env, never in the service's file.
use std::path::{Path, PathBuf};

use crate::install::{LAUNCHER_ENV, Layout, SERVICE_SCRIPT};

pub const SYSTEMD_UNIT: &str = "gasho-hub.service";
pub const LAUNCHD_LABEL: &str = "local.gasho.hub";

pub struct ServiceInput<'a> {
    /// What runs the Gasho server, before "start".
    pub argv: &'a [String],
    /// The folder it runs in.
    pub cwd: &'a str,
    /// PATH for the Gasho server: gh (the plugin catalog) and node (a TypeScript version to go back to) are found in it.
    pub path: &'a str,
    pub home: &'a str,
}

/// Folders npm puts first on PATH while it runs a command (npx, npm exec, npm run): they mean nothing to a service.
fn added_by_npm(dir: &str) -> bool {
    let d = dir.trim_end_matches('/');
    d.ends_with("node_modules/.bin") || dir.contains("/_npx/") || d.ends_with("/node-gyp-bin")
}

/// The PATH the service gets: Node.js's folder first (when there is one), then this shell's PATH.
pub fn service_path(node: &str, env_path: Option<&str>) -> String {
    let node_dir = Path::new(node)
        .parent()
        .map(|p| p.to_string_lossy().into_owned())
        .unwrap_or_default();
    let mut out: Vec<String> = Vec::new();
    for d in std::iter::once(node_dir.as_str()).chain(env_path.unwrap_or_default().split(':')) {
        if d.is_empty() || added_by_npm(d) || out.iter().any(|o| o == d) {
            continue;
        }
        out.push(d.to_owned());
    }
    out.join(":")
}

/// A word of ExecStart: quoted, with \, " and % escaped, and $ written $$ (systemd expands $NAME there).
fn systemd_quote(s: &str) -> String {
    format!(
        "\"{}\"",
        s.replace('\\', "\\\\")
            .replace('"', "\\\"")
            .replace('%', "%%")
            .replace('$', "$$")
    )
}

/// The systemd user service. StartLimitIntervalSec=0: systemd never gives up starting it; a known good version that
/// cannot bind its port yet keeps being tried instead of leaving Gasho down.
pub fn systemd_unit(o: &ServiceInput) -> String {
    let exec: Vec<String> = o.argv.iter().map(|a| systemd_quote(a)).collect();
    format!(
        "[Unit]
Description=Gasho サーバー（gasho-hub）
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
Type=simple
WorkingDirectory={}
ExecStart={} start
Environment={}
# GASHO_HUB_PORT などは、ここではなく ~/.config/gasho/hub.env に書く（Gasho サーバーが起動するときに読む）
Restart=on-failure
RestartSec=2

[Install]
WantedBy=default.target
",
        o.cwd.replace('%', "%%"),
        exec.join(" "),
        systemd_quote(&format!("PATH={}", o.path))
    )
}

fn xml(s: &str) -> String {
    s.replace('&', "&amp;")
        .replace('<', "&lt;")
        .replace('>', "&gt;")
        .replace('"', "&quot;")
}

fn unxml(s: &str) -> String {
    s.replace("&lt;", "<")
        .replace("&gt;", ">")
        .replace("&quot;", "\"")
        .replace("&apos;", "'")
        .replace("&amp;", "&")
}

/// The launchd agent: KeepAlive starts it again whenever it ends.
pub fn launchd_plist(o: &ServiceInput) -> String {
    let log = Path::new(o.home).join("Library/Logs/gasho-hub.log");
    let args: Vec<String> = o
        .argv
        .iter()
        .map(String::as_str)
        .chain(["start"])
        .map(|a| format!("    <string>{}</string>", xml(a)))
        .collect();
    let log = xml(&log.to_string_lossy());
    format!(
        r#"<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>{LAUNCHD_LABEL}</string>
  <key>ProgramArguments</key>
  <array>
{}
  </array>
  <key>WorkingDirectory</key>
  <string>{}</string>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key>
    <string>{}</string>
  </dict>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>ThrottleInterval</key>
  <integer>5</integer>
  <key>StandardOutPath</key>
  <string>{log}</string>
  <key>StandardErrorPath</key>
  <string>{log}</string>
</dict>
</plist>
"#,
        args.join("\n"),
        xml(o.cwd),
        xml(o.path),
    )
}

/// The service's file for this system, or None on a system without systemd or launchd.
pub fn service_text(o: &ServiceInput) -> Option<String> {
    if cfg!(target_os = "linux") {
        Some(systemd_unit(o))
    } else if cfg!(target_os = "macos") {
        Some(launchd_plist(o))
    } else {
        None
    }
}

/// Where the service's file goes: None on a system without systemd or launchd.
pub fn service_file(home: &Path) -> Option<PathBuf> {
    if cfg!(target_os = "linux") {
        let config = std::env::var_os("XDG_CONFIG_HOME")
            .filter(|c| !c.is_empty())
            .map_or_else(|| home.join(".config"), PathBuf::from);
        return Some(config.join("systemd").join("user").join(SYSTEMD_UNIT));
    }
    if cfg!(target_os = "macos") {
        return Some(
            home.join("Library")
                .join("LaunchAgents")
                .join(format!("{LAUNCHD_LABEL}.plist")),
        );
    }
    None
}

/// What a service's file runs: the words of ExecStart (systemd) or of ProgramArguments (launchd).
pub fn service_argv(text: &str) -> Option<Vec<String>> {
    if let Some(line) = text.lines().find_map(|l| l.strip_prefix("ExecStart=")) {
        let mut words = Vec::new();
        let mut chars = line.chars().peekable();
        while let Some(&c) = chars.peek() {
            if c == ' ' {
                chars.next();
                continue;
            }
            let mut word = String::new();
            if c == '"' {
                chars.next();
                while let Some(c) = chars.next() {
                    match c {
                        '\\' => word.extend(chars.next()),
                        '"' => break,
                        _ => word.push(c),
                    }
                }
                word = word.replace("%%", "%").replace("$$", "$");
            } else {
                while let Some(&c) = chars.peek() {
                    if c == ' ' {
                        break;
                    }
                    word.push(c);
                    chars.next();
                }
            }
            words.push(word);
        }
        return Some(words);
    }
    let array = text.split("<key>ProgramArguments</key>").nth(1)?;
    let array = array.split("</array>").next()?;
    Some(
        array
            .split("<string>")
            .skip(1)
            .filter_map(|s| s.split("</string>").next())
            .map(unxml)
            .collect(),
    )
}

/// Whether the service's file runs SERVICE_SCRIPT on `layout`: the form that starts either a Rust or a TypeScript
/// version. The TypeScript gasho-hub's own file (`node launcher.mjs start`) cannot start a Rust version.
pub fn runs_script(text: &str, layout: &Layout) -> bool {
    let Some(argv) = service_argv(text) else {
        return false;
    };
    let root = layout.root.to_string_lossy();
    argv.len() >= 6 && argv[0] == "/bin/sh" && argv[1] == "-c" && argv[2] == SERVICE_SCRIPT && argv[5] == root.as_ref()
}

/// How long launchd's agent may take to go after `launchctl bootout`, in steps of 0.2 s (10 s).
pub const LAUNCHD_GONE_POLLS: u32 = 50;
/// How many quiet tries of `launchctl bootstrap`, a second apart, come before its last one (whose error is shown).
pub const LAUNCHD_BOOTSTRAP_RETRIES: u32 = 5;

/// A command run to (re)load the service; one that `may_fail` is run quietly and its failure ignored.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct ServiceStep {
    pub argv: Vec<String>,
    pub may_fail: bool,
}

fn step(argv: &[&str], may_fail: bool) -> ServiceStep {
    ServiceStep {
        argv: argv.iter().map(|s| (*s).to_owned()).collect(),
        may_fail,
    }
}

/// launchd's commands that replace a loaded agent with the one in `file`: bootout (it may fail: the agent was not
/// loaded yet), then wait until launchd has let the agent go, then bootstrap, tried again a second later when it fails
/// anyway, quietly but for the last try (#87 of 4rtofl/Gasho).
pub fn launchd_replace_commands(label: &str, file: &str, uid: u32) -> Vec<ServiceStep> {
    let domain = format!("gui/{uid}");
    let target = format!("{domain}/{label}");
    let wait = format!(
        r#"i=0; while launchctl print "$1" >/dev/null 2>&1; do i=$((i+1)); [ "$i" -ge {LAUNCHD_GONE_POLLS} ] && exit 0; sleep 0.2; done"#
    );
    let bootstrap = format!(
        r#"n=0; until launchctl bootstrap "$1" "$2" 2>/dev/null; do n=$((n+1)); sleep 1; if [ "$n" -ge {LAUNCHD_BOOTSTRAP_RETRIES} ]; then exec launchctl bootstrap "$1" "$2"; fi; done"#
    );
    vec![
        step(&["launchctl", "bootout", &target], true),
        step(&["/bin/sh", "-c", &wait, "sh", &target], true),
        step(&["/bin/sh", "-c", &bootstrap, "sh", &domain, file], false),
    ]
}

/// The commands that make the service manager read the service's file again, enable it, and (with `start`) start the
/// Gasho server with it, stopping the one it runs now. Without `start`, launchd's bootstrap is left for later: it
/// starts the agent at once.
pub fn activate_commands(file: &str, uid: u32, start: bool) -> Vec<ServiceStep> {
    if cfg!(target_os = "macos") {
        return if start {
            launchd_replace_commands(LAUNCHD_LABEL, file, uid)
        } else {
            Vec::new()
        };
    }
    let unit = SYSTEMD_UNIT.trim_end_matches(".service");
    let mut steps = vec![
        step(&["systemctl", "--user", "daemon-reload"], false),
        step(&["systemctl", "--user", "enable", unit], false),
    ];
    if start {
        steps.push(step(&["systemctl", "--user", "restart", unit], false));
    }
    steps
}

/// The command that starts the service later, for a message.
pub fn start_later(file: &Path, uid: u32) -> String {
    if cfg!(target_os = "macos") {
        format!("launchctl bootstrap gui/{uid} {}", file.display())
    } else {
        format!("systemctl --user start {}", SYSTEMD_UNIT.trim_end_matches(".service"))
    }
}

/// The command that restarts the running service (`service use`).
pub fn restart_command(uid: u32) -> Vec<String> {
    if cfg!(target_os = "macos") {
        vec![
            "launchctl".into(),
            "kickstart".into(),
            "-k".into(),
            format!("gui/{uid}/{LAUNCHD_LABEL}"),
        ]
    } else {
        vec![
            "systemctl".into(),
            "--user".into(),
            "restart".into(),
            SYSTEMD_UNIT.trim_end_matches(".service").into(),
        ]
    }
}

pub fn uid() -> u32 {
    // SAFETY: getuid(2) cannot fail.
    unsafe { libc::getuid() }
}

/// Runs the steps; the first that fails (and may not) ends them with why.
///
/// # Errors
///
/// When a step that may not fail fails.
pub fn run_steps(steps: &[ServiceStep]) -> Result<(), String> {
    for s in steps {
        let mut c = std::process::Command::new(&s.argv[0]);
        c.args(&s.argv[1..]).stdin(std::process::Stdio::null());
        if s.may_fail {
            c.stdout(std::process::Stdio::null())
                .stderr(std::process::Stdio::null());
        }
        let ran = c.status();
        if !ran.as_ref().is_ok_and(std::process::ExitStatus::success) && !s.may_fail {
            let why = match ran {
                Ok(status) => status.to_string(),
                Err(e) => e.to_string(),
            };
            return Err(format!("{} failed: {why}", s.argv.join(" ")));
        }
    }
    Ok(())
}

/// Whether the Gasho server runs as a service that starts it again when it ends: started by the service's script
/// (which marks the environment, as the TypeScript launcher does) under systemd (INVOCATION_ID) or launchd
/// (XPC_SERVICE_NAME), as the TypeScript gasho-hub's runAsService.
pub fn run_as_service() -> bool {
    run_as_service_in(|k| std::env::var(k).ok())
}

pub fn run_as_service_in(env: impl Fn(&str) -> Option<String>) -> bool {
    if env(LAUNCHER_ENV).as_deref() != Some("1") {
        return false;
    }
    let set = |k: &str| env(k).is_some_and(|v| !v.is_empty());
    if cfg!(target_os = "linux") {
        set("INVOCATION_ID")
    } else if cfg!(target_os = "macos") {
        set("XPC_SERVICE_NAME")
    } else {
        false
    }
}

/// Where the service's log is, for a message.
pub fn log_hint(home: &Path) -> String {
    if cfg!(target_os = "macos") {
        format!("tail -n 100 {}", home.join("Library/Logs/gasho-hub.log").display())
    } else {
        "journalctl --user -u gasho-hub -n 100".into()
    }
}

/// The first `name` on PATH that may be run.
pub fn which(name: &str) -> Option<PathBuf> {
    let path = std::env::var_os("PATH")?;
    std::env::split_paths(&path)
        .filter(|d| !d.as_os_str().is_empty())
        .map(|d| d.join(name))
        .find(|f| crate::install::executable(f))
}

/// Homebrew's folder for one version of Node.js (`<prefix>/Cellar/node[@x]/<version>/bin/node`): its prefix and
/// formula.
pub fn cellar_node(node: &str) -> Option<(String, String)> {
    let rest = node.strip_suffix("/bin/node")?;
    let (prefix, after) = rest.rsplit_once("/Cellar/")?;
    let (formula, version) = after.split_once('/')?;
    if version.is_empty() || version.contains('/') || !(formula == "node" || formula.starts_with("node@")) {
        return None;
    }
    Some((
        if prefix.is_empty() { "/".into() } else { prefix.into() },
        formula.into(),
    ))
}

/// Not Homebrew's folder for this version of Node.js, which an upgrade removes: a link Homebrew keeps across its
/// versions that leads to the same Node.js (node-path.ts of the TypeScript gasho-hub).
pub fn stable_node(node: &str, realpath: &dyn Fn(&str) -> Option<String>) -> String {
    let Some((prefix, formula)) = cellar_node(node) else {
        return node.into();
    };
    let Some(target) = realpath(node) else {
        return node.into();
    };
    let base = if prefix == "/" { String::new() } else { prefix };
    for link in [format!("{base}/opt/{formula}/bin/node"), format!("{base}/bin/node")] {
        if realpath(&link).as_deref() == Some(target.as_str()) {
            return link;
        }
    }
    node.into()
}

/// The Node.js the service runs a TypeScript version with (when `current` goes back to one): the first `node` on PATH,
/// as a path Homebrew keeps; "node" when there is none.
pub fn service_node() -> String {
    let real = |f: &str| std::fs::canonicalize(f).ok().map(|p| p.to_string_lossy().into_owned());
    match which("node") {
        Some(node) => {
            let node = node.to_string_lossy().into_owned();
            let resolved = real(&node).unwrap_or(node);
            stable_node(&resolved, &real)
        }
        None => "node".into(),
    }
}

/// The name of the user running this (`os.userInfo().username`).
pub fn user_name() -> String {
    // SAFETY: getpwuid returns a pointer into static storage (or null), read at once here.
    unsafe {
        let pw = libc::getpwuid(libc::getuid());
        if pw.is_null() || (*pw).pw_name.is_null() {
            return std::env::var("USER").unwrap_or_default();
        }
        std::ffi::CStr::from_ptr((*pw).pw_name).to_string_lossy().into_owned()
    }
}

/// On Linux, a user service stops when its user logs out, unless lingering is on: says how to turn it on.
pub fn linger_hint() {
    if !cfg!(target_os = "linux") {
        return;
    }
    let user = user_name();
    let linger = std::process::Command::new("loginctl")
        .args(["show-user", &user, "-p", "Linger", "--value"])
        .stderr(std::process::Stdio::null())
        .output()
        .ok()
        .filter(|o| o.status.success())
        .map(|o| String::from_utf8_lossy(&o.stdout).trim().to_owned())
        .unwrap_or_default();
    if linger == "no" {
        println!("to keep it running while you are logged out: loginctl enable-linger {user}");
    }
}

/// Writes the service's file, keeping a different one before it as <file>.bak. Returns whether it changed.
///
/// # Errors
///
/// When the file (or its folder) cannot be written.
pub fn write_service_file(file: &Path, text: &str) -> Result<bool, String> {
    let shown = file.display();
    let old = std::fs::read_to_string(file).ok();
    if old.as_deref() == Some(text) {
        return Ok(false);
    }
    if let Some(dir) = file.parent() {
        std::fs::create_dir_all(dir).map_err(|e| format!("{}: {e}", dir.display()))?;
    }
    if let Some(old) = old {
        std::fs::write(format!("{shown}.bak"), old).map_err(|e| format!("{shown}.bak: {e}"))?;
        println!("kept the old file as {shown}.bak");
    }
    std::fs::write(file, text).map_err(|e| format!("{shown}: {e}"))?;
    println!("wrote {shown}");
    Ok(true)
}

/// Whether something listens on host:port already (another Gasho server), by trying to listen there.
pub fn port_in_use(host: &str, port: u16) -> bool {
    matches!(
        std::net::TcpListener::bind((host, port)),
        Err(e) if e.kind() == std::io::ErrorKind::AddrInUse
    )
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::install::{layout_in, managed_argv};

    fn input<'a>(argv: &'a [String], cwd: &'a str) -> ServiceInput<'a> {
        ServiceInput {
            argv,
            cwd,
            path: "/opt/node 24/bin:/usr/bin",
            home: "/home/u",
        }
    }

    #[test]
    fn the_systemd_unit_quotes_its_command_escapes_percent_and_dollar_and_never_gives_up() {
        let argv = vec![
            "/opt/node 24/bin/node".to_owned(),
            r#"say "hi" \ back 100% $1"#.to_owned(),
        ];
        let unit = systemd_unit(&input(&argv, "/home/u/Gasho 100%"));
        assert!(unit.contains("\nWorkingDirectory=/home/u/Gasho 100%%\n"));
        assert!(unit.contains(r#"ExecStart="/opt/node 24/bin/node" "say \"hi\" \\ back 100%% $$1" start"#));
        assert!(unit.contains("\nEnvironment=\"PATH=/opt/node 24/bin:/usr/bin\"\n"));
        assert!(unit.contains("\nStartLimitIntervalSec=0\n"));
        assert!(unit.contains("\nRestart=on-failure\n"));
        // Read back as written.
        let mut want = argv.clone();
        want.push("start".into());
        assert_eq!(service_argv(&unit), Some(want));
    }

    #[test]
    fn the_launchd_agent_runs_start_with_its_paths_escaped_and_logs_in_library_logs() {
        let mac = r#"/Users/u/Gasho & <co>'s "hub""#;
        let argv = vec!["/bin/sh".to_owned(), format!("{mac}/x")];
        let plist = launchd_plist(&ServiceInput {
            home: "/Users/u",
            ..input(&argv, mac)
        });
        assert!(plist.contains("<string>local.gasho.hub</string>"));
        assert!(plist.contains(
            "<string>/Users/u/Gasho &amp; &lt;co&gt;'s &quot;hub&quot;/x</string>\n    <string>start</string>"
        ));
        assert!(plist.contains("<string>/Users/u/Library/Logs/gasho-hub.log</string>"));
        assert!(plist.contains("<key>PATH</key>\n    <string>/opt/node 24/bin:/usr/bin</string>"));
        assert_eq!(
            service_argv(&plist),
            Some(vec!["/bin/sh".into(), format!("{mac}/x"), "start".into()])
        );
    }

    #[test]
    fn the_file_runs_the_script_or_not() {
        let layout = layout_in(Path::new("/home/u/.local/share/gasho/hub"));
        let argv = managed_argv("/usr/bin/node", &layout);
        for text in [
            systemd_unit(&input(&argv, "/home/u")),
            launchd_plist(&input(&argv, "/home/u")),
        ] {
            assert!(runs_script(&text, &layout));
            assert!(!runs_script(&text, &layout_in(Path::new("/elsewhere"))));
        }
        // The TypeScript gasho-hub's own file.
        let ts = vec![
            "/usr/bin/node".to_owned(),
            "--disable-warning=ExperimentalWarning".into(),
            layout.launcher.to_string_lossy().into_owned(),
        ];
        assert!(!runs_script(&systemd_unit(&input(&ts, "/home/u")), &layout));
    }

    #[test]
    fn the_service_s_path_has_node_first_and_not_the_folders_npm_adds() {
        let shell =
            "/home/u/.npm/_npx/24d8/node_modules/.bin:/home/u/Gasho/node_modules/.bin:/opt/node/bin:/usr/bin:/usr/bin";
        assert_eq!(
            service_path("/opt/node/bin/node", Some(shell)),
            "/opt/node/bin:/usr/bin"
        );
        assert_eq!(service_path("/usr/bin/node", None), "/usr/bin");
        assert_eq!(service_path("node", Some("/usr/bin")), "/usr/bin");
    }

    #[test]
    fn the_commands_that_load_the_service() {
        let steps = activate_commands("/f", 501, true);
        if cfg!(target_os = "linux") {
            let words: Vec<String> = steps.iter().map(|s| s.argv.join(" ")).collect();
            assert_eq!(
                words,
                [
                    "systemctl --user daemon-reload",
                    "systemctl --user enable gasho-hub",
                    "systemctl --user restart gasho-hub"
                ]
            );
            assert_eq!(activate_commands("/f", 501, false).len(), 2);
        }
        let mac = launchd_replace_commands(LAUNCHD_LABEL, "/f", 501);
        assert_eq!(mac[0].argv.join(" "), "launchctl bootout gui/501/local.gasho.hub");
        assert!(mac[0].may_fail && mac[1].may_fail && !mac[2].may_fail);
        assert_eq!(&mac[2].argv[3..], ["sh", "gui/501", "/f"]);
    }

    #[test]
    fn it_runs_as_the_service_only_when_the_script_started_it_under_systemd_or_launchd() {
        let env = |pairs: &'static [(&'static str, &'static str)]| {
            move |k: &str| pairs.iter().find(|(n, _)| *n == k).map(|(_, v)| (*v).to_owned())
        };
        let linux = cfg!(target_os = "linux");
        assert_eq!(
            run_as_service_in(env(&[("GASHO_HUB_LAUNCHER", "1"), ("INVOCATION_ID", "x")])),
            linux
        );
        assert!(!run_as_service_in(env(&[("INVOCATION_ID", "x")])));
        assert!(!run_as_service_in(env(&[("GASHO_HUB_LAUNCHER", "1")])));
        assert_eq!(
            run_as_service_in(env(&[
                ("GASHO_HUB_LAUNCHER", "1"),
                ("XPC_SERVICE_NAME", "local.gasho.hub")
            ])),
            cfg!(target_os = "macos")
        );
    }

    #[test]
    fn homebrew_s_node_is_named_by_a_link_that_outlives_its_version() {
        assert_eq!(
            cellar_node("/opt/homebrew/Cellar/node@24/24.1.0/bin/node"),
            Some(("/opt/homebrew".into(), "node@24".into()))
        );
        assert_eq!(cellar_node("/usr/bin/node"), None);
        let real = |f: &str| match f {
            "/opt/homebrew/Cellar/node/24.1.0/bin/node" | "/opt/homebrew/bin/node" => Some("R".to_owned()),
            _ => None,
        };
        assert_eq!(
            stable_node("/opt/homebrew/Cellar/node/24.1.0/bin/node", &real),
            "/opt/homebrew/bin/node"
        );
        assert_eq!(stable_node("/usr/bin/node", &real), "/usr/bin/node");
    }
}
