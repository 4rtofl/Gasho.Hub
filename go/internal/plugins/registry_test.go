// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package plugins

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, data := range files {
		file := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func hello() map[string]string {
	return map[string]string{
		"gasho-plugin.json": manifest,
		"web.js":            "export default {}",
		"web.css":           "body {}",
		"daemon.js":         "module.exports = {}",
	}
}

func TestTheRegistryReadsThePluginsAndKeepsTheirVersions(t *testing.T) {
	root := t.TempDir()
	dir, cache := filepath.Join(root, "plugins"), filepath.Join(root, "cache")
	write(t, filepath.Join(dir, "hello"), hello())
	write(t, filepath.Join(dir, "broken"), map[string]string{"gasho-plugin.json": "{"})
	write(t, filepath.Join(dir, ".hello-new-1234"), hello())
	dev := filepath.Join(root, "dev", "theme")
	write(t, dev, map[string]string{"gasho-plugin.json": `{"id":"theme","name":"T","version":"0.1.0","api":"1.6","theme":{"background":"#000"}}`})
	if err := os.Symlink(dev, filepath.Join(dir, "theme")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "nowhere"), filepath.Join(dir, "gone")); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(dir, cache)
	r.Quiet = true
	changes, stop := r.Subscribe()
	defer stop()
	r.Scan()
	<-changes
	entries := r.Entries()
	var ids []string
	for _, e := range entries {
		ids = append(ids, e.ID)
	}
	if strings.Join(ids, ",") != "broken,gone,hello,theme" {
		t.Fatalf("%v", ids)
	}
	if e := entries[0]; e.Error != "gasho-plugin.json を JSON として読めません。" || e.Revision != nil || e.Dev {
		t.Errorf("broken %+v", e)
	}
	if e := entries[1]; e.Error != "リンク先のフォルダーがありません。" || !e.Dev {
		t.Errorf("gone %+v", e)
	}
	h := entries[2]
	if h.Error != "" || h.Dev || h.Revision == nil || len(h.Revision.Hash) != 16 {
		t.Fatalf("hello %+v", h)
	}
	if !entries[3].Dev || entries[3].Revision == nil {
		t.Errorf("theme %+v", entries[3])
	}
	if file, ok := r.FilePath("hello", h.Revision.Hash, "web.js"); !ok || file != filepath.Join(cache, "hello", h.Revision.Hash, "web.js") {
		t.Errorf("%s %v", file, ok)
	}
	if _, ok := r.FilePath("hello", h.Revision.Hash, "../x"); ok {
		t.Error("outside")
	}
	if code, ok := r.DaemonCode("hello", h.Revision.Hash); !ok || code != "module.exports = {}" {
		t.Errorf("%q", code)
	}
	gen := r.Generation()

	// Nothing changed: no change is said.
	r.Scan()
	if r.Generation() != gen || len(changes) != 0 {
		t.Error("changed")
	}

	// Newer files that fail the checks: the version in use stays, with the error.
	write(t, filepath.Join(dir, "hello"), map[string]string{"gasho-plugin.json": strings.Replace(manifest, `"1.0.0"`, `"1"`, 1)})
	r.Scan()
	e, _ := r.Get("hello")
	if e.Revision == nil || e.Revision.Hash != h.Revision.Hash || !strings.HasPrefix(e.Error, "新しい版に問題があります：version") {
		t.Errorf("%+v", e)
	}

	// A new version, and the plugin removed: its copies go too.
	write(t, filepath.Join(dir, "hello"), map[string]string{"gasho-plugin.json": strings.Replace(manifest, `"1.0.0"`, `"1.0.1"`, 1)})
	r.Scan()
	e, _ = r.Get("hello")
	if e.Error != "" || e.Revision.Hash == h.Revision.Hash {
		t.Errorf("%+v", e)
	}
	if v, _ := e.Revision.Manifest.Get("version"); v != "1.0.1" {
		t.Errorf("%v", v)
	}
	if err := os.RemoveAll(filepath.Join(dir, "hello")); err != nil {
		t.Fatal(err)
	}
	r.Scan()
	if _, ok := r.Get("hello"); ok {
		t.Error("still there")
	}
	if _, err := os.Stat(filepath.Join(cache, "hello")); err == nil {
		t.Error("copies left")
	}
}

func TestOnlyTheNewestVersionsAreKept(t *testing.T) {
	cache := t.TempDir()
	var last string
	for i := range 7 {
		hash := strings.Repeat(string(rune('0'+i)), 16)
		if _, _, err := keep(cache, "hello", hash, []File{{"x.js", []byte{byte(i)}}}); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(time.Duration(i-10) * time.Minute)
		_ = os.Chtimes(filepath.Join(cache, "hello", hash), old, old)
		last = hash
	}
	list, _ := os.ReadDir(filepath.Join(cache, "hello"))
	if len(list) != keepVersions {
		t.Errorf("%d kept", len(list))
	}
	if _, err := os.Stat(filepath.Join(cache, "hello", last, "x.js")); err != nil {
		t.Error(err)
	}
}

func TestTheRegistrySeesAChange(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "plugins")
	r := NewRegistry(dir, filepath.Join(root, "cache"))
	r.Quiet = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Start(ctx)
	changes, stop := r.Subscribe()
	defer stop()
	write(t, filepath.Join(dir, "hello"), hello())
	select {
	case <-changes:
	case <-time.After(10 * time.Second):
		t.Fatal("not seen")
	}
	if _, ok := r.Get("hello"); !ok {
		t.Error("not read")
	}
}

