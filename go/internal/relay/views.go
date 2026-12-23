// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// The views of plugins of plugin API 2 (4rtofl/Gasho.Epic#1175, 4rtofl/Gasho.Hub#334; docs/wasm-plugins.md): a
// plugin's component on a working server draws a view as a tree, which gasho-daemon checks and the relay passes to
// the screen that asked for it without reading it (only its size is looked at). A screen asks for the tree of a view
// (plugin.view.render) or for the contributions to a place (plugin.view.contributions); what the person does goes back
// to the component (plugin.view.event). The component asks for a view to be drawn again (plugin.view.invalidate):
// that goes to the screen that showed it, and to no other; and for its contributions to be read again
// (plugin.view.refresh), to every screen.
//
// Each view a screen shows has an instance of the relay's (newID), which gasho-daemon is told in place of the
// screen's: two screens that show the same view have two. All this for a plugin with a daemon.wasm on a gasho-daemon
// that runs components of its API (plugin.status wasmApi). It was the Beta feature wasm-plugins, which has no On/Off
// any more (4rtofl/Gasho.Hub#333, docs/compatibility.md): a screen that knows no views asks for none.

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
)

const (
	// wasmVersion is the least version of gasho-daemon that runs components (wasm-plugins' requires): an older one is
	// told the plugins as of 1.x alone.
	wasmVersion = "1.110.0"
	// maxTreeBytes is a tree of a view, at most (as JSON); gasho-daemon sends none larger.
	maxTreeBytes = 1 << 20
	// maxViewBytes is what a screen sends with a request of a view (its context, an event), at most (as JSON).
	maxViewBytes = 64 * 1024
	// maxScreenBytes is what gasho-daemon says to do on the screen after an event, at most (as JSON).
	maxScreenBytes = 256 * 1024
	// maxViewsPerPage is the views one page (connection) may show at once.
	maxViewsPerPage = 200
	// renderTimeout is how long a render or the contributions may take; eventTimeout, an event. Both are longer than
	// gasho-daemon's own cut, so that its answer with the error comes first.
	renderTimeout = requestTimeout
	eventTimeout  = 60*time.Second + relayMargin

	wasmOld  = "この working server の gasho-daemon は古いため、wasm のプラグインを動かせません。gasho-daemon を更新してください。"
	tooLarge = "%sが大きすぎます（%dKB まで）。"
)

// view is a view a page shows, of a plugin's component on a working server.
type view struct {
	// id is the relay's instance, which gasho-daemon is told.
	id              string
	client          *conn
	machine, plugin string
	instance        string
	// retold is the version (SHA-256) of its part that ran anew and it was told to be drawn again for, while it has
	// not been drawn since ("": none).
	retold string
}

// viewKey is what names a view on a page: the page, the working server, the plugin and the page's instance.
type viewKey struct {
	client                    *conn
	machine, plugin, instance string
}

func (v *view) key() viewKey { return viewKey{v.client, v.machine, v.plugin, v.instance} }

// viewCall is a request of a page about a view (plugin.view.render, plugin.view.contributions, plugin.view.event),
// waiting for gasho-daemon's answer: answer is the type it is answered with (plugin.view.tree, plugin.view.result).
type viewCall struct {
	seq             uint64
	client          *conn
	clientRequestID string
	machine, plugin string
	answer          string
	// view is the view to draw (plugin.view.render).
	view *view
}

// wasmFor says whether the gasho-daemon d is told the plugins' components: it is of the version that runs them.
func (h *Hub) wasmFor(d *conn) bool {
	return atLeast(strOr(get(h.machines[d.machine], "daemonVersion")), wasmVersion)
}

// ---- browsers ----

