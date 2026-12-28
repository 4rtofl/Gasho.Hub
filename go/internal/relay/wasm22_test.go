// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// The plugin API 2.2 through the relay (4rtofl/Gasho.Epic#1677, 4rtofl/Gasho.Hub#402): what a component asks of the
// screen after its answer, larger events, what is left out for a gasho-daemon or gasho-plugin-host of 2.1, the views
// kept while a screen is away, and what the hub parts are told and may do.

// runs has the gasho-daemon say it runs components of the plugin API 2 api, hello's and rewind's daemon parts among
// them; page hears of it all before it returns.
func (w wasmPeers) runs(t *testing.T, page *peer, api string) {
	t.Helper()
	w.daemon.send(map[string]any{"type": "plugin.status", "api": "1.31", "wasmApi": api, "plugins": []any{
		map[string]any{"id": "hello", "state": "running", "sha256": shaOf(helloWasm)},
		map[string]any{"id": "rewind", "state": "running", "sha256": shaOf(rewindDaemon)},
	}})
	for page.next("machine")["machine"].(map[string]any)["wasmApi"] != api {
	}
}

// otherDevice is a page of another browser, registered anew.
func (h *hubT) otherDevice() *peer {
	h.t.Helper()
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPad"}, nil)
	return h.wasmPage(strings.Split(headers.Get("Set-Cookie"), ";")[0], wasmVersion)
}

// hubPage asks for the page instance of rewind's hub part, through to gasho-plugin-host: the instance it is told.
func hubPage(t *testing.T, c *hostConn, page *peer, instance string) string {
	t.Helper()
	page.send(map[string]any{"type": "plugin.view.render", "requestId": "page-" + instance, "plugin": "rewind", "instance": instance,
		"view": map[string]any{"slot": "page", "id": "main"}})
	r := c.next("plugin.view.render")
	c.send(map[string]any{"type": "plugin.view.tree", "requestId": r["requestId"], "revision": 2, "tree": map[string]any{"nodes": []any{}, "fill": false}})
	if got := page.next("plugin.view.tree"); got["error"] != nil || got["revision"] != float64(2) {
		t.Fatalf("plugin.view.tree: %v", got)
	}
	return r["instance"].(string)
}

// away ends the connection of a page, and waits for the relay to have left n views of pages that are away.
func (h *hubT) away(page *peer, n int) {
	h.t.Helper()
	page.c.CloseNow()
	h.viewsLeft(n)
}

func (h *hubT) viewsLeft(n int) {
	h.t.Helper()
	for end := time.Now().Add(5 * time.Second); h.hub.ViewsLeft() != n; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			h.t.Fatalf("%d views of pages away, not %d", h.hub.ViewsLeft(), n)
		}
	}
}

// 1. The screens are told which plugin API 2 this Gasho server relays.
func TestTheScreensAreToldThePluginAPI2OfTheGashoServer(t *testing.T) {
	h, _ := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	if got := h.browserOfSnapshot(w.cookie)["server"].(map[string]any)["wasmApi"]; got != "2.2" {
		t.Errorf("ServerInfo.wasmApi: %v", got)
	}
}

// 2. What a component asks of the screen after it answered an event (plugin.view.screen) goes to the screen that shows
// the view, and to no other; not for a view it does not have, nor beyond the limits of plugin.view.result.
func TestWhatAViewAsksOfTheScreenGoesToTheScreenThatShowsItAlone(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, _ := hubRunning(t, h, host, w.browser)
	w.runs(t, w.browser, "2.2")
	a, b := w.browser, h.otherDevice()
	ofDaemon := openViewOf(t, w, a, "rewind", "r1", "panel")
	openViewOf(t, w, b, "rewind", "r2", "panel")
	ofHub := hubPage(t, c, a, "page")

	toast := []any{map[string]any{"type": "notify", "message": "消しました", "tone": "success"}}
	many := make([]any, 101)
	for i := range many {
		many[i] = map[string]any{"type": "close-panel"}
	}
	ask := func(plugin, instance string, actions any) map[string]any {
		return map[string]any{"type": "plugin.view.screen", "plugin": plugin, "instance": instance, "actions": actions}
	}
	for _, part := range []struct {
		name     string
		say      func(any)
		instance string
		other    string
		want     string
	}{
		{"daemon", w.daemon.send, ofDaemon, ofHub, `{"actions":` + asJSON(toast) + `,"instance":"panel","machine":"` + w.machine + `","plugin":"rewind","type":"plugin.view.screen"}`},
		{"hub", c.send, ofHub, ofDaemon, `{"actions":` + asJSON(toast) + `,"instance":"page","plugin":"rewind","type":"plugin.view.screen"}`},
	} {
		for what, msg := range map[string]map[string]any{
			"a view not known":          ask("rewind", "nobody", toast),
			"another plugin's view":     ask("plain", part.instance, toast),
			"a view of the other part":  ask("rewind", part.other, toast),
			"no list":                   ask("rewind", part.instance, map[string]any{"type": "close-panel"}),
			"more than 100":             ask("rewind", part.instance, many),
			"more than 256 KiB of JSON": ask("rewind", part.instance, []any{map[string]any{"type": "copy", "text": strings.Repeat("x", 256*1024)}}),
		} {
			part.say(msg)
			part.say(map[string]any{"type": "plugin.view.refresh", "plugin": "rewind"})
			if m := a.next("plugin.view.screen", "plugin.view.refresh"); m["type"] != "plugin.view.refresh" {
				t.Errorf("%s: %s: %.200s", part.name, what, asJSON(m))
			}
		}
		part.say(ask("rewind", part.instance, toast))
		if got := asJSON(a.next("plugin.view.screen")); got != part.want {
			t.Errorf("%s: %s, not %s", part.name, got, part.want)
		}
	}
	b.notSent("plugin.view.screen")
}

// 3. An event of a view has up to 256 KiB (the text of an issue in one field); a view's context stays at 64 KiB. A tree
// has up to 4 MiB.
func TestAnEventHasUpTo256KiBAndATreeUpTo4MiB(t *testing.T) {
	h, _ := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	w.runs(t, w.browser, "2.2")
	openView(t, w, w.browser, "r1", "i1")

	// {"value":"…"} is 12 bytes and the text.
	event := func(rid string, size int) {
		w.browser.send(map[string]any{"type": "plugin.view.event", "requestId": rid, "plugin": "hello", "machine": w.machine, "instance": "i1",
			"event": map[string]any{"value": strings.Repeat("x", size-12)}})
	}
	event("fits", 256*1024)
	e := w.daemon.next("plugin.view.event")
	if n := len(asJSON(e["event"])); n != 256*1024 {
		t.Errorf("an event of 256 KiB: %d bytes", n)
	}
	w.daemon.send(map[string]any{"type": "plugin.view.result", "requestId": e["requestId"]})
	if r := w.browser.next("plugin.view.result"); r["requestId"] != "fits" || r["error"] != nil {
		t.Errorf("an event of 256 KiB: %v", r)
	}
	event("larger", 256*1024+1)
	if r := w.browser.next("plugin.view.result"); r["requestId"] != "larger" || !strings.Contains(asJSON(r["error"]), "大きすぎます（256KB まで）") {
		t.Errorf("a larger one: %v", r)
	}
	w.browser.send(map[string]any{"type": "plugin.view.render", "requestId": "context", "plugin": "hello", "machine": w.machine, "instance": "i1",
		"view": map[string]any{"slot": "answer-selection", "id": "meaning", "selectedText": strings.Repeat("x", 64*1024)}})
	if r := w.browser.next("plugin.view.tree"); r["requestId"] != "context" || !strings.Contains(asJSON(r["error"]), "大きすぎます（64KB まで）") {
		t.Errorf("a context over 64 KiB: %v", r)
	}

	// {"nodes":["…"]} is 13 bytes and the text.
	for size, tooLarge := range map[int]bool{4 << 20: false, 4<<20 + 1: true} {
		w.browser.send(map[string]any{"type": "plugin.view.render", "requestId": "tree", "plugin": "hello", "machine": w.machine, "instance": "i1",
			"view": map[string]any{"slot": "answer-selection", "id": "meaning"}})
		r := w.daemon.next("plugin.view.render")
		w.daemon.send(map[string]any{"type": "plugin.view.tree", "requestId": r["requestId"], "tree": map[string]any{"nodes": []any{strings.Repeat("x", size-14)}}})
		got := w.browser.next("plugin.view.tree")
		if (got["error"] != nil) != tooLarge || (got["tree"] == nil) != tooLarge {
			t.Errorf("a tree of %d bytes: %.200s", size, asJSON(got))
		}
	}
}

