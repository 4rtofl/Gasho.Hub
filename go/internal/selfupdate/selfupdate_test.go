// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The update and the trial (src/self_update/tests.rs of the Rust gasho-hub; self-update.test.ts and the launcher's
// tests of the TypeScript gasho-hub, 4rtofl/Gasho.Legacy 3cbef57). Versions are made up in a layout in a temporary
// folder: a release is a script that answers `version` and `check-db`, and one to download is served by a small HTTP
// server here.
package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/service"
)

// releaseIn makes a release in dir: its gasho-hub says says to `version`, and fails `check-db` when dbFails.
func releaseIn(t *testing.T, dir, says string, dbFails, web bool) {
	t.Helper()
	must(t, os.MkdirAll(dir, 0o755))
	if web {
		must(t, os.MkdirAll(filepath.Join(dir, "web"), 0o755))
		must(t, os.WriteFile(filepath.Join(dir, "web/index.html"), []byte("<!doctype html>"), 0o644))
		must(t, os.WriteFile(filepath.Join(dir, "web/build.json"), []byte(`{"build":"hub-`+says+`"}`), 0o644))
	}
	db := `[ -f "$2" ] || exit 3; echo ok`
	if dbFails {
		db = "echo 'no such column: x' >&2; exit 1"
	}
	script := fmt.Sprintf("#!/bin/sh\ncase \"$1\" in version) echo %s ;; check-db) %s ;; esac\n", says, db)
	must(t, os.WriteFile(filepath.Join(dir, "gasho-hub"), []byte(script), 0o755))
}

// tsVersionIn makes the TypeScript gasho-hub's package in a folder of `versions`: cli.js, launcher.js and the screen.
func tsVersionIn(t *testing.T, dir string) {
	t.Helper()
	lib := filepath.Join(install.TSPackageIn(dir), "lib")
	must(t, os.MkdirAll(lib, 0o755))
	must(t, os.WriteFile(filepath.Join(lib, "cli.js"), nil, 0o644))
	must(t, os.WriteFile(filepath.Join(lib, "launcher.js"), []byte("// the launcher\n"), 0o644))
	web := filepath.Join(install.TSPackageIn(dir), "web")
	must(t, os.MkdirAll(web, 0o755))
	must(t, os.WriteFile(filepath.Join(web, "index.html"), nil, 0o644))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type setup struct {
	root, db, serviceFile string
	layout                install.Layout
}

func newSetup(t *testing.T) setup {
	root := t.TempDir()
	// gasho-web's service and layout are looked for here, never in the home of who runs the tests.
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "home", ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "home", ".local", "share"))
	t.Setenv("GASHO_WEB_HOME", "")
	s := setup{root: root, layout: install.LayoutIn(filepath.Join(root, "hub")), db: filepath.Join(root, "hub.db")}
	must(t, os.WriteFile(s.db, []byte("the database"), 0o644))
	// The service's file of `gasho-hub install`.
	s.serviceFile = filepath.Join(root, "gasho-hub.service")
	text := service.SystemdUnitText(service.Input{
		Argv: install.ManagedArgv("/usr/bin/node", s.layout), Cwd: "/home/u", Path: "/usr/bin", Home: "/home/u",
	})
	must(t, os.WriteFile(s.serviceFile, []byte(text), 0o644))
	return s
}

// fakeWeb is gasho-web as the tests see it: what was asked of it, and what it answers.
type fakeWeb struct {
	mu      sync.Mutex
	asked   []string
	failing map[string]error
}

func (w *fakeWeb) do(what string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(w.asked, what)
	return w.failing[what]
}

func (w *fakeWeb) Ensure(context.Context) error { return w.do("ensure") }
func (w *fakeWeb) Stop(context.Context) error   { return w.do("stop") }
func (w *fakeWeb) Answers(context.Context) bool { return w.do("answers") == nil }

func (w *fakeWeb) calls() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string{}, w.asked...)
}

type updating struct {
	web    *fakeWeb
	u      *Updater
	mu     sync.Mutex
	states []map[string]any
	holds  []string
	exited chan int
}

type opts struct {
	version  string
	install  *install.Install
	service  bool
	releases string
	inFlight func() int
	now      func() int64
	node     string
}

func defaults() opts {
	return opts{version: "1.0.0", service: true, releases: "http://127.0.0.1:9/hub", node: "node"}
}