// A plugin being developed is a link to its folder: a change deep in that folder, in a folder made after the start,
// is seen, and so is the link pointed at another folder (what the Rust gasho-hub's notify watches).
func TestTheRegistrySeesChangesUnderALinkedFolderAndOfTheLink(t *testing.T) {
	// The real path: macOS's temporary folders are under a link (/var → /private/var).
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "plugins")
	work := filepath.Join(root, "work", "hello")
	write(t, work, hello())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(work, filepath.Join(dir, "hello")); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(dir, filepath.Join(root, "cache"))
	r.Quiet = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Start(ctx)
	hash := func() string {
		e, ok := r.Get("hello")
		if !ok || e.Revision == nil {
			t.Fatalf("not read: %+v", e)
		}
		return e.Revision.Hash
	}
	changes, stop := r.Subscribe()
	defer stop()
	// seen waits until a change makes done true (a change may come in steps: the link taken away, then made again).
	seen := func(what string, done func(Entry) bool) {
		t.Helper()
		limit := time.After(10 * time.Second)
		for {
			if e, ok := r.Get("hello"); ok && done(e) {
				return
			}
			select {
			case <-changes:
			case <-limit:
				e, _ := r.Get("hello")
				t.Fatalf("%s: not seen (%+v)", what, e)
			}
		}
	}
	other := func(hash string) func(Entry) bool {
		return func(e Entry) bool { return e.Revision != nil && e.Revision.Hash != hash }
	}
	first := hash()
	// As a build does, gasho-plugin.json is written last (until then the build is not done: Building).
	build := func(rel, data string) {
		write(t, work, map[string]string{rel: data})
		time.Sleep(10 * time.Millisecond)
		write(t, work, map[string]string{"gasho-plugin.json": manifest})
	}
	build("assets/deep/x.js", "1")
	seen("a file in a new folder", other(first))
	second := hash()
	// Only the file deep down changes (older than gasho-plugin.json, so not a build under way): seen only if that
	// folder, made after the start, is watched.
	deep := filepath.Join(work, "assets", "deep", "x.js")
	write(t, work, map[string]string{"assets/deep/x.js": "22"})
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(deep, past, past); err != nil {
		t.Fatal(err)
	}
	seen("a file changed in that folder", other(second))
	third := hash()
	elsewhere := filepath.Join(root, "other", "hello")
	write(t, elsewhere, hello())
	write(t, elsewhere, map[string]string{"web.css": "body { color: red }"})
	// gasho-plugin.json last, as a build writes it: a file newer than it (by more than 1 ms, as on a slow machine)
	// would be a build under way, and the version before would stay.
	write(t, elsewhere, map[string]string{"gasho-plugin.json": manifest})
	link := filepath.Join(dir, "hello")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Fatal(err)
	}
	seen("the link pointed elsewhere", other(third))
	if e, _ := r.Get("hello"); e.Revision == nil || !strings.HasPrefix(e.Revision.Dir, root) {
		t.Fatalf("after the link changed: %+v", e)
	}
}

func hubDB(t *testing.T) context.Context {
	t.Helper()
	a, err := app.New(filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	if _, err := app.Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	return a.Context(context.Background())
}

func TestBrowsersSeeThePluginsWithTheirStateSettingsAndDaemonParts(t *testing.T) {
	ctx := hubDB(t)
	root := t.TempDir()
	dir := filepath.Join(root, "plugins")
	write(t, filepath.Join(dir, "hello"), hello())
	write(t, filepath.Join(dir, "broken"), map[string]string{"x": "y"})
	r := NewRegistry(dir, filepath.Join(root, "cache"))
	r.Quiet = true
	r.Scan()
	for _, q := range []string{
		`INSERT INTO plugins (id, enabled, machines) VALUES ('hello', 0, '"all"')`,
		`INSERT INTO plugin_settings (plugin, key, value) VALUES ('hello', 'interval', '5000'), ('hello', 'compact', 'true')`,
		`INSERT INTO plugin_shared (plugin, key, value) VALUES ('hello', 'board', '{"b":1,"a":[2]}'), ('hello', 'bad', '{')`,
	} {
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	status, ok := ParseStatus(json.RawMessage(`{"type":"plugin.status","api":"1.21","plugins":[{"id":"hello","state":"failed","error":"boom"},{"id":"x","state":"weird"}]}`))
	if !ok || len(status.Plugins) != 1 {
		t.Fatalf("%+v", status)
	}
	daemon := func(e Entry, enabled bool) map[string]DaemonState {
		return map[string]DaemonState{
			"m1": DaemonStateOf(e, enabled, true, &status),
			"m2": DaemonStateOf(e, enabled, false, nil),
			"m3": DaemonStateOf(e, true, true, &status),
			"m4": DaemonStateOf(e, true, true, &DaemonStatus{API: "1.1"}),
		}
	}
	got, err := Infos(ctx, r.Entries(), daemon, nil)
	if err != nil {
		t.Fatal(err)
	}
	hash := func() string { e, _ := r.Get("hello"); return e.Revision.Hash }()
	want := `[{"id":"broken","manifest":{"id":"broken","name":"broken","version":"","api":""},"dev":false,"enabled":true,"values":{},"shared":{},"error":"gasho-plugin.json がありません。"},` +
		`{"id":"hello","manifest":` + compact(t, manifest) + `,"dev":false,"enabled":false,"values":{"interval":60},"shared":{"board":{"b":1,"a":[2]}},"hash":"` + hash + `",` +
		`"web":{"js":"/plugins/hello/` + hash + `/web.js","css":"/plugins/hello/` + hash + `/web.css"},` +
		`"daemon":{"m1":{"state":"off"},"m2":{"state":"offline"},"m3":{"state":"failed","error":"boom"},"m4":{"state":"old"}}}]`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// With no working server, a daemon part's state is an empty object.
	got, _ = Infos(ctx, r.Entries(), nil, nil)
	if !strings.Contains(string(got), `"daemon":{}`) {
		t.Errorf("%s", got)
	}
	var none Retained
	if string(none.Events()) != "[]" {
		t.Errorf("%s", none.Events())
	}
	none.Put("p", "m", "a", json.RawMessage(`{"topic":"x"}`), "h1")
	none.Put("p", "m", "b", json.RawMessage(`{"topic":"y"}`), "h2")
	none.Put("p", "m", "c", json.RawMessage(`{"topic":"c"}`), "h1")
	none.Put("p", "m", "a", json.RawMessage(`{"topic":"z"}`), "h1")
	none.Delete(func(_, hash string) bool { return hash == "h2" })
	// The newest of a topic is kept last.
	if string(none.Events()) != `[{"topic":"c"},{"topic":"z"}]` {
		t.Errorf("%s", none.Events())
	}
}

// compact is manifest as CheckManifest gives it: the same keys in the same order, written without spaces.
func compact(t *testing.T, s string) string {
	t.Helper()
	m, err := CheckManifest(value(t, s), "", files("gasho-plugin.json", "web.js", "web.css", "daemon.js"))
	if err != nil {
		t.Fatal(err)
	}
	return text(t, m)
}

// The version of a plugin is the hash of its files.
func TestTheVersionOfAPluginIsTheHashOfItsFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "hello")
	write(t, dir, map[string]string{
		"web.js":            "export default {}",
		"web.css":           ".x{}",
		"daemon.js":         "export default { methods: {} }",
		"gasho-plugin.json": compactJSON(t, manifest),
	})
	read, err := ReadPluginFolder(dir, "hello")
	if err != nil {
		t.Fatal(err)
	}
	if read.Hash != "2dc772c712d89c11" {
		t.Errorf("%s", read.Hash)
	}
}