// 4. What the plugin API 2.2 adds to a view's context and to the app's (utcOffset, visible, kept, drafts) goes to a
// gasho-daemon and a gasho-plugin-host of 2.2, and is left out for one of 2.1, which would drop the whole message.
func TestWhatPluginAPI22AddsToAViewIsLeftOutForAnOlderPart(t *testing.T) {
	const (
		app    = `{"kind":"web","narrow":false,"revision":2,"settings":{}}`
		appAll = `{"kept":{"tab":"files"},"kind":"web","narrow":false,"revision":2,"settings":{},"utcOffset":540,"visible":false}`
	)
	for api, wants := range map[string]struct{ app, view string }{
		"2.0":  {app, `{"app":` + app + `,"id":"main","slot":"page"}`},
		"2.1":  {app, `{"app":` + app + `,"id":"main","slot":"page"}`},
		"2.2":  {appAll, `{"app":` + appAll + `,"drafts":["body"],"id":"main","slot":"page"}`},
		"2.10": {appAll, `{"app":` + appAll + `,"drafts":["body"],"id":"main","slot":"page"}`},
	} {
		t.Run(api, func(t *testing.T) {
			h, host, _ := withHubParts(t)
			w := h.wasmRegistered(wasmVersion)
			c, _ := hubRunningOf(t, h, host, w.browser, api)
			w.runs(t, w.browser, api)
			context := map[string]any{"slot": "page", "id": "main", "drafts": []any{"body"}, "app": map[string]any{"kind": "web", "revision": 2,
				"narrow": false, "settings": map[string]any{}, "utcOffset": 540, "visible": false, "kept": map[string]any{"tab": "files"}}}
			for _, part := range []struct {
				name    string
				machine any
				next    func(...string) map[string]any
			}{{"daemon", w.machine, w.daemon.next}, {"hub", nil, c.next}} {
				say := func(msg map[string]any) {
					msg["plugin"] = "rewind"
					if part.machine != nil {
						msg["machine"] = part.machine
					}
					w.browser.send(msg)
				}
				say(map[string]any{"type": "plugin.view.render", "requestId": "r", "instance": "i1", "view": context})
				if got := asJSON(part.next("plugin.view.render")["view"]); got != wants.view {
					t.Errorf("%s: the view: %s, not %s", part.name, got, wants.view)
				}
				say(map[string]any{"type": "plugin.view.contributions", "requestId": "c", "place": "session-header", "app": context["app"]})
				if got := asJSON(part.next("plugin.view.contributions")["app"]); got != wants.app {
					t.Errorf("%s: the app of the contributions: %s, not %s", part.name, got, wants.app)
				}
			}
		})
	}
}

// 5. The views of a page whose connection is gone are kept for 5 minutes: the same browser that asks for one of them
// by its instance goes on with the same view, and the parts are not told it was away. Another browser does not reach it.
func TestTheViewsOfAPageAwayAreKeptFor5MinutesForItsBrowser(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, _ := hubRunning(t, h, host, w.browser)
	w.runs(t, w.browser, "2.2")
	page := w.browser
	panel, main := openViewOf(t, w, page, "rewind", "r1", "panel"), hubPage(t, c, page, "page")
	h.away(page, 2)

	// Nothing is told while it is away, and nothing it is asked comes to another browser's page.
	other := h.otherDevice()
	w.daemon.send(map[string]any{"type": "plugin.view.invalidate", "plugin": "rewind", "instance": panel})
	c.send(map[string]any{"type": "plugin.view.screen", "plugin": "rewind", "instance": main, "actions": []any{map[string]any{"type": "back"}}})
	if got := redrawn(t, other, "rewind", w.daemon.send); got != "" {
		t.Errorf("told another browser: %s", got)
	}
	other.notSent("plugin.view.screen")
	other.send(map[string]any{"type": "plugin.view.event", "requestId": "e", "plugin": "rewind", "machine": w.machine, "instance": "panel", "event": map[string]any{"action": "x"}})
	if r := other.next("plugin.view.result"); r["error"] == nil {
		t.Errorf("another browser's event: %v", r)
	}
	other.send(map[string]any{"type": "plugin.view.close", "plugin": "rewind", "machine": w.machine, "instance": "panel"})
	if got := openViewOf(t, w, other, "rewind", "o1", "panel"); got == panel {
		t.Errorf("another browser has the view: %s", got)
	}

	// Back within 5 minutes: the same views.
	h.hub.TimePassesForViews(4 * time.Minute)
	page = h.wasmPage(w.cookie, wasmVersion)
	if got := openViewOf(t, w, page, "rewind", "r2", "panel"); got != panel {
		t.Errorf("the daemon part's view: %s, not %s", got, panel)
	}
	if got := hubPage(t, c, page, "page"); got != main {
		t.Errorf("the hub part's view: %s, not %s", got, main)
	}
	h.viewsLeft(0)
	h.hub.TimePassesForViews(time.Hour)
	w.daemon.send(map[string]any{"type": "plugin.view.invalidate", "plugin": "rewind", "instance": panel})
	if got := redrawn(t, page, "rewind", w.daemon.send); got != "rewind/"+w.machine+"/panel" {
		t.Errorf("drawn again once back: %q", got)
	}

	// Closed by the page once it is back, whether it drew it again or not.
	h.away(page, 2)
	page = h.wasmPage(w.cookie, wasmVersion)
	page.send(map[string]any{"type": "plugin.view.close", "plugin": "rewind", "instance": "page"})
	if got := c.next("plugin.view.close"); got["instance"] != main {
		t.Errorf("plugin.view.close: %v", got)
	}
	h.viewsLeft(1)
	// Away for 5 minutes: closed.
	h.hub.TimePassesForViews(5 * time.Minute)
	if got := w.daemon.next("plugin.view.close"); got["plugin"] != "rewind" || got["instance"] != panel {
		t.Errorf("plugin.view.close after 5 minutes: %v", got)
	}
	if got := openViewOf(t, w, page, "rewind", "r3", "panel"); got == panel {
		t.Error("the view closed is there again")
	}
}

// A page that is back before the relay found its connection gone (a phone that slept a moment: a ping finds it) goes on
// with its views too; what the connection before does then does not close them.
func TestAPageBackBeforeItsConnectionIsFoundGoneGoesOnWithItsViews(t *testing.T) {
	h, _ := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	w.runs(t, w.browser, "2.2")
	before := w.browser
	panel := openView(t, w, before, "r1", "panel")
	page := h.wasmPage(w.cookie, wasmVersion)
	if got := openView(t, w, page, "r2", "panel"); got != panel {
		t.Fatalf("%s, not %s", got, panel)
	}
	w.daemon.send(map[string]any{"type": "plugin.view.invalidate", "plugin": "hello", "instance": panel})
	if got := redrawn(t, page, "hello", w.daemon.send); got != "hello/"+w.machine+"/panel" {
		t.Errorf("drawn again: %q", got)
	}
	if got := redrawn(t, before, "hello", w.daemon.send); got != "" {
		t.Errorf("the connection before is told: %q", got)
	}
	// What the connection before still says of it is not taken.
	before.send(map[string]any{"type": "plugin.view.event", "requestId": "late", "plugin": "hello", "machine": w.machine, "instance": "panel", "event": map[string]any{"action": "x"}})
	if r := before.next("plugin.view.result"); r["requestId"] != "late" || r["error"] == nil {
		t.Errorf("an event of the connection before: %v", r)
	}
	before.send(map[string]any{"type": "plugin.view.close", "plugin": "hello", "machine": w.machine, "instance": "panel"})
	before.notSent("plugin.view.result")
	before.c.CloseNow()
	for h.hub.Pages() != 1 {
		time.Sleep(5 * time.Millisecond)
	}
	h.hub.TimePassesForViews(time.Hour)
	if got := openView(t, w, page, "r3", "panel"); got != panel {
		t.Errorf("once the connection before is gone: %s, not %s", got, panel)
	}
}

