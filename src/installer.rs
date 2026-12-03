//! `gasho-hub install`: what install.sh runs once it has downloaded a release, checked it and unpacked it (as
//! gasho-daemon's installer.rs, 4rtofl/Gasho.Daemon). It puts the release in its folder of the layout
//! (versions/<version>/, flat, as the tarball has it), links ~/.local/bin/gasho-hub to `current`'s, writes the service's
//! file (systemd, launchd) and, by what it finds installed:
//!
//!   - another version (the TypeScript gasho-hub 0.x, or a 1.x): takes over from it as an update does. It checks the
//!     release on a copy of the database, keeps the database as it was (hub.db.before-<version>), writes trial.json
//!     (from that version, to this one), switches `current`, has the service manager start this version, and waits
//!     until its trial ends: confirmed (0), gone back to the version before by itself (1), or still not settled (2)
//!   - this version: sets the service's file and the links right
//!   - nothing: switches `current` to it and starts the service
//!
//! Also here: `service install`, `service use` and `service print`.
use std::path::{Path, PathBuf};
use std::time::Duration;

use crate::install::{
    Install, Layout, PROGRAM, WEB, binary_in, home_dir, install_command, is_version, program_in, releases_base,
    version_dir,
};
use crate::self_update::{self, CopyDb, read_record, read_trial};
use crate::service;

/// How `gasho-hub install` ends when the version it took over from came back, or its trial had not ended.
pub const EXIT_ROLLED_BACK: u8 = 1;
pub const EXIT_UNSETTLED: u8 = 2;

// ---- putting a release in place ----

/// Copies a file, a folder (with what is in it) or a link, keeping the mode of files.
fn copy_tree(from: &Path, to: &Path) -> std::io::Result<()> {
    let meta = std::fs::symlink_metadata(from)?;
    if meta.file_type().is_symlink() {
        return std::os::unix::fs::symlink(std::fs::read_link(from)?, to);
    }
    if meta.is_dir() {
        std::fs::create_dir(to)?;
        for e in std::fs::read_dir(from)? {
            let e = e?;
            copy_tree(&e.path(), &to.join(e.file_name()))?;
        }
        return Ok(());
    }
    std::fs::copy(from, to).map(|_| ())
}

/// Puts the release unpacked in `from` in versions/<version>: copied into a hidden folder first and then renamed, so
/// that a folder of `versions` is always a whole release. One there already is kept.
///
/// # Errors
///
/// When `from` has no whole release, or it cannot be copied.
pub fn place_release(layout: &Layout, version: &str, from: &Path) -> Result<PathBuf, String> {
    let dir = version_dir(layout, version);
    if self_update::whole_release(&dir) {
        return Ok(dir);
    }
    if !self_update::whole_release(from) {
        return Err(format!(
            "{} has no whole release of gasho-hub beside it ({PROGRAM} and {WEB}/index.html): run gasho-hub install from what install.sh unpacked",
            from.display()
        ));
    }
    std::fs::create_dir_all(&layout.versions).map_err(|e| format!("{}: {e}", layout.versions.display()))?;
    let staged = self_update::staging_dir(layout, version);
    let result = (|| {
        std::fs::create_dir(&staged).map_err(|e| format!("{}: {e}", staged.display()))?;
        for name in [PROGRAM, WEB] {
            copy_tree(&from.join(name), &staged.join(name))
                .map_err(|e| format!("{}: {e}", from.join(name).display()))?;
        }
        self_update::finish_version(layout, version, &staged)
    })();
    let _ = std::fs::remove_dir_all(&staged);
    result
}

// ---- ~/.local/bin and PATH ----

pub fn bin_dir(home: &Path) -> PathBuf {
    home.join(".local").join("bin")
}

#[derive(Debug, PartialEq, Eq)]
pub enum BinLink {
    /// The link is there (made now, or as it was).
    Linked(PathBuf),
    /// Something else is at its place, left as it is.
    Taken(PathBuf),
}

