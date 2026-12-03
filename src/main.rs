//! The command line of gasho-hub (cli.ts of the TypeScript gasho-hub, 4rtofl/Gasho 3cbef57): `start` (the default)
//! serves; `pair`, `devices` and `revoke` manage the registrations; `version` and `check-db` are what an update asks of
//! a version before it switches to it; `plugin` adds, lists and removes the installed plugins; `install` (what install.sh
//! runs) and `service` keep it installed and running (installer.rs, Gasho.Hub#4 step 5).
use std::path::PathBuf;
use std::process::ExitCode;

use gasho_hub::store::Store;
use gasho_hub::{app, config, db, install, installer, self_update, serve, service as svc};

const USAGE: &str = "usage:
  gasho-hub install          install this release in a folder of its own and keep it running (a systemd user
                             service on Linux, a launchd agent on macOS), taking over from the version installed;
                             install.sh runs it
  gasho-hub start            start the Gasho server
  gasho-hub pair             issue a registration code (valid for 10 minutes, single use)
  gasho-hub devices          list registered browsers and working servers
  gasho-hub revoke <id>      revoke a registration (the server disconnects it within 30 s)
  gasho-hub plugin add <folder>          install a plugin (a built dist/ folder), replacing one with its id
  gasho-hub plugin add --link <folder>   install it as a link, for a plugin being developed (hot reload)
  gasho-hub plugin list                  list the installed plugins
  gasho-hub plugin remove <id>           remove a plugin, and the settings the Gasho server keeps for it
  gasho-hub service install  write the file that keeps the installed version running again, and restart it
  gasho-hub service print    print the file that keeps the Gasho server running
  gasho-hub service use <version>   switch to another version, on trial as an update is
  gasho-hub version          print the version
The running Gasho server picks up added, changed and removed plugins at once (GASHO_PLUGINS_DIR). The plugins of
GashoPlugins (GASHO_PLUGIN_REPO) are added from the plugins screen instead. Settings such as GASHO_HUB_PORT go in
hub.env (GASHO_HUB_ENV, or ~/.config/gasho/hub.env; NAME=value per line).";

fn main() -> ExitCode {
    // The Gasho server's own settings, read by every command; a value set in the shell wins (GASHO_HUB_ENV=off: not
    // read).
    config::load_env_file();
    let args: Vec<String> = std::env::args().skip(1).collect();
    match args.first().map(String::as_str).unwrap_or("start") {
        "start" => start(),
        "install" => {
            let layout = install::layout_of();
            match tokio::runtime::Runtime::new()
                .map_err(|e| e.to_string())
                .and_then(|rt| rt.block_on(installer::install(&args[1..], &layout)))
            {
                Ok(code) => ExitCode::from(code),
                Err(e) => {
                    eprintln!("{e}");
                    ExitCode::FAILURE
                }
            }
        }
        "service" => service(&args[1..]),
        "version" => {
            println!("{}", gasho_hub::VERSION);
            ExitCode::SUCCESS
        }
        "check-db" => {
            // An update checks that this version opens (and migrates) a copy of the database.
            let Some(file) = args.get(1).map(PathBuf::from) else {
                eprintln!("usage: gasho-hub check-db <file>");
                return ExitCode::from(2);
            };
            let code = run(with_store(file, async |_| Ok(())));
            if code == ExitCode::SUCCESS {
                println!("ok");
            }
            code
        }
        "pair" => run(with_store(config::db_file(), async |store| {
            let p = store.create_pairing_code("cli", gasho_hub::auth::now_ms()).await?;
            println!("registration code: {}", p.code);
            println!("valid until {} (single use)", local_time(p.expires_at));
            println!("- browser: open the Gasho server and enter the code");
            println!(
                "- working server: npx @4rtofl/gasho-daemon register --server http://<this server>:7740 --code <code>"
            );
            Ok(())
        })),
        "devices" => run(with_store(config::db_file(), async |store| {
            for d in store.list_devices().await? {
                let seen = d.last_seen_at.map_or_else(|| "never".to_owned(), local_time);
                println!("{}  {:<7}  {}  (last seen: {seen})", d.id, d.kind.as_str(), d.name);
            }
            Ok(())
        })),
        "revoke" => {
            let Some(id) = args.get(1).cloned() else {
                eprintln!("{USAGE}");
                return ExitCode::from(2);
            };
            // The running Gasho server notices within 30 s and disconnects it.
            run(with_store(config::db_file(), async move |store| {
                let revoked = store.revoke_device(&id, gasho_hub::auth::now_ms()).await?;
                println!(
                    "{}",
                    if revoked {
                        format!("revoked {id}")
                    } else {
                        format!("no active device {id}")
                    }
                );
                Ok(())
            }))
        }
        "plugin" => plugin(&args[1..]),
        _ => {
            eprintln!("{USAGE}");
            ExitCode::from(2)
        }
    }
}

