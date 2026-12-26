// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
)

// gashoHub runs gasho-hub with args as its command line does, on the hub.db of GASHO_DB: its exit code, and what it
// printed.
func gashoHub(t *testing.T, args ...string) (int, string) {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	stdout := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = stdout }()
	code := run(args)
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	return code, string(out)
}

// onAHubDB has the commands of the test work on a hub.db of its own, and gives its file.
func onAHubDB(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "hub.db")
	t.Setenv("GASHO_DB", file)
	t.Setenv("GASHO_HUB_ENV", "off")
	return file
}

// registers tells whether POST /api/pair of a Gasho server on the hub.db takes the code for a device of the kind.
func registers(t *testing.T, dbFile, code, kind string) bool {
	t.Helper()
	a, err := app.New(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := app.Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:7742/api/pair", strings.NewReader(fmt.Sprintf(`{"code":%q,"kind":%q,"name":"x"}`, code, kind)))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	return w.Code == 201
}

// What `pair` prints before the lines that say where to enter the code: Gasho.Installer and the mock agents of
// Gasho.Daemon read the code from the line `registration code:`.
const head = `^registration code: ([A-HJKMNP-Z2-9]{4}-[A-HJKMNP-Z2-9]{4})\nvalid until [^\n]+ \(single use\)\n`

// `pair` alone prints what it always did, and its code registers any kind.
func TestPairPrintsACodeOfNoKind(t *testing.T) {
	file := onAHubDB(t)
	printed := regexp.MustCompile(head + regexp.QuoteMeta(`- browser: open the screen (gasho-web, http://<this server>:7740) and enter the code
- working server: curl -fsSL https://gasho.4rtofl.org/daemon/install.sh | sh -s -- --server http://<this server>:7742 --code <code>
`) + `$`)
	for _, kind := range []string{"browser", "machine", "senju"} {
		status, out := gashoHub(t, "pair")
		m := printed.FindStringSubmatch(out)
		if status != 0 || m == nil {
			t.Fatalf("pair: %d %q", status, out)
		}
		if !registers(t, file, m[1], kind) {
			t.Errorf("a %s is refused with a code of no kind", kind)
		}
	}
}

// `pair --kind` prints the code in the same line, and the code registers that kind only.
func TestPairPrintsACodeOfTheKindAsked(t *testing.T) {
	file := onAHubDB(t)
	printed := regexp.MustCompile(head)
	for _, c := range []struct {
		args        []string
		kind, other string
	}{
		{[]string{"--kind", "browser"}, "browser", "machine"},
		{[]string{"--kind", "machine"}, "machine", "browser"},
		{[]string{"--kind=senju"}, "senju", "browser"},
	} {
		status, out := gashoHub(t, append([]string{"pair"}, c.args...)...)
		m := printed.FindStringSubmatch(out)
		if status != 0 || m == nil {
			t.Fatalf("pair %v: %d %q", c.args, status, out)
		}
		if registers(t, file, m[1], c.other) {
			t.Errorf("a %s registers with a code of the kind %s", c.other, c.kind)
		}
		if !registers(t, file, m[1], c.kind) {
			t.Errorf("a %s is refused with a code of its kind", c.kind)
		}
	}
}

// A kind that is none of the three, or an option `pair` does not have, prints no code.
func TestPairRefusesAKindThatIsNone(t *testing.T) {
	onAHubDB(t)
	for _, args := range [][]string{{"--kind", "daemon"}, {"--kind", ""}, {"--kind="}, {"--kind"}, {"--knd", "machine"}} {
		if status, out := gashoHub(t, append([]string{"pair"}, args...)...); status != 2 || strings.Contains(out, "registration code:") {
			t.Errorf("pair %q: %d %q", args, status, out)
		}
	}
}

// writeFiles writes files (by their path in folder) that a plugin hello is made of, and gives folder.
func writeFiles(t *testing.T, folder string, files ...string) string {
	t.Helper()
	for _, f := range files {
		file, data := filepath.Join(folder, f), "// "+f
		if filepath.Base(f) == "gasho-plugin.json" {
			data = `{"id":"hello","name":"Hello","version":"0.1.0","api":"1.2","wasm":{"api":"2.0","daemon":"daemon.wasm"}}`
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

// filesIn is all that is in folder: what each file says, and where each link points.
func filesIn(t *testing.T, folder string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			found[path] = "a folder"
		case d.Type()&fs.ModeSymlink != 0:
			found[path], err = os.Readlink(path)
		default:
			var data []byte
			data, err = os.ReadFile(path)
			found[path] = string(data)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// onAPluginsFolder has the commands of the test work on a plugins folder of its own, and gives it.
func onAPluginsFolder(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "plugins")
	t.Setenv("GASHO_PLUGINS_DIR", dir)
	t.Setenv("GASHO_HUB_ENV", "off")
	return dir
}

// source is a plugin with what it is built from: the root and dist can both be added.
var source = []string{"gasho-plugin.json", "daemon.wasm", "src/main.ts", "dist/gasho-plugin.json", "dist/daemon.wasm"}

// A folder that `plugin add` would delete, as it is in the one replaced, is refused with nothing changed.
func TestPluginAddRefusesAFolderItWouldDelete(t *testing.T) {
	for _, c := range []struct {
		name string
		// folder is the one to add, in the plugins folder; through a link elsewhere that points at it.
		folder  string
		through bool
		link    bool
	}{
		{"the plugin's folder, linked", "hello", false, true},
		{"a folder in it, linked", "hello/dist", false, true},
		{"a folder in it, copied", "hello/dist", false, false},
		{"the plugin's folder through a link, linked", "hello", true, true},
		{"a folder in it through a link, linked", "hello/dist", true, true},
		{"a folder in it through a link, copied", "hello/dist", true, false},
		{"the plugin's folder in upper case, linked", "HELLO", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := onAPluginsFolder(t)
			writeFiles(t, filepath.Join(dir, "hello"), source...)
			from := filepath.Join(dir, c.folder)
			if _, err := os.Stat(from); err != nil {
				t.Skip("the disk tells upper and lower case apart")
			}
			if c.through {
				link := filepath.Join(t.TempDir(), "link")
				if err := os.Symlink(from, link); err != nil {
					t.Fatal(err)
				}
				from = link
			}
			args := []string{"plugin", "add", from}
			if c.link {
				args = append(args, "--link")
			}
			before := filesIn(t, dir)
			said, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
			if err != nil {
				t.Fatal(err)
			}
			defer said.Close()
			stderr := os.Stderr
			os.Stderr = said
			status, out := gashoHub(t, args...)
			os.Stderr = stderr
			if status != 1 || out != "" {
				t.Errorf("%d %q", status, out)
			}
			if why, err := os.ReadFile(said.Name()); err != nil || !strings.Contains(string(why), "Move it out of the plugins folder ("+dir+")") {
				t.Errorf("the reason: %q %v", why, err)
			}
			if after := filesIn(t, dir); !maps.Equal(before, after) {
				t.Errorf("changed: %v\nto: %v", before, after)
			}
		})
	}
}

// A plugin added as a link is added again from the same folder, by its own path or by the link's: only the link is
// replaced.
func TestPluginAddLinksTheSameFolderAgain(t *testing.T) {
	dir := onAPluginsFolder(t)
	from := writeFiles(t, filepath.Join(t.TempDir(), "hello"), source...)
	before := filesIn(t, from)
	real, err := filepath.EvalSymlinks(from)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{from, from, filepath.Join(dir, "hello")} {
		if status, out := gashoHub(t, "plugin", "add", "--link", folder); status != 0 {
			t.Fatalf("%s: %d %q", folder, status, out)
		}
		if to, err := os.Readlink(filepath.Join(dir, "hello")); err != nil || to != real {
			t.Errorf("%s: a link to %q %v", folder, to, err)
		}
	}
	if after := filesIn(t, from); !maps.Equal(before, after) {
		t.Errorf("changed: %v\nto: %v", before, after)
	}
}

// A folder elsewhere replaces the plugin's folder, linked or copied, and stays as it was; so does one beside it whose
// name begins with the plugin's id.
func TestPluginAddReplacesFromAFolderElsewhere(t *testing.T) {
	for _, link := range []bool{true, false} {
		for _, beside := range []bool{true, false} {
			t.Run(fmt.Sprintf("link %v, beside %v", link, beside), func(t *testing.T) {
				dir := onAPluginsFolder(t)
				target := writeFiles(t, filepath.Join(dir, "hello"), "gasho-plugin.json", "daemon.wasm", "old.js")
				from := filepath.Join(t.TempDir(), "hello")
				if beside {
					from = filepath.Join(dir, "hello-src")
				}
				writeFiles(t, from, source...)
				before := filesIn(t, from)
				args := []string{"plugin", "add", from}
				if link {
					args = append(args, "--link")
				}
				if status, out := gashoHub(t, args...); status != 0 {
					t.Fatalf("%d %q", status, out)
				}
				st, err := os.Lstat(target)
				if err != nil || (st.Mode()&fs.ModeSymlink != 0) != link {
					t.Errorf("%v %v", st, err)
				}
				if _, err := os.Stat(filepath.Join(target, "src", "main.ts")); err != nil {
					t.Error(err)
				}
				if _, err := os.Stat(filepath.Join(target, "old.js")); err == nil {
					t.Error("the old folder stays")
				}
				if after := filesIn(t, from); !maps.Equal(before, after) {
					t.Errorf("changed: %v\nto: %v", before, after)
				}
			})
		}
	}
}

// The plugin's folder added as a copy of itself is what it was: the copy is made before the folder is removed.
func TestPluginAddCopiesThePluginsOwnFolder(t *testing.T) {
	dir := onAPluginsFolder(t)
	from := writeFiles(t, filepath.Join(dir, "hello"), source...)
	before := filesIn(t, dir)
	if status, out := gashoHub(t, "plugin", "add", from); status != 0 {
		t.Fatalf("%d %q", status, out)
	}
	if after := filesIn(t, dir); !maps.Equal(before, after) {
		t.Errorf("changed: %v\nto: %v", before, after)
	}
}

// A plugin of the old make (web.js, daemon.js; 4rtofl/Gasho.Hub#408) is not added, copied or linked, and leaves nothing;
// `plugin list` shows one added before by its name and version, with why it does not run.
func TestPluginAddRefusesAPluginOfTheOldMakeAndListShowsOneAddedBefore(t *testing.T) {
	dir := onAPluginsFolder(t)
	from := writeFiles(t, filepath.Join(t.TempDir(), "hello"), source...)
	if err := os.WriteFile(filepath.Join(from, "gasho-plugin.json"), []byte(`{"id":"hello","name":"Hello","version":"0.1.0","api":"1.2","web":{"js":"web.js"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"plugin", "add", from}, {"plugin", "add", "--link", from}} {
		said, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
		if err != nil {
			t.Fatal(err)
		}
		defer said.Close()
		stderr := os.Stderr
		os.Stderr = said
		status, out := gashoHub(t, args...)
		os.Stderr = stderr
		if why, err := os.ReadFile(said.Name()); err != nil || status != 1 || out != "" ||
			!strings.Contains(string(why), "このプラグインは古い作り（web.js・daemon.js）なので、この Gasho では使えません。") {
			t.Errorf("%v: %d %q %q %v", args, status, out, why, err)
		}
		if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
			t.Errorf("%v: left %v %v", args, left, err)
		}
	}
	if err := os.Symlink(from, filepath.Join(dir, "hello")); err != nil {
		t.Fatal(err)
	}
	if status, out := gashoHub(t, "plugin", "list"); status != 0 || !strings.Contains(out, "Hello 0.1.0") ||
		!strings.Contains(out, "このプラグインは古い作り（web.js・daemon.js）なので、動かせません。新しいバージョンに更新してください。") {
		t.Errorf("list: %d %q", status, out)
	}
}
