//! The WebSocket relay (`/ws/client`, `/ws/daemon`; hub.ts and the WebSocket part of server.ts of the TypeScript
//! gasho-hub, 4rtofl/Gasho 3cbef57), in plain axum: Laravel Rust offers WebSockets only as Reverb (the Pusher
//! protocol). It does not depend on Laravel Rust, so that leaving `into_router()` (Gasho.Hub#4, "決めること") would
//! change only serve.rs.
//!
//! Each connection is a task that reads and writes its socket; what it reads goes to the relay's one task (hub.rs),
//! which takes everything in turn and hands each connection what to send.
pub mod check;
pub mod hub;
pub mod plugins;

use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, OnceLock};
use std::time::Duration;

use axum::Router;
use axum::extract::ws::{CloseFrame, Message, WebSocket, WebSocketUpgrade};
use axum::http::{HeaderMap, header};
use axum::response::{IntoResponse, Response};
use axum::routing::any;
use futures_util::{SinkExt, StreamExt};
use serde_json::Value;
use tokio::sync::mpsc;

pub use hub::{Event, MediaAnswer, Out};

use crate::web::Web;

/// The largest message (ws's maxPayload in the TypeScript gasho-hub): 16 MB. Browsers send files with inputs (10 MB in
/// all, about 13.4 MB as base64).
pub const MAX_MESSAGE: usize = 16 * 1024 * 1024;
/// How often connections are pinged; one that did not answer the last ping is cut.
const HEARTBEAT: Duration = Duration::from_secs(30);

struct Relay {
    events: mpsc::UnboundedSender<Event>,
    web: Arc<Web>,
    next: AtomicU64,
}

static RELAY: OnceLock<Relay> = OnceLock::new();

/// Makes the relay's task, and what tells it of revoked devices, renamed machines and the catalog.
///
/// # Errors
///
/// When the database cannot be read.
pub async fn start(
    web: Arc<Web>,
    registry: Arc<crate::plugins::Registry>,
    catalog: Arc<crate::catalog::CatalogSource>,
    server: hub::ServerSource,
    push: crate::push::Push,
    latest: Option<Arc<crate::latest::LatestCheck>>,
) -> laravel::Result<()> {
    let (events, receiver) = mpsc::unbounded_channel();
    watch_web_build(server.web_dist.clone(), events.clone());
    let hub = hub::Hub::new(
        web.store.clone(),
        events.clone(),
        registry.clone(),
        catalog.clone(),
        server,
        push,
        latest.clone(),
    )
    .await?;
    tokio::spawn(hub.run(receiver));
    tokio::spawn({
        let events = events.clone();
        let mut devices = web.devices.subscribe();
        async move {
            loop {
                match devices.recv().await {
                    Ok(change) => {
                        let _ = events.send(Event::Device(change));
                    }
                    Err(tokio::sync::broadcast::error::RecvError::Lagged(_)) => {}
                    Err(tokio::sync::broadcast::error::RecvError::Closed) => break,
                }
            }
        }
    });
    tokio::spawn({
        let events = events.clone();
        let mut changes = catalog.changes.subscribe();
        async move {
            // Lagged too: something changed.
            while let Ok(()) | Err(tokio::sync::broadcast::error::RecvError::Lagged(_)) = changes.recv().await {
                let _ = events.send(Event::CatalogChanged);
            }
        }
    });
    tokio::spawn({
        let events = events.clone();
        let mut changes = registry.changes.subscribe();
        async move {
            // Lagged too: something changed.
            while let Ok(()) | Err(tokio::sync::broadcast::error::RecvError::Lagged(_)) = changes.recv().await {
                let _ = events.send(Event::PluginsChanged(registry.generation()));
            }
        }
    });
    if let Some(latest) = latest {
        let events = events.clone();
        let mut changes = latest.changes.subscribe();
        let known = latest.clone();
        tokio::spawn(async move {
            loop {
                match changes.recv().await {
                    Ok(v) => {
                        let _ = events.send(Event::Latest(v));
                    }
                    Err(tokio::sync::broadcast::error::RecvError::Lagged(_)) => {
                        let _ = events.send(Event::Latest(known.latest()));
                    }
                    Err(tokio::sync::broadcast::error::RecvError::Closed) => break,
                }
            }
        });
        latest.start();
    }
    // Devices revoked from the command line (another process) are found here.
    tokio::spawn({
        let events = events.clone();
        async move {
            let mut every = tokio::time::interval(HEARTBEAT);
            every.tick().await;
            loop {
                every.tick().await;
                let _ = events.send(Event::CheckRevocations);
            }
        }
    });
    let _ = RELAY.set(Relay {
        events,
        web,
        next: AtomicU64::new(1),
    });
    catalog.start();
    Ok(())
}

