// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// The views of plugins of plugin API 2 (4rtofl/Gasho.Epic#1175, 4rtofl/Gasho.Hub#334; docs/wasm-plugins.md): a
// plugin's component on a working server draws a view as a tree, which gasho-daemon checks and the relay passes to
// the screen that asked for it without reading it (only its size is looked at). A screen asks for the tree of a view
// (plugin.view.render) or for the contributions to a place (plugin.view.contributions); what the person does goes back
// to the component (plugin.view.event). The component asks for a view to be drawn again (plugin.view.invalidate):
// that goes to the screen that showed it, and to no other; so does what it asks of the screen after it answered
// (plugin.view.screen, plugin API 2.2); and for its contributions to be read again (plugin.view.refresh), to every
// screen.
//
// Each view a screen shows has an instance of the relay's (newID), which gasho-daemon is told in place of the
// screen's: two browsers that show the same view have two. A view is kept for viewKeep once its page's connection is gone
// (a phone put to sleep): the page goes on with it when it asks for its tree again by its instance, from the same browser,
// and gasho-daemon is not told of it (4rtofl/Gasho.Hub#402). All this for a plugin with a daemon.wasm on a gasho-daemon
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
	// told of no plugin.
	wasmVersion = "1.110.0"
	// wasmViewsAPI is the plugin API 2 that added to what a screen says of a view (viewFor).
	wasmViewsAPI = "2.2"
	// maxTreeBytes is a tree of a view, at most (as JSON); gasho-daemon sends none larger.
	maxTreeBytes = 4 << 20
	// maxViewBytes is what a screen says of a view (its context, the app), at most (as JSON); maxUIEventBytes, what the
	// person did in it (the text of an issue in one field, say).
	maxViewBytes    = 64 * 1024
	maxUIEventBytes = 256 * 1024
	// maxScreenBytes is what gasho-daemon says to do on the screen, after an event or later, at most (as JSON);
	// maxScreenActions, how many things.
	maxScreenBytes   = 256 * 1024
	maxScreenActions = 100
	// maxViewsPerPage is the views one page (connection) may show at once.
	maxViewsPerPage = 200
	// viewKeep is how long a view is kept once its page's connection is gone; maxViewsLeft, how many of one browser.
	// viewUnseen, how long until its part is told that it is not seen (hideViewsLeft).
	viewKeep     = 5 * time.Minute
	viewUnseen   = 10 * time.Second
	maxViewsLeft = 200
	// renderTimeout is how long a render or the contributions may take; eventTimeout, an event. Both are longer than
	// gasho-daemon's own cut, so that its answer with the error comes first.
	renderTimeout = requestTimeout
	eventTimeout  = 60*time.Second + relayMargin

	wasmOld  = "この working server の gasho-daemon は古いため、wasm のプラグインを動かせません。gasho-daemon を更新してください。"
	tooLarge = "%sが大きすぎます（%dKB まで）。"

	// What the person did in a view was sent, and the working server or gasho-plugin-host was gone before it answered.
	eventLostDaemon = "working server との接続が切れたので、結果が分かりません。"
	eventLostHub    = "プラグインが止まったので、結果が分かりません。"
)

// view is a view a page shows, of a plugin's component on a working server.
type view struct {
	// id is the relay's instance, which gasho-daemon is told.
	id string
	// client is the page that shows it, of the browser device: nil once its connection is gone, at left.
	client          *conn
	device          string
	left            time.Time
	machine, plugin string
	instance        string
	// where is the place it shows in (placeOf): a page goes on with a view left only in the same one; session, the
	// session of it. Both as the page last said: the id of a session changes (/clear).
	where, session string
	// context is what the page last said of it, while its part has it so and is to be told once it is not seen
	// (hideViewsLeft): nil for others.
	context map[string]any
	// retold is the version (SHA-256) of its part that ran anew and it was told to be drawn again for, while it has
	// not been drawn since ("": none).
	retold string
}

