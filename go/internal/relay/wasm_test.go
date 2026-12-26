// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// The plugins' 2.x part through the relay (4rtofl/Gasho.Hub#334): what gasho-daemons are told of the components, the
// components served by their SHA-256, and the trees and events of the views between the screens and gasho-daemon.

const (
	wasmFeature = "wasm-plugins"
	// wasmVersion is the least version of gasho-daemon that runs components (what the Beta feature wasm-plugins needed).
	wasmVersion  = "1.110.0"
	helloDaemon  = "module.exports = { methods: {} }"
	helloWasm    = "\x00asm\x01\x00\x00\x00 the daemon part of hello"
	helloAppWasm = "\x00asm\x01\x00\x00\x00 the app part of hello"
	otherWasm    = "\x00asm\x01\x00\x00\x00 the daemon part of other"
	newerWasm    = "\x00asm\x01\x00\x00\x00 the daemon part of newer, of the plugin API 2.1"
)

func shaOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// withWasmPlugins starts the relay with hello (its 1.x part, and its 2.x part: daemon.wasm and app.wasm), other (a
// daemon.wasm of its own), newer (one of the plugin API 2.1) and plain (1.x alone).
func withWasmPlugins(t *testing.T) (*hubT, *plugins.Registry) {
	t.Helper()
	dir := t.TempDir()
	for id, files := range map[string]map[string]string{
		"hello": {
			"gasho-plugin.json": `{"id":"hello","name":"Hello","version":"1.1.0","api":"1.21","web":{"js":"web.js"},"daemon":{"js":"daemon.js"},` +
				`"methods":{"meaning":{"kind":"read","timeoutSeconds":60}},` +
				`"wasm":{"api":"2.0","daemon":"daemon.wasm","app":"app.wasm","permissions":["process"],"commands":["claude"],` +
				`"contributes":{"answerSelection":[{"id":"meaning","label":"意味を調べる","parts":["app","daemon"]}]}}}`,
			"web.js": "export default {}", "daemon.js": helloDaemon, "daemon.wasm": helloWasm, "app.wasm": helloAppWasm,
		},
		"other": {
			"gasho-plugin.json": `{"id":"other","name":"Other","version":"1.0.0","api":"1.21","wasm":{"api":"2.0","daemon":"daemon.wasm"}}`,
			"daemon.wasm":       otherWasm,
		},
		"newer": {
			"gasho-plugin.json": `{"id":"newer","name":"Newer","version":"1.0.0","api":"1.21",` +
				`"wasm":{"api":"2.1","daemon":"daemon.wasm","permissions":["process","files.read","session.ask"]}}`,
			"daemon.wasm": newerWasm,
		},
		"plain": {
			"gasho-plugin.json": `{"id":"plain","name":"Plain","version":"1.0.0","api":"1.21","web":{"js":"web.js"},"daemon":{"js":"daemon.js"}}`,
			"web.js":            "export default {}", "daemon.js": "module.exports = {}",
		},
	} {
		folder := filepath.Join(dir, "plugins", id)
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, data := range files {
			if err := os.WriteFile(filepath.Join(folder, name), []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	registry := plugins.NewRegistry(filepath.Join(dir, "plugins"), filepath.Join(dir, "cache"))
	registry.Quiet = true
	registry.Scan()
	for _, id := range []string{"hello", "other", "newer", "plain"} {
		if e, ok := registry.Get(id); !ok || e.Revision == nil {
			t.Fatalf("plugin %s: %+v", id, e)
		}
	}
	return startWith(t, relay.Sources{Plugins: registry}), registry
}

// wasmPeers is a machine and a browser registered, a gasho-daemon of version connected, and what it was told to run
// first.
type wasmPeers struct {
	machine, token, cookie string
	daemon, browser        *peer
	told                   map[string]any
}

func (h *hubT) wasmRegistered(version string) wasmPeers {
	h.t.Helper()
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	w := wasmPeers{machine: m["deviceId"].(string), token: m["token"].(string), cookie: strings.Split(headers.Get("Set-Cookie"), ";")[0]}
	w.browser = h.wasmPage(w.cookie, version)
	w.daemon, _ = h.dial("/ws/daemon", nil)
	w.daemon.send(map[string]any{"type": "hello", "machineId": w.machine, "token": w.token, "daemonVersion": version})
	w.daemon.next("welcome")
	w.told = w.daemon.next("plugins")
	w.browser.next("machine")
	return w
}

// wasmPage is a browser's page of gasho-web version, which says nothing of the Beta features.
func (h *hubT) wasmPage(cookie, version string) *peer {
	h.t.Helper()
	p, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		h.t.Fatal(err)
	}
	p.next("snapshot")
	p.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}, "web": version})
	return p
}

