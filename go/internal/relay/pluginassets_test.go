// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// recorded is the next entry of the operations log that page is told.
func recorded(page *peer) string {
	e := page.next("event")["event"].(map[string]any)
	return fmt.Sprintf("%v %v %v %v", e["event"], e["machine"], e["sessionId"], e["summary"])
}

// 1. What a daemon part did on GitHub (plugin.operation, plugin API 2.2) is one line in the operations log, which names
// the browser whose request it came of: of an event of a view, of a contribution, and of a call, also once they were
// answered or their page is gone. Of one the relay does not know, it names no browser.
func TestWhatAPluginDidOnGitHubIsRecordedWithTheBrowserThatAskedForIt(t *testing.T) {
	h, _ := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	w.runs(t, w.browser, "2.2")
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPad"}, nil)
	cookie := strings.Split(headers.Get("Set-Cookie"), ";")[0]
	device, _, _ := auth.ParseDeviceCookie(cookie)
	a := h.wasmPage(cookie, wasmVersion)
	did := func(plugin string, summary, rid any) {
		msg := map[string]any{"type": "plugin.operation", "plugin": plugin, "summary": summary}
		if rid != nil {
			msg["requestId"] = rid
		}
		w.daemon.send(msg)
	}
	check := func(what, session, want string) {
		t.Helper()
		if got := recorded(w.browser); got != "Gasho:plugin.call "+w.machine+" "+session+" "+want {
			t.Errorf("%s: %s", what, got)
		}
	}

	a.send(map[string]any{"type": "plugin.view.render", "requestId": "v", "plugin": "hello", "machine": w.machine, "instance": "i1",
		"view": map[string]any{"slot": "session-panel", "id": "panel", "sessionId": "s1"}})
	w.daemon.next("plugin.view.render")
	a.send(map[string]any{"type": "plugin.view.event", "requestId": "e1", "plugin": "hello", "machine": w.machine, "instance": "i1", "event": map[string]any{"action": "x"}})
	event := w.daemon.next("plugin.view.event")["requestId"]
	did("hello", "gh issue edit 17 --add-label bug", event)
	check("an event of a view", "s1", "Hello：gh issue edit 17 --add-label bug (by "+device+" via hello)")
	w.daemon.send(map[string]any{"type": "plugin.view.result", "requestId": event})
	a.next("plugin.view.result")
	did("hello", " 2 つめ\n  の行 ", event)
	check("once answered, of two lines", "s1", "Hello：2 つめ の行 (by "+device+" via hello)")

	a.send(map[string]any{"type": "plugin.view.event", "requestId": "e2", "plugin": "hello", "machine": w.machine, "place": "session-menu", "sessionId": "s2", "event": map[string]any{"action": "x"}})
	place := w.daemon.next("plugin.view.event")["requestId"]
	did("hello", strings.Repeat("長", 400), place)
	check("an event of a contribution, too long", "s2", "Hello："+strings.Repeat("長", 300)+" (by "+device+" via hello)")

	a.send(map[string]any{"type": "plugin.request", "requestId": "c", "plugin": "hello", "machine": w.machine, "method": "meaning"})
	call := w.daemon.next("plugin.request")["requestId"]
	h.away(a, 1)
	did("hello", "閉じる", call)
	check("a call, once its page is gone", "", "Hello：閉じる (by "+device+" via hello)")

	// Of no request the relay knows, nor of one of another plugin's.
	for _, rid := range []any{nil, "nobody", 7} {
		did("hello", "x", rid)
		check(fmt.Sprint("requestId ", rid), "", "Hello：x (via hello)")
	}
	did("other", "x", event)
	check("another plugin's request", "", "Other：x (via other)")
	// What says nothing is not recorded.
	did("hello", " ", event)
	did("hello", 1, event)
	did("nobody", "x", event)
	did("hello", "last", nil)
	check("the last", "", "Hello：last (via hello)")
}

// A call a hub part made (daemons.call) is recorded as the hub's.
func TestWhatAPluginDidOnGitHubForItsHubPartIsRecordedAsTheHubs(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, _ := hubRunningOf(t, h, host, w.browser, "2.2")
	w.runs(t, w.browser, "2.2")
	w.daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canTakePluginCaller": true})
	for w.browser.next("machine")["machine"].(map[string]any)["canTakePluginCaller"] != true {
	}
	c.send(map[string]any{"type": "daemons.call", "requestId": "d", "plugin": "rewind", "machine": w.machine, "method": "list"})
	w.daemon.send(map[string]any{"type": "plugin.operation", "plugin": "rewind", "summary": "x", "requestId": w.daemon.next("plugin.request")["requestId"]})
	if got := recorded(w.browser); got != "Gasho:plugin.call "+w.machine+"  Rewind：x (by hub via rewind)" {
		t.Error(got)
	}
}