// A view asked for by the same instance for another place, id, session or worktree is not the one before: an app started
// again may come to the same instance by chance. The one before is closed.
func TestAViewOfAnotherPlaceIsNotGoneOnWith(t *testing.T) {
	h, _ := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	w.runs(t, w.browser, "2.2")
	page, was := w.browser, ""
	for i, view := range []map[string]any{
		{"slot": "session-panel", "id": "panel", "sessionId": "s1"},
		{"slot": "session-panel", "id": "panel", "sessionId": "s2"},
		{"slot": "session-panel", "id": "other", "sessionId": "s2"},
		{"slot": "worktree-view", "id": "other", "worktree": "/w"},
		{"slot": "worktree-view", "id": "other", "worktree": "/x"},
	} {
		page.send(map[string]any{"type": "plugin.view.render", "requestId": fmt.Sprint("r", i), "plugin": "hello", "machine": w.machine, "instance": "i1", "view": view})
		if i > 0 {
			if c := w.daemon.next("plugin.view.close", "plugin.view.render"); c["type"] != "plugin.view.close" || c["instance"] != was {
				t.Fatalf("%v: %v, not the close of %s", view, c, was)
			}
		}
		r := w.daemon.next("plugin.view.render")
		if r["instance"] == was {
			t.Errorf("%v: goes on with the view before", view)
		}
		was = r["instance"].(string)
		h.away(page, 1)
		page = h.wasmPage(w.cookie, wasmVersion)
	}
	// Its arguments may change: the same view.
	page.send(map[string]any{"type": "plugin.view.render", "requestId": "last", "plugin": "hello", "machine": w.machine, "instance": "i1",
		"view": map[string]any{"slot": "worktree-view", "id": "other", "worktree": "/x", "params": map[string]any{"pr": "7"}}})
	if r := w.daemon.next("plugin.view.render"); r["instance"] != was {
		t.Errorf("with other arguments: %v, not %s", r, was)
	}
}

// The views kept of a browser are 200 at most, the ones left first closed first; none are kept of one whose
// registration is taken back.
func TestTheViewsKeptOfABrowserHaveALimitAndGoWithItsRegistration(t *testing.T) {
	h, _ := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	w.runs(t, w.browser, "2.2")
	first := openView(t, w, w.browser, "r", "first")
	h.away(w.browser, 1)
	page := h.wasmPage(w.cookie, wasmVersion)
	for i := range 200 {
		openView(t, w, page, fmt.Sprint("r", i), fmt.Sprint("v", i))
	}
	h.away(page, 200)
	if got := w.daemon.next("plugin.view.close"); got["instance"] != first {
		t.Errorf("closed: %v, not the first", got)
	}
	device, _, _ := strings.Cut(strings.TrimPrefix(w.cookie, "gasho_device="), ".")
	h.hub.DeviceRevoked(device)
	h.viewsLeft(0)
	w.daemon.next("plugin.view.close")
}

// A gasho-plugin-host of the plugin API 2.2 is told what a hub part may do (its permissions, those of wasm.permissions
// too), to check what it asks of the screen; one of 2.1 is not.
func TestAHubPartIsStartedWithItsPermissionsInAGashoPluginHostOf22(t *testing.T) {
	for api, want := range map[string]string{"2.1": "null", "2.2": `["terminal","session.input","process"]`} {
		h, host, _ := withHubParts(t)
		w := h.wasmRegistered(wasmVersion)
		_, start := hubRunningOf(t, h, host, w.browser, api)
		if got := asJSON(start["permissions"]); got != want {
			t.Errorf("%s: %s, not %s", api, got, want)
		}
	}
}

// 6. A gasho-plugin-host of the plugin API 2.2 is told more of the sessions and the working servers; one of 2.1 what it
// was told before.
func TestAHubPartOf22IsToldMoreOfTheSessionsAndWorkingServers(t *testing.T) {
	for api, more := range map[string]bool{"2.1": false, "2.2": true} {
		t.Run(api, func(t *testing.T) {
			h, host, _ := withHubParts(t)
			w := h.wasmRegistered(wasmVersion)
			c, _ := hubRunningOf(t, h, host, w.browser, api)
			w.daemon.send(map[string]any{"type": "sessions", "sessions": []any{
				map[string]any{"sessionId": "s1", "cwd": "/w", "status": "idle", "rcMode": "off", "prLinks": []any{}, "managed": true, "title": "題",
					"startedAt": 10, "lastActivityAt": 100, "pendingInputs": 2, "model": "Opus 5.6", "previousSessionIds": []any{"s0"},
					"background":      []any{map[string]any{"id": "b1", "kind": "shell", "title": "make"}, map[string]any{"id": "b2", "kind": "shell", "title": "serve"}},
					"awaiting":        map[string]any{"for": "CI", "then": "直す", "at": 50},
					"gitBranch":       "main",
					"bridgeSessionId": "session_x"},
				map[string]any{"sessionId": "s2", "cwd": "/w", "status": "idle", "rcMode": "off", "prLinks": []any{}, "managed": true},
			}})
			w.daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "profiles": []any{"chat"}, "agents": map[string]any{
				"codex": map[string]any{"status": "loginRequired"},
				"claude": map[string]any{"status": "available", "version": "2.1.0", "canLaunch": true, "operations": []any{"model", "effort"},
					"models": []any{map[string]any{"id": "opus", "name": "Opus", "efforts": []any{"low", "high"}, "defaultEffort": "high"},
						map[string]any{"id": "haiku", "name": "Haiku", "efforts": []any{}}}},
			}})
			s1 := `{"cwd":"/w","gitBranch":"main","machine":"` + w.machine + `","managed":true,"sessionId":"s1","status":"idle"}`
			s2 := `{"cwd":"/w","machine":"` + w.machine + `","managed":true,"sessionId":"s2","status":"idle"}`
			machine := `{"id":"` + w.machine + `","name":"ubuntu","online":true,"plugins":{}}`
			if more {
				s1 = `{"awaiting":"CI","background":2,"cwd":"/w","gitBranch":"main","lastActivityAt":100,"machine":"` + w.machine + `","managed":true,` +
					`"model":"Opus 5.6","pendingInputs":2,"previousSessionIds":["s0"],"sessionId":"s1","startedAt":10,"status":"idle","title":"題"}`
				machine = `{"agents":[{"canLaunch":true,"id":"claude","models":[{"defaultEffort":"high","efforts":["low","high"],"id":"opus","name":"Opus"},` +
					`{"efforts":[],"id":"haiku","name":"Haiku"}],"operations":["model","effort"],"status":"available"},` +
					`{"canLaunch":false,"id":"codex","models":[],"operations":[],"status":"loginRequired"}],` +
					`"id":"` + w.machine + `","name":"ubuntu","online":true,"plugins":{},"profiles":["chat"]}`
			}
			for {
				d := c.next("daemons")
				sessions, machines := asJSON(d["sessions"]), asJSON(d["machines"])
				if !strings.Contains(sessions, `"s1"`) || more && !strings.Contains(machines, `"codex"`) {
					continue
				}
				if want := `[` + s1 + `,` + s2 + `]`; sessions != want {
					t.Errorf("sessions:\n%s\nnot\n%s", sessions, want)
				}
				if want := `[` + machine + `]`; machines != want {
					t.Errorf("machines:\n%s\nnot\n%s", machines, want)
				}
				return
			}
		})
	}
}

