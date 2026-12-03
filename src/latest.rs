//! The latest published versions of gasho-daemon and of the Gasho server (latest.ts of the TypeScript gasho-hub, which
//! asked npm). The Rust gasho-hub reads them from gasho.4rtofl.org (Gasho.Hub#4): `<base>/latest.json` is the latest
//! release's manifest.json, `{ "version": "1.2.3", "platforms": { … } }`, and is 404 while there are pre-releases
//! only, as Gasho.Daemon's release.rs reads it. Browsers show them beside what each working server and the Gasho
//! server run, and offer the updates.
use std::future::Future;
use std::pin::Pin;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use serde_json::{Map, Value};
use tokio::sync::broadcast;

/// Where gasho-daemon's releases are (the same name and default as gasho-daemon's install.rs).
pub const DAEMON_RELEASES_ENV: &str = "GASHO_DAEMON_RELEASES";
pub const DEFAULT_DAEMON_RELEASES: &str = "https://gasho.4rtofl.org/daemon";
/// Where the Gasho server's releases are.
pub const HUB_RELEASES_ENV: &str = "GASHO_HUB_RELEASES";
pub const DEFAULT_HUB_RELEASES: &str = "https://gasho.4rtofl.org/hub";
/// How often the versions are looked up.
pub const LATEST_INTERVAL: Duration = Duration::from_secs(30 * 60);
/// A browser's "check now" does not look them up again sooner than this after the last time.
const MIN_RECHECK_MS: i64 = 15_000;
const LOOKUP_TIMEOUT_S: i64 = 60;
/// A latest.json is a few hundred bytes; past this it is not one.
const JSON_LIMIT: usize = 1024 * 1024;

/// Which program's version.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Which {
    Daemon,
    Hub,
}

/// What a look-up gave: the version, None while none is published (404), or why it could not be read.
pub type Found = Result<Option<String>, String>;
pub type Lookup = Arc<dyn Fn(Which) -> Pin<Box<dyn Future<Output = Found> + Send>> + Send + Sync>;

/// `x.y.z`, each part at most 9 digits (latest.ts's VERSION_RE).
pub fn is_version(v: &str) -> bool {
    let parts: Vec<&str> = v.split('.').collect();
    parts.len() == 3
        && parts
            .iter()
            .all(|p| (1..=9).contains(&p.len()) && p.bytes().all(|b| b.is_ascii_digit()))
}

/// The version a latest.json says.
///
/// # Errors
///
/// When it is not JSON or says no version.
pub fn parse_latest(text: &str) -> Result<String, String> {
    let v: Value = serde_json::from_str(text).map_err(|e| format!("latest.json が JSON ではありません：{e}"))?;
    match v.get("version").and_then(Value::as_str) {
        Some(version) if is_version(version) => Ok(version.to_owned()),
        _ => Err("latest.json に版がありません。".into()),
    }
}

/// Reads `<base>/latest.json` with Laravel Rust's HTTP client, inside the application's `context`.
pub async fn fetch_latest(base: &str, context: Option<laravel::context::Context>) -> Found {
    use laravel::prelude::*;
    let url = format!("{}/latest.json", base.trim_end_matches('/'));
    let get = laravel::http::client::get(url.clone())
        .user_agent(format!("gasho-hub/{}", crate::VERSION))
        .accept_json()
        .timeout(LOOKUP_TIMEOUT_S.seconds())
        .send();
    let res = match context {
        Some(context) => context.scope(get).await,
        None => get.await,
    }
    .map_err(|e| format!("{url} を読めませんでした：{e}"))?;
    match res.status().as_u16() {
        200 => {}
        404 => return Ok(None),
        s => return Err(format!("{url} を読めませんでした：HTTP {s}")),
    }
    if res.bytes().len() > JSON_LIMIT {
        return Err(format!("{url} を読めませんでした：大きすぎます"));
    }
    parse_latest(&res.text()).map(Some).map_err(|e| format!("{url}: {e}"))
}

/// The look-ups of gasho.4rtofl.org (or what GASHO_DAEMON_RELEASES and GASHO_HUB_RELEASES say).
pub fn releases_lookup(context: Option<laravel::context::Context>) -> Lookup {
    let base = |env: &str, default: &str| {
        std::env::var(env)
            .ok()
            .filter(|b| !b.is_empty())
            .unwrap_or_else(|| default.to_owned())
    };
    let daemon = base(DAEMON_RELEASES_ENV, DEFAULT_DAEMON_RELEASES);
    let hub = base(HUB_RELEASES_ENV, DEFAULT_HUB_RELEASES);
    Arc::new(move |which| {
        let base = if which == Which::Daemon {
            daemon.clone()
        } else {
            hub.clone()
        };
        let context = context.clone();
        Box::pin(async move { fetch_latest(&base, context).await })
    })
}

/// The latest versions as browsers get them (LatestVersions in @gasho/protocol), kept and looked up again.
pub struct LatestCheck {
    state: Mutex<Map<String, Value>>,
    lookup: Lookup,
    /// Each new state, for the relay to pass on.
    pub changes: broadcast::Sender<Value>,
}

impl LatestCheck {
    pub fn new(lookup: Lookup) -> Arc<Self> {
        Arc::new(Self {
            state: Mutex::new(Map::new()),
            lookup,
            changes: broadcast::channel(16).0,
        })
    }

    /// What is known now.
    pub fn latest(&self) -> Value {
        Value::Object(self.state.lock().expect("latest").clone())
    }