func newRun(s setup, o opts) *updating {
	r := &updating{exited: make(chan int, 4), web: &fakeWeb{failing: map[string]error{}}}
	how := install.Managed(o.version)
	if o.install != nil {
		how = *o.install
	}
	r.u = New(Options{
		Setup:    Setup{Install: how, Layout: s.layout, Service: o.service, ServiceFile: s.serviceFile},
		Version:  o.version,
		Node:     o.node,
		Releases: o.releases,
		DBFile:   s.db,
		CopyDB: func(_ context.Context, to string) error {
			return os.WriteFile(to, []byte("a copy"), 0o644)
		},
		InFlight: o.inFlight,
		Hold: func(why string) {
			r.mu.Lock()
			r.holds = append(r.holds, why)
			r.mu.Unlock()
		},
		Changed: func() {
			info := r.u.Info()
			r.mu.Lock()
			r.states = append(r.states, info)
			r.mu.Unlock()
		},
		Exit:  func(code int) { r.exited <- code },
		Drain: 50 * time.Millisecond,
		Poll:  10 * time.Millisecond,
		Now:   o.now,
		Log:   func(string) {},
		Web:   r.web,
	})
	return r
}

// settled waits until the update ends: the code when it ended the process, -1 when it failed.
func (r *updating) settled(t *testing.T) int {
	t.Helper()
	for range 500 {
		select {
		case code := <-r.exited:
			return code
		default:
		}
		info := r.u.Info()
		if info["failed"] != nil && info["progress"] == nil {
			return -1
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the update did not end")
	return 0
}

func (r *updating) steps() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, s := range r.states {
		if p, ok := s["progress"].(map[string]any); ok {
			out = append(out, p["step"].(string))
		}
	}
	return out
}

func (r *updating) held() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string{}, r.holds...)
}

func names(dir string) []string {
	entries, _ := os.ReadDir(dir)
	n := []string{}
	for _, e := range entries {
		n = append(n, e.Name())
	}
	sort.Strings(n)
	return n
}

func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

// asJSON is v as JSON reads it back, to compare with a literal.
func asJSON(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	must(t, err)
	var out any
	must(t, json.Unmarshal(b, &out))
	return out
}

func literal(t *testing.T, text string) any {
	t.Helper()
	var out any
	must(t, json.Unmarshal([]byte(text), &out))
	return out
}

func TestTheTrialLastsAMinuteUnlessToldOtherwise(t *testing.T) {
	equal(t, TrialMsOf("", false), int64(60_000))
	equal(t, TrialMsOf("5000", true), int64(5000))
	equal(t, TrialMsOf("0", true), int64(60_000))
	equal(t, TrialMsOf("x", true), int64(60_000))
	equal(t, TrialMsOf("99999999", true), int64(60_000))
}

func TestOnlyAGashoHubInstalledByInstallShAndRunAsItsServiceCanBeUpdated(t *testing.T) {
	s := newSetup(t)
	o := defaults()
	repo := install.Repo("/src/go/bin/gasho-hub")
	o.install = &repo
	r := newRun(s, o)
	info := r.u.Info()
	equal(t, info["canUpdate"], false)
	if !strings.Contains(info["reason"].(string), "git pull") {
		t.Error(info["reason"])
	}
	if _, ok := info["command"]; ok {
		t.Error("a command for a clone")
	}
	equal(t, r.u.Start("1.0.1")["ok"], false)

	o = defaults()
	o.service = false
	info = newRun(s, o).u.Info()
	equal(t, info["canUpdate"], false)
	if !strings.Contains(info["reason"].(string), "常駐させずに") {
		t.Error(info["reason"])
	}
	equal(t, info["command"], install.InstallCommand())

	r = newRun(s, defaults())
	r.u.Load()
	equal(t, asJSON(t, r.u.Info()), literal(t, `{"canUpdate": true}`))
	equal(t, asJSON(t, r.u.Start("latest")), literal(t, `{"ok": false, "error": "版の指定が正しくありません。"}`))
	equal(t, asJSON(t, r.u.Start("1.0.0")), literal(t, `{"ok": false, "error": "すでに 1.0.0 で動いています。"}`))
}

