//! Starts gasho-hub: opens hub.db, boots the Laravel Rust application, and serves, after the check of who may connect,
//! the relay (`/ws/`), the API (`/api/`, the router that `into_router()` returns) and the files (any other path).
use std::net::SocketAddr;
use std::sync::Arc;

use axum::extract::{ConnectInfo, Request};
use axum::response::Response;
use tower::ServiceExt;

use std::sync::OnceLock;

use laravel::db::AnyConnection;

use crate::catalog::{CatalogSource, DEFAULT_PLUGIN_REPO};
use crate::config::Config;
use crate::netallow::AllowList;
use crate::self_update::{UpdateSetup, Updater, UpdaterOptions};
use crate::store::Store;
use crate::timers::Timers;
use crate::web::{self, Web};

/// The update of this Gasho server (self_update.rs): how it was installed, and the database it copies.
fn updater(config: &Config, setup: UpdateSetup, db: Arc<OnceLock<AnyConnection>>) -> Arc<Updater> {
    let copy_db: crate::self_update::CopyDb = Arc::new(move |to| {
        let db = db.get().cloned();
        Box::pin(async move {
            let db = db.ok_or("the database is not open yet")?;
            crate::db::copy_to(&db, &to).await.map_err(|e| e.to_string())
        })
    });
    Updater::new(UpdaterOptions {
        setup,
        version: crate::VERSION.into(),
        node: crate::service::service_node(),
        releases: crate::install::releases_base(),
        db_file: config.db_file.clone(),
        copy_db,
        in_flight: Box::new(crate::relay::in_flight),
        hold: Box::new(|why| crate::relay::send(crate::relay::Event::Hold(why))),
        changed: Box::new(|| crate::relay::send(crate::relay::Event::ServerChanged)),
        exit: Box::new(|code| std::process::exit(code)),
        drain: crate::self_update::DRAIN,
        poll: crate::self_update::DRAIN_POLL,
        now: Box::new(crate::self_update::now_ms),
    })
}

/// Serves until stopped. A version on trial (started by an update) is confirmed once it has been up for a while with
/// its checks passed; when it fails to start, why is kept for the version before (self_update.rs).
///
/// # Errors
///
/// When the settings are wrong, the database cannot be opened or migrated, the application cannot boot, or the address
/// cannot be bound.
pub async fn start(config: Config, setup: UpdateSetup) -> Result<(), String> {
    let db = Arc::new(OnceLock::new());
    let updater = updater(&config, setup, db.clone());
    updater.load();
    let on_trial = updater.on_trial();
    let result = serve(config, updater.clone(), db, on_trial).await;
    match &result {
        // Another Gasho server on the port (the one being replaced, still running) is not a failure of this version:
        // the service tries again.
        Err(Failure::PortInUse(_)) => updater.stopped_on_trial(),
        Err(Failure::Other(e)) => updater.record_failure(e),
        Ok(()) => updater.stopped_on_trial(),
    }
    result.map_err(|e| match e {
        Failure::PortInUse(e) | Failure::Other(e) => e,
    })
}

enum Failure {
    PortInUse(String),
    Other(String),
}

impl From<String> for Failure {
    fn from(e: String) -> Self {
        Self::Other(e)
    }
}

/// How a version on trial checks itself before it is confirmed: it answers, and its screen is there.
async fn self_check(config: &Config) -> Result<(), String> {
    use tokio::io::{AsyncReadExt, AsyncWriteExt};
    let host = match config.host.as_str() {
        "0.0.0.0" | "" => "127.0.0.1",
        "::" => "::1",
        h => h,
    };
    // Any answer counts: a narrow GASHO_ALLOW_NETS answers 403 to the loopback.
    let asked = tokio::time::timeout(std::time::Duration::from_secs(10), async {
        let mut c = tokio::net::TcpStream::connect((host, config.port)).await?;
        c.write_all(b"GET /api/health HTTP/1.0\r\nHost: localhost\r\n\r\n")
            .await?;
        let mut head = [0u8; 12];
        c.read_exact(&mut head).await?;
        if head.starts_with(b"HTTP/") {
            Ok(())
        } else {
            Err(std::io::Error::other("not an HTTP answer"))
        }
    })
    .await;
    match asked {
        Ok(Ok(())) => {}
        Ok(Err(e)) => return Err(format!("/api/health に答えませんでした：{e}")),
        Err(_) => return Err("/api/health に答えませんでした：時間切れ".into()),
    }
    let index = config.web_dist.join("index.html");
    if !index.is_file() {
        return Err(format!("画面（{}）がありません。", index.display()));
    }
    Ok(())
}

