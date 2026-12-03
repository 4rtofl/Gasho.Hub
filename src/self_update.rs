//! Updating the Gasho server from Gasho (hub.update), as gasho-daemon updates itself (4rtofl/Gasho.Daemon,
//! daemon/src/self_update.rs) and as the TypeScript gasho-hub did (self-update.ts and launcher.ts of 4rtofl/Gasho
//! 3cbef57). Each version is installed in a folder of its own (Layout in install.rs) and the service runs the one
//! `current` links to. An update installs the new version beside the running one (from the releases, release.rs, or as
//! it is when it is there already: that is how Gasho goes back to the version before, the TypeScript one too); runs it
//! once to see that it starts and says its version; checks that its screen is there and that it opens (migrating) a
//! copy of the database (`check-db`); holds new commands and waits for those under way (their answers would be lost);
//! copies the database aside (hub.db.before-<version>); writes the trial and switches `current`; and ends with
//! UPDATE_EXIT_CODE, for the service manager (systemd: Restart=on-failure, launchd: KeepAlive) to start the new version.
//! Until the switch nothing changes, so a failed update leaves the running version as it was.
//!
//! The new version is on trial until it has been up for a while and its checks passed (confirm). One that ends before
//! that is taken back at its next start, which it makes itself (start_on_trial): `current` goes back to the version
//! before, and it ends for the service to start that one. A Rust version does this itself, before anything else
//! (main.rs); a TypeScript version has its launcher do it. Why a version on trial ended goes to last-error.json
//! (record_failure), for the version before to show.
//!
//! The files (update.json, trial.json, rollback.json, last-error.json), the folders and the link are those of the
//! TypeScript gasho-hub: either goes back to the other, and either takes the other's trial.
use std::future::Future;
use std::path::{Path, PathBuf};
use std::pin::Pin;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use serde_json::{Value, json};

use crate::install::{
    Install, Layout, WEB, binary_in, cli_in, install_command, is_version, machine, program_in, ts_launcher_in,
    version_dir, web_in,
};
use crate::js;

/// How the Gasho server ends to be started again as another version (EX_TEMPFAIL: the service manager restarts it).
pub const UPDATE_EXIT_CODE: i32 = 75;
const CHECK_TIMEOUT: Duration = Duration::from_secs(60);
/// After the switch: time for the last step to reach the browsers before the process ends.
const EXIT_DELAY: Duration = Duration::from_millis(500);
/// How long a version started by an update is on trial (GASHO_HUB_PROBATION_MS).
pub const TRIAL_MS: i64 = 60_000;
/// The longest trial.
pub const TRIAL_MAX_MS: i64 = 3_600_000;
/// How long an update waits for the commands under way, before it gives up and changes nothing.
pub const DRAIN: Duration = Duration::from_secs(120);
pub const DRAIN_POLL: Duration = Duration::from_millis(500);
/// How long a version that went back by itself is told about.
const ROLLBACK_SHOWN_MS: i64 = 7 * 24 * 3_600_000;
/// Why a version on trial ended, when it did not record it (it was killed, or ended without saying why).
const ENDED_UNCONFIRMED: &str = "起動したあと、確かめが済む前に止まりました。";
/// Why new commands are refused while an update waits for those under way.
pub const HOLDING: &str = crate::relay::hub::UPDATING;

pub fn now_ms() -> i64 {
    crate::auth::now_ms()
}

/// How long a version started by an update is on trial: GASHO_HUB_PROBATION_MS when it is a number of milliseconds up to
/// TRIAL_MAX_MS, else TRIAL_MS.
pub fn trial_ms_of(value: Option<&str>) -> i64 {
    value
        .and_then(|v| v.trim().parse::<f64>().ok())
        .filter(|n| n.is_finite())
        .map(|n| n.round() as i64)
        .filter(|n| *n > 0 && *n <= TRIAL_MAX_MS)
        .unwrap_or(TRIAL_MS)
}

/// The last update that went through (update.json), or the last one that went back by itself (rollback.json).
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct UpdateRecord {
    pub from: String,
    pub to: String,
    pub at: i64,
    pub error: Option<String>,
}

/// An update on trial (trial.json): the version it came from and went to, and how many times the new one was started.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Trial {
    pub from: String,
    pub to: String,
    pub at: i64,
    pub starts: i64,
}

fn trial_json(t: &Trial) -> Value {
    js::object([
        ("from", Some(Value::from(t.from.as_str()))),
        ("to", Some(Value::from(t.to.as_str()))),
        ("at", Some(Value::from(t.at))),
        ("starts", Some(Value::from(t.starts))),
    ])
}

fn read_json(file: &Path) -> Option<Value> {
    serde_json::from_str(&std::fs::read_to_string(file).ok()?).ok()
}

/// A number of a record as JSON has it (`typeof x === "number"`): whole milliseconds.
fn number(v: Option<&Value>) -> Option<i64> {
    let n = v?.as_f64()?;
    n.is_finite().then_some(n as i64)
}

