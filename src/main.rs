//! The command line of gasho-hub (cli.ts of the TypeScript gasho-hub, 4rtofl/Gasho 3cbef57): `start` (the default)
//! serves; `pair`, `devices` and `revoke` manage the registrations; `version` and `check-db` are what an update asks of
//! a version before it switches to it. `plugin` and `service` come with their parts of step 4 of Gasho.Hub#4.
use std::path::PathBuf;
use std::process::ExitCode;

use gasho_hub::store::Store;
use gasho_hub::{app, config, db, serve};

const USAGE: &str = "usage:
  gasho-hub start            start the Gasho server
  gasho-hub pair             issue a registration code (valid for 10 minutes, single use)
  gasho-hub devices          list registered browsers and working servers
  gasho-hub revoke <id>      revoke a registration (the server disconnects it within 30 s)
  gasho-hub version          print the version";

fn main() -> ExitCode {
    let args: Vec<String> = std::env::args().skip(1).collect();
    match args.first().map(String::as_str).unwrap_or("start") {
        "start" => run(async {
            let config = config::Config::from_env()?;
            serve::start(config).await
        }),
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
            println!("- working server: npx @4rtofl/gasho-daemon register --server http://<this server>:7740 --code <code>");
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
                println!("{}", if revoked { format!("revoked {id}") } else { format!("no active device {id}") });
                Ok(())
            }))
        }
        _ => {
            eprintln!("{USAGE}");
            ExitCode::from(2)
        }
    }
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
    chrono::Local.timestamp_millis_opt(ms).single().map_or_else(String::new, |t| t.format("%-m/%-d/%Y, %-I:%M:%S %p").to_string())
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
