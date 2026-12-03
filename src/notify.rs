//! Which hook events become notifications, and which notifications only repeat what the user knows (notify.ts of the
//! TypeScript gasho-hub, 4rtofl/Gasho 3cbef57).
use std::collections::HashMap;

use serde_json::{Map, Value, json};

/// What a session is called in a notification: its title, its name, its folder's last part, or its id's start.
pub fn session_label(s: Option<&Value>, session_id: &str) -> String {
    let get = |k: &str| {
        s.and_then(|s| s.get(k))
            .and_then(Value::as_str)
            .filter(|v| !v.is_empty())
    };
    if let Some(t) = get("title") {
        return t.to_owned();
    }
    if let Some(n) = get("name") {
        return n.to_owned();
    }
    if let Some(cwd) = get("cwd") {
        return cwd.split('/').rfind(|p| !p.is_empty()).unwrap_or(cwd).to_owned();
    }
    session_id.chars().take(8).collect()
}

const MAX_TITLE: usize = 120;
const MAX_BODY: usize = 300;
const MAX_PLUGIN_ID: usize = 32;

/// JavaScript's slice(0, n): the first n UTF-16 units (a pair cut in two is left as it is cut, here dropped).
pub fn js_slice(s: &str, n: usize) -> String {
    let mut out = String::new();
    let mut units = 0;
    for c in s.chars() {
        units += c.len_utf16();
        if units > n {
            break;
        }
        out.push(c);
    }
    out
}

/// JavaScript's trim(): white space and line ends at both ends.
pub fn js_trim(s: &str) -> &str {
    s.trim_matches(|c: char| c.is_whitespace() || c == '\u{feff}')
}

/// What a plugin says of a Stop (plugin API 1.15), when it can be shown.
fn plugin_notification(ev: &Value) -> Option<Value> {
    let n = ev.get("notification")?;
    let plugin = n.get("plugin")?.as_str()?;
    let title = n.get("title")?.as_str()?;
    if js_trim(title).is_empty() {
        return None;
    }
    let mut out = json!({ "plugin": js_slice(plugin, MAX_PLUGIN_ID), "title": js_slice(js_trim(title), MAX_TITLE) });
    if let Some(body) = n.get("body").and_then(Value::as_str).filter(|b| !js_trim(b).is_empty()) {
        out["body"] = Value::from(js_slice(js_trim(body), MAX_BODY));
    }
    Some(out)
}

/// A hook event as kept and shown: what a plugin says of a Stop cut to what a notification holds, or left out.
pub fn bounded_hook(ev: &Map<String, Value>) -> Map<String, Value> {
    if !ev.contains_key("notification") {
        return ev.clone();
    }
    let mut rest = ev.clone();
    rest.remove("notification");
    if let Some(n) = plugin_notification(&Value::Object(ev.clone())) {
        rest.insert("notification".into(), n);
    }
    rest
}

fn summary(ev: &Value) -> Option<Value> {
    ev.get("summary")
        .filter(|s| !matches!(s, Value::Null | Value::Bool(false)) && *s != "" && *s != 0)
        .cloned()
}

/// The notification a hook event deserves, if any.
pub fn notification_for(machine: &str, ev: &Value, session: Option<&Value>, id: String) -> Option<Value> {
    let session_id = ev.get("sessionId").and_then(Value::as_str).unwrap_or_default();
    let label = session_label(session, session_id);
    let mut n = json!({ "id": id, "machine": machine, "sessionId": session_id, "at": ev.get("at").cloned().unwrap_or(Value::Null), "read": false });
    let set = |n: &mut Value, kind: &str, title: String, body: Option<Value>| {
        n["kind"] = Value::from(kind);
        n["title"] = Value::from(title);
        if let Some(b) = body {
            n["body"] = b;
        }
    };
    let event = ev.get("event").and_then(Value::as_str).unwrap_or_default();
    let notification_type = ev.get("notificationType").and_then(Value::as_str);
    match event {
        "Stop" => {
            if let Some(said) = plugin_notification(ev) {
                set(
                    &mut n,
                    "done",
                    said["title"].as_str().unwrap_or_default().to_owned(),
                    said.get("body").cloned(),
                );
                n["plugin"] = said["plugin"].clone();
            } else {
                set(&mut n, "done", format!("{label} の応答が終わりました"), summary(ev));
            }
        }
        "StopFailure" => set(&mut n, "error", format!("{label} がエラーで止まりました"), summary(ev)),
        "Notification" if notification_type == Some("permission_prompt") => {
            let requests = session
                .and_then(|s| s.get("permissionRequests"))
                .and_then(Value::as_array);
            let r = requests.and_then(|r| r.last());
            let tool = r.and_then(|r| r.get("toolName")).and_then(Value::as_str);
            let r_summary = || {
                r.and_then(|r| r.get("summary"))
                    .filter(|s| s.as_str().is_some_and(|s| !s.is_empty()))
                    .cloned()
            };
            match tool {
                Some("AskUserQuestion") => {
                    let has = r.and_then(|r| r.get("questions")).is_some_and(|q| !q.is_null());
                    set(
                        &mut n,
                        "permission",
                        format!("{label} が質問しています"),
                        if has { r_summary() } else { None },
                    );
                }
                Some("ExitPlanMode") => {
                    let has = r.and_then(|r| r.get("plan")).is_some();
                    set(
                        &mut n,
                        "permission",
                        format!("{label} が計画の承認を待っています"),
                        if has { r_summary() } else { None },
                    );
                }
                _ => set(
                    &mut n,
                    "permission",
                    format!("{label} が権限の確認を待っています"),
                    summary(ev),
                ),
            }
        }
        "Notification" if notification_type == Some("idle_prompt") => {
            set(&mut n, "idle", format!("{label} が入力を待っています"), summary(ev))
        }
        _ => return None,
    }
    Some(n)
}

