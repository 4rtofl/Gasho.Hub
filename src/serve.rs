//! Starts gasho-hub: opens hub.db, boots the Laravel Rust application, and serves the relay and the files in front of
//! the router that `into_router()` returns.
use std::net::SocketAddr;

use crate::config::Config;

/// # Errors
///
/// When the database cannot be opened or migrated, the application cannot boot, or the address cannot be bound.
pub async fn start(config: Config) -> Result<(), String> {
    if let Some(parent) = config.db_file.parent() {
        std::fs::create_dir_all(parent).map_err(|e| format!("{}: {e}", parent.display()))?;
    }
    let app = crate::app::configure(&config.db_file).try_create().map_err(|e| e.to_string())?;
    let migrations = crate::app::migrations();
    app.scope(async || {
        let db = laravel::db::default_connection()?;
        crate::db::migrate(&db, &migrations).await
    })
    .await
    .map_err(|e| e.to_string())?;
    app.boot().await.map_err(|e| e.to_string())?;

    let router = crate::relay::routes().merge(crate::web::files()).merge(app.into_router());
    let address = format!("{}:{}", config.host, config.port);
    let listener = tokio::net::TcpListener::bind(&address).await.map_err(|e| format!("{address}: {e}"))?;
    let local = listener.local_addr().map_err(|e| e.to_string())?;
    log(&format!("gasho-hub {} listening on {local} (db: {})", crate::VERSION, config.db_file.display()));
    axum::serve(listener, router.into_make_service_with_connect_info::<SocketAddr>()).await.map_err(|e| e.to_string())
}

/// A line of the log. The service (systemd, launchd) adds the time.
pub fn log(line: &str) {
    eprintln!("[gasho-hub] {line}");
}