// serveRelease serves a release of version as gasho.4rtofl.org/hub/ serves it (the tarball through a redirect), and
// counts how many times the tarball was asked for.
func serveRelease(t *testing.T, version string, tarball []byte, sha string) (string, *atomic.Int64) {
	t.Helper()
	if sha == "" {
		sum := sha256.Sum256(tarball)
		sha = hex.EncodeToString(sum[:])
	}
	file := "gasho-hub-" + install.Machine() + ".tar.gz"
	manifest := fmt.Sprintf(`{"version":"%s","platforms":{"%s":{"file":"%s","sha256":"%s","size":%d}}}`,
		version, install.Machine(), file, sha, len(tarball))
	asked := &atomic.Int64{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hub/" + version + "/manifest.json":
			_, _ = w.Write([]byte(manifest))
		case "/hub/" + version + "/" + file:
			http.Redirect(w, r, "/assets/"+file, http.StatusFound)
		case "/assets/" + file:
			asked.Add(1)
			_, _ = w.Write(tarball)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/hub", asked
}

// tarOf is a tarball of the release in dir, as pack.ts makes it.
func tarOf(t *testing.T, dir string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "t.tar.gz")
	if b, err := exec.Command("tar", "-czf", out, "-C", dir, "gasho-hub", "web").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	data, err := os.ReadFile(out)
	must(t, err)
	return data
}

func tarball(t *testing.T, says string) []byte {
	dir := t.TempDir()
	releaseIn(t, dir, says, false, true)
	return tarOf(t, dir)
}

func TestAnUpdateDownloadsTheVersionChecksItHoldsNewCommandsAndSwitchesOnTrial(t *testing.T) {
	s := newSetup(t)
	releaseIn(t, install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true)
	must(t, SwitchTo(s.layout, "1.0.0"))
	releases, asked := serveRelease(t, "1.0.1", tarball(t, "1.0.1"), "")
	// Commands under way end one by one; the update waits for them.
	var busy atomic.Int64
	busy.Store(3)
	o := defaults()
	o.releases = releases
	o.inFlight = func() int {
		n := busy.Load()
		if n > 0 {
			busy.Store(n - 1)
		}
		return int(n)
	}
	r := newRun(s, o)
	r.u.Load()
	equal(t, asJSON(t, r.u.Start("1.0.1")), literal(t, `{"ok": true}`))
	equal(t, asJSON(t, r.u.Start("1.0.2")), literal(t, `{"ok": false, "error": "1.0.1 に更新している途中です。"}`))
	equal(t, r.settled(t), UpdateExitCode)
	equal(t, r.steps(), []string{"install", "check", "drain", "restart"})
	equal(t, busy.Load(), int64(0))
	// New commands stay refused until the process ends.
	equal(t, r.held(), []string{Holding})
	equal(t, asked.Load(), int64(1))

	equal(t, CurrentVersion(s.layout), "1.0.1")
	link, err := os.Readlink(s.layout.Current)
	must(t, err)
	equal(t, link, "versions/1.0.1")
	trial, ok := ReadTrial(s.layout.TrialFile)
	equal(t, ok, true)
	equal(t, []any{trial.From, trial.To, trial.Starts}, []any{"1.0.0", "1.0.1", int64(0)})
	// As the TypeScript gasho-hub writes it.
	text, err := os.ReadFile(s.layout.TrialFile)
	must(t, err)
	if !strings.HasPrefix(string(text), "{\n  \"from\": \"1.0.0\",\n  \"to\": \"1.0.1\",\n  \"at\": ") {
		t.Error(string(text))
	}
	// The database as it was, kept aside; the copy it was checked on is gone; nothing half-done in versions.
	if _, err := os.Stat(DBCopyBefore(s.db, "1.0.1")); err != nil {
		t.Error(err)
	}
	for _, n := range names(s.layout.Root) {
		if strings.HasPrefix(n, ".check-db") {
			t.Error(n)
		}
	}
	equal(t, names(s.layout.Versions), []string{"1.0.0", "1.0.1"})
	equal(t, WholeRelease(install.VersionDir(s.layout, "1.0.1")), true)
}

func exists(file string) bool {
	_, err := os.Lstat(file)
	return err == nil
}