// viewKey is what names a view: the browser, the working server, the plugin and the page's instance (which no two pages
// of a browser share: the apps make it so).
type viewKey struct {
	device, machine, plugin, instance string
}

func (v *view) key() viewKey { return viewKey{v.device, v.machine, v.plugin, v.instance} }

// placeOf is where a view shows, of its context: the place, the contribution, and the session or the worktree.
func placeOf(context any) string {
	return string(encode([]any{orNull(get(context, "slot")), orNull(get(context, "id")), orNull(get(context, "sessionId")), orNull(get(context, "worktree"))}))
}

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

// viewPart is a part of a plugin that draws: on the working server machine ("": its hub part).
type viewPart struct{ machine, plugin string }

// refusedPart is that a page asked for a view or the contributions of a part that did not run (waits): it is told to
// ask again once the part runs (onViewPartsStatus), as it may miss that the part does. told is the version (SHA-256) of
// the part it was told so for, failed that the part failed to draw for it since: while nothing was drawn, it is not told
// again for the same version, as what it asks for may be what ends the part (view.retold is so for a view).
type refusedPart struct {
	waits  bool
	told   string
	failed bool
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
		// Of a page that is back and shows it no more, too. Not of the connection a page had before the one it has now.
		if v := h.plugins.viewKeys[viewKey{c.device, machine, plugin, instance}]; v != nil && (v.client == c || v.client == nil) {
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
	if v := h.plugins.viewKeys[viewKey{c.device, machine, plugin, strOr(get(msg, "instance"))}]; v != nil && !h.partRuns(machine, plugin) {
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
		if answer == "plugin.view.tree" {
			h.viewWaits(c, viewPart{machine, plugin})
		}
		return reply(wrong)
	}
	daemon := h.daemons[machine]
	out := map[string]any{"type": t, "plugin": plugin}
	timeout := renderTimeout
	var drawn *view
	session := ""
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
		where := placeOf(context)
		v := h.plugins.viewKeys[viewKey{c.device, machine, plugin, instance}]
		if v != nil && v.client != c && v.where != where {
			// An app started again may come to an instance it had before, by chance.
			h.closeView(v, true)
			v = nil
		}
		if v == nil || v.client != c {
			open := 0
			for _, other := range h.plugins.views {
				if other.client == c {
					open++
				}
			}
			if open >= maxViewsPerPage {
				return reply(fmt.Sprintf("1 つの画面で開ける view は %d までです。", maxViewsPerPage))
			}
		}
		if v == nil {
			v = &view{id: newID(), device: c.device, machine: machine, plugin: plugin, instance: instance}
			h.plugins.views[v.id] = v
			h.plugins.viewKeys[v.key()] = v
		}
		// The page is back, on another connection: the one before may not be found gone yet (a ping finds it).
		v.client, v.left = c, time.Time{}
		v.where, v.session = where, strOr(get(context, "sessionId"))
		out["instance"], out["view"] = v.id, h.viewFor(machine, context)
		v.context = h.contextToHide(machine, plugin, context)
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
			out["app"] = h.appFor(machine, app)
		}
		if len(encode(out)) > maxViewBytes {
			return reply(fmt.Sprintf(tooLarge, "指定", maxViewBytes/1024))
		}
	case "plugin.view.event":
		if instance, ok := str(get(msg, "instance")); ok {
			v := h.plugins.viewKeys[viewKey{c.device, machine, plugin, instance}]
			if v == nil || v.client != c {
				return reply("この view は開かれていません。開き直してください。")
			}
			out["instance"], session = v.id, v.session
		} else {
			place, ok := str(get(msg, "place"))
			if !ok || place == "" || jsLen(place) > 100 {
				return reply("view か場所の指定が正しくありません。")
			}
			out["place"] = place
			if !h.viewTarget(msg, out) {
				return reply("セッションか worktree の指定が正しくありません。")
			}
			session = strOr(out["sessionId"])
		}
		event := get(msg, "event")
		if !defined(event) {
			return reply("event の指定が正しくありません。")
		}
		if len(encode(event)) > maxUIEventBytes {
			return reply(fmt.Sprintf(tooLarge, "event", maxUIEventBytes/1024))
		}
		out["event"] = event
		timeout = eventTimeout
	default:
		return nil
	}
	id := newID()
	out["requestId"] = id
	h.plugins.viewCalls[id] = &viewCall{seq: h.nextSeq(), client: c, clientRequestID: rid, machine: machine, plugin: plugin, answer: answer, view: drawn}
	if t == "plugin.view.event" && !hub {
		h.askedBy(id, asker{machine: machine, plugin: plugin, session: session, by: c.device})
	}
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