// wasmStatus has the gasho-daemon say it runs components of the plugin API 2.0 (plugin.status wasmApi), hello's
// among them: what browsers are told of its machine then.
func (w wasmPeers) wasmStatus(t *testing.T, helloHash string) map[string]any {
	t.Helper()
	w.daemon.send(map[string]any{"type": "plugin.status", "api": "1.31", "wasmApi": "2.0", "plugins": []any{
		map[string]any{"id": "hello", "state": "running", "hash": helloHash, "sha256": shaOf(helloWasm)},
	}})
	return w.browser.next("machine")
}

// entryOf is the entry of the plugin id in what a gasho-daemon was told to run.
func entryOf(t *testing.T, told map[string]any, id string) map[string]any {
	t.Helper()
	for _, e := range told["plugins"].([]any) {
		if e.(map[string]any)["id"] == id {
			return e.(map[string]any)
		}
	}
	return nil
}

func (h *hubT) get(path string, headers map[string]string) (int, string) {
	h.t.Helper()
	req, _ := http.NewRequest("GET", h.url+path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

// raw is the next message of the type, as it was written.
func (p *peer) raw(typ string) string {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		_, data, err := p.c.Read(ctx)
		if err != nil {
			p.t.Fatalf("waiting for %s: %v", typ, err)
		}
		var m map[string]any
		if json.Unmarshal(data, &m) == nil && m["type"] == typ {
			return string(data)
		}
	}
}

// A gasho-daemon of the version that runs components is told the components of a plugin (part, SHA-256, size) from its
// hello, with no Beta feature said (4rtofl/Gasho.Hub#333), and can then have each by its SHA-256 with its token; an
// older gasho-daemon gets the 1.x part as before (conditions 2, 3 and 7 of 4rtofl/Gasho.Hub#334).
func TestGashoDaemonsAreToldTheComponentsAndHaveThemByTheirSHA256WhileWasmPluginsIsEnabled(t *testing.T) {
	h, registry := withWasmPlugins(t)
	hello, _ := registry.Get("hello")
	hash := hello.Revision.Hash

	// An older gasho-daemon: as for a plugin of 1.x alone, and no plugin of 2.x alone, though it says it knows
	// wasm-plugins.
	older := h.wasmRegistered("1.109.0")
	if got := asJSON(entryOf(t, older.told, "hello")); got != `{"hash":"`+hash+`","id":"hello","run":true,"settings":{}}` {
		t.Errorf("older: %s", got)
	}
	if entryOf(t, older.told, "other") != nil {
		t.Errorf("other for the older: %v", older.told)
	}
	older.daemon.send(map[string]any{"type": "capabilities", "betaFeatures": []any{wasmFeature}})
	older.daemon.next("beta")
	// Its daemon.js, as before.
	older.daemon.send(map[string]any{"type": "plugin.code.get", "plugin": "hello", "hash": hash})
	if code := older.daemon.next("plugin.code"); code["code"] != helloDaemon || code["error"] != nil {
		t.Errorf("plugin.code: %v", code)
	}
	older.daemon.c.CloseNow()

	w := h.wasmRegistered(wasmVersion)
	told := w.told
	if got := asJSON(entryOf(t, told, "hello")["wasm"]); got != `{"api":"2.0","commands":["claude"],"components":[`+
		`{"part":"daemon","sha256":"`+shaOf(helloWasm)+`","size":`+itoa(len(helloWasm))+`},`+
		`{"part":"app","sha256":"`+shaOf(helloAppWasm)+`","size":`+itoa(len(helloAppWasm))+`}],"permissions":["process"]}` {
		t.Errorf("hello: %s", got)
	}
	if e := entryOf(t, told, "other"); e == nil || asJSON(e["wasm"]) != `{"api":"2.0","components":[{"part":"daemon","sha256":"`+shaOf(otherWasm)+`","size":`+itoa(len(otherWasm))+`}]}` {
		t.Errorf("other: %v", e)
	}
	if e := entryOf(t, told, "plain"); e == nil || e["wasm"] != nil {
		t.Errorf("plain: %v", e)
	}
	// daemon.js is still there for it.
	w.daemon.send(map[string]any{"type": "plugin.code.get", "plugin": "hello", "hash": hash})
	if code := w.daemon.next("plugin.code"); code["code"] != helloDaemon {
		t.Errorf("plugin.code on: %v", code)
	}

	// The components, by their SHA-256: to the gasho-daemon with its token, and to the browser with its cookie.
	bearer := map[string]string{"Authorization": "Bearer " + w.machine + "." + w.token}
	path := "/plugins/hello/components/" + shaOf(helloWasm)
	if code, body := h.get(path, bearer); code != 200 || body != helloWasm {
		t.Errorf("the daemon: %d %q", code, body)
	}
	if code, body := h.get("/plugins/hello/components/"+shaOf(helloAppWasm), map[string]string{"Cookie": w.cookie}); code != 200 || body != helloAppWasm {
		t.Errorf("the browser: %d %q", code, body)
	}
	browserID, browserToken, _ := strings.Cut(strings.TrimPrefix(w.cookie, "gasho_device="), ".")
	for name, headers := range map[string]map[string]string{
		"no one":                    nil,
		"a wrong token":             {"Authorization": "Bearer " + w.machine + ".wrong"},
		"a browser's token":         {"Authorization": "Bearer " + browserID + "." + browserToken},
		"a token not of the bearer": {"Authorization": "Basic " + w.machine + "." + w.token},
	} {
		if code, _ := h.get(path, headers); code != 401 {
			t.Errorf("%s: %d", name, code)
		}
	}
	for name, p := range map[string]string{
		"another plugin's": "/plugins/hello/components/" + shaOf(otherWasm),
		"one it never had": "/plugins/hello/components/" + shaOf("nothing"),
		"its 1.x part's":   "/plugins/hello/components/" + shaOf(helloDaemon),
	} {
		if code, _ := h.get(p, bearer); code != 404 {
			t.Errorf("%s: %d", name, code)
		}
	}
	// The files of the web parts stay for the browsers only.
	if code, _ := h.get("/plugins/hello/"+hash+"/web.js", bearer); code != 401 {
		t.Errorf("a web part's file for the daemon: %d", code)
	}
	if code, body := h.get("/plugins/hello/"+hash+"/web.js", map[string]string{"Cookie": w.cookie}); code != 200 || body != "export default {}" {
		t.Errorf("a web part's file: %d %q", code, body)
	}

	// No channel takes them away: an older screen's server.channel.set is not taken.
	w.browser.send(map[string]any{"type": "server.channel.set", "requestId": "c", "channel": "stable"})
	w.browser.notSent("server.channel.result")
	daemonNotSent(t, w.daemon, "plugins")
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// openView asks for the tree of the view instance of hello from a page, through to the gasho-daemon: the instance the
// gasho-daemon is told.
func openView(t *testing.T, w wasmPeers, page *peer, rid, instance string) string {
	t.Helper()
	return openViewOf(t, w, page, "hello", rid, instance)
}

// openViewOf is openView, of plugin.
func openViewOf(t *testing.T, w wasmPeers, page *peer, plugin, rid, instance string) string {
	t.Helper()
	page.send(map[string]any{"type": "plugin.view.render", "requestId": rid, "plugin": plugin, "machine": w.machine, "instance": instance,
		"view": map[string]any{"slot": "answer-selection", "id": "meaning", "selectedText": "語"}})
	r := w.daemon.next("plugin.view.render")
	id, _ := r["instance"].(string)
	if id == "" || r["plugin"] != plugin || asJSON(r["view"]) != `{"id":"meaning","selectedText":"語","slot":"answer-selection"}` {
		t.Fatalf("plugin.view.render: %v", r)
	}
	w.daemon.send(map[string]any{"type": "plugin.view.tree", "requestId": r["requestId"], "tree": map[string]any{"nodes": []any{}}})
	if got := page.next("plugin.view.tree"); got["requestId"] != rid || got["error"] != nil {
		t.Fatalf("plugin.view.tree: %v", got)
	}
	return id
}

// A screen's request for the tree of a view reaches gasho-daemon, and the tree it gives goes back to the screen as it
// is, unless it is too large; only while wasm-plugins is enabled for the screen (condition 4 of 4rtofl/Gasho.Hub#334).
func TestTheTreeOfAViewGoesFromGashoDaemonToTheScreenAsItIsAndNotWhenTooLarge(t *testing.T) {
	h, registry := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	render := func(p *peer, rid, plugin, machine string) {
		p.send(map[string]any{"type": "plugin.view.render", "requestId": rid, "plugin": plugin, "machine": machine, "instance": "i1",
			"view": map[string]any{"slot": "answer-selection", "id": "meaning"}})
	}
	refused := func(p *peer, rid, plugin, machine, says string) {
		t.Helper()
		render(p, rid, plugin, machine)
		r := p.next("plugin.view.tree")
		e, _ := r["error"].(string)
		if r["requestId"] != rid || r["tree"] != nil || !strings.Contains(e, says) {
			t.Errorf("%s: %v (should say %q)", rid, r, says)
		}
	}
	// Not while the gasho-daemon does not say it runs components of the plugin's API.
	refused(w.browser, "no wasmApi", "hello", w.machine, "古いため、wasm のプラグインを動かせません。gasho-daemon を更新してください。")
	hello, _ := registry.Get("hello")
	if m := w.wasmStatus(t, hello.Revision.Hash)["machine"].(map[string]any); m["wasmApi"] != "2.0" {
		t.Errorf("wasmApi: %v", m)
	}

	w.browser.send(map[string]any{"type": "plugin.view.render", "requestId": "r1", "plugin": "hello", "machine": w.machine, "instance": "i1",
		"view": map[string]any{"slot": "answer-selection", "id": "meaning", "selectedText": "語", "replyText": "語の意味"}})
	r := w.daemon.next("plugin.view.render")
	if r["plugin"] != "hello" || r["instance"] == "" || r["instance"] == "i1" || r["requestId"] == "r1" ||
		asJSON(r["view"]) != `{"id":"meaning","replyText":"語の意味","selectedText":"語","slot":"answer-selection"}` {
		t.Fatalf("plugin.view.render: %v", r)
	}
	// What gasho-daemon gives, as it gives it: the order of its keys too.
	tree := `{"revision":1,"nodes":[{"text":{"content":"調べています","style":"muted"}},{"stack":{"children":[0],"gap":"small"}}],"z":null,"a":[1.5,"x"]}`
	w.daemon.send(json.RawMessage(`{"type":"plugin.view.tree","requestId":` + asJSON(r["requestId"]) + `,"revision":1,"tree":` + tree + `}`))
	if got := w.browser.raw("plugin.view.tree"); !strings.Contains(got, `"tree":`+tree) || !strings.Contains(got, `"requestId":"r1"`) || !strings.Contains(got, `"revision":1`) {
		t.Errorf("the tree: %s", got)
	}
	// An answer to a request it was not asked is dropped.
	w.daemon.send(map[string]any{"type": "plugin.view.tree", "requestId": "nobody", "tree": map[string]any{}})
	w.browser.notSent("plugin.view.tree")

	// A tree too large is refused (4 MiB of JSON).
	w.browser.send(map[string]any{"type": "plugin.view.render", "requestId": "big", "plugin": "hello", "machine": w.machine, "instance": "i1", "view": map[string]any{"slot": "answer-selection", "id": "meaning"}})
	r = w.daemon.next("plugin.view.render")
	w.daemon.send(map[string]any{"type": "plugin.view.tree", "requestId": r["requestId"], "tree": map[string]any{"nodes": []any{map[string]any{"text": strings.Repeat("x", 4<<20)}}}})
	if got := w.browser.next("plugin.view.tree"); got["requestId"] != "big" || got["tree"] != nil || !strings.Contains(got["error"].(string), "大きすぎ") {
		t.Errorf("too large: %v", got)
	}
	// An error of gasho-daemon is said.
	w.browser.send(map[string]any{"type": "plugin.view.render", "requestId": "e", "plugin": "hello", "machine": w.machine, "instance": "i1", "view": map[string]any{"slot": "answer-selection", "id": "meaning"}})
	r = w.daemon.next("plugin.view.render")
	w.daemon.send(map[string]any{"type": "plugin.view.tree", "requestId": r["requestId"], "error": "trap"})
	if got := w.browser.next("plugin.view.tree"); got["requestId"] != "e" || got["error"] != "trap" {
		t.Errorf("an error: %v", got)
	}

	refused(w.browser, "plain", "plain", w.machine, "working server で動く wasm")
	refused(w.browser, "nobody", "nobody", w.machine, "このプラグインはありません")
	refused(w.browser, "offline", "hello", "elsewhere", "オフライン")
	// A view too large to ask for.
	w.browser.send(map[string]any{"type": "plugin.view.render", "requestId": "v", "plugin": "hello", "machine": w.machine, "instance": "i1",
		"view": map[string]any{"slot": "answer-selection", "id": "meaning", "selectedText": strings.Repeat("x", 70*1024)}})
	if got := w.browser.next("plugin.view.tree"); got["requestId"] != "v" || !strings.Contains(got["error"].(string), "大きすぎ") {
		t.Errorf("a view too large: %v", got)
	}
	// Disabled.
	w.browser.send(map[string]any{"type": "plugin.enable", "requestId": "off", "plugin": "hello", "enabled": false})
	w.browser.next("plugin.result")
	refused(w.browser, "disabled", "hello", w.machine, "無効")
	w.browser.send(map[string]any{"type": "plugin.enable", "requestId": "on", "plugin": "hello", "enabled": true})
	w.browser.next("plugin.result")
}

// An event of a view (ui-event) reaches gasho-daemon and its answer goes back; gasho-daemon's word to draw a view again
// goes to the screen that opened it and to no other, and its word to read the plugin's parts again to every screen
// (condition 5 of 4rtofl/Gasho.Hub#334).
func TestTheEventsOfAViewReachGashoDaemonAndItsWordToDrawAgainTheScreenThatOpenedIt(t *testing.T) {
	h, registry := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	hello, _ := registry.Get("hello")
	w.wasmStatus(t, hello.Revision.Hash)
	a := w.browser
	b := h.otherDevice()
	ia := openView(t, w, a, "ra", "i1")
	ib := openView(t, w, b, "rb", "i1")
	if ia == ib {
		t.Fatalf("one instance for two browsers: %s", ia)
	}

	event := map[string]any{"action": "press", "key": "retry", "value": map[string]any{"text": "語"}}
	a.send(map[string]any{"type": "plugin.view.event", "requestId": "e1", "plugin": "hello", "machine": w.machine, "instance": "i1", "event": event})
	e := w.daemon.next("plugin.view.event")
	if e["plugin"] != "hello" || e["instance"] != ia || asJSON(e["event"]) != asJSON(event) || e["requestId"] == "e1" {
		t.Fatalf("plugin.view.event: %v", e)
	}
	w.daemon.send(map[string]any{"type": "plugin.view.result", "requestId": e["requestId"], "screen": []any{map[string]any{"toast": "コピーしました"}}})
	if r := a.next("plugin.view.result"); r["requestId"] != "e1" || asJSON(r["screen"]) != `[{"toast":"コピーしました"}]` || r["error"] != nil {
		t.Errorf("plugin.view.result: %v", r)
	}
	w.daemon.send(map[string]any{"type": "plugin.view.event", "requestId": "x"})
	// An error of its handler is said.
	a.send(map[string]any{"type": "plugin.view.event", "requestId": "e2", "plugin": "hello", "machine": w.machine, "instance": "i1", "event": event})
	e = w.daemon.next("plugin.view.event")
	w.daemon.send(map[string]any{"type": "plugin.view.result", "requestId": e["requestId"], "error": "失敗しました"})
	if r := a.next("plugin.view.result"); r["requestId"] != "e2" || r["error"] != "失敗しました" {
		t.Errorf("an error: %v", r)
	}
	// Not for a view the page did not open, nor an event too large.
	a.send(map[string]any{"type": "plugin.view.event", "requestId": "e3", "plugin": "hello", "machine": w.machine, "instance": "nope", "event": event})
	if r := a.next("plugin.view.result"); r["requestId"] != "e3" || r["error"] == nil {
		t.Errorf("a view not opened: %v", r)
	}
	a.send(map[string]any{"type": "plugin.view.event", "requestId": "e4", "plugin": "hello", "machine": w.machine, "instance": "i1",
		"event": map[string]any{"action": "submit", "value": strings.Repeat("x", 260*1024)}})
	if r := a.next("plugin.view.result"); r["requestId"] != "e4" || !strings.Contains(r["error"].(string), "大きすぎ") {
		t.Errorf("an event too large: %v", r)
	}

	// To draw a view again: to the page that opened it only.
	w.daemon.send(map[string]any{"type": "plugin.view.invalidate", "plugin": "hello", "instance": ia})
	if r := a.next("plugin.view.invalidate"); r["plugin"] != "hello" || r["machine"] != w.machine || r["instance"] != "i1" {
		t.Errorf("plugin.view.invalidate: %v", r)
	}
	b.notSent("plugin.view.invalidate")
	// Of another plugin's view: nothing.
	w.daemon.send(map[string]any{"type": "plugin.view.invalidate", "plugin": "other", "instance": ia})
	a.notSent("plugin.view.invalidate")
	// To read the plugin's parts again: to every page.
	w.daemon.send(map[string]any{"type": "plugin.view.refresh", "plugin": "hello"})
	for _, p := range []*peer{a, b} {
		if r := p.next("plugin.view.refresh"); r["plugin"] != "hello" || r["machine"] != w.machine {
			t.Errorf("plugin.view.refresh: %v", r)
		}
	}

	// The contributions to a place (ui.contributions), and an event of one (contribution-event): no instance.
	app := map[string]any{"kind": "web", "revision": 1, "narrow": false, "settings": map[string]any{}}
	a.send(map[string]any{"type": "plugin.view.contributions", "requestId": "c1", "plugin": "hello", "machine": w.machine, "place": "session-header", "sessionId": "s1", "app": app})
	c := w.daemon.next("plugin.view.contributions")
	if c["plugin"] != "hello" || c["place"] != "session-header" || c["sessionId"] != "s1" || asJSON(c["app"]) != asJSON(app) || c["requestId"] == "c1" || c["machine"] != nil {
		t.Fatalf("plugin.view.contributions: %v", c)
	}
	w.daemon.send(map[string]any{"type": "plugin.view.tree", "requestId": c["requestId"], "revision": 1, "tree": map[string]any{"nodes": []any{}}})
	if r := a.next("plugin.view.tree"); r["requestId"] != "c1" || asJSON(r["tree"]) != `{"nodes":[]}` {
		t.Errorf("contributions: %v", r)
	}
	a.send(map[string]any{"type": "plugin.view.event", "requestId": "ce", "plugin": "hello", "machine": w.machine, "place": "worktree-tabs", "worktree": "/w", "event": event})
	e = w.daemon.next("plugin.view.event")
	if e["place"] != "worktree-tabs" || e["worktree"] != "/w" || e["instance"] != nil || asJSON(e["event"]) != asJSON(event) {
		t.Fatalf("a contribution's event: %v", e)
	}
	w.daemon.send(map[string]any{"type": "plugin.view.result", "requestId": e["requestId"]})
	if r := a.next("plugin.view.result"); r["requestId"] != "ce" || r["error"] != nil {
		t.Errorf("a contribution's result: %v", r)
	}
	a.send(map[string]any{"type": "plugin.view.contributions", "requestId": "c2", "plugin": "hello", "machine": w.machine, "place": strings.Repeat("x", 101), "app": app})
	if r := a.next("plugin.view.tree"); r["requestId"] != "c2" || r["error"] == nil {
		t.Errorf("a place too long: %v", r)
	}

	// A view closed is told to gasho-daemon, and is drawn again no more.
	a.send(map[string]any{"type": "plugin.view.close", "plugin": "hello", "machine": w.machine, "instance": "i1"})
	if c := w.daemon.next("plugin.view.close"); c["plugin"] != "hello" || c["instance"] != ia {
		t.Errorf("plugin.view.close: %v", c)
	}
	w.daemon.send(map[string]any{"type": "plugin.view.invalidate", "plugin": "hello", "instance": ia})
	a.notSent("plugin.view.invalidate")
	// So are the views of a page that is gone, 5 minutes after (wasm22_test.go).
	h.away(b, 1)
	h.hub.TimePassesForViews(5 * time.Minute)
	if c := w.daemon.next("plugin.view.close"); c["plugin"] != "hello" || c["instance"] != ib {
		t.Errorf("plugin.view.close of a page gone: %v", c)
	}
}

// partsSaid has the gasho-daemon say how the component of hello stands, that of other running.
func (w wasmPeers) partsSaid(helloState string) {
	w.daemon.send(map[string]any{"type": "plugin.status", "api": "1.31", "wasmApi": "2.0", "plugins": []any{
		map[string]any{"id": "hello", "state": helloState, "sha256": shaOf(helloWasm)},
		map[string]any{"id": "other", "state": "running", "sha256": shaOf(otherWasm)},
	}})
}

// redrawn is the views page is told to draw again (plugin.view.invalidate), up to the plugin.view.refresh that say
// sends after all the relay is to take first.
func redrawn(t *testing.T, page *peer, plugin string, say func(any)) string {
	t.Helper()
	say(map[string]any{"type": "plugin.view.refresh", "plugin": plugin})
	views := []string{}
	for {
		m := page.next("plugin.view.invalidate", "plugin.view.refresh")
		if m["type"] == "plugin.view.refresh" {
			slices.Sort(views)
			return strings.Join(views, ", ")
		}
		views = append(views, fmt.Sprintf("%v/%v/%v", m["plugin"], m["machine"], m["instance"]))
	}
}

// A component that stopped and runs again on a working server has none of the views it drew: the pages that show them
// are told to draw them again, and those of another plugin or of another working server are not (conditions 2 and 4 of
// 4rtofl/Gasho.Hub#390).
func TestTheViewsOfADaemonPartThatRunsAgainAreDrawnAgainAndNoOther(t *testing.T) {
	h, _ := withWasmPlugins(t)
	w, elsewhere := h.wasmRegistered(wasmVersion), h.wasmRegistered(wasmVersion)
	page := w.browser
	for _, on := range []wasmPeers{w, elsewhere} {
		on.partsSaid("running")
		redrawn(t, page, "hello", on.daemon.send)
	}
	openView(t, w, page, "r1", "here")
	openViewOf(t, w, page, "other", "r2", "other-plugin")
	openView(t, elsewhere, page, "r3", "elsewhere")

	for _, state := range []string{"failed", "stopped"} {
		w.partsSaid(state)
		if got := redrawn(t, page, "hello", w.daemon.send); got != "" {
			t.Errorf("%s: drawn again: %s", state, got)
		}
	}
	w.partsSaid("running")
	if got, want := redrawn(t, page, "hello", w.daemon.send), "hello/"+w.machine+"/here"; got != want {
		t.Errorf("running again: drawn again: %q, not %q", got, want)
	}
	// Said again as it stands: nothing to draw.
	w.partsSaid("running")
	if got := redrawn(t, page, "hello", w.daemon.send); got != "" {
		t.Errorf("the same plugin.status: drawn again: %s", got)
	}
}

// A view whose render ends its component is told to be drawn again once, and not each time the component runs again:
// gasho-daemon gives up on a component that ended 5 times in 10 minutes, for every screen. It is told again once it
// was drawn, once it asked while the component did not run, and for another version of it.
func TestAViewWhoseRenderEndsItsPartIsNotDrawnOverAndOver(t *testing.T) {
	h, _ := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	page := w.browser
	asks := 0
	fails := func() {
		t.Helper()
		asks++
		page.send(map[string]any{"type": "plugin.view.render", "requestId": fmt.Sprint("fails-", asks), "plugin": "hello",
			"machine": w.machine, "instance": "i1", "view": map[string]any{"slot": "answer-selection", "id": "meaning"}})
		w.daemon.send(map[string]any{"type": "plugin.view.tree", "requestId": w.daemon.next("plugin.view.render")["requestId"], "error": "trap"})
		page.next("plugin.view.tree")
	}
	runsAgain := func(what, sha256, want string) {
		t.Helper()
		got := []string{}
		for _, state := range []string{"failed", "stopped", "running"} {
			w.daemon.send(map[string]any{"type": "plugin.status", "api": "1.31", "wasmApi": "2.0", "plugins": []any{
				map[string]any{"id": "hello", "state": state, "sha256": sha256},
			}})
			if v := redrawn(t, page, "hello", w.daemon.send); v != "" {
				got = append(got, v)
			}
		}
		if s := strings.Join(got, ", "); s != want {
			t.Errorf("%s: drawn again: %q, not %q", what, s, want)
		}
	}
	w.partsSaid("running")
	redrawn(t, page, "hello", w.daemon.send)
	view := "hello/" + w.machine + "/i1"

	fails()
	runsAgain("its first render ended it", shaOf(helloWasm), view)
	fails()
	runsAgain("so did the one it was told to make", shaOf(helloWasm), "")
	openView(t, w, page, "drawn", "i1")
	runsAgain("drawn since", shaOf(helloWasm), view)
	w.partsSaid("failed")
	redrawn(t, page, "hello", w.daemon.send)
	fails()
	runsAgain("asked while it did not run", shaOf(helloWasm), view)
	fails()
	runsAgain("another version", shaOf("another version"), view)
}

// A gasho-daemon that connects again has its views drawn again as it says hello, before its components are said to
// run: that is refused, so they are drawn again once they run (condition 3 of 4rtofl/Gasho.Hub#390).
func TestTheViewsOfADaemonPartAreDrawnAgainOnceItRunsAfterGashoDaemonConnectsAgain(t *testing.T) {
	for name, c := range map[string]struct {
		// replaced: the connection before is still there.
		replaced bool
		states   []string
	}{
		"the same gasho-daemon":                       {states: []string{"running"}},
		"a gasho-daemon started again":                {states: []string{"stopped", "running"}},
		"one started again, before the other is gone": {replaced: true, states: []string{"stopped", "running"}},
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := withWasmPlugins(t)
			w := h.wasmRegistered(wasmVersion)
			w.partsSaid("running")
			redrawn(t, w.browser, "hello", w.daemon.send)
			openView(t, w, w.browser, "r1", "i1")
			view := "hello/" + w.machine + "/i1"
			if !c.replaced {
				w.daemon.c.CloseNow()
				for w.browser.next("machine")["machine"].(map[string]any)["connected"] == true {
				}
			}
			w.daemon, _ = h.dial("/ws/daemon", nil)
			w.daemon.send(map[string]any{"type": "hello", "machineId": w.machine, "token": w.token, "daemonVersion": wasmVersion})
			if got := redrawn(t, w.browser, "hello", w.daemon.send); got != view {
				t.Errorf("hello: drawn again: %q, not %q", got, view)
			}
			for _, state := range c.states {
				want := ""
				if state == "running" {
					want = view
				}
				w.partsSaid(state)
				if got := redrawn(t, w.browser, "hello", w.daemon.send); got != want {
					t.Errorf("%s: drawn again: %q, not %q", state, got, want)
				}
			}
		})
	}
}

