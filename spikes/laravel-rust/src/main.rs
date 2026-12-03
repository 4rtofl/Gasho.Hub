//! A prototype of gasho-hub on Laravel Rust (Gasho.Hub#4, "2. 試作"). `serve` starts it the way the real one will: the
//! application boots first, then axum serves the WebSocket routes in front of the router that `into_router()` returns.
//! Any other command (such as `migrate`) goes to Laravel Rust's console.
use std::process::ExitCode;

mod app;
mod guard;
mod routes;
mod ws;

fn main() -> ExitCode {
    if std::env::args().nth(1).as_deref() == Some("serve") {
        return match tokio::runtime::Runtime::new() {
            Ok(runtime) => runtime.block_on(serve()),
            Err(e) => {
                eprintln!("{e}");
                ExitCode::FAILURE
            }
        };
    }
    app::configure().run()
}

async fn serve() -> ExitCode {
    let application = app::configure().create();
    if let Err(e) = application.boot().await {
        eprintln!("boot: {e}");
        return ExitCode::FAILURE;
    }
    let router = ws::routes().merge(application.into_router());
    let address = std::env::var("SPIKE_ADDR").unwrap_or_else(|_| "127.0.0.1:0".into());
    let listener = match tokio::net::TcpListener::bind(&address).await {
        Ok(l) => l,
        Err(e) => {
            eprintln!("bind {address}: {e}");
            return ExitCode::FAILURE;
        }
    };
    println!("listening on {}", listener.local_addr().map(|a| a.to_string()).unwrap_or_default());
    match axum::serve(listener, router).await {
        Ok(()) => ExitCode::SUCCESS,
        Err(e) => {
            eprintln!("{e}");
            ExitCode::FAILURE
        }
    }
}
