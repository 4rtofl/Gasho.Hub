// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// The hub parts of plugins (plugin API 2, hub.wasm, world gasho:plugin/hub-plugin), which gasho-plugin-host runs as a
// child process of gasho-hub (4rtofl/Gasho.Epic#1176, 4rtofl/Gasho.Hub#335; docs/wasm-plugins.md). The two say
// HubToPluginHost and PluginHostToHub of Gasho.Daemon's protocol (package pluginhost). One gasho-plugin-host runs while
// an enabled plugin has a hub part, whatever the screens and the gasho-daemons: it is told the working servers with
// their sessions and worktrees (daemons), then each part to run (plugin.start), and what changes of their settings
// (scope hub) and shared values. When it ends by itself, or hangs, it is started again, 1 s to 60 s apart; the calls
// under way fail. When no part is left to run, it is stopped once the calls it took are answered.
//
// The relay carries to it the calls of the screens (plugin.request without machine, caller "app") and of the daemon
// parts (plugin.hub.call, caller "daemon"), and the views of the hub parts (plugin.view.* without machine, views.go);
// and from it the daemon parts' calls (daemons.call: plugin.request to that gasho-daemon, caller "hub").

import (
	"cmp"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/pluginhost"
	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
)

// PluginHost is how the relay runs gasho-plugin-host (Sources.PluginHost).
type PluginHost struct {
	// Path is its program (beside gasho-hub in a release).
	Path string
	// Env is its environment: gasho-hub's when nil.
	Env []string
	// CacheDir is where it keeps the compiled components (--cache-dir).
	CacheDir string
	// DataDir holds the hub parts' own folders (hub-host.data-dir), one per plugin.
	DataDir string
	// RestartDelay is the first wait before it is started again once it ended by itself: doubled each time it ends
	// again within a minute, up to 60 s. Default: 1 s.
	RestartDelay time.Duration
	// HelloWait is how long it may take to say hello once started, before it is taken to hang: killed and started
	// again. Default: 30 s.
	HelloWait time.Duration
	// ActivityHold is how long a change of nothing but the times the sessions were last active waits to be told the hub
	// parts, since they were last told of the sessions: an agent at work is active many times a second, and a part may draw
	// all its pages again for it. Default: 10 s.
	ActivityHold time.Duration
}

const (
	// hubDaemonsHold is how long changes of the working servers, sessions and worktrees are gathered before
	// gasho-plugin-host is told them (up to 1 s, docs/plugin-host.md).
	hubDaemonsHold = 250 * time.Millisecond
	// hubActivityHold is PluginHost.ActivityHold's default.
	hubActivityHold = 10 * time.Second
	// hubMoreAPI is the plugin API 2 that added to what gasho-plugin-host is told: more of the sessions and the working
	// servers (daemons), and a part's permissions (plugin.start).
	hubMoreAPI = "2.2"
	// hubDrain is how long the calls a gasho-plugin-host took are waited for, at most, before it is stopped.
	hubDrain      = 130 * time.Second
	hubRestartMax = 60 * time.Second
	// hubHelloWait is PluginHost.HelloWait's default.
	hubHelloWait = 30 * time.Second
	// hubQuickEnd: one that ends within this after it started ends quickly, and waits longer to start again.
	hubQuickEnd = time.Minute

	hubNoPart  = "には、Gasho サーバーで動く部分（hub の part）がありません。"
	hubDown    = "Gasho サーバーの gasho-plugin-host が止まりました。起動し直しています。"
	hubStopped = "の hub の part は、Gasho サーバーで動いていません。"
	// hubCallerOld: the working server's gasho-daemon does not say canTakePluginCaller.
	hubCallerOld = "この working server の gasho-daemon は古いため、hub の part からは呼べません。"
)

// hubHost is what the relay keeps of gasho-plugin-host.
type hubHost struct {
	src  *PluginHost
	proc *pluginhost.Process
	// gen counts the processes started: what one says after it ended is not taken.
	gen uint64
	// ready: it said hello; api and version are what it said.
	ready        bool
	api, version string
	startedAt    time.Time
	// startError is why it could not be started ("" when it was).
	startError string
	// restarting: it waits to be started again; quick, the times in a row it ended soon after it started.
	restarting bool
	quick      int
	// stopping: it is closed once the calls it took are answered (or after hubDrain).
	stopping bool
	// told is what each hub part was last told to run (plugin.start, plugin.settings, plugin.shared), by plugin.
	told map[string]*hubTold
	// status is what it said of its parts (plugin.status), by plugin.
	status map[string]plugins.PluginStatus
	// calls are those waiting for its answer, by the relay's request id.
	calls map[string]*hubCall
	// daemonsSent is the daemons it was told last, at daemonsAt, and daemonsKey the same but for when the sessions were
	// last active (daemonsKeyOf); daemonsDue, a change of them waits to go; activityDue, one of nothing but those times.
	daemonsSent, daemonsKey string
	daemonsAt               time.Time
	daemonsDue, activityDue bool
}

// hubTold is what a hub part was told.
type hubTold struct {
	sha256, version, path, settings string
	shared                          map[string]string
}

// hubCall is a call of a hub part's method, of a screen (client) or a daemon part (daemon, on machine).
type hubCall struct {
	seq       uint64
	gen       uint64
	plugin    string
	client    *conn
	daemon    *conn
	machine   string
	requestID string
}

func newHubHost(src *PluginHost) hubHost {
	return hubHost{src: src, told: map[string]*hubTold{}, status: map[string]plugins.PluginStatus{}, calls: map[string]*hubCall{}}
}

// ---- whether it runs ----