func TestAVersionOnTrialSaysSoIsConfirmedAndThenRemovesWhatIsNoLongerNeeded(t *testing.T) {
	s := newSetup(t)
	for _, v := range []string{"1.0.0", "1.0.1", "1.0.2"} {
		releaseIn(t, install.VersionDir(s.layout, v), v, false, true)
	}
	must(t, SwitchTo(s.layout, "1.0.2"))
	must(t, os.WriteFile(s.layout.TrialFile, []byte(`{"from":"1.0.1","to":"1.0.2","at":1000,"starts":1}`), 0o644))
	for _, v := range []string{"1.0.1", "1.0.2"} {
		must(t, os.WriteFile(DBCopyBefore(s.db, v), nil, 0o644))
	}
	must(t, os.MkdirAll(filepath.Join(s.layout.Versions, ".1.0.3-1-x"), 0o755))
	o := defaults()
	o.version = "1.0.2"
	r := newRun(s, o)
	r.u.Load()
	equal(t, r.u.OnTrial(), true)
	info := asJSON(t, r.u.Info()).(map[string]any)
	equal(t, info["progress"], literal(t, `{"version": "1.0.2", "step": "trial", "at": 1000}`))
	equal(t, info["previous"], "1.0.1")
	equal(t, info["installed"], literal(t, `["1.0.0", "1.0.1"]`))

	// Why it ends, for its next start; a stop is not a failure: the next start tries it again.
	r.u.RecordFailure("listen EACCES")
	last, _ := readJSON(s.layout.LastErrorFile)
	equal(t, last["message"], "listen EACCES")
	r.u.StoppedOnTrial()
	trial, _ := ReadTrial(s.layout.TrialFile)
	equal(t, trial.Starts, int64(0))

	r.u.Confirm()
	equal(t, r.u.OnTrial(), false)
	equal(t, exists(s.layout.TrialFile), false)
	record, _ := ReadRecord(s.layout.UpdateFile)
	equal(t, []string{record.From, record.To}, []string{"1.0.1", "1.0.2"})
	after := r.u.Info()
	equal(t, after["progress"], nil)
	equal(t, after["previous"], "1.0.1")
	// The version to go back to stays; an older one goes, with what was left half done and the copies of the database
	// but the last.
	equal(t, names(s.layout.Versions), []string{"1.0.1", "1.0.2"})
	equal(t, exists(DBCopyBefore(s.db, "1.0.1")), false)
	equal(t, exists(DBCopyBefore(s.db, "1.0.2")), true)

	// Not on trial: nothing is written.
	equal(t, exists(s.layout.LastErrorFile), false)
	r.u.RecordFailure("boom")
	equal(t, exists(s.layout.LastErrorFile), false)
}

func TestGoingBackToTheTypeScriptVersionBeforeDownloadsNothingAndGoesThroughTheSameTrial(t *testing.T) {
	s := newSetup(t)
	ts := install.VersionDir(s.layout, "0.28.1")
	tsVersionIn(t, ts)
	// Its cli.js says its version through Node.js: a stand-in for node here.
	node := filepath.Join(s.root, "node")
	must(t, os.WriteFile(node, []byte("#!/bin/sh\ncase \"$2\" in version) echo 0.28.1 ;; check-db) echo ok ;; --check) echo ok ;; esac\n"), 0o755))
	must(t, os.WriteFile(filepath.Join(install.TSPackageIn(ts), "web/build.json"), []byte("{}"), 0o644))
	releaseIn(t, install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true)
	must(t, SwitchTo(s.layout, "1.0.0"))
	must(t, os.WriteFile(s.layout.UpdateFile, []byte(`{"from":"0.28.1","to":"1.0.0","at":1}`), 0o644))
	// The updater runs TypeScript versions with `node`: a stand-in.
	o := defaults()
	o.node = node
	r := newRun(s, o)
	r.u.Load()
	equal(t, r.u.Info()["previous"], "0.28.1")
	equal(t, asJSON(t, r.u.Info()["installed"]), literal(t, `["0.28.1"]`))
	equal(t, asJSON(t, r.u.Start("0.28.1")), literal(t, `{"ok": true}`))
	equal(t, r.settled(t), UpdateExitCode)
	equal(t, CurrentVersion(s.layout), "0.28.1")
	trial, _ := ReadTrial(s.layout.TrialFile)
	equal(t, []string{trial.From, trial.To}, []string{"1.0.0", "0.28.1"})
	// The TypeScript launcher is put beside `current`, for the service's script.
	launcher, err := os.ReadFile(s.layout.Launcher)
	must(t, err)
	equal(t, string(launcher), "// the launcher\n")
}