// The values a plugin keeps on the Gasho server (useSharedState of 1.x, the shared interface of 2.x) go to gasho-daemon
// with its components, again whenever one changes, and its component keeps them too (4rtofl/Gasho.Daemon#344).
func TestTheSharedValuesOfAPluginGoToGashoDaemonAndItsComponentKeepsThem(t *testing.T) {
	h, _ := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	if e := entryOf(t, w.told, "hello"); asJSON(e["shared"]) != `{}` {
		t.Errorf("shared: %v", e)
	}
	// A browser's change is told.
	w.browser.send(map[string]any{"type": "plugin.shared", "requestId": "b", "plugin": "hello", "key": "board", "value": map[string]any{"a": 1}})
	if e := entryOf(t, w.daemon.next("plugins"), "hello"); asJSON(e["shared"]) != `{"board":{"a":1}}` {
		t.Errorf("a browser's change: %v", e)
	}
	// The component's own: kept, told to every browser and to gasho-daemon, and answered.
	w.daemon.send(map[string]any{"type": "plugin.shared.set", "requestId": "s1", "plugin": "hello", "key": "seen", "value": []any{1, 2}})
	if e := entryOf(t, w.daemon.next("plugins"), "hello"); asJSON(e["shared"]) != `{"board":{"a":1},"seen":[1,2]}` {
		t.Errorf("its own: %v", e)
	}
	if r := w.daemon.next("plugin.shared.result"); r["requestId"] != "s1" || r["error"] != nil {
		t.Errorf("plugin.shared.result: %v", r)
	}
	for {
		m := w.browser.next("plugins")
		if strings.Contains(asJSON(m), `"seen":[1,2]`) {
			break
		}
	}
	refused := func(rid string, msg map[string]any, says string) {
		t.Helper()
		msg["type"], msg["requestId"] = "plugin.shared.set", rid
		w.daemon.send(msg)
		r := w.daemon.next("plugin.shared.result")
		if e, _ := r["error"].(string); r["requestId"] != rid || !strings.Contains(e, says) {
			t.Errorf("%s: %v (should say %q)", rid, r, says)
		}
	}
	refused("big", map[string]any{"plugin": "hello", "key": "k", "value": strings.Repeat("x", 64*1024)}, "64KB")
	refused("key", map[string]any{"plugin": "hello", "key": "", "value": 1}, "キー")
	refused("plain", map[string]any{"plugin": "plain", "key": "k", "value": 1}, "wasm")
	refused("nobody", map[string]any{"plugin": "nobody", "key": "k", "value": 1}, "このプラグインはありません")
}

