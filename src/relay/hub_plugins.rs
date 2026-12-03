//! What the relay does for plugins (plugin-hub.ts of the TypeScript gasho-hub, 4rtofl/Gasho 3cbef57), with its
//! connections and machines; what it keeps for them is in plugins.rs.
use std::sync::Arc;

use serde_json::{Map, Value, json};

use super::{ConnId, Event, Hub, Result, Timer, now, uuid};
use crate::catalog::CatalogSource;
use crate::js::{self, get, str};
use crate::plugins::{
    DEFAULT_TIMEOUT_SECONDS, Entry, PLUGIN_API, Registry, api_problem, compare_versions, is_id, setting_problem,
    setting_value,
};
use crate::relay::plugins::{
    MAX_CODE_BYTES, MAX_EVENT_BYTES, MAX_PARAMS_BYTES, MAX_RETAINED, MAX_SHARED_BYTES, MAX_SHARED_KEY,
    MAX_SHARED_TOTAL, MAX_TOPIC, OLD_DAEMON, PendingCall, RELAY_MARGIN_MS, file_url, response_error, result, supports,
};
use crate::store::Store;

impl Hub {
    async fn plugin_enabled(&self, id: &str) -> Result<bool> {
        Ok(self.store.plugin_state(id).await?.unwrap_or(true))
    }

    /// The values of the settings the Gasho server keeps (scope "server"), with the defaults of those not set.
    async fn plugin_values(&self, id: &str, manifest: &Value) -> Result<Value> {
        plugin_values(&self.store, id, manifest).await
    }

    /// The installed plugins, as browsers see them.
    pub(super) async fn plugin_infos(&self) -> Result<Value> {
        let mut out = Vec::new();
        for e in self.registry.entries() {
            out.push(self.plugin_info(&e).await?);
        }
        Ok(Value::Array(out))
    }

    async fn plugin_info(&self, e: &Entry) -> Result<Value> {
        let r = e.revision.as_ref();
        let manifest = r.map_or_else(
            || json!({ "id": e.id, "name": e.id, "version": "", "api": "" }),
            |r| r.manifest.clone(),
        );
        let enabled = self.plugin_enabled(&e.id).await?;
        let mut info = Map::new();
        info.insert("id".into(), Value::from(e.id.clone()));
        info.insert("manifest".into(), manifest.clone());
        info.insert("dev".into(), Value::from(e.dev));
        info.insert("enabled".into(), Value::from(enabled));
        info.insert(
            "values".into(),
            if r.is_some() {
                self.plugin_values(&e.id, &manifest).await?
            } else {
                json!({})
            },
        );
        info.insert("shared".into(), Value::Object(self.store.plugin_shared(&e.id).await?));
        if let Some(r) = r {
            info.insert("hash".into(), Value::from(r.hash.clone()));
            if let Some(web) = manifest.get("web") {
                let url = |k: &str| {
                    web.get(k)
                        .and_then(Value::as_str)
                        .map(|f| Value::from(file_url(&e.id, &r.hash, f)))
                };
                info.insert("web".into(), js::object([("js", url("js")), ("css", url("css"))]));
            }
        }
        if let Some(error) = &e.error {
            info.insert("error".into(), Value::from(error.clone()));
        }
        if manifest.get("daemon").is_some() {
            let mut daemon = Map::new();
            for (id, m) in &self.machines {
                daemon.insert(id.clone(), self.plugin_daemon_state(e, enabled, m));
            }
            info.insert("daemon".into(), Value::Object(daemon));
        }
        Ok(Value::Object(info))
    }