// onViewClientMessage is plugin.view.render, plugin.view.contributions, plugin.view.event and plugin.view.close of a
// browser.
func (h *Hub) onViewClientMessage(c *conn, t string, msg map[string]any) error {
	plugin, _ := str(get(msg, "plugin"))
	machine, _ := str(get(msg, "machine"))
	// Without machine: a view of the plugin's hub part, on the Gasho server (hubparts.go).
	hub := !defined(get(msg, "machine"))
	if t == "plugin.view.close" {
		instance, _ := str(get(msg, "instance"))
		if v := h.plugins.viewKeys[viewKey{c, machine, plugin, instance}]; v != nil {
			h.closeView(v, true)
		}
		return nil
	}
	rid, ok := str(get(msg, "requestId"))
	if !ok || rid == "" || jsLen(rid) > 100 {
		return nil
	}
	answer := "plugin.view.tree"
	if t == "plugin.view.event" {
		answer = "plugin.view.result"
	}
	reply := func(e string) error {
		h.send(c, map[string]any{"type": answer, "requestId": rid, "error": e})
		return nil
	}
	if v := h.plugins.viewKeys[viewKey{c, machine, plugin, strOr(get(msg, "instance"))}]; v != nil && !h.partRuns(machine, plugin) {
		// Whatever it asks fails, and ends no part: it is drawn once the part runs.
		v.retold = ""
	}
	refused := h.viewRefused
	if hub {
		refused = h.hubViewRefused
	}
	if wrong, err := refused(c, plugin, machine); err != nil || wrong != "" {
		if err != nil {
			return err
		}
		return reply(wrong)
	}
	daemon := h.daemons[machine]
	out := map[string]any{"type": t, "plugin": plugin}
	timeout := renderTimeout
	var drawn *view
	switch t {
	case "plugin.view.render":
		instance, ok := str(get(msg, "instance"))
		if !ok || instance == "" || jsLen(instance) > 100 {
			return reply("view の instance の指定が正しくありません。")
		}
		context := get(msg, "view")
		if !isObject(context) {
			return reply("view の指定が正しくありません。")
		}
		if len(encode(context)) > maxViewBytes {
			return reply(fmt.Sprintf(tooLarge, "view の指定", maxViewBytes/1024))
		}
		v := h.plugins.viewKeys[viewKey{c, machine, plugin, instance}]
		if v == nil {
			open := 0
			for _, other := range h.plugins.views {
				if other.client == c {
					open++
				}
			}
			if open >= maxViewsPerPage {
				return reply(fmt.Sprintf("1 つの画面で開ける view は %d までです。", maxViewsPerPage))
			}
			v = &view{id: newID(), client: c, machine: machine, plugin: plugin, instance: instance}
			h.plugins.views[v.id] = v
			h.plugins.viewKeys[v.key()] = v
		}
		out["instance"], out["view"] = v.id, context
		drawn = v
	case "plugin.view.contributions":
		place, ok := str(get(msg, "place"))
		if !ok || place == "" || jsLen(place) > 100 {
			return reply("場所の指定が正しくありません。")
		}
		out["place"] = place
		if !h.viewTarget(msg, out) {
			return reply("セッションか worktree の指定が正しくありません。")
		}
		if app := get(msg, "app"); defined(app) {
			out["app"] = app
		}
		if len(encode(out)) > maxViewBytes {
			return reply(fmt.Sprintf(tooLarge, "指定", maxViewBytes/1024))
		}
	case "plugin.view.event":
		if instance, ok := str(get(msg, "instance")); ok {
			v := h.plugins.viewKeys[viewKey{c, machine, plugin, instance}]
			if v == nil {
				return reply("この view は開かれていません。開き直してください。")
			}
			out["instance"] = v.id
		} else {
			place, ok := str(get(msg, "place"))
			if !ok || place == "" || jsLen(place) > 100 {
				return reply("view か場所の指定が正しくありません。")
			}
			out["place"] = place
			if !h.viewTarget(msg, out) {
				return reply("セッションか worktree の指定が正しくありません。")
			}
		}
		event := get(msg, "event")
		if !defined(event) {
			return reply("event の指定が正しくありません。")
		}
		if len(encode(event)) > maxViewBytes {
			return reply(fmt.Sprintf(tooLarge, "event", maxViewBytes/1024))
		}
		out["event"] = event
		timeout = eventTimeout
	default:
		return nil
	}
	id := newID()
	out["requestId"] = id
	h.plugins.viewCalls[id] = &viewCall{seq: h.nextSeq(), client: c, clientRequestID: rid, machine: machine, plugin: plugin, answer: answer, view: drawn}
	h.after(timeout, func() {
		if call := h.plugins.viewCalls[id]; call != nil {
			delete(h.plugins.viewCalls, id)
			h.send(call.client, map[string]any{"type": call.answer, "requestId": call.clientRequestID, "error": noAnswer})
		}
	})
	if hub {
		// The working server of the session or the worktree it is about, as a hub part finds them in daemons.
		if s, ok := str(out["sessionId"]); ok {
			set(out, "machine", orUndefined(h.machineOfSession(s)))
		} else if w, ok := str(out["worktree"]); ok {
			set(out, "machine", orUndefined(h.machineOfWorktree(w)))
		}
		h.hubSend(out)
		return nil
	}
	h.send(daemon, out)
	return nil
}