// What only the times of the last activity change is told a hub part once in a while (10 s; not each time an agent says
// a word, as every one of the part's pages may be drawn again for it), and with the next other change.
func TestTheTimesOfTheLastActivityAloneAreToldAHubPartOnceInAWhile(t *testing.T) {
	for name, hold := range map[string]time.Duration{"with another change": time.Hour, "alone": 600 * time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			h, host, _ := withHubParts(t, func(p *relay.PluginHost) { p.ActivityHold = hold })
			w := h.wasmRegistered(wasmVersion)
			c, _ := hubRunningOf(t, h, host, w.browser, "2.2")
			tell := func(status string, first, second int) {
				w.daemon.send(map[string]any{"type": "sessions", "sessions": []any{
					map[string]any{"sessionId": "s1", "cwd": "/w", "status": status, "rcMode": "off", "prLinks": []any{}, "managed": true, "lastActivityAt": first},
					map[string]any{"sessionId": "s2", "cwd": "/w", "status": "busy", "rcMode": "off", "prLinks": []any{}, "managed": true, "lastActivityAt": second},
				}})
			}
			told := func() string {
				out := []string{}
				for _, s := range c.next("daemons")["sessions"].([]any) {
					out = append(out, fmt.Sprintf("%v %v %v", s.(map[string]any)["sessionId"], s.(map[string]any)["status"], s.(map[string]any)["lastActivityAt"]))
				}
				return strings.Join(out, ", ")
			}
			tell("busy", 200, 100)
			for told() != "s1 busy 200, s2 busy 100" {
			}
			// Their order goes by those times: it changes with them.
			tell("busy", 200, 300)
			if hold < time.Hour {
				if got := told(); got != "s2 busy 300, s1 busy 200" {
					t.Errorf("told: %s", got)
				}
				return
			}
			// Longer than any other change is held.
			time.Sleep(500 * time.Millisecond)
			tell("idle", 200, 400)
			if got := told(); got != "s2 busy 400, s1 idle 200" {
				t.Errorf("told: %s", got)
			}
		})
	}
}

// 7. A hub part's daemons.call may say what it does, for the operations log, and wait for less than the method's time.
func TestAHubPartsCallSaysWhatItDoesAndHowLongItWaits(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, _ := hubRunningOf(t, h, host, w.browser, "2.2")
	w.runs(t, w.browser, "2.2")
	w.daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canTakePluginCaller": true})
	for w.browser.next("machine")["machine"].(map[string]any)["canTakePluginCaller"] != true {
	}
	call := func(rid, method string, more map[string]any) map[string]any {
		t.Helper()
		msg := map[string]any{"type": "daemons.call", "requestId": rid, "plugin": "rewind", "machine": w.machine, "method": method}
		for k, v := range more {
			msg[k] = v
		}
		c.send(msg)
		return w.daemon.next("plugin.request")
	}
	for _, s := range []struct {
		summary any
		want    string
	}{
		{"  #17 のラベルを変える ", "Rewind：#17 のラベルを変える (by hub via rewind)"},
		{strings.Repeat("長", 400), "Rewind：" + strings.Repeat("長", 300) + " (by hub via rewind)"},
		{"", "Rewind：move (by hub via rewind)"},
		{7, "Rewind：move (by hub via rewind)"},
		{nil, "Rewind：move (by hub via rewind)"},
	} {
		r := call("s", "move", map[string]any{"summary": s.summary})
		if r["summary"] != nil || r["write"] != true {
			t.Errorf("plugin.request: %v", r)
		}
		if e := w.browser.next("event")["event"].(map[string]any); e["summary"] != s.want || e["event"] != "Gasho:plugin.call" || e["machine"] != w.machine {
			t.Errorf("the operations log: %v, not %q", e, s.want)
		}
	}
	// A method that only reads is not recorded, whatever it says.
	call("read", "list", map[string]any{"summary": "読む"})
	w.browser.notSent("event")
	// list takes 5 s at most.
	if r := call("t", "list", map[string]any{"timeoutMs": 1200}); r["timeoutMs"] != float64(1200) {
		t.Errorf("timeoutMs 1200: %v", r["timeoutMs"])
	}
	for _, ms := range []any{60_000, nil, 0, -1, 1.5, "1"} {
		if r := call("t", "list", map[string]any{"timeoutMs": ms}); r["timeoutMs"] != float64(5000) {
			t.Errorf("timeoutMs %v: %v", ms, r["timeoutMs"])
		}
	}
	// It fails by then, though the gasho-daemon says nothing (the relay's margin of 3 s added).
	since := time.Now()
	call("late", "move", map[string]any{"timeoutMs": 100})
	for {
		r := c.next("daemons.result")
		if r["requestId"] != "late" {
			continue
		}
		if took := time.Since(since); r["error"] == nil || took > 9*time.Second {
			t.Errorf("not answered: %v after %s", r, took)
		}
		break
	}
}

// 8. A hub part sets its own settings (plugin.setting.set), checked as a screen's are: kept, told to the screens and to
// the part, and recorded with the plugin's id for who did it. Others are refused, with why.
func TestAHubPartSetsItsOwnSettings(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, _ := hubRunningOf(t, h, host, w.browser, "2.2")
	set := func(rid, plugin, key string, value any) map[string]any {
		t.Helper()
		c.send(map[string]any{"type": "plugin.setting.set", "requestId": rid, "plugin": plugin, "key": key, "value": value})
		return c.next("plugin.setting.result", "plugin.settings")
	}
	if s := set("s1", "rewind", "limit", 50); s["type"] != "plugin.settings" || s["plugin"] != "rewind" || asJSON(s["settings"]) != `{"limit":50}` {
		t.Errorf("the part is told: %v", s)
	}
	if r := c.next("plugin.setting.result"); r["requestId"] != "s1" || r["error"] != nil {
		t.Errorf("plugin.setting.result: %v", r)
	}
	if e := w.browser.next("event")["event"].(map[string]any); e["event"] != "Gasho:plugin.setting" || e["summary"] != "Rewind：件数 = 50 (by rewind)" {
		t.Errorf("the operations log: %v", e)
	}
	for asJSON(infoOf(t, w.browser.next("plugins"), "rewind")["values"]) != `{"color":"blue","limit":50}` {
	}

	for _, r := range []struct {
		plugin, key string
		value       any
		says        string
	}{
		{"rewind", "nope", 1, "この設定はありません。"},
		{"rewind", "color", "red", "この設定は、hub の part の設定ではありません。"},
		{"rewind", "limit", "many", "数を入れてください。"},
		{"plain", "limit", 1, "hub の part"},
		{"nobody", "limit", 1, "このプラグインはありません。"},
	} {
		got := set("no", r.plugin, r.key, r.value)
		if e, _ := got["error"].(string); got["type"] != "plugin.setting.result" || got["requestId"] != "no" || !strings.Contains(e, r.says) {
			t.Errorf("%s %s = %v: %v (should say %q)", r.plugin, r.key, r.value, got, r.says)
		}
	}
	w.browser.notSent("event")
	// hub.db cannot keep it: answered with why.
	h.failWritesOf(true, "plugin_settings")
	if r := set("full", "rewind", "limit", 60); r["type"] != "plugin.setting.result" || !isNotSaved(r["error"], "プラグインの設定") {
		t.Errorf("not kept: %v", r)
	}
	if got := asJSON(infoOf(t, h.browserOfSnapshot(w.cookie), "rewind")["values"]); got != `{"color":"blue","limit":50}` {
		t.Errorf("kept: %s", got)
	}
}