func TestAnUpdateThatFailsBeforeTheSwitchChangesNothingAndTakesNewCommandsAgain(t *testing.T) {
	cases := []struct {
		name               string
		says               string
		dbFails, web, busy bool
		sha                string
		error              string
		held, kept         bool
	}{
		{name: "the download does not match", says: "1.0.1", web: true, sha: strings.Repeat("0", 64), error: "の SHA-256 が manifest.json と合いません"},
		{name: "it is another version", says: "9.9.9", web: true, error: "入れた Gasho サーバーが 1.0.1 ではなく 9.9.9 でした。"},
		{name: "its screen is missing", says: "1.0.1", error: "gasho-hub と web/index.html がそろっていません"},
		{name: "it cannot open the database", says: "1.0.1", dbFails: true, web: true, error: "1.0.1 では、データベース（の写し）を開けませんでした：no such column: x"},
		{name: "commands under way do not end", says: "1.0.1", web: true, busy: true, error: "が 1 件、終わらなかったので、更新をやめました", held: true, kept: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newSetup(t)
			releaseIn(t, install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true)
			must(t, SwitchTo(s.layout, "1.0.0"))
			dir := t.TempDir()
			releaseIn(t, dir, c.says, c.dbFails, c.web)
			if !c.web {
				must(t, os.MkdirAll(filepath.Join(dir, "web"), 0o755))
			}
			releases, _ := serveRelease(t, "1.0.1", tarOf(t, dir), c.sha)
			o := defaults()
			o.releases = releases
			busy := 0
			if c.busy {
				busy = 1
			}
			o.inFlight = func() int { return busy }
			r := newRun(s, o)
			r.u.Load()
			equal(t, r.u.Start("1.0.1")["ok"], true)
			equal(t, r.settled(t), -1)
			info := r.u.Info()
			failed := info["failed"].(map[string]any)
			equal(t, failed["version"], "1.0.1")
			if e := failed["error"].(string); !strings.Contains(e, c.error) {
				t.Errorf("error: %s", e)
			}
			equal(t, info["progress"], nil)
			var want []string
			if c.held {
				want = []string{Holding, ""}
			}
			if got := r.held(); !(len(got) == 0 && len(want) == 0) {
				equal(t, got, want)
			}
			equal(t, CurrentVersion(s.layout), "1.0.0")
			equal(t, exists(s.layout.TrialFile), false)
			equal(t, exists(DBCopyBefore(s.db, "1.0.1")), false)
			// A version that did not pass its checks is gone; one that waited in vain is kept for the next try.
			wantVersions := []string{"1.0.0"}
			if c.kept {
				wantVersions = []string{"1.0.0", "1.0.1"}
			}
			equal(t, names(s.layout.Versions), wantVersions)
			for _, n := range names(s.layout.Root) {
				if strings.HasPrefix(n, ".check-db") {
					t.Error(n)
				}
			}
			// It can be tried again.
			equal(t, r.u.Start("1.0.1")["ok"], true)
			r.settled(t)
		})
	}
}

func TestAnUpdateToAGoVersionNeedsTheServicesFileThatStartsOne(t *testing.T) {
	s := newSetup(t)
	releaseIn(t, install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true)
	releaseIn(t, install.VersionDir(s.layout, "1.0.1"), "1.0.1", false, true)
	must(t, SwitchTo(s.layout, "1.0.0"))
	// The TypeScript gasho-hub's own file: node launcher.mjs start.
	must(t, os.WriteFile(s.serviceFile, []byte(fmt.Sprintf("[Service]\nExecStart=\"/usr/bin/node\" \"%s\" start\n", s.layout.Launcher)), 0o644))
	r := newRun(s, defaults())
	r.u.Load()
	r.u.Start("1.0.1")
	equal(t, r.settled(t), -1)
	e := r.u.Info()["failed"].(map[string]any)["error"].(string)
	if !strings.Contains(e, "TS 版の launcher では起動できない") || !strings.Contains(e, install.InstallCommand()) {
		t.Error(e)
	}
	// Installed before: kept.
	equal(t, WholeRelease(install.VersionDir(s.layout, "1.0.1")), true)
}

func TestATypeScriptVersionThatIsNotThereIsNotDownloaded(t *testing.T) {
	s := newSetup(t)
	_, _, err := InstallVersion(context.Background(), s.layout, "0.29.0", "node", "http://127.0.0.1:9/hub")
	if err == nil || !strings.Contains(err.Error(), "TS 版（npm の 0.x）") {
		t.Error(err)
	}
	_, _, err = InstallVersion(context.Background(), s.layout, "2.0.0", "node", "http://127.0.0.1:9/hub")
	if err == nil || !strings.Contains(err.Error(), "1.x ではない") {
		t.Error(err)
	}
}

