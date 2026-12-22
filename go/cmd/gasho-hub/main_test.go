// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"context"
	"fmt"
	"io"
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