pub fn read_record(file: &Path) -> Option<UpdateRecord> {
    let r = read_json(file)?;
    Some(UpdateRecord {
        from: r.get("from")?.as_str()?.into(),
        to: r.get("to")?.as_str()?.into(),
        at: number(r.get("at"))?,
        error: r.get("error").and_then(Value::as_str).map(str::to_owned),
    })
}

pub fn read_trial(file: &Path) -> Option<Trial> {
    let t = read_json(file)?;
    let from = t.get("from")?.as_str()?;
    let to = t.get("to")?.as_str()?;
    if !is_version(from) || !is_version(to) {
        return None;
    }
    Some(Trial {
        from: from.into(),
        to: to.into(),
        at: number(t.get("at")).unwrap_or(0),
        starts: number(t.get("starts")).unwrap_or(0),
    })
}

/// Written aside and renamed over the file, so that it is never read half written (`JSON.stringify(v, null, 2)`).
pub fn write_json(file: &Path, value: &Value) -> std::io::Result<()> {
    let mut tmp = file.as_os_str().to_os_string();
    tmp.push(format!(".{}.tmp", std::process::id()));
    let text = serde_json::to_string_pretty(value).map_err(std::io::Error::other)?;
    std::fs::write(&tmp, format!("{text}\n"))?;
    std::fs::rename(&tmp, file)
}

/// Whether `versions/<version>` holds a version that can be started: the Rust gasho-hub that may be run, or the
/// TypeScript one's cli.js. A folder that another process is still putting in place (or removing) is not one.
pub fn startable(layout: &Layout, version: &str) -> bool {
    let dir = version_dir(layout, version);
    crate::install::executable(&binary_in(&dir)) || crate::install::cli_in(&dir).is_file()
}

fn not_startable(layout: &Layout, version: &str) -> std::io::Error {
    std::io::Error::new(
        std::io::ErrorKind::NotFound,
        format!(
            "{} is not a whole version (no gasho-hub to run)",
            version_dir(layout, version).display()
        ),
    )
}

/// Points `current` at `version`, at once: the link is made aside and renamed over the old one. Refused unless the
/// version is there whole (`startable`), so that `current` never links to a folder half put in place or removed.
pub fn switch_to(layout: &Layout, version: &str) -> std::io::Result<()> {
    if !startable(layout, version) {
        return Err(not_startable(layout, version));
    }
    std::fs::create_dir_all(&layout.root)?;
    let mut tmp = layout.current.clone().into_os_string();
    tmp.push(format!(".{}", std::process::id()));
    let tmp = PathBuf::from(tmp);
    let _ = std::fs::remove_file(&tmp);
    std::os::unix::fs::symlink(Path::new("versions").join(version), &tmp)?;
    std::fs::rename(&tmp, &layout.current)
}

/// The version `current` links to, if it links to one.
pub fn current_version(layout: &Layout) -> Option<String> {
    let target = std::fs::read_link(&layout.current).ok()?;
    let version = target.file_name()?.to_string_lossy().into_owned();
    is_version(&version).then_some(version)
}

pub fn compare_versions(a: &str, b: &str) -> std::cmp::Ordering {
    let parts = |s: &str| -> Vec<u64> { s.split('.').map(|p| p.parse().unwrap_or(0)).collect() };
    parts(a).cmp(&parts(b))
}

/// The versions installed in `versions` (Rust or TypeScript), oldest first.
pub fn installed_versions(layout: &Layout, node: &str) -> Vec<String> {
    let mut names: Vec<String> = std::fs::read_dir(&layout.versions)
        .map(|rd| {
            rd.filter_map(Result::ok)
                .map(|e| e.file_name().to_string_lossy().into_owned())
                .filter(|n| is_version(n) && program_in(&version_dir(layout, n), node).is_some())
                .collect()
        })
        .unwrap_or_default();
    names.sort_by(|a, b| compare_versions(a, b));
    names
}

/// Starts the trial of `to`: written before `current` is switched, so that the new version's starts are counted.
pub fn begin_trial(layout: &Layout, from: &str, to: &str, now: i64) -> std::io::Result<()> {
    if !startable(layout, to) {
        return Err(not_startable(layout, to));
    }
    std::fs::create_dir_all(&layout.root)?;
    let _ = std::fs::remove_file(&layout.last_error_file);
    let trial = Trial {
        from: from.into(),
        to: to.into(),
        at: now,
        starts: 0,
    };
    write_json(&layout.trial_file, &trial_json(&trial))?;
    switch_to(layout, to)
}

/// What gasho-hub `start`, as the service, does first, by the trial on record and the version `current` links to.
#[derive(Debug, PartialEq, Eq)]
pub enum StartPlan {
    /// No trial, or a trial of `current` that is not this version (started by hand): start.
    Start,
    /// A trial of another version than `current` (a switch that did not finish, one done by hand): forget it, start.
    DropTrial,
    /// The first start of this version on trial: count it, then start.
    Try(Trial),
    /// This version on trial started before and ended without being confirmed: go back to the version before.
    Rollback(Trial),
}

