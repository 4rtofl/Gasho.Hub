// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// What the relay does for plugins: plugin-hub.ts of the TypeScript gasho-hub (4rtofl/Gasho.Legacy 3cbef57), and
// src/relay/plugins.rs and src/relay/hub_plugins.rs of the Rust one. It tells browsers which plugins are installed and
// how they stand, tells each gasho-daemon which daemon parts to run (and hands it their code), relays the calls of web
// parts to daemon parts, and keeps which plugins are enabled, their settings and the values their web parts share
// between browsers (in hub.db, package plugins). It also adds, updates and removes plugins for browsers, from the
// catalog (plugins.Manager). The events of daemon parts go on to every browser; the last of each topic that asked for
// it (retain) is kept for browsers that connect later.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/catalog"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

const (
	// maxParamsBytes is the arguments of a call, at most (as JSON).
	maxParamsBytes = 64 * 1024
	// maxCodeBytes is a daemon part's code that can be handed over the daemon's WebSocket (16 MB) with room to spare.
	maxCodeBytes = 15 * 1024 * 1024
	// relayMargin: the Gasho server waits this much longer than the daemon part may take, so that gasho-daemon's own
	// answer arrives.
	relayMargin = 3000 * time.Millisecond
	// maxTopic and maxEventBytes are an event's topic (characters) and data (as JSON, in bytes), at most.
	maxTopic      = 100
	maxEventBytes = 256 * 1024
	// The shared values of a plugin's web part (useSharedState): a key (characters), one value (as JSON, in bytes),
	// and all of a plugin's keys and values together.
	maxSharedKey   = 100
	maxSharedBytes = 64 * 1024
	maxSharedTotal = 256 * 1024

	oldDaemon = "この working server の gasho-daemon は古いため、プラグインを使えません。gasho-daemon を更新してください。"
	noPlugin  = "このプラグインはありません。"
)

// pendingCall is a call of a web part, waiting for the working server's answer; or of a hub part (daemons.call:
// host, of the gasho-plugin-host hostGen, whose request id is clientRequestID).
type pendingCall struct {
	seq             uint64
	client          *conn
	clientRequestID string
	machine         string
	host            bool
	hostGen         uint64
}

// pluginHub is what the relay keeps for plugins (PluginHub of the Rust gasho-hub).
type pluginHub struct {
	// status is what each connected gasho-daemon said about the plugins it runs (only those that know plugins say
	// anything).
	status map[string]plugins.DaemonStatus
	calls  map[string]*pendingCall
	// lastInfos is what browsers were last told of the plugins.
	lastInfos string
	// busy is the plugins being added, updated or removed (one thing at a time for each).
	busy     map[string]bool
	retained plugins.Retained
	// generation is the registry's last change the relay took in.
	generation uint64
	// The views of plugins of plugin API 2 the pages show (views.go): by the relay's instance, and by what names them
	// on a page; and the requests about them waiting for an answer.
	views     map[string]*view
	viewKeys  map[viewKey]*view
	viewCalls map[string]*viewCall
	// asked is who asked a working server for what its plugins do, by the relay's request id (operations.go).
	asked map[string]asker
	// host is gasho-plugin-host, which runs the hub parts (hubparts.go).
	host hubHost
}

func newPluginHub(host *PluginHost) pluginHub {
	return pluginHub{
		status: map[string]plugins.DaemonStatus{}, calls: map[string]*pendingCall{}, busy: map[string]bool{},
		views: map[string]*view{}, viewKeys: map[viewKey]*view{}, viewCalls: map[string]*viewCall{}, asked: map[string]asker{},
		host: newHubHost(host),
	}
}

// inFlight is the calls waiting for a working server's or a hub part's answer, and the plugins being added, updated or
// removed.
func (p *pluginHub) inFlight() int {
	return len(p.calls) + len(p.busy) + len(p.viewCalls) + len(p.host.calls)
}

// ---- what browsers and gasho-daemons are told ----

func (h *Hub) pluginEntries() []plugins.Entry {
	if h.src.Plugins == nil {
		return nil
	}
	return h.src.Plugins.Entries()
}