    fn plugin_daemon_state(&self, e: &Entry, enabled: bool, m: &Map<String, Value>) -> Value {
        let id = m.get("id").and_then(Value::as_str).unwrap_or_default();
        if m.get("connected") != Some(&Value::Bool(true)) || !self.daemons.contains_key(id) {
            return json!({ "state": "offline" });
        }
        let wants = e
            .revision
            .as_ref()
            .and_then(|r| r.manifest.get("api"))
            .and_then(Value::as_str)
            .unwrap_or(PLUGIN_API);
        let Some(status) = self.plugins.status.get(id).filter(|s| supports(&s.api, wants)) else {
            return json!({ "state": "old" });
        };
        if !enabled {
            return json!({ "state": "off" });
        }
        let Some(own) = status.plugins.get(&e.id) else {
            return json!({ "state": "stopped" });
        };
        js::object([
            ("state", get(own, "state").cloned()),
            ("error", get(own, "error").cloned()),
        ])
    }

    /// What gasho-daemons are told to run.
    async fn plugin_daemon_entries(&self) -> Result<Value> {
        let mut out = Vec::new();
        for e in self.registry.entries() {
            let Some(r) = e.revision.as_ref().filter(|r| r.manifest.get("daemon").is_some()) else {
                continue;
            };
            let session_stop = r
                .manifest
                .get("permissions")
                .and_then(Value::as_array)
                .is_some_and(|p| p.iter().any(|x| x == "session.notification"));
            out.push(js::object([
                ("id", Some(Value::from(e.id.clone()))),
                ("hash", Some(Value::from(r.hash.clone()))),
                ("run", Some(Value::from(self.plugin_enabled(&e.id).await?))),
                ("settings", Some(self.plugin_values(&e.id, &r.manifest).await?)),
                ("sessionStop", session_stop.then_some(Value::Bool(true))),
            ]));
        }
        Ok(Value::Array(out))
    }

    /// What browsers see changed (a daemon part's state, a working server connected or gone).
    pub(super) async fn plugins_to_clients(&mut self) -> Result<()> {
        let plugins = self.plugin_infos().await?;
        let text = plugins.to_string();
        if text == self.plugins.last_infos {
            return Ok(());
        }
        self.plugins.last_infos = text;
        self.broadcast(&json!({ "type": "plugins", "plugins": plugins }));
        Ok(())
    }

    /// A plugin, its files, its state or its settings changed: browsers and gasho-daemons hear of it.
    pub(super) async fn plugins_changed(&mut self) -> Result<()> {
        self.forget_plugin_events().await?;
        self.plugins_to_clients().await?;
        let msg = json!({ "type": "plugins", "plugins": self.plugin_daemon_entries().await? });
        for conn in self.daemons.values() {
            self.send_daemon(*conn, &msg);
        }
        Ok(())
    }

    /// The registry read the plugins folder again (`generation`: its change, taken in once).
    pub(super) async fn on_plugins_changed(&mut self, generation: u64) -> Result<()> {
        if generation <= self.plugins.generation {
            return Ok(());
        }
        self.plugins.generation = generation;
        self.plugins_changed().await
    }

    pub(super) async fn on_plugin_daemon_ready(&mut self, conn: ConnId) -> Result<()> {
        let msg = json!({ "type": "plugins", "plugins": self.plugin_daemon_entries().await? });
        self.send_daemon(conn, &msg);
        self.plugins_to_clients().await
    }

    pub(super) async fn on_plugin_daemon_close(&mut self, machine: &str) -> Result<()> {
        self.plugins.status.remove(machine);
        let ids: Vec<String> = self
            .plugins
            .calls
            .iter()
            .filter(|(_, c)| c.machine == machine)
            .map(|(k, _)| k.clone())
            .collect();
        for id in ids {
            if let Some(c) = self.plugins.calls.remove(&id) {
                self.send_client(
                    c.client,
                    &response_error(&c.client_request_id, "working server との接続が切れました。"),
                );
            }
        }
        self.plugins_to_clients().await
    }

    pub(super) fn on_plugin_client_close(&mut self, conn: ConnId) {
        self.plugins.calls.retain(|_, c| c.client != conn);
    }