// takesViews says whether the part on machine ("": gasho-plugin-host) takes what plugin API 2.2 added to a view's context
// and to the app's.
func (h *Hub) takesViews(machine string) bool {
	if machine == "" {
		return plugins.WasmSupports(h.plugins.host.api, wasmViewsAPI)
	}
	return plugins.WasmSupports(h.plugins.status[machine].WasmAPI, wasmViewsAPI)
}

// viewFor is a view's context as the part on machine takes it, and appFor what a screen says of the app (its app):
// without what plugin API 2.2 added for an older part, which drops a message with a field it does not know.
func (h *Hub) viewFor(machine string, context any) any {
	if h.takesViews(machine) {
		return context
	}
	out := without(context, "drafts")
	if app := get(out, "app"); isObject(app) {
		out["app"] = h.appFor(machine, app)
	}
	return out
}

func (h *Hub) appFor(machine string, app any) any {
	if !isObject(app) || h.takesViews(machine) {
		return app
	}
	return without(app, "utcOffset", "visible", "kept")
}

// without is an object without keys.
func without(o any, keys ...string) map[string]any {
	m, _ := o.(map[string]any)
	out := clone(m)
	for _, k := range keys {
		delete(out, k)
	}
	return out
}

// contextToHide is context, of a view that is to be told once it is not seen: of a part of plugin API 2.2 or newer (it
// says so in the app, app.visible), not told so already. nil for others.
func (h *Hub) contextToHide(machine, plugin string, context any) map[string]any {
	entry, ok := h.pluginEntry(plugin)
	if !ok || entry.Revision == nil || !h.takesViews(machine) {
		return nil
	}
	w, _ := entry.Revision.Manifest.Get("wasm")
	api, _ := child(w, "api")
	app := get(context, "app")
	if !plugins.WasmSupports(strOr(api), wasmViewsAPI) || !isObject(app) || get(app, "visible") == false {
		return nil
	}
	c, _ := context.(map[string]any)
	return c
}

// viewWaits: what the page of c asked part to draw was refused, or lost with the part; it is told once the part runs.
func (h *Hub) viewWaits(c *conn, part viewPart) {
	// Of what there is alone, so that a page has no more of them than there are parts.
	if _, ok := h.pluginEntry(part.plugin); !ok || part.machine != "" && h.machines[part.machine] == nil {
		return
	}
	if c.refused == nil {
		c.refused = map[viewPart]*refusedPart{}
	}
	if c.refused[part] == nil {
		c.refused[part] = &refusedPart{}
	}
	c.refused[part].waits = true
}

// viewDrawn: part answered what the page of c asked it to draw, with a tree (ok) or an error.
func viewDrawn(c *conn, part viewPart, ok bool) {
	r := c.refused[part]
	switch {
	case r == nil:
	case !ok:
		r.failed = true
	case r.waits:
		r.told, r.failed = "", false
	default:
		delete(c.refused, part)
	}
}