func TestAVersionThatWentBackByItselfSaysWhyForAWeek(t *testing.T) {
	s := newSetup(t)
	releaseIn(t, install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true)
	must(t, SwitchTo(s.layout, "1.0.0"))
	now := int64(10_000_000_000)
	must(t, os.WriteFile(s.layout.RollbackFile, fmt.Appendf(nil, `{"from":"1.0.1","to":"1.0.0","error":"listen EACCES","at":%d}`, now-1000), 0o644))
	o := defaults()
	o.now = func() int64 { return now }
	r := newRun(s, o)
	r.u.Load()
	equal(t, asJSON(t, r.u.Info()["rolledBack"]), literal(t, fmt.Sprintf(`{"from": "1.0.1", "to": "1.0.0", "at": %d, "error": "listen EACCES"}`, now-1000)))
	o.now = func() int64 { return now + 8*24*3_600_000 }
	later := newRun(s, o)
	later.u.Load()
	equal(t, later.u.Info()["rolledBack"], nil)
}

// ---- the start on trial (the TypeScript launcher's) ----

func TestAStartCountsOnceOnTrialAndGoesBackAfterThat(t *testing.T) {
	trial := Trial{From: "0.28.1", To: "1.0.0", At: 1}
	equal(t, PlanStartOf(Trial{}, false, "1.0.0", "1.0.0"), PlanStart)
	equal(t, PlanStartOf(trial, true, "0.28.1", "1.0.0"), PlanDropTrial)
	equal(t, PlanStartOf(trial, true, "1.0.0", "1.0.1"), PlanStart)
	equal(t, PlanStartOf(trial, true, "1.0.0", "1.0.0"), PlanTry)
	trial.Starts = 1
	equal(t, PlanStartOf(trial, true, "1.0.0", "1.0.0"), PlanRollback)
}

func TestAVersionOnTrialThatEndedGoesBackToTheTypeScriptOneWithWhy(t *testing.T) {
	s := newSetup(t)
	tsVersionIn(t, install.VersionDir(s.layout, "0.28.1"))
	releaseIn(t, install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true)
	must(t, BeginTrial(s.layout, "0.28.1", "1.0.0", 5))
	var logged []string
	log := func(l string) { logged = append(logged, l) }
	// The first start is counted.
	equal(t, StartOnTrial(s.layout, "1.0.0", log, 10), "")
	trial, _ := ReadTrial(s.layout.TrialFile)
	equal(t, trial.Starts, int64(1))
	RecordFailure(s.layout, "1.0.0", "/api/health に答えませんでした", 11)
	// The next: back to the version before.
	equal(t, StartOnTrial(s.layout, "1.0.0", log, 20), "0.28.1")
	equal(t, CurrentVersion(s.layout), "0.28.1")
	back, _ := ReadRecord(s.layout.RollbackFile)
	why := "/api/health に答えませんでした"
	equal(t, back, Record{From: "1.0.0", To: "0.28.1", At: 20, Error: &why})
	equal(t, exists(s.layout.TrialFile) || exists(s.layout.LastErrorFile), false)
	if !strings.Contains(logged[0], "went back to 0.28.1") {
		t.Error(logged)
	}

	// Killed without a word: why says so.
	must(t, BeginTrial(s.layout, "0.28.1", "1.0.0", 30))
	StartOnTrial(s.layout, "1.0.0", log, 31)
	StartOnTrial(s.layout, "1.0.0", log, 32)
	back, _ = ReadRecord(s.layout.RollbackFile)
	equal(t, *back.Error, EndedUnconfirmed)

	// A stop on trial is not a failure; nor is a version not there to go back to.
	must(t, BeginTrial(s.layout, "0.28.1", "1.0.0", 40))
	StartOnTrial(s.layout, "1.0.0", log, 41)
	StoppedOnTrial(s.layout, "1.0.0")
	equal(t, StartOnTrial(s.layout, "1.0.0", log, 42), "")
	must(t, os.RemoveAll(install.VersionDir(s.layout, "0.28.1")))
	equal(t, StartOnTrial(s.layout, "1.0.0", log, 43), "")
	equal(t, CurrentVersion(s.layout), "1.0.0")
	equal(t, exists(s.layout.TrialFile), false)
}

