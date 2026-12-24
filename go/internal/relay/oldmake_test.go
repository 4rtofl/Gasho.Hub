// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
)

// The plugins of the old make (web.js, daemon.js) through the relay (4rtofl/Gasho.Hub#408, 4rtofl/Gasho.Epic#1702).

const oldNotRun = "このプラグインは古い作り（web.js・daemon.js）なので、動かせません。新しいバージョンに更新してください。"

// addOldMake installs stale, of the old make: it has components, of a hub part and a daemon part, that draw nothing. Its
// folder, and the file its hub part left in its data folder.
func addOldMake(t *testing.T, registry *plugins.Registry) (string, string) {
	t.Helper()
	folder := filepath.Join(registry.Dir, "stale")
	kept := filepath.Join(filepath.Dir(registry.Dir), "plugin-data", "stale", "kept.json")
	for file, data := range map[string]string{
		filepath.Join(folder, "gasho-plugin.json"): `{"id":"stale","name":"Stale","version":"1.2.0","api":"1.22","web":{"js":"web.js"},"daemon":{"js":"daemon.js"},` +
			`"permissions":["terminal"],"methods":{"list":{"kind":"read"}},"wasm":{"api":"2.0","hub":"hub.wasm","daemon":"daemon.wasm"}}`,
		filepath.Join(folder, "web.js"): "export default {}", filepath.Join(folder, "daemon.js"): "module.exports = {}",
		filepath.Join(folder, "hub.wasm"): "\x00asm stale hub", filepath.Join(folder, "daemon.wasm"): "\x00asm stale daemon",
		kept: `{"a":1}`,
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	registry.Scan()
	return folder, kept
}

// Conditions 2, 3 and 4: neither gasho-plugin-host nor a gasho-daemon is told of a plugin of the old make; what asks for
// it is told why; it is turned off and on, and what it kept in its data folder stays. The others go on.
func TestAPluginOfTheOldMakeRunsNowhereAndTheOthersGoOn(t *testing.T) {
	h, host, registry := withHubParts(t)
	_, kept := addOldMake(t, registry)
	w := h.wasmRegistered(wasmVersion)
	if e := entryOf(t, w.told, "stale"); e != nil {
		t.Errorf("a gasho-daemon is told: %v", e)
	}
	if entryOf(t, w.told, "rewind") == nil {
		t.Errorf("rewind is not told: %v", w.told)
	}
	c := host.startedOf("2.2")
	start := c.next("plugin.start")
	if start["plugin"] != "rewind" {
		t.Errorf("gasho-plugin-host is told: %v", start)
	}
	c.running(start)
	w.runs(t, w.browser, "2.2")

	if info := infoOf(t, h.browserOfSnapshot(w.cookie), "stale"); info["error"] != oldNotRun || info["hub"] != nil || info["daemon"] != nil {
		t.Errorf("in the list: %v", info)
	}
	for what, ask := range map[string]map[string]any{
		"plugin.response":  {"type": "plugin.request", "machine": w.machine, "method": "list"},
		"plugin.view.tree": {"type": "plugin.view.render", "machine": w.machine, "instance": "i1", "view": map[string]any{"slot": "page", "id": "main"}},
	} {
		ask["plugin"], ask["requestId"] = "stale", what
		w.browser.send(ask)
		if got := w.browser.next(what); got["error"] != oldNotRun {
			t.Errorf("%s: %v", what, got)
		}
	}
	for _, on := range []bool{false, true} {
		enable(t, w.browser, "stale", on)
		if info := infoOf(t, h.browserOfSnapshot(w.cookie), "stale"); info["enabled"] != on || info["error"] != oldNotRun {
			t.Errorf("turned %v: %v", on, info)
		}
		if e := entryOf(t, w.daemon.next("plugins"), "stale"); e != nil {
			t.Errorf("turned %v, a gasho-daemon is told: %v", on, e)
		}
	}
	// rewind's daemon part and hub part are drawn, and gasho-plugin-host was told of no other plugin before that.
	openViewOf(t, w, w.browser, "rewind", "r1", "panel")
	w.browser.send(map[string]any{"type": "plugin.view.render", "requestId": "page", "plugin": "rewind", "instance": "page",
		"view": map[string]any{"slot": "page", "id": "main"}})
	if m := c.next("plugin.start", "plugin.view.render"); m["type"] != "plugin.view.render" || m["plugin"] != "rewind" {
		t.Errorf("gasho-plugin-host is told: %v", m)
	}
	if data, err := os.ReadFile(kept); err != nil || string(data) != `{"a":1}` {
		t.Errorf("its data: %q %v", data, err)
	}
}

// Condition 6: a gasho-daemon from before, which asks for the code of a daemon.js and tells its events, stays connected;
// nothing is answered, and no screen hears of it. Its components are drawn as before. One from before the components is
// told to run nothing.
func TestAGashoDaemonThatAsksForDaemonJSStaysConnected(t *testing.T) {
	h, registry := withWasmPlugins(t)
	addOldMake(t, registry)
	older := h.wasmRegistered("1.109.0")
	if got := asJSON(older.told["plugins"]); got != "[]" {
		t.Errorf("one that runs no component is told: %s", got)
	}
	hello, _ := registry.Get("hello")
	for i, w := range []wasmPeers{older, h.wasmRegistered(wasmVersion)} {
		for _, plugin := range []string{"hello", "stale", "nothing"} {
			w.daemon.send(map[string]any{"type": "plugin.code.get", "plugin": plugin, "hash": hello.Revision.Hash})
			w.daemon.send(map[string]any{"type": "plugin.event", "plugin": plugin, "topic": "changed", "data": map[string]any{"n": 1}, "retain": true})
		}
		if i == 0 {
			w.daemon.send(map[string]any{"type": "plugin.status", "api": "1.31", "plugins": []any{}})
			w.browser.next("machine")
		} else {
			w.wasmStatus(t, hello.Revision.Hash)
		}
		w.browser.notSent("plugin.event")
		if i == 1 {
			openView(t, w, w.browser, "r1", "i1")
		}
		daemonNotSent(t, w.daemon, "plugin.code")
		snapshot := h.browserOfSnapshot(w.cookie)
		if events, ok := snapshot["pluginEvents"]; ok {
			t.Errorf("a screen that connects is told: %v", events)
		}
		if info := infoOf(t, snapshot, "hello"); info["web"] != nil || info["error"] != nil {
			t.Errorf("hello: %v", info)
		}
	}
}

// Condition 7: a screen from before that reads the web.js of a plugin, of the old make or not, is answered 404, and the
// rest of it goes on; one that is not registered, 401 as before.
func TestTheWebJSOfAPluginIsNotFound(t *testing.T) {
	h, registry := withWasmPlugins(t)
	addOldMake(t, registry)
	w := h.wasmRegistered(wasmVersion)
	hello, _ := registry.Get("hello")
	for _, path := range []string{
		"/plugins/hello/" + hello.Revision.Hash + "/web.js", "/plugins/hello/" + hello.Revision.Hash + "/gasho-plugin.json",
		"/plugins/hello/0123456789abcdef/web.js", "/plugins/stale/0123456789abcdef/web.css", "/plugins/nothing/0123456789abcdef/web.js",
	} {
		if code, body := h.get(path, map[string]string{"Cookie": w.cookie}); code != 404 || body != "not found" {
			t.Errorf("%s: %d %q", path, code, body)
		}
		for name, headers := range map[string]map[string]string{
			"no one": nil, "a gasho-daemon": {"Authorization": "Bearer " + w.machine + "." + w.token},
		} {
			if code, _ := h.get(path, headers); code != 401 {
				t.Errorf("%s for %s: %d", path, name, code)
			}
		}
	}
	if code, body := h.get("/plugins/hello/components/"+shaOf(helloAppWasm), map[string]string{"Cookie": w.cookie}); code != 200 || body != helloAppWasm {
		t.Errorf("its component: %d %q", code, body)
	}
	w.browser.notSent("plugin.event")
}