pub fn plan_start(trial: Option<Trial>, current: Option<&str>, version: &str) -> StartPlan {
    let Some(trial) = trial else { return StartPlan::Start };
    if Some(trial.to.as_str()) != current {
        return StartPlan::DropTrial;
    }
    if trial.to != version {
        return StartPlan::Start;
    }
    if trial.starts >= 1 {
        return StartPlan::Rollback(trial);
    }
    StartPlan::Try(trial)
}

/// What gasho-hub `start`, as the service, does before anything else (the TypeScript launcher's launch): counts its
/// start when it is on trial, or takes it back when it started before and was not confirmed: `current` goes back to the
/// version before, with why (rollback.json). Returns the version it went back to; the process then ends with
/// UPDATE_EXIT_CODE, for the service to start that one. Nothing here may fail the start: what cannot be read is no
/// trial, and what cannot be written is logged.
pub fn start_on_trial(layout: &Layout, version: &str, log: &dyn Fn(&str), now: i64) -> Option<String> {
    let plan = plan_start(
        read_trial(&layout.trial_file),
        current_version(layout).as_deref(),
        version,
    );
    let trial = match plan {
        StartPlan::Start => return None,
        StartPlan::DropTrial => {
            let _ = std::fs::remove_file(&layout.trial_file);
            return None;
        }
        StartPlan::Try(t) => {
            let counted = Trial {
                starts: t.starts + 1,
                ..t
            };
            if let Err(e) = write_json(&layout.trial_file, &trial_json(&counted)) {
                log(&format!("could not count the start on trial: {e}"));
            }
            return None;
        }
        StartPlan::Rollback(t) => t,
    };
    let Trial { from, to, .. } = trial;
    if program_in(&version_dir(layout, &from), "node").is_none() {
        log(&format!(
            "{to} did not start well, but {from} is not installed any more; staying with {to}"
        ));
        let _ = std::fs::remove_file(&layout.trial_file);
        return None;
    }
    let error = read_json(&layout.last_error_file)
        .and_then(|l| l.get("message").and_then(Value::as_str).map(str::to_owned))
        .filter(|m| !m.is_empty())
        .unwrap_or_else(|| ENDED_UNCONFIRMED.into());
    if let Err(e) = switch_to(layout, &from) {
        log(&format!(
            "{to} did not start well, but could not go back to {from}: {e}"
        ));
        return None;
    }
    let back = js::object([
        ("from", Some(Value::from(to.as_str()))),
        ("to", Some(Value::from(from.as_str()))),
        ("error", Some(Value::from(error.as_str()))),
        ("at", Some(Value::from(now))),
    ]);
    if let Err(e) = write_json(&layout.rollback_file, &back) {
        log(&format!("could not write {}: {e}", layout.rollback_file.display()));
    }
    let _ = std::fs::remove_file(&layout.trial_file);
    let _ = std::fs::remove_file(&layout.last_error_file);
    log(&format!("{to} did not start well; went back to {from}: {error}"));
    Some(from)
}

/// A stop of `version` on trial (SIGTERM, a restart of the machine, the port still held by the version before) is not
/// a failure: its next start tries it again. By the trial on record, so that it holds from the moment start_on_trial
/// counted the start.
pub fn stopped_on_trial(layout: &Layout, version: &str) {
    let Some(trial) = read_trial(&layout.trial_file) else {
        return;
    };
    if trial.to != version || trial.starts == 0 {
        return;
    }
    // When it cannot be written, the next start goes back: better than not starting at all.
    let _ = write_json(&layout.trial_file, &trial_json(&Trial { starts: 0, ..trial }));
}

/// On trial, why `version` is ending: its next start goes back to the version before, with it.
pub fn record_failure(layout: &Layout, version: &str, message: &str, now: i64) {
    let Some(trial) = read_trial(&layout.trial_file) else {
        return;
    };
    if trial.to != version || trial.starts == 0 {
        return;
    }
    let units: Vec<u16> = message.encode_utf16().take(2000).collect();
    let message = String::from_utf16_lossy(&units);
    let _ = write_json(
        &layout.last_error_file,
        &js::object([("message", Some(Value::from(message))), ("at", Some(Value::from(now)))]),
    );
}

/// `Date.now().toString(36)`.
fn base36(mut n: u64) -> String {
    let mut s = Vec::new();
    loop {
        s.push(b"0123456789abcdefghijklmnopqrstuvwxyz"[(n % 36) as usize]);
        n /= 36;
        if n == 0 {
            break;
        }
    }
    s.reverse();
    String::from_utf8(s).unwrap_or_default()
}

/// A hidden folder of `versions` to put `version` together in, before it is renamed into place (prune removes one an
/// install left).
pub fn staging_dir(layout: &Layout, version: &str) -> PathBuf {
    layout.versions.join(format!(
        ".{version}-{}-{}",
        std::process::id(),
        base36(now_ms().max(0) as u64)
    ))
}