// hubWanted is the plugins whose hub part is to run now.
func (h *Hub) hubWanted() ([]plugins.Entry, error) {
	if h.plugins.host.src == nil {
		return nil, nil
	}
	var out []plugins.Entry
	for _, e := range h.pluginEntries() {
		if e.Revision == nil || !plugins.HasHubPart(e.Revision.Manifest) {
			continue
		}
		on, err := plugins.Enabled(h.ctx, e.ID)
		if err != nil {
			return nil, err
		}
		if on {
			out = append(out, e)
		}
	}
	return out, nil
}

// hubPartState is how the hub part of e stands (PluginInfo.hub): nil when none is to run.
func (h *Hub) hubPartState(e plugins.Entry, enabled bool) *plugins.DaemonState {
	host := &h.plugins.host
	if host.src == nil || !enabled || e.Revision == nil || !plugins.HasHubPart(e.Revision.Manifest) {
		return nil
	}
	if host.startError != "" {
		return &plugins.DaemonState{State: "failed", Error: host.startError}
	}
	if _, told := host.told[e.ID]; !told || !host.ready {
		return &plugins.DaemonState{State: "stopped", Wasm: true}
	}
	s, ok := host.status[e.ID]
	if !ok {
		return &plugins.DaemonState{State: "stopped", Wasm: true}
	}
	return &plugins.DaemonState{State: s.State, Error: s.Error, Wasm: true}
}

// hubRunning says whether the hub part of plugin runs (it may be called).
func (h *Hub) hubRunning(plugin string) bool {
	host := &h.plugins.host
	_, told := host.told[plugin]
	return host.ready && told && host.status[plugin].State == "running"
}

// hubSync starts or stops gasho-plugin-host, and tells it the parts to run, as they stand: after a plugin, its state,
// settings or shared values changed.
func (h *Hub) hubSync() error {
	host := &h.plugins.host
	if host.src == nil {
		// No hub part runs on this Gasho server.
		return nil
	}
	wanted, err := h.hubWanted()
	if err != nil {
		return err
	}
	if len(wanted) == 0 {
		h.hubStop()
		host.startError = ""
		return h.pluginsToClients()
	}
	host.stopping = false
	if host.proc == nil {
		if !host.restarting {
			h.hubStart()
		}
		return h.pluginsToClients()
	}
	if !host.ready {
		return nil
	}
	names := map[string]bool{}
	for _, e := range wanted {
		names[e.ID] = true
		if err := h.hubTell(e); err != nil {
			return err
		}
	}
	for id := range host.told {
		if !names[id] {
			delete(host.told, id)
			delete(host.status, id)
			h.hubSend(map[string]any{"type": "plugin.stop", "plugin": id})
		}
	}
	return h.pluginsToClients()
}

