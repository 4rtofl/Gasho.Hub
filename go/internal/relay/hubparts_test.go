// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// The hub parts of plugins (plugin API 2, hub.wasm) through gasho-plugin-host, a child process of gasho-hub
// (4rtofl/Gasho.Epic#1176, 4rtofl/Gasho.Hub#335; docs/wasm-plugins.md). The gasho-plugin-host of these tests is the
// test binary itself (fakePluginHost): it passes what gasho-hub says to it (hubSide) to a socket of the test, which plays
// gasho-plugin-host there (hostT).

// fakeHostEnv names the socket of the test a fake gasho-plugin-host passes what gasho-hub says to.
const fakeHostEnv = "GASHO_FAKE_PLUGIN_HOST"

func TestMain(m *testing.M) {
	if addr := os.Getenv(fakeHostEnv); addr != "" {
		os.Exit(fakePluginHost(addr))
	}
	os.Exit(m.Run())
}

// fakePluginHost is gasho-plugin-host as a test plays it: it says its arguments to the test's socket at addr, then
// passes what comes from gasho-hub there and back. It ends as gasho-hub closes the socket (0, as gasho-plugin-host stops), or
// as the test closes its end (1: it crashed).
func fakePluginHost(addr string) int {
	hub, err := hubSide()
	if err != nil {
		return 2
	}
	test, err := net.Dial("unix", addr)
	if err != nil {
		return 2
	}
	b, _ := json.Marshal(map[string]any{"type": "fake.args", "args": os.Args[1:]})
	if _, err := test.Write(append(b, '\n')); err != nil {
		return 2
	}
	ended := make(chan int, 2)
	go func() {
		_, _ = io.Copy(test, hub)
		ended <- 0
	}()
	go func() {
		_, _ = io.Copy(hub, test)
		ended <- 1
	}()
	code := <-ended
	if runtime.GOOS == "windows" {
		// A process that ends resets its sockets there: what the test has not read yet would be lost.
		_ = test.(*net.UnixConn).CloseWrite()
		time.Sleep(200 * time.Millisecond)
	}
	return code
}

// hostT is where the fake gasho-plugin-hosts of a relay connect.
type hostT struct {
	t     *testing.T
	addr  string
	conns chan *hostConn
}

// hostConn is one gasho-plugin-host gasho-hub started.
type hostConn struct {
	t    *testing.T
	c    net.Conn
	r    *bufio.Reader
	args []string
}

func newHostT(t *testing.T) *hostT {
	t.Helper()
	// Short: a Unix socket's path has at most 104 bytes on macOS.
	dir, err := os.MkdirTemp("", "ph")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	addr := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	h := &hostT{t: t, addr: addr, conns: make(chan *hostConn, 16)}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			hc := &hostConn{t: t, c: c, r: bufio.NewReaderSize(c, 1<<20)}
			first := hc.next("fake.args")
			for _, a := range first["args"].([]any) {
				hc.args = append(hc.args, a.(string))
			}
			t.Cleanup(func() { c.Close() })
			h.conns <- hc
		}
	}()
	return h
}

// source is how the relay starts the fake gasho-plugin-host, with its folders in dir.
func (h *hostT) source(dir string) *relay.PluginHost {
	exe, err := os.Executable()
	if err != nil {
		h.t.Fatal(err)
	}
	return &relay.PluginHost{
		Path: exe, Env: append(os.Environ(), fakeHostEnv+"="+h.addr),
		CacheDir: filepath.Join(dir, "host-cache"), DataDir: filepath.Join(dir, "plugin-data"),
		RestartDelay: 50 * time.Millisecond,
	}
}

// started is the next gasho-plugin-host gasho-hub starts, said hello by it.
func (h *hostT) started() *hostConn {
	h.t.Helper()
	return h.startedOf("2.0")
}

// startedOf is started, by a gasho-plugin-host that serves the plugin API 2 api.
func (h *hostT) startedOf(api string) *hostConn {
	h.t.Helper()
	select {
	case c := <-h.conns:
		c.send(map[string]any{"type": "hello", "version": "1.120.0", "api": api})
		return c
	case <-time.After(10 * time.Second):
		h.t.Fatal("gasho-plugin-host was not started")
		return nil
	}
}

// notStarted: no gasho-plugin-host is started within d.
func (h *hostT) notStarted(d time.Duration) {
	h.t.Helper()
	select {
	case <-h.conns:
		h.t.Fatal("gasho-plugin-host was started")
	case <-time.After(d):
	}
}

func (c *hostConn) send(m any) {
	c.t.Helper()
	b, _ := json.Marshal(m)
	if _, err := c.c.Write(append(b, '\n')); err != nil {
		c.t.Fatal(err)
	}
}

// next is the next line gasho-hub sends of one of the types.
func (c *hostConn) next(types ...string) map[string]any {
	c.t.Helper()
	_ = c.c.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		line, err := c.r.ReadBytes('\n')
		if err != nil {
			c.t.Fatalf("waiting for %s from gasho-hub: %v", strings.Join(types, " or "), err)
		}
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			c.t.Fatalf("not a line of JSON: %q", line)
		}
		if typ, _ := m["type"].(string); slices.Contains(types, typ) {
			return m
		}
	}
}

// ended: gasho-hub closed its end (as it stops gasho-plugin-host).
func (c *hostConn) ended() {
	c.t.Helper()
	_ = c.c.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		if _, err := c.r.ReadBytes('\n'); err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				c.t.Fatal("gasho-plugin-host was not stopped")
			}
			return
		}
	}
}

// crash ends this gasho-plugin-host, as when it crashes.
func (c *hostConn) crash() { c.c.Close() }

// running says the hub parts it was told run (plugin.status).
func (c *hostConn) running(start ...map[string]any) {
	list := []any{}
	for _, s := range start {
		list = append(list, map[string]any{"id": s["plugin"], "sha256": s["sha256"], "state": "running"})
	}
	c.send(map[string]any{"type": "plugin.status", "plugins": list})
}

const (
	rewindHub    = "\x00asm\x0d\x00\x01\x00 the hub part of rewind"
	rewindDaemon = "\x00asm\x0d\x00\x01\x00 the daemon part of rewind"
)