// compactJSON is s as JSON.stringify writes it.
func compactJSON(t *testing.T, s string) string {
	t.Helper()
	v, err := Decode([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A link pointed elsewhere is seen even when the system says nothing of it, as fsnotify on macOS (kqueue) does not: the
// links of the plugins folder are read every linkPoll.
func TestALinkPointedElsewhereIsSeenWithNoWordFromTheSystem(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "plugins")
	first, second := filepath.Join(root, "a", "hello"), filepath.Join(root, "b", "hello")
	write(t, first, hello())
	write(t, second, hello())
	write(t, second, map[string]string{"web.css": "body { color: red }"})
	write(t, second, map[string]string{"gasho-plugin.json": manifest})
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "hello")
	if err := os.Symlink(first, link); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(dir, filepath.Join(root, "cache"))
	r.Quiet = true
	// No word from the system.
	r.noFsnotify = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Start(ctx)
	e, ok := r.Get("hello")
	if !ok || e.Revision == nil {
		t.Fatalf("not read: %+v", e)
	}
	before := e.Revision.Hash
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(second, link); err != nil {
		t.Fatal(err)
	}
	limit := time.Now().Add(10 * time.Second)
	for time.Now().Before(limit) {
		if e, _ := r.Get("hello"); e.Revision != nil && e.Revision.Hash != before {
			if !strings.HasPrefix(e.Revision.Dir, filepath.Join(root, "b")) && !strings.HasPrefix(e.Revision.Dir, filepath.Join(root, "cache")) {
				t.Errorf("read from %s", e.Revision.Dir)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the link pointed elsewhere was not seen")
}

// linked is a registry, not started, whose only plugin, hello, is a link to work, a folder being developed (not made
// yet).
func linked(t *testing.T) (r *Registry, work string) {
	t.Helper()
	// The real path: macOS's temporary folders are under a link (/var → /private/var).
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "plugins")
	work = filepath.Join(root, "work", "hello")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// As `plugin add --link` makes it: os.Symlink of a folder that is not there yet is a link to a file on Windows.
	if err := sys.SetLink(work, filepath.Join(dir, "hello")); err != nil {
		t.Fatal(err)
	}
	r = NewRegistry(dir, filepath.Join(root, "cache"))
	r.Quiet = true
	return r, work
}

// start starts r until the test ends.
func start(t *testing.T, r *Registry) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	r.Start(ctx)
}

// built writes hello with css as its web.css in folder, as a build does: gasho-plugin.json last.
func built(t *testing.T, folder, css string) {
	t.Helper()
	write(t, folder, hello())
	write(t, folder, map[string]string{"web.css": css, "assets/deep.js": css})
	time.Sleep(10 * time.Millisecond)
	write(t, folder, map[string]string{"gasho-plugin.json": manifest})
}

// serves waits until the version of hello in use has css as rel, with no error.
func serves(t *testing.T, r *Registry, what, rel, css string) {
	t.Helper()
	var e Entry
	for limit := time.Now().Add(10 * time.Second); time.Now().Before(limit); time.Sleep(20 * time.Millisecond) {
		if e, _ = r.Get("hello"); e.Revision == nil || e.Error != "" {
			continue
		}
		if data, err := os.ReadFile(filepath.Join(e.Revision.Dir, rel)); err == nil && string(data) == css {
			return
		}
	}
	t.Fatalf("%s: not seen (%+v)", what, e)
}

// changedInPlace writes the files of hello again, without taking its folder away, once the reads its last change asked
// for are over: what is seen then is seen by the watch of the folder. The files are older than gasho-plugin.json, so
// not a build under way.
func changedInPlace(t *testing.T, r *Registry, folder string) {
	t.Helper()
	time.Sleep(4 * settle)
	past := time.Now().Add(-time.Hour)
	for _, rel := range []string{"web.css", "assets/deep.js"} {
		write(t, folder, map[string]string{rel: "in place"})
		if err := os.Chtimes(filepath.Join(folder, rel), past, past); err != nil {
			t.Fatal(err)
		}
		serves(t, r, rel+" written in place", rel, "in place")
		time.Sleep(4 * settle)
	}
}

// A folder being developed that is taken away, said to be gone, and made again later is read again, and watched as
// before (4rtofl/Gasho.Epic#1482).
func TestALinkedFolderMadeAgainLaterIsReadAgain(t *testing.T) {
	t.Parallel()
	r, work := linked(t)
	built(t, work, "first")
	start(t, r)
	serves(t, r, "at the start", "web.css", "first")
	if err := os.RemoveAll(work); err != nil {
		t.Fatal(err)
	}
	for limit := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if e, _ := r.Get("hello"); e.Error == "リンク先のフォルダーがありません。" {
			break
		} else if time.Now().After(limit) {
			t.Fatalf("not said to be gone: %+v", e)
		}
	}
	built(t, work, "second")
	serves(t, r, "made again", "web.css", "second")
	changedInPlace(t, r, work)
}

// A link whose folder is not there at the start (nor the folder it is in) is read once the folder is made.
func TestALinkedFolderMadeAfterTheStartIsRead(t *testing.T) {
	t.Parallel()
	r, work := linked(t)
	start(t, r)
	if e, ok := r.Get("hello"); !ok || e.Error != "リンク先のフォルダーがありません。" {
		t.Fatalf("at the start: %+v", e)
	}
	// Once the reads of the start are over.
	time.Sleep(4 * settle)
	built(t, work, "first")
	serves(t, r, "made after the start", "web.css", "first")
	changedInPlace(t, r, work)
}

// A folder being developed that is replaced at once, taken away or renamed, or with the folder it is in, is watched as
// the one before it was: a file of the new one written in place is seen, in the folder and under it.
func TestALinkedFolderReplacedAtOnceIsStillWatched(t *testing.T) {
	t.Parallel()
	for name, away := range map[string]func(work string) error{
		"taken away": os.RemoveAll,
		"renamed":    func(work string) error { return os.Rename(work, work+".old") },
		// Neither inotify nor kqueue says it of the folders under the one renamed.
		"renamed with the folder it is in": func(work string) error {
			return os.Rename(filepath.Dir(work), filepath.Dir(work)+".old")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, work := linked(t)
			built(t, work, "first")
			start(t, r)
			serves(t, r, "at the start", "web.css", "first")
			if err := away(work); err != nil {
				t.Fatal(err)
			}
			built(t, work, "second")
			serves(t, r, "replaced", "web.css", "second")
			changedInPlace(t, r, work)
		})
	}
}

