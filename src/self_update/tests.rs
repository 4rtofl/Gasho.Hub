// The update and the trial (self-update.test.ts and the launcher's tests of the TypeScript gasho-hub, 4rtofl/Gasho
// 3cbef57, I in Gasho.Hub#4's list of scenes: 140, 165, 199, 242, 256, 293, and hub.test.ts 1401/1437 with
// plugins.test.ts 427 for holding the commands). Versions are made up in a layout in a temporary folder: a release is
// a script that answers `version` and `check-db`, and one to download is served by a small HTTP server here.
use std::io::{Read, Write};
use std::os::unix::fs::PermissionsExt;
use std::sync::atomic::{AtomicUsize, Ordering};

use super::*;
use crate::install::layout_in;

/// A release of `version` in `dir`: its gasho-hub says `says` to `version`, and fails `check-db` with `db_fails`.
fn release_in(dir: &Path, says: &str, db_fails: bool, web: bool) {
    std::fs::create_dir_all(dir).unwrap();
    if web {
        std::fs::create_dir_all(dir.join("web")).unwrap();
        std::fs::write(dir.join("web/index.html"), "<!doctype html>").unwrap();
        std::fs::write(dir.join("web/build.json"), format!("{{\"build\":\"hub-{says}\"}}")).unwrap();
    }
    let db = if db_fails {
        "echo 'no such column: x' >&2; exit 1"
    } else {
        "[ -f \"$2\" ] || exit 3; echo ok"
    };
    let p = dir.join("gasho-hub");
    std::fs::write(
        &p,
        format!("#!/bin/sh\ncase \"$1\" in version) echo {says} ;; check-db) {db} ;; esac\n"),
    )
    .unwrap();
    std::fs::set_permissions(&p, std::fs::Permissions::from_mode(0o755)).unwrap();
}

/// The TypeScript gasho-hub's package in a folder of `versions`: cli.js, launcher.js and the screen.
fn ts_version_in(dir: &Path) {
    let lib = crate::install::ts_package_in(dir).join("lib");
    std::fs::create_dir_all(&lib).unwrap();
    std::fs::write(lib.join("cli.js"), "").unwrap();
    std::fs::write(lib.join("launcher.js"), "// the launcher\n").unwrap();
    let web = crate::install::ts_package_in(dir).join("web");
    std::fs::create_dir_all(&web).unwrap();
    std::fs::write(web.join("index.html"), "").unwrap();
}

struct Setup {
    _dir: tempfile::TempDir,
    root: PathBuf,
    layout: Layout,
    db: PathBuf,
    service_file: PathBuf,
}

fn setup() -> Setup {
    let dir = tempfile::tempdir().unwrap();
    let root = dir.path().to_path_buf();
    let layout = layout_in(&root.join("hub"));
    let db = root.join("hub.db");
    std::fs::write(&db, "the database").unwrap();
    // The service's file of `gasho-hub install`.
    let service_file = root.join("gasho-hub.service");
    let argv = crate::install::managed_argv("/usr/bin/node", &layout);
    let text = crate::service::systemd_unit(&crate::service::ServiceInput {
        argv: &argv,
        cwd: "/home/u",
        path: "/usr/bin",
        home: "/home/u",
    });
    std::fs::write(&service_file, text).unwrap();
    Setup {
        _dir: dir,
        root,
        layout,
        db,
        service_file,
    }
}

struct Run {
    updater: Arc<Updater>,
    states: Arc<Mutex<Vec<Value>>>,
    holds: Arc<Mutex<Vec<Option<String>>>>,
    exited: tokio::sync::mpsc::UnboundedReceiver<i32>,
}

struct Opts {
    version: &'static str,
    install: Option<Install>,
    service: bool,
    releases: String,
    in_flight: Option<Callback<usize>>,
    now: Option<Callback<i64>>,
    node: &'static str,
}

impl Default for Opts {
    fn default() -> Self {
        Self {
            version: "1.0.0",
            install: None,
            service: true,
            releases: "http://127.0.0.1:9/hub".into(),
            in_flight: None,
            now: None,
            node: "node",
        }
    }
}

