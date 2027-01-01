// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package plugins

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/catalog"
)

// release is a plugin's release file (a .tgz of files) and its entry in the catalog.
func release(t *testing.T, id, version string, files map[string]string) ([]byte, catalog.Entry) {
	t.Helper()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	tw := tar.NewWriter(zw)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		if err := tw.WriteHeader(&tar.Header{Name: "./" + n, Mode: 0o644, Size: int64(len(files[n])), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(files[n])); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b.Bytes())
	return b.Bytes(), catalog.Entry{
		ID: id, Name: "Hello", Version: version, API: "1.0", Daemon: true,
		Release: id + "-v" + version, File: id + "-" + version + ".tgz", SHA256: hex.EncodeToString(sum[:]), Size: int64(b.Len()),
	}
}

func helloRelease(version string) map[string]string {
	return map[string]string{
		"gasho-plugin.json": fmt.Sprintf(`{"id":"hello","name":"Hello","version":%q,"api":"1.0","web":{"js":"web.js"}}`, version),
		"web.js":            "export default {}",
	}
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range list {
		out = append(out, d.Name())
	}
	return out
}

func TestAReleaseIsInstalledOnlyWhenItIsWhatTheCatalogSays(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugins")
	data, entry := release(t, "hello", "1.0.0", helloRelease("1.0.0"))
	m, err := InstallRelease(dir, entry, data)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := m.Get("version"); v != "1.0.0" {
		t.Errorf("manifest %v", v)
	}
	if got := dirNames(t, dir); !slices.Equal(got, []string{"hello"}) {
		t.Errorf("%v", got)
	}
	// Another version in place of it: the files are swapped, and nothing is left beside them.
	data, entry = release(t, "hello", "1.1.0", helloRelease("1.1.0"))
	if _, err := InstallRelease(dir, entry, data); err != nil {
		t.Fatal(err)
	}
	if got := dirNames(t, dir); !slices.Equal(got, []string{"hello"}) {
		t.Errorf("%v", got)
	}
	for _, c := range []struct {
		files map[string]string
		want  string
	}{
		{helloRelease("0.9.0"), "中身の版（0.9.0）がカタログ（1.2.0）と違います。"},
		{map[string]string{"gasho-plugin.json": `{"id":"other","name":"O","version":"1.2.0","api":"1.0","web":{"js":"web.js"}}`, "web.js": ""}, "中身の id（other）がカタログ（hello）と違います。"},
		{map[string]string{"web.js": ""}, "gasho-plugin.json がありません。"},
	} {
		data, entry := release(t, "hello", "1.2.0", c.files)
		if _, err := InstallRelease(dir, entry, data); err == nil || err.Error() != c.want {
			t.Errorf("%v, want %s", err, c.want)
		}
	}
	if _, err := InstallRelease(dir, entry, []byte("not gzip")); err == nil {
		t.Error("not gzip")
	}
	// What was refused left nothing behind, and the version installed stays.
	if got := dirNames(t, dir); !slices.Equal(got, []string{"hello"}) {
		t.Errorf("%v", got)
	}
	if read, err := ReadPluginFolder(filepath.Join(dir, "hello"), "hello"); err != nil || func() bool { v, _ := read.Manifest.Get("version"); return v != "1.1.0" }() {
		t.Errorf("%v %v", read.Manifest, err)
	}
}