/// Whether `dir` holds a whole release of the Rust gasho-hub: gasho-hub that may be run, and its screen.
pub fn whole_release(dir: &Path) -> bool {
    crate::install::executable(&binary_in(dir)) && dir.join(WEB).join("index.html").is_file()
}

/// Renames a release put together in `staged` (a hidden folder of `versions`) into versions/<version>, replacing a
/// folder there that is not a whole install.
///
/// # Errors
///
/// When it is not a whole release, or cannot be renamed.
pub fn finish_version(layout: &Layout, version: &str, staged: &Path) -> Result<PathBuf, String> {
    let dir = version_dir(layout, version);
    if !whole_release(staged) {
        return Err(format!(
            "Gasho サーバー {version} の tarball に、gasho-hub と web/index.html がそろっていません。"
        ));
    }
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::rename(staged, &dir).map_err(|e| format!("{}: {e}", dir.display()))?;
    Ok(dir)
}

/// Runs blocking work (ureq, the file system) on a thread of its own.
async fn blocking<T: Send + 'static>(f: impl FnOnce() -> Result<T, String> + Send + 'static) -> Result<T, String> {
    tokio::task::spawn_blocking(f).await.map_err(|e| e.to_string())?
}

/// Installs `version` in its folder of `versions` from the releases at `releases`, unless it is there (then it is used
/// as it is, the TypeScript one too). Returns its folder and whether it was installed now. The tarball is downloaded
/// and unpacked beside the versions in hidden places (removed whatever happens), checked, and renamed into place, so
/// that a folder of `versions` is always a whole install.
///
/// # Errors
///
/// When it is not there and cannot be downloaded, or is not a whole release.
pub async fn install_version(
    layout: &Layout,
    version: &str,
    node: &str,
    releases: &str,
) -> Result<(PathBuf, bool), String> {
    let dir = version_dir(layout, version);
    if program_in(&dir, node).is_some() {
        return Ok((dir, false));
    }
    if version.split('.').next() != Some("1") {
        return Err(if version.starts_with("0.") {
            format!(
                "Gasho サーバー {version} は TS 版（npm の 0.x）で、このマシンに入っていないので、Gasho からは入れられません。TS 版へは、入っている版（前の版）にだけ戻せます。"
            )
        } else {
            format!("Gasho サーバー {version} は 1.x ではないので、この版からは更新できません。")
        });
    }
    let (base, v) = (releases.to_owned(), version.to_owned());
    let manifest = blocking(move || crate::release::manifest(&base, &v)).await?;
    let machine = machine();
    let Some(asset) = manifest.platforms.get(&machine).cloned() else {
        return Err(format!(
            "Gasho サーバー {version} には、このマシン（{machine}）のものがありません。"
        ));
    };
    std::fs::create_dir_all(&layout.versions).map_err(|e| format!("{}: {e}", layout.versions.display()))?;
    let staged = staging_dir(layout, version);
    let mut tarball = staged.clone().into_os_string();
    tarball.push(".tar.gz");
    let tarball = PathBuf::from(tarball);
    let url = crate::release::asset_url(releases, version, &asset);
    let (l, v, s, t) = (layout.clone(), version.to_owned(), staged.clone(), tarball.clone());
    let result = blocking(move || {
        crate::release::download(&url, &asset, &t)?;
        std::fs::create_dir(&s).map_err(|e| format!("{}: {e}", s.display()))?;
        crate::release::unpack(&t, &s)?;
        finish_version(&l, &v, &s)
    })
    .await;
    let _ = std::fs::remove_file(&tarball);
    let _ = std::fs::remove_dir_all(&staged);
    result.map(|d| (d, true))
}

/// Runs a command for an update: its stdout, or the end of what it said.
async fn run(argv: &[String], cwd: &Path, timeout: Duration) -> Result<String, String> {
    let mut c = tokio::process::Command::new(&argv[0]);
    c.args(&argv[1..])
        .current_dir(cwd)
        .stdin(std::process::Stdio::null())
        .kill_on_drop(true);
    let out = match tokio::time::timeout(timeout, c.output()).await {
        Err(_) => return Err("時間がかかりすぎたので止めました".into()),
        Ok(Err(e)) => return Err(e.to_string()),
        Ok(Ok(o)) => o,
    };
    let stdout = String::from_utf8_lossy(&out.stdout).into_owned();
    if out.status.success() {
        return Ok(stdout);
    }
    let text = format!("{}\n{stdout}", String::from_utf8_lossy(&out.stderr));
    let lines: Vec<&str> = text.trim().split('\n').collect();
    let said = lines[lines.len().saturating_sub(5)..].join("\n");
    Err(if said.is_empty() {
        format!("Command failed: {} ({})", argv.join(" "), out.status)
    } else {
        said
    })
}

/// Copies the database to a file (a consistent copy while the Gasho server keeps it open).
pub type CopyDb = Arc<dyn Fn(PathBuf) -> Pin<Box<dyn Future<Output = Result<(), String>> + Send>> + Send + Sync>;