// What is beside a folder being developed is not watched: on macOS, fsnotify (kqueue) opens every file of a folder it
// watches, and gasho-hub would run out of files (4rtofl/Gasho.Epic#1482).
func TestWhatIsBesideALinkedFolderIsNotWatched(t *testing.T) {
	if !watchesFolders {
		t.Skip("no folder is watched")
	}
	r, work := linked(t)
	built(t, work, "first")
	const beside = 300
	for i := range beside {
		name := strconv.Itoa(i)
		write(t, filepath.Dir(work), map[string]string{name: "", "node_modules/" + name: ""})
	}
	// Not in parallel with other tests: they open files too.
	open := func() int {
		list, err := os.ReadDir("/dev/fd")
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	before := open()
	start(t, r)
	if after := open(); after-before >= beside {
		t.Errorf("%d files open, %d before", after, before)
	}
	for _, dir := range r.fsw.WatchList() {
		if dir != r.Dir && dir != work && !strings.HasPrefix(dir, work+string(filepath.Separator)) {
			t.Errorf("%s is watched", dir)
		}
	}
}

// While the plugins folder cannot be read, the plugins read before stay, with their copies; it is read again once it
// can be, with no word from the system.
func TestThePluginsStayWhileTheirFolderCannotBeRead(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := filepath.Join(root, "plugins")
	built(t, filepath.Join(dir, "hello"), "first")
	r := NewRegistry(dir, filepath.Join(root, "cache"))
	r.Quiet = true
	r.noFsnotify = true
	start(t, r)
	before, ok := r.Get("hello")
	if !ok || before.Revision == nil {
		t.Fatalf("at the start: %+v", before)
	}
	// A file in its place: it cannot be read as a folder, even by root.
	away := filepath.Join(root, "away")
	if err := os.Rename(dir, away); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r.Scan()
	if e, ok := r.Get("hello"); !ok || !e.same(before) {
		t.Errorf("while it cannot be read: %+v", e)
	}
	if _, ok := r.FilePath("hello", before.Revision.Hash, "web.js"); !ok {
		t.Error("its copy is gone")
	}
	built(t, filepath.Join(away, "hello"), "second")
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(away, dir); err != nil {
		t.Fatal(err)
	}
	serves(t, r, "once it can be read", "web.css", "second")
}

// What gasho-daemons are told of a plugin with its 2.x part (4rtofl/Gasho.Hub#334): while wasm-plugins is enabled, its
// components (part, SHA-256, size), all its permissions (of 1.x and 2.x) and commands, and its shared values too;
// otherwise, as for a plugin of 1.x alone, so that a
// gasho-daemon that knows no wasm runs its daemon.js as before. A plugin of the 2.x part alone is told only then.
func TestGashoDaemonsAreToldTheComponentsOfAPluginOnlyWhileWasmPluginsIsEnabled(t *testing.T) {
	ctx := hubDB(t)
	root := t.TempDir()
	dir := filepath.Join(root, "plugins")
	write(t, filepath.Join(dir, "hello"), wasmRelease("hello", "1.1.0", "\x00asm d", "\x00asm a"))
	write(t, filepath.Join(dir, "only"), map[string]string{
		"gasho-plugin.json": `{"id":"only","name":"Only","version":"2.0.0","api":"1.21","permissions":["session.input"],"wasm":{"api":"2.0","daemon":"daemon.wasm","permissions":["process"]}}`,
		"daemon.wasm":       "\x00asm only",
	})
	write(t, filepath.Join(dir, "plain"), map[string]string{
		"gasho-plugin.json": `{"id":"plain","name":"Plain","version":"1.0.0","api":"1.0","daemon":{"js":"daemon.js"}}`,
		"daemon.js":         "module.exports = {}",
	})
	r := NewRegistry(dir, filepath.Join(root, "cache"))
	r.Quiet = true
	r.Scan()
	hash := func(id string) string { e, _ := r.Get(id); return e.Revision.Hash }
	if _, err := db.Exec(ctx, `INSERT INTO plugin_shared (plugin, key, value) VALUES ('hello', 'board', '{"b":1}')`); err != nil {
		t.Fatal(err)
	}

	off, err := DaemonEntries(ctx, r.Entries(), false)
	if err != nil {
		t.Fatal(err)
	}
	if got := text(t, off); got != `[{"hash":"`+hash("hello")+`","id":"hello","run":true,"settings":{}},{"hash":"`+hash("plain")+`","id":"plain","run":true,"settings":{}}]` {
		t.Errorf("off: %s", got)
	}
	on, err := DaemonEntries(ctx, r.Entries(), true)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"hash":"` + hash("hello") + `","id":"hello","run":true,"settings":{},"shared":{"board":{"b":1}},"wasm":{"api":"2.0","commands":["claude"],` +
		`"components":[{"part":"daemon","sha256":"` + sha256Hex("\x00asm d") + `","size":6},{"part":"app","sha256":"` + sha256Hex("\x00asm a") + `","size":6}],"permissions":["process"]}},` +
		`{"hash":"` + hash("only") + `","id":"only","run":true,"settings":{},"shared":{},"wasm":{"api":"2.0","components":[{"part":"daemon","sha256":"` + sha256Hex("\x00asm only") + `","size":9}],"permissions":["session.input","process"]}},` +
		`{"hash":"` + hash("plain") + `","id":"plain","run":true,"settings":{}}]`
	if got := text(t, on); got != want {
		t.Errorf("on:\ngot  %s\nwant %s", got, want)
	}

	// Browsers are told its web part where it always was, and its 2.x part's permissions and commands, in its manifest,
	// for the confirmation of an install.
	// And where its components run (DaemonPluginStatus.sha256), and its components, for an app that runs a part itself.
	status := DaemonStatus{API: "1.31", WasmAPI: "2.0", Plugins: map[string]PluginStatus{
		"hello": {ID: "hello", State: "running", Hash: hash("hello"), SHA256: sha256Hex("\x00asm d")},
		"plain": {ID: "plain", State: "running", Hash: hash("plain")},
	}}
	parsed, ok := ParseStatus(json.RawMessage(`{"type":"plugin.status","api":"1.31","wasmApi":"2.0","plugins":[{"id":"hello","state":"running","hash":"` +
		hash("hello") + `","sha256":"` + sha256Hex("\x00asm d") + `"},{"id":"plain","state":"running","hash":"` + hash("plain") + `"}]}`))
	if !ok || parsed.WasmAPI != "2.0" || parsed.Plugins["hello"] != status.Plugins["hello"] || parsed.Plugins["plain"] != status.Plugins["plain"] {
		t.Errorf("ParseStatus: %+v", parsed)
	}
	states := func(e Entry, enabled bool) map[string]DaemonState {
		return map[string]DaemonState{"m1": DaemonStateOf(e, enabled, true, &status)}
	}
	infos, err := Infos(ctx, r.Entries(), states, nil)
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if err := json.Unmarshal(infos, &list); err != nil {
		t.Fatal(err)
	}
	for _, info := range list {
		if info["id"] != "hello" {
			continue
		}
		if web := text(t, info["web"]); web != `{"js":"/plugins/hello/`+hash("hello")+`/web.js"}` {
			t.Errorf("web: %s", web)
		}
		w := info["manifest"].(map[string]any)["wasm"].(map[string]any)
		if text(t, w["permissions"]) != `["process"]` || text(t, w["commands"]) != `["claude"]` {
			t.Errorf("wasm: %v", w)
		}
		if d := text(t, info["daemon"]); d != `{"m1":{"state":"running","wasm":true}}` {
			t.Errorf("hello's daemon part: %s", d)
		}
		if c := text(t, info["components"]); c != `[{"part":"daemon","sha256":"`+sha256Hex("\x00asm d")+`","size":6},{"part":"app","sha256":"`+sha256Hex("\x00asm a")+`","size":6}]` {
			t.Errorf("components: %s", c)
		}
	}
	seen := map[string]bool{}
	for _, info := range list {
		seen[info["id"].(string)] = true
		switch info["id"] {
		case "plain":
			// A plugin of 1.x alone, as before.
			if _, ok := info["components"]; ok || text(t, info["daemon"]) != `{"m1":{"state":"running"}}` {
				t.Errorf("plain: %v", info)
			}
		case "only":
			// A plugin of the 2.x part alone has its daemon part's states too.
			if text(t, info["daemon"]) != `{"m1":{"state":"stopped"}}` {
				t.Errorf("only: %v", info["daemon"])
			}
		}
	}
	if len(seen) != 3 {
		t.Errorf("%v", seen)
	}
}