    /// plugin.status, plugin.code.get, plugin.response and plugin.event from a gasho-daemon.
    pub(super) async fn on_plugin_daemon_message(&mut self, machine: &str, conn: ConnId, msg: &Value) -> Result<()> {
        match str(get(msg, "type")).unwrap_or_default() {
            "plugin.event" => self.on_plugin_event(machine, msg).await?,
            "plugin.status" => {
                self.plugins.on_status(machine, msg);
                self.plugins_to_clients().await?;
            }
            "plugin.code.get" => {
                let (Some(plugin), Some(hash)) = (str(get(msg, "plugin")), str(get(msg, "hash"))) else {
                    return Ok(());
                };
                let registry = self.registry.clone();
                let (p, h) = (plugin.to_owned(), hash.to_owned());
                let code = tokio::task::spawn_blocking(move || registry.daemon_code(&p, &h))
                    .await
                    .ok()
                    .flatten();
                let out = match code {
                    None => {
                        json!({ "type": "plugin.code", "plugin": plugin, "hash": hash, "error": "このプラグインの版は、Gasho サーバーにもうありません。" })
                    }
                    Some(code) if code.len() > MAX_CODE_BYTES => {
                        json!({ "type": "plugin.code", "plugin": plugin, "hash": hash, "error": "daemon.js が大きすぎます。" })
                    }
                    Some(code) => json!({ "type": "plugin.code", "plugin": plugin, "hash": hash, "code": code }),
                };
                self.send_daemon(conn, &out);
            }
            "plugin.response" => {
                let Some(rid) = str(get(msg, "requestId")) else {
                    return Ok(());
                };
                if self.plugins.calls.get(rid).is_none_or(|c| c.machine != machine) {
                    return Ok(());
                }
                let c = self.plugins.calls.remove(rid).expect("checked above");
                let out = match str(get(msg, "error")) {
                    Some(error) => {
                        json!({ "type": "plugin.response", "requestId": c.client_request_id, "error": js::js_slice(error, 2000) })
                    }
                    None => js::object([
                        ("type", Some(Value::from("plugin.response"))),
                        ("requestId", Some(Value::from(c.client_request_id))),
                        ("result", get(msg, "result").cloned()),
                    ]),
                };
                self.send_client(c.client, &out);
            }
            _ => {}
        }
        Ok(())
    }

    /// An event of a daemon part: passed on to every browser when the plugin is enabled, and kept when it asks for it
    /// (retain). Others are dropped (gasho-daemon checks them already).
    async fn on_plugin_event(&mut self, machine: &str, msg: &Value) -> Result<()> {
        let Some(entry) = str(get(msg, "plugin")).and_then(|p| self.registry.get(p)) else {
            return Ok(());
        };
        let Some(r) = entry.revision.as_ref().filter(|r| r.manifest.get("daemon").is_some()) else {
            return Ok(());
        };
        if !self.plugin_enabled(&entry.id).await? {
            return Ok(());
        }
        let Some(topic) = str(get(msg, "topic"))
            .filter(|t| !t.is_empty() && js::len(t) <= MAX_TOPIC && !t.chars().any(|c| c < '\u{20}'))
        else {
            return Ok(());
        };
        let data = get(msg, "data").cloned().unwrap_or(Value::Null);
        if data.to_string().len() > MAX_EVENT_BYTES {
            return Ok(());
        }
        let event = json!({ "plugin": entry.id, "machine": machine, "topic": topic, "data": data });
        self.broadcast(&json!({ "type": "plugin.event", "event": event }));
        if get(msg, "retain") != Some(&Value::Bool(true)) {
            return Ok(());
        }
        let key = format!("{}\0{machine}\0{topic}", entry.id);
        // Kept in the order they came: the oldest of the plugin on the working server is dropped first.
        self.plugins.retained.shift_remove(&key);
        self.plugins.retained.insert(key, (event, r.hash.clone()));
        let prefix = format!("{}\0{machine}\0", entry.id);
        let own: Vec<String> = self
            .plugins
            .retained
            .keys()
            .filter(|k| k.starts_with(&prefix))
            .cloned()
            .collect();
        for k in own.iter().take(own.len().saturating_sub(MAX_RETAINED)) {
            self.plugins.retained.shift_remove(k);
        }
        Ok(())
    }

