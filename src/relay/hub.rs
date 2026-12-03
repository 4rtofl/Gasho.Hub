//! The relay's state and what it does with each message (the Hub class of hub.ts of the TypeScript gasho-hub,
//! 4rtofl/Gasho 3cbef57). One task owns it and takes what happens one at a time, in the order it happened, as the
//! TypeScript gasho-hub's single thread did: so the messages go out in the same order.
use std::collections::{HashMap, HashSet};
use std::sync::Arc;
use std::time::Duration;

use indexmap::IndexMap;
use serde_json::{Map, Value, json};
use tokio::sync::{mpsc, oneshot};

use super::check::{self, AGENT_KINDS, MODELS, is_effort, is_model, version_at_least};
use super::plugins::PluginHub;
use crate::catalog::{CATALOG_MAX_AGE_MS, CatalogSource};
use crate::js::{self, finite, get, safe_integer, str, truthy};
use crate::notify::{NotificationGate, bounded_hook, notification_for};
use crate::plugins::Registry;
use crate::push::Push;
use crate::store::{DeviceKind, Store};
use crate::web::DeviceChange;

#[path = "hub_plugins.rs"]
mod hub_plugins;

pub type ConnId = u64;

/// What a connection's writer sends.
#[derive(Debug)]
pub enum Out {
    Text(String),
    Close(u16, String),
}

/// Where a connection's task takes what to send; it says when each is written, if asked.
pub type Sink = mpsc::UnboundedSender<(Out, Option<oneshot::Sender<()>>)>;

/// How long the relay waits for one message to be written before it goes on to the next.
const WRITE_WAIT: Duration = Duration::from_millis(200);

/// A part of a file Claude sent in a session, as its working server read it, or why there is none (an HTTP status).
#[derive(Debug)]
pub enum MediaAnswer {
    Part {
        mime: String,
        size: i64,
        mtime: i64,
        offset: i64,
        bytes: Vec<u8>,
    },
    Failed {
        status: u16,
        error: String,
    },
}

/// What happens, for the relay's task to take in turn.
pub enum Event {
    DaemonOpen {
        conn: ConnId,
        out: Sink,
    },
    DaemonMessage {
        conn: ConnId,
        msg: Value,
    },
    DaemonClose {
        conn: ConnId,
    },
    ClientOpen {
        conn: ConnId,
        device: String,
        out: Sink,
    },
    ClientMessage {
        conn: ConnId,
        msg: Value,
    },
    ClientClose {
        conn: ConnId,
    },
    Timer(Timer),
    Device(DeviceChange),
    CatalogChanged,
    /// The latest published versions changed (or a browser asked for them again).
    Latest(Value),
    CheckRevocations,
    /// The screen it serves was rebuilt (its build.json says another build): pages are told, to reload.
    WebBuildChanged,
    Media {
        machine: String,
        session_id: String,
        file: String,
        offset: i64,
        length: i64,
        done: oneshot::Sender<MediaAnswer>,
    },
    /// The registry read the plugins folder again (its generation).
    PluginsChanged(u64),
    /// An operation on plugins, done in a task of its own, to record.
    PluginAudit(Value),
    /// The update of the Gasho server holds new commands (with why), or takes them again (self_update.rs).
    Hold(Option<String>),
    /// The Gasho server's own state (its update) changed: browsers are told.
    ServerChanged,
    /// A plugin added, updated or removed (or not).
    PluginManaged {
        conn: ConnId,
        request_id: String,
        id: String,
        result: std::result::Result<(), String>,
    },
}

pub enum Timer {
    Request(String),
    Command(String),
    Media(String),
    Usage(String, u64),
    PluginCall(String),
}

pub const CLOSE_INVALID_CREDENTIALS: u16 = 4001;
pub const CLOSE_REPLACED: u16 = 4002;
pub const CLOSE_UNAUTHORIZED: u16 = 4401;

pub const MAX_MEDIA_PART: i64 = 1024 * 1024;
const REQUEST_TIMEOUT_MS: u64 = 15_000;
const LAUNCH_TIMEOUT_MS: u64 = 45_000;
const INPUT_TIMEOUT_MS: u64 = 150_000;
const FORK_TIMEOUT_MS: u64 = 90_000;
const RENAME_TIMEOUT_MS: u64 = 45_000;
const REMOVE_TIMEOUT_MS: u64 = 30_000;
const WORKTREE_REMOVE_TIMEOUT_MS: u64 = 150_000;
const CLONE_TIMEOUT_MS: u64 = 630_000;
const STOP_TIMEOUT_MS: u64 = 60_000;
pub const USAGE_WAIT_MS: u64 = 100_000;
pub const PRESENCE_TTL_MS: i64 = 60_000;

const DEFAULT_AGENT_KEY: &str = "default_agent";
const DEFAULT_EFFORT_KEY: &str = "default_effort";
const DEFAULT_MODEL_KEY: &str = "default_model";

const SESSION_ACTIONS_SINCE: (i64, i64) = (0, 9);
const FOLDER_ACTIONS_SINCE: (i64, i64) = (0, 10);
const FILES_SINCE: (i64, i64) = (0, 11);
const FILES_TOO_OLD: &str = "この working server の gasho-daemon は古いため、ファイルを扱えません。gasho-daemon を 0.11.0 以上に更新してください。";
pub const UPDATING: &str = "Gasho サーバーを更新しています。起動し直したら、もう一度試してください。";

/// The build of the screen in `web_dist` (its build.json's `build`), as the TypeScript gasho-hub's webBuildOf reads it.
pub fn web_build_of(web_dist: &std::path::Path) -> Option<String> {
    let text = std::fs::read_to_string(web_dist.join("build.json")).ok()?;
    let v: Value = serde_json::from_str(&text).ok()?;
    str(get(&v, "build"))
        .filter(|b| !b.is_empty() && js::len(b) <= 100)
        .map(str::to_owned)
}

/// The Gasho server itself for browsers: its version, plugin API, the build of the screen it serves, its update.
pub struct ServerSource {
    pub web_dist: std::path::PathBuf,
    /// Its update from Gasho (self_update.rs); None in the tests, where it says it cannot be updated as from a clone.
    pub updater: Option<std::sync::Arc<crate::self_update::Updater>>,
}

impl ServerSource {
    fn update_info(&self) -> Value {
        self.updater
            .as_ref()
            .map_or_else(crate::self_update::repo_info, |u| u.info())
    }

    /// The build of the screen it serves (web/build.json), to tell pages when it changed.
    fn web_build(&self) -> Option<String> {
        web_build_of(&self.web_dist)
    }

    pub fn info(&self) -> Value {
        js::object([
            ("version", Some(Value::from(crate::VERSION))),
            ("pluginApi", Some(Value::from(PLUGIN_API))),
            ("web", self.web_build().map(Value::from)),
            ("update", Some(self.update_info())),
        ])
    }

    fn update(&self, version: &str) -> Value {
        if let Some(u) = &self.updater {
            return u.start(version);
        }
        let info = self.update_info();
        json!({ "ok": false, "error": info.get("reason").cloned().unwrap_or_else(|| Value::from("Gasho からは更新できません。")) })
    }
}

/// The commands under way (waiting for a working server's answer) and the plugin calls and changes: an update waits
/// for them (Hub.inFlight).
pub static IN_FLIGHT: std::sync::atomic::AtomicUsize = std::sync::atomic::AtomicUsize::new(0);

/// The plugin API this Gasho server gives (plugins.ts).
pub const PLUGIN_API: &str = "1.21";

enum RequestKind {
    Transcript,
    Graph,
    Dir,
    File,
}

struct PendingRequest {
    kind: RequestKind,
    client: ConnId,
    machine: Value,
    session_id: Value,
    repo: Option<Value>,
    path: Option<Value>,
}

struct PendingCommand {
    client: ConnId,
    client_request_id: Value,
    machine: Value,
}

struct PendingMedia {
    machine: String,
    offset: i64,
    length: i64,
    done: oneshot::Sender<MediaAnswer>,
}

struct DaemonConn {
    out: Sink,
    machine_id: Option<String>,
}

struct ClientConn {
    out: Sink,
    device_id: String,
}

pub struct Hub {
    store: Store,
    events: mpsc::UnboundedSender<Event>,
    machines: IndexMap<String, Map<String, Value>>,
    memory: IndexMap<String, Value>,
    usage: IndexMap<String, Value>,
    usage_reads: HashMap<String, u64>,
    usage_answered: HashMap<String, i64>,
    tell_token_days: HashSet<String>,
    /// Connected gasho-daemons by machine.
    daemons: HashMap<String, ConnId>,
    daemon_conns: HashMap<ConnId, DaemonConn>,
    clients: IndexMap<ConnId, ClientConn>,
    pending: HashMap<String, PendingRequest>,
    commands: HashMap<String, PendingCommand>,
    media_parts: HashMap<String, PendingMedia>,
    plugins: PluginHub,
    registry: Arc<Registry>,
    catalog: Arc<CatalogSource>,
    server: ServerSource,
    holding: Option<String>,
    push: Push,
    /// The latest published versions; None when they are not looked up (GASHO_LATEST_CHECK=off).
    latest: Option<Arc<crate::latest::LatestCheck>>,
    presence: HashMap<ConnId, (bool, i64)>,
    gate: NotificationGate,
    timers: u64,
    outbox: std::sync::Mutex<Vec<(Sink, Out)>>,
}

fn now() -> i64 {
    crate::auth::now_ms()
}

fn uuid() -> String {
    uuid::Uuid::new_v4().to_string()
}

type Result<T> = laravel::Result<T>;