func (h *Hub) pluginEntry(id any) (plugins.Entry, bool) {
	s, ok := str(id)
	if !ok || h.src.Plugins == nil {
		return plugins.Entry{}, false
	}
	return h.src.Plugins.Get(s)
}

// pluginInfos is the installed plugins, as browsers see them.
func (h *Hub) pluginInfos() (any, error) {
	return plugins.Infos(h.ctx, h.pluginEntries(), h.pluginDaemonStates, h.hubPartState)
}

// pluginDaemonStates is how the daemon part of e stands on each working server the relay knows.
func (h *Hub) pluginDaemonStates(e plugins.Entry, enabled bool) map[string]plugins.DaemonState {
	out := make(map[string]plugins.DaemonState, len(h.order))
	for _, id := range h.order {
		_, daemon := h.daemons[id]
		var status *plugins.DaemonStatus
		if s, ok := h.plugins.status[id]; ok {
			status = &s
		}
		out[id] = plugins.DaemonStateOf(e, enabled, isTrue(get(h.machines[id], "connected")) && daemon, status)
	}
	return out
}

// pluginDaemonEntries is what the gasho-daemon d is told to run: with the parts of plugin API 2 when it runs them
// (wasmFor).
func (h *Hub) pluginDaemonEntries(d *conn) (any, error) {
	return plugins.DaemonEntries(h.ctx, h.pluginEntries(), h.wasmFor(d))
}

// pluginsToDaemons tells every gasho-daemon what to run (wasm: only those that run the components, as only they are
// told what changes for them).
func (h *Hub) pluginsToDaemons(wasm bool) error {
	told := map[bool][]byte{}
	for _, d := range h.daemonList() {
		w := h.wasmFor(d)
		if wasm && !w {
			continue
		}
		if told[w] == nil {
			entries, err := plugins.DaemonEntries(h.ctx, h.pluginEntries(), w)
			if err != nil {
				return err
			}
			told[w] = encode(map[string]any{"type": "plugins", "plugins": entries})
		}
		h.sendBytes(d, told[w])
	}
	return nil
}

// pluginEvents is the kept events of daemon parts (retain), for a browser that connects.
func (h *Hub) pluginEvents() any { return h.plugins.retained.Events() }

// pluginsToClients tells browsers of the plugins when what they see changed (a daemon part's state, a working server
// connected or gone).
func (h *Hub) pluginsToClients() error {
	// What a hub part is told of the working servers holds which daemon parts run on each.
	h.hubDaemonsChanged()
	infos, err := h.pluginInfos()
	if err != nil {
		return err
	}
	text := string(encode(infos))
	if text == h.plugins.lastInfos {
		return nil
	}
	h.plugins.lastInfos = text
	h.broadcast(map[string]any{"type": "plugins", "plugins": infos})
	return nil
}

// pluginsChanged: a plugin, its files, its state or its settings changed; browsers and gasho-daemons hear of it.
func (h *Hub) pluginsChanged() error {
	if err := h.forgetPluginEvents(); err != nil {
		return err
	}
	if err := h.closeTerminalsNotAllowed(); err != nil {
		return err
	}
	if err := h.hubSync(); err != nil {
		return err
	}
	if err := h.pluginsToClients(); err != nil {
		return err
	}
	return h.pluginsToDaemons(false)
}

// onPluginsChanged: the registry read the plugins folder again (generation: its change, taken in once).
func (h *Hub) onPluginsChanged(generation uint64) error {
	if generation <= h.plugins.generation {
		return nil
	}
	h.plugins.generation = generation
	return h.pluginsChanged()
}

// onPluginDaemonReady tells a gasho-daemon said hello what to run.
func (h *Hub) onPluginDaemonReady(c *conn) error {
	entries, err := h.pluginDaemonEntries(c)
	if err != nil {
		return err
	}
	h.send(c, map[string]any{"type": "plugins", "plugins": entries})
	h.onViewDaemonReady(c.machine)
	return h.pluginsToClients()
}