/// Checks an installed version before anything changes: it runs and says it is `version`; its screen is there (and a
/// TypeScript version's launcher loads); and it opens (migrating) a copy of the database, when there is one.
///
/// # Errors
///
/// Why it does not pass, in words for the screen.
pub async fn check_version(
    dir: &Path,
    version: &str,
    node: &str,
    db_file: &Path,
    scratch: &Path,
    copy_db: &CopyDb,
) -> Result<(), String> {
    let argv = program_in(dir, node).unwrap_or_else(|| vec![binary_in(dir).to_string_lossy().into_owned()]);
    let with = |arg: &str| {
        let mut a = argv.clone();
        a.push(arg.into());
        a
    };
    let out = run(&with("version"), dir, CHECK_TIMEOUT)
        .await
        .map_err(|e| format!("入れた Gasho サーバー {version} が起動しませんでした：{e}"))?;
    let said = out.trim().rsplit('\n').next().unwrap_or("").trim();
    if said != version {
        let said = if said.is_empty() { "不明な版" } else { said };
        return Err(format!("入れた Gasho サーバーが {version} ではなく {said} でした。"));
    }
    let ts = !crate::install::executable(&binary_in(dir));
    let web = web_in(dir);
    let mut needed = vec![web.join("index.html"), web.join("build.json")];
    if ts {
        needed.push(ts_launcher_in(dir));
    }
    for file in needed {
        if !file.exists() {
            let shown = file.strip_prefix(dir).unwrap_or(&file).display().to_string();
            return Err(format!("入れた Gasho サーバー {version} に {shown} がありません。"));
        }
    }
    if ts {
        let launcher = vec![
            node.to_owned(),
            ts_launcher_in(dir).to_string_lossy().into_owned(),
            "--check".into(),
        ];
        run(&launcher, dir, CHECK_TIMEOUT)
            .await
            .map_err(|e| format!("入れた Gasho サーバー {version} の launcher が動きませんでした：{e}"))?;
    }
    if !db_file.exists() {
        return Ok(());
    }
    std::fs::create_dir_all(scratch).map_err(|e| format!("{}: {e}", scratch.display()))?;
    let copy = scratch.join(format!(
        ".check-db-{}-{}.db",
        std::process::id(),
        base36(now_ms().max(0) as u64)
    ));
    let result = async {
        copy_db(copy.clone()).await?;
        run(&with_file(&argv, "check-db", &copy), dir, CHECK_TIMEOUT)
            .await
            .map_err(|e| format!("入れた Gasho サーバー {version} では、データベース（の写し）を開けませんでした：{e}"))
    }
    .await;
    remove_db(&copy);
    result.map(|_| ())
}

fn with_file(argv: &[String], command: &str, file: &Path) -> Vec<String> {
    let mut a = argv.to_vec();
    a.push(command.into());
    a.push(file.to_string_lossy().into_owned());
    a
}

/// Removes a database file with its write-ahead log.
pub fn remove_db(file: &Path) {
    for suffix in ["", "-wal", "-shm"] {
        let mut f = file.as_os_str().to_os_string();
        f.push(suffix);
        let _ = std::fs::remove_file(f);
    }
}

/// The copy of the database kept before an update to `version` (to go back by hand if ever needed).
pub fn db_copy_before(db_file: &Path, version: &str) -> PathBuf {
    let mut f = db_file.as_os_str().to_os_string();
    f.push(format!(".before-{version}"));
    PathBuf::from(f)
}

/// The TypeScript launcher, beside `current`, for a TypeScript version: put there from that version when it is not
/// (the service's script runs it; the TypeScript gasho-hub puts its own there once confirmed).
pub fn ensure_launcher(layout: &Layout, dir: &Path) -> Result<(), String> {
    if !cli_in(dir).is_file() || layout.launcher.is_file() {
        return Ok(());
    }
    let mut tmp = layout.launcher.clone().into_os_string();
    tmp.push(format!(".{}.tmp", std::process::id()));
    std::fs::copy(ts_launcher_in(dir), &tmp)
        .and_then(|_| std::fs::rename(&tmp, &layout.launcher))
        .map_err(|e| format!("{}: {e}", layout.launcher.display()))
}

/// How this gasho-hub was installed and runs, for updates from Gasho.
#[derive(Clone, Debug)]
pub struct UpdateSetup {
    pub install: Install,
    pub layout: Layout,
    /// Run as the service (service.rs, run_as_service).
    pub service: bool,
    /// The service's file: an update to a Rust version checks that it runs the script that starts one.
    pub service_file: Option<PathBuf>,
}

type Callback<T> = Box<dyn Fn() -> T + Send + Sync>;

pub struct UpdaterOptions {
    pub setup: UpdateSetup,
    /// The running version.
    pub version: String,
    pub node: String,
    /// Where the versions are downloaded from (releases_base).
    pub releases: String,
    pub db_file: PathBuf,
    pub copy_db: CopyDb,
    /// The commands under way that an update waits for.
    pub in_flight: Callback<usize>,
    /// Refuses new commands with why, or takes them again.
    pub hold: Box<dyn Fn(Option<String>) + Send + Sync>,
    /// info() changed (sent to the browsers).
    pub changed: Callback<()>,
    /// Ends the process, for the service to start the new version.
    pub exit: Box<dyn Fn(i32) + Send + Sync>,
    pub drain: Duration,
    pub poll: Duration,
    pub now: Callback<i64>,
}