/// Links ~/.local/bin/gasho-hub to `current`'s gasho-hub (made aside and renamed over the link before). A file there
/// that is no link is left as it is.
///
/// # Errors
///
/// When the link cannot be made.
pub fn link_bin(layout: &Layout, home: &Path) -> std::io::Result<BinLink> {
    let dir = bin_dir(home);
    let link = dir.join(PROGRAM);
    let target = binary_in(&layout.current);
    match std::fs::symlink_metadata(&link) {
        Ok(m) if !m.file_type().is_symlink() => return Ok(BinLink::Taken(link)),
        Ok(_) if std::fs::read_link(&link)? == target => return Ok(BinLink::Linked(link)),
        _ => {}
    }
    std::fs::create_dir_all(&dir)?;
    let tmp = dir.join(format!(".{PROGRAM}.{}", std::process::id()));
    let _ = std::fs::remove_file(&tmp);
    std::os::unix::fs::symlink(&target, &tmp)?;
    std::fs::rename(&tmp, &link)?;
    Ok(BinLink::Linked(link))
}

/// Whether `dir` is one of the folders of a PATH.
pub fn on_path(dir: &Path, path: &str) -> bool {
    path.split(':')
        .any(|d| !d.is_empty() && Path::new(d.trim_end_matches('/')) == dir)
}

/// The shell's file that puts ~/.local/bin on PATH, and the line for it: by the name of the login shell ($SHELL).
pub fn rc_for(home: &Path, shell: &str, zdotdir: Option<&str>, macos: bool) -> (PathBuf, String) {
    let name = Path::new(shell)
        .file_name()
        .map(|n| n.to_string_lossy().into_owned())
        .unwrap_or_default();
    let export = r#"export PATH="$HOME/.local/bin:$PATH""#.to_owned();
    match name.as_str() {
        "zsh" => (
            zdotdir
                .filter(|d| !d.is_empty())
                .map_or_else(|| home.to_path_buf(), PathBuf::from)
                .join(".zshrc"),
            export,
        ),
        // Terminal on macOS starts a login shell, which reads .bash_profile but not .bashrc.
        "bash" if macos => (home.join(".bash_profile"), export),
        "bash" => (home.join(".bashrc"), export),
        "fish" => (
            home.join(".config/fish/conf.d/gasho-hub.fish"),
            r#"fish_add_path "$HOME/.local/bin""#.into(),
        ),
        _ => (home.join(".profile"), export),
    }
}

/// What marks the line `gasho-hub install` adds, so that it is added once.
pub const RC_MARK: &str = "# added by gasho-hub install";

/// Adds `line` (with RC_MARK) at the end of `file`, unless it has it. Returns whether it added it.
///
/// # Errors
///
/// When the file cannot be written.
pub fn add_line(file: &Path, line: &str) -> std::io::Result<bool> {
    let text = std::fs::read_to_string(file).unwrap_or_default();
    if text.contains(RC_MARK) {
        return Ok(false);
    }
    if let Some(dir) = file.parent() {
        std::fs::create_dir_all(dir)?;
    }
    let gap = if text.is_empty() || text.ends_with('\n') {
        ""
    } else {
        "\n"
    };
    use std::io::Write;
    let mut f = std::fs::OpenOptions::new().append(true).create(true).open(file)?;
    write!(f, "{gap}\n{RC_MARK}\n{line}\n")?;
    Ok(true)
}

// ---- the trial ----

#[derive(Debug, PartialEq, Eq)]
pub enum TrialEnd {
    Confirmed,
    RolledBack { error: Option<String> },
}

/// How the trial of `to`, switched to from `from` at `since`, stands by the files of the layout: confirmed when
/// `current` is `to` and no trial of it is on record (the version confirmed removes it), gone back when the record of
/// what went back by itself says so since the switch. None while it is on trial.
pub fn trial_end(layout: &Layout, from: &str, to: &str, since: i64) -> Option<TrialEnd> {
    if let Some(back) = read_record(&layout.rollback_file)
        && back.from == to
        && back.to == from
        && back.at >= since
    {
        return Some(TrialEnd::RolledBack { error: back.error });
    }
    let current = self_update::current_version(layout);
    let on_trial = read_trial(&layout.trial_file).is_some_and(|t| t.to == to);
    (current.as_deref() == Some(to) && !on_trial).then_some(TrialEnd::Confirmed)
}