// A session whose id changes under a view (/clear) keeps it: the page draws it again by its instance with the new id, on
// the same connection. From then on it is of that session: a page that comes back goes on with it, and what it did on
// GitHub is recorded with the session's new id.
func TestAViewGoesOnAsTheIdOfItsSessionChanges(t *testing.T) {
	h, _ := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	w.runs(t, w.browser, "2.2")
	render := func(page *peer, rid, session string) any {
		t.Helper()
		page.send(map[string]any{"type": "plugin.view.render", "requestId": rid, "plugin": "hello", "machine": w.machine, "instance": "i1",
			"view": map[string]any{"slot": "session-panel", "id": "panel", "sessionId": session}})
		m := w.daemon.next("plugin.view.render", "plugin.view.close")
		if m["type"] != "plugin.view.render" || m["view"].(map[string]any)["sessionId"] != session {
			t.Fatalf("%s: %v", rid, m)
		}
		return m["instance"]
	}
	page := h.wasmPage(w.cookie, wasmVersion)
	was := render(page, "r1", "s1")
	if got := render(page, "r2", "s2"); got != was {
		t.Errorf("after /clear: %v, not %v", got, was)
	}
	page.send(map[string]any{"type": "plugin.view.event", "requestId": "e", "plugin": "hello", "machine": w.machine, "instance": "i1", "event": map[string]any{"action": "x"}})
	w.daemon.send(map[string]any{"type": "plugin.operation", "plugin": "hello", "summary": "x", "requestId": w.daemon.next("plugin.view.event")["requestId"]})
	if e := w.browser.next("event")["event"].(map[string]any); e["sessionId"] != "s2" {
		t.Errorf("the operations log: %v", e)
	}
	h.away(page, 1)
	if got := render(h.wasmPage(w.cookie, wasmVersion), "r3", "s2"); got != was {
		t.Errorf("once back: %v, not %v", got, was)
	}
}

// A hub part's daemons.call that finds the daemon part not running is told why, as the screens tell it: the parts show
// it to the person as it is.
func TestAHubPartIsToldWhyADaemonPartDoesNotRun(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, _ := hubRunningOf(t, h, host, w.browser, "2.2")
	w.daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canTakePluginCaller": true})
	for w.browser.next("machine")["machine"].(map[string]any)["canTakePluginCaller"] != true {
	}
	const (
		old     = "この working server の gasho-daemon は古いため、プラグインを使えません。gasho-daemon を更新してください。"
		wasmOld = "この working server の gasho-daemon は古いため、wasm のプラグインを動かせません。gasho-daemon を更新してください。"
	)
	call := func(what, want string) {
		t.Helper()
		c.send(map[string]any{"type": "daemons.call", "requestId": what, "plugin": "rewind", "machine": w.machine, "method": "list"})
		if got := c.next("daemons.result"); got["requestId"] != what || got["error"] != want {
			t.Errorf("%s: %v, not %q", what, got, want)
		}
	}
	call("no plugin.status", old)
	for i, s := range []struct {
		api, wasmAPI string
		part         map[string]any
		want         string
	}{
		{"1.20", "2.0", nil, old},
		{"1.31", "1.0", nil, wasmOld},
		{"1.31", "2.0", nil, "Rewind は、この working server ではまだ動いていません。"},
		{"1.31", "2.1", map[string]any{"state": "stopped"}, "Rewind は、この working server ではまだ動いていません。"},
		{"1.31", "2.0", map[string]any{"state": "off"}, "Rewind は、この working server では動かしていません。"},
		{"1.31", "2.1", map[string]any{"state": "failed"}, "Rewind は、この working server で動かせませんでした。"},
		{"1.31", "2.0", map[string]any{"state": "failed", "error": "gh がありません。"}, "Rewind は、この working server で動かせませんでした：gh がありません。"},
		{"1.31", "2.1", map[string]any{"state": "failed", "error": strings.Repeat("長", 600)}, "Rewind は、この working server で動かせませんでした：" + strings.Repeat("長", 500)},
	} {
		parts := []any{}
		if s.part != nil {
			s.part["id"] = "rewind"
			parts = append(parts, s.part)
		}
		// wasmApi differs each time, for the screens to be told: what follows is after it.
		w.daemon.send(map[string]any{"type": "plugin.status", "api": s.api, "wasmApi": s.wasmAPI, "plugins": parts})
		for m := w.browser.next("machine")["machine"].(map[string]any); m["wasmApi"] != s.wasmAPI || m["pluginApi"] != s.api; m = w.browser.next("machine")["machine"].(map[string]any) {
		}
		call(fmt.Sprint("status ", i), s.want)
	}
}

// Claude Code's models are not among those its gasho-daemon tells of the agents (AgentInfo.models), but the working
// server's own (MachineInfo.models): a hub part is told those, but the default, with the effort levels of those the
// account's list tells of (MachineInfo.modelCatalog).
func TestAHubPartIsToldTheModelsOfClaudeCode(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, _ := hubRunningOf(t, h, host, w.browser, "2.2")
	names := []any{map[string]any{"id": "default", "name": "Default (recommended)"}, map[string]any{"id": "sonnet", "name": "Sonnet 5.6"},
		map[string]any{"id": "opus", "name": "Opus 5.6"}, map[string]any{"id": "haiku", "name": "Haiku 5.5"}}
	catalog := []any{map[string]any{"value": "default", "displayName": "Default (recommended)", "effortLevels": []any{"low"}},
		map[string]any{"value": "opus", "displayName": "Opus", "effortLevels": []any{"low", "high"}}, map[string]any{"value": "haiku", "displayName": "Haiku"}}
	claude := func(more map[string]any) map[string]any {
		a := map[string]any{"status": "available", "canLaunch": true, "operations": []any{"model"}}
		for k, v := range more {
			a[k] = v
		}
		return map[string]any{"claude": a, "codex": map[string]any{"status": "available"}}
	}
	for _, s := range []struct {
		what         string
		capabilities map[string]any
		want         string
	}{
		{"its own list", map[string]any{"models": names, "modelCatalog": catalog, "agents": claude(nil)},
			`[{"efforts":[],"id":"sonnet","name":"Sonnet 5.6"},{"efforts":["low","high"],"id":"opus","name":"Opus 5.6"},{"efforts":[],"id":"haiku","name":"Haiku 5.5"}]`},
		{"no catalog", map[string]any{"models": names[:2], "agents": claude(nil)}, `[{"efforts":[],"id":"sonnet","name":"Sonnet 5.6"}]`},
		{"told of the agent", map[string]any{"models": names, "agents": claude(map[string]any{"models": []any{map[string]any{"id": "x", "name": "X", "efforts": []any{}}}})},
			`[{"efforts":[],"id":"x","name":"X"}]`},
		{"none known", map[string]any{"agents": claude(nil)}, `[]`},
	} {
		s.capabilities["type"], s.capabilities["canLaunch"] = "capabilities", true
		w.daemon.send(s.capabilities)
		var agents []any
		for len(agents) == 0 {
			agents, _ = c.next("daemons")["machines"].([]any)[0].(map[string]any)["agents"].([]any)
		}
		if got := asJSON(agents[0].(map[string]any)["models"]); got != s.want {
			t.Errorf("%s: %s, not %s", s.what, got, s.want)
		}
		// They are of Claude Code alone.
		if got := asJSON(agents[1].(map[string]any)["models"]); got != `[]` {
			t.Errorf("%s: codex: %s", s.what, got)
		}
	}
}