fn updater(s: &Setup, o: Opts) -> Run {
    let states = Arc::new(Mutex::new(Vec::new()));
    let holds = Arc::new(Mutex::new(Vec::new()));
    let (tx, exited) = tokio::sync::mpsc::unbounded_channel();
    let me: Arc<std::sync::OnceLock<std::sync::Weak<Updater>>> = Arc::new(std::sync::OnceLock::new());
    let copy_db: CopyDb =
        Arc::new(|to| Box::pin(async move { std::fs::write(&to, "a copy").map_err(|e| e.to_string()) }));
    let (st, me2) = (states.clone(), me.clone());
    let h = holds.clone();
    let updater = Updater::new(UpdaterOptions {
        setup: UpdateSetup {
            install: o.install.unwrap_or(Install::Managed {
                version: o.version.into(),
            }),
            layout: s.layout.clone(),
            service: o.service,
            service_file: Some(s.service_file.clone()),
        },
        version: o.version.into(),
        node: o.node.into(),
        releases: o.releases,
        db_file: s.db.clone(),
        copy_db,
        in_flight: o.in_flight.unwrap_or_else(|| Box::new(|| 0)),
        hold: Box::new(move |why| h.lock().unwrap().push(why)),
        changed: Box::new(move || {
            if let Some(u) = me2.get().and_then(std::sync::Weak::upgrade) {
                st.lock().unwrap().push(u.info());
            }
        }),
        exit: Box::new(move |code| {
            let _ = tx.send(code);
        }),
        drain: Duration::from_millis(50),
        poll: Duration::from_millis(10),
        now: o.now.unwrap_or_else(|| Box::new(now_ms)),
    });
    let _ = me.set(Arc::downgrade(&updater));
    Run {
        updater,
        states,
        holds,
        exited,
    }
}

impl Run {
    /// Waits until the update ends: Some(code) when it ended the process, None when it failed.
    async fn settled(&mut self) -> Option<i32> {
        for _ in 0..500 {
            if let Ok(code) = self.exited.try_recv() {
                return Some(code);
            }
            if self.updater.info().get("failed").is_some() && self.updater.info().get("progress").is_none() {
                return None;
            }
            tokio::time::sleep(Duration::from_millis(10)).await;
        }
        panic!("the update did not end");
    }

    fn steps(&self) -> Vec<String> {
        self.states
            .lock()
            .unwrap()
            .iter()
            .filter_map(|s| s.pointer("/progress/step").and_then(Value::as_str).map(str::to_owned))
            .collect()
    }
}

fn names(dir: &Path) -> Vec<String> {
    let mut n: Vec<String> = std::fs::read_dir(dir)
        .map(|r| {
            r.filter_map(Result::ok)
                .map(|e| e.file_name().to_string_lossy().into_owned())
                .collect()
        })
        .unwrap_or_default();
    n.sort();
    n
}

#[test]
fn the_trial_lasts_a_minute_unless_told_otherwise() {
    assert_eq!(trial_ms_of(None), 60_000);
    assert_eq!(trial_ms_of(Some("5000")), 5000);
    assert_eq!(trial_ms_of(Some("0")), 60_000);
    assert_eq!(trial_ms_of(Some("x")), 60_000);
    assert_eq!(trial_ms_of(Some("99999999")), 60_000);
}

#[tokio::test]
async fn only_a_gasho_hub_installed_by_install_sh_and_run_as_its_service_can_be_updated() {
    let s = setup();
    let repo = updater(
        &s,
        Opts {
            install: Some(Install::Repo {
                program: "/src/target/debug/gasho-hub".into(),
            }),
            ..Opts::default()
        },
    );
    let info = repo.updater.info();
    assert_eq!(info["canUpdate"], false);
    assert!(info["reason"].as_str().unwrap().contains("git pull"));
    assert!(info.get("command").is_none());
    assert_eq!(repo.updater.start("1.0.1")["ok"], false);

    let foreground = updater(
        &s,
        Opts {
            service: false,
            ..Opts::default()
        },
    );
    let info = foreground.updater.info();
    assert_eq!(info["canUpdate"], false);
    assert!(info["reason"].as_str().unwrap().contains("常駐させずに"));
    assert_eq!(info["command"], install_command());

    let r = updater(&s, Opts::default());
    r.updater.load();
    assert_eq!(r.updater.info(), json!({ "canUpdate": true }));
    assert_eq!(
        r.updater.start("latest"),
        json!({ "ok": false, "error": "版の指定が正しくありません。" })
    );
    assert_eq!(
        r.updater.start("1.0.0"),
        json!({ "ok": false, "error": "すでに 1.0.0 で動いています。" })
    );
}