// gasho-daemons are told the settings of scope server alone: those of scope hub (wasm.settings, 4rtofl/Gasho.Hub#335)
// are the hub part's (hub-host.settings), and screens see both (PluginInfo.values).
func TestGashoDaemonsAreToldNoSettingOfScopeHub(t *testing.T) {
	ctx := hubDB(t)
	root := t.TempDir()
	dir := filepath.Join(root, "plugins")
	write(t, filepath.Join(dir, "rewind"), map[string]string{
		"gasho-plugin.json": `{"id":"rewind","name":"Rewind","version":"1.2.0","api":"1.21",` +
			`"settings":{"color":{"label":"色","scope":"server","type":"string","default":"blue"}},` +
			`"wasm":{"api":"2.0","hub":"hub.wasm","daemon":"daemon.wasm","settings":{"limit":{"label":"件数","scope":"hub","type":"number","default":20}}}}`,
		"hub.wasm": "\x00asm hub", "daemon.wasm": "\x00asm daemon",
	})
	r := NewRegistry(dir, filepath.Join(root, "cache"))
	r.Quiet = true
	r.Scan()
	if _, err := db.Exec(ctx, `INSERT INTO plugin_settings (plugin, key, value) VALUES ('rewind', 'limit', '50')`); err != nil {
		t.Fatal(err)
	}
	entries, err := DaemonEntries(ctx, r.Entries(), true)
	if err != nil {
		t.Fatal(err)
	}
	if got := text(t, entries[0].(map[string]any)["settings"]); got != `{"color":"blue"}` {
		t.Errorf("the settings gasho-daemons are told: %s", got)
	}
	e, _ := r.Get("rewind")
	if hub, err := HubValues(ctx, "rewind", e.Revision.Manifest); err != nil || text(t, hub) != `{"limit":50}` {
		t.Errorf("the hub part's: %v, %v", hub, err)
	}
	if all, err := Values(ctx, "rewind", e.Revision.Manifest); err != nil || text(t, all) != `{"color":"blue","limit":50}` {
		t.Errorf("the screens': %v, %v", all, err)
	}
}