// A value a component sets that hub.db cannot keep is answered with why, not as kept (4rtofl/Gasho.Epic#1481): no one is
// told of it.
func TestAValueOfAComponentThatHubDbCannotKeepIsAnsweredWithWhy(t *testing.T) {
	h, _ := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	set := map[string]any{"type": "plugin.shared.set", "requestId": "s1", "plugin": "hello", "key": "seen", "value": 1}
	h.failWritesOf(true, "plugin_shared")
	w.daemon.send(set)
	if r := w.daemon.next("plugin.shared.result", "plugins"); r["requestId"] != "s1" || !isNotSaved(r["error"], "プラグインの共有の値") {
		t.Fatalf("not kept: %v", r)
	}
	h.failWritesOf(false, "plugin_shared")
	w.daemon.send(set)
	if e := entryOf(t, w.daemon.next("plugins"), "hello"); asJSON(e["shared"]) != `{"seen":1}` {
		t.Errorf("kept: %v", e)
	}
	if r := w.daemon.next("plugin.shared.result"); r["requestId"] != "s1" || r["error"] != nil {
		t.Errorf("kept: %v", r)
	}
}

// A gasho-daemon that runs components of the plugin API 2.0 alone is told a plugin of 2.1 with the others, its
// permissions too (it reads past the names it does not know), and the others work as before. What asks for a view of
// that plugin is told to update gasho-daemon, and its card says that the gasho-daemon is old (condition 4 of
// 4rtofl/Gasho.Hub#400).
func TestAPluginOfPluginAPI21AsksForANewerGashoDaemonAndTheOthersWorkAsBefore(t *testing.T) {
	h, registry := withWasmPlugins(t)
	w := h.wasmRegistered(wasmVersion)
	if got := asJSON(entryOf(t, w.told, "newer")["wasm"]); got != `{"api":"2.1","components":[{"part":"daemon","sha256":"`+shaOf(newerWasm)+
		`","size":`+itoa(len(newerWasm))+`}],"permissions":["process","files.read","session.ask"]}` {
		t.Errorf("newer: %s", got)
	}
	for _, id := range []string{"hello", "other", "plain"} {
		if entryOf(t, w.told, id) == nil {
			t.Errorf("%s is not told: %v", id, w.told)
		}
	}

	hello, _ := registry.Get("hello")
	w.daemon.send(map[string]any{"type": "plugin.status", "api": "1.31", "wasmApi": "2.0", "plugins": []any{
		map[string]any{"id": "hello", "state": "running", "hash": hello.Revision.Hash, "sha256": shaOf(helloWasm)},
		map[string]any{"id": "newer", "state": "failed", "error": "no daemon.js"},
	}})
	// The first said after its plugin.status: before it, the gasho-daemon is old for every plugin.
	states := map[string]string{"hello": `{"state":"old"}`}
	for states["hello"] == `{"state":"old"}` {
		for _, p := range w.browser.next("plugins")["plugins"].([]any) {
			info := p.(map[string]any)
			if d, ok := info["daemon"].(map[string]any); ok {
				states[info["id"].(string)] = asJSON(d[w.machine])
			}
		}
	}
	if states["newer"] != `{"state":"old"}` || states["hello"] != `{"state":"running","wasm":true}` {
		t.Errorf("the cards: %v", states)
	}

	w.browser.send(map[string]any{"type": "plugin.view.render", "requestId": "r1", "plugin": "newer", "machine": w.machine, "instance": "i1",
		"view": map[string]any{"slot": "session-panel", "id": "panel"}})
	if r := w.browser.next("plugin.view.tree"); r["requestId"] != "r1" || !strings.Contains(asJSON(r["error"]), "gasho-daemon を更新してください。") {
		t.Errorf("newer's view: %v", r)
	}
	openView(t, w, w.browser, "r2", "i2")
}