func TestTheTypeScriptGashoHubsFilesAreReadAsItWritesThem(t *testing.T) {
	s := newSetup(t)
	must(t, os.MkdirAll(s.layout.Root, 0o755))
	// JSON.stringify(v, null, 2) of the TypeScript launcher, a number that is not whole, and a broken file.
	must(t, os.WriteFile(s.layout.TrialFile, []byte("{\n  \"from\": \"0.28.0\",\n  \"to\": \"0.28.1\",\n  \"at\": 1764000000000,\n  \"starts\": 1\n}\n"), 0o644))
	trial, ok := ReadTrial(s.layout.TrialFile)
	equal(t, ok, true)
	equal(t, trial, Trial{From: "0.28.0", To: "0.28.1", At: 1_764_000_000_000, Starts: 1})
	must(t, os.WriteFile(s.layout.UpdateFile, []byte(`{"from":"0.28.0","to":"0.28.1","at":1.5}`), 0o644))
	record, _ := ReadRecord(s.layout.UpdateFile)
	equal(t, record.At, int64(1))
	must(t, os.WriteFile(s.layout.TrialFile, []byte("{"), 0o644))
	_, ok = ReadTrial(s.layout.TrialFile)
	equal(t, ok, false)
	must(t, os.WriteFile(s.layout.TrialFile, []byte(`{"from":"latest","to":"0.28.1"}`), 0o644))
	_, ok = ReadTrial(s.layout.TrialFile)
	equal(t, ok, false)
}

func TestAfterGoingBackTheStartOfTheVersionBeforeKeepsTheCopyOfTheDatabaseFromBeforeTheUpdate(t *testing.T) {
	s := newSetup(t)
	releaseIn(t, install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true)
	releaseIn(t, install.VersionDir(s.layout, "1.1.0"), "1.1.0", false, true)
	// 1.0.0 → 1.1.0: the copy taken before the switch; 1.1.0 migrated hub.db, failed on trial and went back.
	must(t, os.WriteFile(DBCopyBefore(s.db, "1.1.0"), []byte("before 1.1.0"), 0o644))
	must(t, BeginTrial(s.layout, "1.0.0", "1.1.0", 1))
	log := func(string) {}
	equal(t, StartOnTrial(s.layout, "1.1.0", log, 2), "")
	equal(t, StartOnTrial(s.layout, "1.1.0", log, 3), "1.0.0")
	// 1.0.0 starts, not on trial: what serve does then.
	r := newRun(s, defaults())
	r.u.Load()
	equal(t, r.u.OnTrial(), false)
	r.u.Prune()
	text, err := os.ReadFile(DBCopyBefore(s.db, "1.1.0"))
	must(t, err)
	equal(t, string(text), "before 1.1.0")
}

func TestAConfirmKeepsTheCopyOfTheVersionThatWentBackLast(t *testing.T) {
	s := newSetup(t)
	for _, v := range []string{"1.0.0", "1.1.0", "1.2.0"} {
		releaseIn(t, install.VersionDir(s.layout, v), v, false, true)
		must(t, os.WriteFile(DBCopyBefore(s.db, v), []byte(v), 0o644))
	}
	must(t, os.WriteFile(s.layout.RollbackFile, []byte(`{"from":"1.1.0","to":"1.0.0","error":"x","at":1}`), 0o644))
	must(t, BeginTrial(s.layout, "1.0.0", "1.2.0", 2))
	o := defaults()
	o.version = "1.2.0"
	r := newRun(s, o)
	r.u.Load()
	r.u.Confirm()
	equal(t, exists(DBCopyBefore(s.db, "1.2.0")), true)
	equal(t, exists(DBCopyBefore(s.db, "1.1.0")), true)
	equal(t, exists(DBCopyBefore(s.db, "1.0.0")), false)
}

// unwritable is the ways update.json cannot be written: by itself (trial.json can), and with every new file of its
// folder, as on a full disk (a file there already can still be written over). Each returns what makes it writable.
var unwritable = map[string]func(t *testing.T, l install.Layout) func(){
	"update.json": func(t *testing.T, l install.Layout) func() {
		must(t, os.MkdirAll(filepath.Join(l.UpdateFile, "x"), 0o755))
		return func() { must(t, os.RemoveAll(l.UpdateFile)) }
	},
	"any new file": func(t *testing.T, l install.Layout) func() {
		if os.Geteuid() == 0 {
			t.Skip("root writes in any folder")
		}
		must(t, os.Chmod(l.Root, 0o555))
		writable := func() { must(t, os.Chmod(l.Root, 0o755)) }
		// The temporary folder is removed whatever happens.
		t.Cleanup(writable)
		return writable
	},
}