    /// Drops kept events that no longer stand: of a plugin removed, disabled, or replaced by a new version (whose
    /// daemon part sends its own from `start`).
    async fn forget_plugin_events(&mut self) -> Result<()> {
        let mut gone = Vec::new();
        for (key, (event, hash)) in &self.plugins.retained {
            let plugin = str(get(event, "plugin")).unwrap_or_default();
            let same = self
                .registry
                .get(plugin)
                .and_then(|e| e.revision)
                .is_some_and(|r| &r.hash == hash);
            if !(same && self.plugin_enabled(plugin).await?) {
                gone.push(key.clone());
            }
        }
        for k in gone {
            self.plugins.retained.shift_remove(&k);
        }
        Ok(())
    }

    /// plugin.request, plugin.enable, plugin.setting, plugin.shared, plugin.install, plugin.update and plugin.remove of
    /// a browser.
    pub(super) async fn on_plugin_client_message(&mut self, conn: ConnId, device_id: &str, msg: &Value) -> Result<()> {
        let Some(request_id) = str(get(msg, "requestId"))
            .filter(|r| !r.is_empty() && js::len(r) <= 100)
            .map(str::to_owned)
        else {
            return Ok(());
        };
        let t = str(get(msg, "type")).unwrap_or_default();
        if let Some(why) = self.plugins.holding.clone() {
            let out = if t == "plugin.request" {
                response_error(&request_id, &why)
            } else {
                result(&request_id, Err(why))
            };
            self.send_client(conn, &out);
            return Ok(());
        }
        match t {
            "plugin.request" => self.plugin_call(conn, device_id, &request_id, msg).await?,
            "plugin.install" | "plugin.update" | "plugin.remove" => {
                self.plugin_manage(conn, device_id, request_id, msg)
            }
            _ => {
                let answer = self.plugin_command(device_id, msg).await?;
                self.send_client(conn, &result(&request_id, answer));
            }
        }
        Ok(())
    }