// onPluginDaemonClose: a working server is gone. What it said of its plugins is forgotten, and the calls under way on
// it fail (in the order they were made).
func (h *Hub) onPluginDaemonClose(machine string) error {
	delete(h.plugins.status, machine)
	var gone []*pendingCall
	for id, c := range h.plugins.calls {
		if c.machine == machine {
			gone = append(gone, c)
			delete(h.plugins.calls, id)
		}
	}
	slices.SortFunc(gone, func(a, b *pendingCall) int { return compareSeq(a.seq, b.seq) })
	for _, c := range gone {
		if c.host {
			h.daemonsAnswer(c, nil, "working server との接続が切れました。")
			continue
		}
		h.send(c.client, responseError(c.clientRequestID, "working server との接続が切れました。"))
	}
	h.onViewDaemonClose(machine, "working server との接続が切れました。")
	return h.pluginsToClients()
}

func compareSeq(a, b uint64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// onPluginClientClose: a browser's page is gone; its calls under way are forgotten.
func (h *Hub) onPluginClientClose(c *conn) {
	for id, call := range h.plugins.calls {
		if call.client == c {
			delete(h.plugins.calls, id)
		}
	}
	h.onViewClientClose(c)
	h.onHubClientClose(c)
}

// responseError is what a browser's plugin.request is answered with when it is refused.
func responseError(requestID, e string) map[string]any {
	return map[string]any{"type": "plugin.response", "requestId": requestID, "error": e}
}

// pluginResult is what a browser's plugin.enable, plugin.setting, plugin.shared, plugin.install, plugin.update or
// plugin.remove is answered with ("" when it was done).
func pluginResult(requestID, e string) map[string]any {
	result := map[string]any{"ok": true}
	if e != "" {
		result = map[string]any{"ok": false, "error": e}
	}
	return map[string]any{"type": "plugin.result", "requestId": requestID, "result": result}
}

// audit records an operation (the operations log) and shows it to browsers.
func (h *Hub) audit(event map[string]any) {
	h.kept("events", store.AddEvent(h.ctx, event))
	h.broadcast(map[string]any{"type": "event", "event": event})
}

// ---- gasho-daemons ----

// onPluginDaemonMessage is plugin.status, plugin.code.get, plugin.response, plugin.event and plugin.shared.set from a
// gasho-daemon.
func (h *Hub) onPluginDaemonMessage(machine string, c *conn, msg map[string]any) error {
	switch strOr(get(msg, "type")) {
	case "plugin.hub.call":
		return h.onHubCall(machine, c, msg)
	case "plugin.shared.set":
		return h.onSharedSet(c, msg)
	case "plugin.event":
		return h.onPluginEvent(machine, msg)
	case "plugin.status":
		status, ok := plugins.ParseStatus(encode(msg))
		if !ok {
			return h.pluginsToClients()
		}
		was := h.plugins.status[machine]
		h.plugins.status[machine] = status
		err := h.pluginsToClients()
		h.onViewPartsStatus(machine, was.Plugins, status.Plugins)
		return err
	case "plugin.code.get":
		plugin, ok := str(get(msg, "plugin"))
		hash, ok2 := str(get(msg, "hash"))
		if !ok || !ok2 {
			return nil
		}
		var code string
		found := false
		if h.src.Plugins != nil {
			code, found = h.src.Plugins.DaemonCode(plugin, hash)
		}
		switch {
		case !found:
			h.send(c, map[string]any{"type": "plugin.code", "plugin": plugin, "hash": hash, "error": "このプラグインの版は、Gasho サーバーにもうありません。"})
		case len(code) > maxCodeBytes:
			h.send(c, map[string]any{"type": "plugin.code", "plugin": plugin, "hash": hash, "error": "daemon.js が大きすぎます。"})
		default:
			h.send(c, map[string]any{"type": "plugin.code", "plugin": plugin, "hash": hash, "code": code})
		}
	case "plugin.response":
		rid, ok := str(get(msg, "requestId"))
		if !ok {
			return nil
		}
		call := h.plugins.calls[rid]
		if call == nil || call.machine != machine {
			return nil
		}
		delete(h.plugins.calls, rid)
		if call.host {
			if e, ok := str(get(msg, "error")); ok {
				h.daemonsAnswer(call, nil, jsSlice(e, 2000))
			} else {
				h.daemonsAnswer(call, get(msg, "result"), "")
			}
			return nil
		}
		if e, ok := str(get(msg, "error")); ok {
			h.send(call.client, map[string]any{"type": "plugin.response", "requestId": call.clientRequestID, "error": jsSlice(e, 2000)})
			return nil
		}
		h.send(call.client, obj("type", "plugin.response", "requestId", call.clientRequestID, "result", get(msg, "result")))
	}
	return nil
}

// onPluginEvent: an event of a daemon part is passed on to every browser when the plugin is enabled, and kept when it
// asks for it (retain). Others are dropped (gasho-daemon checks them already).
func (h *Hub) onPluginEvent(machine string, msg map[string]any) error {
	entry, ok := h.pluginEntry(get(msg, "plugin"))
	if !ok || entry.Revision == nil || !plugins.HasDaemonPart(entry.Revision.Manifest) {
		return nil
	}
	enabled, err := plugins.Enabled(h.ctx, entry.ID)
	if err != nil || !enabled {
		return err
	}
	topic, ok := str(get(msg, "topic"))
	if !ok || topic == "" || jsLen(topic) > maxTopic || strings.ContainsFunc(topic, func(r rune) bool { return r < 0x20 }) {
		return nil
	}
	data := get(msg, "data")
	if !defined(data) {
		data = nil
	}
	if len(encode(data)) > maxEventBytes {
		return nil
	}
	event := map[string]any{"plugin": entry.ID, "machine": machine, "topic": topic, "data": data}
	h.broadcast(map[string]any{"type": "plugin.event", "event": event})
	if isTrue(get(msg, "retain")) {
		h.plugins.retained.Put(entry.ID, machine, topic, encode(event), entry.Revision.Hash)
	}
	return nil
}

// forgetPluginEvents drops kept events that no longer stand: of a plugin removed, disabled, or replaced by a new
// version (whose daemon part sends its own from start).
func (h *Hub) forgetPluginEvents() error {
	var failed error
	h.plugins.retained.Delete(func(key, hash string) bool {
		id, _, _ := strings.Cut(key, "\x00")
		e, ok := h.pluginEntry(id)
		if !ok || e.Revision == nil || e.Revision.Hash != hash {
			return true
		}
		enabled, err := plugins.Enabled(h.ctx, id)
		if err != nil {
			failed = err
			return false
		}
		return !enabled
	})
	return failed
}

// ---- browsers ----

// onPluginClientMessage is plugin.request, plugin.enable, plugin.setting, plugin.shared, plugin.install,
// plugin.update and plugin.remove of a browser.
func (h *Hub) onPluginClientMessage(c *conn, msg map[string]any) error {
	rid, ok := str(get(msg, "requestId"))
	if !ok || rid == "" || jsLen(rid) > 100 {
		return nil
	}
	t := strOr(get(msg, "type"))
	if h.holding != "" {
		if t == "plugin.request" {
			h.send(c, responseError(rid, h.holding))
		} else {
			h.send(c, pluginResult(rid, h.holding))
		}
		return nil
	}
	switch t {
	case "plugin.request":
		return h.pluginCall(c, rid, msg)
	case "plugin.install", "plugin.update", "plugin.remove":
		h.pluginManage(c, rid, msg)
		return nil
	}
	answer, err := h.pluginCommand(c.device, msg)
	if err != nil && answer == "" {
		return err
	}
	h.send(c, pluginResult(rid, answer))
	return err
}

// manifestString is a string of a manifest ("" when it is not one).
func manifestString(m *plugins.Object, key string) string {
	v, _ := m.Get(key)
	s, _ := v.(string)
	return s
}

// child is the value of key of a value of a manifest that is an object.
func child(v any, key string) (any, bool) {
	o, ok := v.(*plugins.Object)
	if !ok {
		return nil, false
	}
	return o.Get(key)
}

// oldDaemonOf is why a gasho-daemon that said status is too old for the plugin of manifest, for the person: it runs no
// plugin of its api of 1.x, or not the plugin API 2 it is built for.
func oldDaemonOf(status plugins.DaemonStatus, manifest *plugins.Object) string {
	api := manifestString(manifest, "api")
	if status.API != "" && (plugins.WasmSupports(plugins.WasmAPI, api) || status.Runs(api)) {
		return wasmOld
	}
	return oldDaemon
}

func (h *Hub) pluginCall(c *conn, rid string, msg map[string]any) error {
	reply := func(e string) error {
		h.send(c, responseError(rid, e))
		return nil
	}
	entry, ok := h.pluginEntry(get(msg, "plugin"))
	if !ok || entry.Revision == nil {
		return reply(noPlugin)
	}
	manifest := entry.Revision.Manifest
	name := manifestString(manifest, "name")
	enabled, err := plugins.Enabled(h.ctx, entry.ID)
	if err != nil {
		return err
	}
	if !enabled {
		return reply(name + " は無効になっています。")
	}
	// Without machine: a method of its hub part, on the Gasho server.
	if !defined(get(msg, "machine")) {
		return h.hubMethodCall(c, rid, entry, msg)
	}
	if !plugins.HasDaemonPart(manifest) {
		return reply(name + " には working server で動く部分がありません。")
	}
	method := get(msg, "method")
	var spec any
	hasSpec := false
	if m, ok := str(method); ok {
		methods, _ := manifest.Get("methods")
		spec, hasSpec = child(methods, m)
	}
	if !hasSpec {
		return reply(fmt.Sprintf("%s に %s という処理はありません。", name, jsString(method)))
	}
	sessionID := get(msg, "sessionId")
	if defined(sessionID) {
		if s, ok := str(sessionID); !ok || s == "" || jsLen(s) > 100 {
			return reply("セッションの指定が正しくありません。")
		}
	}
	params := get(msg, "params")
	if defined(params) && jsLen(string(encode(params))) > maxParamsBytes {
		return reply(fmt.Sprintf("引数が大きすぎます（%dKB まで）。", maxParamsBytes/1024))
	}
	machine := strOr(get(msg, "machine"))
	daemon := h.daemons[machine]
	if daemon == nil {
		return reply("この working server はオフラインです。")
	}
	status, ok := h.plugins.status[machine]
	if !ok || !status.Runs(manifestString(manifest, "api")) {
		return reply(oldDaemonOf(status, manifest))
	}
	if status.Plugins[entry.ID].State == "off" {
		return reply("この working server の gasho-daemon は、プラグインを動かさない設定です（GASHO_PLUGINS）。")
	}
	id := newID()
	seconds := uint64(plugins.DefaultTimeoutSeconds)
	if t, ok := child(spec, "timeoutSeconds"); ok {
		if n, ok := t.(json.Number); ok {
			if u, err := strconv.ParseUint(string(n), 10, 64); err == nil {
				seconds = u
			}
		}
	}
	timeoutMs := seconds * 1000
	h.after(time.Duration(timeoutMs)*time.Millisecond+relayMargin, func() { h.onPluginCallTimeout(id) })
	h.plugins.calls[id] = &pendingCall{seq: h.nextSeq(), client: c, clientRequestID: rid, machine: machine}
	h.askedBy(id, asker{machine: machine, plugin: entry.ID, session: strOr(sessionID), by: c.device})
	kind, _ := child(spec, "kind")
	write := kind == "write"
	if write {
		summary := ""
		if s, ok := str(get(msg, "summary")); ok {
			summary = jsSlice(jsTrim(s), 300)
		}
		what := summary
		if what == "" {
			what = jsString(method)
		}
		session := sessionID
		if !defined(session) {
			session = ""
		}
		event := map[string]any{
			"machine": machine, "sessionId": session, "event": "Gasho:plugin.call", "at": now(),
			"summary": fmt.Sprintf("%s：%s (by %s via %s)", name, what, c.device, entry.ID),
		}
		h.audit(event)
	}
	writeFlag := undefined
	if write {
		writeFlag = true
	}
	h.send(daemon, obj("type", "plugin.request", "requestId", id, "plugin", entry.ID, "sessionId", sessionID,
		"method", method, "params", params, "timeoutMs", timeoutMs, "write", writeFlag))
	return nil
}

func (h *Hub) onPluginCallTimeout(id string) {
	if c := h.plugins.calls[id]; c != nil {
		delete(h.plugins.calls, id)
		if c.host {
			h.daemonsAnswer(c, nil, "working server から応答がありません。")
			return
		}
		h.send(c.client, responseError(c.clientRequestID, "working server から応答がありません。"))
	}
}

// pluginCommand is plugin.enable, plugin.setting and plugin.shared: the answer ("" when it was done), and the error to
// log, with an answer when hub.db could not keep the change.
func (h *Hub) pluginCommand(device string, cmd map[string]any) (string, error) {
	entry, ok := h.pluginEntry(get(cmd, "plugin"))
	if !ok {
		return noPlugin, nil
	}
	var manifest *plugins.Object
	if entry.Revision != nil {
		manifest = entry.Revision.Manifest
	}
	name := entry.Name()
	switch strOr(get(cmd, "type")) {
	case "plugin.enable":
		enabled, ok := get(cmd, "enabled").(bool)
		if !ok {
			return "有効か無効かの指定が正しくありません。", nil
		}
		// The theme it takes the place of is disabled with it, or neither is kept.
		var others []map[string]any
		if err := db.Transaction(h.ctx, func(ctx context.Context) error {
			err := plugins.SetEnabled(ctx, entry.ID, enabled)
			if err == nil && enabled && manifest.Has("theme") {
				others, err = plugins.DisableOtherThemes(ctx, h.pluginEntries(), entry.ID, name, device)
			}
			return err
		}); err != nil {
			return whyNotSaved("プラグインの有効・無効", err), err
		}
		state := "off"
		if enabled {
			state = "on"
		}
		h.audit(plugins.ManageEvent("Gasho:plugin.enable", name+" ["+state+"]", device))
		for _, e := range others {
			h.audit(e)
		}
	case "plugin.setting":
		// The Gasho server keeps those of the working servers (server) and of the hub part (hub, wasm.settings).
		wrong, err := h.saveSetting(entry, get(cmd, "key"), get(cmd, "value"), device, "この設定は、ブラウザーごとの設定です。", "server", "hub")
		if err != nil || wrong != "" {
			return wrong, err
		}
	case "plugin.shared":
		wrong, moved, err := h.saveShared(entry.ID, get(cmd, "key"), get(cmd, "value"))
		if err != nil || wrong != "" {
			return wrong, err
		}
		if moved {
			if err := h.headingsChanged(); err != nil {
				return "", err
			}
		}
		// They go to every browser before this answer does: a web part that waits for the answer already has the value.
		// Not in the operations log: a web part writes them as the person drags. gasho-daemons hear of them while they
		// are told the plugins' components, whose shared interface reads them.
		if err := h.pluginsToClients(); err != nil {
			return "", err
		}
		// The hub parts hear of them too (plugin.shared).
		if err := h.hubSync(); err != nil {
			return "", err
		}
		return "", h.pluginsToDaemons(true)
	default:
		return "不明な命令です。", nil
	}
	return "", h.pluginsChanged()
}

// saveSetting saves the value of a setting of a plugin whose scope is one of scopes, and records that by did it; or says
// why it cannot (notIts: of another scope), with the error to log when hub.db could not keep it. pluginsChanged tells of
// it.
func (h *Hub) saveSetting(entry plugins.Entry, key, value any, by, notIts string, scopes ...string) (string, error) {
	var spec any
	hasSpec := false
	k, isKey := str(key)
	if isKey && entry.Revision != nil {
		spec, hasSpec = plugins.SettingSpec(entry.Revision.Manifest, k)
	}
	if !hasSpec {
		return "この設定はありません。", nil
	}
	if !slices.Contains(scopes, plugins.ScopeOf(spec)) {
		return notIts, nil
	}
	present := defined(value)
	text := "null"
	var checked any
	if present {
		text = string(encode(value))
		// As package plugins reads JSON (json.Number, *plugins.Object), to check it against the manifest.
		checked, _ = plugins.Decode([]byte(text))
	}
	if wrong := plugins.SettingProblem(spec, checked, present); wrong != "" {
		return wrong, nil
	}
	if err := plugins.SetSetting(h.ctx, entry.ID, k, text); err != nil {
		return whyNotSaved("プラグインの設定", err), err
	}
	label, _ := child(spec, "label")
	h.audit(plugins.ManageEvent("Gasho:plugin.setting", fmt.Sprintf("%s：%s = %s", entry.Name(), strOr(label), jsSlice(text, 100)), by))
	return "", nil
}

// saveShared saves a JSON value of a plugin's web part (useSharedState), or says why it cannot (with the error to log
// when hub.db could not keep it); and whether the headings were moved with it (headingsFromPlugin).
func (h *Hub) saveShared(id string, key, value any) (string, bool, error) {
	const what = "プラグインの共有の値"
	k, ok := str(key)
	if !ok || k == "" || jsLen(k) > maxSharedKey {
		return fmt.Sprintf("キーは%d文字までの文字列にしてください。", maxSharedKey), false, nil
	}
	if !defined(value) {
		return "値を JSON にできません。", false, nil
	}
	text := string(encode(value))
	if len(text) > maxSharedBytes {
		return fmt.Sprintf("値が大きすぎます（%dKB まで）。", maxSharedBytes/1024), false, nil
	}
	others, err := plugins.Shared(h.ctx, id)
	if err != nil {
		return whyNotSaved(what, err), false, err
	}
	total := len(k) + len(text)
	for _, other := range others.Keys() {
		if other == k {
			continue
		}
		v, _ := others.Get(other)
		total += len(other) + len(encode(v))
	}
	if total > maxSharedTotal {
		return fmt.Sprintf("このプラグインが保存する値が、合わせて%dKB を超えます。", maxSharedTotal/1024), false, nil
	}
	moved, err := db.TransactionValue(h.ctx, func(ctx context.Context) (bool, error) {
		if err := plugins.SetShared(ctx, id, k, text); err != nil {
			return false, err
		}
		return headingsFromPlugin(ctx, id, k)
	})
	if err != nil {
		return whyNotSaved(what, err), false, err
	}
	return "", moved, nil
}

// pluginManage adds a plugin from the catalog, updates one to the catalog's version, or removes one: in a goroutine
// of its own, as it may take a while (the download); what it records and its answer come back as events.
func (h *Hub) pluginManage(c *conn, rid string, cmd map[string]any) {
	id, ok := str(get(cmd, "plugin"))
	if !ok || !catalog.IsID(id) || h.src.PluginManager == nil {
		h.send(c, pluginResult(rid, noPlugin))
		return
	}
	if h.plugins.busy[id] {
		h.send(c, pluginResult(rid, "このプラグインは、ほかの操作の途中です。終わってから、もう一度試してください。"))
		return
	}
	h.plugins.busy[id] = true
	kind, device, manager := strOr(get(cmd, "type")), c.device, h.src.PluginManager
	hublog.Go(func() {
		audit := func(event map[string]any) {
			h.enqueue(func() error {
				h.audit(event)
				return nil
			})
		}
		answer := ""
		if err := manager.Manage(h.ctx, kind, id, device, audit); err != nil {
			answer = err.Error()
		}
		// What the registry read again is taken in before the answer goes.
		generation := manager.Registry.Generation()
		h.enqueue(func() error { return h.onPluginsChanged(generation) })
		h.enqueue(func() error {
			delete(h.plugins.busy, id)
			h.send(c, pluginResult(rid, answer))
			return nil
		})
	})
}