// withHubParts starts the relay with rewind (a hub part, a daemon part, and web.js for the screens before), and plain
// (1.x alone), gasho-plugin-host played by host.
func withHubParts(t *testing.T, tune ...func(*relay.PluginHost)) (*hubT, *hostT, *plugins.Registry) {
	t.Helper()
	return withHubPartsOf(t, "2.0", tune...)
}

// withHubPartsOf is withHubParts, with rewind built for the plugin API 2 api.
func withHubPartsOf(t *testing.T, api string, tune ...func(*relay.PluginHost)) (*hubT, *hostT, *plugins.Registry) {
	t.Helper()
	dir := t.TempDir()
	for id, files := range map[string]map[string]string{
		"rewind": {
			"gasho-plugin.json": `{"id":"rewind","name":"Rewind","version":"1.2.0","api":"1.22","web":{"js":"web.js"},"permissions":["terminal","session.input"],` +
				`"methods":{"list":{"kind":"read","timeoutSeconds":5},"move":{"kind":"write"},"wait":{"kind":"read","timeoutSeconds":1}},` +
				`"settings":{"color":{"label":"色","scope":"server","type":"string","default":"blue"}},` +
				`"wasm":{"api":"` + api + `","hub":"hub.wasm","daemon":"daemon.wasm","permissions":["process"],"settings":{"limit":{"label":"件数","scope":"hub","type":"number","default":20}},` +
				`"contributes":{"page":[{"id":"main","label":"巻き戻し"}],"sessionCategories":[{"id":"sessions","hideSessionTabs":true}]}}}`,
			"web.js": "export default {}", "hub.wasm": rewindHub, "daemon.wasm": rewindDaemon,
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
	if e, ok := registry.Get("rewind"); !ok || e.Revision == nil {
		t.Fatalf("rewind: %+v", e)
	}
	host := newHostT(t)
	src := host.source(dir)
	for _, f := range tune {
		f(src)
	}
	return startWith(t, relay.Sources{Plugins: registry, PluginHost: src}), host, registry
}

// enable turns a plugin on, as a browser does.
func enable(t *testing.T, browser *peer, plugin string, on bool) {
	t.Helper()
	command(t, browser, map[string]any{"type": "plugin.enable", "requestId": "enable-" + plugin, "plugin": plugin, "enabled": on})
}

// command sends a browser's plugin command, which is to be done: the last plugins the browser was told before its
// answer (what it changed goes to every browser first), nil when none.
func command(t *testing.T, browser *peer, msg map[string]any) map[string]any {
	t.Helper()
	browser.send(msg)
	var last map[string]any
	for {
		m := browser.next("plugins", "plugin.result")
		if m["type"] == "plugins" {
			last = m
			continue
		}
		if m["result"].(map[string]any)["ok"] != true {
			t.Fatalf("%v: %v", msg, m)
		}
		return last
	}
}

// hubOf is PluginInfo.hub of plugin in a plugins message (nil when absent).
func hubOf(msg map[string]any, plugin string) map[string]any {
	for _, p := range msg["plugins"].([]any) {
		if info := p.(map[string]any); info["id"] == plugin {
			h, _ := info["hub"].(map[string]any)
			return h
		}
	}
	return nil
}

// infoOf is the PluginInfo of plugin in a plugins message.
func infoOf(t *testing.T, msg map[string]any, plugin string) map[string]any {
	t.Helper()
	for _, p := range msg["plugins"].([]any) {
		if info := p.(map[string]any); info["id"] == plugin {
			return info
		}
	}
	t.Fatalf("no %s in %v", plugin, msg)
	return nil
}

// hubRunning: rewind (enabled, as a plugin is from the start) running in the gasho-plugin-host the relay started: the
// host, and its plugin.start.
func hubRunning(t *testing.T, h *hubT, host *hostT, browser *peer) (*hostConn, map[string]any) {
	t.Helper()
	return hubRunningOf(t, h, host, browser, "2.0")
}

// hubRunningOf is hubRunning, in a gasho-plugin-host that serves the plugin API 2 api.
func hubRunningOf(t *testing.T, h *hubT, host *hostT, browser *peer, api string) (*hostConn, map[string]any) {
	t.Helper()
	c := host.startedOf(api)
	c.next("daemons")
	start := c.next("plugin.start")
	c.running(start)
	for {
		if s := hubOf(browser.next("plugins"), "rewind"); s != nil && s["state"] == "running" {
			return c, start
		}
	}
}

// 1. A plugin with wasm.hub makes gasho-hub start gasho-plugin-host, and its hub part runs.
func TestAHubPartRunsInGashoPluginHost(t *testing.T) {
	h, host, registry := withHubParts(t)
	// rewind is enabled from the start: gasho-plugin-host starts with the relay.
	c := host.started()
	if i := slices.Index(c.args, "--cache-dir"); i < 0 || i+1 >= len(c.args) || !filepath.IsAbs(c.args[i+1]) {
		t.Errorf("arguments: %v", c.args)
	}
	// The working servers first, then the parts to run.
	if d := c.next("daemons", "plugin.start"); d["type"] != "daemons" || asJSON(d["machines"]) != `[]` {
		t.Fatalf("before plugin.start: %v", d)
	}
	start := c.next("plugin.start")
	path, ok := registry.ComponentPath("rewind", shaOf(rewindHub))
	if start["plugin"] != "rewind" || start["version"] != "1.2.0" || start["api"] != "2.0" || start["sha256"] != shaOf(rewindHub) ||
		start["path"] != path || !ok || asJSON(start["settings"]) != `{"limit":20}` || asJSON(start["shared"]) != `{}` {
		t.Errorf("plugin.start: %v (component at %s)", start, path)
	}
	if dataDir, _ := start["dataDir"].(string); !filepath.IsAbs(dataDir) || filepath.Base(dataDir) != "rewind" {
		t.Errorf("dataDir: %v", start["dataDir"])
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != rewindHub {
		t.Errorf("the component at %s: %q, %v", path, b, err)
	}
	// A working server that connects is told.
	w := h.wasmRegistered(wasmVersion)
	for {
		machines := c.next("daemons")["machines"]
		if asJSON(machines) == `[{"id":"`+w.machine+`","name":"ubuntu","online":true,"plugins":{}}]` {
			break
		}
	}
	// It runs: the screens are told.
	c.running(start)
	for {
		info := infoOf(t, w.browser.next("plugins"), "rewind")
		if s, _ := info["hub"].(map[string]any); s != nil && s["state"] == "running" {
			break
		}
	}
	// One that fails says why.
	c.send(map[string]any{"type": "plugin.status", "plugins": []any{map[string]any{"id": "rewind", "sha256": shaOf(rewindHub), "state": "failed", "error": "trap"}}})
	for {
		if s := hubOf(w.browser.next("plugins"), "rewind"); s != nil && s["state"] == "failed" && s["error"] == "trap" {
			break
		}
	}
	// Disabled: its part is stopped, and gasho-plugin-host, which has none left to run.
	command(t, w.browser, map[string]any{"type": "plugin.enable", "requestId": "off", "plugin": "rewind", "enabled": false})
	if m := command(t, w.browser, map[string]any{"type": "plugin.shared", "requestId": "look", "plugin": "rewind", "key": "k", "value": 1}); m == nil || hubOf(m, "rewind") != nil {
		t.Errorf("a plugin disabled: %v", m)
	}
	if s := c.next("plugin.stop"); s["plugin"] != "rewind" {
		t.Errorf("plugin.stop: %v", s)
	}
	c.ended()
	host.notStarted(300 * time.Millisecond)
	// Enabled again: started again.
	enable(t, w.browser, "rewind", true)
	again := host.started()
	again.next("daemons")
	if s := again.next("plugin.start"); s["plugin"] != "rewind" {
		t.Errorf("plugin.start again: %v", s)
	}
}

// 7. With no plugin enabled that has wasm.hub, gasho-plugin-host is not started: it is stopped when the last one is
// disabled, and a plugin without a hub part starts none.
func TestGashoPluginHostIsNotStartedWithoutAPluginWithAHubPart(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, _ := hubRunning(t, h, host, w.browser)

	enable(t, w.browser, "rewind", false)
	if s := c.next("plugin.stop"); s["plugin"] != "rewind" {
		t.Errorf("plugin.stop: %v", s)
	}
	c.ended()
	enable(t, w.browser, "plain", true)
	host.notStarted(500 * time.Millisecond)
	// And the screens are not given the hub part's calls.
	w.browser.send(map[string]any{"type": "plugin.request", "requestId": "r", "plugin": "rewind", "method": "list"})
	if r := w.browser.next("plugin.response"); r["requestId"] != "r" || !strings.Contains(r["error"].(string), "無効") {
		t.Errorf("a call of a hub part disabled: %v", r)
	}
}

// 2. As gasho-plugin-host ends, gasho-hub goes on: the calls under way fail, and it is started again.
func TestWhenGashoPluginHostEndsTheCallsFailAndItIsStartedAgain(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, _ := hubRunning(t, h, host, w.browser)

	w.browser.send(map[string]any{"type": "plugin.request", "requestId": "r1", "plugin": "rewind", "method": "list", "params": map[string]any{"n": 1}})
	c.next("plugin.request")
	c.crash()
	if r := w.browser.next("plugin.response"); r["requestId"] != "r1" || r["error"] == nil || r["result"] != nil {
		t.Errorf("the call under way: %v", r)
	}
	// While it starts again, a call fails at once.
	w.browser.send(map[string]any{"type": "plugin.request", "requestId": "r2", "plugin": "rewind", "method": "list"})
	if r := w.browser.next("plugin.response"); r["requestId"] != "r2" || r["error"] == nil {
		t.Errorf("a call while it is down: %v", r)
	}
	// Started again, told all again.
	again := host.started()
	again.next("daemons")
	start := again.next("plugin.start")
	if start["plugin"] != "rewind" || start["sha256"] != shaOf(rewindHub) {
		t.Errorf("plugin.start again: %v", start)
	}
	again.running(start)
	for {
		if s := hubOf(w.browser.next("plugins"), "rewind"); s != nil && s["state"] == "running" {
			break
		}
	}
	w.browser.send(map[string]any{"type": "plugin.request", "requestId": "r3", "plugin": "rewind", "method": "list"})
	r := again.next("plugin.request")
	again.send(map[string]any{"type": "plugin.response", "requestId": r["requestId"], "result": []any{"a"}})
	if got := w.browser.next("plugin.response"); got["requestId"] != "r3" || asJSON(got["result"]) != `["a"]` {
		t.Errorf("a call once it is back: %v", got)
	}
	// gasho-hub is still there for the rest.
	w.browser.send(map[string]any{"type": "ping"})
	w.browser.next("pong")
}

// 2. A gasho-plugin-host that is there but answers nothing is killed and started again: one that does not say hello
// in time, and one that does not answer a call by its time-out (gasho-plugin-host answers a part's call that takes too
// long itself, docs/plugin-host.md, so no answer by the relay's margin after it means it hangs).
func TestAGashoPluginHostThatAnswersNothingIsKilledAndStartedAgain(t *testing.T) {
	h, host, _ := withHubParts(t, func(p *relay.PluginHost) { p.HelloWait = 300 * time.Millisecond })
	// No hello: killed, and started again.
	select {
	case silent := <-host.conns:
		silent.ended()
	case <-time.After(10 * time.Second):
		t.Fatal("gasho-plugin-host was not started")
	}
	c := host.started()
	c.next("daemons")
	start := c.next("plugin.start")
	w := h.wasmRegistered(wasmVersion)
	c.running(start)
	for {
		if s := hubOf(w.browser.next("plugins"), "rewind"); s != nil && s["state"] == "running" {
			break
		}
	}
	// A call it does not answer by its time-out (1 s and the margin) fails, and it is killed and started again.
	w.browser.send(map[string]any{"type": "plugin.request", "requestId": "w1", "plugin": "rewind", "method": "wait"})
	if r := c.next("plugin.request"); r["timeoutMs"] != float64(1000) {
		t.Errorf("plugin.request: %v", r)
	}
	if r := w.browser.next("plugin.response"); r["requestId"] != "w1" || r["error"] == nil {
		t.Errorf("a call not answered: %v", r)
	}
	c.ended()
	again := host.started()
	again.next("daemons")
	if s := again.next("plugin.start"); s["plugin"] != "rewind" {
		t.Errorf("plugin.start again: %v", s)
	}
}

// hubScreen is a screen that says neither a version of gasho-web nor the Beta features (features without beta, as
// Gasho.Web's and Gasho.GPUI's since 4rtofl/Gasho.Epic#1016), and not plugin.views either.
func (h *hubT) hubScreen(cookie string) *peer {
	h.t.Helper()
	p, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		h.t.Fatal(err)
	}
	p.next("snapshot")
	p.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}})
	return p
}