// hubViewRefused is why a page cannot have the views of plugin's hub part ("" when it can).
func (h *Hub) hubViewRefused(c *conn, plugin, _ string) (string, error) {
	if h.holding != "" {
		return h.holding, nil
	}
	entry, ok := h.pluginEntry(plugin)
	if !ok || entry.Revision == nil {
		return noPlugin, nil
	}
	name := manifestString(entry.Revision.Manifest, "name")
	enabled, err := plugins.Enabled(h.ctx, entry.ID)
	if err != nil {
		return "", err
	}
	if !enabled {
		return name + " は無効になっています。", nil
	}
	if !plugins.HasHubPart(entry.Revision.Manifest) {
		return name + hubNoPart, nil
	}
	if !h.hubRunning(entry.ID) {
		return name + hubStopped, nil
	}
	return "", nil
}

// viewTarget copies the session (sessionId) or the worktree (worktree, its top folder) a request is about into out:
// false when one is not right.
func (h *Hub) viewTarget(msg, out map[string]any) bool {
	for key, most := range map[string]int{"sessionId": 100, "worktree": 4096} {
		v := get(msg, key)
		if !defined(v) {
			continue
		}
		s, ok := str(v)
		if !ok || s == "" || jsLen(s) > most {
			return false
		}
		out[key] = s
	}
	return true
}

// viewRefused is why a page cannot have the views of plugin on machine ("" when it can).
func (h *Hub) viewRefused(c *conn, plugin, machine string) (string, error) {
	if h.holding != "" {
		return h.holding, nil
	}
	entry, ok := h.pluginEntry(plugin)
	if !ok || entry.Revision == nil {
		return noPlugin, nil
	}
	manifest := entry.Revision.Manifest
	name := manifestString(manifest, "name")
	enabled, err := plugins.Enabled(h.ctx, entry.ID)
	if err != nil {
		return "", err
	}
	if !enabled {
		return name + " は無効になっています。", nil
	}
	if plugins.WasmFile(manifest, "daemon") == "" {
		return name + " には、working server で動く wasm の部分（daemon.wasm）がありません。", nil
	}
	if h.daemons[machine] == nil {
		return "この working server はオフラインです。", nil
	}
	w, _ := manifest.Get("wasm")
	api, _ := child(w, "api")
	if s, ok := h.plugins.status[machine]; !ok || !plugins.WasmSupports(s.WasmAPI, strOr(api)) {
		return wasmOld, nil
	}
	return "", nil
}