/// A release of `version` served as gasho.4rtofl.org/hub/ serves it (the tarball through a redirect), and how many
/// times the tarball was asked for.
fn serve_release(version: &'static str, tarball: Vec<u8>, sha256: Option<String>) -> (String, Arc<AtomicUsize>) {
    use sha2::Digest;
    let sha = sha256.unwrap_or_else(|| hex::encode(sha2::Sha256::digest(&tarball)));
    let file = format!("gasho-hub-{}.tar.gz", machine());
    let manifest = format!(
        "{{\"version\":\"{version}\",\"platforms\":{{\"{}\":{{\"file\":\"{file}\",\"sha256\":\"{sha}\",\"size\":{}}}}}}}",
        machine(),
        tarball.len()
    );
    let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    let port = listener.local_addr().unwrap().port();
    let asked = Arc::new(AtomicUsize::new(0));
    let counted = asked.clone();
    std::thread::spawn(move || {
        for c in listener.incoming() {
            let Ok(mut c) = c else { continue };
            let mut buf = [0u8; 4096];
            let n = c.read(&mut buf).unwrap_or(0);
            let req = String::from_utf8_lossy(&buf[..n]).into_owned();
            let path = req.split(' ').nth(1).unwrap_or("").to_owned();
            let (head, body): (String, Vec<u8>) = if path == format!("/hub/{version}/manifest.json") {
                ("200 OK".into(), manifest.clone().into_bytes())
            } else if path == format!("/hub/{version}/{file}") {
                (format!("302 Found\r\nLocation: /assets/{file}"), Vec::new())
            } else if path == format!("/assets/{file}") {
                counted.fetch_add(1, Ordering::SeqCst);
                ("200 OK".into(), tarball.clone())
            } else {
                ("404 Not Found".into(), Vec::new())
            };
            let _ = c.write_all(
                format!(
                    "HTTP/1.1 {head}\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
                    body.len()
                )
                .as_bytes(),
            );
            let _ = c.write_all(&body);
        }
    });
    (format!("http://127.0.0.1:{port}/hub"), asked)
}

/// A tarball of a release, as pack.ts makes it.
fn tarball(says: &str) -> Vec<u8> {
    let dir = tempfile::tempdir().unwrap();
    release_in(dir.path(), says, false, true);
    let out = dir.path().join("t.tar.gz");
    let ok = std::process::Command::new("tar")
        .arg("-czf")
        .arg(&out)
        .arg("-C")
        .arg(dir.path())
        .args(["gasho-hub", "web"])
        .status()
        .unwrap()
        .success();
    assert!(ok);
    std::fs::read(out).unwrap()
}

#[tokio::test]
async fn an_update_downloads_the_version_checks_it_holds_new_commands_and_switches_on_trial() {
    let s = setup();
    release_in(&version_dir(&s.layout, "1.0.0"), "1.0.0", false, true);
    switch_to(&s.layout, "1.0.0").unwrap();
    let (releases, asked) = serve_release("1.0.1", tarball("1.0.1"), None);
    let busy = Arc::new(AtomicUsize::new(3));
    let b = busy.clone();
    // Commands under way end one by one; the update waits for them.
    let mut r = updater(
        &s,
        Opts {
            releases,
            in_flight: Some(Box::new(move || {
                let n = b.load(Ordering::SeqCst);
                if n > 0 {
                    b.store(n - 1, Ordering::SeqCst);
                }
                n
            })),
            ..Opts::default()
        },
    );
    r.updater.load();
    assert_eq!(r.updater.start("1.0.1"), json!({ "ok": true }));
    assert_eq!(
        r.updater.start("1.0.2"),
        json!({ "ok": false, "error": "1.0.1 に更新している途中です。" })
    );
    assert_eq!(r.settled().await, Some(UPDATE_EXIT_CODE));
    assert_eq!(r.steps(), ["install", "check", "drain", "restart"]);
    assert_eq!(busy.load(Ordering::SeqCst), 0);
    // New commands stay refused until the process ends.
    assert_eq!(*r.holds.lock().unwrap(), [Some(HOLDING.to_owned())]);
    assert_eq!(asked.load(Ordering::SeqCst), 1);

    assert_eq!(current_version(&s.layout).as_deref(), Some("1.0.1"));
    assert_eq!(
        std::fs::read_link(&s.layout.current).unwrap(),
        Path::new("versions/1.0.1")
    );
    let trial = read_trial(&s.layout.trial_file).unwrap();
    assert_eq!(
        (trial.from.as_str(), trial.to.as_str(), trial.starts),
        ("1.0.0", "1.0.1", 0)
    );
    // As the TypeScript gasho-hub writes it.
    let text = std::fs::read_to_string(&s.layout.trial_file).unwrap();
    assert!(
        text.starts_with("{\n  \"from\": \"1.0.0\",\n  \"to\": \"1.0.1\",\n  \"at\": "),
        "{text}"
    );
    // The database as it was, kept aside; the copy it was checked on is gone; nothing half-done in versions.
    assert!(db_copy_before(&s.db, "1.0.1").exists());
    assert!(names(&s.layout.root).iter().all(|n| !n.starts_with(".check-db")));
    assert_eq!(names(&s.layout.versions), ["1.0.0", "1.0.1"]);
    assert!(whole_release(&version_dir(&s.layout, "1.0.1")));
}