// refreshRefused tells the pages that wait for a part on machine ("": the hub parts) that runs now to ask again.
func (h *Hub) refreshRefused(machine string, now map[string]plugins.PluginStatus) {
	refused := h.viewRefused
	if machine == "" {
		refused = h.hubViewRefused
	}
	for _, c := range h.clients {
		for part, r := range c.refused {
			s := now[part.plugin]
			if part.machine != machine || !r.waits || s.State != "running" || r.failed && r.told == s.SHA256 {
				continue
			}
			// Refused again (of a plugin that is off, say), it would only wait again.
			if wrong, err := refused(c, part.plugin, machine); err != nil || wrong != "" {
				continue
			}
			r.waits, r.told, r.failed = false, s.SHA256, false
			h.send(c, obj("type", "plugin.view.refresh", "plugin", part.plugin, "machine", orUndefined(machine)))
		}
	}
}

// hubViewRefused is why a page cannot have the views of plugin's hub part ("" when it can).
func (h *Hub) hubViewRefused(c *conn, plugin, _ string) (string, error) {
	if h.holding != "" {
		return h.holding, nil
	}
	entry, ok := h.pluginEntry(plugin)
	if !ok || entry.Revision == nil {
		return whyNoPlugin(entry), nil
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
		return whyNoPlugin(entry), nil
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

// onViewClientClose: a page's connection is gone. Its views are left for the page to come back to, for viewKeep, and its
// requests forgotten. Of those left of the browser, the ones left first are closed beyond maxViewsLeft.
func (h *Hub) onViewClientClose(c *conn) {
	at, had := time.Now(), false
	var left []*view
	for _, v := range h.plugins.views {
		if v.client == c {
			v.client, v.left, had = nil, at, true
		}
		if v.client == nil && v.device == c.device {
			left = append(left, v)
		}
	}
	if had {
		slices.SortFunc(left, func(a, b *view) int { return a.left.Compare(b.left) })
		for len(left) > maxViewsLeft {
			h.closeView(left[0], true)
			left = left[1:]
		}
		h.after(viewUnseen, func() { h.hideViewsLeft(time.Now()) })
		h.after(viewKeep, func() { h.closeViewsLeft(time.Now()) })
	}
	for id, call := range h.plugins.viewCalls {
		if call.client == c {
			delete(h.plugins.viewCalls, id)
		}
	}
}

// hideViewsLeft has the views whose page did not come back in viewUnseen, as of at, drawn once more as ones the person
// does not see (app.visible false), so that a view that reads something again and again stops: a page that is there says
// so itself. The tree goes to no one. The page that comes back draws them again, seen.
func (h *Hub) hideViewsLeft(at time.Time) {
	for _, v := range h.plugins.views {
		if v.client != nil || v.context == nil || at.Sub(v.left) < viewUnseen {
			continue
		}
		context := clone(v.context)
		v.context = nil
		if !h.partRuns(v.machine, v.plugin) || !h.takesViews(v.machine) {
			continue
		}
		app := without(context["app"])
		app["visible"] = false
		context["app"] = app
		out := map[string]any{"type": "plugin.view.render", "requestId": newID(), "plugin": v.plugin, "instance": v.id, "view": context}
		if v.machine == "" {
			h.hubSend(out)
		} else if d := h.daemons[v.machine]; d != nil {
			h.send(d, out)
		}
	}
}

// closeViewsLeft closes the views whose page did not come back in viewKeep, as of at.
func (h *Hub) closeViewsLeft(at time.Time) {
	for _, v := range h.plugins.views {
		if v.client == nil && at.Sub(v.left) >= viewKeep {
			h.closeView(v, true)
		}
	}
}

// onViewDeviceRevoked: a browser's registration is taken back, and none of its pages comes back.
func (h *Hub) onViewDeviceRevoked(device string) {
	for _, v := range h.plugins.views {
		if v.device == device {
			h.closeView(v, true)
		}
	}
}

// ---- gasho-daemons ----

// onViewDaemonMessage is plugin.view.tree, plugin.view.result, plugin.view.invalidate, plugin.view.screen and
// plugin.view.refresh of a gasho-daemon (machine "": of gasho-plugin-host). What is of a view whose page is away goes to
// none: the page asks for the tree again once it is back. raw is plugin.view.tree as it came: its tree is passed on as it is.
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
		e, failed := str(get(msg, "error"))
		if t == "plugin.view.tree" {
			viewDrawn(call.client, viewPart{machine, call.plugin}, !failed)
		}
		if failed {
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
	case "plugin.view.screen":
		plugin, _ := str(get(msg, "plugin"))
		instance, _ := str(get(msg, "instance"))
		v := h.plugins.views[instance]
		if v == nil || v.machine != machine || v.plugin != plugin {
			return nil
		}
		actions, ok := array(get(msg, "actions"))
		if !ok || len(actions) > maxScreenActions || len(encode(actions)) > maxScreenBytes {
			return nil
		}
		h.send(v.client, obj("type", t, "plugin", v.plugin, "machine", orUndefined(v.machine), "instance", v.instance, "actions", actions))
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
			v.context = nil
			h.send(v.client, anewOf(v))
		}
	}
}

