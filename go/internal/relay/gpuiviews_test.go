// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// The views of plugins of plugin API 2 on Gasho.GPUI's screens (4rtofl/Gasho.Hub#341): gasho-hub does not tell the
// screens of Gasho.GPUI from the pages of gasho-web, and carries the views of both alike.

// gpuiPage is a screen of Gasho.GPUI: it says no version of gasho-web.
func (h *hubT) gpuiPage(cookie string) *peer {
	h.t.Helper()
	p, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		h.t.Fatal(err)
	}
	p.next("snapshot")
	p.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}})
	return p
}

// refusedView has p ask for the tree of hello's view and checks it is refused with what says.
func refusedView(t *testing.T, w wasmPeers, p *peer, rid, says string) {
	t.Helper()
	p.send(map[string]any{"type": "plugin.view.render", "requestId": rid, "plugin": "hello", "machine": w.machine, "instance": "i1",
		"view": map[string]any{"slot": "answer-selection", "id": "meaning"}})
	r := p.next("plugin.view.tree")
	e, _ := r["error"].(string)
	if r["requestId"] != rid || r["tree"] != nil || !strings.Contains(e, says) {
		t.Errorf("%s: %v (should say %q)", rid, r, says)
	}
}

// A screen of Gasho.GPUI asks for the tree of a view and has it from the daemon part, sends it an event and has its
// result, and is told to draw the view again when the daemon part asks it, as a page of gasho-web does (conditions 1, 2
// and 3 of 4rtofl/Gasho.Hub#341).
func TestAScreenOfGashoGPUIHasTheTreesEventsAndWordsToDrawAgainOfTheDaemonPart(t *testing.T) {
	h, registry := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	gpui := h.gpuiPage(w.cookie)
	// Not while gasho-daemon does not say it runs the components: it is told it cannot.
	refusedView(t, w, gpui, "before", "wasm のプラグインを動かせません")
	hello, _ := registry.Get("hello")
	w.wasmStatus(t, hello.Revision.Hash)

	// 1. The tree.
	gpui.send(map[string]any{"type": "plugin.view.render", "requestId": "g1", "plugin": "hello", "machine": w.machine, "instance": "i1",
		"view": map[string]any{"slot": "answer-selection", "id": "meaning", "selectedText": "語"}})
	r := w.daemon.next("plugin.view.render")
	id, _ := r["instance"].(string)
	if id == "" || id == "i1" || r["plugin"] != "hello" || r["requestId"] == "g1" ||
		asJSON(r["view"]) != `{"id":"meaning","selectedText":"語","slot":"answer-selection"}` {
		t.Fatalf("plugin.view.render: %v", r)
	}
	tree := `{"nodes":[{"text":{"content":"調べています","style":"muted"}}]}`
	w.daemon.send(json.RawMessage(`{"type":"plugin.view.tree","requestId":` + asJSON(r["requestId"]) + `,"revision":1,"tree":` + tree + `}`))
	if got := gpui.raw("plugin.view.tree"); !strings.Contains(got, `"tree":`+tree) || !strings.Contains(got, `"requestId":"g1"`) || strings.Contains(got, `"error"`) {
		t.Errorf("plugin.view.tree: %s", got)
	}
	w.browser.notSent("plugin.view.tree")

	// 2. An event.
	event := map[string]any{"action": "press", "key": "retry"}
	gpui.send(map[string]any{"type": "plugin.view.event", "requestId": "g2", "plugin": "hello", "machine": w.machine, "instance": "i1", "event": event})
	e := w.daemon.next("plugin.view.event")
	if e["plugin"] != "hello" || e["instance"] != id || asJSON(e["event"]) != asJSON(event) || e["requestId"] == "g2" {
		t.Fatalf("plugin.view.event: %v", e)
	}
	w.daemon.send(map[string]any{"type": "plugin.view.result", "requestId": e["requestId"], "screen": []any{map[string]any{"toast": "コピーしました"}}})
	if got := gpui.next("plugin.view.result"); got["requestId"] != "g2" || asJSON(got["screen"]) != `[{"toast":"コピーしました"}]` || got["error"] != nil {
		t.Errorf("plugin.view.result: %v", got)
	}
	// The contributions to a place, too.
	gpui.send(map[string]any{"type": "plugin.view.contributions", "requestId": "g3", "plugin": "hello", "machine": w.machine, "place": "session-header", "sessionId": "s1",
		"app": map[string]any{"kind": "gpui", "revision": 1, "narrow": false, "settings": map[string]any{}}})
	c := w.daemon.next("plugin.view.contributions")
	if c["place"] != "session-header" || c["sessionId"] != "s1" {
		t.Fatalf("plugin.view.contributions: %v", c)
	}
	w.daemon.send(map[string]any{"type": "plugin.view.tree", "requestId": c["requestId"], "revision": 1, "tree": map[string]any{"nodes": []any{}}})
	if got := gpui.next("plugin.view.tree"); got["requestId"] != "g3" || got["error"] != nil {
		t.Errorf("contributions: %v", got)
	}

	// 3. To draw the view again: to the screen of Gasho.GPUI that opened it, and to no other.
	w.daemon.send(map[string]any{"type": "plugin.view.invalidate", "plugin": "hello", "instance": id})
	if got := gpui.next("plugin.view.invalidate"); got["plugin"] != "hello" || got["machine"] != w.machine || got["instance"] != "i1" {
		t.Errorf("plugin.view.invalidate: %v", got)
	}
	w.browser.notSent("plugin.view.invalidate")

	// Closed, it is told to gasho-daemon.
	gpui.send(map[string]any{"type": "plugin.view.close", "plugin": "hello", "machine": w.machine, "instance": "i1"})
	if got := w.daemon.next("plugin.view.close"); got["instance"] != id {
		t.Errorf("plugin.view.close: %v", got)
	}

	// The daemon part's checks stay: a plugin without daemon.wasm, a working server offline.
	gpui.send(map[string]any{"type": "plugin.view.render", "requestId": "plain", "plugin": "plain", "machine": w.machine, "instance": "i1",
		"view": map[string]any{"slot": "answer-selection", "id": "meaning"}})
	if got := gpui.next("plugin.view.tree"); got["requestId"] != "plain" || !strings.Contains(asJSON(got["error"]), "daemon.wasm") {
		t.Errorf("plain: %v", got)
	}
	gpui.send(map[string]any{"type": "plugin.view.render", "requestId": "offline", "plugin": "hello", "machine": "elsewhere", "instance": "i1",
		"view": map[string]any{"slot": "answer-selection", "id": "meaning"}})
	if got := gpui.next("plugin.view.tree"); got["requestId"] != "offline" || !strings.Contains(asJSON(got["error"]), "オフライン") {
		t.Errorf("offline: %v", got)
	}

}