#[derive(Default)]
struct State {
    progress: Option<Value>,
    failed: Option<Value>,
    installed: Vec<String>,
    previous: Option<String>,
    rolled_back: Option<Value>,
    /// This version's trial, when it was started by an update as the service and is not confirmed yet.
    trial: Option<Trial>,
}

fn progress(version: &str, step: &str, at: i64) -> Value {
    json!({ "version": version, "step": step, "at": at })
}

fn step_log(step: &str) -> &'static str {
    match step {
        "install" => "installing",
        "check" => "checking",
        "drain" => "waiting for the commands under way",
        "restart" => "switched; ending so that the service starts it",
        _ => "on trial",
    }
}

/// What a gasho-hub built from a clone (or run from anywhere but the layout) tells browsers of its update.
pub fn repo_info() -> Value {
    json!({
        "canUpdate": false,
        "reason": "リポジトリの clone からビルドして動かしているので、Gasho からは更新できません。git pull して cargo build し直し、Gasho サーバーを動かし直してください。",
    })
}

fn failure(error: String) -> Value {
    json!({ "ok": false, "error": error })
}

/// The update of this Gasho server from Gasho: whether it can be, the one under way, and this version's trial.
pub struct Updater {
    o: UpdaterOptions,
    state: Mutex<State>,
}

impl Updater {
    pub fn new(o: UpdaterOptions) -> Arc<Self> {
        Arc::new(Self {
            o,
            state: Mutex::new(State::default()),
        })
    }

    pub fn layout(&self) -> &Layout {
        &self.o.setup.layout
    }

    fn now(&self) -> i64 {
        (self.o.now)()
    }