#[derive(Default)]
struct GateState {
    told: bool,
    automatic: bool,
    last: Option<String>,
}

/// Keeps notifications that only repeat what the user knows from reaching them (#91), per session. In memory only.
#[derive(Default)]
pub struct NotificationGate {
    sessions: HashMap<String, GateState>,
}

impl NotificationGate {
    /// The id of the last notification sent for a session, to know beforehand whether it is still unread.
    pub fn last(&self, machine: &str, session_id: &str) -> Option<String> {
        self.sessions
            .get(&format!("{machine}/{session_id}"))
            .and_then(|s| s.last.clone())
    }

    /// Whether to send `n` (made of `ev`); `unread` says whether the session's last notification is still unread.
    pub fn pass(&mut self, machine: &str, ev: &Value, n: Option<&Value>, unread: impl FnOnce(&str) -> bool) -> bool {
        let session_id = ev.get("sessionId").and_then(Value::as_str).unwrap_or_default();
        let key = format!("{machine}/{session_id}");
        let event = ev.get("event").and_then(Value::as_str).unwrap_or_default();
        if event == "SessionEnd" {
            self.sessions.remove(&key);
            return n.is_some();
        }
        let s = self.sessions.entry(key).or_default();
        let mut send = n.is_some();
        let plugin = n.and_then(|n| n.get("plugin")).is_some();
        if event == "UserPromptSubmit" {
            s.told = false;
            s.automatic = ev.get("automatic") == Some(&Value::Bool(true));
        } else if event == "Stop" || event == "StopFailure" {
            if event == "Stop"
                && !plugin
                && s.automatic
                && let Some(last) = &s.last
                && unread(last)
            {
                send = false;
            }
            s.automatic = false;
            s.told = true;
        } else if event == "Notification" && ev.get("notificationType").and_then(Value::as_str) == Some("idle_prompt") {
            if s.told {
                send = false;
            }
            s.told = true;
        } else {
            s.told = false;
        }
        if send && let Some(id) = n.and_then(|n| n.get("id")).and_then(Value::as_str) {
            s.last = Some(id.to_owned());
        }
        send
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// hub.test.ts's session.
    fn session() -> Value {
        json!({ "sessionId": "s1", "cwd": "/home/rg/repos/Bobert", "title": "プラグインの整理", "status": "idle", "rcMode": "server", "prLinks": [], "managed": true })
    }

    /// apps/hub/test/hub.test.ts:309 (4rtofl/Gasho 3cbef57).
    #[test]
    fn notification_for_covers_permission_idle_and_errors_and_ignores_other_events() {
        let s = session();
        let ev = |extra: Value| {
            let mut e = json!({ "sessionId": "s1", "at": 1 });
            for (k, v) in extra.as_object().unwrap() {
                e[k] = v.clone();
            }
            e
        };
        let kind = |n: Option<Value>| n.and_then(|n| n["kind"].as_str().map(str::to_owned));
        assert_eq!(
            kind(notification_for(
                "m",
                &ev(json!({ "event": "Notification", "notificationType": "permission_prompt" })),
                Some(&s),
                "1".into()
            ))
            .as_deref(),
            Some("permission")
        );
        assert_eq!(
            kind(notification_for(
                "m",
                &ev(json!({ "event": "Notification", "notificationType": "idle_prompt" })),
                Some(&s),
                "2".into()
            ))
            .as_deref(),
            Some("idle")
        );
        assert_eq!(
            kind(notification_for(
                "m",
                &ev(json!({ "event": "StopFailure" })),
                Some(&s),
                "3".into()
            ))
            .as_deref(),
            Some("error")
        );
        assert_eq!(
            notification_for("m", &ev(json!({ "event": "PreToolUse" })), Some(&s), "4".into()),
            None
        );
        assert_eq!(
            notification_for("m", &ev(json!({ "event": "Stop" })), None, "5".into()).map(|n| n["title"].clone()),
            Some(json!("s1 の応答が終わりました"))
        );
    }
}