/// Tells the relay's task of something that happened outside it (the update: self_update.rs); nothing before it runs.
pub fn send(e: Event) {
    if let Some(relay) = RELAY.get() {
        let _ = relay.events.send(e);
    }
}

/// The commands under way, for an update to wait for.
pub fn in_flight() -> usize {
    hub::IN_FLIGHT.load(Ordering::Relaxed)
}

/// How long changes to the screen's folder are gathered before its build is read again (watchWebBuild's 300 ms).
const WEB_BUILD_SETTLE: Duration = Duration::from_millis(300);

/// Watches the screen's folder (watchWebBuild of the TypeScript gasho-hub's cli.ts): when its build.json says another
/// build (`npm run web:build`, an update), pages are told (`server`), and reload or say a new version is there. With no
/// folder there yet, nothing is watched: pages hear of a new screen when they connect again.
fn watch_web_build(web_dist: std::path::PathBuf, events: mpsc::UnboundedSender<Event>) {
    use notify::Watcher;
    let (changed, mut changes) = mpsc::unbounded_channel::<()>();
    let watcher = notify::recommended_watcher(move |_: notify::Result<notify::Event>| {
        let _ = changed.send(());
    });
    let Ok(mut watcher) = watcher else { return };
    if watcher.watch(&web_dist, notify::RecursiveMode::NonRecursive).is_err() {
        return;
    }
    tokio::spawn(async move {
        // Kept for as long as the folder is watched.
        let _watcher = watcher;
        let mut last = hub::web_build_of(&web_dist);
        while changes.recv().await.is_some() {
            // Gathers the changes that come within the settling time after one, as a timer restarted by each would.
            loop {
                match tokio::time::timeout(WEB_BUILD_SETTLE, changes.recv()).await {
                    Ok(Some(())) => continue,
                    Ok(None) => return,
                    Err(_) => break,
                }
            }
            let now = hub::web_build_of(&web_dist);
            if now != last {
                last = now;
                let _ = events.send(Event::WebBuildChanged);
            }
        }
    });
}

/// Part of a file Claude sent in a session, read from its working server (for `/media/`).
pub async fn media(machine: String, session_id: String, file: String, offset: i64, length: i64) -> MediaAnswer {
    let Some(relay) = RELAY.get() else {
        return MediaAnswer::Failed {
            status: 503,
            error: "starting".into(),
        };
    };
    let (done, answer) = tokio::sync::oneshot::channel();
    let _ = relay.events.send(Event::Media {
        machine,
        session_id,
        file,
        offset,
        length,
        done,
    });
    answer.await.unwrap_or(MediaAnswer::Failed {
        status: 503,
        error: "stopping".into(),
    })
}

pub fn routes() -> Router {
    Router::new()
        .route("/ws/daemon", any(daemon))
        .route("/ws/client", any(client))
        .fallback(any(|| async { forbidden() }))
}

fn forbidden() -> Response {
    (axum::http::StatusCode::FORBIDDEN, "").into_response()
}

async fn daemon(ws: WebSocketUpgrade) -> Response {
    ws.max_message_size(MAX_MESSAGE)
        .max_frame_size(MAX_MESSAGE)
        .on_upgrade(|socket| serve(socket, None))
}

async fn client(headers: HeaderMap, ws: WebSocketUpgrade) -> Response {
    // Cross-site WebSocket hijacking guard; the SameSite=Strict cookie is the main protection.
    if let Some(origin) = headers.get(header::ORIGIN) {
        let host = headers.get(header::HOST).and_then(|h| h.to_str().ok());
        let same = origin
            .to_str()
            .ok()
            .and_then(crate::web::url_host)
            .is_some_and(|o| Some(o.as_str()) == host);
        if !same {
            return forbidden();
        }
    }
    ws.max_message_size(MAX_MESSAGE)
        .max_frame_size(MAX_MESSAGE)
        .on_upgrade(move |socket| async move {
            let Some(relay) = RELAY.get() else { return };
            let device = relay.web.browser(&headers).await.ok().flatten();
            serve(socket, Some(device.map(|d| d.id))).await;
        })
}