// Whether the screen is of Gasho.GPUI or gasho-web, the views of a plugin are
// refused alike when the plugin is disabled or has no daemon.wasm, the working server is offline, or its gasho-daemon
// does not run the components, as they were (condition 4 of 4rtofl/Gasho.Hub#341).
func TestTheScreensOfGashoGPUIAndGashoWebAreRefusedTheViewsAlikeWhenTheirConditionsAreNotMet(t *testing.T) {
	h, registry := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	screens := map[string]*peer{"web": w.browser, "gpui": h.gpuiPage(w.cookie)}
	refusedAll := func(rid, says string) {
		t.Helper()
		for name, p := range screens {
			refusedView(t, w, p, rid+" "+name, says)
		}
	}
	refusedAll("no wasmApi", "wasm のプラグインを動かせません")
	hello, _ := registry.Get("hello")
	w.wasmStatus(t, hello.Revision.Hash)
	for name, p := range screens {
		openView(t, w, p, name, "i1")
	}
	for name, p := range screens {
		p.send(map[string]any{"type": "plugin.view.render", "requestId": "plain " + name, "plugin": "plain", "machine": w.machine, "instance": "i2",
			"view": map[string]any{"slot": "answer-selection", "id": "meaning"}})
		if got := p.next("plugin.view.tree"); got["requestId"] != "plain "+name || !strings.Contains(asJSON(got["error"]), "daemon.wasm") {
			t.Errorf("plain %s: %v", name, got)
		}
		p.send(map[string]any{"type": "plugin.view.render", "requestId": "offline " + name, "plugin": "hello", "machine": "elsewhere", "instance": "i2",
			"view": map[string]any{"slot": "answer-selection", "id": "meaning"}})
		if got := p.next("plugin.view.tree"); got["requestId"] != "offline "+name || !strings.Contains(asJSON(got["error"]), "オフライン") {
			t.Errorf("offline %s: %v", name, got)
		}
	}
	w.browser.send(map[string]any{"type": "plugin.enable", "requestId": "off", "plugin": "hello", "enabled": false})
	w.browser.next("plugin.result")
	refusedAll("disabled", "無効")
}