    fn state(&self) -> std::sync::MutexGuard<'_, State> {
        self.state.lock().unwrap_or_else(std::sync::PoisonError::into_inner)
    }

    fn managed(&self) -> bool {
        matches!(self.o.setup.install, Install::Managed { .. })
    }

    /// Reads the versions installed beside this one, the one it replaced, its trial and what went back by itself.
    pub fn load(&self) {
        if !self.managed() {
            return;
        }
        let layout = self.layout();
        let version = &self.o.version;
        let installed = installed_versions(layout, &self.o.node);
        let trial = read_trial(&layout.trial_file);
        let record = read_record(&layout.update_file);
        let back = read_record(&layout.rollback_file);
        let now = self.now();
        let mut s = self.state();
        // Only the service's process counts its starts (start_on_trial); one started by hand is not on trial.
        s.trial = trial.filter(|t| self.o.setup.service && &t.to == version);
        // On trial, the version to go back to is the one the trial came from; after it, the one the record names.
        let from = s
            .trial
            .as_ref()
            .map(|t| t.from.clone())
            .or_else(|| record.filter(|r| &r.to == version).map(|r| r.from));
        s.previous = from.filter(|f| installed.contains(f));
        s.installed = installed;
        s.rolled_back = back
            .filter(|b| &b.to == version && now - b.at < ROLLBACK_SHOWN_MS)
            .map(|b| {
                js::object([
                    ("from", Some(Value::from(b.from))),
                    ("to", Some(Value::from(b.to))),
                    ("at", Some(Value::from(b.at))),
                    ("error", b.error.map(Value::from)),
                ])
            });
        if let Some(t) = &s.trial
            && s.progress.is_none()
        {
            s.progress = Some(progress(version, "trial", t.at));
        }
    }

    /// Whether this version is on trial (just started by an update).
    pub fn on_trial(&self) -> bool {
        self.state().trial.is_some()
    }

    /// HubUpdateInfo of @gasho/protocol.
    pub fn info(&self) -> Value {
        if let Install::Repo { .. } = &self.o.setup.install {
            return repo_info();
        }
        if !self.o.setup.service {
            return json!({
                "canUpdate": false,
                "reason": "常駐させずに動かしているので、Gasho からは更新できません。Gasho サーバーのマシンでこのコマンドを実行すると、常駐させて Gasho から更新できるようになります。",
                "command": install_command(),
            });
        }
        let s = self.state();
        let installed: Vec<Value> = s
            .installed
            .iter()
            .filter(|v| **v != self.o.version)
            .map(|v| Value::from(v.as_str()))
            .collect();
        js::object([
            ("canUpdate", Some(Value::Bool(true))),
            ("installed", (!installed.is_empty()).then(|| Value::Array(installed))),
            ("previous", s.previous.clone().map(Value::from)),
            ("progress", s.progress.clone()),
            ("failed", s.failed.clone()),
            ("rolledBack", s.rolled_back.clone()),
        ])
    }

    /// Begins an update to `version` (or back to it); the result (a CommandResult) says whether it has begun.
    pub fn start(self: &Arc<Self>, version: &str) -> Value {
        let info = self.info();
        if info.get("canUpdate") != Some(&Value::Bool(true)) {
            let reason = info
                .get("reason")
                .and_then(Value::as_str)
                .unwrap_or("Gasho からは更新できません。");
            return failure(reason.into());
        }
        if !is_version(version) {
            return failure("版の指定が正しくありません。".into());
        }
        if version == self.o.version {
            return failure(format!("すでに {version} で動いています。"));
        }
        {
            let mut s = self.state();
            if let Some(p) = &s.progress
                && p.get("step").and_then(Value::as_str) != Some("trial")
            {
                let to = p.get("version").and_then(Value::as_str).unwrap_or_default();
                return failure(format!("{to} に更新している途中です。"));
            }
            s.failed = None;
        }
        // At once, as the TypeScript one does before its first await: a second start is refused meanwhile.
        self.step(version, "install");
        let me = self.clone();
        let version = version.to_owned();
        tokio::spawn(async move { me.run(&version).await });
        json!({ "ok": true })
    }

    fn step(&self, version: &str, step: &str) {
        self.state().progress = Some(progress(version, step, self.now()));
        crate::serve::log(&format!("update to {version}: {}", step_log(step)));
        (self.o.changed)();
    }

    async fn run(&self, version: &str) {
        let mut held = false;
        let mut unchecked: Option<PathBuf> = None;
        let result = self.try_update(version, &mut held, &mut unchecked).await;
        let Err(error) = result else { return };
        crate::serve::log(&format!("update to {version} failed: {error}"));
        if held {
            (self.o.hold)(None);
        }
        // A version installed now that did not pass its checks is not kept, nor offered as installed.
        if let Some(dir) = unchecked {
            let _ = std::fs::remove_dir_all(dir);
            let installed = installed_versions(self.layout(), &self.o.node);
            self.state().installed = installed;
        }
        let now = self.now();
        {
            let mut s = self.state();
            s.progress = s.trial.as_ref().map(|t| progress(&self.o.version, "trial", t.at));
            s.failed = Some(json!({ "version": version, "error": error, "at": now }));
        }
        (self.o.changed)();
    }

    async fn try_update(&self, version: &str, held: &mut bool, unchecked: &mut Option<PathBuf>) -> Result<(), String> {
        let (layout, node) = (self.layout().clone(), self.o.node.clone());
        let (dir, new) = install_version(&layout, version, &node, &self.o.releases).await?;
        if new {
            *unchecked = Some(dir.clone());
        }
        // A service's file of the TypeScript form runs its launcher alone: a Rust version would neither start nor go
        // back.
        if crate::install::executable(&binary_in(&dir)) {
            self.check_service_starts_binary(version)?;
        }
        self.step(version, "check");
        check_version(&dir, version, &node, &self.o.db_file, &layout.root, &self.o.copy_db).await?;
        *unchecked = None;
        ensure_launcher(&layout, &dir)?;
        self.load();
        self.step(version, "drain");
        (self.o.hold)(Some(HOLDING.into()));
        *held = true;
        self.drain().await?;
        // The database as it was before the new version touched it, to go back by hand if ever needed.
        if self.o.db_file.exists() {
            let copy = db_copy_before(&self.o.db_file, version);
            remove_db(&copy);
            (self.o.copy_db)(copy).await?;
        }
        // A version still on trial is replaced as if it had been confirmed: it is the one the new version came from.
        begin_trial(&layout, &self.o.version, version, self.now()).map_err(|e| e.to_string())?;
        self.state().trial = None;
        self.step(version, "restart");
        tokio::time::sleep(EXIT_DELAY).await;
        (self.o.exit)(UPDATE_EXIT_CODE);
        Ok(())
    }

    fn check_service_starts_binary(&self, version: &str) -> Result<(), String> {
        let file = self.o.setup.service_file.as_deref();
        let text = file.and_then(|f| std::fs::read_to_string(f).ok());
        if text.is_some_and(|t| crate::service::runs_script(&t, self.layout())) {
            return Ok(());
        }
        Err(format!(
            "Gasho サーバー {version} は TS 版の launcher では起動できないので、このマシンの常駐の設定（{}）では動きません。Gasho サーバーのマシンで {} を実行してから、もう一度更新してください。",
            file.map_or_else(|| "不明".into(), |f| f.display().to_string()),
            install_command()
        ))
    }

    /// Waits until no command is under way; gives up after a while (nothing has changed yet).
    async fn drain(&self) -> Result<(), String> {
        let until = tokio::time::Instant::now() + self.o.drain;
        let mut n = (self.o.in_flight)();
        while n > 0 {
            if tokio::time::Instant::now() >= until {
                return Err(format!(
                    "処理中の命令（セッションへの送信、起動、プラグインの追加など）が {n} 件、終わらなかったので、更新をやめました。終わってから、もう一度更新してください。"
                ));
            }
            tokio::time::sleep(self.o.poll).await;
            n = (self.o.in_flight)();
        }
        Ok(())
    }

    /// Ends this version's trial once it has been up for a while and its checks passed: the record for going back, and
    /// the versions and copies of the database no longer needed.
    pub fn confirm(&self) {
        let Some(trial) = self.state().trial.clone() else {
            return;
        };
        let layout = self.layout();
        // The version that went back last: its copy of the database (taken before it migrated it) stays.
        let rolled_back = read_record(&layout.rollback_file).map(|r| r.from);
        let record = js::object([
            ("from", Some(Value::from(trial.from.as_str()))),
            ("to", Some(Value::from(self.o.version.as_str()))),
            ("at", Some(Value::from(self.now()))),
        ]);
        if let Err(e) = write_json(&layout.update_file, &record) {
            crate::serve::log(&format!("could not write {}: {e}", layout.update_file.display()));
        }
        // Not the trial of a version an update under way has just switched to.
        if read_trial(&layout.trial_file).is_some_and(|t| t.to == self.o.version) {
            let _ = std::fs::remove_file(&layout.trial_file);
        }
        let _ = std::fs::remove_file(&layout.rollback_file);
        let _ = std::fs::remove_file(&layout.last_error_file);
        {
            let mut s = self.state();
            s.trial = None;
            if s.progress.as_ref().and_then(|p| p.get("step")).and_then(Value::as_str) == Some("trial") {
                s.progress = None;
            }
        }
        crate::serve::log(&format!("{} started well; it is no longer on trial", self.o.version));
        self.load();
        self.prune();
        self.prune_db_copies(rolled_back.as_deref());
        (self.o.changed)();
    }

    /// On trial, why this version is ending: its next start goes back to the version before, with it.
    pub fn record_failure(&self, message: &str) {
        if self.on_trial() {
            record_failure(self.layout(), &self.o.version, message, self.now());
        }
    }

    /// On trial, a stop is not a failure: the next start tries this version again.
    pub fn stopped_on_trial(&self) {
        if self.on_trial() {
            stopped_on_trial(self.layout(), &self.o.version);
        }
    }

    /// Removes the folders of the versions no longer needed (all but the running one, the one to go back to and the
    /// one `current` links to) and what an update left half done. Returns the versions removed. The copies of the
    /// database are not touched here: a start after going back must keep the copy from before the version that
    /// migrated it (`prune_db_copies`, at a confirm only).
    pub fn prune(&self) -> Vec<String> {
        let (previous, busy, trial) = {
            let s = self.state();
            let busy = s
                .progress
                .as_ref()
                .is_some_and(|p| p.get("step").and_then(Value::as_str) != Some("trial"));
            (s.previous.clone(), busy, s.trial.clone())
        };
        if !self.managed() || busy {
            return Vec::new();
        }
        let layout = self.layout();
        let mut keep = vec![self.o.version.clone()];
        keep.extend(previous);
        keep.extend(trial.map(|t| t.from));
        if let Some(r) = read_record(&layout.update_file).filter(|r| r.to == self.o.version) {
            keep.push(r.from);
        }
        keep.extend(current_version(layout));
        let mut removed = Vec::new();
        let names: Vec<String> = std::fs::read_dir(&layout.versions)
            .map(|rd| {
                rd.filter_map(Result::ok)
                    .map(|e| e.file_name().to_string_lossy().into_owned())
                    .collect()
            })
            .unwrap_or_default();
        for name in names {
            let leftover = name.starts_with('.');
            if !leftover && (!is_version(&name) || keep.contains(&name)) {
                continue;
            }
            let path = layout.versions.join(&name);
            let gone = if path.is_dir() && !path.is_symlink() {
                std::fs::remove_dir_all(&path)
            } else {
                std::fs::remove_file(&path)
            };
            if let Err(e) = gone {
                crate::serve::log(&format!("could not remove {}: {e}", path.display()));
                continue;
            }
            if !leftover {
                removed.push(name);
            }
        }
        if !removed.is_empty() {
            crate::serve::log(&format!("removed the versions no longer used: {}", removed.join(", ")));
            self.load();
        }
        removed
    }
}

impl Updater {
    /// At a confirm: removes the copies of the database (hub.db.before-<version>) but this version's and `keep`'s (the
    /// version that went back last).
    fn prune_db_copies(&self, keep: Option<&str>) {
        if !self.managed() {
            return;
        }
        let db = &self.o.db_file;
        let (Some(dir), Some(name)) = (db.parent(), db.file_name()) else {
            return;
        };
        let prefix = format!("{}.before-", name.to_string_lossy());
        let kept: Vec<String> = std::iter::once(self.o.version.as_str())
            .chain(keep)
            .map(|v| format!("{prefix}{v}"))
            .collect();
        for e in std::fs::read_dir(dir).into_iter().flatten().filter_map(Result::ok) {
            let n = e.file_name().to_string_lossy().into_owned();
            if n.starts_with(&prefix) && !kept.contains(&n) {
                let _ = std::fs::remove_file(e.path());
            }
        }
    }
}

#[cfg(test)]
mod tests;