impl Hub {
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn new(
        store: Store,
        events: mpsc::UnboundedSender<Event>,
        registry: Arc<Registry>,
        catalog: Arc<CatalogSource>,
        server: ServerSource,
        push: Push,
        latest: Option<Arc<crate::latest::LatestCheck>>,
    ) -> Result<Self> {
        let mut machines = IndexMap::new();
        for m in store.load_machines().await? {
            let id = m.get("id").and_then(Value::as_str).unwrap_or_default().to_owned();
            machines.insert(id, m);
        }
        Ok(Self {
            store,
            events,
            machines,
            memory: IndexMap::new(),
            usage: IndexMap::new(),
            usage_reads: HashMap::new(),
            usage_answered: HashMap::new(),
            tell_token_days: HashSet::new(),
            daemons: HashMap::new(),
            daemon_conns: HashMap::new(),
            clients: IndexMap::new(),
            pending: HashMap::new(),
            commands: HashMap::new(),
            media_parts: HashMap::new(),
            plugins: PluginHub {
                generation: registry.generation(),
                ..PluginHub::default()
            },
            registry,
            catalog,
            server,
            holding: None,
            push,
            latest,
            presence: HashMap::new(),
            gate: NotificationGate::default(),
            timers: 0,
            outbox: std::sync::Mutex::new(Vec::new()),
        })
    }

    /// Takes what happens, one at a time, until gasho-hub stops.
    pub async fn run(mut self, mut events: mpsc::UnboundedReceiver<Event>) {
        while let Some(e) = events.recv().await {
            if let Err(err) = self.handle(e).await {
                crate::serve::log(&format!("relay error {err}"));
            }
            IN_FLIGHT.store(
                self.commands.len() + self.plugins.in_flight(),
                std::sync::atomic::Ordering::Relaxed,
            );
            self.flush().await;
        }
    }

    async fn handle(&mut self, e: Event) -> Result<()> {
        match e {
            Event::DaemonOpen { conn, out } => {
                self.daemon_conns.insert(conn, DaemonConn { out, machine_id: None });
            }
            Event::DaemonMessage { conn, msg } => self.on_daemon_message(conn, msg).await?,
            Event::DaemonClose { conn } => self.on_daemon_close(conn).await?,
            Event::ClientOpen { conn, device, out } => self.on_client_connect(conn, device, out).await?,
            Event::ClientMessage { conn, msg } => self.on_client_message(conn, msg).await?,
            Event::ClientClose { conn } => self.on_client_close(conn),
            Event::Timer(t) => self.on_timer(t),
            Event::Device(DeviceChange::Revoked(id)) => self.disconnect_revoked(&[id]).await?,
            Event::Device(DeviceChange::Renamed { id, name }) => {
                if let Some(m) = self.machines.get_mut(&id) {
                    m.insert("name".into(), Value::from(name));
                    let msg = json!({ "type": "machine", "machine": m });
                    self.broadcast(&msg);
                }
            }
            Event::CatalogChanged => {
                let msg = json!({ "type": "plugin.catalog", "catalog": self.catalog.get() });
                self.broadcast(&msg);
            }
            Event::CheckRevocations => self.check_revocations().await?,
            Event::WebBuildChanged => self.broadcast_server().await?,
            Event::Media {
                machine,
                session_id,
                file,
                offset,
                length,
                done,
            } => self.media(machine, session_id, file, offset, length, done),
            Event::PluginsChanged(generation) => self.on_plugins_changed(generation).await?,
            Event::PluginAudit(event) => self.audit(&event).await?,
            Event::PluginManaged {
                conn,
                request_id,
                id,
                result,
            } => self.on_plugin_managed(conn, &request_id, &id, result),
            Event::Latest(latest) => self.broadcast(&json!({ "type": "latest", "latest": latest })),
            Event::Hold(why) => {
                self.plugins.holding.clone_from(&why);
                self.holding = why;
            }
            Event::ServerChanged => self.broadcast_server().await?,
        }
        Ok(())
    }

    // ---- sending ----

    /// Everything one event sends goes out together once it is taken (`flush`), as the TypeScript gasho-hub sent it in
    /// one turn: a peer that closes on the first message still gets the rest.
    fn push(&self, out: &Sink, o: Out) {
        self.outbox
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
            .push((out.clone(), o));
    }

    /// Writes them in the order they were made, each once the one before is written (or took too long), so that they
    /// reach the peers in that order across connections too.
    async fn flush(&self) {
        let all = std::mem::take(&mut *self.outbox.lock().unwrap_or_else(std::sync::PoisonError::into_inner));
        for (out, o) in all {
            let (written, done) = oneshot::channel();
            if out.send((o, Some(written))).is_ok() {
                let _ = tokio::time::timeout(WRITE_WAIT, done).await;
            }
        }
    }

    fn send_to(&self, out: &Sink, msg: &Value) {
        self.push(out, Out::Text(msg.to_string()));
    }

    fn send_daemon(&self, conn: ConnId, msg: &Value) {
        if let Some(d) = self.daemon_conns.get(&conn) {
            self.send_to(&d.out, msg);
        }
    }

    fn send_client(&self, conn: ConnId, msg: &Value) {
        if let Some(c) = self.clients.get(&conn) {
            self.send_to(&c.out, msg);
        }
    }

    fn broadcast(&self, msg: &Value) {
        let text = msg.to_string();
        for c in self.clients.values() {
            self.push(&c.out, Out::Text(text.clone()));
        }
    }

    fn broadcast_machine(&self, id: &str) {
        if let Some(m) = self.machines.get(id) {
            self.broadcast(&json!({ "type": "machine", "machine": m }));
        }
    }

    /// Fires `timer` after `ms`; the timer finds nothing to do when what it waited for is over.
    fn after(&self, ms: u64, timer: Timer) {
        let events = self.events.clone();
        tokio::spawn(async move {
            tokio::time::sleep(Duration::from_millis(ms)).await;
            let _ = events.send(Event::Timer(timer));
        });
    }

    // ---- gasho-daemons ----

