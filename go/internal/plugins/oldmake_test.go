// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package plugins

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/catalog"
)

// The plugins of the old make (web.js, daemon.js; 4rtofl/Gasho.Hub#408, 4rtofl/Gasho.Epic#1702): those with a web part or
// a daemon part of 1.x whose components draw nothing (gasho-plugin.json `wasm.contributes`).

const (
	oldNotTaken = "このプラグインは古い作り（web.js・daemon.js）なので、この Gasho では使えません。"
	oldNotRun   = "このプラグインは古い作り（web.js・daemon.js）なので、動かせません。新しいバージョンに更新してください。"
)

// oldMake are manifests of the old make, without id, name and version.
var oldMake = map[string]string{
	"web.js":                     `"api":"1.7","web":{"js":"web.js"}`,
	"daemon.js":                  `"api":"1.0","daemon":{"js":"daemon.js"}`,
	"both, with methods":         `"api":"1.16","web":{"js":"web.js","css":"web.css"},"daemon":{"js":"daemon.js"},"methods":{"list":{"kind":"read"}},"permissions":["session.input"]`,
	"a daemon component alone":   `"api":"1.3","web":{"js":"web.js"},"daemon":{"js":"daemon.js"},"wasm":{"api":"2.0","daemon":"daemon.wasm"}`,
	"places with nothing in":     `"api":"1.3","web":{"js":"web.js"},"wasm":{"api":"2.0","daemon":"daemon.wasm","contributes":{"page":[]}}`,
	"a theme beside its web.js":  `"api":"1.6","web":{"js":"web.js"},"theme":{"background":"#000"}`,
	"web.js that is not a shape": `"api":"1.7","web":true`,
}

// notOldMake are those that are not: without parts of 1.x, or with components that draw (session-list-rewind 1.1.0,
// word-meaning 1.2.1), whose parts of 1.x are read past.
var notOldMake = map[string]string{
	"a theme alone":         `"api":"1.6","theme":{"background":"#000"}`,
	"components alone":      `"api":"1.21","wasm":{"api":"2.0","daemon":"daemon.wasm"}`,
	"of the plugin API 2":   `"api":"2.2","wasm":{"api":"2.2","daemon":"daemon.wasm"}`,
	"a hub part that draws": `"api":"1.7","web":{"js":"web.js"},"wasm":{"api":"2.0","hub":"hub.wasm","contributes":{"sessionCategories":[{"id":"sessions"}]}}`,
	"a daemon part that draws": `"api":"1.21","web":{"js":"web.js","css":"web.css"},"daemon":{"js":"daemon.js"},"methods":{"meaning":{"kind":"read"}},` +
		`"wasm":{"api":"2.0","daemon":"daemon.wasm","app":"app.wasm","contributes":{"answerSelection":[{"id":"meaning","parts":["app","daemon"]}]}}`,
	"parts of 1.x with no files": `"api":"1.7","web":{"js":"nothing.js"},"daemon":{"js":"nothing.js"},"wasm":{"api":"2.0","hub":"hub.wasm","contributes":{"page":[{"id":"main"}]}}`,
}

func filesOfMake(id, version, rest string) map[string]string {
	return map[string]string{
		"gasho-plugin.json": fmt.Sprintf(`{"id":%q,"name":"Hello","version":%q,%s}`, id, version, rest),
		"web.js":            "export default {}", "web.css": "body {}", "daemon.js": "module.exports = {}",
		"daemon.wasm": "\x00asm d", "hub.wasm": "\x00asm h", "app.wasm": "\x00asm a",
	}
}

