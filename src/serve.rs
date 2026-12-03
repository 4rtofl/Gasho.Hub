//! Starts gasho-hub: opens hub.db, boots the Laravel Rust application, and serves, after the check of who may connect,
//! the relay (`/ws/`), the API (`/api/`, the router that `into_router()` returns) and the files (any other path).
use std::net::SocketAddr;

use axum::extract::{ConnectInfo, Request};
use axum::response::Response;
use tower::ServiceExt;

use crate::config::Config;
use crate::netallow::AllowList;
use crate::store::Store;
use crate::web::{self, Web};

/// # Errors
///
/// When the settings are wrong, the database cannot be opened or migrated, the application cannot boot, or the address
/// cannot be bound.
pub async fn start(config: Config) -> Result<(), String> {
    let allow = AllowList::new(&config.allow_nets)?;
    if let Some(parent) = config.db_file.parent() {
        std::fs::create_dir_all(parent).map_err(|e| format!("{}: {e}", parent.display()))?;
    }
    let app = crate::app::configure(&config.db_file).try_create().map_err(|e| e.to_string())?;
    let migrations = crate::app::migrations();
    let store = app
        .scope(async || {
            let db = laravel::db::default_connection()?;
            crate::db::migrate(&db, &migrations).await?;
            let store = Store::new(db);
            store.prune(crate::auth::now_ms()).await?;
            Ok::<_, laravel::Error>(store)
        })
        .await
        .map_err(|e| e.to_string())?;
    app.boot().await.map_err(|e| e.to_string())?;

    let web = Web::new(store.clone(), allow, config.web_dist.clone());
    web::install(web.clone());
    let devices = store.list_devices().await.map_err(|e| e.to_string())?;
    // Old events and notifications are forgotten every hour.
    tokio::spawn({
        let store = store.clone();
        async move {
            let mut every = tokio::time::interval(std::time::Duration::from_secs(3600));
            every.tick().await;
            loop {
                every.tick().await;
                if let Err(e) = store.prune(crate::auth::now_ms()).await {
                    log(&format!("cannot forget old rows: {e}"));
                }
            }
        }
    });

    let relay = crate::relay::routes();
    let api = app.into_router();
    let router = axum::Router::new().fallback(move |request: Request| {
        let (relay, api, web) = (relay.clone(), api.clone(), web.clone());
        async move { route(&web, relay, api, request).await }
    });

    let address = format!("{}:{}", config.host, config.port);
    let listener = tokio::net::TcpListener::bind(&address).await.map_err(|e| format!("{address}: {e}"))?;
    let local = listener.local_addr().map_err(|e| e.to_string())?;
    log(&format!("gasho-hub {} listening on {local} (db: {})", crate::VERSION, config.db_file.display()));
    log(&format!("allowed networks: {}", config.allow_nets.join(", ")));
    if devices.is_empty() {
        log("no devices are registered yet; run \"gasho-hub pair\" to get a code");
    }
    axum::serve(listener, router.into_make_service_with_connect_info::<SocketAddr>())
        .with_graceful_shutdown(async {
            let mut term = tokio::signal::unix::signal(tokio::signal::unix::SignalKind::terminate()).expect("SIGTERM");
            tokio::select! {
                _ = tokio::signal::ctrl_c() => {}
                _ = term.recv() => {}
            }
        })
        .await
        .map_err(|e| e.to_string())
}

/// Who may connect is checked first, for every request; then the path says which part answers.
async fn route(web: &Web, relay: axum::Router, api: axum::Router, request: Request) -> Response {
    let peer = request.extensions().get::<ConnectInfo<SocketAddr>>().map(|c| c.0.ip());
    if !peer.is_some_and(|ip| web.allow.allows(ip)) {
        refused(peer);
        return web::text(403, "forbidden");
    }
    let path = request.uri().path();
    let to = if path.starts_with("/ws/") {
        relay
    } else if path.starts_with("/api/") {
        api
    } else {
        return web::files(request).await;
    };
    to.oneshot(request).await.unwrap_or_else(|e| match e {})
}

/// Each address refused is logged once.
fn refused(peer: Option<std::net::IpAddr>) {
    static LOGGED: std::sync::Mutex<Vec<String>> = std::sync::Mutex::new(Vec::new());
    let a = peer.map_or_else(|| "unknown".to_owned(), |ip| crate::netallow::normalize(ip).to_string());
    let mut logged = LOGGED.lock().unwrap_or_else(std::sync::PoisonError::into_inner);
    if !logged.contains(&a) {
        log(&format!("refused a connection from {a} (not in GASHO_ALLOW_NETS)"));
        logged.push(a);
    }
}

/// A line of the log. The service (systemd, launchd) adds the time.
pub fn log(line: &str) {
    eprintln!("[gasho-hub] {line}");
}