// installed is a registry, not started, that read hello, a plugin (with its 2.x part) that is not a link, and the
// version in use.
func installed(t *testing.T) (*Registry, *Revision) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "plugins")
	write(t, filepath.Join(dir, "hello"), wasmRelease("hello", "1.1.0", "\x00asm d", "\x00asm a"))
	r := NewRegistry(dir, filepath.Join(root, "cache"))
	r.Quiet = true
	// What is read again is what was asked for, not what the system told of.
	r.noFsnotify = true
	r.Scan()
	e, _ := r.Get("hello")
	if e.Revision == nil || e.Error != "" {
		t.Fatalf("not read: %+v", e)
	}
	return r, e.Revision
}

// asked is how many of n requests for a file have the folders read again (each is taken before the next).
func asked(r *Registry, n int, request func()) int {
	times := 0
	for range n {
		request()
		select {
		case <-r.again:
			times++
		default:
		}
	}
	return times
}

// The cache may be emptied while gasho-hub runs. A file of the version in use, asked for once, is there again with no
// start and no change of the plugin; and the change is said, for a gasho-daemon that could not get its part to be told
// of the plugin again (it asks no more until then) (4rtofl/Gasho.Epic#1605).
func TestAFileAskedForAfterTheCacheIsEmptiedIsThereAgain(t *testing.T) {
	t.Parallel()
	for name, get := range map[string]func(r *Registry, hash string) bool{
		"FilePath": func(r *Registry, hash string) bool {
			_, ok := r.FilePath("hello", hash, "web.js")
			return ok
		},
		"ComponentPath": func(r *Registry, _ string) bool {
			_, ok := r.ComponentPath("hello", sha256Hex("\x00asm a"))
			return ok
		},
		"DaemonCode": func(r *Registry, hash string) bool {
			code, ok := r.DaemonCode("hello", hash)
			return ok && code == "module.exports = {}"
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, v := installed(t)
			start(t, r)
			changes, stop := r.Subscribe()
			defer stop()
			// Emptied twice: the first time, asked for once; then, until it is there, as a page loaded again does.
			for _, once := range []bool{true, false} {
				if !get(r, v.Hash) {
					t.Fatal("not there at first")
				}
				if err := os.RemoveAll(r.CacheDir); err != nil {
					t.Fatal(err)
				}
				if get(r, v.Hash) {
					t.Fatal("there with no cache")
				}
				limit := time.Now().Add(10 * time.Second)
				for there := false; !there; time.Sleep(20 * time.Millisecond) {
					if once {
						_, err := os.Stat(filepath.Join(v.Dir, "wasm", "app.wasm"))
						there = err == nil
					} else {
						there = get(r, v.Hash)
					}
					if !there && time.Now().After(limit) {
						t.Fatalf("not there again (asked for once: %v)", once)
					}
				}
				select {
				case <-changes:
				case <-time.After(10 * time.Second):
					t.Fatal("no change is said")
				}
			}
		})
	}
}