#[tokio::test]
async fn a_version_on_trial_says_so_is_confirmed_and_then_removes_what_is_no_longer_needed() {
    let s = setup();
    for v in ["1.0.0", "1.0.1", "1.0.2"] {
        release_in(&version_dir(&s.layout, v), v, false, true);
    }
    switch_to(&s.layout, "1.0.2").unwrap();
    std::fs::write(
        &s.layout.trial_file,
        r#"{"from":"1.0.1","to":"1.0.2","at":1000,"starts":1}"#,
    )
    .unwrap();
    for v in ["1.0.1", "1.0.2"] {
        std::fs::write(db_copy_before(&s.db, v), "").unwrap();
    }
    std::fs::create_dir_all(s.layout.versions.join(".1.0.3-1-x")).unwrap();
    let r = updater(
        &s,
        Opts {
            version: "1.0.2",
            ..Opts::default()
        },
    );
    r.updater.load();
    assert!(r.updater.on_trial());
    let info = r.updater.info();
    assert_eq!(
        info["progress"],
        json!({ "version": "1.0.2", "step": "trial", "at": 1000 })
    );
    assert_eq!(info["previous"], "1.0.1");
    assert_eq!(info["installed"], json!(["1.0.0", "1.0.1"]));

    // Why it ends, for its next start; a stop is not a failure: the next start tries it again.
    r.updater.record_failure("listen EACCES");
    let last: Value = serde_json::from_str(&std::fs::read_to_string(&s.layout.last_error_file).unwrap()).unwrap();
    assert_eq!(last["message"], "listen EACCES");
    r.updater.stopped_on_trial();
    assert_eq!(read_trial(&s.layout.trial_file).unwrap().starts, 0);

    r.updater.confirm();
    assert!(!r.updater.on_trial());
    assert!(!s.layout.trial_file.exists());
    let record = read_record(&s.layout.update_file).unwrap();
    assert_eq!((record.from.as_str(), record.to.as_str()), ("1.0.1", "1.0.2"));
    let after = r.updater.info();
    assert!(after.get("progress").is_none());
    assert_eq!(after["previous"], "1.0.1");
    // The version to go back to stays; an older one goes, with what was left half done and the copies of the database
    // but the last.
    assert_eq!(names(&s.layout.versions), ["1.0.1", "1.0.2"]);
    assert!(!db_copy_before(&s.db, "1.0.1").exists());
    assert!(db_copy_before(&s.db, "1.0.2").exists());

    // Not on trial: nothing is written.
    assert!(!s.layout.last_error_file.exists());
    r.updater.record_failure("boom");
    assert!(!s.layout.last_error_file.exists());
}