    async fn plugin_call(&mut self, conn: ConnId, device_id: &str, request_id: &str, msg: &Value) -> Result<()> {
        let reply = |hub: &Self, error: &str| hub.send_client(conn, &response_error(request_id, error));
        let entry = str(get(msg, "plugin")).and_then(|p| self.registry.get(p));
        let Some((entry, manifest)) = entry.and_then(|e| e.revision.clone().map(|r| (e, r.manifest))) else {
            reply(self, "このプラグインはありません。");
            return Ok(());
        };
        let name = manifest
            .get("name")
            .and_then(Value::as_str)
            .unwrap_or_default()
            .to_owned();
        if !self.plugin_enabled(&entry.id).await? {
            reply(self, &format!("{name} は無効になっています。"));
            return Ok(());
        }
        if manifest.get("daemon").is_none() {
            reply(self, &format!("{name} には working server で動く部分がありません。"));
            return Ok(());
        }
        let method = get(msg, "method");
        let spec = method
            .and_then(Value::as_str)
            .and_then(|m| manifest.get("methods").and_then(|ms| ms.get(m)))
            .cloned();
        let Some(spec) = spec else {
            let shown = method.map_or_else(|| "undefined".to_owned(), js::string);
            reply(self, &format!("{name} に {shown} という処理はありません。"));
            return Ok(());
        };
        let session_id = get(msg, "sessionId");
        if session_id.is_some_and(|s| !s.as_str().is_some_and(|s| !s.is_empty() && js::len(s) <= 100)) {
            reply(self, "セッションの指定が正しくありません。");
            return Ok(());
        }
        let params = get(msg, "params");
        if params.map_or(0, |p| js::len(&p.to_string())) > MAX_PARAMS_BYTES {
            reply(
                self,
                &format!("引数が大きすぎます（{}KB まで）。", MAX_PARAMS_BYTES / 1024),
            );
            return Ok(());
        }
        let machine = str(get(msg, "machine")).unwrap_or_default().to_owned();
        let Some(&daemon) = self.daemons.get(&machine) else {
            reply(self, "この working server はオフラインです。");
            return Ok(());
        };
        let wants = manifest.get("api").and_then(Value::as_str).unwrap_or_default();
        let Some(status) = self.plugins.status.get(&machine).filter(|s| supports(&s.api, wants)) else {
            reply(self, OLD_DAEMON);
            return Ok(());
        };
        if status.plugins.get(&entry.id).and_then(|o| str(get(o, "state"))) == Some("off") {
            reply(
                self,
                "この working server の gasho-daemon は、プラグインを動かさない設定です（GASHO_PLUGINS）。",
            );
            return Ok(());
        }
        let id = uuid();
        let timeout_ms = spec
            .get("timeoutSeconds")
            .and_then(Value::as_u64)
            .unwrap_or(DEFAULT_TIMEOUT_SECONDS as u64)
            * 1000;
        self.after(timeout_ms + RELAY_MARGIN_MS, Timer::PluginCall(id.clone()));
        self.plugins.calls.insert(
            id.clone(),
            PendingCall {
                client: conn,
                client_request_id: request_id.to_owned(),
                machine: machine.clone(),
            },
        );
        let write = spec.get("kind").and_then(Value::as_str) == Some("write");
        if write {
            let summary = str(get(msg, "summary"))
                .map(|s| js::js_slice(js::js_trim(s), 300))
                .unwrap_or_default();
            let what = if summary.is_empty() {
                method.map(js::string).unwrap_or_default()
            } else {
                summary
            };
            let event = json!({
                "machine": machine, "sessionId": session_id.cloned().unwrap_or_else(|| Value::from("")), "event": "Gasho:plugin.call",
                "at": now(), "summary": format!("{name}：{what} (by {device_id} via {})", entry.id),
            });
            self.audit(&event).await?;
        }
        let out = js::object([
            ("type", Some(Value::from("plugin.request"))),
            ("requestId", Some(Value::from(id))),
            ("plugin", Some(Value::from(entry.id.clone()))),
            ("sessionId", session_id.cloned()),
            ("method", method.cloned()),
            ("params", params.cloned()),
            ("timeoutMs", Some(Value::from(timeout_ms))),
            ("write", write.then_some(Value::Bool(true))),
        ]);
        self.send_daemon(daemon, &out);
        Ok(())
    }

    pub(super) fn on_plugin_call_timeout(&mut self, id: &str) {
        if let Some(c) = self.plugins.calls.remove(id) {
            self.send_client(
                c.client,
                &response_error(&c.client_request_id, "working server から応答がありません。"),
            );
        }
    }

    /// Records an operation (operations log) and shows it to browsers.
    pub(super) async fn audit(&self, event: &Value) -> Result<()> {
        self.store.add_event(event).await?;
        self.broadcast(&json!({ "type": "event", "event": event }));
        Ok(())
    }