// 12 (4rtofl/Gasho.Hub#403). A plugin whose api is of the plugin API 2 is listed, added and updated from the catalog.
func TestAPluginOfPluginAPI2IsAddedAndUpdatedFromTheCatalog(t *testing.T) {
	ctx := hubDB(t)
	root := t.TempDir()
	r := NewRegistry(filepath.Join(root, "plugins"), filepath.Join(root, "cache"))
	r.Quiet = true
	gh, put := fakeGh(t)
	var entries []catalog.Entry
	for _, v := range []struct{ version, manifest, api string }{
		{"1.0.0", `"api":"1.0","web":{"js":"web.js"}`, "1.0"},
		{"1.1.0", `"api":"2.3","wasm":{"api":"2.3","daemon":"daemon.wasm"}`, "2.3"},
		{"1.2.0", `"api":"2.4","wasm":{"api":"2.4","daemon":"daemon.wasm"}`, "2.4"},
	} {
		data, e := release(t, "hello", v.version, map[string]string{
			"gasho-plugin.json": fmt.Sprintf(`{"id":"hello","name":"Hello","version":%q,%s}`, v.version, v.manifest),
			"web.js":            "export default {}", "daemon.wasm": "\x00asm\x0d\x00\x01\x00",
		})
		e.API = v.api
		put(e.Release+"/"+e.File, data)
		entries = append(entries, e)
	}
	m := &Manager{Registry: r}
	do := func(kind string, e catalog.Entry) string {
		t.Helper()
		b, err := json.Marshal(map[string]any{"plugins": []any{e}})
		if err != nil {
			t.Fatal(err)
		}
		put("catalog/catalog.json", b)
		m.Catalog = catalog.New("o/plugins", gh)
		m.Catalog.Read(ctx, 0)
		if listed, ok := m.Catalog.Find("hello"); !ok || listed.API != e.API {
			t.Fatalf("listed: %+v", listed)
		}
		if err := m.Manage(ctx, kind, "hello", "dev-1", func(map[string]any) {}); err != nil {
			return err.Error()
		}
		return ""
	}
	version := func() string {
		e, ok := r.Get("hello")
		if !ok || e.Revision == nil {
			return ""
		}
		v, _ := e.Revision.Manifest.Get("version")
		s, _ := v.(string)
		return s
	}
	for _, s := range []struct {
		kind    string
		entry   catalog.Entry
		says    string
		version string
	}{
		{"plugin.install", entries[2], "API 2.4 が要りますが、この Gasho は 2.3 まで", ""},
		{"plugin.install", entries[0], "", "1.0.0"},
		{"plugin.update", entries[1], "", "1.1.0"},
		{"plugin.update", entries[2], "API 2.4 が要りますが、この Gasho は 2.3 まで", "1.1.0"},
		{"plugin.remove", entries[1], "", ""},
		{"plugin.install", entries[1], "", "1.1.0"},
	} {
		if got := do(s.kind, s.entry); s.says == "" && got != "" || !strings.Contains(got, s.says) {
			t.Errorf("%s %s: %q, not %q", s.kind, s.entry.Version, got, s.says)
		}
		if got := version(); got != s.version {
			t.Errorf("after %s of %s: %q, not %q", s.kind, s.entry.Version, got, s.version)
		}
	}
}

func TestRemovingALinkRemovesOnlyTheLink(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "plugins")
	dev := filepath.Join(root, "dev")
	write(t, dev, helloRelease("1.0.0"))
	write(t, filepath.Join(dir, "copy"), helloRelease("1.0.0"))
	if err := os.Symlink(dev, filepath.Join(dir, "hello")); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"hello", "copy"} {
		if removed, err := RemovePluginFolder(dir, id); !removed || err != nil {
			t.Errorf("%s: %v %v", id, removed, err)
		}
	}
	for _, id := range []string{"hello", "../plugins", ".x", ""} {
		if removed, _ := RemovePluginFolder(dir, id); removed {
			t.Errorf("%s removed", id)
		}
	}
	if got := dirNames(t, dir); len(got) != 0 {
		t.Errorf("%v", got)
	}
	if got := dirNames(t, dev); !slices.Equal(got, []string{"gasho-plugin.json", "web.js"}) {
		t.Errorf("the developed folder: %v", got)
	}
}