// closeView forgets a view, and tells gasho-daemon (tell) when it is connected.
func (h *Hub) closeView(v *view, tell bool) {
	delete(h.plugins.views, v.id)
	delete(h.plugins.viewKeys, v.key())
	if v.machine == "" {
		if tell {
			h.hubSend(map[string]any{"type": "plugin.view.close", "plugin": v.plugin, "instance": v.id})
		}
		return
	}
	if d := h.daemons[v.machine]; tell && d != nil {
		h.send(d, map[string]any{"type": "plugin.view.close", "plugin": v.plugin, "instance": v.id})
	}
}

// onViewClientClose: a page is gone. Its views are closed on gasho-daemon, and its requests forgotten.
func (h *Hub) onViewClientClose(c *conn) {
	var gone []*view
	for _, v := range h.plugins.views {
		if v.client == c {
			gone = append(gone, v)
		}
	}
	for _, v := range gone {
		h.closeView(v, true)
	}
	for id, call := range h.plugins.viewCalls {
		if call.client == c {
			delete(h.plugins.viewCalls, id)
		}
	}
}

// ---- gasho-daemons ----

// onViewDaemonMessage is plugin.view.tree, plugin.view.result, plugin.view.invalidate and plugin.view.refresh of a
// gasho-daemon. raw is plugin.view.tree as it came: its tree is passed on as it is.
func (h *Hub) onViewDaemonMessage(machine, t string, msg map[string]any, raw map[string]json.RawMessage) error {
	switch t {
	case "plugin.view.tree", "plugin.view.result":
		rid, _ := str(get(msg, "requestId"))
		call := h.plugins.viewCalls[rid]
		if call == nil || call.machine != machine || call.answer != t {
			return nil
		}
		delete(h.plugins.viewCalls, rid)
		reply := map[string]any{"type": t, "requestId": call.clientRequestID}
		if e, ok := str(get(msg, "error")); ok {
			reply["error"] = jsSlice(e, 2000)
			h.send(call.client, reply)
			return nil
		}
		if t == "plugin.view.tree" {
			tree := raw["tree"]
			if len(tree) > maxTreeBytes {
				reply["error"] = fmt.Sprintf("画面の木が大きすぎます（%dMiB まで）。", maxTreeBytes>>20)
				h.send(call.client, reply)
				return nil
			}
			if tree != nil {
				reply["tree"] = tree
				if call.view != nil {
					call.view.retold = ""
				}
			}
			if r, ok := safeInteger(get(msg, "revision")); ok {
				reply["revision"] = r
			}
		} else if screen := get(msg, "screen"); defined(screen) {
			if len(encode(screen)) > maxScreenBytes {
				reply["error"] = fmt.Sprintf(tooLarge, "画面への操作", maxScreenBytes/1024)
				h.send(call.client, reply)
				return nil
			}
			reply["screen"] = screen
		}
		h.send(call.client, reply)
	case "plugin.view.invalidate":
		plugin, _ := str(get(msg, "plugin"))
		instance, _ := str(get(msg, "instance"))
		v := h.plugins.views[instance]
		if v == nil || v.machine != machine || v.plugin != plugin {
			return nil
		}
		h.send(v.client, invalidateOf(v))
	case "plugin.view.refresh":
		// machine "": of a hub part (gasho-plugin-host's).
		part := "daemon"
		if machine == "" {
			part = "hub"
		}
		entry, ok := h.pluginEntry(get(msg, "plugin"))
		if !ok || entry.Revision == nil || plugins.WasmFile(entry.Revision.Manifest, part) == "" {
			return nil
		}
		h.broadcast(obj("type", t, "plugin", entry.ID, "machine", orUndefined(machine)))
	}
	return nil
}

// onViewDaemonReady: a gasho-daemon (re)connected, with none of the views it had: the pages that show views of its
// working server are told to draw them again, which makes them anew there.
func (h *Hub) onViewDaemonReady(machine string) {
	for _, v := range h.plugins.views {
		if v.machine == machine {
			h.send(v.client, invalidateOf(v))
		}
	}
}