    async fn on_daemon_message(&mut self, conn: ConnId, msg: Value) -> Result<()> {
        let Some(peer) = self.daemon_conns.get(&conn) else {
            return Ok(());
        };
        let t = str(get(&msg, "type")).unwrap_or_default().to_owned();
        if t == "hello" {
            let device = match (str(get(&msg, "machineId")), str(get(&msg, "token"))) {
                (Some(id), Some(token)) => self.store.verify_device(id, token, Some(DeviceKind::Machine)).await?,
                _ => None,
            };
            let Some(device) = device else {
                self.push(
                    &peer.out,
                    Out::Close(CLOSE_INVALID_CREDENTIALS, "invalid credentials".into()),
                );
                return Ok(());
            };
            if let Some(&previous) = self.daemons.get(&device.id)
                && previous != conn
                && let Some(p) = self.daemon_conns.get(&previous)
            {
                self.push(
                    &p.out,
                    Out::Close(CLOSE_REPLACED, "replaced by a new connection".into()),
                );
            }
            if let Some(d) = self.daemon_conns.get_mut(&conn) {
                d.machine_id = Some(device.id.clone());
            }
            self.daemons.insert(device.id.clone(), conn);
            let m = self.machines.entry(device.id.clone()).or_insert_with(|| {
                let mut m = Map::new();
                m.insert("id".into(), Value::from(device.id.clone()));
                m.insert("name".into(), Value::from(device.name.clone()));
                m.insert("connected".into(), Value::from(false));
                m.insert("lastSeen".into(), Value::from(now()));
                m.insert("sessions".into(), json!([]));
                m
            });
            m.insert("name".into(), Value::from(device.name.clone()));
            m.insert("connected".into(), Value::from(true));
            m.insert("lastSeen".into(), Value::from(now()));
            js::set(m, "daemonVersion", str(get(&msg, "daemonVersion")).map(Value::from));
            // Said again by its capabilities and plugin.status; an update that ended with the restart is over.
            m.remove("update");
            m.remove("pluginApi");
            let saved = m.clone();
            self.store.save_machine(&saved).await?;
            self.store.touch_device(&device.id, now()).await?;
            self.send_daemon(conn, &json!({ "type": "welcome" }));
            // Nothing to tell when neither is set: gasho-daemon starts each connection without them.
            if self.default_effort().await?.is_some() || self.default_model().await?.is_some() {
                let defaults = self.launch_defaults().await?;
                self.send_daemon(conn, &defaults);
            }
            self.broadcast_machine(&device.id);
            // What the connection it replaces told: this gasho-daemon may be one that does not tell it.
            self.forget_memory(&device.id);
            self.on_plugin_daemon_ready(conn).await?;
            return Ok(());
        }
        let Some(id) = peer.machine_id.clone() else {
            self.push(&peer.out, Out::Close(CLOSE_INVALID_CREDENTIALS, "hello first".into()));
            return Ok(());
        };
        let Some(m) = self.machines.get_mut(&id) else {
            return Ok(());
        };
        m.insert("lastSeen".into(), Value::from(now()));
        match t.as_str() {
            "sessions" => {
                if !check::is_session_list(get(&msg, "sessions")) {
                    return Ok(());
                }
                m.insert("sessions".into(), get(&msg, "sessions").cloned().unwrap_or(Value::Null));
                let saved = m.clone();
                self.store.save_machine(&saved).await?;
                self.broadcast_machine(&id);
            }
            "memory" => {
                if check::is_memory(get(&msg, "memory")) {
                    let memory = get(&msg, "memory").cloned().unwrap_or(Value::Null);
                    self.memory.insert(id.clone(), memory.clone());
                    self.broadcast(&json!({ "type": "machine.memory", "machine": id, "memory": memory }));
                } else {
                    self.forget_memory(&id);
                }
            }
            "usage" => {
                let before = self.usage.get(&id).cloned();
                self.usage_answered.insert(id.clone(), now());
                if check::is_plan_usage(get(&msg, "usage")) {
                    self.set_usage(&id, json!({ "usage": get(&msg, "usage") }));
                } else {
                    let error = str(get(&msg, "error")).map_or_else(
                        || "使用量の上限を読めませんでした。".to_owned(),
                        |e| js::js_slice(e, 300),
                    );
                    let known = before
                        .as_ref()
                        .and_then(|b| get(b, "usage"))
                        .filter(|u| truthy(Some(u)))
                        .cloned();
                    self.set_usage(&id, js::object([("usage", known), ("error", Some(Value::from(error)))]));
                }
            }
            "token.days" => {
                let days = check::token_days_of(get(&msg, "days"));
                self.tell_token_days.insert(id.clone());
                self.store.save_token_days(&id, &days, now()).await?;
                let days: Vec<Value> = days.into_iter().map(|(d, t)| json!([d, t])).collect();
                self.broadcast(&json!({ "type": "token.days.update", "machine": id, "days": days }));
            }
            "transcript.append" => {
                let out = js::object([
                    ("type", Some(Value::from("transcript.append"))),
                    ("machine", Some(Value::from(id.clone()))),
                    ("sessionId", get(&msg, "sessionId").cloned()),
                    ("entries", get(&msg, "entries").cloned()),
                ]);
                self.broadcast(&out);
            }
            "capabilities" => {
                js::set(m, "canLaunch", get(&msg, "canLaunch").cloned());
                js::set(m, "folders", get(&msg, "folders").cloned());
                js::set(
                    m,
                    "folderRepos",
                    get(&msg, "folderRepos").filter(|v| v.is_array()).cloned(),
                );
                let models = get(&msg, "models").and_then(Value::as_array).map(|list| {
                    Value::Array(
                        list.iter()
                            .filter(|o| {
                                is_model(get(o, "id"))
                                    && str(get(o, "name")).is_some_and(|n| (1..=60).contains(&js::len(n)))
                            })
                            .map(|o| json!({ "id": get(o, "id"), "name": get(o, "name") }))
                            .collect(),
                    )
                });
                js::set(m, "models", models);
                let sub = str(get(&msg, "claudeSubscriptionType")).filter(|s| {
                    let b = s.as_bytes();
                    (1..=32).contains(&b.len())
                        && b[0].is_ascii_lowercase()
                        && b[1..]
                            .iter()
                            .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || *c == b'_' || *c == b'-')
                });
                js::set(m, "claudeSubscriptionType", sub.map(Value::from));
                js::set(
                    m,
                    "modelsAt",
                    finite(get(&msg, "modelsAt")).and(get(&msg, "modelsAt").cloned()),
                );
                js::set(m, "features", check::features_of(get(&msg, "features")));
                for key in [
                    "canResume",
                    "canEnd",
                    "canRemoveWorktree",
                    "canListSkills",
                    "canReadUsage",
                ] {
                    js::set(
                        m,
                        key,
                        (get(&msg, key) == Some(&Value::Bool(true))).then_some(Value::Bool(true)),
                    );
                }
                js::set(m, "agents", check::agents_of(get(&msg, "agents")));
                let version = m.get("daemonVersion").and_then(Value::as_str).map(str::to_owned);
                js::set(
                    m,
                    "update",
                    check::update_info_for(version.as_deref(), get(&msg, "update")),
                );
                self.broadcast_machine(&id);
            }
            "repos" => {
                m.insert(
                    "repos".into(),
                    get(&msg, "repos")
                        .filter(|r| r.is_array())
                        .cloned()
                        .unwrap_or(json!([])),
                );
                self.broadcast_machine(&id);
            }
            "command.result" => {
                let Some(rid) = str(get(&msg, "requestId")) else {
                    return Ok(());
                };
                let Some(cmd) = self.commands.remove(rid) else {
                    return Ok(());
                };
                let out = js::object([
                    ("type", Some(Value::from("command.result"))),
                    ("requestId", Some(cmd.client_request_id)),
                    ("machine", Some(Value::from(id))),
                    ("result", get(&msg, "result").cloned()),
                ]);
                self.send_client(cmd.client, &out);
            }
            "transcript.page" => {
                let Some(rid) = str(get(&msg, "requestId")) else {
                    return Ok(());
                };
                if !matches!(
                    self.pending.get(rid),
                    Some(PendingRequest {
                        kind: RequestKind::Transcript,
                        ..
                    })
                ) {
                    return Ok(());
                }
                let req = self.pending.remove(rid).expect("checked above");
                let mut out = Map::new();
                out.insert("type".into(), Value::from("transcript.page"));
                out.insert("machine".into(), Value::from(id));
                for (k, v) in msg.as_object().into_iter().flatten() {
                    if k != "type" && k != "requestId" {
                        out.insert(k.clone(), v.clone());
                    }
                }
                self.send_client(req.client, &Value::Object(out));
            }
            "git.graph" => {
                let Some(rid) = str(get(&msg, "requestId")) else {
                    return Ok(());
                };
                if !matches!(
                    self.pending.get(rid),
                    Some(PendingRequest {
                        kind: RequestKind::Graph,
                        ..
                    })
                ) {
                    return Ok(());
                }
                let req = self.pending.remove(rid).expect("checked above");
                let out = js::object([
                    ("type", Some(Value::from("git.graph"))),
                    ("machine", Some(Value::from(id))),
                    ("sessionId", get(&msg, "sessionId").cloned()),
                    ("repo", req.repo.clone()),
                    ("graph", get(&msg, "graph").cloned()),
                    ("error", get(&msg, "error").cloned()),
                ]);
                self.send_client(req.client, &out);
            }
            "media" => {
                let Some(rid) = str(get(&msg, "requestId")) else {
                    return Ok(());
                };
                if !self.media_parts.get(rid).is_some_and(|r| r.machine == id) {
                    return Ok(());
                }
                let req = self.media_parts.remove(rid).expect("checked above");
                let _ = req.done.send(media_answer_of(&msg, req.offset, req.length));
            }
            "dir" | "file" => {
                let Some(rid) = str(get(&msg, "requestId")) else {
                    return Ok(());
                };
                let fits = match self.pending.get(rid) {
                    Some(r) => {
                        r.path.is_some()
                            && matches!(
                                (&r.kind, t.as_str()),
                                (RequestKind::Dir, "dir") | (RequestKind::File, "file")
                            )
                    }
                    None => false,
                };
                if !fits {
                    return Ok(());
                }
                let req = self.pending.remove(rid).expect("checked above");
                let out = js::object([
                    ("type", Some(Value::from(t.clone()))),
                    ("machine", Some(Value::from(id))),
                    ("sessionId", Some(req.session_id.clone())),
                    ("path", req.path.clone()),
                    (t.as_str(), get(&msg, &t).cloned()),
                    ("error", get(&msg, "error").cloned()),
                ]);
                self.send_client(req.client, &out);
            }
            "plugin.status" => {
                // It says this whenever its plugins change; the browsers hear of the plugin API only when it changed.
                let api = str(get(&msg, "api")).map(|a| Value::from(js::js_slice(a, 20)));
                if api.as_ref() != m.get("pluginApi") {
                    js::set(m, "pluginApi", api);
                    self.broadcast_machine(&id);
                }
                self.on_plugin_daemon_message(&id, conn, &msg).await?;
            }
            "plugin.code.get" | "plugin.response" | "plugin.event" => {
                self.on_plugin_daemon_message(&id, conn, &msg).await?
            }
            "worktree.name" => {
                let Some(rid) = str(get(&msg, "requestId"))
                    .filter(|r| js::len(r) <= 100)
                    .map(str::to_owned)
                else {
                    return Ok(());
                };
                let result = self.name_worktree(&id, get(&msg, "path"), get(&msg, "name")).await?;
                self.send_daemon(
                    conn,
                    &json!({ "type": "worktree.name.result", "requestId": rid, "result": result }),
                );
            }
            "hook" => self.on_hook(&id, &msg).await?,
            _ => {}
        }
        Ok(())
    }

    async fn on_hook(&mut self, id: &str, msg: &Value) -> Result<()> {
        if !check::is_hook_event(get(msg, "event")) {
            return Ok(());
        }
        let mut event = bounded_hook(get(msg, "event").and_then(Value::as_object).expect("checked above"));
        event.insert("machine".into(), Value::from(id));
        let event = Value::Object(event);
        self.store.add_event(&event).await?;
        self.broadcast(&json!({ "type": "event", "event": event }));
        let session_id = str(get(&event, "sessionId")).unwrap_or_default();
        let session = self
            .machines
            .get(id)
            .and_then(|m| m.get("sessions"))
            .and_then(Value::as_array)
            .and_then(|s| s.iter().find(|s| str(get(s, "sessionId")) == Some(session_id)))
            .cloned();
        // Gasho shows only the sessions it started; one known to be started elsewhere gets no notification.
        if session.as_ref().is_some_and(|s| !truthy(get(s, "managed"))) {
            return Ok(());
        }
        let made = notification_for(id, &event, session.as_ref(), uuid());
        let last = self.gate.last(id, session_id);
        let last_unread = match last {
            Some(l) => self.store.notification_unread(&l).await?,
            None => false,
        };
        let pass = self.gate.pass(id, &event, made.as_ref(), |_| last_unread);
        let Some(n) = made.filter(|_| pass) else { return Ok(()) };
        self.store.add_notification(&n).await?;
        self.broadcast(&json!({ "type": "notification", "notification": n }));
        // The badge counts this session too when the notification is what makes it wait.
        let waiting = str(get(&n, "kind")) == Some("permission")
            && session.as_ref().and_then(|s| str(get(s, "status"))) != Some("waiting");
        let badge = self.waiting_count() + usize::from(waiting);
        let label = crate::notify::session_label(session.as_ref(), session_id);
        let on_screen: Vec<String> = self
            .clients
            .values()
            .map(|c| c.device_id.clone())
            .filter(|d| self.on_screen(d))
            .collect();
        let push = self.push.clone();
        tokio::spawn(async move { push.notify(&n, &label, badge, &on_screen).await });
        Ok(())
    }

    async fn on_daemon_close(&mut self, conn: ConnId) -> Result<()> {
        let Some(peer) = self.daemon_conns.remove(&conn) else {
            return Ok(());
        };
        let Some(id) = peer.machine_id else { return Ok(()) };
        if self.daemons.get(&id) != Some(&conn) {
            return Ok(());
        }
        self.daemons.remove(&id);
        if let Some(m) = self.machines.get_mut(&id) {
            m.insert("connected".into(), Value::from(false));
            m.insert("lastSeen".into(), Value::from(now()));
            // Not kept in the database: kept while offline, it would be shown or not as the Gasho server restarted since.
            m.remove("pluginApi");
            let saved = m.clone();
            self.store.save_machine(&saved).await?;
            self.broadcast_machine(&id);
        }
        self.forget_memory(&id);
        // A read under way will not be answered; what was read stays, shown as of its time.
        if self.usage_reads.contains_key(&id) {
            let mut known = self.usage.get(&id).cloned().unwrap_or_else(|| json!({}));
            if let Value::Object(k) = &mut known {
                k.remove("reading");
            }
            self.set_usage(&id, known);
        }
        let error = "working server との接続が切れました。";
        self.fail_pending(|r| r.machine.as_str() == Some(&id), error);
        self.fail_commands(|c| c.machine.as_str() == Some(&id), error);
        self.fail_media(&id, error);
        self.on_plugin_daemon_close(&id).await?;
        Ok(())
    }

    /// Part of a file Claude sent in a session on a working server (media.get), for the HTTP server.
    fn media(
        &mut self,
        machine: String,
        session_id: String,
        file: String,
        offset: i64,
        length: i64,
        done: oneshot::Sender<MediaAnswer>,
    ) {
        let fail = |status: u16, error: &str| MediaAnswer::Failed {
            status,
            error: error.to_owned(),
        };
        if session_id.is_empty() || js::len(&session_id) > check::MAX_SESSION_ID {
            let _ = done.send(fail(400, "セッションの指定が正しくありません。"));
            return;
        }
        if !file.starts_with('/') || js::len(&file) > check::MAX_FILE_PATH || file.contains('\0') {
            let _ = done.send(fail(400, "パスの指定が正しくありません。"));
            return;
        }
        if offset < 0 || !(0..=MAX_MEDIA_PART).contains(&length) {
            let _ = done.send(fail(400, "読む範囲の指定が正しくありません。"));
            return;
        }
        let Some(&daemon) = self.daemons.get(&machine) else {
            let _ = done.send(fail(503, "この working server はオフラインです。"));
            return;
        };
        let request_id = uuid();
        self.after(REQUEST_TIMEOUT_MS, Timer::Media(request_id.clone()));
        self.send_daemon(daemon, &json!({ "type": "media.get", "requestId": request_id, "sessionId": session_id, "path": file, "offset": offset, "length": length }));
        self.media_parts.insert(
            request_id,
            PendingMedia {
                machine,
                offset,
                length,
                done,
            },
        );
    }

    fn fail_media(&mut self, machine: &str, error: &str) {
        let ids: Vec<String> = self
            .media_parts
            .iter()
            .filter(|(_, r)| r.machine == machine)
            .map(|(k, _)| k.clone())
            .collect();
        for id in ids {
            if let Some(r) = self.media_parts.remove(&id) {
                let _ = r.done.send(MediaAnswer::Failed {
                    status: 503,
                    error: error.to_owned(),
                });
            }
        }
    }

    // ---- browsers ----

    async fn on_client_connect(&mut self, conn: ConnId, device: String, out: Sink) -> Result<()> {
        self.store.touch_device(&device, now()).await?;
        let snapshot = js::object([
            ("type", Some(Value::from("snapshot"))),
            (
                "machines",
                Some(Value::Array(
                    self.machines.values().map(|m| Value::Object(m.clone())).collect(),
                )),
            ),
            (
                "notifications",
                Some(Value::Array(self.store.recent_notifications(100).await?)),
            ),
            ("events", Some(Value::Array(self.store.recent_events(200).await?))),
            (
                "operations",
                Some(Value::Array(self.store.recent_operations(now()).await?)),
            ),
            ("plugins", Some(self.plugin_infos().await?)),
            ("pluginEvents", Some(self.plugins.retained_events())),
            ("catalog", Some(self.catalog.get())),
            ("latest", self.latest.as_ref().map(|l| l.latest())),
            ("server", Some(self.server_info().await?)),
            ("push", Some(self.push.info(&device).await?)),
            ("heartbeat", Some(Value::Bool(true))),
            (
                "memory",
                Some(Value::Object(
                    self.memory.iter().map(|(k, v)| (k.clone(), v.clone())).collect(),
                )),
            ),
            (
                "usage",
                Some(Value::Object(
                    self.usage.iter().map(|(k, v)| (k.clone(), v.clone())).collect(),
                )),
            ),
        ]);
        self.send_to(&out, &snapshot);
        self.clients.insert(conn, ClientConn { out, device_id: device });
        Ok(())
    }

    /// How many sessions (of those Gasho shows) wait for a confirmation: the app icon's badge.
    pub fn waiting_count(&self) -> usize {
        self.machines
            .values()
            .filter(|m| m.get("connected") == Some(&Value::Bool(true)))
            .flat_map(|m| m.get("sessions").and_then(Value::as_array).cloned().unwrap_or_default())
            .filter(|s| truthy(get(s, "managed")) && str(get(s, "status")) == Some("waiting"))
            .count()
    }

    /// Whether a page of this browser is on screen now: it is sent no Web Push meanwhile.
    pub fn on_screen(&self, device_id: &str) -> bool {
        let t = now();
        self.presence.iter().any(|(conn, (visible, at))| {
            *visible && t - at < PRESENCE_TTL_MS && self.clients.get(conn).is_some_and(|c| c.device_id == device_id)
        })
    }

    async fn server_info(&self) -> Result<Value> {
        let mut info = self.server.info();
        let agent = if self.store.get_meta(DEFAULT_AGENT_KEY).await?.as_deref() == Some("codex") {
            "codex"
        } else {
            "claude"
        };
        info["defaultAgent"] = Value::from(agent);
        if let Some(e) = self.default_effort().await? {
            info["defaultEffort"] = Value::from(e);
        }
        if let Some(m) = self.default_model().await? {
            info["defaultModel"] = Value::from(m);
        }
        Ok(info)
    }

    /// `None` for Claude Code's own default model ("default" is not kept).
    async fn default_model(&self) -> Result<Option<String>> {
        let m = self.store.get_meta(DEFAULT_MODEL_KEY).await?;
        Ok(m.filter(|m| !m.is_empty() && m != "default" && MODELS.contains(&m.as_str())))
    }

    async fn default_effort(&self) -> Result<Option<String>> {
        let e = self.store.get_meta(DEFAULT_EFFORT_KEY).await?;
        Ok(e.filter(|e| is_effort(Some(&Value::from(e.as_str())))))
    }

    async fn launch_defaults(&self) -> Result<Value> {
        Ok(js::object([
            ("type", Some(Value::from("launch.defaults"))),
            ("effort", self.default_effort().await?.map(Value::from)),
            ("model", self.default_model().await?.map(Value::from)),
        ]))
    }

    async fn send_launch_defaults(&self) -> Result<()> {
        let defaults = self.launch_defaults().await?;
        for &conn in self.daemons.values() {
            self.send_daemon(conn, &defaults);
        }
        Ok(())
    }

    async fn broadcast_server(&self) -> Result<()> {
        let info = self.server_info().await?;
        self.broadcast(&json!({ "type": "server", "server": info }));
        Ok(())
    }

    fn server_result(&self, conn: ConnId, request_id: &Value, result: Value) {
        self.send_client(
            conn,
            &json!({ "type": "server.result", "requestId": request_id, "result": result }),
        );
    }

    async fn on_client_message(&mut self, conn: ConnId, msg: Value) -> Result<()> {
        let Some(device_id) = self.clients.get(&conn).map(|c| c.device_id.clone()) else {
            return Ok(());
        };
        if let Some(seen) = self.presence.get_mut(&conn) {
            seen.1 = now();
        }
        let t = str(get(&msg, "type")).unwrap_or_default().to_owned();
        let request_id = || {
            get(&msg, "requestId")
                .filter(|r| str(Some(r)).is_some_and(|r| !r.is_empty() && js::len(r) <= 100))
                .cloned()
        };
        match t.as_str() {
            "ping" => self.send_client(conn, &json!({ "type": "pong" })),
            "presence" => {
                self.presence
                    .insert(conn, (get(&msg, "visible") == Some(&Value::Bool(true)), now()));
            }
            "push.subscribe" | "push.unsubscribe" => {
                if t == "push.subscribe" {
                    self.push
                        .subscribe(
                            &device_id,
                            get(&msg, "subscription").unwrap_or(&Value::Null),
                            get(&msg, "kinds").unwrap_or(&Value::Null),
                        )
                        .await?;
                } else {
                    self.push
                        .unsubscribe(&device_id, get(&msg, "endpoint").unwrap_or(&Value::Null))
                        .await?;
                }
                // Every page of this browser shows its subscriptions; an invalid one is answered too, unchanged.
                let push = self.push.info(&device_id).await?;
                let out = json!({ "type": "push", "push": push });
                for c in self.clients.values().filter(|c| c.device_id == device_id) {
                    self.send_to(&c.out, &out);
                }
            }
            "transcript.get" => {
                let machine = get(&msg, "machine").cloned();
                let reply = |error: &str| {
                    js::object([
                        ("type", Some(Value::from("transcript.page"))),
                        ("machine", machine.clone()),
                        ("sessionId", get(&msg, "sessionId").cloned()),
                        ("entries", Some(json!([]))),
                        ("start", Some(json!(0))),
                        ("total", Some(json!(0))),
                        ("error", Some(Value::from(error))),
                    ])
                };
                let before = get(&msg, "before");
                let before_ok = before.is_none() || safe_integer(before).is_some_and(|b| b >= 0);
                let Some(limit) = safe_integer(get(&msg, "limit")).filter(|_| before_ok) else {
                    self.send_client(conn, &reply("読む範囲の指定が正しくありません。"));
                    return Ok(());
                };
                let Some(&daemon) = str(machine.as_ref()).and_then(|m| self.daemons.get(m)) else {
                    self.send_client(conn, &reply("working server がオフラインです。"));
                    return Ok(());
                };
                let rid = uuid();
                self.after(REQUEST_TIMEOUT_MS, Timer::Request(rid.clone()));
                let pending = PendingRequest {
                    kind: RequestKind::Transcript,
                    client: conn,
                    machine: machine.unwrap_or(Value::Null),
                    session_id: get(&msg, "sessionId").cloned().unwrap_or(Value::Null),
                    repo: None,
                    path: None,
                };
                self.pending.insert(rid.clone(), pending);
                let out = js::object([
                    ("type", Some(Value::from("transcript.get"))),
                    ("requestId", Some(Value::from(rid))),
                    ("sessionId", get(&msg, "sessionId").cloned()),
                    ("before", before.cloned()),
                    ("limit", Some(Value::from(limit.clamp(1, 500)))),
                ]);
                self.send_daemon(daemon, &out);
            }
            "git.graph.get" => {
                let machine = get(&msg, "machine").cloned();
                let repo = get(&msg, "repo").cloned();
                let reply = |error: &str| {
                    js::object([
                        ("type", Some(Value::from("git.graph"))),
                        ("machine", machine.clone()),
                        ("sessionId", get(&msg, "sessionId").cloned()),
                        ("repo", repo.clone()),
                        ("error", Some(Value::from(error))),
                    ])
                };
                if repo.is_some() && !str(repo.as_ref()).is_some_and(|r| !r.is_empty() && js::len(r) <= 500) {
                    self.send_client(conn, &reply("リポジトリの指定が正しくありません。"));
                    return Ok(());
                }
                let Some(&daemon) = str(machine.as_ref()).and_then(|m| self.daemons.get(m)) else {
                    self.send_client(conn, &reply("この working server はオフラインです。"));
                    return Ok(());
                };
                let rid = uuid();
                self.after(REQUEST_TIMEOUT_MS, Timer::Request(rid.clone()));
                let pending = PendingRequest {
                    kind: RequestKind::Graph,
                    client: conn,
                    machine: machine.unwrap_or(Value::Null),
                    session_id: get(&msg, "sessionId").cloned().unwrap_or(Value::Null),
                    repo: repo.clone(),
                    path: None,
                };
                self.pending.insert(rid.clone(), pending);
                let out = js::object([
                    ("type", Some(Value::from("git.graph.get"))),
                    ("requestId", Some(Value::from(rid))),
                    ("sessionId", get(&msg, "sessionId").cloned()),
                    ("repo", repo),
                ]);
                self.send_daemon(daemon, &out);
            }
            "dir.get" | "file.get" => {
                let kind = if t == "dir.get" { "dir" } else { "file" };
                // Not answered at all when the path is not a string: there is nothing to answer for.
                let Some(path) = get(&msg, "path").filter(|p| p.is_string()).cloned() else {
                    return Ok(());
                };
                let machine = get(&msg, "machine").cloned();
                let fail = |error: &str| {
                    js::object([
                        ("type", Some(Value::from(kind))),
                        ("machine", machine.clone()),
                        ("sessionId", get(&msg, "sessionId").cloned()),
                        ("path", Some(path.clone())),
                        ("error", Some(Value::from(error))),
                    ])
                };
                if let Some(wrong) = check::file_path_error(Some(&path), kind == "file") {
                    self.send_client(conn, &fail(&wrong));
                    return Ok(());
                }
                let Some(&daemon) = str(machine.as_ref()).and_then(|m| self.daemons.get(m)) else {
                    self.send_client(conn, &fail("この working server はオフラインです。"));
                    return Ok(());
                };
                let version = str(machine.as_ref())
                    .and_then(|m| self.machines.get(m))
                    .and_then(|m| m.get("daemonVersion"))
                    .and_then(Value::as_str);
                if !version_at_least(version, FILES_SINCE.0, FILES_SINCE.1) {
                    self.send_client(conn, &fail(FILES_TOO_OLD));
                    return Ok(());
                }
                let rid = uuid();
                self.after(REQUEST_TIMEOUT_MS, Timer::Request(rid.clone()));
                let pending = PendingRequest {
                    kind: if kind == "dir" {
                        RequestKind::Dir
                    } else {
                        RequestKind::File
                    },
                    client: conn,
                    machine: machine.unwrap_or(Value::Null),
                    session_id: get(&msg, "sessionId").cloned().unwrap_or(Value::Null),
                    repo: None,
                    path: Some(path.clone()),
                };
                self.pending.insert(rid.clone(), pending);
                let out = js::object([
                    ("type", Some(Value::from(t.clone()))),
                    ("requestId", Some(Value::from(rid))),
                    ("sessionId", get(&msg, "sessionId").cloned()),
                    ("path", Some(path)),
                ]);
                self.send_daemon(daemon, &out);
            }
            "notification.read" => {
                let Some(ids) = get(&msg, "ids").and_then(Value::as_array) else {
                    return Ok(());
                };
                if !ids.iter().all(Value::is_string) {
                    return Ok(());
                }
                let ids: Vec<String> = ids.iter().filter_map(|i| i.as_str().map(str::to_owned)).collect();
                self.store.mark_read(&ids).await?;
                self.broadcast(&json!({ "type": "notification.read", "ids": ids }));
            }
            "latest.check" => {
                if let Some(latest) = self.latest.clone() {
                    tokio::spawn(async move { latest.check(true).await });
                }
            }
            "usage.get" => {
                if let (Some(machine), Some(max_age)) =
                    (str(get(&msg, "machine")), get(&msg, "maxAgeMs").and_then(Value::as_f64))
                {
                    let machine = machine.to_owned();
                    self.read_usage(&machine, max_age);
                }
            }
            "token.days.get" => {
                let days = self.store.token_days(now()).await?;
                let reported = !self.tell_token_days.is_empty() || !days.is_empty();
                self.send_client(
                    conn,
                    &json!({ "type": "token.days", "days": days, "reported": reported }),
                );
            }
            "hub.update" => {
                let Some(rid) = request_id() else { return Ok(()) };
                let version = str(get(&msg, "version")).unwrap_or_default().to_owned();
                let result = self.server.update(&version);
                if result.get("ok") == Some(&Value::Bool(true)) {
                    // The operations log: which version the Gasho server went to, and who asked.
                    let event = json!({
                        "machine": "",
                        "sessionId": "",
                        "event": "Gasho:hub.update",
                        "at": now(),
                        "summary": format!("Gasho サーバー {} → {version} (by {device_id})", crate::VERSION),
                    });
                    self.store.add_event(&event).await?;
                    self.broadcast(&json!({ "type": "event", "event": event }));
                }
                self.server_result(conn, &rid, result);
            }
            "defaultAgent.set" => {
                let Some(rid) = request_id() else { return Ok(()) };
                let Some(agent) = str(get(&msg, "agent")).filter(|a| AGENT_KINDS.contains(a)) else {
                    self.server_result(
                        conn,
                        &rid,
                        json!({ "ok": false, "error": "エージェントの指定が正しくありません。" }),
                    );
                    return Ok(());
                };
                self.store.set_meta(DEFAULT_AGENT_KEY, agent).await?;
                self.broadcast_server().await?;
                self.server_result(conn, &rid, json!({ "ok": true }));
            }
            "defaultEffort.set" => {
                let Some(rid) = request_id() else { return Ok(()) };
                let effort = get(&msg, "effort");
                if effort.is_some() && !is_effort(effort) {
                    self.server_result(
                        conn,
                        &rid,
                        json!({ "ok": false, "error": "Effort の指定が正しくありません。" }),
                    );
                    return Ok(());
                }
                self.store
                    .set_meta(DEFAULT_EFFORT_KEY, str(effort).unwrap_or(""))
                    .await?;
                self.broadcast_server().await?;
                self.send_launch_defaults().await?;
                self.server_result(conn, &rid, json!({ "ok": true }));
            }
            "defaultModel.set" => {
                let Some(rid) = request_id() else { return Ok(()) };
                let model = get(&msg, "model");
                if model.is_some() && !is_model(model) {
                    self.server_result(
                        conn,
                        &rid,
                        json!({ "ok": false, "error": "モデルの指定が正しくありません。" }),
                    );
                    return Ok(());
                }
                let kept = str(model).filter(|m| *m != "default").unwrap_or("");
                self.store.set_meta(DEFAULT_MODEL_KEY, kept).await?;
                self.broadcast_server().await?;
                self.send_launch_defaults().await?;
                self.server_result(conn, &rid, json!({ "ok": true }));
            }
            "worktree.name" => {
                let Some(rid) = request_id() else { return Ok(()) };
                let machine = str(get(&msg, "machine"))
                    .filter(|m| self.machines.contains_key(*m))
                    .map(str::to_owned);
                let result = match machine {
                    Some(m) => self.name_worktree(&m, get(&msg, "path"), get(&msg, "name")).await?,
                    None => json!({ "ok": false, "error": "working server が見つかりません。" }),
                };
                self.server_result(conn, &rid, result);
            }
            "plugin.catalog.get" => {
                // Every browser hears of the catalog read again (plugin.catalog).
                let max_age = if get(&msg, "refresh") == Some(&Value::Bool(true)) {
                    0
                } else {
                    CATALOG_MAX_AGE_MS
                };
                let catalog = self.catalog.clone();
                tokio::spawn(async move { catalog.read(max_age).await });
            }
            "plugin.request" | "plugin.enable" | "plugin.setting" | "plugin.shared" | "plugin.install"
            | "plugin.update" | "plugin.remove" => {
                self.on_plugin_client_message(conn, &device_id, &msg).await?;
            }
            "session.launch" | "session.input" | "session.interrupt" | "session.stopTask" | "session.rename"
            | "session.fork" | "session.remove" | "session.history" | "session.skills" | "session.resume"
            | "session.wake" | "session.end" | "permission.answer" | "folder.create" | "repo.clone"
            | "repo.register" | "repo.unregister" | "file.write" | "worktree.remove" | "daemon.update" => {
                let mut cmd = msg.as_object().cloned().unwrap_or_default();
                let client_request_id = cmd.remove("requestId").unwrap_or(Value::Null);
                let machine = cmd.remove("machine").unwrap_or(Value::Null);
                self.relay_command(conn, &device_id, client_request_id, machine, Value::Object(cmd))
                    .await?;
            }
            _ => {}
        }
        Ok(())
    }

    async fn relay_command(
        &mut self,
        conn: ConnId,
        device_id: &str,
        client_request_id: Value,
        machine: Value,
        mut cmd: Value,
    ) -> Result<()> {
        let reply = |result: Value| {
            js::object([
                ("type", Some(Value::from("command.result"))),
                ("requestId", Some(client_request_id.clone()).filter(|v| !v.is_null())),
                ("machine", Some(machine.clone()).filter(|v| !v.is_null())),
                ("result", Some(result)),
            ])
        };
        let t = str(get(&cmd, "type")).unwrap_or_default().to_owned();
        // A listing changes nothing: it goes on while an update waits.
        let listing = t == "session.history" || t == "session.skills";
        if let Some(why) = self.holding.clone().filter(|_| !listing) {
            self.send_client(conn, &reply(json!({ "ok": false, "error": why })));
            return Ok(());
        }
        let machine_id = str(Some(&machine)).map(str::to_owned);
        let invalid = check::validate_command(&cmd).or_else(|| self.unsupported(machine_id.as_deref(), &cmd));
        if let Some(error) = invalid {
            self.send_client(conn, &reply(json!({ "ok": false, "error": error })));
            return Ok(());
        }
        // Every launch of Claude Code from Gasho starts with the default effort level and model.
        if t == "session.launch" && str(get(&cmd, "agent")) != Some("codex") {
            let effort = self.default_effort().await?;
            let model = self.default_model().await?;
            if get(&cmd, "effort").is_none()
                && let Some(e) = effort
            {
                cmd["effort"] = Value::from(e);
            }
            let pro = machine_id
                .as_ref()
                .and_then(|m| self.machines.get(m))
                .and_then(|m| m.get("claudeSubscriptionType"))
                .and_then(Value::as_str)
                == Some("pro");
            if get(&cmd, "model").is_none()
                && let Some(m) = model.filter(|m| m != "fable" || !pro)
            {
                cmd["model"] = Value::from(m);
            }
        }
        let Some(&daemon) = machine_id.as_ref().and_then(|m| self.daemons.get(m)) else {
            self.send_client(
                conn,
                &reply(json!({ "ok": false, "error": "この working server はオフラインです。" })),
            );
            return Ok(());
        };
        let machine_id = machine_id.expect("a daemon is found by it");
        // Audit trail of what browsers asked working servers to do (a listing changes nothing).
        if !listing {
            let session_id = get(&cmd, "sessionId").cloned().unwrap_or_else(|| Value::from(""));
            let summary = self.summary_of(&machine_id, &cmd);
            let event = json!({ "machine": machine_id, "sessionId": session_id, "event": format!("Gasho:{t}"), "at": now(), "summary": format!("{summary} (by {device_id})") });
            self.store.add_event(&event).await?;
            self.broadcast(&json!({ "type": "event", "event": event }));
        }
        let request_id = uuid();
        let timeout = match t.as_str() {
            "session.launch" | "session.resume" => LAUNCH_TIMEOUT_MS,
            "session.input" => INPUT_TIMEOUT_MS,
            "session.interrupt" | "session.stopTask" => STOP_TIMEOUT_MS,
            "session.rename" => RENAME_TIMEOUT_MS,
            "session.fork" => FORK_TIMEOUT_MS,
            "session.remove" | "session.end" => REMOVE_TIMEOUT_MS,
            "repo.clone" => CLONE_TIMEOUT_MS,
            "worktree.remove" => WORKTREE_REMOVE_TIMEOUT_MS,
            _ => REQUEST_TIMEOUT_MS,
        };
        self.after(timeout, Timer::Command(request_id.clone()));
        self.commands.insert(
            request_id.clone(),
            PendingCommand {
                client: conn,
                client_request_id,
                machine,
            },
        );
        let mut out = Map::new();
        out.insert("requestId".into(), Value::from(request_id));
        for (k, v) in cmd.as_object().into_iter().flatten() {
            out.insert(k.clone(), v.clone());
        }
        self.send_daemon(daemon, &Value::Object(out));
        Ok(())
    }

    fn session<'a>(&'a self, machine: &str, session_id: Option<&Value>) -> Option<&'a Value> {
        self.machines
            .get(machine)?
            .get("sessions")?
            .as_array()?
            .iter()
            .find(|s| get(s, "sessionId") == session_id && session_id.is_some())
    }

    fn sessions(&self, machine: &str) -> Vec<Value> {
        self.machines
            .get(machine)
            .and_then(|m| m.get("sessions"))
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default()
    }

    /// One of a session's permission requests, as its working server last sent them.
    fn request(&self, machine: &str, session_id: Option<&Value>, id: Option<&Value>) -> Option<Value> {
        let s = self.session(machine, session_id)?;
        get(s, "permissionRequests")?
            .as_array()?
            .iter()
            .find(|r| get(r, "id") == id && id.is_some())
            .cloned()
    }

    /// The audit log's words for a command.
    fn summary_of(&self, machine: &str, cmd: &Value) -> String {
        let v = |k: &str| get(cmd, k);
        let s = |k: &str| str(v(k)).unwrap_or_default();
        let join = |parts: Vec<Option<String>>| {
            parts
                .into_iter()
                .flatten()
                .filter(|p| !p.is_empty())
                .collect::<Vec<_>>()
                .join(" ")
        };
        match s("type") {
            "file.write" => {
                let kb = s("content").len().div_ceil(1024);
                format!(
                    "{}{} [{kb}KB]",
                    js::js_slice(s("path"), 300),
                    if truthy(v("create")) { " [new]" } else { "" }
                )
            }
            "session.input" => {
                let mut parts = vec![Some(js::js_slice(s("text"), 300))];
                parts.push(
                    str(v("model"))
                        .filter(|m| !m.is_empty())
                        .map(|m| format!("[model: {m}]")),
                );
                parts.push(
                    str(v("effort"))
                        .filter(|e| !e.is_empty())
                        .map(|e| format!("[effort: {e}]")),
                );
                parts.push(
                    v("ultracode").map(|u| format!("[ultracode: {}]", if truthy(Some(u)) { "on" } else { "off" })),
                );
                for f in v("files").and_then(Value::as_array).into_iter().flatten() {
                    let name = js::js_slice(str(get(f, "name")).unwrap_or_default(), 100);
                    let kb = check::base64_bytes(str(get(f, "data")).unwrap_or_default()).div_ceil(1024);
                    parts.push(Some(format!("[file: {name}, {kb}KB]")));
                }
                parts.push(str(v("via")).filter(|x| !x.is_empty()).map(|x| format!("[via: {x}]")));
                join(parts)
            }
            "session.launch" => join(vec![
                Some(s("cwd").to_owned()),
                truthy(v("trust")).then(|| "[trust]".to_owned()),
                (s("agent") == "codex").then(|| "[codex]".to_owned()),
                str(v("model"))
                    .filter(|m| !m.is_empty() && *m != "default")
                    .map(|m| format!("[model: {m}]")),
                str(v("effort"))
                    .filter(|e| !e.is_empty())
                    .map(|e| format!("[effort: {e}]")),
            ]),
            "folder.create" => posix_join(s("parent"), s("name")),
            "repo.clone" => {
                let to = if truthy(v("name")) {
                    posix_join(s("parent"), s("name"))
                } else {
                    s("parent").to_owned()
                };
                format!("{} → {to}", s("repo"))
            }
            "repo.register" | "repo.unregister" => js::js_slice(s("path"), 300),
            "session.rename" => js::js_trim(s("name")).to_owned(),
            "session.fork" => str(v("name")).map(|n| js::js_trim(n).to_owned()).unwrap_or_default(),
            "session.remove" => {
                let session = self.session(machine, v("sessionId"));
                let name = session
                    .and_then(|x| get(x, "name").filter(|n| !n.is_null()).or_else(|| get(x, "title")))
                    .map(js::string)
                    .unwrap_or_default();
                join(vec![
                    Some(name),
                    str(v("via")).filter(|x| !x.is_empty()).map(|x| format!("[via: {x}]")),
                ])
            }
            "permission.answer" => {
                check::answer_summary(cmd, self.request(machine, v("sessionId"), v("permissionId")).as_ref())
            }
            "session.resume" | "session.wake" => s("sessionId").to_owned(),
            "session.end" => {
                let sessions = self.sessions(machine);
                let names: Vec<String> = v("sessionIds")
                    .and_then(Value::as_array)
                    .into_iter()
                    .flatten()
                    .map(|id| {
                        let found = sessions.iter().find(|x| get(x, "sessionId") == Some(id));
                        let pick = |k: &str| {
                            found
                                .and_then(|x| get(x, k))
                                .filter(|x| truthy(Some(x)))
                                .map(js::string)
                        };
                        pick("title").or_else(|| pick("name")).unwrap_or_else(|| js::string(id))
                    })
                    .collect();
                js::js_slice(&names.join(", "), 300)
            }
            "session.stopTask" => {
                let Some(task_id) = v("taskId") else {
                    return "[all]".into();
                };
                let task = self
                    .session(machine, v("sessionId"))
                    .and_then(|x| get(x, "background"))
                    .and_then(Value::as_array)
                    .and_then(|b| b.iter().find(|x| get(x, "id") == Some(task_id)));
                match task {
                    Some(task) => format!(
                        "{} [{}]",
                        js::js_slice(str(get(task, "title")).unwrap_or_default(), 300),
                        get(task, "kind").map(js::string).unwrap_or_default()
                    ),
                    None => js::string(task_id),
                }
            }
            "worktree.remove" => {
                let path = s("path");
                let inside: Vec<String> = self
                    .sessions(machine)
                    .iter()
                    .filter(|x| str(get(x, "cwd")).is_some_and(|c| c == path || c.starts_with(&format!("{path}/"))))
                    .map(|x| {
                        let pick = |k: &str| get(x, k).filter(|v| truthy(Some(v))).map(js::string);
                        pick("name")
                            .or_else(|| pick("title"))
                            .unwrap_or_else(|| js::js_slice(str(get(x, "sessionId")).unwrap_or_default(), 8))
                    })
                    .collect();
                join(vec![
                    Some(js::js_slice(path, 300)),
                    str(v("branch"))
                        .filter(|b| !b.is_empty())
                        .map(|b| format!("[branch: {}]", js::js_slice(b, 100))),
                    truthy(v("force")).then(|| "[force]".to_owned()),
                    (!inside.is_empty()).then(|| format!("[sessions: {}]", js::js_slice(&inside.join(", "), 300))),
                    str(v("via")).filter(|x| !x.is_empty()).map(|x| format!("[via: {x}]")),
                ])
            }
            "daemon.update" => {
                let from = self
                    .machines
                    .get(machine)
                    .and_then(|m| m.get("daemonVersion"))
                    .and_then(Value::as_str)
                    .unwrap_or("?");
                format!("{from} → {}", s("version"))
            }
            _ => String::new(),
        }
    }

    /// A command that asks for more than the working server's gasho-daemon can do: the error to show.
    fn unsupported(&self, machine: Option<&str>, cmd: &Value) -> Option<String> {
        let m = machine.and_then(|id| self.machines.get(id));
        let mf = |k: &str| m.and_then(|m| m.get(k));
        let version = mf("daemonVersion").and_then(Value::as_str);
        let t = str(get(cmd, "type")).unwrap_or_default();
        let old = |what: &str| Some(format!("この working server の gasho-daemon は古いため、{what}"));
        match t {
            "daemon.update" => {
                let update = mf("update");
                if update
                    .and_then(|u| get(u, "canUpdate"))
                    .is_some_and(|c| truthy(Some(c)))
                {
                    return None;
                }
                return Some(
                    update
                        .and_then(|u| str(get(u, "reason")))
                        .unwrap_or(check::UPDATE_TOO_OLD)
                        .to_owned(),
                );
            }
            "session.launch" if str(get(cmd, "agent")) == Some("codex") && m.is_some() => {
                let codex = mf("agents").and_then(|a| get(a, "codex")).filter(|c| truthy(Some(c)));
                if !codex.and_then(|c| get(c, "canLaunch")).is_some_and(|c| truthy(Some(c))) {
                    return Some(if codex.is_some() {
                        "この working server の gasho-daemon は古いため、Codex のセッションを起動できません。gasho-daemon を更新してください。".into()
                    } else {
                        "この working server では Codex を使えません。Codex を入れて、gasho-daemon を更新してください。"
                            .into()
                    });
                }
            }
            "file.write" => {
                return if m.is_none() || version_at_least(version, FILES_SINCE.0, FILES_SINCE.1) {
                    None
                } else {
                    Some(FILES_TOO_OLD.into())
                };
            }
            "repo.register" | "repo.unregister" => {
                let connected = mf("connected").is_some_and(|c| truthy(Some(c)));
                return if !connected || mf("repos").is_some_and(|r| truthy(Some(r))) {
                    None
                } else {
                    old("リポジトリを登録できません。gasho-daemon を更新してください。")
                };
            }
            "worktree.remove" => {
                return if m.is_none() || truthy(mf("canRemoveWorktree")) {
                    None
                } else {
                    old("worktree を削除できません。gasho-daemon を更新してください。")
                };
            }
            "session.end" => {
                return if m.is_none() || truthy(mf("canEnd")) {
                    None
                } else {
                    old("Gasho の外で開いている会話を終了できません。gasho-daemon を更新してください。")
                };
            }
            "session.skills" => {
                return if m.is_none() || truthy(mf("canListSkills")) {
                    None
                } else {
                    old("スキルの候補を出せません。gasho-daemon を更新してください。")
                };
            }
            "session.history" | "session.resume" => {
                return if m.is_none() || truthy(mf("canResume")) {
                    None
                } else {
                    old("過去の会話を一覧にも開き直しもできません。gasho-daemon を更新してください。")
                };
            }
            "permission.answer" if str(get(cmd, "decision")) != Some("deny") => {
                let r = machine.and_then(|id| self.request(id, get(cmd, "sessionId"), get(cmd, "permissionId")));
                let tool = r.as_ref().and_then(|r| str(get(r, "toolName")));
                if tool == Some("AskUserQuestion") {
                    if !r
                        .as_ref()
                        .and_then(|r| get(r, "questions"))
                        .is_some_and(|q| truthy(Some(q)))
                    {
                        return old("Gasho からは質問に答えられません。端末か公式アプリで答えてください。");
                    }
                    let answered = get(cmd, "answers")
                        .and_then(Value::as_array)
                        .is_some_and(|a| !a.is_empty());
                    if !answered {
                        return Some(
                            "質問には、選んだ答えを添えて答えてください。画面を読み込み直すと、答えを選べます。".into(),
                        );
                    }
                }
                if tool == Some("ExitPlanMode") && r.as_ref().and_then(|r| get(r, "plan")).is_none() {
                    return old("Gasho からは計画を承認できません。端末か公式アプリで答えてください。");
                }
                return None;
            }
            "session.rename" | "session.fork" | "session.remove" => {
                if m.is_none() || version_at_least(version, SESSION_ACTIONS_SINCE.0, SESSION_ACTIONS_SINCE.1) {
                    return None;
                }
                return old("セッションの名前の変更、フォーク、削除を扱えません。gasho-daemon を更新してください。");
            }
            _ => {}
        }
        let trust = t == "session.launch" && truthy(get(cmd, "trust"));
        if t == "folder.create" || t == "repo.clone" || trust {
            if m.is_none() || version_at_least(version, FOLDER_ACTIONS_SINCE.0, FOLDER_ACTIONS_SINCE.1) {
                return None;
            }
            return if t == "session.launch" {
                old("Gasho からフォルダーを信頼できません。gasho-daemon を更新してください。")
            } else {
                old("フォルダーの作成と clone を扱えません。gasho-daemon を更新してください。")
            };
        }
        if t != "session.input" {
            return None;
        }
        let features: Vec<String> = match mf("features").and_then(Value::as_array) {
            Some(f) => f.iter().filter_map(|x| x.as_str().map(str::to_owned)).collect(),
            None => check::legacy_features(version),
        };
        let has = |f: &str| features.iter().any(|x| x == f);
        let files = get(cmd, "files").and_then(Value::as_array).map_or(0, Vec::len);
        let missing: Vec<&str> = [
            (get(cmd, "model").is_some() && !has("model")).then_some("モデル"),
            (get(cmd, "effort").is_some() && !has("effort")).then_some("Effort"),
            (get(cmd, "ultracode").is_some() && !has("ultracode")).then_some("Ultracode"),
            (files > 0 && !has("files")).then_some("ファイルの添付"),
        ]
        .into_iter()
        .flatten()
        .collect();
        if missing.is_empty() {
            return None;
        }
        old(&format!(
            "次のものを扱えません：{}。gasho-daemon を更新してください。",
            missing.join("、")
        ))
    }

    fn on_client_close(&mut self, conn: ConnId) {
        self.clients.shift_remove(&conn);
        self.presence.remove(&conn);
        self.commands.retain(|_, c| c.client != conn);
        self.pending.retain(|_, r| r.client != conn);
        self.on_plugin_client_close(conn);
    }

    // ---- devices ----

    /// Closes connections of devices revoked elsewhere (the command line), and takes their machines off the browsers.
    async fn check_revocations(&mut self) -> Result<()> {
        let mut ids: Vec<String> = self.machines.keys().cloned().collect();
        for c in self.clients.values() {
            if !ids.contains(&c.device_id) {
                ids.push(c.device_id.clone());
            }
        }
        let revoked = self.store.revoked_since(&ids).await?;
        if !revoked.is_empty() {
            self.disconnect_revoked(&revoked).await?;
        }
        Ok(())
    }

    async fn disconnect_revoked(&mut self, ids: &[String]) -> Result<()> {
        for id in ids {
            if let Some(conn) = self.daemons.remove(id)
                && let Some(d) = self.daemon_conns.get(&conn)
            {
                self.push(
                    &d.out,
                    Out::Close(CLOSE_INVALID_CREDENTIALS, "registration revoked".into()),
                );
            }
            let gone: Vec<ConnId> = self
                .clients
                .iter()
                .filter(|(_, c)| &c.device_id == id)
                .map(|(k, _)| *k)
                .collect();
            for conn in gone {
                if let Some(c) = self.clients.shift_remove(&conn) {
                    self.push(&c.out, Out::Close(CLOSE_UNAUTHORIZED, "registration revoked".into()));
                }
                self.presence.remove(&conn);
                self.on_plugin_client_close(conn);
            }
            self.memory.shift_remove(id);
            self.usage_reads.remove(id);
            self.usage.shift_remove(id);
            self.usage_answered.remove(id);
            self.tell_token_days.remove(id);
            if self.machines.shift_remove(id).is_some() {
                let error = "working server の登録が外されました。";
                self.fail_pending(|r| r.machine.as_str() == Some(id), error);
                self.fail_commands(|c| c.machine.as_str() == Some(id), error);
                self.fail_media(id, error);
                self.broadcast(&json!({ "type": "machine.removed", "id": id }));
                self.on_plugin_daemon_close(id).await?;
            }
        }
        Ok(())
    }

    // ---- helpers ----

    /// Names a worktree of a machine, or takes its name away, for every browser.
    async fn name_worktree(&mut self, machine: &str, dir: Option<&Value>, name: Option<&Value>) -> Result<Value> {
        if let Some(wrong) = check::folder_error(dir) {
            return Ok(json!({ "ok": false, "error": wrong }));
        }
        let given = match check::worktree_name_of(name) {
            Ok(n) => n,
            Err(e) => return Ok(json!({ "ok": false, "error": e })),
        };
        let dir = str(dir).unwrap_or_default();
        self.store.set_worktree_name(machine, dir, given.as_deref()).await?;
        let names = self.store.worktree_names(machine).await?;
        if let Some(m) = self.machines.get_mut(machine) {
            js::set(m, "worktreeNames", names.map(Value::Object));
        }
        self.broadcast_machine(machine);
        Ok(json!({ "ok": true }))
    }

    /// Asks a working server to read its plan usage again, unless what is known is younger than `max_age_ms` or a
    /// read is under way.
    fn read_usage(&mut self, id: &str, max_age_ms: f64) {
        let Some(&daemon) = self.daemons.get(id) else { return };
        let can = self.machines.get(id).is_some_and(|m| truthy(m.get("canReadUsage")));
        if !can || self.usage_reads.contains_key(id) {
            return;
        }
        let known = self.usage.get(id).cloned();
        let failed = known.as_ref().is_some_and(|k| truthy(get(k, "error")));
        let max_age = if failed { max_age_ms.min(60_000.0) } else { max_age_ms };
        if let Some(&answered) = self.usage_answered.get(id)
            && ((now() - answered) as f64) < max_age.max(0.0)
        {
            return;
        }
        self.timers += 1;
        let generation = self.timers;
        self.after(USAGE_WAIT_MS, Timer::Usage(id.to_owned(), generation));
        self.usage_reads.insert(id.to_owned(), generation);
        let mut reading = known.unwrap_or_else(|| json!({}));
        reading["reading"] = Value::Bool(true);
        self.usage.insert(id.to_owned(), reading.clone());
        self.broadcast(&json!({ "type": "machine.usage", "machine": id, "usage": reading }));
        self.send_daemon(daemon, &json!({ "type": "usage.get" }));
    }

    /// What is known of a working server's plan usage, to every browser; a read under way is over.
    fn set_usage(&mut self, id: &str, mut usage: Value) {
        self.usage_reads.remove(id);
        if let Value::Object(u) = &mut usage {
            u.remove("reading");
        }
        self.usage.insert(id.to_owned(), usage.clone());
        self.broadcast(&json!({ "type": "machine.usage", "machine": id, "usage": usage }));
    }

    /// Stops telling a working server's memory, to the browsers too, when it was known.
    fn forget_memory(&mut self, id: &str) {
        if self.memory.shift_remove(id).is_some() {
            self.broadcast(&json!({ "type": "machine.memory", "machine": id }));
        }
    }

    fn fail_request(&self, req: &PendingRequest, error: &str) {
        let out = match req.kind {
            RequestKind::Graph => js::object([
                ("type", Some(Value::from("git.graph"))),
                ("machine", Some(req.machine.clone())),
                ("sessionId", Some(req.session_id.clone())),
                ("repo", req.repo.clone()),
                ("error", Some(Value::from(error))),
            ]),
            RequestKind::Dir | RequestKind::File if req.path.is_some() => js::object([
                (
                    "type",
                    Some(Value::from(if matches!(req.kind, RequestKind::Dir) {
                        "dir"
                    } else {
                        "file"
                    })),
                ),
                ("machine", Some(req.machine.clone())),
                ("sessionId", Some(req.session_id.clone())),
                ("path", req.path.clone()),
                ("error", Some(Value::from(error))),
            ]),
            _ => js::object([
                ("type", Some(Value::from("transcript.page"))),
                ("machine", Some(req.machine.clone())),
                ("sessionId", Some(req.session_id.clone())),
                ("entries", Some(json!([]))),
                ("start", Some(json!(0))),
                ("total", Some(json!(0))),
                ("error", Some(Value::from(error))),
            ]),
        };
        self.send_client(req.client, &out);
    }

    fn fail_pending(&mut self, matches: impl Fn(&PendingRequest) -> bool, error: &str) {
        let ids: Vec<String> = self
            .pending
            .iter()
            .filter(|(_, r)| matches(r))
            .map(|(k, _)| k.clone())
            .collect();
        for id in ids {
            if let Some(r) = self.pending.remove(&id) {
                self.fail_request(&r, error);
            }
        }
    }

    fn fail_commands(&mut self, matches: impl Fn(&PendingCommand) -> bool, error: &str) {
        let ids: Vec<String> = self
            .commands
            .iter()
            .filter(|(_, c)| matches(c))
            .map(|(k, _)| k.clone())
            .collect();
        for id in ids {
            if let Some(c) = self.commands.remove(&id) {
                let out = json!({ "type": "command.result", "requestId": c.client_request_id, "machine": c.machine, "result": { "ok": false, "error": error } });
                self.send_client(c.client, &out);
            }
        }
    }

    fn on_timer(&mut self, timer: Timer) {
        let no_answer = "working server から応答がありません。";
        match timer {
            Timer::Request(id) => {
                if let Some(r) = self.pending.remove(&id) {
                    self.fail_request(&r, no_answer);
                }
            }
            Timer::Command(id) => {
                if let Some(c) = self.commands.remove(&id) {
                    let out = js::object([
                        ("type", Some(Value::from("command.result"))),
                        ("requestId", Some(c.client_request_id).filter(|v| !v.is_null())),
                        ("machine", Some(c.machine).filter(|v| !v.is_null())),
                        ("result", Some(json!({ "ok": false, "error": no_answer }))),
                    ]);
                    self.send_client(c.client, &out);
                }
            }
            Timer::Media(id) => {
                if let Some(r) = self.media_parts.remove(&id) {
                    let _ = r.done.send(MediaAnswer::Failed {
                        status: 504,
                        error: no_answer.into(),
                    });
                }
            }
            Timer::PluginCall(id) => self.on_plugin_call_timeout(&id),
            Timer::Usage(id, generation) => {
                if self.usage_reads.get(&id) != Some(&generation) {
                    return;
                }
                self.usage_reads.remove(&id);
                self.usage_answered.insert(id.clone(), now());
                let known = self
                    .usage
                    .get(&id)
                    .and_then(|u| get(u, "usage"))
                    .filter(|u| truthy(Some(u)))
                    .cloned();
                self.set_usage(
                    &id,
                    js::object([
                        ("usage", known),
                        ("error", Some(Value::from("使用量の上限を、時間内に読めませんでした。"))),
                    ]),
                );
            }
        }
    }
}