#[tokio::test]
async fn going_back_to_the_typescript_version_before_downloads_nothing_and_goes_through_the_same_trial() {
    let s = setup();
    ts_version_in(&version_dir(&s.layout, "0.28.1"));
    // Its cli.js says its version through Node.js: a stand-in for node here.
    let node = s.root.join("node");
    std::fs::write(
        &node,
        "#!/bin/sh\ncase \"$2\" in version) echo 0.28.1 ;; check-db) echo ok ;; --check) echo ok ;; esac\n",
    )
    .unwrap();
    std::fs::set_permissions(&node, std::fs::Permissions::from_mode(0o755)).unwrap();
    std::fs::write(
        crate::install::ts_package_in(&version_dir(&s.layout, "0.28.1")).join("web/build.json"),
        "{}",
    )
    .unwrap();
    release_in(&version_dir(&s.layout, "1.0.0"), "1.0.0", false, true);
    switch_to(&s.layout, "1.0.0").unwrap();
    std::fs::write(&s.layout.update_file, r#"{"from":"0.28.1","to":"1.0.0","at":1}"#).unwrap();
    // The updater runs TypeScript versions with `node`: a stand-in.
    let node: &'static str = Box::leak(node.to_string_lossy().into_owned().into_boxed_str());
    let mut r = updater(
        &s,
        Opts {
            node,
            ..Opts::default()
        },
    );
    r.updater.load();
    assert_eq!(r.updater.info()["previous"], "0.28.1");
    assert_eq!(r.updater.info()["installed"], json!(["0.28.1"]));
    assert_eq!(r.updater.start("0.28.1"), json!({ "ok": true }));
    assert_eq!(r.settled().await, Some(UPDATE_EXIT_CODE));
    assert_eq!(current_version(&s.layout).as_deref(), Some("0.28.1"));
    let t = read_trial(&s.layout.trial_file).unwrap();
    assert_eq!((t.from.as_str(), t.to.as_str()), ("1.0.0", "0.28.1"));
    // The TypeScript launcher is put beside `current`, for the service's script.
    assert_eq!(
        std::fs::read_to_string(&s.layout.launcher).unwrap(),
        "// the launcher\n"
    );
}

#[tokio::test]
async fn an_update_that_fails_before_the_switch_changes_nothing_and_takes_new_commands_again() {
    struct Case {
        name: &'static str,
        says: &'static str,
        db_fails: bool,
        web: bool,
        busy: bool,
        sha: Option<String>,
        error: &'static str,
        held: bool,
        kept: bool,
    }
    let cases = [
        Case {
            name: "the download does not match",
            says: "1.0.1",
            db_fails: false,
            web: true,
            busy: false,
            sha: Some("0".repeat(64)),
            error: "の SHA-256 が manifest.json と合いません",
            held: false,
            kept: false,
        },
        Case {
            name: "it is another version",
            says: "9.9.9",
            db_fails: false,
            web: true,
            busy: false,
            sha: None,
            error: "入れた Gasho サーバーが 1.0.1 ではなく 9.9.9 でした。",
            held: false,
            kept: false,
        },
        Case {
            name: "its screen is missing",
            says: "1.0.1",
            db_fails: false,
            web: false,
            busy: false,
            sha: None,
            error: "gasho-hub と web/index.html がそろっていません",
            held: false,
            kept: false,
        },
        Case {
            name: "it cannot open the database",
            says: "1.0.1",
            db_fails: true,
            web: true,
            busy: false,
            sha: None,
            error: "1.0.1 では、データベース（の写し）を開けませんでした：no such column: x",
            held: false,
            kept: false,
        },
        Case {
            name: "commands under way do not end",
            says: "1.0.1",
            db_fails: false,
            web: true,
            busy: true,
            sha: None,
            error: "が 1 件、終わらなかったので、更新をやめました",
            held: true,
            kept: true,
        },
    ];
    for c in cases {
        let s = setup();
        release_in(&version_dir(&s.layout, "1.0.0"), "1.0.0", false, true);
        switch_to(&s.layout, "1.0.0").unwrap();
        let dir = tempfile::tempdir().unwrap();
        release_in(dir.path(), c.says, c.db_fails, c.web);
        if !c.web {
            std::fs::create_dir_all(dir.path().join("web")).unwrap();
        }
        let out = dir.path().join("t.tar.gz");
        std::process::Command::new("tar")
            .arg("-czf")
            .arg(&out)
            .arg("-C")
            .arg(dir.path())
            .args(["gasho-hub", "web"])
            .status()
            .unwrap();
        let (releases, _) = serve_release("1.0.1", std::fs::read(&out).unwrap(), c.sha);
        let busy = c.busy;
        let mut r = updater(
            &s,
            Opts {
                releases,
                in_flight: Some(Box::new(move || usize::from(busy))),
                ..Opts::default()
            },
        );
        r.updater.load();
        assert_eq!(r.updater.start("1.0.1"), json!({ "ok": true }), "{}", c.name);
        assert_eq!(r.settled().await, None, "{}", c.name);
        let info = r.updater.info();
        assert_eq!(info["failed"]["version"], "1.0.1", "{}", c.name);
        let error = info["failed"]["error"].as_str().unwrap();
        assert!(error.contains(c.error), "{}: {error}", c.name);
        assert!(info.get("progress").is_none(), "{}", c.name);
        let holds = r.holds.lock().unwrap().clone();
        let want: Vec<Option<String>> = if c.held {
            vec![Some(HOLDING.into()), None]
        } else {
            Vec::new()
        };
        assert_eq!(holds, want, "{}", c.name);
        assert_eq!(current_version(&s.layout).as_deref(), Some("1.0.0"), "{}", c.name);
        assert!(!s.layout.trial_file.exists(), "{}", c.name);
        assert!(!db_copy_before(&s.db, "1.0.1").exists(), "{}", c.name);
        // A version that did not pass its checks is gone; one that waited in vain is kept for the next try.
        let want = if c.kept { vec!["1.0.0", "1.0.1"] } else { vec!["1.0.0"] };
        assert_eq!(names(&s.layout.versions), want, "{}", c.name);
        assert!(
            names(&s.layout.root).iter().all(|n| !n.starts_with(".check-db")),
            "{}",
            c.name
        );
        // It can be tried again.
        assert_eq!(r.updater.start("1.0.1")["ok"], true, "{}", c.name);
        r.settled().await;
    }
}

#[tokio::test]
async fn an_update_to_a_rust_version_needs_the_service_s_file_that_starts_one() {
    let s = setup();
    release_in(&version_dir(&s.layout, "1.0.0"), "1.0.0", false, true);
    release_in(&version_dir(&s.layout, "1.0.1"), "1.0.1", false, true);
    switch_to(&s.layout, "1.0.0").unwrap();
    // The TypeScript gasho-hub's own file: node launcher.mjs start.
    std::fs::write(
        &s.service_file,
        format!(
            "[Service]\nExecStart=\"/usr/bin/node\" \"{}\" start\n",
            s.layout.launcher.display()
        ),
    )
    .unwrap();
    let mut r = updater(&s, Opts::default());
    r.updater.load();
    r.updater.start("1.0.1");
    assert_eq!(r.settled().await, None);
    let error = r.updater.info()["failed"]["error"].as_str().unwrap().to_owned();
    assert!(error.contains("TS 版の launcher では起動できない"), "{error}");
    assert!(error.contains(&install_command()), "{error}");
    // Installed before: kept.
    assert!(whole_release(&version_dir(&s.layout, "1.0.1")));
}

#[test]
fn a_typescript_version_that_is_not_there_is_not_downloaded() {
    let s = setup();
    let rt = tokio::runtime::Runtime::new().unwrap();
    let e = rt
        .block_on(install_version(&s.layout, "0.29.0", "node", "http://127.0.0.1:9/hub"))
        .unwrap_err();
    assert!(e.contains("TS 版（npm の 0.x）"), "{e}");
    let e = rt
        .block_on(install_version(&s.layout, "2.0.0", "node", "http://127.0.0.1:9/hub"))
        .unwrap_err();
    assert!(e.contains("1.x ではない"), "{e}");
}

#[test]
fn a_version_that_went_back_by_itself_says_why_for_a_week() {
    let s = setup();
    release_in(&version_dir(&s.layout, "1.0.0"), "1.0.0", false, true);
    switch_to(&s.layout, "1.0.0").unwrap();
    let now = 10_000_000_000;
    std::fs::write(
        &s.layout.rollback_file,
        format!(
            r#"{{"from":"1.0.1","to":"1.0.0","error":"listen EACCES","at":{}}}"#,
            now - 1000
        ),
    )
    .unwrap();
    let r = updater(
        &s,
        Opts {
            now: Some(Box::new(move || now)),
            ..Opts::default()
        },
    );
    r.updater.load();
    assert_eq!(
        r.updater.info()["rolledBack"],
        json!({ "from": "1.0.1", "to": "1.0.0", "at": now - 1000, "error": "listen EACCES" })
    );
    let later = updater(
        &s,
        Opts {
            now: Some(Box::new(move || now + 8 * 24 * 3_600_000)),
            ..Opts::default()
        },
    );
    later.updater.load();
    assert!(later.updater.info().get("rolledBack").is_none());
}

// ---- the start on trial (the TypeScript launcher's) ----

#[test]
fn a_start_counts_once_on_trial_and_goes_back_after_that() {
    let trial = Trial {
        from: "0.28.1".into(),
        to: "1.0.0".into(),
        at: 1,
        starts: 0,
    };
    assert_eq!(plan_start(None, Some("1.0.0"), "1.0.0"), StartPlan::Start);
    assert_eq!(
        plan_start(Some(trial.clone()), Some("0.28.1"), "1.0.0"),
        StartPlan::DropTrial
    );
    assert_eq!(
        plan_start(Some(trial.clone()), Some("1.0.0"), "1.0.1"),
        StartPlan::Start
    );
    assert_eq!(
        plan_start(Some(trial.clone()), Some("1.0.0"), "1.0.0"),
        StartPlan::Try(trial.clone())
    );
    let again = Trial { starts: 1, ..trial };
    assert_eq!(
        plan_start(Some(again.clone()), Some("1.0.0"), "1.0.0"),
        StartPlan::Rollback(again)
    );
}

#[test]
fn a_version_on_trial_that_ended_goes_back_to_the_typescript_one_with_why() {
    let s = setup();
    ts_version_in(&version_dir(&s.layout, "0.28.1"));
    release_in(&version_dir(&s.layout, "1.0.0"), "1.0.0", false, true);
    begin_trial(&s.layout, "0.28.1", "1.0.0", 5).unwrap();
    let logged = Mutex::new(Vec::<String>::new());
    let log = |l: &str| logged.lock().unwrap().push(l.to_owned());
    // The first start is counted.
    assert_eq!(start_on_trial(&s.layout, "1.0.0", &log, 10), None);
    assert_eq!(read_trial(&s.layout.trial_file).unwrap().starts, 1);
    record_failure(&s.layout, "1.0.0", "/api/health に答えませんでした", 11);
    // The next: back to the version before.
    assert_eq!(start_on_trial(&s.layout, "1.0.0", &log, 20), Some("0.28.1".into()));
    assert_eq!(current_version(&s.layout).as_deref(), Some("0.28.1"));
    let back = read_record(&s.layout.rollback_file).unwrap();
    assert_eq!(
        back,
        UpdateRecord {
            from: "1.0.0".into(),
            to: "0.28.1".into(),
            at: 20,
            error: Some("/api/health に答えませんでした".into())
        }
    );
    assert!(!s.layout.trial_file.exists() && !s.layout.last_error_file.exists());
    assert!(logged.lock().unwrap()[0].contains("went back to 0.28.1"));

    // Killed without a word: why says so.
    begin_trial(&s.layout, "0.28.1", "1.0.0", 30).unwrap();
    start_on_trial(&s.layout, "1.0.0", &log, 31);
    start_on_trial(&s.layout, "1.0.0", &log, 32);
    assert_eq!(
        read_record(&s.layout.rollback_file).unwrap().error.as_deref(),
        Some(ENDED_UNCONFIRMED)
    );

    // A stop on trial is not a failure; nor is a version not there to go back to.
    begin_trial(&s.layout, "0.28.1", "1.0.0", 40).unwrap();
    start_on_trial(&s.layout, "1.0.0", &log, 41);
    stopped_on_trial(&s.layout, "1.0.0");
    assert_eq!(start_on_trial(&s.layout, "1.0.0", &log, 42), None);
    std::fs::remove_dir_all(version_dir(&s.layout, "0.28.1")).unwrap();
    assert_eq!(start_on_trial(&s.layout, "1.0.0", &log, 43), None);
    assert_eq!(current_version(&s.layout).as_deref(), Some("1.0.0"));
    assert!(!s.layout.trial_file.exists());
}

#[test]
fn the_typescript_gasho_hubs_files_are_read_as_it_writes_them() {
    let s = setup();
    std::fs::create_dir_all(&s.layout.root).unwrap();
    // JSON.stringify(v, null, 2) of the TypeScript launcher, a number that is not whole, and a broken file.
    std::fs::write(
        &s.layout.trial_file,
        "{\n  \"from\": \"0.28.0\",\n  \"to\": \"0.28.1\",\n  \"at\": 1764000000000,\n  \"starts\": 1\n}\n",
    )
    .unwrap();
    assert_eq!(
        read_trial(&s.layout.trial_file),
        Some(Trial {
            from: "0.28.0".into(),
            to: "0.28.1".into(),
            at: 1_764_000_000_000,
            starts: 1
        })
    );
    std::fs::write(&s.layout.update_file, r#"{"from":"0.28.0","to":"0.28.1","at":1.5}"#).unwrap();
    assert_eq!(read_record(&s.layout.update_file).unwrap().at, 1);
    std::fs::write(&s.layout.trial_file, "{").unwrap();
    assert_eq!(read_trial(&s.layout.trial_file), None);
    std::fs::write(&s.layout.trial_file, r#"{"from":"latest","to":"0.28.1"}"#).unwrap();
    assert_eq!(read_trial(&s.layout.trial_file), None);
}

#[test]
fn after_going_back_the_start_of_the_version_before_keeps_the_copy_of_the_database_from_before_the_update() {
    let s = setup();
    release_in(&version_dir(&s.layout, "1.0.0"), "1.0.0", false, true);
    release_in(&version_dir(&s.layout, "1.1.0"), "1.1.0", false, true);
    // 1.0.0 → 1.1.0: the copy taken before the switch; 1.1.0 migrated hub.db, failed on trial and went back.
    std::fs::write(db_copy_before(&s.db, "1.1.0"), "before 1.1.0").unwrap();
    begin_trial(&s.layout, "1.0.0", "1.1.0", 1).unwrap();
    let log = |_: &str| {};
    assert_eq!(start_on_trial(&s.layout, "1.1.0", &log, 2), None);
    assert_eq!(start_on_trial(&s.layout, "1.1.0", &log, 3), Some("1.0.0".into()));
    // 1.0.0 starts, not on trial: what serve.rs does then.
    let r = updater(&s, Opts::default());
    r.updater.load();
    assert!(!r.updater.on_trial());
    r.updater.prune();
    assert_eq!(
        std::fs::read_to_string(db_copy_before(&s.db, "1.1.0")).unwrap(),
        "before 1.1.0"
    );
}

#[test]
fn a_confirm_keeps_the_copy_of_the_version_that_went_back_last() {
    let s = setup();
    for v in ["1.0.0", "1.1.0", "1.2.0"] {
        release_in(&version_dir(&s.layout, v), v, false, true);
        std::fs::write(db_copy_before(&s.db, v), v).unwrap();
    }
    std::fs::write(
        &s.layout.rollback_file,
        r#"{"from":"1.1.0","to":"1.0.0","error":"x","at":1}"#,
    )
    .unwrap();
    begin_trial(&s.layout, "1.0.0", "1.2.0", 2).unwrap();
    let r = updater(
        &s,
        Opts {
            version: "1.2.0",
            ..Opts::default()
        },
    );
    r.updater.load();
    r.updater.confirm();
    assert!(db_copy_before(&s.db, "1.2.0").exists());
    assert!(db_copy_before(&s.db, "1.1.0").exists());
    assert!(!db_copy_before(&s.db, "1.0.0").exists());
}

#[test]
fn current_is_never_switched_to_a_version_that_is_not_whole() {
    let s = setup();
    release_in(&version_dir(&s.layout, "1.0.0"), "1.0.0", false, true);
    switch_to(&s.layout, "1.0.0").unwrap();
    // Not there, and half put in place (gasho-hub that may not be run yet).
    assert!(switch_to(&s.layout, "1.0.1").is_err());
    let half = version_dir(&s.layout, "1.0.2");
    std::fs::create_dir_all(&half).unwrap();
    std::fs::write(half.join("gasho-hub"), "").unwrap();
    assert!(switch_to(&s.layout, "1.0.2").is_err());
    assert!(begin_trial(&s.layout, "1.0.0", "1.0.2", 1).is_err());
    assert!(!s.layout.trial_file.exists());
    assert_eq!(current_version(&s.layout).as_deref(), Some("1.0.0"));
    // The TypeScript one, by its cli.js.
    ts_version_in(&version_dir(&s.layout, "0.28.1"));
    switch_to(&s.layout, "0.28.1").unwrap();
    assert_eq!(current_version(&s.layout).as_deref(), Some("0.28.1"));
}