    /// Looks the versions up now and every interval after.
    pub fn start(self: &Arc<Self>) {
        let me = self.clone();
        tokio::spawn(async move {
            let mut every = tokio::time::interval(LATEST_INTERVAL);
            loop {
                every.tick().await;
                me.check(false).await;
            }
        });
    }

    fn emit(&self) {
        let _ = self.changes.send(self.latest());
    }

    /// Looks the versions up, unless a look-up is under way (or, when a browser asked, one was just done: what is
    /// known is said again).
    pub async fn check(&self, asked: bool) {
        {
            let mut state = self.state.lock().expect("latest");
            if state.get("checking") == Some(&Value::Bool(true)) {
                return;
            }
            let checked_at = state.get("checkedAt").and_then(Value::as_i64);
            if asked && checked_at.is_some_and(|at| crate::auth::now_ms() - at < MIN_RECHECK_MS) {
                drop(state);
                return self.emit();
            }
            state.insert("checking".into(), Value::Bool(true));
        }
        self.emit();
        // Each on its own: the Gasho server's is not there until its first release (404).
        let (daemon, hub) = tokio::join!((self.lookup)(Which::Daemon), (self.lookup)(Which::Hub));
        let mut state = self.state.lock().expect("latest");
        let mut next = Map::new();
        next.insert("checkedAt".into(), Value::from(crate::auth::now_ms()));
        let keep = |next: &mut Map<String, Value>, key: &str| {
            if let Some(v) = state.get(key) {
                next.insert(key.into(), v.clone());
            }
        };
        match daemon {
            Ok(Some(v)) => {
                next.insert("daemon".into(), Value::from(v));
            }
            Ok(None) => {
                keep(&mut next, "daemon");
                next.insert(
                    "error".into(),
                    Value::from("gasho-daemon の版は、まだ公開されていません。"),
                );
            }
            Err(e) => {
                keep(&mut next, "daemon");
                next.insert(
                    "error".into(),
                    Value::from(format!("最新の版を調べられませんでした：{e}")),
                );
            }
        }
        match hub {
            Ok(Some(v)) => {
                next.insert("hub".into(), Value::from(v));
            }
            Ok(None) => {
                keep(&mut next, "hub");
                next.insert(
                    "hubError".into(),
                    Value::from("Gasho サーバーの版は、まだ公開されていません。"),
                );
            }
            Err(e) => {
                keep(&mut next, "hub");
                next.insert(
                    "hubError".into(),
                    Value::from(format!("Gasho サーバーの最新の版を調べられませんでした：{e}")),
                );
            }
        }
        *state = next;
        drop(state);
        self.emit();
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::collections::VecDeque;

    #[test]
    fn a_latest_json_says_its_version() {
        assert_eq!(
            parse_latest(r#"{"version":"1.2.3","platforms":{}}"#),
            Ok("1.2.3".into())
        );
        assert!(parse_latest(r#"{"version":"1.2"}"#).is_err());
        assert!(parse_latest(r#"{"version":"v1.2.3"}"#).is_err());
        assert!(parse_latest("<html>").is_err());
        assert!(is_version("0.41.0") && !is_version("1.2.3-beta") && !is_version("1234567890.0.0"));
    }

    #[tokio::test]
    async fn kept_when_a_look_up_fails_and_asked_again_only_after_a_while() {
        let answers = Arc::new(Mutex::new([
            (
                Which::Daemon,
                VecDeque::from([
                    Ok(Some("1.0.0".into())),
                    Err("HTTP 500".into()),
                    Ok(Some("1.0.1".into())),
                ]),
            ),
            (
                Which::Hub,
                VecDeque::from([Ok(None), Ok(Some("1.1.0".into())), Err("timeout".into())]),
            ),
        ]));
        let asked = Arc::new(Mutex::new(Vec::new()));
        let (a, k) = (answers.clone(), asked.clone());
        let latest = LatestCheck::new(Arc::new(move |which| {
            k.lock().unwrap().push(which);
            let found = a
                .lock()
                .unwrap()
                .iter_mut()
                .find(|(w, _)| *w == which)
                .and_then(|(_, q)| q.pop_front())
                .unwrap_or(Err("no more".into()));
            Box::pin(async move { found })
        }));
        let mut seen = latest.changes.subscribe();
        latest.check(false).await;
        let now = latest.latest();
        assert_eq!(now["daemon"], "1.0.0");
        assert!(now.get("error").is_none() && now.get("hub").is_none());
        assert_eq!(now["hubError"], "Gasho サーバーの版は、まだ公開されていません。");
        assert_eq!(seen.try_recv().unwrap()["checking"], true);
        assert!(seen.try_recv().unwrap().get("checking").is_none());

        // Just looked up: a browser's "check now" is answered with what is known.
        latest.check(true).await;
        assert_eq!(asked.lock().unwrap().len(), 2);
        assert_eq!(seen.try_recv().unwrap()["daemon"], "1.0.0");

        latest.check(false).await;
        let failed = latest.latest();
        assert_eq!(failed["daemon"], "1.0.0");
        assert_eq!(failed["error"], "最新の版を調べられませんでした：HTTP 500");
        assert_eq!(failed["hub"], "1.1.0");
        assert!(failed.get("hubError").is_none() && failed.get("checking").is_none());

        latest.check(false).await;
        let after = latest.latest();
        assert_eq!(after["daemon"], "1.0.1");
        assert!(after.get("error").is_none());
        assert_eq!(after["hub"], "1.1.0");
        assert_eq!(
            after["hubError"],
            "Gasho サーバーの最新の版を調べられませんでした：timeout"
        );
    }
}