/// `path.posix.join(a, b)`.
fn posix_join(a: &str, b: &str) -> String {
    let joined = if a.is_empty() {
        b.to_owned()
    } else if b.is_empty() {
        a.to_owned()
    } else {
        format!("{a}/{b}")
    };
    let absolute = joined.starts_with('/');
    let mut parts: Vec<&str> = Vec::new();
    for p in joined.split('/') {
        match p {
            "" | "." => {}
            ".." => {
                if parts.last().is_some_and(|l| *l != "..") {
                    parts.pop();
                } else if !absolute {
                    parts.push("..");
                }
            }
            other => parts.push(other),
        }
    }
    let body = parts.join("/");
    let trailing = joined.ends_with('/') && !body.is_empty();
    match (absolute, body.is_empty()) {
        (true, _) => format!("/{body}{}", if trailing { "/" } else { "" }),
        (false, true) => ".".into(),
        (false, false) => format!("{body}{}", if trailing { "/" } else { "" }),
    }
}

/// What a working server answered for a part of a file, kept to what can be handed to a browser as an image or a video.
fn media_answer_of(msg: &Value, offset: i64, length: i64) -> MediaAnswer {
    let wrong = || MediaAnswer::Failed {
        status: 502,
        error: "working server の答えが正しくありません。".into(),
    };
    let Some(p) = get(msg, "media").filter(|p| truthy(Some(p))) else {
        let status = if truthy(get(msg, "notFound")) { 404 } else { 403 };
        let error = str(get(msg, "error")).map_or_else(|| "読めませんでした。".to_owned(), |e| js::js_slice(e, 500));
        return MediaAnswer::Failed { status, error };
    };
    let whole = |k: &str| safe_integer(get(p, k)).filter(|n| *n >= 0);
    let mime = str(get(p, "mime")).filter(|m| is_media_mime(m));
    let (Some(mime), Some(size), Some(mtime)) = (mime, whole("size"), whole("mtime")) else {
        return wrong();
    };
    if safe_integer(get(p, "offset")) != Some(offset) {
        return wrong();
    }
    let Some(data) = str(get(p, "data")).filter(|d| check::is_base64(d)) else {
        return wrong();
    };
    use base64::Engine;
    let bytes = base64::engine::general_purpose::STANDARD
        .decode(data.trim_end_matches('='))
        .or_else(|_| base64::engine::general_purpose::STANDARD_NO_PAD.decode(data.trim_end_matches('=')))
        .unwrap_or_default();
    let n = bytes.len() as i64;
    if n > length || offset + n > size {
        return wrong();
    }
    MediaAnswer::Part {
        mime: mime.to_lowercase(),
        size,
        mtime,
        offset,
        bytes,
    }
}

/// `^(?:image|video)\/[\w.+-]{1,100}$`.
fn is_media_mime(m: &str) -> bool {
    let Some((kind, sub)) = m.split_once('/') else {
        return false;
    };
    (kind == "image" || kind == "video")
        && (1..=100).contains(&sub.len())
        && sub.bytes().all(|c| c.is_ascii_alphanumeric() || b"_.+-".contains(&c))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn joins() {
        assert_eq!(posix_join("/a/b", "c"), "/a/b/c");
        assert_eq!(posix_join("/a/b/", "../c"), "/a/c");
        assert_eq!(posix_join("/", "x"), "/x");
    }
}