// 3. A screen's call of a method of the hub part, and its asks for the tree of a page, reach gasho-plugin-host, and
// the answers and the trees come back.
func TestAScreenCallsAHubPartsMethodAndHasItsPagesTree(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, _ := hubRunning(t, h, host, w.browser)

	w.browser.send(map[string]any{"type": "plugin.request", "requestId": "r1", "plugin": "rewind", "method": "list", "params": map[string]any{"n": 2}})
	r := c.next("plugin.request")
	if r["plugin"] != "rewind" || r["method"] != "list" || asJSON(r["params"]) != `{"n":2}` || r["caller"] != "app" ||
		r["timeoutMs"] != float64(5000) || r["write"] != nil || r["requestId"] == "r1" {
		t.Errorf("plugin.request: %v", r)
	}
	c.send(map[string]any{"type": "plugin.response", "requestId": r["requestId"], "result": map[string]any{"items": []any{1, 2}}})
	if got := w.browser.next("plugin.response"); got["requestId"] != "r1" || asJSON(got["result"]) != `{"items":[1,2]}` {
		t.Errorf("plugin.response: %v", got)
	}
	// A write method is recorded; an error of the part is said.
	w.browser.send(map[string]any{"type": "plugin.request", "requestId": "r2", "plugin": "rewind", "method": "move", "summary": "並べ替え"})
	r = c.next("plugin.request")
	if r["write"] != true || r["timeoutMs"] != float64(plugins.DefaultTimeoutSeconds*1000) {
		t.Errorf("a write method: %v", r)
	}
	if e := w.browser.next("event")["event"].(map[string]any); !strings.Contains(e["summary"].(string), "並べ替え") {
		t.Errorf("the operations log: %v", e)
	}
	c.send(map[string]any{"type": "plugin.response", "requestId": r["requestId"], "error": "できません"})
	if got := w.browser.next("plugin.response"); got["requestId"] != "r2" || got["error"] != "できません" {
		t.Errorf("an error: %v", got)
	}
	// A method gasho-plugin.json does not name is not sent.
	w.browser.send(map[string]any{"type": "plugin.request", "requestId": "r3", "plugin": "rewind", "method": "nope"})
	if got := w.browser.next("plugin.response"); got["requestId"] != "r3" || !strings.Contains(got["error"].(string), "nope") {
		t.Errorf("an unknown method: %v", got)
	}

	// The tree of a page: without machine, the hub part's.
	w.browser.send(map[string]any{"type": "plugin.view.render", "requestId": "v1", "plugin": "rewind", "instance": "page-1",
		"view": map[string]any{"slot": "page", "id": "main"}})
	v := c.next("plugin.view.render")
	if v["plugin"] != "rewind" || v["instance"] == "page-1" || v["instance"] == "" || v["requestId"] == "v1" ||
		asJSON(v["view"]) != `{"id":"main","slot":"page"}` || v["machine"] != nil {
		t.Fatalf("plugin.view.render: %v", v)
	}
	tree := `{"revision":1,"nodes":[{"text":{"content":"一覧"}}],"z":null}`
	c.send(json.RawMessage(`{"type":"plugin.view.tree","requestId":` + asJSON(v["requestId"]) + `,"revision":1,"tree":` + tree + `}`))
	if got := w.browser.raw("plugin.view.tree"); !strings.Contains(got, `"tree":`+tree) || !strings.Contains(got, `"requestId":"v1"`) {
		t.Errorf("the tree: %s", got)
	}
	// What the person does goes to it, and its word to draw the page again comes to this screen, without machine.
	w.browser.send(map[string]any{"type": "plugin.view.event", "requestId": "e1", "plugin": "rewind", "instance": "page-1",
		"event": map[string]any{"action": "open", "key": "row-1"}})
	e := c.next("plugin.view.event")
	if e["instance"] != v["instance"] || asJSON(e["event"]) != `{"action":"open","key":"row-1"}` {
		t.Errorf("plugin.view.event: %v", e)
	}
	c.send(map[string]any{"type": "plugin.view.result", "requestId": e["requestId"], "screen": []any{map[string]any{"toast": "ok"}}})
	if got := w.browser.next("plugin.view.result"); got["requestId"] != "e1" || asJSON(got["screen"]) != `[{"toast":"ok"}]` {
		t.Errorf("plugin.view.result: %v", got)
	}
	c.send(map[string]any{"type": "plugin.view.invalidate", "plugin": "rewind", "instance": v["instance"]})
	if got := w.browser.next("plugin.view.invalidate"); got["plugin"] != "rewind" || got["instance"] != "page-1" || got["machine"] != nil {
		t.Errorf("plugin.view.invalidate: %v", got)
	}
	c.send(map[string]any{"type": "plugin.view.refresh", "plugin": "rewind"})
	if got := w.browser.next("plugin.view.refresh"); got["plugin"] != "rewind" || got["machine"] != nil {
		t.Errorf("plugin.view.refresh: %v", got)
	}
	// The contributions to the sidebar's lists.
	w.browser.send(map[string]any{"type": "plugin.view.contributions", "requestId": "c1", "plugin": "rewind", "place": "session-categories", "app": map[string]any{"name": "web"}})
	k := c.next("plugin.view.contributions")
	if k["place"] != "session-categories" || k["machine"] != nil {
		t.Errorf("plugin.view.contributions: %v", k)
	}
	c.send(map[string]any{"type": "plugin.view.tree", "requestId": k["requestId"], "revision": 1, "tree": map[string]any{"nodes": []any{}}})
	if got := w.browser.next("plugin.view.tree"); got["requestId"] != "c1" {
		t.Errorf("the contributions: %v", got)
	}
	// A worktree dropped on a grouping of the sidebar: an event of the place, with no instance nor machine.
	w.browser.send(map[string]any{"type": "plugin.view.event", "requestId": "d1", "plugin": "rewind", "place": "worktree-groupings",
		"worktree": "/w/app", "event": map[string]any{"action": "drop", "key": "group-1"}})
	d := c.next("plugin.view.event")
	if d["place"] != "worktree-groupings" || d["worktree"] != "/w/app" || d["instance"] != nil || asJSON(d["event"]) != `{"action":"drop","key":"group-1"}` {
		t.Errorf("a drop: %v", d)
	}
	c.send(map[string]any{"type": "plugin.view.result", "requestId": d["requestId"]})
	if got := w.browser.next("plugin.view.result"); got["requestId"] != "d1" || got["error"] != nil {
		t.Errorf("the drop's result: %v", got)
	}
	// The screen closes the page: so is the view in gasho-plugin-host.
	w.browser.send(map[string]any{"type": "plugin.view.close", "plugin": "rewind", "instance": "page-1"})
	if got := c.next("plugin.view.close"); got["instance"] != v["instance"] {
		t.Errorf("plugin.view.close: %v", got)
	}
	// With no working server connected, the hub part still draws its pages: it runs in the Gasho server.
	w.daemon.c.CloseNow()
	for {
		if m := w.browser.next("machine")["machine"].(map[string]any); m["connected"] != true {
			break
		}
	}
	w.browser.send(map[string]any{"type": "plugin.view.render", "requestId": "v2", "plugin": "rewind", "instance": "page-2",
		"view": map[string]any{"slot": "page", "id": "main"}})
	if v := c.next("plugin.view.render"); v["plugin"] != "rewind" || v["machine"] != nil {
		t.Errorf("with no working server: %v", v)
	}
	// A screen that says no beta, no version and no plugin.views has them too, with no working server: gasho-hub tells
	// no screen apart (one that does not know the views sends none). Its method calls too.
	screen := h.hubScreen(w.cookie)
	screen.send(map[string]any{"type": "plugin.view.render", "requestId": "g1", "plugin": "rewind", "instance": "page-3",
		"view": map[string]any{"slot": "page", "id": "main"}})
	v = c.next("plugin.view.render")
	if v["plugin"] != "rewind" || v["machine"] != nil {
		t.Errorf("a screen that says no beta: %v", v)
	}
	c.send(map[string]any{"type": "plugin.view.tree", "requestId": v["requestId"], "revision": 1, "tree": map[string]any{"root": 0}})
	if got := screen.next("plugin.view.tree"); got["requestId"] != "g1" || got["error"] != nil || asJSON(got["tree"]) != `{"root":0}` {
		t.Errorf("the tree to a screen that says no beta: %v", got)
	}
	screen.send(map[string]any{"type": "plugin.request", "requestId": "g2", "plugin": "rewind", "method": "list"})
	r = c.next("plugin.request")
	c.send(map[string]any{"type": "plugin.response", "requestId": r["requestId"], "result": []any{"b"}})
	if got := screen.next("plugin.response"); got["requestId"] != "g2" || asJSON(got["result"]) != `["b"]` {
		t.Errorf("a call of a screen that says no beta: %v", got)
	}
}