// Conditions 1, 5 and 9: a plugin of the old make is not installed, by the catalog or by its folder, and leaves nothing
// behind; the others are, without their parts of 1.x.
func TestAPluginOfTheOldMakeIsNotInstalledAndTheOthersAre(t *testing.T) {
	ctx := hubDB(t)
	install := func(t *testing.T, rest string) (*Registry, error) {
		t.Helper()
		root := t.TempDir()
		r := NewRegistry(filepath.Join(root, "plugins"), filepath.Join(root, "cache"))
		r.Quiet = true
		gh, put := fakeGh(t)
		data, entry := release(t, "hello", "1.0.0", filesOfMake("hello", "1.0.0", rest))
		put(entry.Release+"/"+entry.File, data)
		b, err := json.Marshal(map[string]any{"plugins": []any{entry}})
		if err != nil {
			t.Fatal(err)
		}
		put("catalog/catalog.json", b)
		m := &Manager{Registry: r, Catalog: catalog.New("o/plugins", gh)}
		m.Catalog.Read(ctx, 0)
		return r, m.Manage(ctx, "plugin.install", "hello", "dev-1", func(map[string]any) {})
	}
	for name, rest := range oldMake {
		t.Run(name, func(t *testing.T) {
			r, err := install(t, rest)
			if err == nil || err.Error() != oldNotTaken {
				t.Errorf("from the catalog: %v", err)
			}
			if left := dirNames(t, r.Dir); len(left) != 0 || len(r.Entries()) != 0 {
				t.Errorf("left: %v %v", left, r.Entries())
			}
			// As `gasho-hub plugin add` reads it.
			dir := filepath.Join(t.TempDir(), "hello")
			write(t, dir, filesOfMake("hello", "1.0.0", rest))
			if _, err := ReadPluginFolder(dir, ""); err == nil || err.Error() != oldNotTaken {
				t.Errorf("its folder: %v", err)
			}
		})
	}
	for name, rest := range notOldMake {
		t.Run(name, func(t *testing.T) {
			r, err := install(t, rest)
			if err != nil {
				t.Fatal(err)
			}
			e, ok := r.Get("hello")
			if !ok || e.Revision == nil || e.Error != "" {
				t.Fatalf("%+v", e)
			}
			if m := e.Revision.Manifest; m.Has("web") || m.Has("daemon") {
				t.Errorf("its parts of 1.x are kept: %s", text(t, m))
			}
			infos, err := Infos(ctx, r.Entries(), nil, nil)
			if err != nil || strings.Contains(string(infos), "web.js") || strings.Contains(string(infos), `"error"`) {
				t.Errorf("browsers are told: %s %v", infos, err)
			}
		})
	}
}