    async fn plugin_command(&mut self, device_id: &str, cmd: &Value) -> Result<std::result::Result<(), String>> {
        let Some(entry) = str(get(cmd, "plugin")).and_then(|p| self.registry.get(p)) else {
            return Ok(Err("このプラグインはありません。".into()));
        };
        let manifest = entry.revision.as_ref().map(|r| r.manifest.clone());
        let name = manifest
            .as_ref()
            .and_then(|m| m.get("name"))
            .and_then(Value::as_str)
            .unwrap_or(&entry.id)
            .to_owned();
        match str(get(cmd, "type")).unwrap_or_default() {
            "plugin.enable" => {
                let Some(enabled) = get(cmd, "enabled").and_then(Value::as_bool) else {
                    return Ok(Err("有効か無効かの指定が正しくありません。".into()));
                };
                self.store.set_plugin_state(&entry.id, enabled).await?;
                self.audit(&manage_event(
                    "Gasho:plugin.enable",
                    &format!("{name} [{}]", if enabled { "on" } else { "off" }),
                    device_id,
                ))
                .await?;
                if enabled && manifest.as_ref().is_some_and(|m| m.get("theme").is_some()) {
                    for event in disable_other_themes(&self.store, &self.registry, &entry.id, &name, device_id).await? {
                        self.audit(&event).await?;
                    }
                }
            }
            "plugin.setting" => {
                let key = get(cmd, "key").and_then(Value::as_str);
                let spec = key.and_then(|k| manifest.as_ref()?.get("settings")?.get(k)).cloned();
                let (Some(key), Some(spec)) = (key, spec) else {
                    return Ok(Err("この設定はありません。".into()));
                };
                if spec.get("scope").and_then(Value::as_str) != Some("server") {
                    return Ok(Err("この設定は、ブラウザーごとの設定です。".into()));
                }
                let value = get(cmd, "value");
                if let Some(wrong) = setting_problem(&spec, value) {
                    return Ok(Err(wrong));
                }
                let value = value.cloned().unwrap_or(Value::Null);
                self.store.set_plugin_setting(&entry.id, key, &value).await?;
                let label = spec.get("label").and_then(Value::as_str).unwrap_or_default();
                let summary = format!("{name}：{label} = {}", js::js_slice(&value.to_string(), 100));
                self.audit(&manage_event("Gasho:plugin.setting", &summary, device_id))
                    .await?;
            }
            "plugin.shared" => {
                if let Some(wrong) = self.save_shared(&entry.id, get(cmd, "key"), get(cmd, "value")).await? {
                    return Ok(Err(wrong));
                }
                // Only browsers read them, and they go to every browser before this answer does: a web part that waits
                // for the answer already has the value. Not in the operations log: a web part writes them as the
                // person drags.
                self.plugins_to_clients().await?;
                return Ok(Ok(()));
            }
            _ => return Ok(Err("不明な命令です。".into())),
        }
        self.plugins_changed().await?;
        Ok(Ok(()))
    }

    /// Saves a JSON value of a plugin's web part (useSharedState), or says why it cannot.
    async fn save_shared(&self, id: &str, key: Option<&Value>, value: Option<&Value>) -> Result<Option<String>> {
        let Some(key) = key
            .and_then(Value::as_str)
            .filter(|k| !k.is_empty() && js::len(k) <= MAX_SHARED_KEY)
        else {
            return Ok(Some(format!("キーは{MAX_SHARED_KEY}文字までの文字列にしてください。")));
        };
        let Some(value) = value else {
            return Ok(Some("値を JSON にできません。".into()));
        };
        let json = value.to_string();
        if json.len() > MAX_SHARED_BYTES {
            return Ok(Some(format!(
                "値が大きすぎます（{}KB まで）。",
                MAX_SHARED_BYTES / 1024
            )));
        }
        let others = self.store.plugin_shared(id).await?;
        let total = others
            .iter()
            .filter(|(k, _)| k.as_str() != key)
            .fold(key.len() + json.len(), |n, (k, v)| n + k.len() + v.to_string().len());
        if total > MAX_SHARED_TOTAL {
            return Ok(Some(format!(
                "このプラグインが保存する値が、合わせて{}KB を超えます。",
                MAX_SHARED_TOTAL / 1024
            )));
        }
        self.store.set_plugin_shared(id, key, &json).await?;
        Ok(None)
    }