/// Waits until the trial ends, or `wait` has gone by.
pub async fn wait_for_trial(layout: &Layout, from: &str, to: &str, since: i64, wait: Duration) -> Option<TrialEnd> {
    let until = tokio::time::Instant::now() + wait;
    loop {
        if let Some(end) = trial_end(layout, from, to, since) {
            return Some(end);
        }
        if tokio::time::Instant::now() >= until {
            return None;
        }
        tokio::time::sleep(Duration::from_secs(1)).await;
    }
}

/// How long to wait for the trial: the trial itself, and time for the service manager to start each version and for
/// the version before to start again when it goes back.
pub fn trial_wait(trial_ms: i64) -> Duration {
    Duration::from_millis(trial_ms.max(0).unsigned_abs()) + Duration::from_secs(120)
}

/// What is installed, as `gasho-hub install` finds it.
#[derive(Debug, PartialEq, Eq)]
pub enum Found {
    Nothing,
    This,
    /// Another version, which `current` links to and which is there to go back to.
    Other(String),
}

pub fn found(layout: &Layout, version: &str) -> Found {
    match self_update::current_version(layout) {
        Some(v) if v == version => Found::This,
        Some(v) if is_version(&v) && program_in(&version_dir(layout, &v), "node").is_some() => Found::Other(v),
        _ => Found::Nothing,
    }
}

// ---- the commands ----

/// The service's file that runs gasho-hub as `how` says.
///
/// # Errors
///
/// On a system without systemd or launchd.
pub fn service_text(how: &Install, layout: &Layout) -> Result<String, String> {
    let home = home_dir();
    let node = service::service_node();
    let argv = crate::install::service_argv(how, &node, layout);
    let path = service::service_path(&node, std::env::var("PATH").ok().as_deref());
    let home_s = home.to_string_lossy();
    service::service_text(&service::ServiceInput {
        argv: &argv,
        cwd: &home_s,
        path: &path,
        home: &home_s,
    })
    .ok_or_else(|| {
        format!(
            "no service for {}; run the Gasho server with: gasho-hub start",
            std::env::consts::OS
        )
    })
}

fn service_file() -> Result<PathBuf, String> {
    service::service_file(&home_dir()).ok_or_else(|| {
        format!(
            "no service for {}; run the Gasho server with: gasho-hub start",
            std::env::consts::OS
        )
    })
}

fn managed(version: &str) -> Install {
    Install::Managed {
        version: version.into(),
    }
}

/// Copies hub.db (read only, never migrated: the running Gasho server keeps it) into a file, with SQLite's VACUUM INTO.
///
/// # Errors
///
/// When the database cannot be opened.
pub async fn database_copier(db_file: &Path) -> Result<CopyDb, String> {
    let app = crate::app::configure_read_only(db_file)
        .try_create()
        .map_err(|e| e.to_string())?;
    let connection = app
        .scope(async || laravel::db::default_connection())
        .await
        .map_err(|e| e.to_string())?;
    Ok(std::sync::Arc::new(move |to: PathBuf| {
        let c = connection.clone();
        Box::pin(async move { crate::db::copy_to(&c, &to).await.map_err(|e| e.to_string()) })
    }))
}

/// The settings of the Gasho server, for its port and database.
fn config() -> Result<crate::config::Config, String> {
    crate::config::Config::from_env()
}

fn local_host(host: &str) -> String {
    match host {
        "0.0.0.0" | "" => "127.0.0.1".into(),
        "::" => "::1".into(),
        h => h.into(),
    }
}