// hubTell tells gasho-plugin-host what changed of the hub part of e since it was last told.
func (h *Hub) hubTell(e plugins.Entry) error {
	host := &h.plugins.host
	manifest := e.Revision.Manifest
	settings, err := plugins.HubValues(h.ctx, e.ID, manifest)
	if err != nil {
		return err
	}
	shared, err := plugins.Shared(h.ctx, e.ID)
	if err != nil {
		return err
	}
	sha := ""
	for _, c := range e.Revision.Components {
		if c.Part == "hub" {
			sha = c.SHA256
		}
	}
	path, ok := h.src.Plugins.ComponentPath(e.ID, sha)
	if !ok {
		return nil
	}
	now := &hubTold{sha256: sha, version: manifestString(manifest, "version"), path: path, settings: string(encode(settings)), shared: map[string]string{}}
	for _, k := range shared.Keys() {
		v, _ := shared.Get(k)
		now.shared[k] = string(encode(v))
	}
	was := host.told[e.ID]
	host.told[e.ID] = now
	if was == nil || was.sha256 != now.sha256 || was.path != now.path || was.version != now.version {
		w, _ := manifest.Get("wasm")
		api, _ := child(w, "api")
		start := map[string]any{
			"type": "plugin.start", "plugin": e.ID, "version": now.version, "api": strOr(api), "sha256": sha, "path": path,
			"dataDir": filepath.Join(host.src.DataDir, e.ID), "settings": json.RawMessage(now.settings), "shared": json.RawMessage(encode(shared)),
		}
		if all := plugins.Permissions(manifest); len(all) > 0 && h.hubTakesMore() {
			start["permissions"] = all
		}
		h.hubSend(start)
		return nil
	}
	if was.settings != now.settings {
		h.hubSend(map[string]any{"type": "plugin.settings", "plugin": e.ID, "settings": json.RawMessage(now.settings)})
	}
	keys := make([]string, 0, len(now.shared)+len(was.shared))
	for k := range now.shared {
		keys = append(keys, k)
	}
	for k := range was.shared {
		if _, ok := now.shared[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		v, ok := now.shared[k]
		if v == was.shared[k] && ok == (was.shared[k] != "") {
			continue
		}
		msg := map[string]any{"type": "plugin.shared", "plugin": e.ID, "key": k}
		if ok {
			msg["value"] = json.RawMessage(v)
		}
		h.hubSend(msg)
	}
	return nil
}

// hubSend writes a message to gasho-plugin-host (nothing while none runs).
func (h *Hub) hubSend(msg any) {
	if p := h.plugins.host.proc; p != nil && !h.stopped.Load() {
		p.Send(encode(msg))
	}
}

// ---- its process ----

// hubStart starts gasho-plugin-host.
func (h *Hub) hubStart() {
	host := &h.plugins.host
	host.gen++
	gen := host.gen
	cfg := pluginhost.Config{Path: host.src.Path, Args: []string{"--cache-dir", host.src.CacheDir}, Env: host.src.Env}
	proc, err := pluginhost.Start(cfg,
		func(line []byte) { h.enqueue(func() error { return h.onHubLine(gen, line) }) },
		func(err error) { h.enqueue(func() error { return h.onHubEnd(gen, err) }) })
	if err != nil {
		host.startError = fmt.Sprintf("gasho-plugin-host を起動できません（%v）。", err)
		hublog.Logf("gasho-plugin-host: %v", err)
		h.hubRestartLater()
		return
	}
	host.proc, host.ready, host.startedAt, host.startError = proc, false, time.Now(), ""
	hublog.Logf("gasho-plugin-host started (pid %d)", proc.Pid())
	wait := host.src.HelloWait
	if wait <= 0 {
		wait = hubHelloWait
	}
	h.after(wait, func() {
		if host.gen == gen && host.proc == proc && !host.ready {
			h.hubHangs("it did not say hello in " + wait.String())
		}
	})
}

// hubHangs kills a gasho-plugin-host that runs but answers nothing (why): its end (onHubEnd) fails the calls under way,
// and it is started again. It has no ping: it is taken to hang when it does not say hello, or does not answer a call by
// the relay's time-out, though it answers a part's call that takes too long itself (docs/plugin-host.md).
func (h *Hub) hubHangs(why string) {
	host := &h.plugins.host
	if host.proc == nil {
		return
	}
	hublog.Logf("gasho-plugin-host (pid %d) hangs: %s; killed", host.proc.Pid(), why)
	host.proc.Kill()
}

// hubStop stops gasho-plugin-host: its parts first, then itself once the calls it took are answered.
func (h *Hub) hubStop() {
	host := &h.plugins.host
	if host.proc == nil {
		return
	}
	for id := range host.told {
		h.hubSend(map[string]any{"type": "plugin.stop", "plugin": id})
	}
	clear(host.told)
	clear(host.status)
	if !host.stopping {
		host.stopping = true
		gen := host.gen
		h.after(hubDrain, func() {
			if host.stopping && host.gen == gen {
				h.hubClose()
			}
		})
	}
	h.hubDrained()
}

// hubDrained closes gasho-plugin-host when it is being stopped and no call it took waits for its answer.
func (h *Hub) hubDrained() {
	host := &h.plugins.host
	if !host.stopping {
		return
	}
	for _, c := range host.calls {
		if c.gen == host.gen {
			return
		}
	}
	h.hubClose()
}

// hubClose closes the socket of gasho-plugin-host, which ends: what it owes is not waited for any more.
func (h *Hub) hubClose() {
	host := &h.plugins.host
	if host.proc == nil {
		return
	}
	proc := host.proc
	host.proc, host.ready, host.stopping = nil, false, false
	// Its end is not one to start it again for.
	host.gen++
	host.quick = 0
	proc.Close()
	h.onHubGone("gasho-plugin-host を止めました。")
	hublog.Log("gasho-plugin-host stopped")
}

// hubRestartLater starts gasho-plugin-host again after a while, the longer when it ends soon after it starts.
func (h *Hub) hubRestartLater() {
	host := &h.plugins.host
	if host.restarting {
		return
	}
	host.restarting = true
	delay := host.src.RestartDelay
	if delay <= 0 {
		delay = time.Second
	}
	for range min(host.quick, 10) {
		delay *= 2
	}
	delay = min(delay, hubRestartMax)
	host.quick++
	h.after(delay, func() {
		host.restarting = false
		if err := h.hubSync(); err != nil {
			hublog.Logf("gasho-plugin-host: %v", err)
		}
	})
}

// onHubEnd: gasho-plugin-host ended by itself (it crashed, or was killed): the calls under way fail, and it is started
// again.
func (h *Hub) onHubEnd(gen uint64, err error) error {
	host := &h.plugins.host
	if gen != host.gen || host.proc == nil {
		return nil
	}
	if time.Since(host.startedAt) >= hubQuickEnd {
		host.quick = 0
	}
	host.proc, host.ready = nil, false
	clear(host.told)
	clear(host.status)
	why := "exited"
	if err != nil {
		why = err.Error()
	}
	hublog.Logf("gasho-plugin-host ended: %s", why)
	h.onHubGone(hubDown)
	h.hubRestartLater()
	return h.pluginsToClients()
}

// onHubGone: the gasho-plugin-host that ran is gone; the calls waiting for it fail with why.
func (h *Hub) onHubGone(why string) {
	host := &h.plugins.host
	host.daemonsSent, host.daemonsKey, host.daemonsDue = "", "", false
	var gone []*hubCall
	for id, c := range host.calls {
		gone = append(gone, c)
		delete(host.calls, id)
	}
	slices.SortFunc(gone, func(a, b *hubCall) int { return compareSeq(a.seq, b.seq) })
	for _, c := range gone {
		h.hubAnswer(c, nil, why)
	}
	h.onViewDaemonClose("", why)
	// The daemon parts' calls it made are answered to none.
	for id, c := range h.plugins.calls {
		if c.host {
			delete(h.plugins.calls, id)
		}
	}
}

// onHubLine is a message of gasho-plugin-host (gen: of which process).
func (h *Hub) onHubLine(gen uint64, line []byte) error {
	host := &h.plugins.host
	if gen != host.gen || host.proc == nil {
		return nil
	}
	msg, raw, ok := parse(line, true)
	if !ok {
		return nil
	}
	t := strOr(get(msg, "type"))
	if !host.ready && t != "hello" {
		return nil
	}
	switch t {
	case "hello":
		host.ready = true
		host.api, host.version = strOr(get(msg, "api")), strOr(get(msg, "version"))
		hublog.Logf("gasho-plugin-host %s (plugin API %s) is ready", host.version, host.api)
		// The working servers before the first part.
		h.hubSendDaemons()
		if err := h.hubSync(); err != nil {
			return err
		}
		// The views the screens showed of the one before are drawn again.
		h.onViewDaemonReady("")
	case "plugin.status":
		list, _ := array(get(msg, "plugins"))
		was := host.status
		host.status = map[string]plugins.PluginStatus{}
		for _, p := range list {
			id, ok := str(get(p, "id"))
			if _, told := host.told[id]; !ok || !told {
				continue
			}
			host.status[id] = plugins.PluginStatus{State: strOr(get(p, "state")), Error: jsSlice(strOr(get(p, "error")), 2000), SHA256: strOr(get(p, "sha256"))}
		}
		err := h.pluginsToClients()
		h.onViewPartsStatus("", was, host.status)
		return err
	case "plugin.response":
		rid, _ := str(get(msg, "requestId"))
		c := host.calls[rid]
		if c == nil || c.gen != gen {
			return nil
		}
		delete(host.calls, rid)
		if e, ok := str(get(msg, "error")); ok {
			h.hubAnswer(c, nil, jsSlice(e, 2000))
		} else {
			h.hubAnswer(c, get(msg, "result"), "")
		}
		h.hubDrained()
	case "plugin.view.tree", "plugin.view.result", "plugin.view.invalidate", "plugin.view.screen", "plugin.view.refresh":
		return h.onViewDaemonMessage("", t, msg, raw)
	case "plugin.shared.set":
		return h.onHubSharedSet(msg)
	case "plugin.setting.set":
		return h.onHubSettingSet(msg)
	case "daemons.call":
		return h.onDaemonsCall(gen, msg)
	}
	return nil
}

// hubAnswer answers a call of a hub part's method: result, or why it failed.
func (h *Hub) hubAnswer(c *hubCall, result any, e string) {
	if c.client != nil {
		if e != "" {
			h.send(c.client, responseError(c.requestID, e))
		} else {
			h.send(c.client, obj("type", "plugin.response", "requestId", c.requestID, "result", result))
		}
		return
	}
	if c.daemon != nil && h.daemons[c.machine] == c.daemon {
		if e != "" {
			h.send(c.daemon, map[string]any{"type": "plugin.hub.result", "requestId": c.requestID, "error": e})
		} else {
			h.send(c.daemon, obj("type", "plugin.hub.result", "requestId", c.requestID, "result", result))
		}
	}
}

// ---- the calls of hub parts' methods ----

// methodSpec is a method of a plugin (gasho-plugin.json methods), and its time-out in ms and kind: false when it has
// no such method.
func methodSpec(manifest *plugins.Object, method any) (timeoutMs uint64, write, ok bool) {
	m, isStr := str(method)
	if !isStr {
		return 0, false, false
	}
	methods, _ := manifest.Get("methods")
	spec, ok := child(methods, m)
	if !ok {
		return 0, false, false
	}
	seconds := uint64(plugins.DefaultTimeoutSeconds)
	if t, ok := child(spec, "timeoutSeconds"); ok {
		if n, ok := t.(json.Number); ok {
			if u, err := strconv.ParseUint(string(n), 10, 64); err == nil {
				seconds = u
			}
		}
	}
	kind, _ := child(spec, "kind")
	return seconds * 1000, kind == "write", true
}

// summaryOf is what a call of a method says it does, for the operations log: the method's name when it says nothing.
func summaryOf(msg map[string]any, method any) string {
	s, _ := str(get(msg, "summary"))
	if s = jsSlice(jsTrim(s), 300); s != "" {
		return s
	}
	return jsString(method)
}

// hubCallTo sends a call of the method of plugin's hub part to gasho-plugin-host, for c: the relay's request id is
// added. It fails after its time-out (the margin added).
func (h *Hub) hubCallTo(c *hubCall, out map[string]any, timeoutMs uint64) {
	host := &h.plugins.host
	id := newID()
	c.seq, c.gen = h.nextSeq(), host.gen
	host.calls[id] = c
	out["type"], out["requestId"], out["timeoutMs"] = "plugin.request", id, timeoutMs
	h.after(time.Duration(timeoutMs)*time.Millisecond+relayMargin, func() {
		if call := host.calls[id]; call != nil {
			delete(host.calls, id)
			h.hubAnswer(call, nil, "Gasho サーバーの hub の part から応答がありません。")
			// The gasho-plugin-host it went to hangs (it answers a call that takes too long itself).
			if call.gen == host.gen {
				h.hubHangs(fmt.Sprintf("no answer to a call of %s in %d ms", call.plugin, timeoutMs))
			}
			h.hubDrained()
		}
	})
	h.hubSend(out)
}

// hubMethodCall is a screen's call of a method of a plugin's hub part (plugin.request without machine).
func (h *Hub) hubMethodCall(c *conn, rid string, entry plugins.Entry, msg map[string]any) error {
	reply := func(e string) error {
		h.send(c, responseError(rid, e))
		return nil
	}
	manifest := entry.Revision.Manifest
	name := manifestString(manifest, "name")
	if !plugins.HasHubPart(manifest) {
		return reply(name + hubNoPart)
	}
	method := get(msg, "method")
	timeoutMs, write, ok := methodSpec(manifest, method)
	if !ok {
		return reply(fmt.Sprintf("%s に %s という処理はありません。", name, jsString(method)))
	}
	out := map[string]any{"plugin": entry.ID, "method": method, "caller": "app"}
	if sessionID := get(msg, "sessionId"); defined(sessionID) {
		s, ok := str(sessionID)
		if !ok || s == "" || jsLen(s) > 100 {
			return reply("セッションの指定が正しくありません。")
		}
		out["sessionId"] = s
		if m := h.machineOfSession(s); m != "" {
			out["machine"] = m
		}
	}
	params := get(msg, "params")
	if defined(params) {
		if jsLen(string(encode(params))) > maxParamsBytes {
			return reply(fmt.Sprintf("引数が大きすぎます（%dKB まで）。", maxParamsBytes/1024))
		}
		out["params"] = params
	}
	if !h.hubRunning(entry.ID) {
		return reply(name + hubStopped)
	}
	if write {
		out["write"] = true
		h.audit(map[string]any{
			"machine": "", "sessionId": strOr(out["sessionId"]), "event": "Gasho:plugin.call", "at": now(),
			"summary": fmt.Sprintf("%s：%s (by %s via %s)", name, summaryOf(msg, method), c.device, entry.ID),
		})
	}
	h.hubCallTo(&hubCall{plugin: entry.ID, client: c, requestID: rid}, out, timeoutMs)
	return nil
}

// onHubCall is a daemon part's call of a method of its plugin's hub part (plugin.hub.call: the hub interface).
func (h *Hub) onHubCall(machine string, d *conn, msg map[string]any) error {
	rid, ok := str(get(msg, "requestId"))
	if !ok || rid == "" || jsLen(rid) > 100 {
		return nil
	}
	reply := func(e string) error {
		h.send(d, map[string]any{"type": "plugin.hub.result", "requestId": rid, "error": e})
		return nil
	}
	if h.holding != "" {
		return reply(h.holding)
	}
	entry, ok := h.pluginEntry(get(msg, "plugin"))
	if !ok || entry.Revision == nil {
		return reply(noPlugin)
	}
	manifest := entry.Revision.Manifest
	name := manifestString(manifest, "name")
	if !plugins.HasHubPart(manifest) {
		return reply(name + hubNoPart)
	}
	method := get(msg, "method")
	timeoutMs, write, ok := methodSpec(manifest, method)
	if !ok {
		return reply(fmt.Sprintf("%s に %s という処理はありません。", name, jsString(method)))
	}
	out := map[string]any{"plugin": entry.ID, "method": method, "caller": "daemon", "machine": machine}
	if params := get(msg, "params"); defined(params) {
		if jsLen(string(encode(params))) > maxParamsBytes {
			return reply(fmt.Sprintf("引数が大きすぎます（%dKB まで）。", maxParamsBytes/1024))
		}
		out["params"] = params
	}
	if !h.hubRunning(entry.ID) {
		return reply(name + hubStopped)
	}
	if write {
		out["write"] = true
	}
	h.hubCallTo(&hubCall{plugin: entry.ID, daemon: d, machine: machine, requestID: rid}, out, timeoutMs)
	return nil
}

// onHubDaemonClose: a working server is gone; the calls its daemon parts made of hub parts are answered to none.
func (h *Hub) onHubDaemonClose(d *conn) {
	for id, c := range h.plugins.host.calls {
		if c.daemon == d {
			delete(h.plugins.host.calls, id)
		}
	}
	h.hubDrained()
}

// onHubClientClose: a page is gone; its calls are answered to none.
func (h *Hub) onHubClientClose(c *conn) {
	for id, call := range h.plugins.host.calls {
		if call.client == c {
			delete(h.plugins.host.calls, id)
		}
	}
	h.hubDrained()
}

// ---- the daemon parts' methods, for the hub parts (daemons.call) ----

// onDaemonsCall is a hub part's call of a method of its plugin's daemon part on a working server: plugin.request to
// that gasho-daemon, with the caller "hub"; its answer goes back as daemons.result. It may say (plugin API 2.2) what it
// does, for the operations log (summary), and to wait for less than the method's time (timeoutMs).
func (h *Hub) onDaemonsCall(gen uint64, msg map[string]any) error {
	rid, ok := str(get(msg, "requestId"))
	if !ok || rid == "" || jsLen(rid) > 100 {
		return nil
	}
	reply := func(e string) error {
		h.hubSend(map[string]any{"type": "daemons.result", "requestId": rid, "error": e})
		return nil
	}
	if h.holding != "" {
		return reply(h.holding)
	}
	entry, ok := h.pluginEntry(get(msg, "plugin"))
	if _, told := h.plugins.host.told[entry.ID]; !ok || entry.Revision == nil || !told {
		return reply("このプラグインの hub の part は、Gasho サーバーで動いていません。")
	}
	manifest := entry.Revision.Manifest
	name := manifestString(manifest, "name")
	if !plugins.HasDaemonPart(manifest) {
		return reply(name + " には working server で動く部分がありません。")
	}
	method := get(msg, "method")
	timeoutMs, write, ok := methodSpec(manifest, method)
	if !ok {
		return reply(fmt.Sprintf("%s に %s という処理はありません。", name, jsString(method)))
	}
	if ms, ok := safeInteger(get(msg, "timeoutMs")); ok && ms > 0 {
		timeoutMs = min(timeoutMs, uint64(ms))
	}
	params := get(msg, "params")
	if defined(params) && jsLen(string(encode(params))) > maxParamsBytes {
		return reply(fmt.Sprintf("引数が大きすぎます（%dKB まで）。", maxParamsBytes/1024))
	}
	machine := strOr(get(msg, "machine"))
	if h.machines[machine] == nil {
		return reply("この working server はありません。")
	}
	daemon := h.daemons[machine]
	if daemon == nil {
		return reply("この working server はオフラインです。")
	}
	// One that does not take plugin.request's caller would run the call as the app's (docs/compatibility.md).
	if !isTrue(get(h.machines[machine], "canTakePluginCaller")) {
		return reply(hubCallerOld)
	}
	enabled, err := plugins.Enabled(h.ctx, entry.ID)
	if err != nil {
		return err
	}
	if state := h.pluginDaemonStates(entry, enabled)[machine]; state.State != "running" {
		return reply(h.whyNotRunning(entry, machine, state))
	}
	id := newID()
	h.plugins.calls[id] = &pendingCall{seq: h.nextSeq(), machine: machine, host: true, hostGen: gen, clientRequestID: rid}
	h.askedBy(id, asker{machine: machine, plugin: entry.ID, by: "hub"})
	h.after(time.Duration(timeoutMs)*time.Millisecond+relayMargin, func() { h.onPluginCallTimeout(id) })
	writeFlag := undefined
	if write {
		writeFlag = true
		h.audit(map[string]any{
			"machine": machine, "sessionId": "", "event": "Gasho:plugin.call", "at": now(),
			"summary": fmt.Sprintf("%s：%s (by hub via %s)", name, summaryOf(msg, method), entry.ID),
		})
	}
	h.send(daemon, obj("type", "plugin.request", "requestId", id, "plugin", entry.ID, "method", method, "params", params,
		"timeoutMs", timeoutMs, "write", writeFlag, "caller", "hub"))
	return nil
}

// whyNotRunning is why the daemon part of a plugin does not run on a working server (state), for the person: a hub part
// shows it as it is.
func (h *Hub) whyNotRunning(entry plugins.Entry, machine string, state plugins.DaemonState) string {
	manifest := entry.Revision.Manifest
	here := manifestString(manifest, "name") + " は、この working server "
	switch state.State {
	case "offline":
		return "この working server はオフラインです。"
	case "old":
		// Of the plugin API 1, or only of 2 (DaemonStateOf).
		if s, ok := h.plugins.status[machine]; ok && plugins.Supports(s.API, manifestString(manifest, "api")) {
			return wasmOld
		}
		return oldDaemon
	case "off":
		return here + "では動かしていません。"
	case "stopped":
		return here + "ではまだ動いていません。"
	case "failed":
		if state.Error != "" {
			// At most 500 characters (plugins.ParseStatus).
			return here + "で動かせませんでした：" + state.Error
		}
		return here + "で動かせませんでした。"
	}
	return here + "では動いていません。"
}

// daemonsAnswer answers a hub part's daemons.call, made by the gasho-plugin-host gen.
func (h *Hub) daemonsAnswer(c *pendingCall, result any, e string) {
	if c.hostGen != h.plugins.host.gen {
		return
	}
	if e != "" {
		h.hubSend(map[string]any{"type": "daemons.result", "requestId": c.clientRequestID, "error": e})
		return
	}
	h.hubSend(obj("type", "daemons.result", "requestId", c.clientRequestID, "result", result))
}

// ---- the working servers, their sessions and worktrees (daemons) ----

// hubDaemonsChanged: what gasho-plugin-host is told of the working servers may have changed; it is told within
// hubDaemonsHold.
func (h *Hub) hubDaemonsChanged() {
	host := &h.plugins.host
	if !host.ready || host.daemonsDue {
		return
	}
	host.daemonsDue = true
	h.after(hubDaemonsHold, func() {
		host.daemonsDue = false
		h.hubSendDaemons()
	})
}

// hubSendDaemons tells gasho-plugin-host the working servers, sessions and worktrees, when they changed.
func (h *Hub) hubSendDaemons() {
	host := &h.plugins.host
	if !host.ready {
		return
	}
	daemons := h.hubDaemons()
	text := string(encode(daemons))
	if text == host.daemonsSent {
		return
	}
	if h.hubTakesMore() {
		key := daemonsKeyOf(daemons)
		if wait := h.activityHold() - time.Since(host.daemonsAt); key == host.daemonsKey && wait > 0 {
			if !host.activityDue {
				host.activityDue = true
				h.after(wait, func() {
					host.activityDue = false
					h.hubDaemonsChanged()
				})
			}
			return
		}
		host.daemonsKey, host.daemonsAt = key, time.Now()
	}
	host.daemonsSent = text
	if p := host.proc; p != nil && !h.stopped.Load() {
		p.Send([]byte(text))
	}
}

// hubTakesMore says whether gasho-plugin-host takes what plugin API 2.2 added to daemons and plugin.start.
func (h *Hub) hubTakesMore() bool { return plugins.WasmSupports(h.plugins.host.api, hubMoreAPI) }

func (h *Hub) activityHold() time.Duration {
	if d := h.plugins.host.src.ActivityHold; d > 0 {
		return d
	}
	return hubActivityHold
}

// daemonsKeyOf is a daemons message without when the sessions were last active, nor the orders that go by it.
func daemonsKeyOf(daemons map[string]any) string {
	sorted := func(k string) []string {
		list, _ := daemons[k].([]any)
		out := make([]string, len(list))
		for i, v := range list {
			out[i] = string(encode(without(v, "lastActivityAt")))
		}
		slices.Sort(out)
		return out
	}
	return string(encode([]any{daemons["machines"], sorted("sessions"), sorted("worktrees")}))
}

// hubDaemons is the daemons message: the working servers, the sessions of all of them (the one used last first) and
// the worktrees the sidebar of plugin API 1 lists (SessionListContext.worktrees of Gasho.Web): those of Gasho's
// sessions, the one used last first, then the other worktrees of the repositories registered with each working server.
func (h *Hub) hubDaemons() map[string]any {
	entries := h.pluginEntries()
	more := h.hubTakesMore()
	machines := []any{}
	type used struct {
		key  string
		last float64
		s    map[string]any
	}
	var sessions []used
	type worktree struct {
		key      string
		last     float64
		w        map[string]any
		sessions []map[string]any
	}
	byKey := map[string]*worktree{}
	var worktrees []*worktree
	for _, id := range h.order {
		m := h.machines[id]
		if m == nil {
			continue
		}
		_, connected := h.daemons[id]
		online := connected && isTrue(get(m, "connected"))
		running := map[string]any{}
		var status *plugins.DaemonStatus
		if s, ok := h.plugins.status[id]; ok {
			status = &s
		}
		for _, e := range entries {
			if e.Revision == nil || !plugins.HasDaemonPart(e.Revision.Manifest) {
				continue
			}
			enabled, _ := plugins.Enabled(h.ctx, e.ID)
			if plugins.DaemonStateOf(e, enabled, online, status).State == "running" {
				running[e.ID] = manifestString(e.Revision.Manifest, "version")
			}
		}
		machine := map[string]any{"id": id, "name": strOr(m["name"]), "online": online, "plugins": running}
		if more {
			machine["agents"], machine["profiles"] = hubAgentsOf(m), listOr(get(m, "profiles"))
		}
		machines = append(machines, machine)
		list, _ := array(get(m, "sessions"))
		for _, s := range list {
			info := hubSessionOf(id, s, more)
			if info == nil {
				continue
			}
			last := lastUsed(s)
			sessions = append(sessions, used{key: id + "\x1f" + strOr(get(s, "sessionId")), last: last, s: info})
			if !isTrue(get(s, "managed")) || get(s, "profile") == "chat" {
				continue
			}
			wt := get(s, "worktree")
			path, hasWorktree := str(get(wt, "path"))
			if !hasWorktree {
				path = strOr(get(s, "cwd"))
			}
			key := id + "\x1f" + path
			w := byKey[key]
			if w == nil {
				out := map[string]any{"machine": id, "path": path}
				if hasWorktree {
					if b, ok := str(get(wt, "branch")); ok {
						out["branch"] = b
					}
					if r, ok := str(get(wt, "repo")); ok {
						out["repo"] = r
					}
				}
				if g := get(s, "github"); isObject(g) {
					out["github"] = g
				}
				w = &worktree{key: key, w: out}
				byKey[key] = w
				worktrees = append(worktrees, w)
			}
			w.sessions = append(w.sessions, s.(map[string]any))
			w.last = max(w.last, last)
		}
	}
	slices.SortStableFunc(sessions, func(a, b used) int {
		return cmp.Or(cmp.Compare(b.last, a.last), cmp.Compare(a.key, b.key))
	})
	slices.SortStableFunc(worktrees, func(a, b *worktree) int {
		return cmp.Or(cmp.Compare(b.last, a.last), cmp.Compare(a.key, b.key))
	})
	// The other worktrees of the registered repositories, as git lists them.
	for _, id := range h.order {
		repos, _ := array(get(h.machines[id], "repos"))
		for _, r := range repos {
			list, _ := array(get(r, "worktrees"))
			for _, t := range list {
				path, ok := str(get(t, "path"))
				if !ok {
					continue
				}
				key := id + "\x1f" + path
				if w := byKey[key]; w != nil {
					// git's list is read more often than a session's worktree.
					if b, ok := str(get(t, "branch")); ok {
						w.w["branch"] = b
					} else {
						delete(w.w, "branch")
					}
					continue
				}
				out := map[string]any{"machine": id, "path": path, "repo": strOr(get(r, "path"))}
				if b, ok := str(get(t, "branch")); ok {
					out["branch"] = b
				}
				if g := get(r, "github"); isObject(g) {
					out["github"] = g
				}
				w := &worktree{key: key, w: out}
				byKey[key] = w
				worktrees = append(worktrees, w)
			}
		}
	}
	outSessions := make([]any, len(sessions))
	for i, s := range sessions {
		outSessions[i] = s.s
	}
	outWorktrees := make([]any, len(worktrees))
	for i, w := range worktrees {
		// In the order they started: the order of the tabs.
		slices.SortStableFunc(w.sessions, func(a, b map[string]any) int {
			return cmp.Or(cmp.Compare(numberOr(get(a, "startedAt")), numberOr(get(b, "startedAt"))), cmp.Compare(strOr(get(a, "sessionId")), strOr(get(b, "sessionId"))))
		})
		ids := make([]any, len(w.sessions))
		for j, s := range w.sessions {
			ids[j] = strOr(get(s, "sessionId"))
		}
		w.w["sessions"] = ids
		outWorktrees[i] = w.w
	}
	return map[string]any{"type": "daemons", "machines": machines, "sessions": outSessions, "worktrees": outWorktrees}
}

// hubSessionFields are those of SessionInfo a hub part is told (HubPartSession), as they are.
var hubSessionFields = []string{"sessionId", "agent", "cwd", "name", "managed", "profile", "status", "github", "gitBranch"}

// hubSessionFields22 are those told besides since plugin API 2.2.
var hubSessionFields22 = []string{"title", "startedAt", "lastActivityAt", "pendingInputs", "previousSessionIds", "model"}

// hubAgentsOf is the agents of a working server (MachineInfo.agents) as a hub part is told them (HubPartAgent).
func hubAgentsOf(m map[string]any) []any {
	out := []any{}
	for _, kind := range agentKinds {
		a := get(get(m, "agents"), kind)
		if !isObject(a) {
			continue
		}
		models := []any{}
		for _, x := range listOr(get(a, "models")) {
			model := map[string]any{"id": get(x, "id"), "name": get(x, "name"), "efforts": listOr(get(x, "efforts"))}
			if d, ok := str(get(x, "defaultEffort")); ok {
				model["defaultEffort"] = d
			}
			models = append(models, model)
		}
		if kind == "claude" && len(models) == 0 {
			models = claudeModelsOf(m)
		}
		out = append(out, map[string]any{"id": kind, "status": get(a, "status"), "canLaunch": isTrue(get(a, "canLaunch")),
			"operations": listOr(get(a, "operations")), "models": models})
	}
	return out
}

// claudeModelsOf is Claude Code's models on a working server, as those of an agent: a gasho-daemon tells them apart
// (MachineInfo.models), and the effort levels of those the default account offers (modelCatalog).
func claudeModelsOf(m map[string]any) []any {
	out := []any{}
	for _, x := range listOr(get(m, "models")) {
		id := strOr(get(x, "id"))
		if id == "default" {
			continue
		}
		efforts := []any{}
		for _, c := range listOr(get(m, "modelCatalog")) {
			if strOr(get(c, "value")) == id {
				efforts = listOr(get(c, "effortLevels"))
				break
			}
		}
		out = append(out, map[string]any{"id": id, "name": get(x, "name"), "efforts": efforts})
	}
	return out
}

// listOr is a list, or an empty one for what is none.
func listOr(v any) []any {
	if list, ok := array(v); ok && list != nil {
		return list
	}
	return []any{}
}

// hubSessionOf is a session of the working server machine as a hub part is told it, with more of it since plugin API 2.2
// (more): nil for one without its id.
func hubSessionOf(machine string, s any, more bool) map[string]any {
	if _, ok := str(get(s, "sessionId")); !ok {
		return nil
	}
	out := map[string]any{"machine": machine}
	for _, k := range hubSessionFields {
		if v := get(s, k); defined(v) && v != nil {
			out[k] = v
		}
	}
	if more {
		for _, k := range hubSessionFields22 {
			if v := get(s, k); defined(v) && v != nil {
				out[k] = v
			}
		}
		if tasks := listOr(get(s, "background")); len(tasks) > 0 {
			out["background"] = len(tasks)
		}
		if why, ok := str(get(get(s, "awaiting"), "for")); ok {
			out["awaiting"] = why
		}
	}
	if repos, ok := array(get(s, "repos")); ok {
		list := make([]any, 0, len(repos))
		for _, r := range repos {
			p, ok := str(get(r, "path"))
			if !ok {
				continue
			}
			repo := map[string]any{"path": p}
			for _, k := range []string{"github", "branch"} {
				if v := get(r, k); defined(v) && v != nil {
					repo[k] = v
				}
			}
			list = append(list, repo)
		}
		out["repos"] = list
	}
	return out
}

// lastUsed is when a session was last used: its latest activity, or its start (Gasho.Web's lastUsed).
func lastUsed(s any) float64 {
	if n, ok := number(get(s, "lastActivityAt")); ok {
		return n
	}
	return numberOr(get(s, "startedAt"))
}

func numberOr(v any) float64 {
	n, _ := number(v)
	return n
}

// machineOfSession is the working server a session runs on ("" when none of them has it).
func (h *Hub) machineOfSession(id string) string {
	for _, m := range h.order {
		list, _ := array(get(h.machines[m], "sessions"))
		for _, s := range list {
			if get(s, "sessionId") == id {
				return m
			}
		}
	}
	return ""
}

// machineOfWorktree is the working server a worktree is on ("" when it is on none, or on more than one).
func (h *Hub) machineOfWorktree(path string) string {
	found := ""
	for _, m := range h.order {
		has := false
		list, _ := array(get(h.machines[m], "sessions"))
		for _, s := range list {
			if get(get(s, "worktree"), "path") == path || get(s, "cwd") == path {
				has = true
			}
		}
		repos, _ := array(get(h.machines[m], "repos"))
		for _, r := range repos {
			wts, _ := array(get(r, "worktrees"))
			for _, t := range wts {
				if get(t, "path") == path {
					has = true
				}
			}
		}
		if has {
			if found != "" {
				return ""
			}
			found = m
		}
	}
	return found
}

// ---- settings and shared values ----

// onHubSettingSet is a hub part's plugin.setting.set (hub-host.set-setting, plugin API 2.2): one of its own settings
// (scope hub) kept as a screen's plugin.setting is, told to the screens and to the part, and answered. The operations log
// names the plugin.
func (h *Hub) onHubSettingSet(msg map[string]any) error {
	rid, ok := str(get(msg, "requestId"))
	if !ok || rid == "" || jsLen(rid) > 100 {
		return nil
	}
	reply := func(e string) {
		h.hubSend(obj("type", "plugin.setting.result", "requestId", rid, "error", orUndefined(e)))
	}
	if h.holding != "" {
		reply(h.holding)
		return nil
	}
	entry, ok := h.pluginEntry(get(msg, "plugin"))
	if !ok || entry.Revision == nil {
		reply(noPlugin)
		return nil
	}
	if !plugins.HasHubPart(entry.Revision.Manifest) {
		reply(entry.Name() + hubNoPart)
		return nil
	}
	wrong, err := h.saveSetting(entry, get(msg, "key"), get(msg, "value"), entry.ID, "この設定は、hub の part の設定ではありません。", "hub")
	if err != nil || wrong != "" {
		reply(wrong)
		return err
	}
	err = h.pluginsChanged()
	reply("")
	return err
}

// onHubSharedSet is a hub part's plugin.shared.set: kept as a browser's plugin.shared is, and answered.
func (h *Hub) onHubSharedSet(msg map[string]any) error {
	rid, ok := str(get(msg, "requestId"))
	if !ok || rid == "" || jsLen(rid) > 100 {
		return nil
	}
	return h.sharedSet(msg, func(e string) {
		h.hubSend(obj("type", "plugin.shared.result", "requestId", rid, "error", orUndefined(e)))
	}, "hub")
}

// hubAfterShared: a shared value of plugin was kept as its hub part set it: it is not told it again.
func (h *Hub) hubAfterShared(plugin, key string) {
	if t := h.plugins.host.told[plugin]; t != nil {
		v, err := plugins.Shared(h.ctx, plugin)
		if err != nil {
			return
		}
		if x, ok := v.Get(key); ok {
			t.shared[key] = string(encode(x))
		}
	}
}

// ---- as the Gasho server stops ----

// closeHub stops gasho-plugin-host as the relay ends (Wait), and waits for it to end (at most pluginhost.Stop).
func (h *Hub) closeHub() {
	p := h.plugins.host.proc
	if p == nil {
		return
	}
	h.plugins.host.proc = nil
	p.Close()
	select {
	case <-p.Ended():
	case <-time.After(pluginhost.Stop + time.Second):
	}
}