    /// Adds a plugin from the catalog, updates one to the catalog's version, or removes one: in its own task, as it
    /// may take a while (the download); its operations and its answer come back as events.
    fn plugin_manage(&mut self, conn: ConnId, device_id: &str, request_id: String, cmd: &Value) {
        let Some(id) = str(get(cmd, "plugin")).filter(|p| is_id(p)).map(str::to_owned) else {
            self.send_client(conn, &result(&request_id, Err("このプラグインはありません。".into())));
            return;
        };
        if self.plugins.busy.contains(&id) {
            self.send_client(
                conn,
                &result(
                    &request_id,
                    Err("このプラグインは、ほかの操作の途中です。終わってから、もう一度試してください。".into()),
                ),
            );
            return;
        }
        self.plugins.busy.insert(id.clone());
        let manager = Manager {
            store: self.store.clone(),
            registry: self.registry.clone(),
            catalog: self.catalog.clone(),
            events: self.events.clone(),
            device_id: device_id.to_owned(),
        };
        let kind = str(get(cmd, "type")).unwrap_or_default().to_owned();
        tokio::spawn(async move {
            let answer = match kind.as_str() {
                "plugin.install" => manager.install(&id).await,
                "plugin.update" => manager.update(&id).await,
                _ => manager.remove(&id).await,
            };
            // What the registry read again is taken in before the answer goes.
            let _ = manager
                .events
                .send(Event::PluginsChanged(manager.registry.generation()));
            let _ = manager.events.send(Event::PluginManaged {
                conn,
                request_id,
                id,
                result: answer,
            });
        });
    }

    pub(super) fn on_plugin_managed(
        &mut self,
        conn: ConnId,
        request_id: &str,
        id: &str,
        answer: std::result::Result<(), String>,
    ) {
        self.plugins.busy.remove(id);
        self.send_client(conn, &result(request_id, answer));
    }
}

async fn plugin_values(store: &Store, id: &str, manifest: &Value) -> Result<Value> {
    let saved = store.plugin_settings(id).await?;
    let mut out = Map::new();
    for (key, spec) in manifest
        .get("settings")
        .and_then(Value::as_object)
        .into_iter()
        .flatten()
    {
        if spec.get("scope").and_then(Value::as_str) != Some("server") {
            continue;
        }
        if let Some(v) = setting_value(spec, saved.get(key)) {
            out.insert(key.clone(), v);
        }
    }
    Ok(Value::Object(out))
}

fn manage_event(event: &str, summary: &str, device_id: &str) -> Value {
    json!({ "machine": "", "sessionId": "", "event": event, "at": now(), "summary": format!("{summary} (by {device_id})") })
}

/// Only one theme (P16) is enabled at a time: enabling or adding one (`id`) disables the others. The operations to
/// record.
async fn disable_other_themes(
    store: &Store,
    registry: &Registry,
    id: &str,
    name: &str,
    device_id: &str,
) -> Result<Vec<Value>> {
    let mut events = Vec::new();
    for e in registry.entries() {
        let Some(r) = e
            .revision
            .as_ref()
            .filter(|r| e.id != id && r.manifest.get("theme").is_some())
        else {
            continue;
        };
        if !store.plugin_state(&e.id).await?.unwrap_or(true) {
            continue;
        }
        store.set_plugin_state(&e.id, false).await?;
        let other = r.manifest.get("name").and_then(Value::as_str).unwrap_or_default();
        events.push(manage_event(
            "Gasho:plugin.enable",
            &format!("{other} [off]（{name} に切り替え）"),
            device_id,
        ));
    }
    Ok(events)
}

/// Adds, updates and removes plugins, from a task of its own.
struct Manager {
    store: Store,
    registry: Arc<Registry>,
    catalog: Arc<CatalogSource>,
    events: tokio::sync::mpsc::UnboundedSender<Event>,
    device_id: String,
}

type Answer = std::result::Result<(), String>;

impl Manager {
    fn audit(&self, event: &str, summary: &str) {
        let _ = self
            .events
            .send(Event::PluginAudit(manage_event(event, summary, &self.device_id)));
    }

    async fn install_release(&self, entry: &Value, tgz: Vec<u8>) -> std::result::Result<Value, String> {
        let dir = self.registry.dir.clone();
        let entry = entry.clone();
        tokio::task::spawn_blocking(move || crate::catalog::install_release(&dir, &entry, &tgz))
            .await
            .map_err(|e| e.to_string())?
    }