// A hub part that ended and runs again in the same gasho-plugin-host, or another version of it that takes its place,
// has none of the views the one before drew: the pages that show them are told to draw them again, once (conditions 1
// and 4 of 4rtofl/Gasho.Hub#390).
func TestTheViewsOfAHubPartThatRunsAgainAreDrawnAgain(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, start := hubRunning(t, h, host, w.browser)
	w.browser.send(map[string]any{"type": "plugin.view.render", "requestId": "v1", "plugin": "rewind", "instance": "page-1",
		"view": map[string]any{"slot": "page", "id": "main"}})
	c.next("plugin.view.render")
	// A view of its daemon part, which goes on running.
	w.daemon.send(map[string]any{"type": "plugin.status", "api": "1.31", "wasmApi": "2.0", "plugins": []any{
		map[string]any{"id": "rewind", "state": "running", "sha256": shaOf(rewindDaemon)},
	}})
	redrawn(t, w.browser, "rewind", w.daemon.send)
	openViewOf(t, w, w.browser, "rewind", "v2", "page-2")

	const view = "rewind/<nil>/page-1"
	for _, s := range []struct{ what, state, sha256, redrawn string }{
		{"the same plugin.status", "running", start["sha256"].(string), ""},
		{"it ended", "failed", start["sha256"].(string), ""},
		{"it starts", "stopped", start["sha256"].(string), ""},
		{"it runs again", "running", start["sha256"].(string), view},
		{"the same plugin.status after", "running", start["sha256"].(string), ""},
		{"another version in its place", "running", shaOf("another version"), view},
	} {
		c.send(map[string]any{"type": "plugin.status", "plugins": []any{
			map[string]any{"id": "rewind", "state": s.state, "sha256": s.sha256},
		}})
		if got := redrawn(t, w.browser, "rewind", c.send); got != s.redrawn {
			t.Errorf("%s: drawn again: %q, not %q", s.what, got, s.redrawn)
		}
	}
}