// A gasho-daemon is told the name its working server has in Gasho (machine.name), for its plugins: as it connects, before
// what it is to run, and as the person changes it. The others are not told of another's.
func TestAGashoDaemonIsToldTheNameOfItsWorkingServer(t *testing.T) {
	h, _ := withWasmPlugins(t)
	machine, daemon, browser, _ := h.registered(wasmVersion)
	other := h.wasmRegistered(wasmVersion)
	connect := func(id, token string) *peer {
		d, _ := h.dial("/ws/daemon", nil)
		d.send(map[string]any{"type": "hello", "machineId": id, "token": token, "daemonVersion": wasmVersion})
		return d
	}
	_, _, paired := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "gpu"}, nil)
	id, token := paired["deviceId"].(string), paired["token"].(string)
	d := connect(id, token)
	if m := d.next("machine.name", "plugins"); m["type"] != "machine.name" || m["name"] != "gpu" {
		t.Fatalf("as it connects: %v", m)
	}
	h.hub.DeviceRenamed(id, "学習用")
	if m := d.next("machine.name"); m["name"] != "学習用" {
		t.Errorf("renamed: %v", m)
	}
	for browser.next("machine")["machine"].(map[string]any)["name"] != "学習用" {
	}
	// Each hears of its own alone: the next name each is told is its own.
	h.hub.DeviceRenamed(machine, "a")
	h.hub.DeviceRenamed(other.machine, "b")
	for want, p := range map[string]*peer{"a": daemon, "b": other.daemon} {
		for {
			m := p.next("machine.name")
			if m["name"] == want {
				break
			}
			if m["name"] != "ubuntu" {
				t.Fatalf("%s is told %v", want, m)
			}
		}
	}
}

// 11 (4rtofl/Gasho.Hub#403). A view of a part of the plugin API 2.2 whose page has been away for 10 s is drawn once as
// one the person does not see (app.visible false), so that what it reads again and again it stops reading, and its tree
// goes to no one. The page that comes back draws it as it is seen.
func TestTheViewsOfAPageAwayAreToldTheyAreNotSeen(t *testing.T) {
	type step struct {
		what, plugin, daemon, host string // the plugin API 2 of the plugin, of gasho-daemon and of gasho-plugin-host
		app                        map[string]any
		// before is what comes to pass before the 10 s are over; told, whether the parts are told.
		before func(h *hubT, w *wasmPeers)
		told   bool
	}
	app := map[string]any{"kind": "web", "revision": 2, "narrow": true, "settings": map[string]any{}, "utcOffset": 540}
	hidden := map[string]any{"kind": "web", "revision": 2, "narrow": true, "settings": map[string]any{}, "utcOffset": 540, "visible": false}
	for _, s := range []step{
		{what: "2.2", plugin: "2.2", daemon: "2.2", host: "2.2", app: app, told: true},
		{what: "a plugin of 2.1", plugin: "2.1", daemon: "2.2", host: "2.2", app: app},
		{what: "hidden already", plugin: "2.2", daemon: "2.2", host: "2.2", app: hidden},
		{what: "a part that ran anew has no such view", plugin: "2.2", daemon: "2.2", host: "2.2", app: app, before: func(h *hubT, w *wasmPeers) {
			other := h.otherDevice()
			for _, state := range []string{"stopped", "running"} {
				w.daemon.send(map[string]any{"type": "plugin.status", "api": "1.31", "wasmApi": "2.2", "plugins": []any{
					map[string]any{"id": "rewind", "state": state, "sha256": shaOf(rewindDaemon)}}})
				for infoOf(h.t, other.next("plugins"), "rewind")["daemon"].(map[string]any)[w.machine].(map[string]any)["state"] != state {
				}
			}
		}},
	} {
		t.Run(s.what, func(t *testing.T) {
			h, host, _ := withHubPartsOf(t, s.plugin)
			w := h.wasmRegistered(wasmVersion)
			c, _ := hubRunningOf(t, h, host, w.browser, s.host)
			w.runs(t, w.browser, s.daemon)
			context := func(app map[string]any) string {
				return asJSON(map[string]any{"slot": "page", "id": "main", "params": map[string]any{"n": "1"}, "app": app})
			}
			// render draws both views, of the daemon part and of the hub part: their instances.
			render := func(page *peer) (string, string) {
				t.Helper()
				msg := map[string]any{"type": "plugin.view.render", "requestId": "h", "plugin": "rewind", "instance": "i1",
					"view": map[string]any{"slot": "page", "id": "main", "params": map[string]any{"n": "1"}, "app": s.app}}
				page.send(msg)
				ofHub := c.next("plugin.view.render")
				msg["machine"] = w.machine
				page.send(msg)
				ofDaemon := w.daemon.next("plugin.view.render")
				for _, r := range []map[string]any{ofHub, ofDaemon} {
					if asJSON(r["view"]) != context(s.app) {
						t.Errorf("drawn: %v", r["view"])
					}
				}
				return ofDaemon["instance"].(string), ofHub["instance"].(string)
			}
			ofDaemon, ofHub := render(w.browser)
			h.away(w.browser, 2)
			if s.before != nil {
				s.before(h, &w)
			}
			// Not before 10 s; then once.
			h.hub.TimePassesForViews(9 * time.Second)
			if s.told {
				page := h.wasmPage(w.cookie, wasmVersion)
				if d, hub := render(page); d != ofDaemon || hub != ofHub {
					t.Errorf("back within 10 s: %s %s, not %s %s", d, hub, ofDaemon, ofHub)
				}
				h.away(page, 2)
			}
			h.hub.TimePassesForViews(10 * time.Second)
			h.hub.TimePassesForViews(20 * time.Second)
			if s.told {
				page := h.wasmPage(w.cookie, wasmVersion)
				told := w.daemon.next("plugin.view.render", "plugin.view.close")
				if told["type"] != "plugin.view.render" || told["instance"] != ofDaemon || asJSON(told["view"]) != context(hidden) {
					t.Errorf("the daemon part is told: %v", told)
				}
				w.daemon.send(map[string]any{"type": "plugin.view.tree", "requestId": told["requestId"], "tree": map[string]any{"nodes": []any{}, "fill": false}})
				told = c.next("plugin.view.render", "plugin.view.close")
				if told["type"] != "plugin.view.render" || told["instance"] != ofHub || asJSON(told["view"]) != context(hidden) {
					t.Errorf("the hub part is told: %v", told)
				}
				c.send(map[string]any{"type": "plugin.view.tree", "requestId": told["requestId"], "tree": map[string]any{"nodes": []any{}, "fill": false}})
				page.notSent("plugin.view.tree")
				if d, hub := render(page); d != ofDaemon || hub != ofHub {
					t.Errorf("back: %s %s, not %s %s", d, hub, ofDaemon, ofHub)
				}
				h.away(page, 2)
				// Away again, told again.
				h.hub.TimePassesForViews(10 * time.Second)
				w.daemon.next("plugin.view.render")
				c.next("plugin.view.render")
			}
			// Nothing else but their close.
			h.hub.TimePassesForViews(5 * time.Minute)
			if m := w.daemon.next("plugin.view.render", "plugin.view.close"); m["type"] != "plugin.view.close" || m["instance"] != ofDaemon {
				t.Errorf("the daemon part: %v", m)
			}
			if s.before != nil {
				return
			}
			if m := c.next("plugin.view.render", "plugin.view.close"); m["type"] != "plugin.view.close" || m["instance"] != ofHub {
				t.Errorf("the hub part: %v", m)
			}
		})
	}
}