// A copy that lacks a file of its version, or holds a part of it, is made again when the folders are read.
func TestACopyThatIsNotWholeIsMadeAgain(t *testing.T) {
	for name, spoil := range map[string]func(file string) error{
		"a file is gone":         os.Remove,
		"a file is cut short":    func(file string) error { return os.Truncate(file, 3) },
		"a folder of it is gone": func(file string) error { return os.RemoveAll(filepath.Join(filepath.Dir(file), "wasm")) },
	} {
		t.Run(name, func(t *testing.T) {
			before, v := installed(t)
			if err := spoil(filepath.Join(v.Dir, "web.js")); err != nil {
				t.Fatal(err)
			}
			// As a gasho-hub started again.
			r := NewRegistry(before.Dir, before.CacheDir)
			r.Quiet = true
			r.Scan()
			if e, _ := r.Get("hello"); e.Error != "" || e.Revision == nil || e.Revision.Dir != v.Dir {
				t.Fatalf("%+v", e)
			}
			for rel, data := range wasmRelease("hello", "1.1.0", "\x00asm d", "\x00asm a") {
				if got, err := os.ReadFile(filepath.Join(v.Dir, rel)); err != nil || string(got) != data {
					t.Errorf("%s: %q, %v", rel, got, err)
				}
			}
			// Nothing is left of the copy before it, nor of how it was made.
			list, err := os.ReadDir(filepath.Dir(v.Dir))
			if err != nil || len(list) != 1 {
				t.Errorf("%v, %v", list, err)
			}
		})
	}
}

// Requests for a file that is not there do not have the folders read over and over: none does for a file the version in
// use does not have, or of a version before it, and those for a file that is lost are one.
func TestRequestsForAFileThatIsNotThereAreNotReadsOverAndOver(t *testing.T) {
	r, first := installed(t)
	write(t, filepath.Join(r.Dir, "hello"), wasmRelease("hello", "1.2.0", "\x00asm d2", "\x00asm a"))
	r.Scan()
	e, _ := r.Get("hello")
	if e.Revision.Hash == first.Hash {
		t.Fatal("no new version")
	}
	if n := asked(r, 100, func() { r.FilePath("hello", e.Revision.Hash, "nothing.js") }); n != 0 {
		t.Errorf("a file the version does not have: %d reads", n)
	}
	if err := os.RemoveAll(r.CacheDir); err != nil {
		t.Fatal(err)
	}
	if n := asked(r, 100, func() {
		r.FilePath("hello", first.Hash, "web.js")
		r.DaemonCode("hello", first.Hash)
		r.ComponentPath("hello", sha256Hex("\x00asm d"))
	}); n != 0 {
		t.Errorf("a version before the one in use: %d reads", n)
	}
	if n := asked(r, 100, func() {
		if _, ok := r.FilePath("hello", e.Revision.Hash, "web.js"); ok {
			t.Fatal("there with no cache")
		}
	}); n != 1 {
		t.Errorf("a file that is lost: %d reads", n)
	}
}

// When the copy cannot be made again, the list says why, as before: the plugin's own files are broken, or the cache
// cannot be written.
func TestTheListSaysWhyACopyCannotBeMadeAgain(t *testing.T) {
	r, v := installed(t)
	if err := os.RemoveAll(r.CacheDir); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(r.Dir, "hello")
	write(t, folder, map[string]string{"gasho-plugin.json": "{"})
	r.Scan()
	if e, _ := r.Get("hello"); e.Error != "新しい版に問題があります：gasho-plugin.json を JSON として読めません。" || e.Revision == nil || e.Revision.Hash != v.Hash {
		t.Errorf("broken: %+v", e)
	}
	if n := asked(r, 100, func() { r.FilePath("hello", v.Hash, "web.js") }); n > 1 {
		t.Errorf("broken: %d reads", n)
	}
	gen := r.Generation()
	r.Scan()
	if r.Generation() != gen {
		t.Error("broken as before: a change is said")
	}

	write(t, folder, wasmRelease("hello", "1.1.0", "\x00asm d", "\x00asm a"))
	// A file in its place: nothing can be written there, even by root.
	if err := os.WriteFile(r.CacheDir, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r.Scan()
	if e, _ := r.Get("hello"); !strings.HasPrefix(e.Error, "プラグインを用意できません：") {
		t.Errorf("no cache can be written: %+v", e)
	}
	if err := os.Remove(r.CacheDir); err != nil {
		t.Fatal(err)
	}
	r.Scan()
	if e, _ := r.Get("hello"); e.Error != "" {
		t.Errorf("it can be again: %+v", e)
	}
	if _, ok := r.FilePath("hello", v.Hash, "web.js"); !ok {
		t.Error("it can be again: not there")
	}
}

// A plugin of the plugin API 2.1 (4rtofl/Gasho.Hub#400) is installed with its permissions, which browsers see in its
// manifest and gasho-daemons are told. A gasho-daemon that runs components of 2.0 alone does not run it: it is said to
// be old for the plugin, whatever it says of it itself (it finds no daemon.js), unless the plugin has a daemon.js, which
// it runs as before.
func TestAPluginOfPluginAPI21IsToldWithItsPermissionsAndAGashoDaemonOf20IsOldForIt(t *testing.T) {
	ctx := hubDB(t)
	root := t.TempDir()
	dir := filepath.Join(root, "plugins")
	wasm := `"wasm":{"api":"2.1","daemon":"daemon.wasm","permissions":["process","github.read","github.write","files.read","session.read","session.ask"]}`
	data, entry := release(t, "newer", "1.0.0", map[string]string{
		"gasho-plugin.json": `{"id":"newer","name":"Newer","version":"1.0.0","api":"1.21",` + wasm + `}`,
		"daemon.wasm":       "\x00asm newer",
	})
	if _, err := InstallRelease(dir, entry, data); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "both"), map[string]string{
		"gasho-plugin.json": `{"id":"both","name":"Both","version":"1.0.0","api":"1.21","daemon":{"js":"daemon.js"},` + wasm + `}`,
		"daemon.js":         "module.exports = {}",
		"daemon.wasm":       "\x00asm both",
	})
	r := NewRegistry(dir, filepath.Join(root, "cache"))
	r.Quiet = true
	r.Scan()

	asks := `["process","github.read","github.write","files.read","session.read","session.ask"]`
	told, err := DaemonEntries(ctx, r.Entries(), true)
	if err != nil {
		t.Fatal(err)
	}
	if got := text(t, told); strings.Count(got, `"permissions":`+asks) != 2 {
		t.Errorf("gasho-daemons are told: %s", got)
	}

	infos, err := Infos(ctx, r.Entries(), func(e Entry, enabled bool) map[string]DaemonState {
		status := func(wasmAPI, state, err string) *DaemonStatus {
			return &DaemonStatus{API: "1.31", WasmAPI: wasmAPI, Plugins: map[string]PluginStatus{e.ID: {ID: e.ID, State: state, Error: err}}}
		}
		return map[string]DaemonState{
			"of 2.0":       DaemonStateOf(e, enabled, true, status("2.0", "failed", "no daemon.js")),
			"of 2.0, off":  DaemonStateOf(e, false, true, status("2.0", "off", "")),
			"of 2.1":       DaemonStateOf(e, enabled, true, status("2.1", "running", "")),
			"runs no wasm": DaemonStateOf(e, enabled, true, status("", "stopped", "")),
		}
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if err := json.Unmarshal(infos, &list); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"newer": `{"of 2.0":{"state":"old"},"of 2.0, off":{"state":"old"},"of 2.1":{"state":"running"},"runs no wasm":{"state":"stopped"}}`,
		"both":  `{"of 2.0":{"error":"no daemon.js","state":"failed"},"of 2.0, off":{"state":"off"},"of 2.1":{"state":"running"},"runs no wasm":{"state":"stopped"}}`,
	}
	if len(list) != len(want) {
		t.Fatalf("%s", infos)
	}
	for _, info := range list {
		id := info["id"].(string)
		if got := text(t, info["manifest"].(map[string]any)["wasm"].(map[string]any)["permissions"]); got != asks {
			t.Errorf("%s: browsers see %s", id, got)
		}
		if got := text(t, info["daemon"]); got != want[id] {
			t.Errorf("%s: got  %s\nwant %s", id, got, want[id])
		}
	}
}