// A part of an image a plugin shows is asked of its gasho-daemon (plugin.asset.get) as media's is, and answered with what
// it gave.
func TestAPartOfAPluginsImageIsReadFromItsWorkingServer(t *testing.T) {
	h, _ := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	w.runs(t, w.browser, "2.2")
	name := strings.Repeat("0a", 32)
	got := make(chan relay.MediaAnswer, 1)
	read := func() any {
		go func() { got <- h.hub.PluginAsset(w.machine, "hello", name, 2, 3) }()
		ask := w.daemon.next("plugin.asset.get")
		if ask["plugin"] != "hello" || ask["name"] != name || ask["offset"] != 2.0 || ask["length"] != 3.0 {
			t.Fatalf("asked: %v", ask)
		}
		return ask["requestId"]
	}
	rid := read()
	part := map[string]any{"mime": "image/png", "size": 10, "mtime": 7, "offset": 2, "data": "AQID"}
	// The answer to a media.get is not taken for it.
	w.daemon.send(map[string]any{"type": "media", "requestId": rid, "error": "x"})
	w.daemon.send(map[string]any{"type": "plugin.asset", "requestId": rid, "media": part})
	if p := <-got; p.Failed() || p.Mime != "image/png" || p.Size != 10 || string(p.Bytes) != "\x01\x02\x03" {
		t.Errorf("part: %+v", p)
	}
	w.daemon.send(map[string]any{"type": "plugin.asset", "requestId": read(), "error": "ありません。", "notFound": true})
	if p := <-got; p.Status != 404 || p.Error != "ありません。" {
		t.Errorf("none: %+v", p)
	}
	read()
	w.daemon.c.CloseNow()
	if p := <-got; p.Status != 503 {
		t.Errorf("gone: %+v", p)
	}
}

// 4. Of a gasho-daemon of the plugin API 2.1, a working server not connected, a plugin not enabled or none, nothing is
// asked: it is an error at once.
func TestAPluginsImageIsNotAskedOfAnOldGashoDaemonNorForAPluginNotEnabled(t *testing.T) {
	h, _ := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	name := strings.Repeat("0a", 32)
	fails := func(what, machine, plugin, name string, status int, says string) {
		t.Helper()
		if p := h.hub.PluginAsset(machine, plugin, name, 0, 1); p.Status != status || !strings.Contains(p.Error, says) {
			t.Errorf("%s: %+v", what, p)
		}
	}
	fails("before plugin.status", w.machine, "hello", name, 503, "gasho-daemon を更新してください")
	w.runs(t, w.browser, "2.1")
	fails("2.1", w.machine, "hello", name, 503, "gasho-daemon を更新してください")
	w.runs(t, w.browser, "2.2")
	fails("no working server", "nobody", "hello", name, 503, "オフライン")
	fails("no plugin", w.machine, "nobody", name, 404, "このプラグインはありません。")
	for _, wrong := range []string{"", "../secret", strings.Repeat("0A", 32), name[1:], name + "0"} {
		fails("the name "+wrong, w.machine, "hello", wrong, 404, "")
	}
	w.browser.send(map[string]any{"type": "plugin.enable", "requestId": "off", "plugin": "hello", "enabled": false})
	w.browser.next("plugin.result")
	fails("not enabled", w.machine, "hello", name, 403, "無効")
	// None of them was asked: the first that is, is one that may be.
	w.browser.send(map[string]any{"type": "plugin.enable", "requestId": "on", "plugin": "hello", "enabled": true})
	w.browser.next("plugin.result")
	read := make(chan relay.MediaAnswer, 1)
	go func() { read <- h.hub.PluginAsset(w.machine, "hello", name, 5, 6) }()
	if ask := w.daemon.next("plugin.asset.get"); ask["offset"] != 5.0 || ask["length"] != 6.0 {
		t.Errorf("asked: %v", ask)
	}
	w.daemon.c.CloseNow()
	<-read
	fails("away", w.machine, "hello", name, 503, "オフライン")
}
