// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package latest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
)

func TestALatestJSONSaysItsVersion(t *testing.T) {
	if v, err := ParseLatest([]byte(`{"version":"1.2.3","platforms":{}}`)); v != "1.2.3" || err != nil {
		t.Errorf("%q %v", v, err)
	}
	for _, bad := range []string{`{"version":"1.2"}`, `{"version":"v1.2.3"}`, "<html>"} {
		if _, err := ParseLatest([]byte(bad)); err == nil {
			t.Errorf("%s", bad)
		}
	}
	if !IsVersion("0.41.0") || IsVersion("1.2.3-beta") || IsVersion("1234567890.0.0") {
		t.Error("IsVersion")
	}
}

type answer struct {
	version string
	err     error
}

func TestKeptWhenALookUpFailsAndAskedAgainOnlyAfterAWhile(t *testing.T) {
	var mu sync.Mutex
	answers := map[Which][]answer{
		Daemon: {{"1.0.0", nil}, {"", errors.New("HTTP 500")}, {"1.0.1", nil}},
		Hub:    {{"", nil}, {"1.1.0", nil}, {"", errors.New("timeout")}},
	}
	asked := 0
	c := New(func(_ context.Context, which Which) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		asked++
		q := answers[which]
		if len(q) == 0 {
			return "", errors.New("no more")
		}
		answers[which] = q[1:]
		return q[0].version, q[0].err
	})
	seen, stop := c.Subscribe()
	defer stop()
	ctx := context.Background()
	c.Check(ctx, false)
	now := c.State()
	if now.Daemon != "1.0.0" || now.Error != "" || now.Hub != "" || now.HubError != "Gasho サーバーの版は、まだ公開されていません。" {
		t.Errorf("%+v", now)
	}
	next := func() map[string]any {
		var m map[string]any
		_ = json.Unmarshal(<-seen, &m)
		return m
	}
	if m := next(); m["checking"] != true {
		t.Errorf("first %v", m)
	}
	if m := next(); m["checking"] != nil {
		t.Errorf("second %v", m)
	}

	// Just looked up: a browser's "check now" is answered with what is known.
	c.Check(ctx, true)
	// gasho-daemon's, the Gasho server's and gasho-senju's, once each.
	if asked != 3 {
		t.Errorf("asked %d", asked)
	}
	if m := next(); m["daemon"] != "1.0.0" {
		t.Errorf("%v", m)
	}

	c.Check(ctx, false)
	failed := c.State()
	if failed.Daemon != "1.0.0" || failed.Error != "最新の版を調べられませんでした：HTTP 500" || failed.Hub != "1.1.0" || failed.HubError != "" || failed.Checking {
		t.Errorf("%+v", failed)
	}

	c.Check(ctx, false)
	after := c.State()
	if after.Daemon != "1.0.1" || after.Error != "" || after.Hub != "1.1.0" || after.HubError != "Gasho サーバーの最新の版を調べられませんでした：timeout" {
		t.Errorf("%+v", after)
	}
	if got := string(c.Latest()); !strings.Contains(got, `"checkedAt":`) || strings.Contains(got, "checking") {
		t.Errorf("%s", got)
	}
}

func TestReleasesAreLookedUpWithTheApplicationsHTTPClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.UserAgent(), "gasho-hub/") {
			w.WriteHeader(400)
			return
		}
		switch r.URL.Path {
		case "/daemon/latest.json":
			_, _ = w.Write([]byte(`{"version":"2.0.0","platforms":{}}`))
		case "/hub/latest.json":
			w.WriteHeader(404)
		default:
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	t.Setenv(DaemonReleasesEnv, srv.URL+"/daemon/")
	t.Setenv(HubReleasesEnv, srv.URL+"/hub")
	a, err := app.New(filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx := a.Context(context.Background())
	lookup := ReleasesLookup()
	if v, err := lookup(ctx, Daemon); v != "2.0.0" || err != nil {
		t.Errorf("daemon %q %v", v, err)
	}
	if v, err := lookup(ctx, Hub); v != "" || err != nil {
		t.Errorf("hub %q %v", v, err)
	}
	if _, err := FetchLatest(ctx, srv.URL+"/other"); err == nil || err.Error() != srv.URL+"/other/latest.json を読めませんでした：HTTP 500" {
		t.Errorf("%v", err)
	}
}

func TestOffTurnsTheLookUpsOff(t *testing.T) {
	t.Setenv(CheckEnv, "off")
	if Enabled() {
		t.Error("off")
	}
	t.Setenv(CheckEnv, "")
	if !Enabled() {
		t.Error("on")
	}
}

func TestVersionsCompareByEachPart(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0}, {"1.2.10", "1.2.9", 1}, {"1.10.0", "1.9.9", 1}, {"2.0.0", "10.0.0", -1}, {"1.2", "1.2.0", 0},
	} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%s, %s) = %d", c.a, c.b, got)
		}
	}
}