// A plugin of the plugin API 2.3 (4rtofl/Gasho.Hub#440) is installed. A newer version of it for a plugin API this Gasho
// server does not take (2.4) is not: the version installed goes on, and is told to the gasho-daemons as before.
func TestAVersionOfAPluginForANewerPluginAPI2IsNotInstalledAndTheOneBeforeGoesOn(t *testing.T) {
	ctx := hubDB(t)
	root := t.TempDir()
	dir := filepath.Join(root, "plugins")
	of := func(version, api string) error {
		data, entry := release(t, "newer", version, map[string]string{
			"gasho-plugin.json": `{"id":"newer","name":"Newer","version":"` + version + `","api":"1.21","wasm":{"api":"` + api + `","daemon":"daemon.wasm"}}`,
			"daemon.wasm":       "\x00asm " + version,
		})
		_, err := InstallRelease(dir, entry, data)
		return err
	}
	if err := of("1.0.0", "2.3"); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(dir, filepath.Join(root, "cache"))
	r.Quiet = true
	r.Scan()
	before, err := DaemonEntries(ctx, r.Entries(), true)
	if err != nil || !strings.Contains(text(t, before), `"api":"2.3"`) {
		t.Fatalf("%s %v", text(t, before), err)
	}
	if err := of("1.1.0", "2.4"); err == nil || !strings.Contains(err.Error(), "プラグインの API 2.4 が要りますが、この Gasho は 2.3 までです") {
		t.Errorf("2.4: %v", err)
	}
	r.Scan()
	after, err := DaemonEntries(ctx, r.Entries(), true)
	if err != nil || text(t, after) != text(t, before) {
		t.Errorf("after: %s %v", text(t, after), err)
	}
	if e, ok := r.Get("newer"); !ok || e.Revision == nil || e.Error != "" {
		t.Errorf("the plugin: %+v", e)
	}
}

// On a system whose folders are not watched (Windows: watchesFolders), a file changed in a plugin's folder and in one a
// link points at is seen all the same (4rtofl/Gasho.Hub#469).
func TestAChangeIsSeenWithoutWatchingTheFolders(t *testing.T) {
	r, work := linked(t)
	r.polls = true
	write(t, work, hello())
	own := hello()
	own["gasho-plugin.json"] = strings.Replace(manifest, `"hello"`, `"own"`, 1)
	write(t, filepath.Join(r.Dir, "own"), own)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Start(ctx)
	if r.fsw != nil {
		t.Error("it watches the folders")
	}
	for id, folder := range map[string]string{"hello": work, "own": filepath.Join(r.Dir, "own")} {
		e, _ := r.Get(id)
		if e.Revision == nil {
			t.Fatalf("%s is not read: %+v", id, e)
		}
		write(t, folder, map[string]string{"web.js": "// changed " + id})
		// A build writes it last (Building).
		now := time.Now()
		if err := os.Chtimes(filepath.Join(folder, "gasho-plugin.json"), now, now); err != nil {
			t.Fatal(err)
		}
		limit := time.Now().Add(10 * time.Second)
		for {
			if now, _ := r.Get(id); now.Revision != nil && now.Revision.Hash != e.Revision.Hash {
				break
			}
			if time.Now().After(limit) {
				t.Fatalf("the change of %s was not seen", id)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}