// 4. The hub part's daemons.call reaches the daemon part on the working server it names, and its answer comes back; a
// working server not connected fails, and one whose gasho-daemon does not take the caller (canTakePluginCaller).
func TestAHubPartCallsADaemonPartThroughDaemonsCall(t *testing.T) {
	h, host, registry := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, _ := hubRunning(t, h, host, w.browser)
	rewind, _ := registry.Get("rewind")
	// The daemon part runs there: the hub part is told.
	w.daemon.send(map[string]any{"type": "plugin.status", "api": "1.31", "wasmApi": "2.0", "plugins": []any{
		map[string]any{"id": "rewind", "state": "running", "hash": rewind.Revision.Hash, "sha256": shaOf(rewindDaemon)},
	}})
	for {
		d := c.next("daemons")
		if asJSON(d["machines"]) == `[{"id":"`+w.machine+`","name":"ubuntu","online":true,"plugins":{"rewind":"1.2.0"}}]` {
			break
		}
	}

	// A gasho-daemon that does not say it takes the caller (canTakePluginCaller) would run the call as the app's: it is
	// not sent one (docs/compatibility.md).
	c.send(map[string]any{"type": "daemons.call", "requestId": "d0", "plugin": "rewind", "machine": w.machine, "method": "list"})
	if got := c.next("daemons.result"); got["requestId"] != "d0" || got["error"] != "この working server の gasho-daemon は古いため、hub の part からは呼べません。" {
		t.Errorf("a gasho-daemon without canTakePluginCaller: %v", got)
	}
	w.daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canTakePluginCaller": true})
	// MachineInfo says it too (after what the screen was told of plugin.status).
	for w.browser.next("machine")["machine"].(map[string]any)["canTakePluginCaller"] != true {
	}

	c.send(map[string]any{"type": "daemons.call", "requestId": "d1", "plugin": "rewind", "machine": w.machine, "method": "list", "params": map[string]any{"q": "x"}})
	r := w.daemon.next("plugin.request")
	if r["requestId"] == "d0" {
		t.Errorf("the call refused was sent: %v", r)
	}
	if r["plugin"] != "rewind" || r["method"] != "list" || r["caller"] != "hub" || asJSON(r["params"]) != `{"q":"x"}` ||
		r["timeoutMs"] != float64(5000) || r["requestId"] == "d1" {
		t.Errorf("plugin.request: %v", r)
	}
	w.daemon.send(map[string]any{"type": "plugin.response", "requestId": r["requestId"], "result": map[string]any{"sessions": 3}})
	if got := c.next("daemons.result"); got["requestId"] != "d1" || asJSON(got["result"]) != `{"sessions":3}` || got["error"] != nil {
		t.Errorf("daemons.result: %v", got)
	}
	// An error of the daemon part is said.
	c.send(map[string]any{"type": "daemons.call", "requestId": "d2", "plugin": "rewind", "machine": w.machine, "method": "list"})
	r = w.daemon.next("plugin.request")
	w.daemon.send(map[string]any{"type": "plugin.response", "requestId": r["requestId"], "error": "だめ"})
	if got := c.next("daemons.result"); got["requestId"] != "d2" || got["error"] != "だめ" {
		t.Errorf("an error: %v", got)
	}
	// A working server not known, and one gone.
	c.send(map[string]any{"type": "daemons.call", "requestId": "d3", "plugin": "rewind", "machine": "nowhere", "method": "list"})
	if got := c.next("daemons.result"); got["requestId"] != "d3" || got["error"] == nil {
		t.Errorf("a working server not known: %v", got)
	}
	c.send(map[string]any{"type": "daemons.call", "requestId": "d4", "plugin": "rewind", "machine": w.machine, "method": "list"})
	w.daemon.next("plugin.request")
	w.daemon.c.CloseNow()
	if got := c.next("daemons.result"); got["requestId"] != "d4" || got["error"] == nil {
		t.Errorf("a call under way as the working server goes: %v", got)
	}
	for {
		d := c.next("daemons")
		if asJSON(d["machines"]) == `[{"id":"`+w.machine+`","name":"ubuntu","online":false,"plugins":{}}]` {
			break
		}
	}
	c.send(map[string]any{"type": "daemons.call", "requestId": "d5", "plugin": "rewind", "machine": w.machine, "method": "list"})
	if got := c.next("daemons.result"); got["requestId"] != "d5" || !strings.Contains(got["error"].(string), "オフライン") {
		t.Errorf("a working server offline: %v", got)
	}
	// A plugin other than its own is not called.
	c.send(map[string]any{"type": "daemons.call", "requestId": "d6", "plugin": "plain", "machine": w.machine, "method": "list"})
	if got := c.next("daemons.result"); got["requestId"] != "d6" || got["error"] == nil {
		t.Errorf("another plugin: %v", got)
	}
}