// onViewPartsStatus: the parts on machine ("": the hub parts) stood as was, and stand as now (plugin.status). One that
// runs anew, or another version of it in its place, has none of the views the one before drew: the pages that show
// them are told to draw them again. A view told so that was not drawn since is not told again for the same version: its
// render may be what ends the part, which is started no more after 5 ends in 10 minutes. The pages a part refused are
// told to ask again once it runs, after they are told that it does (pluginsToClients).
func (h *Hub) onViewPartsStatus(machine string, was, now map[string]plugins.PluginStatus) {
	defer h.refreshRefused(machine, now)
	for _, v := range h.plugins.views {
		before, part := was[v.plugin], now[v.plugin]
		if v.machine != machine || part.State != "running" || before.State == "running" && before.SHA256 == part.SHA256 {
			continue
		}
		v.context = nil
		// A page that is away draws it again as it comes back.
		if v.client == nil || v.retold != "" && v.retold == part.SHA256 {
			continue
		}
		v.retold = part.SHA256
		h.send(v.client, anewOf(v))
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

// anewOf is invalidateOf for a view its part has no more (it started again, another version took its place, or what runs
// it connected again): the page's next render makes it anew, so the page is to tell it again what the view shows.
func anewOf(v *view) map[string]any {
	m := invalidateOf(v)
	m["anew"] = true
	return m
}

// onViewDaemonClose: a working server is gone (machine "": gasho-plugin-host); the requests of views under way on it
// fail, saying why; what the person did (plugin.view.result), that how it went is not known, as it may have been done.
// Its views stay, to be drawn again once it is back (onViewDaemonReady).
func (h *Hub) onViewDaemonClose(machine, why string) {
	// The parts did not end by what a page asked for: the pages that wait for them are told whatever failed before.
	for _, c := range h.clients {
		for part, r := range c.refused {
			if part.machine == machine {
				r.told, r.failed = "", false
			}
		}
	}
	var gone []*viewCall
	for id, call := range h.plugins.viewCalls {
		if call.machine == machine {
			gone = append(gone, call)
			delete(h.plugins.viewCalls, id)
		}
	}
	slices.SortFunc(gone, func(a, b *viewCall) int { return compareSeq(a.seq, b.seq) })
	lost := eventLostDaemon
	if machine == "" {
		lost = eventLostHub
	}
	for _, call := range gone {
		e := why
		if call.answer == "plugin.view.result" {
			e = lost
		} else {
			h.viewWaits(call.client, viewPart{machine, call.plugin})
		}
		h.send(call.client, map[string]any{"type": call.answer, "requestId": call.clientRequestID, "error": e})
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
		reply(whyNoPlugin(entry))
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