/// Whether the Gasho server answers on its port, waiting up to `wait` for it.
async fn wait_listening(cfg: &crate::config::Config, wait: Duration) -> bool {
    let until = tokio::time::Instant::now() + wait;
    loop {
        if tokio::net::TcpStream::connect((local_host(&cfg.host).as_str(), cfg.port))
            .await
            .is_ok()
        {
            return true;
        }
        if tokio::time::Instant::now() >= until {
            return false;
        }
        tokio::time::sleep(Duration::from_millis(500)).await;
    }
}

fn link_and_path(layout: &Layout, home: &Path) -> Result<(), String> {
    match link_bin(layout, home).map_err(|e| format!("{}: {e}", bin_dir(home).display()))? {
        BinLink::Linked(link) => println!("linked {} to {}", link.display(), binary_in(&layout.current).display()),
        BinLink::Taken(link) => println!(
            "left {} as it is (it is not a link); run {} instead",
            link.display(),
            binary_in(&layout.current).display()
        ),
    }
    let bin = bin_dir(home);
    if !on_path(&bin, &std::env::var("PATH").unwrap_or_default()) {
        let shell = std::env::var("SHELL").unwrap_or_default();
        let zdotdir = std::env::var("ZDOTDIR").ok();
        let (rc, line) = rc_for(home, &shell, zdotdir.as_deref(), cfg!(target_os = "macos"));
        match add_line(&rc, &line) {
            Ok(true) => println!("added {} to PATH in {}", bin.display(), rc.display()),
            Ok(false) => println!("{} puts {} on PATH already", rc.display(), bin.display()),
            Err(e) => println!("could not add {} to PATH in {}: {e}", bin.display(), rc.display()),
        }
        println!("open a new shell to use gasho-hub (or run: {line})");
    }
    Ok(())
}