async fn serve(
    config: Config,
    updater: Arc<Updater>,
    db_cell: Arc<OnceLock<AnyConnection>>,
    on_trial: bool,
) -> Result<(), Failure> {
    // For the checks of the trial (scripts/check-install.sh, check-update.sh): the version named fails as it starts,
    // so that it goes back to the one before.
    if std::env::var("GASHO_HUB_FAIL_ON_START").is_ok_and(|v| v == crate::VERSION) {
        return Err(format!("GASHO_HUB_FAIL_ON_START={}: stopped as told", crate::VERSION).into());
    }
    let allow = AllowList::new(&config.allow_nets)?;
    // Before the database: another Gasho server on the port (the one being replaced, still running) is not a failure
    // of this version; the service tries again.
    let listener = bind(&config.host, config.port).await?;
    if let Some(parent) = config.db_file.parent() {
        std::fs::create_dir_all(parent).map_err(|e| format!("{}: {e}", parent.display()))?;
    }
    let timers = Arc::new(Timers::default());
    let app = crate::app::serving(&config.db_file, allow, config.web_dist.clone())
        .with_schedule({
            let timers = timers.clone();
            move |schedule, _| crate::timers::define(schedule, &timers)
        })
        .try_create()
        .map_err(|e| e.to_string())?;
    let migrations = crate::app::migrations();
    let store = app
        .scope(async || {
            let db = laravel::db::default_connection()?;
            crate::db::migrate(&db, &migrations).await?;
            let _ = db_cell.set(db.clone());
            let store = Store::new(db);
            store.prune(crate::auth::now_ms()).await?;
            Ok::<_, laravel::Error>(store)
        })
        .await
        .map_err(|e| e.to_string())?;
    app.boot().await.map_err(|e| e.to_string())?;

    let web: Arc<Web> = app
        .scope(async || laravel::resolve::<Arc<Web>>().await.map(|w| Arc::clone(&*w)))
        .await
        .map_err(|e| e.to_string())?;
    web::install(web.clone());
    let devices = store.list_devices().await.map_err(|e| e.to_string())?;
    // Old events and notifications are forgotten every hour (forgotten once above, as the server started).
    timers.prune.start({
        let store = store.clone();
        move || {
            let store = store.clone();
            async move {
                if let Err(e) = store.prune(crate::auth::now_ms()).await {
                    log(&format!("cannot forget old rows: {e}"));
                }
            }
        }
    });

    let catalog = Arc::new(CatalogSource::new(
        &std::env::var("GASHO_PLUGIN_REPO")
            .ok()
            .filter(|r| !r.is_empty())
            .unwrap_or_else(|| DEFAULT_PLUGIN_REPO.to_owned()),
        &std::env::var("GASHO_GH_BIN")
            .ok()
            .filter(|g| !g.is_empty())
            .unwrap_or_else(|| "gh".to_owned()),
    ));
    let subject = std::env::var("GASHO_VAPID_SUBJECT")
        .ok()
        .filter(|s| !s.is_empty())
        .unwrap_or_else(|| crate::push::DEFAULT_VAPID_SUBJECT.to_owned());
    let context = app.scope(async || laravel::context::Context::current()).await;
    let push = crate::push::Push::new(store.clone(), subject)
        .await
        .map_err(|e| e.to_string())?
        .in_context(context.clone());
    // The latest published versions, from gasho.4rtofl.org (GASHO_LATEST_CHECK=off: not looked up).
    let latest = (std::env::var("GASHO_LATEST_CHECK").as_deref() != Ok("off"))
        .then(|| crate::latest::LatestCheck::new(crate::latest::releases_lookup(context)));
    let server = crate::relay::hub::ServerSource {
        web_dist: config.web_dist.clone(),
        updater: Some(updater.clone()),
    };
    let registry = crate::plugins::Registry::new(config.plugins_dir.clone(), config.plugin_cache_dir.clone());
    registry.start().await;
    crate::plugins::set_registry(registry.clone());
    crate::relay::start(web.clone(), registry, catalog.clone(), server, push, latest.clone())
        .await
        .map_err(|e| e.to_string())?;
    // Read once as the relay started (relay/mod.rs); again every interval from now.
    timers.catalog.start(move || {
        let catalog = catalog.clone();
        async move { catalog.read(0).await }
    });
    if let Some(latest) = latest {
        timers.latest.start(move || {
            let latest = latest.clone();
            async move { latest.check(false).await }
        });
    }
    crate::timers::drive(app.clone());

    let relay = crate::relay::routes();
    let api = app.into_router();
    let router = axum::Router::new().fallback(move |request: Request| {
        let (relay, api, web) = (relay.clone(), api.clone(), web.clone());
        async move { route(&web, relay, api, request).await }
    });

    let local = listener.local_addr().map_err(|e| e.to_string())?;
    log(&format!(
        "gasho-hub {} listening on {local} (db: {})",
        crate::VERSION,
        config.db_file.display()
    ));
    log(&format!("allowed networks: {}", config.allow_nets.join(", ")));
    if devices.is_empty() {
        log("no devices are registered yet; run \"gasho-hub pair\" to get a code");
    }
    if on_trial {
        // Confirmed once up for a while with its checks passed; else it ends, and its next start goes back.
        let trial_ms = crate::self_update::trial_ms_of(std::env::var("GASHO_HUB_PROBATION_MS").ok().as_deref());
        log(&format!("on trial: confirmed in {} s if all is well", trial_ms / 1000));
        let (updater, config) = (updater.clone(), config.clone());
        tokio::spawn(async move {
            tokio::time::sleep(std::time::Duration::from_millis(trial_ms.unsigned_abs())).await;
            match self_check(&config).await {
                Ok(()) => updater.confirm(),
                Err(e) => {
                    log(&format!("stopped: {e}"));
                    updater.record_failure(&e);
                    std::process::exit(1);
                }
            }
        });
    } else {
        updater.prune();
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
        .map_err(|e| Failure::Other(e.to_string()))
}

/// Listens on `host`:`port`. A port in use (another Gasho server, the one being replaced and still running) is said as
/// such, and is not a failure of this version on trial: the service tries again.
async fn bind(host: &str, port: u16) -> Result<tokio::net::TcpListener, Failure> {
    let address = format!("{host}:{port}");
    match tokio::net::TcpListener::bind(&address).await {
        Ok(l) => Ok(l),
        Err(e) if e.kind() == std::io::ErrorKind::AddrInUse => Err(Failure::PortInUse(format!(
            "port {port} on {host} is in use (another Gasho server?); trying again later"
        ))),
        Err(e) => Err(Failure::Other(format!("{address}: {e}"))),
    }
}

/// Who may connect is checked first, for every request; then the path says which part answers.
async fn route(web: &Web, relay: axum::Router, api: axum::Router, request: Request) -> Response {
    let peer = request.extensions().get::<ConnectInfo<SocketAddr>>().map(|c| c.0.ip());
    if !peer.is_some_and(|ip| web.allow.allows(ip)) {
        refused(peer);
        return web::text(403, "forbidden");
    }
    let path = request.uri().path();
    let upgrade = request.headers().get(axum::http::header::UPGRADE).is_some();
    let to = if upgrade {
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

#[cfg(test)]
mod tests {
    /// apps/hub/test/service.test.ts:186 (4rtofl/Gasho 3cbef57): a port counts as in use while something listens on it.
    #[tokio::test]
    async fn a_port_counts_as_in_use_while_something_listens_on_it() {
        let held = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let port = held.local_addr().unwrap().port();
        // Not a failure of a version on trial: the service tries again.
        let Err(super::Failure::PortInUse(said)) = super::bind("127.0.0.1", port).await else {
            panic!("the port in use was not said as such");
        };
        assert_eq!(
            said,
            format!("port {port} on 127.0.0.1 is in use (another Gasho server?); trying again later")
        );
        drop(held);
        assert!(super::bind("127.0.0.1", port).await.is_ok());
    }
}
