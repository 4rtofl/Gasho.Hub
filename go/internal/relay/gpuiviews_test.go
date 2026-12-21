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

// The views of plugins of plugin API 2 on Gasho.GPUI's screens (4rtofl/Gasho.Hub#341): a screen that says it takes
// them (features plugin.views) decides for itself whether to use them, and is not judged by the Beta feature
// wasm-plugins as a page of gasho-web is.

// gpuiViews is what a screen says it takes when it decides for itself whether to use the views of plugins.
const gpuiViews = "plugin.views"

// gpuiPage is a screen of Gasho.GPUI: it says no version of gasho-web, and the Beta features it knows, wasm-plugins
// among them.
func (h *hubT) gpuiPage(cookie string, features ...any) *peer {
	h.t.Helper()
	p, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		h.t.Fatal(err)
	}
	p.next("snapshot")
	p.send(map[string]any{"type": "features", "features": append([]any{"machine.sessions"}, features...), "beta": []any{"sidebar-items", wasmFeature}})
	p.next("beta")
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
// result, and is told to draw the view again when the daemon part asks it; while gasho-daemon runs the components,
// whatever the Beta feature says of the screen (conditions 1, 2 and 3 of 4rtofl/Gasho.Hub#341).
func TestAScreenOfGashoGPUIHasTheTreesEventsAndWordsToDrawAgainOfTheDaemonPart(t *testing.T) {
	h, registry := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	gpui := h.gpuiPage(w.cookie, gpuiViews)
	// Not while gasho-daemon does not run the components: it is told it cannot.
	refusedView(t, w, gpui, "before", "wasm のプラグインを動かせません")
	w.wasmOn(t)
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

	// Once the person turns wasm-plugins Off, gasho-daemon runs no components: refused as before it ran them.
	w.browser.send(map[string]any{"type": "beta.set", "requestId": "off", "id": wasmFeature, "on": false})
	w.browser.next("server.result")
	refusedView(t, w, gpui, "off", "wasm のプラグインを動かせません")
}

// A page of gasho-web is refused the views while wasm-plugins is not enabled for it, as it was (condition 4 of
// 4rtofl/Gasho.Hub#341); so is a screen that says neither the version of gasho-web nor that it takes the views.
func TestAPageOfGashoWebIsRefusedTheViewsWhileWasmPluginsIsNotEnabledForIt(t *testing.T) {
	h, registry := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	w.wasmOn(t)
	hello, _ := registry.Get("hello")
	w.wasmStatus(t, hello.Revision.Hash)
	gpui := h.gpuiPage(w.cookie, gpuiViews)
	openView(t, w, gpui, "g", "i1")

	const off = "この画面では有効になっていません"
	// Too old a gasho-web, and one that does not know wasm-plugins.
	refusedView(t, w, h.wasmPage(w.cookie, "1.108.0", wasmFeature), "old", off)
	refusedView(t, w, h.wasmPage(w.cookie, wasmVersion, "sidebar-items"), "undeclared", off)
	// A screen that does not say it takes the views (an older Gasho.GPUI).
	refusedView(t, w, h.gpuiPage(w.cookie), "unnamed", off)
	// One that said nothing of itself.
	silent, err := h.dial("/ws/client", http.Header{"Cookie": {w.cookie}})
	if err != nil {
		t.Fatal(err)
	}
	silent.next("snapshot")
	refusedView(t, w, silent, "silent", off)
	// The page that knows it has the views; once the person turns wasm-plugins Off, it is refused them.
	openView(t, w, w.browser, "web", "i1")
	w.browser.send(map[string]any{"type": "beta.set", "requestId": "off", "id": wasmFeature, "on": false})
	w.browser.next("server.result")
	refusedView(t, w, w.browser, "web off", off)
}