// onViewPartsStatus: the parts on machine ("": the hub parts) stood as was, and stand as now (plugin.status). One that
// runs anew, or another version of it in its place, has none of the views the one before drew: the pages that show
// them are told to draw them again. A view told so that was not drawn since is not told again for the same version: its
// render may be what ends the part, which is started no more after 5 ends in 10 minutes.
func (h *Hub) onViewPartsStatus(machine string, was, now map[string]plugins.PluginStatus) {
	for _, v := range h.plugins.views {
		before, part := was[v.plugin], now[v.plugin]
		if v.machine != machine || part.State != "running" || before.State == "running" && before.SHA256 == part.SHA256 {
			continue
		}
		if v.retold != "" && v.retold == part.SHA256 {
			continue
		}
		v.retold = part.SHA256
		h.send(v.client, invalidateOf(v))
	}
}

// partRuns says whether the part of plugin on machine ("": its hub part) was last said to run.
func (h *Hub) partRuns(machine, plugin string) bool {
	if machine == "" {
		return h.hubRunning(plugin)
	}
	return h.plugins.status[machine].Plugins[plugin].State == "running"
}

// invalidateOf is what tells the page of v to draw it again: without machine for a view of a hub part.
func invalidateOf(v *view) map[string]any {
	return obj("type", "plugin.view.invalidate", "plugin", v.plugin, "machine", orUndefined(v.machine), "instance", v.instance)
}

// onViewDaemonClose: a working server is gone (machine "": gasho-plugin-host); the requests of views under way on it
// fail, saying why. Its views stay, to be drawn again once it is back (onViewDaemonReady).
func (h *Hub) onViewDaemonClose(machine, why string) {
	var gone []*viewCall
	for id, call := range h.plugins.viewCalls {
		if call.machine == machine {
			gone = append(gone, call)
			delete(h.plugins.viewCalls, id)
		}
	}
	slices.SortFunc(gone, func(a, b *viewCall) int { return compareSeq(a.seq, b.seq) })
	for _, call := range gone {
		h.send(call.client, map[string]any{"type": call.answer, "requestId": call.clientRequestID, "error": why})
	}
}

// onSharedSet is a component's plugin.shared.set (the shared interface of plugin API 2): the value is kept as a
// browser's plugin.shared is, every browser and gasho-daemon hears of it, and it is answered.
func (h *Hub) onSharedSet(c *conn, msg map[string]any) error {
	rid, ok := str(get(msg, "requestId"))
	if !ok || rid == "" || jsLen(rid) > 100 {
		return nil
	}
	return h.sharedSet(msg, func(e string) {
		h.send(c, obj("type", "plugin.shared.result", "requestId", rid, "error", orUndefined(e)))
	}, "daemon")
}

// sharedSet keeps the value a component of the part (daemon, hub) of a plugin set, and answers it with reply.
func (h *Hub) sharedSet(msg map[string]any, reply func(e string), part string) error {
	entry, ok := h.pluginEntry(get(msg, "plugin"))
	if !ok || entry.Revision == nil {
		reply(noPlugin)
		return nil
	}
	if plugins.WasmFile(entry.Revision.Manifest, part) == "" {
		if part == "hub" {
			reply(entry.Name() + hubNoPart)
		} else {
			reply(entry.Name() + " には、working server で動く wasm の部分（daemon.wasm）がありません。")
		}
		return nil
	}
	key := strOr(get(msg, "key"))
	wrong, moved, err := h.saveShared(entry.ID, get(msg, "key"), get(msg, "value"))
	if err != nil || wrong != "" {
		reply(wrong)
		return err
	}
	if part == "hub" {
		h.hubAfterShared(entry.ID, key)
	}
	if moved {
		if err := h.headingsChanged(); err != nil {
			return err
		}
	}
	if err := h.pluginsToClients(); err != nil {
		return err
	}
	if err := h.hubSync(); err != nil {
		return err
	}
	if err := h.pluginsToDaemons(false); err != nil {
		return err
	}
	reply("")
	return nil
}