    async fn install(&self, id: &str) -> Answer {
        let Some(entry) = self.catalog.find(id) else {
            return Err("カタログにこのプラグインはありません。一覧を読み直してください。".into());
        };
        let s = |k: &str| entry.get(k).and_then(Value::as_str).unwrap_or_default().to_owned();
        if self.registry.get(id).is_some() || std::fs::symlink_metadata(self.registry.dir.join(id)).is_ok() {
            return Err(format!("{} はすでに入っています。", s("name")));
        }
        if let Some(wrong) = api_problem(entry.get("api")) {
            return Err(wrong);
        }
        let tgz = self.catalog.fetch(&entry).await?;
        // Before the files, so that it is enabled from the start even when a state of it was left behind.
        self.store.set_plugin_state(id, true).await.map_err(|e| e.to_string())?;
        let manifest = match self.install_release(&entry, tgz).await {
            Ok(m) => m,
            Err(e) => {
                let _ = self.store.forget_plugin(id).await;
                return Err(e);
            }
        };
        self.audit("Gasho:plugin.install", &format!("{} {}", s("name"), s("version")));
        // Before the scan, so that browsers never hear of two themes enabled.
        if manifest.get("theme").is_some() {
            let name = manifest.get("name").and_then(Value::as_str).unwrap_or_default();
            for event in disable_other_themes(&self.store, &self.registry, id, name, &self.device_id)
                .await
                .map_err(|e| e.to_string())?
            {
                let _ = self.events.send(Event::PluginAudit(event));
            }
        }
        self.registry.scan().await;
        Ok(())
    }

    async fn update(&self, id: &str) -> Answer {
        let Some(installed) = self.registry.get(id) else {
            return Err("このプラグインは入っていません。".into());
        };
        if installed.dev {
            return Err("開発中のプラグイン（リンクしたもの）は、カタログから更新しません。".into());
        }
        let Some(entry) = self.catalog.find(id) else {
            return Err("カタログにこのプラグインはありません。一覧を読み直してください。".into());
        };
        let s = |k: &str| entry.get(k).and_then(Value::as_str).unwrap_or_default().to_owned();
        let current = installed
            .revision
            .as_ref()
            .and_then(|r| r.manifest.get("version"))
            .and_then(Value::as_str)
            .map(str::to_owned);
        if let Some(current) = current.as_deref().filter(|c| !c.is_empty())
            && compare_versions(&s("version"), current).is_le()
        {
            return Err(format!("カタログに {current} より新しい版はありません。"));
        }
        if let Some(wrong) = api_problem(entry.get("api")) {
            return Err(wrong);
        }
        let tgz = self.catalog.fetch(&entry).await?;
        self.install_release(&entry, tgz).await?;
        self.audit(
            "Gasho:plugin.update",
            &format!("{} {} → {}", s("name"), current.as_deref().unwrap_or("?"), s("version")),
        );
        self.registry.scan().await;
        Ok(())
    }

    async fn remove(&self, id: &str) -> Answer {
        let entry = self.registry.get(id);
        let name = entry
            .as_ref()
            .and_then(|e| e.revision.as_ref())
            .and_then(|r| r.manifest.get("name"))
            .and_then(Value::as_str)
            .unwrap_or(id)
            .to_owned();
        let dir = self.registry.dir.clone();
        let owned = id.to_owned();
        let removed = tokio::task::spawn_blocking(move || crate::plugins::remove_plugin_folder(&dir, &owned))
            .await
            .map_err(|e| e.to_string())?
            .map_err(|e| e.to_string())?;
        if !removed {
            return Err("このプラグインは入っていません。".into());
        }
        self.store.forget_plugin(id).await.map_err(|e| e.to_string())?;
        let link = if entry.is_some_and(|e| e.dev) { " [link]" } else { "" };
        self.audit("Gasho:plugin.remove", &format!("{name}{link}"));
        self.registry.scan().await;
        Ok(())
    }
}
