//! The command line of gasho-hub. `start` (the default) serves; `version` and `check-db` are what an update asks of a
//! version before it switches to it. The other commands of the TypeScript gasho-hub (pair, devices, revoke, plugin,
//! service) come in step 4 of Gasho.Hub#4.
use std::path::PathBuf;
use std::process::ExitCode;

use gasho_hub::{app, config, db, serve};

const USAGE: &str = "usage: gasho-hub [start | version | check-db <file>]";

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
            let code = run(check_db(file));
            if code == ExitCode::SUCCESS {
                println!("ok");
            }
            code
        }
        _ => {
            eprintln!("{USAGE}");
            ExitCode::from(2)
        }
    }
}

async fn check_db(file: PathBuf) -> Result<(), String> {
    let app = app::configure(&file).try_create().map_err(|e| e.to_string())?;
    let migrations = app::migrations();
    app.scope(async || db::migrate(&laravel::db::default_connection()?, &migrations).await)
        .await
        .map(|_| ())
        .map_err(|e| e.to_string())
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