/// A message as the TypeScript gasho-hub read it (`JSON.parse(String(data))`): binary frames too.
fn parse(data: &[u8]) -> Option<Value> {
    serde_json::from_str(&String::from_utf8_lossy(data)).ok()
}

/// Reads and writes a connection: `browser` is `None` for a gasho-daemon, `Some(None)` for a browser not registered.
async fn serve(socket: WebSocket, browser: Option<Option<String>>) {
    let Some(relay) = RELAY.get() else { return };
    let (mut tx, mut rx) = socket.split();
    if let Some(None) = browser {
        let _ = tx
            .send(close(hub::CLOSE_UNAUTHORIZED, "this browser is not registered"))
            .await;
        drain(&mut rx).await;
        return;
    }
    let conn = relay.next.fetch_add(1, Ordering::Relaxed);
    let (out, mut outs) = mpsc::unbounded_channel();
    let is_daemon = browser.is_none();
    let _ = relay.events.send(match browser {
        Some(Some(device)) => Event::ClientOpen { conn, device, out },
        _ => Event::DaemonOpen { conn, out },
    });
    let mut alive = true;
    let mut writing = true;
    let mut every = tokio::time::interval_at(tokio::time::Instant::now() + HEARTBEAT, HEARTBEAT);
    loop {
        tokio::select! {
            // What the relay has sent goes out before what is read next (a close among it).
            biased;
            o = outs.recv(), if writing => match o {
                Some((Out::Text(t), written)) => {
                    let _ = tx.send(Message::Text(t.into())).await;
                    if let Some(w) = written { let _ = w.send(()); }
                }
                Some((Out::Close(code, reason), written)) => {
                    let _ = tx.send(close(code, &reason)).await;
                    if let Some(w) = written { let _ = w.send(()); }
                    writing = false;
                }
                None => writing = false,
            },
            m = rx.next() => {
                let msg = match m {
                    None => break,
                    // The answer to its close is sent by the socket; it is flushed out before the connection ends.
                    Some(Ok(Message::Close(_))) => {
                        let _ = tx.flush().await;
                        drain(&mut rx).await;
                        break;
                    }
                    Some(Err(e)) => {
                        // A frame it cannot take: text that is not UTF-8, or one over the largest message.
                        let who = if is_daemon { "daemon" } else { "browser" };
                        let text = e.to_string();
                        crate::serve::log(&format!("{who} connection error: {text}"));
                        let code = if text.contains("UTF-8") || text.contains("utf-8") || text.contains("Utf8") { Some(1007) } else if text.contains("too long") || text.contains("too big") || text.contains("Space limit") { Some(1009) } else { None };
                        if let Some(code) = code {
                            let _ = tx.send(close(code, "")).await;
                            drain(&mut rx).await;
                        }
                        break;
                    }
                    Some(Ok(Message::Pong(_))) => { alive = true; continue; }
                    Some(Ok(Message::Ping(_))) => continue,
                    Some(Ok(Message::Text(t))) => parse(t.as_bytes()),
                    Some(Ok(Message::Binary(b))) => parse(&b),
                };
                if let Some(msg) = msg {
                    let _ = relay.events.send(if is_daemon { Event::DaemonMessage { conn, msg } } else { Event::ClientMessage { conn, msg } });
                }
            }
            _ = every.tick() => {
                if !alive {
                    break;
                }
                alive = false;
                let _ = tx.send(Message::Ping(Default::default())).await;
            }
        }
    }
    let _ = relay.events.send(if is_daemon {
        Event::DaemonClose { conn }
    } else {
        Event::ClientClose { conn }
    });
}

fn close(code: u16, reason: &str) -> Message {
    Message::Close(Some(CloseFrame {
        code,
        reason: reason.into(),
    }))
}

/// Waits for the other end to answer a close, for a while.
async fn drain(rx: &mut futures_util::stream::SplitStream<WebSocket>) {
    let _ = tokio::time::timeout(Duration::from_secs(5), async {
        while let Some(Ok(m)) = rx.next().await {
            if matches!(m, Message::Close(_)) {
                break;
            }
        }
    })
    .await;
}