// started is 1.0.2 as its service starts it, on trial after 1.0.1.
func started(t *testing.T, s setup) *updating {
	t.Helper()
	equal(t, StartOnTrial(s.layout, "1.0.2", func(string) {}, 2), "")
	o := defaults()
	o.version = "1.0.2"
	r := newRun(s, o)
	r.u.Load()
	equal(t, r.u.OnTrial(), true)
	return r
}

// trialOf102 is the update from 1.0.1 to 1.0.2, just switched.
func trialOf102(t *testing.T) setup {
	s := newSetup(t)
	for _, v := range []string{"1.0.1", "1.0.2"} {
		releaseIn(t, install.VersionDir(s.layout, v), v, false, true)
		must(t, os.WriteFile(DBCopyBefore(s.db, v), []byte(v), 0o644))
	}
	must(t, BeginTrial(s.layout, "1.0.1", "1.0.2", 1))
	return s
}

func TestAConfirmThatCannotBeWrittenKeepsTheVersionBefore(t *testing.T) {
	for name, breaks := range unwritable {
		t.Run(name, func(t *testing.T) {
			s := trialOf102(t)
			r := started(t, s)
			breaks(t, s.layout)
			r.u.Confirm()
			equal(t, names(s.layout.Versions), []string{"1.0.1", "1.0.2"})
			equal(t, r.u.Info()["previous"], "1.0.1")
			equal(t, exists(DBCopyBefore(s.db, "1.0.1")), true)
			// It can still be gone back to by the trial on record.
			trial, _ := ReadTrial(s.layout.TrialFile)
			equal(t, []string{trial.From, trial.To}, []string{"1.0.1", "1.0.2"})
			// Nothing of the write that failed is left.
			for _, n := range names(s.layout.Root) {
				if strings.HasSuffix(n, ".tmp") {
					t.Error(n)
				}
			}
		})
	}
}

func TestAConfirmThatCouldNotBeWrittenIsDoneByALaterStart(t *testing.T) {
	for name, breaks := range unwritable {
		t.Run(name, func(t *testing.T) {
			s := trialOf102(t)
			r := started(t, s)
			writable := breaks(t, s.layout)
			r.u.Confirm()
			// Killed (no StoppedOnTrial), and started again while it still cannot be written: neither goes back.
			started(t, s).u.Confirm()
			writable()
			r = started(t, s)
			r.u.Confirm()
			equal(t, r.u.OnTrial(), false)
			equal(t, CurrentVersion(s.layout), "1.0.2")
			equal(t, exists(s.layout.TrialFile) || exists(s.layout.RollbackFile), false)
			record, _ := ReadRecord(s.layout.UpdateFile)
			equal(t, []string{record.From, record.To}, []string{"1.0.1", "1.0.2"})
			equal(t, r.u.Info()["previous"], "1.0.1")
			equal(t, names(s.layout.Versions), []string{"1.0.1", "1.0.2"})
		})
	}
}

func TestCurrentIsNeverSwitchedToAVersionThatIsNotWhole(t *testing.T) {
	s := newSetup(t)
	releaseIn(t, install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true)
	must(t, SwitchTo(s.layout, "1.0.0"))
	// Not there, and half put in place (gasho-hub that may not be run yet).
	if SwitchTo(s.layout, "1.0.1") == nil {
		t.Error("switched to a version not there")
	}
	half := install.VersionDir(s.layout, "1.0.2")
	must(t, os.MkdirAll(half, 0o755))
	must(t, os.WriteFile(filepath.Join(half, "gasho-hub"), nil, 0o644))
	if SwitchTo(s.layout, "1.0.2") == nil || BeginTrial(s.layout, "1.0.0", "1.0.2", 1) == nil {
		t.Error("switched to a version half put in place")
	}
	equal(t, exists(s.layout.TrialFile), false)
	equal(t, CurrentVersion(s.layout), "1.0.0")
	// The TypeScript one, by its cli.js.
	tsVersionIn(t, install.VersionDir(s.layout, "0.28.1"))
	must(t, SwitchTo(s.layout, "0.28.1"))
	equal(t, CurrentVersion(s.layout), "0.28.1")
}