// 12 (4rtofl/Gasho.Hub#403). A plugin whose api is of the plugin API 2 runs on the working servers whose gasho-daemon runs
// that one (wasmApi), whatever it runs of 1.x: a screen and a hub part call it there, and are told why elsewhere.
func TestAPluginOfPluginAPI2IsCalledWhereItsPluginAPI2Runs(t *testing.T) {
	h, host, registry := withHubPartsOf(t, "2.2")
	manifest := `{"id":"rewind","name":"Rewind","version":"1.3.0","api":"2.2","methods":{"list":{"kind":"read"}},` +
		`"wasm":{"api":"2.2","hub":"hub.wasm","daemon":"daemon.wasm"}}`
	if err := os.WriteFile(filepath.Join(registry.Dir, "rewind", "gasho-plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	registry.Scan()
	w := h.wasmRegistered(wasmVersion)
	c, _ := hubRunningOf(t, h, host, w.browser, "2.2")
	w.daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canTakePluginCaller": true})
	for w.browser.next("machine")["machine"].(map[string]any)["canTakePluginCaller"] != true {
	}
	const wasmOld = "この working server の gasho-daemon は古いため、wasm のプラグインを動かせません。gasho-daemon を更新してください。"
	for _, s := range []struct{ wasmAPI, state string }{{"2.1", "old"}, {"2.2", "running"}} {
		w.daemon.send(map[string]any{"type": "plugin.status", "api": "1.31", "wasmApi": s.wasmAPI, "plugins": []any{
			map[string]any{"id": "rewind", "state": "running", "sha256": shaOf(rewindDaemon)}}})
		for infoOf(t, w.browser.next("plugins"), "rewind")["daemon"].(map[string]any)[w.machine].(map[string]any)["state"] != s.state {
		}
		w.browser.send(map[string]any{"type": "plugin.request", "requestId": "b", "plugin": "rewind", "machine": w.machine, "method": "list"})
		c.send(map[string]any{"type": "daemons.call", "requestId": "h", "plugin": "rewind", "machine": w.machine, "method": "list"})
		if s.state == "old" {
			if got := w.browser.next("plugin.response"); got["error"] != wasmOld {
				t.Errorf("%s: a screen is told %v", s.wasmAPI, got)
			}
			if got := c.next("daemons.result"); got["error"] != wasmOld {
				t.Errorf("%s: a hub part is told %v", s.wasmAPI, got)
			}
			continue
		}
		for range 2 {
			if got := w.daemon.next("plugin.request"); got["plugin"] != "rewind" || got["method"] != "list" {
				t.Errorf("%s: asked %v", s.wasmAPI, got)
			}
		}
	}
}

// 13 (4rtofl/Gasho.Hub#403). What a person did in a view may have been done when the working server or gasho-plugin-host
// that was asked is gone before it answered: the screen is told that how it went is not known. A tree asked for is
// answered as before.
func TestAnEventUnderWayWhenItsPartIsGoneIsAnsweredThatItsResultIsNotKnown(t *testing.T) {
	for name, s := range map[string]struct {
		hub          bool
		gone         func(t *testing.T, w wasmPeers, c *hostConn)
		result, tree string
	}{
		"the working server is gone": {
			gone:   func(_ *testing.T, w wasmPeers, _ *hostConn) { w.daemon.c.CloseNow() },
			result: "working server との接続が切れたので、結果が分かりません。",
			tree:   "working server との接続が切れました。",
		},
		"gasho-plugin-host ended": {
			hub:    true,
			gone:   func(_ *testing.T, _ wasmPeers, c *hostConn) { c.crash() },
			result: "プラグインが止まったので、結果が分かりません。",
			tree:   "Gasho サーバーの gasho-plugin-host が止まりました。起動し直しています。",
		},
		"gasho-plugin-host was stopped": {
			hub:    true,
			gone:   func(t *testing.T, w wasmPeers, _ *hostConn) { enable(t, w.browser, "rewind", false) },
			result: "プラグインが止まったので、結果が分かりません。",
			tree:   "gasho-plugin-host を止めました。",
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, host, _ := withHubParts(t)
			w := h.wasmRegistered(wasmVersion)
			c, _ := hubRunning(t, h, host, w.browser)
			w.runs(t, w.browser, "2.2")
			// Another page of the browser asks, so that what the one that stops the plugin is told is not mixed in.
			page := h.wasmPage(w.cookie, wasmVersion)
			ask := func(msg map[string]any) {
				msg["plugin"], msg["instance"] = "rewind", "v"
				if !s.hub {
					msg["machine"] = w.machine
				}
				page.send(msg)
			}
			asked := w.daemon.next
			if s.hub {
				hubPage(t, c, page, "v")
				asked = c.next
			} else {
				openViewOf(t, w, page, "rewind", "r", "v")
			}
			ask(map[string]any{"type": "plugin.view.event", "requestId": "e", "event": map[string]any{"type": "click"}})
			asked("plugin.view.event")
			ask(map[string]any{"type": "plugin.view.render", "requestId": "t", "view": map[string]any{"slot": "page", "id": "main"}})
			asked("plugin.view.render")
			s.gone(t, w, c)
			if got := page.next("plugin.view.result"); got["requestId"] != "e" || got["error"] != s.result {
				t.Errorf("the event: %v", got)
			}
			if got := page.next("plugin.view.tree"); got["requestId"] != "t" || got["error"] != s.tree {
				t.Errorf("the tree: %v", got)
			}
			if s.hub {
				return
			}
			// Not sent at all, it was surely not done.
			ask(map[string]any{"type": "plugin.view.event", "requestId": "late", "event": map[string]any{"type": "click"}})
			if got := page.next("plugin.view.result"); got["requestId"] != "late" || got["error"] != "この working server はオフラインです。" {
				t.Errorf("an event once it is gone: %v", got)
			}
		})
	}
}

// 14 (4rtofl/Gasho.Hub#403). A screen told to draw a view again hears whether the part has it no more (anew: the part
// started again, another version of it took its place, or what runs it connected again), and must be told anew what the
// view shows; not when the part itself asked.
func TestAScreenIsToldWhenThePartHasItsViewNoMore(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, start := hubRunning(t, h, host, w.browser)
	w.runs(t, w.browser, "2.2")
	page := w.browser
	said := func(what string, machine any, instance string, anew any) {
		t.Helper()
		got := page.next("plugin.view.invalidate")
		if got["plugin"] != "rewind" || got["machine"] != machine || got["instance"] != instance || got["anew"] != anew {
			t.Errorf("%s: %v (anew should be %v)", what, got, anew)
		}
	}

	ofDaemon := openViewOf(t, w, page, "rewind", "r1", "panel")
	daemonSays := func(state, sha256 string) {
		w.daemon.send(map[string]any{"type": "plugin.status", "api": "1.31", "wasmApi": "2.2", "plugins": []any{
			map[string]any{"id": "rewind", "state": state, "sha256": sha256}}})
	}
	w.daemon.send(map[string]any{"type": "plugin.view.invalidate", "plugin": "rewind", "instance": ofDaemon, "anew": true})
	said("the daemon part asked", w.machine, "panel", nil)
	daemonSays("running", shaOf("another version"))
	said("another version of the daemon part", w.machine, "panel", true)
	openViewOf(t, w, page, "rewind", "r2", "panel")
	daemonSays("failed", shaOf("another version"))
	daemonSays("running", shaOf("another version"))
	said("the daemon part started again", w.machine, "panel", true)
	openViewOf(t, w, page, "rewind", "r3", "panel")
	w.daemon.c.CloseNow()
	w.daemon, _ = h.dial("/ws/daemon", nil)
	w.daemon.send(map[string]any{"type": "hello", "machineId": w.machine, "token": w.token, "daemonVersion": wasmVersion})
	said("gasho-daemon connected again", w.machine, "panel", true)
	page.send(map[string]any{"type": "plugin.view.close", "plugin": "rewind", "machine": w.machine, "instance": "panel"})

	ofHub := hubPage(t, c, page, "page")
	c.send(map[string]any{"type": "plugin.view.invalidate", "plugin": "rewind", "instance": ofHub})
	said("the hub part asked", nil, "page", nil)
	c.send(map[string]any{"type": "plugin.status", "plugins": []any{
		map[string]any{"id": "rewind", "state": "running", "sha256": shaOf("another version")}}})
	said("another version of the hub part", nil, "page", true)
	c.send(map[string]any{"type": "plugin.status", "plugins": []any{
		map[string]any{"id": "rewind", "state": "running", "sha256": start["sha256"]}}})
	said("the version before in its place", nil, "page", true)
	c.crash()
	host.started()
	said("gasho-plugin-host started again", nil, "page", true)
}

// askable is a page and a part of rewind (machine nil: its hub part) that it asks.
type askable struct {
	t        *testing.T
	page     *peer
	instance string
	machine  any
	say      func(any)
	next     func(...string) map[string]any
	asks     int
}

func (a *askable) ask(typ string, more map[string]any) string {
	a.asks++
	msg := map[string]any{"type": typ, "requestId": fmt.Sprint("ask-", a.asks), "plugin": "rewind"}
	if a.machine != nil {
		msg["machine"] = a.machine
	}
	maps.Copy(msg, more)
	a.page.send(msg)
	return msg["requestId"].(string)
}

func (a *askable) render() string {
	return a.ask("plugin.view.render", map[string]any{"instance": a.instance, "view": map[string]any{"slot": "page", "id": "main"}})
}

func (a *askable) contributions() string {
	return a.ask("plugin.view.contributions", map[string]any{"place": "worktree-tabs", "worktree": "/w"})
}

// refused reads the answer to the ask rid, which is to be an error.
func (a *askable) refused(what, rid string) {
	a.t.Helper()
	if got := a.page.next("plugin.view.tree"); got["requestId"] != rid || got["error"] == nil {
		a.t.Errorf("%s: %v (should be refused)", what, got)
	}
}

// refreshed is how often the page was told to ask again for what the part shows (plugin.view.refresh), up to the tree
// of a view it asks for now, which the part answers after all it said before: with e when it fails.
func (a *askable) refreshed(e any) int {
	a.t.Helper()
	rid := a.render()
	tree := map[string]any{"type": "plugin.view.tree", "requestId": a.next("plugin.view.render")["requestId"]}
	if e != nil {
		tree["error"] = e
	} else {
		tree["tree"] = map[string]any{"nodes": []any{}}
	}
	a.say(tree)
	for n := 0; ; n++ {
		m := a.page.next("plugin.view.tree", "plugin.view.refresh")
		if m["type"] == "plugin.view.tree" {
			if m["requestId"] != rid || m["error"] != e {
				a.t.Errorf("plugin.view.tree: %v", m)
			}
			return n
		}
		if m["plugin"] != "rewind" || m["machine"] != a.machine {
			a.t.Errorf("plugin.view.refresh: %v", m)
		}
	}
}

func (a *askable) wants(what string, n int) {
	a.t.Helper()
	if got := a.refreshed(nil); got != n {
		a.t.Errorf("%s: told to ask again %d times, not %d", what, got, n)
	}
}

// 15 (4rtofl/Gasho.Hub#403). A screen may miss that a part runs again (it takes in all it was told at once, and the part
// stands as it did before): one whose view or contributions were refused, as the part did not run, is told to ask again
// once it runs. The gasho-hub started again hears from the screen before it hears from gasho-daemon what runs there.
func TestAScreenRefusedAsADaemonPartDidNotRunIsToldOnceItRuns(t *testing.T) {
	h, _, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	says := func(m any) { w.daemon.send(m) }
	next := func(types ...string) map[string]any { return w.daemon.next(types...) }
	stands := func(state string) {
		w.daemon.send(map[string]any{"type": "plugin.status", "api": "1.31", "wasmApi": "2.2", "plugins": []any{
			map[string]any{"id": "rewind", "state": state, "sha256": shaOf(rewindDaemon)}}})
	}
	connects := func() {
		w.daemon, _ = h.dial("/ws/daemon", nil)
		w.daemon.send(map[string]any{"type": "hello", "machineId": w.machine, "token": w.token, "daemonVersion": wasmVersion})
		w.daemon.next("plugins")
	}
	var page *askable
	// comes is stands, once the page heard so: before it is told to ask again.
	comes := func(state string) {
		t.Helper()
		stands(state)
		for {
			m := page.page.next("plugins", "plugin.view.refresh")
			if m["type"] == "plugin.view.refresh" {
				t.Fatalf("told to ask again before the part is said to be %s", state)
			}
			if d, ok := infoOf(t, m, "rewind")["daemon"].(map[string]any)[w.machine].(map[string]any); ok && d["state"] == state {
				return
			}
		}
	}
	page = &askable{t: t, page: w.browser, instance: "a", machine: w.machine, say: says, next: next}
	other := &askable{t: t, page: h.wasmPage(w.cookie, wasmVersion), instance: "b", machine: w.machine, say: says, next: next}

	for _, what := range []string{"a view", "contributions", "both"} {
		// Connected, and what it runs not said yet.
		if what != "contributions" {
			page.refused(what, page.render())
		}
		if what != "a view" {
			page.refused(what, page.contributions())
		}
		comes("stopped")
		page.wants(what+", the part stopped", 0)
		comes("running")
		page.wants(what+", it runs", 1)
		stands("running")
		page.wants(what+", said again", 0)
		other.wants(what+", a screen not refused", 0)

		w.daemon.c.CloseNow()
		for page.page.next("machine")["machine"].(map[string]any)["connected"] == true {
		}
		connects()
	}

	// One under way as gasho-daemon goes.
	comes("running")
	page.wants("nothing refused", 0)
	rid := page.contributions()
	w.daemon.next("plugin.view.contributions")
	w.daemon.c.CloseNow()
	page.refused("under way", rid)
	connects()
	comes("running")
	page.wants("one under way", 1)
	other.wants("a screen with none under way", 0)

	// One that failed to be drawn is told again, as gasho-daemon is another.
	for _, what := range []string{"it is to fail", "it failed"} {
		w.daemon.c.CloseNow()
		for page.page.next("machine")["machine"].(map[string]any)["connected"] == true {
		}
		page.refused(what, page.contributions())
		connects()
		comes("running")
		if got := page.refreshed("no answer of GitHub"); got != 1 {
			t.Errorf("%s: told to ask again %d times, not 1", what, got)
		}
	}

	// Forgotten with its connection.
	w.daemon.c.CloseNow()
	for page.page.next("machine")["machine"].(map[string]any)["connected"] == true {
	}
	page.refused("offline", page.contributions())
	page.page.c.CloseNow()
	page.page = h.wasmPage(w.cookie, wasmVersion)
	connects()
	comes("running")
	page.wants("another connection of the browser", 0)
}

func TestAScreenRefusedAsAHubPartDidNotRunIsToldOnceItRuns(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c := host.started()
	c.next("daemons")
	start := c.next("plugin.start")
	says := func(m any) { c.send(m) }
	next := func(types ...string) map[string]any { return c.next(types...) }
	page := &askable{t: t, page: w.browser, instance: "a", say: says, next: next}
	other := &askable{t: t, page: h.wasmPage(w.cookie, wasmVersion), instance: "b", say: says, next: next}

	page.refused("a view", page.render())
	page.refused("contributions", page.contributions())
	c.running(start)
	for hubOf(page.page.next("plugins"), "rewind")["state"] != "running" {
	}
	page.wants("it runs", 1)
	c.running(start)
	page.wants("said again", 0)
	other.wants("a screen not refused", 0)

	rid := page.contributions()
	c.next("plugin.view.contributions")
	c.crash()
	page.refused("under way", rid)
	c = host.started()
	start = c.next("plugin.start")
	c.running(start)
	for hubOf(page.page.next("plugins"), "rewind")["state"] != "running" {
	}
	page.wants("one under way", 1)
	other.wants("a screen with none under way", 0)

	// A view whose render ends the part, while something else of the screen is refused: it is not told over and over,
	// which would end the part for good (4rtofl/Gasho.Hub#390).
	ends := func(what string, want int) {
		t.Helper()
		c.send(map[string]any{"type": "plugin.status", "plugins": []any{map[string]any{"id": "rewind", "state": "failed", "sha256": start["sha256"]}}})
		for hubOf(page.page.next("plugins"), "rewind")["state"] != "failed" {
		}
		page.refused(what, page.contributions())
		c.running(start)
		for hubOf(page.page.next("plugins"), "rewind")["state"] != "running" {
		}
		if got := page.refreshed("trap"); got != want {
			t.Errorf("%s: told to ask again %d times, not %d", what, got, want)
		}
	}
	ends("its render is to end it", 1)
	ends("its render ended it", 0)
	ends("and again", 0)
	page.wants("nothing more", 0)
	ends("drawn since", 1)
}