/// `start`: as the service, a version on trial that ended before it was confirmed goes back first (before anything
/// else, so that one that fails as it starts still goes back); then the Gasho server.
fn start() -> ExitCode {
    let layout = install::layout_of();
    let install = install::this_install(&layout);
    let service = svc::run_as_service();
    let managed = matches!(install, install::Install::Managed { .. });
    if managed
        && service
        && self_update::start_on_trial(&layout, gasho_hub::VERSION, &serve::log, self_update::now_ms()).is_some()
    {
        return ExitCode::from(self_update::UPDATE_EXIT_CODE as u8);
    }
    let service_file = svc::service_file(&install::home_dir()).filter(|_| managed);
    let setup = self_update::UpdateSetup {
        install,
        layout,
        service,
        service_file,
    };
    run(async {
        let config = config::Config::from_env()?;
        serve::start(config, setup).await
    })
}

/// `service install|print|use`.
fn service(args: &[String]) -> ExitCode {
    let layout = install::layout_of();
    let how = install::this_install(&layout);
    let result = match args.first().map(String::as_str) {
        Some("install") => installer::service_install(&how, &layout),
        Some("print") => installer::service_print(&how, &layout).map(|t| print!("{t}")),
        Some("use") => tokio::runtime::Runtime::new()
            .map_err(|e| e.to_string())
            .and_then(|rt| rt.block_on(installer::service_use(args.get(1).map(String::as_str), &layout))),
        _ => Err(USAGE.into()),
    };
    match result {
        Ok(()) => ExitCode::SUCCESS,
        Err(e) => {
            eprintln!("{e}");
            ExitCode::FAILURE
        }
    }
}

/// `plugin add|list|remove`: changes the plugins folder; a running Gasho server notices at once.
fn plugin(args: &[String]) -> ExitCode {
    use gasho_hub::plugins::{read_plugin_folder, remove_plugin_folder, swap_plugin_folder};
    let dir = config::plugins_dir();
    let fail = |message: &str| {
        eprintln!("{message}");
        ExitCode::FAILURE
    };
    let value = |m: &serde_json::Value, k: &str| {
        m.get(k)
            .and_then(serde_json::Value::as_str)
            .unwrap_or_default()
            .to_owned()
    };
    match args.first().map(String::as_str) {
        Some("add") => {
            let link = args[1..].iter().any(|a| a == "--link");
            let Some(source) = args[1..].iter().find(|a| !a.starts_with("--")) else {
                return fail(USAGE);
            };
            let from = resolve(source);
            let read = match read_plugin_folder(&from, None) {
                Ok(read) => read,
                Err(e) => return fail(&format!("{}: {e}", from.display())),
            };
            let (id, name, version) = (
                value(&read.manifest, "id"),
                value(&read.manifest, "name"),
                value(&read.manifest, "version"),
            );
            let target = dir.join(&id);
            let added = (|| -> std::io::Result<String> {
                std::fs::create_dir_all(&dir)?;
                // Built aside and then swapped in, so that the Gasho server never reads a half-copied plugin.
                let tmp = dir.join(format!(".{id}-{}", std::process::id()));
                let _ = std::fs::remove_dir_all(&tmp).or_else(|_| std::fs::remove_file(&tmp));
                let real = std::fs::canonicalize(&from)?;
                if link {
                    std::os::unix::fs::symlink(&real, &tmp)?;
                } else {
                    copy_folder(&from, &tmp)?;
                }
                swap_plugin_folder(&dir, &id, &tmp)?;
                Ok(real.display().to_string())
            })();
            match added {
                Ok(real) if link => println!("linked {name} {version} ({id}) in {} -> {real}", target.display()),
                Ok(_) => println!("installed {name} {version} ({id}) in {}", target.display()),
                Err(e) => return fail(&e.to_string()),
            }
            ExitCode::SUCCESS
        }
        Some("list") => {
            let mut names: Vec<String> = std::fs::read_dir(&dir)
                .map(|r| {
                    r.filter_map(Result::ok)
                        .map(|d| d.file_name().to_string_lossy().into_owned())
                        .filter(|n| !n.starts_with('.'))
                        .collect()
                })
                .unwrap_or_default();
            names.sort();
            if names.is_empty() {
                println!("no plugins in {}", dir.display());
            }
            for n in names {
                let folder = dir.join(&n);
                let linked = std::fs::symlink_metadata(&folder).is_ok_and(|m| m.file_type().is_symlink());
                let real = std::fs::canonicalize(&folder).ok();
                let what = match real.as_ref().map(|r| read_plugin_folder(r, Some(&n))) {
                    None => "error: the link points nowhere".to_owned(),
                    Some(Err(e)) => format!("error: {e}"),
                    Some(Ok(read)) => format!(
                        "{} {} ({})",
                        value(&read.manifest, "name"),
                        value(&read.manifest, "version"),
                        read.hash
                    ),
                };
                let to = real.map_or_else(|| "?".to_owned(), |r| r.display().to_string());
                println!(
                    "{n:<20} {what}{}",
                    if linked {
                        format!("  [link -> {to}]")
                    } else {
                        String::new()
                    }
                );
            }
            ExitCode::SUCCESS
        }
        Some("remove") => {
            let Some(id) = args
                .get(1)
                .filter(|id| !id.is_empty() && !id.contains('/') && !id.starts_with('.'))
                .cloned()
            else {
                return fail(USAGE);
            };
            match remove_plugin_folder(&dir, &id) {
                Ok(true) => {}
                Ok(false) => return fail(&format!("no plugin {id} in {}", dir.display())),
                Err(e) => return fail(&e.to_string()),
            }
            let code = run(with_store(config::db_file(), async |store| {
                store.forget_plugin(&id).await
            }));
            if code == ExitCode::SUCCESS {
                println!("removed {id}");
            }
            code
        }
        _ => fail(USAGE),
    }
}