// fakeGh is a gh that serves the files of releases ("<release>/<file>" under the folder it gives) as gh release
// download does.
func fakeGh(t *testing.T) (string, func(name string, data []byte)) {
	t.Helper()
	dir := t.TempDir()
	store := filepath.Join(dir, "releases")
	gh := fakeProgram(t, filepath.Join(dir, "gh"), store)
	script := "#!/bin/sh\nif [ -f '" + store + "'/\"$3/$7\" ]; then cp '" + store + "'/\"$3/$7\" \"$9\"; else echo 'release not found' >&2; exit 1; fi\n"
	if runtime.GOOS != "windows" {
		if err := os.WriteFile(gh, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return gh, func(name string, data []byte) {
		file := filepath.Join(store, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPluginsAreAddedUpdatedAndRemovedFromTheCatalog(t *testing.T) {
	ctx := hubDB(t)
	root := t.TempDir()
	r := NewRegistry(filepath.Join(root, "plugins"), filepath.Join(root, "cache"))
	r.Quiet = true
	gh, put := fakeGh(t)
	one, oneEntry := release(t, "hello", "1.0.0", helloRelease("1.0.0"))
	two, twoEntry := release(t, "hello", "1.1.0", helloRelease("1.1.0"))
	put(oneEntry.Release+"/"+oneEntry.File, one)
	put(twoEntry.Release+"/"+twoEntry.File, two)
	setCatalog := func(entries ...catalog.Entry) *catalog.Source {
		b, err := json.Marshal(map[string]any{"plugins": entries})
		if err != nil {
			t.Fatal(err)
		}
		put("catalog/catalog.json", b)
		s := catalog.New("o/plugins", gh)
		s.Read(context.Background(), 0)
		return s
	}
	m := &Manager{Registry: r, Catalog: setCatalog(oneEntry)}
	var audited []string
	audit := func(e map[string]any) { audited = append(audited, e["event"].(string)+" "+e["summary"].(string)) }
	do := func(kind, id string) string {
		if err := m.Manage(ctx, kind, id, "dev-1", audit); err != nil {
			return err.Error()
		}
		return ""
	}
	// A state left behind does not keep it disabled.
	if err := SetEnabled(ctx, "hello", false); err != nil {
		t.Fatal(err)
	}
	if got := do("plugin.install", "hello"); got != "" {
		t.Fatal(got)
	}
	if e, ok := r.Get("hello"); !ok || e.Revision == nil {
		t.Fatalf("installed: %+v", e)
	}
	if on, _ := Enabled(ctx, "hello"); !on {
		t.Error("not enabled")
	}
	for kind, want := range map[string]string{
		"plugin.install": "Hello はすでに入っています。",
		"plugin.update":  "カタログに 1.0.0 より新しい版はありません。",
	} {
		if got := do(kind, "hello"); got != want {
			t.Errorf("%s: %s", kind, got)
		}
	}
	if got := do("plugin.install", "nope"); got != "カタログにこのプラグインはありません。一覧を読み直してください。" {
		t.Error(got)
	}
	// The catalog says another sha256 than the file has.
	bad := twoEntry
	bad.SHA256 = strings.Repeat("0", 64)
	m.Catalog = setCatalog(bad)
	if got := do("plugin.update", "hello"); got != "hello-1.1.0.tgz がカタログと合いません（大きさか SHA-256 が違います）。" {
		t.Error(got)
	}
	m.Catalog = setCatalog(twoEntry)
	if got := do("plugin.update", "hello"); got != "" {
		t.Fatal(got)
	}
	gone := twoEntry
	gone.Version, gone.Release, gone.File = "1.2.0", "hello-v1.2.0", "hello-1.2.0.tgz"
	m.Catalog = setCatalog(gone)
	if got := do("plugin.update", "hello"); got != "リリース hello-v1.2.0 が見つかりません。カタログを読み直してください。" {
		t.Error(got)
	}
	if err := SetSetting(ctx, "hello", "x", "1"); err != nil {
		t.Fatal(err)
	}
	if got := do("plugin.remove", "hello"); got != "" {
		t.Fatal(got)
	}
	if got := do("plugin.remove", "hello"); got != "このプラグインは入っていません。" {
		t.Error(got)
	}
	if got := do("plugin.update", "hello"); got != "このプラグインは入っていません。" {
		t.Error(got)
	}
	if _, ok := r.Get("hello"); ok {
		t.Error("still there")
	}
	if s, _ := Settings(ctx, "hello"); s.Len() != 0 {
		t.Errorf("settings kept: %v", s.Keys())
	}
	want := []string{
		"Gasho:plugin.install Hello 1.0.0 (by dev-1)",
		"Gasho:plugin.update Hello 1.0.0 → 1.1.0 (by dev-1)",
		"Gasho:plugin.remove Hello (by dev-1)",
	}
	if !slices.Equal(audited, want) {
		t.Errorf("%q", audited)
	}
}

func TestOneThemeIsEnabledAtATime(t *testing.T) {
	ctx := hubDB(t)
	root := t.TempDir()
	dir := filepath.Join(root, "plugins")
	for _, id := range []string{"ayu-dark", "vscode-dark", "light"} {
		write(t, filepath.Join(dir, id), map[string]string{"gasho-plugin.json": `{"id":"` + id + `","name":"` + id + `","version":"1.0.0","api":"1.6","theme":{"background":"#000"}}`})
	}
	write(t, filepath.Join(dir, "hello"), hello())
	r := NewRegistry(dir, filepath.Join(root, "cache"))
	r.Quiet = true
	r.Scan()
	if err := SetEnabled(ctx, "light", false); err != nil {
		t.Fatal(err)
	}
	events, err := DisableOtherThemes(ctx, r.Entries(), "vscode-dark", "VS", "d")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0]["summary"] != "ayu-dark [off]（VS に切り替え） (by d)" {
		t.Errorf("%v", events)
	}
	for id, want := range map[string]bool{"ayu-dark": false, "vscode-dark": true, "light": false, "hello": true} {
		if on, _ := Enabled(ctx, id); on != want {
			t.Errorf("%s: %v", id, on)
		}
	}
}

func TestTheEventsKeptOfAPluginOnAWorkingServerAreAtMost32(t *testing.T) {
	var r Retained
	for i := range MaxRetained + 3 {
		r.Put("p", "m1", fmt.Sprint(i), json.RawMessage(fmt.Sprint(i)), "h")
	}
	r.Put("p", "m2", "x", json.RawMessage(`"other machine"`), "h")
	var got []any
	if err := json.Unmarshal(r.Events(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != MaxRetained+1 || got[0] != 3.0 || got[MaxRetained-1] != float64(MaxRetained+2) || got[MaxRetained] != "other machine" {
		t.Errorf("%v", got)
	}
}

// wasmRelease is a release of a plugin with its 2.x part (4rtofl/Gasho.Epic#1174): its 1.x part, and components.
func wasmRelease(id, version, daemonWasm, appWasm string) map[string]string {
	return map[string]string{
		"gasho-plugin.json": fmt.Sprintf(`{"id":%q,"name":"Hello","version":%q,"api":"1.21","web":{"js":"web.js"},"daemon":{"js":"daemon.js"},`+
			`"wasm":{"api":"2.0","daemon":"daemon.wasm","app":"wasm/app.wasm","permissions":["process"],"commands":["claude"]}}`, id, version),
		"web.js":        "export default {}",
		"daemon.js":     "module.exports = {}",
		"daemon.wasm":   daemonWasm,
		"wasm/app.wasm": appWasm,
	}
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// A release with components (4rtofl/Gasho.Hub#334) is installed with the SHA-256 and the size of each, and each can be
// had by its SHA-256 among the components of the plugin; not by one it does not have, nor by another plugin's.
func TestTheComponentsOfAReleaseAreKeptWithTheirSHA256AndSize(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "plugins")
	daemonWasm, appWasm := "\x00asm daemon part", "\x00asm the app part"
	data, entry := release(t, "hello", "1.1.0", wasmRelease("hello", "1.1.0", daemonWasm, appWasm))
	if _, err := InstallRelease(dir, entry, data); err != nil {
		t.Fatal(err)
	}
	otherData, otherEntry := release(t, "other", "1.0.0", wasmRelease("other", "1.0.0", "\x00asm other", "\x00asm other app"))
	if _, err := InstallRelease(dir, otherEntry, otherData); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(dir, filepath.Join(root, "cache"))
	r.Quiet = true
	r.Scan()
	e, ok := r.Get("hello")
	if !ok || e.Revision == nil {
		t.Fatalf("%+v", e)
	}
	want := []Component{
		{Part: "daemon", File: "daemon.wasm", SHA256: sha256Hex(daemonWasm), Size: int64(len(daemonWasm))},
		{Part: "app", File: "wasm/app.wasm", SHA256: sha256Hex(appWasm), Size: int64(len(appWasm))},
	}
	if !slices.Equal(e.Revision.Components, want) {
		t.Fatalf("components: %+v", e.Revision.Components)
	}
	for _, c := range want {
		file, ok := r.ComponentPath("hello", c.SHA256)
		if !ok {
			t.Fatalf("%s: not found", c.Part)
		}
		got, err := os.ReadFile(file)
		if err != nil || sha256Hex(string(got)) != c.SHA256 {
			t.Errorf("%s: %q %v", c.Part, got, err)
		}
	}
	if _, ok := r.ComponentPath("hello", sha256Hex("\x00asm other")); ok {
		t.Error("another plugin's component")
	}
	if _, ok := r.ComponentPath("hello", sha256Hex("never")); ok {
		t.Error("a component it does not have")
	}
	for _, bad := range []string{"", strings.ToUpper(sha256Hex(daemonWasm)), sha256Hex(daemonWasm)[:16], "../" + sha256Hex(daemonWasm)} {
		if _, ok := r.ComponentPath("hello", bad); ok {
			t.Errorf("%q", bad)
		}
	}
	if _, ok := r.ComponentPath("nobody", sha256Hex(daemonWasm)); ok {
		t.Error("a plugin not installed")
	}
	if e, _ := r.Get("other"); len(e.Revision.Components) != 2 {
		t.Errorf("other: %+v", e.Revision.Components)
	}
}