// The hub part is told the sessions of all working servers, the one used last first, and the worktrees the sidebar of
// plugin API 1 lists (SessionListContext.worktrees): those of Gasho's sessions, the one used last first, then the other
// worktrees of the repositories registered with each working server.
func TestAHubPartIsToldTheSessionsAndWorktreesOfAllWorkingServers(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, _ := hubRunning(t, h, host, w.browser)
	app := map[string]any{"path": "/r/app-wt", "repo": "/r/app", "branch": "feat/1-x"}
	lib := map[string]any{"path": "/r/lib", "repo": "/r/lib", "branch": "main"}
	w.daemon.send(map[string]any{"type": "repos", "repos": []any{
		map[string]any{"path": "/r/app", "github": map[string]any{"owner": "o", "name": "app"}, "worktrees": []any{
			map[string]any{"path": "/r/app", "branch": "main"}, map[string]any{"path": "/r/app-wt", "branch": "feat/1-x"},
		}},
	}})
	w.daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		map[string]any{"sessionId": "s1", "cwd": "/r/app-wt", "status": "idle", "rcMode": "off", "prLinks": []any{}, "name": "一つめ",
			"managed": true, "gitBranch": "feat/1-x", "github": map[string]any{"owner": "o", "name": "app"}, "worktree": app,
			"startedAt": 10, "lastActivityAt": 100, "costUSD": 1.5},
		map[string]any{"sessionId": "s2", "cwd": "/r/app-wt/sub", "status": "busy", "rcMode": "off", "prLinks": []any{}, "agent": "codex",
			"managed": true, "worktree": app, "startedAt": 20},
		map[string]any{"sessionId": "s3", "cwd": "/r/lib", "status": "idle", "rcMode": "off", "prLinks": []any{}, "managed": true,
			"worktree": lib, "startedAt": 30, "lastActivityAt": 300},
		// Not Gasho's: listed among the sessions, in no worktree.
		map[string]any{"sessionId": "s4", "cwd": "/tmp", "status": "idle", "rcMode": "off", "prLinks": []any{}, "startedAt": 5},
	}})
	m := w.machine
	for {
		d := c.next("daemons")
		sessions, _ := d["sessions"].([]any)
		if len(sessions) != 4 {
			continue
		}
		ids := []string{}
		for _, s := range sessions {
			ids = append(ids, s.(map[string]any)["sessionId"].(string))
		}
		if strings.Join(ids, " ") != "s3 s1 s2 s4" {
			t.Errorf("the sessions' order: %v", ids)
		}
		if asJSON(sessions[1]) != `{"cwd":"/r/app-wt","gitBranch":"feat/1-x","github":{"name":"app","owner":"o"},"machine":"`+m+`","managed":true,"name":"一つめ","sessionId":"s1","status":"idle"}` ||
			asJSON(sessions[2]) != `{"agent":"codex","cwd":"/r/app-wt/sub","machine":"`+m+`","managed":true,"sessionId":"s2","status":"busy"}` {
			t.Errorf("sessions: %v", sessions)
		}
		want := `[{"branch":"main","machine":"` + m + `","path":"/r/lib","repo":"/r/lib","sessions":["s3"]},` +
			`{"branch":"feat/1-x","github":{"name":"app","owner":"o"},"machine":"` + m + `","path":"/r/app-wt","repo":"/r/app","sessions":["s1","s2"]},` +
			`{"branch":"main","github":{"name":"app","owner":"o"},"machine":"` + m + `","path":"/r/app","repo":"/r/app","sessions":[]}]`
		if got := asJSON(d["worktrees"]); got != want {
			t.Errorf("worktrees:\n%s\nnot\n%s", got, want)
		}
		break
	}
}

