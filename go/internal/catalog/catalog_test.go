// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package catalog

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestIDsAndVersions(t *testing.T) {
	if !IsID("github-review") || IsID("a") || IsID("Abc") {
		t.Error("IsID")
	}
	if !IsVersion("1.2.3") || !IsVersion("1.2.3-beta.1") || IsVersion("1.2") || IsVersion("1.2.3-") {
		t.Error("IsVersion")
	}
	if !isRepo("4rtofl/GashoPlugins") || isRepo("nope") || isRepo("a/b/c") {
		t.Error("isRepo")
	}
}

func parse(t *testing.T, raw any) Parsed {
	t.Helper()
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func ids(p Parsed) []string {
	var out []string
	for _, e := range p.Plugins {
		out = append(out, e.ID)
	}
	return out
}

func TestACatalogIsReadAndItsWrongEntriesLeftOut(t *testing.T) {
	sha := strings.Repeat("a", 64)
	p := parse(t, map[string]any{
		"plugins": []any{
			map[string]any{"id": "zen", "name": "Zen", "version": "1.0.0", "api": "1.2", "release": "zen-v1.0.0", "file": "zen-1.0.0.tgz", "sha256": sha, "size": 10, "genre": "fun"},
			map[string]any{"id": "B", "name": "x"},
			map[string]any{"id": "abc", "name": "A", "version": "1.0.0", "api": "1.2", "release": "abc-v1.0.0", "file": "abc-1.0.0.tgz", "sha256": sha, "size": 10, "daemon": true},
		},
		"genres": []any{map[string]any{"id": "fun", "name": " Fun "}, 3},
	})
	if got := ids(p); !slices.Equal(got, []string{"abc", "zen"}) {
		t.Errorf("plugins %v", got)
	}
	if !slices.Equal(p.Genres, []Genre{{"fun", "Fun"}}) {
		t.Errorf("genres %v", p.Genres)
	}
	if !slices.Equal(p.Skipped, []string{"a bad id (B)", "a bad genre (3)"}) {
		t.Errorf("skipped %q", p.Skipped)
	}
}

func TestGhProblems(t *testing.T) {
	failed := func(stderr string) *GhError {
		return &GhError{Message: "Command failed: gh x\n", Stderr: stderr}
	}
	for stderr, want := range map[string]string{
		"":                                   "Command failed: gh x",
		"HTTP 404: release not found":        "リリースが見つかりません。",
		"To get started, run: gh auth login": "Gasho サーバーのマシンの gh が GitHub にログインしていません（gh auth login）。",
		"no assets match the file pattern\n": "リリースにファイルがありません。",
		"something\nwent wrong here\n\n":     "went wrong here",
	} {
		if got := GhProblem(failed(stderr)); got != want {
			t.Errorf("%q: %q, want %q", stderr, got, want)
		}
	}
}

// good is the entry of catalog.test.ts's release("1.0.0").
func good() map[string]any {
	return map[string]any{"id": "hello", "name": "Hello", "version": "1.0.0", "api": "1.0", "daemon": true, "release": "hello-v1.0.0", "file": "hello-1.0.0.tgz", "sha256": strings.Repeat("0123456789abcdef", 4), "size": 512}
}

func with(base, extra map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// apps/hub/test/catalog.test.ts:173 (4rtofl/Gasho.Legacy 3cbef57).
func TestParseCatalogKeepsTheRightEntriesAndNamesTheOthers(t *testing.T) {
	g := good()
	p := parse(t, map[string]any{"plugins": []any{
		g,
		with(g, map[string]any{"id": "x/y"}),
		with(g, map[string]any{"id": "other", "release": "evil"}),
		with(g, map[string]any{"sha256": "nope"}),
		g,
	}})
	want := Entry{ID: "hello", Name: "Hello", Version: "1.0.0", API: "1.0", Daemon: true, Release: "hello-v1.0.0", File: "hello-1.0.0.tgz", SHA256: strings.Repeat("0123456789abcdef", 4), Size: 512}
	if len(p.Plugins) != 1 || !entryEqual(p.Plugins[0], want) {
		t.Errorf("plugins %+v", p.Plugins)
	}
	if len(p.Genres) != 0 || len(p.Skipped) != 3 {
		t.Errorf("genres %v skipped %v", p.Genres, p.Skipped)
	}
	if _, err := Parse([]byte(`{"nope":true}`)); err == nil {
		t.Error("a catalog without plugins")
	}
	if _, err := Parse([]byte(`{`)); err == nil || err.Error() != "catalog.json を JSON として読めません。" {
		t.Errorf("not JSON: %v", err)
	}
}

func entryEqual(a, b Entry) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// apps/hub/test/catalog.test.ts:183 (4rtofl/Gasho.Legacy 3cbef57).
func TestParseCatalogKeepsTheGenresInTheirOrderAndAPluginsGenreWhenItIsOfTheRightForm(t *testing.T) {
	g := good()
	p := parse(t, map[string]any{
		"genres": []any{
			map[string]any{"id": "integration", "name": " 連携 "},
			map[string]any{"id": "Bad Id", "name": "x"},
			map[string]any{"id": "workflow", "name": ""},
			map[string]any{"id": "devtools", "name": "開発ツール"},
			map[string]any{"id": "integration", "name": "again"},
			"theme",
		},
		"plugins": []any{
			with(g, map[string]any{"genre": "integration"}),
			with(g, map[string]any{"id": "odd", "release": "odd-v1.0.0", "file": "odd-1.0.0.tgz", "genre": "Not An Id"}),
		},
	})
	if !slices.Equal(p.Genres, []Genre{{"integration", "連携"}, {"devtools", "開発ツール"}}) {
		t.Errorf("genres %v", p.Genres)
	}
	if len(p.Plugins) != 2 || p.Plugins[0].ID != "hello" || p.Plugins[0].Genre != "integration" || p.Plugins[1].ID != "odd" || p.Plugins[1].Genre != "" {
		t.Errorf("plugins %+v", p.Plugins)
	}
	if len(p.Skipped) != 3 {
		t.Errorf("skipped %q", p.Skipped)
	}
}

func TestABadRepoIsSaidAndNotRead(t *testing.T) {
	s := New("nope", "/bin/false")
	s.Read(context.Background(), 0)
	var got map[string]any
	_ = json.Unmarshal(s.Get(), &got)
	if got["error"] != "GASHO_PLUGIN_REPO（nope）は owner/name の形で書いてください。" || got["repo"] != "nope" {
		t.Errorf("%v", got)
	}
}

// What gasho-hub answers with GASHO_GH_BIN=/bin/false: a snapshot's catalog. (macOS has false in /usr/bin.)
func TestAGhThatFailsIsSaidAsTheCommandLine(t *testing.T) {
	t.Setenv("TMPDIR", "/tmp")
	falseBin, tmp := "/bin/false", "/tmp/"
	if _, err := os.Stat(falseBin); err != nil {
		falseBin = "/usr/bin/false"
	}
	if runtime.GOOS == "windows" {
		falseBin, tmp = fakeProgram(t, filepath.Join(t.TempDir(), "false"), ""), os.TempDir()+`\`
	}
	s := New(DefaultPluginRepo, falseBin)
	changes, stop := s.Subscribe()
	defer stop()
	s.Read(context.Background(), 0)
	<-changes
	var got map[string]any
	if err := json.Unmarshal(s.Get(), &got); err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`^Command failed: ` + regexp.QuoteMeta(falseBin) + ` release download catalog --repo 4rtofl/GashoPlugins --pattern catalog.json --output ` + regexp.QuoteMeta(tmp) + `gasho-catalog-[A-Za-z0-9]{6}[/\\]download$`)
	if !re.MatchString(got["error"].(string)) || got["repo"] != DefaultPluginRepo || len(got) != 3 {
		t.Errorf("%v", got)
	}
	if plugins, ok := got["plugins"].([]any); !ok || len(plugins) != 0 {
		t.Errorf("plugins %v", got["plugins"])
	}
	// Tried just now: read again only when asked to with no wait.
	s.Read(context.Background(), MaxAgeMs)
	if len(changes) != 0 {
		t.Error("read again within a minute of a failure")
	}
}

func TestACatalogIsReadWithGh(t *testing.T) {
	dir := t.TempDir()
	catalog := `{"updatedAt":"2026-01-01","plugins":[{"id":"hello","name":"Hello","version":"1.0.0","api":"1.0","release":"hello-v1.0.0","file":"hello-1.0.0.tgz","sha256":"` + strings.Repeat("ab", 32) + `","size":5}]}`
	store := filepath.Join(dir, "releases")
	if err := os.MkdirAll(filepath.Join(store, "catalog"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store, "catalog", "catalog.json"), []byte(catalog), 0o644); err != nil {
		t.Fatal(err)
	}
	gh := fakeProgram(t, filepath.Join(dir, "gh"), store)
	script := "#!/bin/sh\n[ \"$GH_PROMPT_DISABLED\" = 1 ] || exit 3\nwhile [ \"$1\" != --output ]; do shift; done\nprintf '%s' '" + catalog + "' > \"$2\"\n"
	if runtime.GOOS != "windows" {
		if err := os.WriteFile(gh, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s := New("o/r", gh)
	s.Read(context.Background(), 0)
	st := s.State()
	if st.Error != "" || st.Loading || st.CheckedAt == 0 || st.UpdatedAt != "2026-01-01" || len(st.Plugins) != 1 {
		t.Fatalf("%+v", st)
	}
	if e, ok := s.Find("hello"); !ok || e.Size != 5 {
		t.Errorf("find %+v", e)
	}
	if _, ok := s.Find("other"); ok {
		t.Error("find other")
	}
	// Read less than MaxAgeMs ago: not read again.
	_ = os.Remove(gh)
	s.Read(context.Background(), MaxAgeMs)
	if s.State().Error != "" {
		t.Error("read again")
	}
	s.Read(context.Background(), 0)
	if got := s.State(); !strings.HasPrefix(got.Error, "gh が見つかりません") || len(got.Plugins) != 1 {
		t.Errorf("a failure keeps the plugins: %+v", got)
	}
}

// A plugin of the catalog with its 2.x part (4rtofl/Gasho.Hub#334) keeps the plugin API, the permissions and the
// commands of it (wasm), for the screen to show before it is installed; what is not of their form is left out.
func TestParseCatalogKeepsThePluginAPIPermissionsAndCommandsOfAPluginsWasmPart(t *testing.T) {
	g := good()
	p := parse(t, map[string]any{"plugins": []any{
		with(g, map[string]any{"wasm": map[string]any{"api": "2.0", "permissions": []any{"process", "process", 1}, "commands": []any{"claude", "git", "claude", ""}}}),
		with(g, map[string]any{"id": "newer", "release": "newer-v1.0.0", "file": "newer-1.0.0.tgz", "wasm": map[string]any{"api": "2.1",
			"permissions": []any{"github.read", "github.write", "files.read", "session.read", "session.ask"}}}),
		with(g, map[string]any{"id": "bare", "release": "bare-v1.0.0", "file": "bare-1.0.0.tgz", "wasm": map[string]any{"api": "2.0"}}),
		with(g, map[string]any{"id": "odd", "release": "odd-v1.0.0", "file": "odd-1.0.0.tgz", "wasm": map[string]any{"api": "two"}}),
		with(g, map[string]any{"id": "plain", "release": "plain-v1.0.0", "file": "plain-1.0.0.tgz"}),
	}})
	got := map[string]string{}
	for _, e := range p.Plugins {
		b, _ := json.Marshal(e)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		w, _ := json.Marshal(m["wasm"])
		got[e.ID] = string(w)
	}
	want := map[string]string{
		"hello": `{"api":"2.0","commands":["claude","git"],"permissions":["process"]}`,
		"newer": `{"api":"2.1","permissions":["github.read","github.write","files.read","session.read","session.ask"]}`,
		"bare":  `{"api":"2.0"}`,
		"odd":   "null",
		"plain": "null",
	}
	if len(got) != len(want) {
		t.Fatalf("%v (skipped %v)", got, p.Skipped)
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: %s", id, got[id])
		}
	}
}