// Conditions 2, 3 and 4: a plugin of the old make that is installed stays in the list, by its name and version, with why
// it does not run; no gasho-daemon is told to run it, whatever components it has. What is kept of it (enabled or not, its
// settings, its shared values) is as it was, and still is once it is updated and runs. The others go on.
func TestAPluginOfTheOldMakeInstalledStaysInTheListAndRunsAgainOnceUpdated(t *testing.T) {
	const settings = `,"settings":{"limit":{"label":"件数","scope":"server","type":"number","default":20}}`
	for name, rest := range oldMake {
		for _, enabled := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, enabled %v", name, enabled), func(t *testing.T) {
				ctx := hubDB(t)
				root := t.TempDir()
				dir := filepath.Join(root, "plugins")
				old := filesOfMake("hello", "1.0.0", rest+settings)
				write(t, filepath.Join(dir, "hello"), old)
				write(t, filepath.Join(dir, "other"), filesOfMake("other", "1.0.0", notOldMake["components alone"]))
				if err := SetEnabled(ctx, "hello", enabled); err != nil {
					t.Fatal(err)
				}
				if err := SetSetting(ctx, "hello", "limit", "50"); err != nil {
					t.Fatal(err)
				}
				if err := SetShared(ctx, "hello", "board", `{"b":1}`); err != nil {
					t.Fatal(err)
				}
				kept := func() string {
					t.Helper()
					out := ""
					for _, q := range []string{
						"SELECT id || enabled FROM plugins WHERE id = 'hello'",
						"SELECT key || value FROM plugin_settings WHERE plugin = 'hello'",
						"SELECT key || value FROM plugin_shared WHERE plugin = 'hello'",
					} {
						rows, err := db.Select[string](ctx, q)
						if err != nil {
							t.Fatal(err)
						}
						out += strings.Join(rows, ",") + ";"
					}
					return out
				}
				before := kept()

				r := NewRegistry(dir, filepath.Join(root, "cache"))
				r.Quiet = true
				r.Scan()
				told := func() map[string]map[string]any {
					t.Helper()
					states := func(e Entry, enabled bool) map[string]DaemonState {
						return map[string]DaemonState{"m1": DaemonStateOf(e, enabled, true, &DaemonStatus{API: "1.31", WasmAPI: "2.2"})}
					}
					raw, err := Infos(ctx, r.Entries(), states, nil)
					if err != nil {
						t.Fatal(err)
					}
					var list []map[string]any
					if err := json.Unmarshal(raw, &list); err != nil {
						t.Fatal(err)
					}
					out := map[string]map[string]any{}
					for _, info := range list {
						out[info["id"].(string)] = info
					}
					return out
				}
				daemons := func() string {
					t.Helper()
					entries, err := DaemonEntries(ctx, r.Entries(), true)
					if err != nil {
						t.Fatal(err)
					}
					ids := []string{}
					for _, e := range entries {
						ids = append(ids, fmt.Sprint(e.(map[string]any)["id"], e.(map[string]any)["run"]))
					}
					return strings.Join(ids, ",")
				}
				info := told()["hello"]
				manifest := info["manifest"].(map[string]any)
				if info["error"] != oldNotRun || manifest["name"] != "Hello" || manifest["version"] != "1.0.0" || info["enabled"] != enabled {
					t.Errorf("in the list: %v", info)
				}
				if text(t, info["values"]) != `{"limit":50}` || text(t, info["shared"]) != `{"board":{"b":1}}` {
					t.Errorf("its values: %v", info)
				}
				for _, key := range []string{"hash", "web", "daemon", "components", "hub"} {
					if info[key] != nil {
						t.Errorf("%s: %v", key, info[key])
					}
				}
				for _, key := range []string{"web", "daemon"} {
					if manifest[key] != nil {
						t.Errorf("manifest.%s: %v", key, manifest[key])
					}
				}
				if other := told()["other"]; other["error"] != nil || other["hash"] == nil {
					t.Errorf("the other: %v", other)
				}
				if got := daemons(); got != "othertrue" {
					t.Errorf("gasho-daemons are told: %s", got)
				}
				// Read again, nothing changed; and its files are its own still.
				generation := r.Generation()
				r.Scan()
				if r.Generation() != generation {
					t.Error("a change is said")
				}
				for rel, data := range old {
					if got, err := os.ReadFile(filepath.Join(dir, "hello", rel)); err != nil || string(got) != data {
						t.Errorf("%s: %q %v", rel, got, err)
					}
				}

				// Updated from the catalog, only to a newer version.
				gh, put := fakeGh(t)
				m := &Manager{Registry: r}
				update := func(version, rest string) string {
					t.Helper()
					data, entry := release(t, "hello", version, filesOfMake("hello", version, rest+settings))
					put(entry.Release+"/"+entry.File, data)
					b, err := json.Marshal(map[string]any{"plugins": []any{entry}})
					if err != nil {
						t.Fatal(err)
					}
					put("catalog/catalog.json", b)
					m.Catalog = catalog.New("o/plugins", gh)
					m.Catalog.Read(ctx, 0)
					said := ""
					if err := m.Manage(ctx, "plugin.update", "hello", "dev-1", func(e map[string]any) { said = e["summary"].(string) }); err != nil {
						return err.Error()
					}
					return said
				}
				if got := update("1.0.0", notOldMake["components alone"]); got != "カタログに 1.0.0 より新しい版はありません。" {
					t.Errorf("the same version: %s", got)
				}
				if got := update("1.0.1", rest); got != oldNotTaken {
					t.Errorf("a newer one of the old make: %s", got)
				}
				if got := told()["hello"]; got["error"] != oldNotRun || got["manifest"].(map[string]any)["version"] != "1.0.0" {
					t.Errorf("after an update that is not taken: %v", got)
				}
				if got := update("2.0.0", notOldMake["components alone"]); !strings.HasPrefix(got, "Hello 1.0.0 → 2.0.0") {
					t.Errorf("updated: %s", got)
				}
				info = told()["hello"]
				if info["error"] != nil || info["hash"] == nil || info["enabled"] != enabled || info["manifest"].(map[string]any)["version"] != "2.0.0" ||
					text(t, info["values"]) != `{"limit":50}` || text(t, info["shared"]) != `{"board":{"b":1}}` {
					t.Errorf("once updated: %v", info)
				}
				if got := daemons(); got != fmt.Sprintf("hello%v,othertrue", enabled) {
					t.Errorf("gasho-daemons are told once updated: %s", got)
				}
				if after := kept(); after != before {
					t.Errorf("kept: %s, not %s", after, before)
				}
			})
		}
	}
}