// 5. The daemon part's hub.call reaches the hub part, and its answer comes back.
func TestADaemonPartCallsTheHubPartThroughHubCall(t *testing.T) {
	h, host, _ := withHubParts(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	cookie := strings.Split(headers.Get("Set-Cookie"), ";")[0]
	browser := h.wasmPage(cookie, wasmVersion)
	daemon, _ := h.dial("/ws/daemon", nil)
	machine := m["deviceId"].(string)
	daemon.send(map[string]any{"type": "hello", "machineId": machine, "token": m["token"], "daemonVersion": wasmVersion})
	daemon.next("welcome")
	// It says it relays hub.call.
	if f := daemon.next("hub.features"); !slices.Contains(f["features"].([]any), any("plugin.hub")) {
		t.Errorf("hub.features: %v", f)
	}
	c, _ := hubRunning(t, h, host, browser)

	daemon.send(map[string]any{"type": "plugin.hub.call", "requestId": "h1", "plugin": "rewind", "method": "list", "params": map[string]any{"from": "daemon"}})
	r := c.next("plugin.request")
	if r["caller"] != "daemon" || r["machine"] != machine || r["method"] != "list" || asJSON(r["params"]) != `{"from":"daemon"}` ||
		r["timeoutMs"] != float64(5000) || r["requestId"] == "h1" {
		t.Errorf("plugin.request: %v", r)
	}
	c.send(map[string]any{"type": "plugin.response", "requestId": r["requestId"], "result": "from the hub"})
	if got := daemon.next("plugin.hub.result"); got["requestId"] != "h1" || got["result"] != "from the hub" || got["error"] != nil {
		t.Errorf("plugin.hub.result: %v", got)
	}
	// An unknown method, a plugin without a hub part, and a hub part that is not running fail.
	daemon.send(map[string]any{"type": "plugin.hub.call", "requestId": "h2", "plugin": "rewind", "method": "nope"})
	if got := daemon.next("plugin.hub.result"); got["requestId"] != "h2" || got["error"] == nil {
		t.Errorf("an unknown method: %v", got)
	}
	daemon.send(map[string]any{"type": "plugin.hub.call", "requestId": "h3", "plugin": "plain", "method": "list"})
	if got := daemon.next("plugin.hub.result"); got["requestId"] != "h3" || got["error"] == nil {
		t.Errorf("a plugin without a hub part: %v", got)
	}
	daemon.send(map[string]any{"type": "plugin.hub.call", "requestId": "h4", "plugin": "rewind", "method": "list"})
	c.next("plugin.request")
	c.crash()
	if got := daemon.next("plugin.hub.result"); got["requestId"] != "h4" || got["error"] == nil {
		t.Errorf("a call as gasho-plugin-host ends: %v", got)
	}
}

// 6. A setting of scope hub, saved, goes to the hub part (plugin.settings: lifecycle.changed("settings")); one of
// scope server does not.
func TestASettingOfScopeHubGoesToTheHubPart(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, start := hubRunning(t, h, host, w.browser)
	if asJSON(start["settings"]) != `{"limit":20}` {
		t.Errorf("the settings it starts with: %v", start["settings"])
	}
	m := command(t, w.browser, map[string]any{"type": "plugin.setting", "requestId": "s1", "plugin": "rewind", "key": "limit", "value": 50})
	if s := c.next("plugin.settings"); s["plugin"] != "rewind" || asJSON(s["settings"]) != `{"limit":50}` {
		t.Errorf("plugin.settings: %v", s)
	}
	if m == nil || asJSON(infoOf(t, m, "rewind")["values"]) != `{"color":"blue","limit":50}` {
		t.Errorf("values: %v", m)
	}
	// A value that does not fit is refused.
	w.browser.send(map[string]any{"type": "plugin.setting", "requestId": "s2", "plugin": "rewind", "key": "limit", "value": "many"})
	if r := w.browser.next("plugin.result"); r["result"].(map[string]any)["ok"] != false {
		t.Errorf("a value that does not fit: %v", r)
	}
	// A setting of scope server is not the hub part's.
	w.browser.send(map[string]any{"type": "plugin.setting", "requestId": "s3", "plugin": "rewind", "key": "color", "value": "red"})
	w.browser.next("plugin.result")
	w.browser.send(map[string]any{"type": "plugin.shared", "requestId": "s4", "plugin": "rewind", "key": "order", "value": []any{"b", "a"}})
	w.browser.next("plugin.result")
	// The next it hears is the shared value, not a change of its settings.
	if m := c.next("plugin.settings", "plugin.shared"); m["type"] != "plugin.shared" || m["key"] != "order" || asJSON(m["value"]) != `["b","a"]` {
		t.Errorf("after a setting of scope server: %v", m)
	}
	// Its plugin.shared.set is kept for every screen.
	c.send(map[string]any{"type": "plugin.shared.set", "requestId": "x1", "plugin": "rewind", "key": "last", "value": 7})
	if r := c.next("plugin.shared.result"); r["requestId"] != "x1" || r["error"] != nil {
		t.Errorf("plugin.shared.result: %v", r)
	}
	for {
		info := infoOf(t, w.browser.next("plugins"), "rewind")
		if asJSON(info["shared"]) == `{"last":7,"order":["b","a"]}` {
			break
		}
	}
}

// A value a hub part sets that hub.db cannot keep is answered with why, not as kept (4rtofl/Gasho.Epic#1481).
func TestAValueOfAHubPartThatHubDbCannotKeepIsAnsweredWithWhy(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	c, _ := hubRunning(t, h, host, w.browser)
	set := map[string]any{"type": "plugin.shared.set", "requestId": "x1", "plugin": "rewind", "key": "last", "value": 7}
	for _, fail := range []bool{true, false} {
		h.failWritesOf(fail, "plugin_shared")
		c.send(set)
		r := c.next("plugin.shared.result")
		if r["requestId"] != "x1" || isNotSaved(r["error"], "プラグインの共有の値") != fail || (r["error"] != nil) != fail {
			t.Fatalf("hub.db fails: %v: %v", fail, r)
		}
		want := `{"last":7}`
		if fail {
			want = `{}`
		}
		if got := infoOf(t, h.browserOfSnapshot(w.cookie), "rewind")["shared"]; asJSON(got) != want {
			t.Fatalf("hub.db fails: %v: kept %v", fail, got)
		}
	}
}

// A browser's change of a plugin that hub.db cannot keep is answered with why, not left unanswered (the screen told of a
// time-out; 4rtofl/Gasho.Epic#1481): nothing of it is kept, and no one is told of a change.
func TestAChangeOfAPluginThatHubDbCannotKeepIsAnsweredWithWhy(t *testing.T) {
	h, host, _ := withHubParts(t)
	w := h.wasmRegistered(wasmVersion)
	hubRunning(t, h, host, w.browser)
	tables := []string{"plugins", "plugin_settings", "plugin_shared"}
	changes := []struct {
		what string
		msg  map[string]any
	}{
		{"プラグインの設定", map[string]any{"type": "plugin.setting", "key": "limit", "value": 50}},
		{"プラグインの共有の値", map[string]any{"type": "plugin.shared", "key": "order", "value": []any{"b", "a"}}},
		{"プラグインの有効・無効", map[string]any{"type": "plugin.enable", "enabled": false}},
	}
	h.failWritesOf(true, tables...)
	for _, ch := range changes {
		rid := ch.msg["type"].(string)
		ch.msg["requestId"], ch.msg["plugin"] = rid, "rewind"
		w.browser.send(ch.msg)
		r := w.browser.next("plugin.result", "plugins", "event")
		if r["type"] != "plugin.result" || r["requestId"] != rid {
			t.Fatalf("%s: %v", rid, r)
		}
		if got := r["result"].(map[string]any); got["ok"] != false || !isNotSaved(got["error"], ch.what) {
			t.Fatalf("%s: %v", rid, got)
		}
	}
	info := infoOf(t, h.browserOfSnapshot(w.cookie), "rewind")
	if info["enabled"] != true || asJSON(info["values"]) != `{"color":"blue","limit":20}` || asJSON(info["shared"]) != `{}` {
		t.Fatalf("kept: %v", info)
	}

	// Once hub.db is written again, the same are kept.
	h.failWritesOf(false, tables...)
	for _, ch := range changes {
		command(t, w.browser, ch.msg)
	}
	info = infoOf(t, h.browserOfSnapshot(w.cookie), "rewind")
	if info["enabled"] != false || asJSON(info["values"]) != `{"color":"blue","limit":50}` || asJSON(info["shared"]) != `{"order":["b","a"]}` {
		t.Fatalf("kept, again: %v", info)
	}
}

// A change of a plugin that takes more than one write is kept whole or not at all: a theme enabled with the one it takes
// the place of still enabled, or a value of Worktree Status whose headings were not moved, would not be what the browser
// is answered with.
func TestAChangeOfAPluginThatHubDbCannotKeepWholeIsNotKept(t *testing.T) {
	theme := func(id string) string {
		return `{"id":"` + id + `","name":"` + id + `","version":"1.0.0","api":"1.6","theme":{"background":"#000"}}`
	}
	h := withManifests(t, map[string]string{"worktree-status": worktreeStatus, "ayu": theme("ayu"), "light": theme("light")})
	_, _, browser, cookie := h.registered("1.24.0")
	enable(t, browser, "light", false)
	refused := func(what string, msg map[string]any) {
		t.Helper()
		msg["requestId"] = "r"
		browser.send(msg)
		r := browser.next("plugin.result", "plugins", "event", "server")
		if got, _ := r["result"].(map[string]any); r["type"] != "plugin.result" || got["ok"] != false || !isNotSaved(got["error"], what) {
			t.Fatalf("%v: %v", msg, r)
		}
	}

	if _, err := db.Unprepared(h.ctx, "CREATE TRIGGER fail_ayu BEFORE INSERT ON plugins WHEN NEW.id = 'ayu' BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END"); err != nil {
		t.Fatal(err)
	}
	refused("プラグインの有効・無効", map[string]any{"type": "plugin.enable", "plugin": "light", "enabled": true})
	h.failWritesOf(true, "headings")
	refused("プラグインの共有の値", map[string]any{"type": "plugin.shared", "plugin": "worktree-status", "key": "headings", "value": []any{heading("h-x", "完了")}})

	snapshot := h.browserOfSnapshot(cookie)
	if infoOf(t, snapshot, "light")["enabled"] != false || infoOf(t, snapshot, "ayu")["enabled"] != true {
		t.Errorf("the themes: %v", snapshot["plugins"])
	}
	if got := infoOf(t, snapshot, "worktree-status")["shared"]; asJSON(got) != `{}` {
		t.Errorf("the plugin's values: %v", got)
	}
}
