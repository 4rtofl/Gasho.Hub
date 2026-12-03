//! The relay's part in plugins (plugin-hub.ts of the TypeScript gasho-hub, 4rtofl/Gasho 3cbef57): it tells browsers
//! which plugins are installed and how they stand, tells each gasho-daemon which daemon parts to run (and hands it their
//! code), relays the calls of web parts to daemon parts, and keeps which plugins are enabled, their settings and the
//! values their web parts share between browsers. It also adds, updates and removes plugins for browsers, from the
//! catalog. The events of daemon parts go on to every browser; the last of each topic that asked for it (retain) is
//! kept for browsers that connect later.
//!
//! What it keeps is here; what it does, with the relay's connections and machines, is in hub_plugins.rs.
use std::collections::{HashMap, HashSet};

use indexmap::IndexMap;
use serde_json::{Value, json};

use super::hub::ConnId;
use crate::js::{self, get, str};
use crate::plugins::PLUGIN_API_MAJOR;

/// The arguments of a call, at most (as JSON).
pub const MAX_PARAMS_BYTES: usize = 64 * 1024;
/// A daemon part's code that can be handed over the daemon's WebSocket (16 MB) with room to spare.
pub const MAX_CODE_BYTES: usize = 15 * 1024 * 1024;
/// The Gasho server waits this much longer than the daemon part may take, so that gasho-daemon's own answer arrives.
pub const RELAY_MARGIN_MS: u64 = 3000;
/// An event's topic (characters) and data (as JSON, in bytes), at most.
pub const MAX_TOPIC: usize = 100;
pub const MAX_EVENT_BYTES: usize = 256 * 1024;
/// Kept events (retain) of a plugin on one working server, at most: the oldest go first.
pub const MAX_RETAINED: usize = 32;
/// The shared values of a plugin's web part (useSharedState): a key (characters), one value (as JSON, in bytes), and
/// all of a plugin's keys and values together.
pub const MAX_SHARED_KEY: usize = 100;
pub const MAX_SHARED_BYTES: usize = 64 * 1024;
pub const MAX_SHARED_TOTAL: usize = 256 * 1024;

pub const OLD_DAEMON: &str =
    "この working server の gasho-daemon は古いため、プラグインを使えません。gasho-daemon を更新してください。";

/// What a connected gasho-daemon said about the plugins it runs.
pub struct DaemonStatus {
    pub api: String,
    pub plugins: HashMap<String, Value>,
}

/// A call of a web part, waiting for the working server's answer.
pub struct PendingCall {
    pub client: ConnId,
    pub client_request_id: String,
    pub machine: String,
}

#[derive(Default)]
pub struct PluginHub {
    /// What each connected gasho-daemon said about the plugins it runs (only those that know plugins say anything).
    pub status: HashMap<String, DaemonStatus>,
    pub calls: HashMap<String, PendingCall>,
    pub last_infos: String,
    /// Plugins being added, updated or removed (one thing at a time for each).
    pub busy: HashSet<String>,
    /// While the Gasho server is about to restart for an update: new calls and changes are refused.
    pub holding: Option<String>,
    /// The kept events (retain), by "<plugin>\0<machine>\0<topic>", with the version of the plugin that sent each.
    pub retained: IndexMap<String, (Value, String)>,
    /// The registry's last change the relay took in.
    pub generation: u64,
}

impl PluginHub {
    /// The kept events of daemon parts (retain), for a browser that connects.
    pub fn retained_events(&self) -> Value {
        Value::Array(self.retained.values().map(|(e, _)| e.clone()).collect())
    }

    /// The calls waiting for a working server's answer, and the plugins being added, updated or removed.
    pub fn in_flight(&self) -> usize {
        self.calls.len() + self.busy.len()
    }

    /// plugin.status of a gasho-daemon.
    pub fn on_status(&mut self, machine: &str, msg: &Value) {
        let (Some(api), Some(Value::Array(list))) = (str(get(msg, "api")), get(msg, "plugins")) else {
            return;
        };
        let mut plugins = HashMap::new();
        for p in list.iter().take(200) {
            let Some(id) = str(get(p, "id")) else { continue };
            let state = str(get(p, "state"));
            if !state.is_some_and(|s| ["running", "stopped", "off", "failed"].contains(&s)) {
                continue;
            }
            let status = js::object([
                ("id", Some(Value::from(id))),
                ("state", state.map(Value::from)),
                ("hash", str(get(p, "hash")).map(|h| Value::from(js::js_slice(h, 64)))),
                ("error", str(get(p, "error")).map(|e| Value::from(js::js_slice(e, 500)))),
            ]);
            plugins.insert(id.to_owned(), status);
        }
        self.status.insert(
            machine.to_owned(),
            DaemonStatus {
                api: js::js_slice(api, 20),
                plugins,
            },
        );
    }
}

/// `/^(\d+)\.(\d+)/`.
fn api_prefix(api: &str) -> Option<(i64, i64)> {
    let digits = |s: &str| s.bytes().take_while(u8::is_ascii_digit).count();
    let a = digits(api);
    let rest = api.get(a..)?.strip_prefix('.')?;
    let b = digits(rest);
    if a == 0 || b == 0 {
        return None;
    }
    Some((
        api[..a].parse().unwrap_or(i64::MAX),
        rest[..b].parse().unwrap_or(i64::MAX),
    ))
}

/// Whether a gasho-daemon (its plugin API `api`) runs a plugin written for `wants`: the same major as this Gasho
/// server, and a minor up to the daemon's (a 1.1 plugin may use what a 1.0 gasho-daemon does not give its daemon part).
pub fn supports(api: &str, wants: &str) -> bool {
    let Some((major, minor)) = api_prefix(api) else {
        return false;
    };
    let Some((wants_major, wants_minor)) = api_prefix(wants) else {
        return false;
    };
    major == PLUGIN_API_MAJOR && wants_major == major && minor >= wants_minor
}

/// The URL a browser loads a file of a version of a plugin from.
pub fn file_url(id: &str, hash: &str, file: &str) -> String {
    let parts: Vec<String> = file.split('/').map(js::encode_uri_component).collect();
    format!("/plugins/{}/{hash}/{}", js::encode_uri_component(id), parts.join("/"))
}

/// What a browser's plugin.request is answered with when it is refused.
pub fn response_error(request_id: &str, error: &str) -> Value {
    json!({ "type": "plugin.response", "requestId": request_id, "error": error })
}

/// What a browser's plugin.enable, plugin.setting, plugin.shared, plugin.install, plugin.update or plugin.remove is
/// answered with.
pub fn result(request_id: &str, result: Result<(), String>) -> Value {
    let result = match result {
        Ok(()) => json!({ "ok": true }),
        Err(error) => json!({ "ok": false, "error": error }),
    };
    json!({ "type": "plugin.result", "requestId": request_id, "result": result })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn daemons_run_plugins_of_their_api() {
        assert!(supports("1.21", "1.0"));
        assert!(supports("1.2x", "1.2"));
        assert!(!supports("1.1", "1.2"));
        assert!(!supports("2.0", "2.0"));
        assert!(!supports("x", "1.0"));
        assert_eq!(
            file_url("a", "0123456789abcdef", "assets/x y.js"),
            "/plugins/a/0123456789abcdef/assets/x%20y.js"
        );
    }
}