/// `path.resolve(p)`: absolute, with "." and ".." taken out as written (links are not followed).
fn resolve(p: &str) -> PathBuf {
    use std::path::Component;
    let joined = std::env::current_dir().unwrap_or_default().join(p);
    let mut out = PathBuf::from("/");
    for c in joined.components() {
        match c {
            Component::ParentDir => {
                out.pop();
            }
            Component::Normal(n) => out.push(n),
            _ => {}
        }
    }
    out
}

/// Copies a folder, the files links point at included (`fs.cp` with `dereference`).
fn copy_folder(from: &std::path::Path, to: &std::path::Path) -> std::io::Result<()> {
    std::fs::create_dir_all(to)?;
    for d in std::fs::read_dir(from)? {
        let d = d?;
        let target = to.join(d.file_name());
        if std::fs::metadata(d.path())?.is_dir() {
            copy_folder(&d.path(), &target)?;
        } else {
            std::fs::copy(d.path(), &target)?;
        }
    }
    Ok(())
}

/// Runs `work` on hub.db at `file`, opened (and migrated) as the Gasho server opens it.
async fn with_store(file: PathBuf, work: impl AsyncFnOnce(Store) -> laravel::Result<()>) -> Result<(), String> {
    if let Some(parent) = file.parent().filter(|p| !p.as_os_str().is_empty()) {
        std::fs::create_dir_all(parent).map_err(|e| format!("{}: {e}", parent.display()))?;
    }
    let app = app::configure(&file).try_create().map_err(|e| e.to_string())?;
    let migrations = app::migrations();
    app.scope(async || {
        let connection = laravel::db::default_connection()?;
        db::migrate(&connection, &migrations).await?;
        work(Store::new(connection)).await
    })
    .await
    .map_err(|e| e.to_string())
}

/// A time as `Date.prototype.toLocaleString()` writes it in en-US: "12/3/2026, 3:04:05 PM".
fn local_time(ms: i64) -> String {
    use chrono::TimeZone;
    chrono::Local
        .timestamp_millis_opt(ms)
        .single()
        .map_or_else(String::new, |t| t.format("%-m/%-d/%Y, %-I:%M:%S %p").to_string())
}

/// Runs `work` on a runtime of its own; prints what failed and ends with 1.
fn run(work: impl Future<Output = Result<(), String>>) -> ExitCode {
    let result = match tokio::runtime::Runtime::new() {
        Ok(runtime) => runtime.block_on(work),
        Err(e) => Err(e.to_string()),
    };
    match result {
        Ok(()) => ExitCode::SUCCESS,
        Err(e) => {
            serve::log(&e);
            ExitCode::FAILURE
        }
    }
}