/// `install` (see the top of this file): run from what install.sh unpacked. Returns how it ends.
///
/// # Errors
///
/// When the release cannot be put in place or checked, or the service cannot be set up; nothing is switched then.
pub async fn install(args: &[String], layout: &Layout) -> Result<u8, String> {
    if let Some(a) = args.first() {
        return Err(format!("unknown argument: {a}\nusage: gasho-hub install"));
    }
    let version = crate::VERSION;
    let file = service_file()?;
    let home = home_dir();
    let cfg = config()?;
    let program = crate::install::this_program();
    let from = program.parent().map(Path::to_path_buf).unwrap_or_default();
    let found = found(layout, version);

    println!("installing gasho-hub {version} in {}", layout.versions.display());
    let node = service::service_node();
    let dir = place_release(layout, version, &from)?;
    let copy_db: CopyDb = if cfg.db_file.exists() {
        database_copier(&cfg.db_file).await?
    } else {
        std::sync::Arc::new(|_| Box::pin(async { Ok(()) }))
    };
    self_update::check_version(&dir, version, &node, &cfg.db_file, &layout.root, &copy_db).await?;
    link_and_path(layout, &home)?;

    let text = service_text(&managed(version), layout)?;
    let uid = service::uid();
    let mut code = 0;
    match found {
        Found::This => {
            let changed = service::write_service_file(&file, &text)?;
            if changed {
                service::run_steps(&service::activate_commands(&file.to_string_lossy(), uid, true))?;
                println!(
                    "gasho-hub {version} was installed already; restarted it with the service's file written again"
                );
            } else {
                println!("gasho-hub {version} is installed already");
            }
        }
        Found::Other(before) => {
            if cfg.db_file.exists() {
                let copy = self_update::db_copy_before(&cfg.db_file, version);
                self_update::remove_db(&copy);
                copy_db(copy.clone()).await?;
                println!("kept the database as it is now in {}", copy.display());
            }
            // The version before starts again through the script if it is a TypeScript one.
            self_update::ensure_launcher(layout, &version_dir(layout, &before))?;
            let old = std::fs::read_to_string(&file).ok();
            service::write_service_file(&file, &text)?;
            let since = self_update::now_ms();
            self_update::begin_trial(layout, &before, version, since).map_err(|e| e.to_string())?;
            println!("switching from gasho-hub {before} to {version}");
            if let Err(e) = service::run_steps(&service::activate_commands(&file.to_string_lossy(), uid, true)) {
                // Back as it was: the version before, and its service's file.
                let _ = self_update::switch_to(layout, &before);
                let _ = std::fs::remove_file(&layout.trial_file);
                if let Some(old) = old {
                    let _ = std::fs::write(&file, old);
                }
                let _ = service::run_steps(&service::activate_commands(&file.to_string_lossy(), uid, true));
                return Err(format!(
                    "could not restart the service, so gasho-hub {before} stays: {e}"
                ));
            }
            let trial_ms = self_update::trial_ms_of(std::env::var("GASHO_HUB_PROBATION_MS").ok().as_deref());
            let wait = trial_wait(trial_ms);
            println!(
                "waiting for gasho-hub {version} to start and be confirmed (its trial takes {} s; up to {} s)",
                trial_ms / 1000,
                wait.as_secs()
            );
            match wait_for_trial(layout, &before, version, since, wait).await {
                Some(TrialEnd::Confirmed) => println!("gasho-hub {version} runs and is confirmed"),
                Some(TrialEnd::RolledBack { error }) => {
                    println!(
                        "gasho-hub {version} did not start well, so it went back to {before}: {}",
                        error.unwrap_or_else(|| "no reason recorded".into())
                    );
                    println!("see the log: {}", service::log_hint(&home));
                    wait_listening(&cfg, Duration::from_secs(30)).await;
                    code = EXIT_ROLLED_BACK;
                }
                None => {
                    println!(
                        "gasho-hub {version} is not confirmed yet; it goes back to {before} by itself if it does not start well. See the log: {}",
                        service::log_hint(&home)
                    );
                    code = EXIT_UNSETTLED;
                }
            }
        }
        Found::Nothing => {
            // A database already there (a Gasho server run before, from a clone or by hand): kept as it is before
            // this version migrates it.
            if cfg.db_file.exists() {
                let copy = self_update::db_copy_before(&cfg.db_file, version);
                self_update::remove_db(&copy);
                copy_db(copy.clone()).await?;
                println!("kept the database as it is now in {}", copy.display());
            }
            service::write_service_file(&file, &text)?;
            self_update::switch_to(layout, version).map_err(|e| format!("{}: {e}", layout.current.display()))?;
            let start = !service::port_in_use(&cfg.host, cfg.port);
            service::run_steps(&service::activate_commands(&file.to_string_lossy(), uid, start))?;
            if start {
                println!("gasho-hub {version} runs as a service");
                if wait_listening(&cfg, Duration::from_secs(15)).await {
                    println!("it answers on port {}", cfg.port);
                }
            } else {
                println!(
                    "port {} is in use (the Gasho server running now?): the service is set up but not started.",
                    cfg.port
                );
                println!("stop that Gasho server, then: {}", service::start_later(&file, uid));
            }
        }
    }
    service::linger_hint();
    Ok(code)
}

fn systemd_active() -> bool {
    cfg!(target_os = "linux")
        && std::process::Command::new("systemctl")
            .args(["--user", "is-active", "--quiet", "gasho-hub"])
            .stdin(std::process::Stdio::null())
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null())
            .status()
            .is_ok_and(|s| s.success())
}

/// `service install`: writes the service's file again for the version installed (`current`, as `gasho-hub install`
/// set it up) or, built from a clone, for this program, and has the service manager enable it and (re)start the Gasho
/// server with it, unless another Gasho server holds the port. It installs nothing: install.sh does.
///
/// # Errors
///
/// When the file cannot be written or the service manager fails.
pub fn service_install(install: &Install, layout: &Layout) -> Result<(), String> {
    let file = service_file()?;
    let how = match install {
        Install::Repo { .. } => install.clone(),
        Install::Managed { .. } => match self_update::current_version(layout) {
            Some(v) => managed(&v),
            None => install.clone(),
        },
    };
    let text = service_text(&how, layout)?;
    service::write_service_file(&file, &text)?;
    let cfg = config()?;
    let uid = service::uid();
    let start = systemd_active() || !service::port_in_use(&cfg.host, cfg.port);
    service::run_steps(&service::activate_commands(&file.to_string_lossy(), uid, start))?;
    let what = match &how {
        Install::Managed { version } => {
            format!("gasho-hub {version} runs as a service; Gasho can update it from now on")
        }
        Install::Repo { .. } => "gasho-hub runs as a service (from this clone)".into(),
    };
    if start {
        println!("{what}");
    } else {
        println!(
            "port {} is in use (the Gasho server running now?): the service is set up but not started.",
            cfg.port
        );
        println!("stop that Gasho server, then: {}", service::start_later(&file, uid));
    }
    service::linger_hint();
    Ok(())
}

/// `service print`: the service's file for this install.
///
/// # Errors
///
/// On a system without systemd or launchd.
pub fn service_print(install: &Install, layout: &Layout) -> Result<String, String> {
    match install {
        Install::Repo { .. } => service_text(install, layout),
        Install::Managed { version } => service_text(&managed(version), layout),
    }
}

/// `service use <version>`: from a shell, switches to another version (installing a 1.x when it is not there), on
/// trial as an update is, and restarts the service. The way back when the screen cannot be opened.
///
/// # Errors
///
/// When no version is installed, or the version cannot be installed or does not pass its checks.
pub async fn service_use(version: Option<&str>, layout: &Layout) -> Result<(), String> {
    let Some(version) = version.filter(|v| is_version(v)) else {
        return Err("usage: gasho-hub service use <x.y.z>".into());
    };
    let Some(from) = self_update::current_version(layout) else {
        return Err(format!(
            "no version is installed in {} yet: install it with {}",
            layout.versions.display(),
            install_command()
        ));
    };
    if from == version {
        println!("{version} is in use already");
        return Ok(());
    }
    let cfg = config()?;
    let node = service::service_node();
    let (dir, new) = self_update::install_version(layout, version, &node, &releases_base()).await?;
    let copy_db: CopyDb = if cfg.db_file.exists() {
        database_copier(&cfg.db_file).await?
    } else {
        std::sync::Arc::new(|_| Box::pin(async { Ok(()) }))
    };
    let checked = async {
        if crate::install::executable(&binary_in(&dir)) {
            let file = service_file()?;
            let text = std::fs::read_to_string(&file).unwrap_or_default();
            if !service::runs_script(&text, layout) {
                return Err(format!(
                    "{} does not start a Rust version: run {} first",
                    file.display(),
                    install_command()
                ));
            }
        }
        self_update::check_version(&dir, version, &node, &cfg.db_file, &layout.root, &copy_db).await
    }
    .await;
    if let Err(e) = checked {
        if new {
            let _ = std::fs::remove_dir_all(&dir);
        }
        return Err(e);
    }
    self_update::ensure_launcher(layout, &dir)?;
    if cfg.db_file.exists() {
        let copy = self_update::db_copy_before(&cfg.db_file, version);
        self_update::remove_db(&copy);
        copy_db(copy).await?;
    }
    self_update::begin_trial(layout, &from, version, self_update::now_ms()).map_err(|e| e.to_string())?;
    println!("switched {from} -> {version} (on trial)");
    let restart = service::restart_command(service::uid());
    service::run_steps(&[service::ServiceStep {
        argv: restart,
        may_fail: false,
    }])
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::install::layout_in;

    fn release(dir: &Path, says: &str) {
        use std::os::unix::fs::PermissionsExt;
        std::fs::create_dir_all(dir.join("web")).unwrap();
        std::fs::write(dir.join("web/index.html"), "<!doctype html>").unwrap();
        std::fs::write(dir.join("web/build.json"), "{\"build\":\"x\"}").unwrap();
        let p = dir.join("gasho-hub");
        std::fs::write(&p, format!("#!/bin/sh\necho {says}\n")).unwrap();
        std::fs::set_permissions(&p, std::fs::Permissions::from_mode(0o755)).unwrap();
    }

    #[test]
    fn a_release_is_put_in_its_folder_whole_and_one_there_is_kept() {
        let t = tempfile::tempdir().unwrap();
        let layout = layout_in(&t.path().join("hub"));
        let unpacked = t.path().join("unpacked");
        release(&unpacked, "1.0.0");
        let dir = place_release(&layout, "1.0.0", &unpacked).unwrap();
        assert!(self_update::whole_release(&dir));
        let names: Vec<String> = std::fs::read_dir(&layout.versions)
            .unwrap()
            .map(|e| e.unwrap().file_name().to_string_lossy().into_owned())
            .collect();
        assert_eq!(names, ["1.0.0"]);
        // Not whole: refused, and nothing is left.
        let half = t.path().join("half");
        std::fs::create_dir_all(&half).unwrap();
        std::fs::write(half.join("gasho-hub"), "").unwrap();
        assert!(place_release(&layout, "1.0.1", &half).is_err());
        assert_eq!(std::fs::read_dir(&layout.versions).unwrap().count(), 1);
    }

    #[test]
    fn what_is_installed_and_how_a_trial_ends() {
        let t = tempfile::tempdir().unwrap();
        let layout = layout_in(&t.path().join("hub"));
        assert_eq!(found(&layout, "1.0.0"), Found::Nothing);
        // The TypeScript one.
        let ts = crate::install::cli_in(&version_dir(&layout, "0.28.1"));
        std::fs::create_dir_all(ts.parent().unwrap()).unwrap();
        std::fs::write(&ts, "").unwrap();
        self_update::switch_to(&layout, "0.28.1").unwrap();
        assert_eq!(found(&layout, "1.0.0"), Found::Other("0.28.1".into()));
        release(&version_dir(&layout, "1.0.0"), "1.0.0");
        self_update::begin_trial(&layout, "0.28.1", "1.0.0", 100).unwrap();
        assert_eq!(found(&layout, "1.0.0"), Found::This);
        assert_eq!(trial_end(&layout, "0.28.1", "1.0.0", 100), None);
        // Gone back.
        self_update::switch_to(&layout, "0.28.1").unwrap();
        std::fs::write(
            &layout.rollback_file,
            r#"{"from":"1.0.0","to":"0.28.1","error":"boom","at":150}"#,
        )
        .unwrap();
        assert_eq!(
            trial_end(&layout, "0.28.1", "1.0.0", 100),
            Some(TrialEnd::RolledBack {
                error: Some("boom".into())
            })
        );
        // One that went back before this switch does not count; a confirmed trial is gone from the record.
        assert_eq!(trial_end(&layout, "0.28.1", "1.0.0", 200), None);
        self_update::switch_to(&layout, "1.0.0").unwrap();
        std::fs::remove_file(&layout.trial_file).unwrap();
        assert_eq!(trial_end(&layout, "0.28.1", "1.0.0", 200), Some(TrialEnd::Confirmed));
    }

    #[test]
    fn the_link_in_local_bin_and_the_line_for_path() {
        let t = tempfile::tempdir().unwrap();
        let layout = layout_in(&t.path().join("hub"));
        let home = t.path().join("home");
        assert_eq!(
            link_bin(&layout, &home).unwrap(),
            BinLink::Linked(home.join(".local/bin/gasho-hub"))
        );
        assert_eq!(
            std::fs::read_link(home.join(".local/bin/gasho-hub")).unwrap(),
            layout.current.join("gasho-hub")
        );
        assert!(on_path(
            &home.join(".local/bin"),
            &format!("/usr/bin:{}/.local/bin/", home.display())
        ));
        let (rc, line) = rc_for(&home, "/bin/zsh", None, false);
        assert_eq!(rc, home.join(".zshrc"));
        assert!(add_line(&rc, &line).unwrap());
        assert!(!add_line(&rc, &line).unwrap());
        assert_eq!(rc_for(&home, "/bin/bash", None, true).0, home.join(".bash_profile"));
        assert_eq!(
            rc_for(&home, "/usr/bin/fish", None, false).0,
            home.join(".config/fish/conf.d/gasho-hub.fish")
        );
    }
}
