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
	"github.com/4rtofl/Gasho.Hub/go/internal/channel"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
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
	c := New(func(_ context.Context, which Which, _ channel.Channel) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		asked++
		q := answers[which]
		if len(q) == 0 {
			return "", errors.New("no more")
		}
		answers[which] = q[1:]
		return q[0].version, q[0].err
	}).WithChannel(func(context.Context) channel.Channel { return channel.Beta }, "")
	seen, stop := c.Subscribe()
	defer stop()
	ctx := context.Background()
	c.Check(ctx, false)
	now := c.State()
	if now.Channel != channel.Beta || now.Daemon != "1.0.0" || now.Error != "" || now.Hub != "" || now.HubError != "Gasho サーバーの版は、まだ公開されていません。" {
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
	if asked != 2 {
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
		case "/daemon/stable/latest.json":
			_, _ = w.Write([]byte(`{"version":"1.9.0","platforms":{}}`))
		case "/hub/stable/latest.json":
			_, _ = w.Write([]byte(`{"version":"1.8.0","platforms":{}}`))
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
	if v, err := lookup(ctx, Daemon, channel.Beta); v != "2.0.0" || err != nil {
		t.Errorf("daemon %q %v", v, err)
	}
	if v, err := lookup(ctx, Hub, channel.Beta); v != "" || err != nil {
		t.Errorf("hub %q %v", v, err)
	}
	if v, err := lookup(ctx, Daemon, channel.Stable); v != "1.9.0" || err != nil {
		t.Errorf("stable daemon %q %v", v, err)
	}
	if v, err := lookup(ctx, Hub, channel.Stable); v != "1.8.0" || err != nil {
		t.Errorf("stable hub %q %v", v, err)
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
	if ChannelBase("https://x/hub/", channel.Stable) != "https://x/hub/stable" || ChannelBase("https://x/hub", channel.Beta) != "https://x/hub" {
		t.Error("ChannelBase")
	}
}

// fixed answers each channel's versions as given.
func fixed(versions map[channel.Channel][2]string, asked *[]channel.Channel) Lookup {
	var mu sync.Mutex
	return func(_ context.Context, which Which, ch channel.Channel) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if which == Hub && asked != nil {
			*asked = append(*asked, ch)
		}
		return versions[ch][which], nil
	}
}

func TestTheVersionsAreThoseOfTheChannelSet(t *testing.T) {
	ch := channel.Beta
	var asked []channel.Channel
	c := New(fixed(map[channel.Channel][2]string{
		channel.Beta:   {"1.50.0", "1.45.0"},
		channel.Stable: {"1.41.0", "1.42.0"},
	}, &asked)).WithChannel(func(context.Context) channel.Channel { return ch }, "1.44.0")
	ctx := context.Background()

	// Nothing set: Beta, as before.
	c.Check(ctx, false)
	if s := c.State(); s.Channel != channel.Beta || s.Daemon != "1.50.0" || s.Hub != "1.45.0" || s.HubAhead {
		t.Errorf("beta %+v", s)
	}

	// Stable: only stable.json's versions. 1.42.0 is older than 1.44.0, which runs: said as it is, with HubAhead, and
	// not newer than the one running, so no update.
	ch = channel.Stable
	c.ChannelChanged(ctx)
	s := c.State()
	if s.Channel != channel.Stable || s.Daemon != "1.41.0" || s.Hub != "1.42.0" || !s.HubAhead || s.Error != "" || s.HubError != "" {
		t.Errorf("stable %+v", s)
	}
	if Compare(s.Hub, "1.44.0") > 0 {
		t.Error("an older version is an update")
	}
	var m map[string]any
	_ = json.Unmarshal(c.Latest(), &m)
	if m["channel"] != "stable" || m["hubAhead"] != true || m["hub"] != "1.42.0" {
		t.Errorf("%v", m)
	}
	if len(asked) != 2 || asked[0] != channel.Beta || asked[1] != channel.Stable {
		t.Errorf("asked %v", asked)
	}
}

func TestOnStableANewerVersionIsAnUpdateAndTheRunningOneIsNotAhead(t *testing.T) {
	for _, running := range []string{"1.40.0", "1.42.0"} {
		c := New(fixed(map[channel.Channel][2]string{channel.Stable: {"1.41.0", "1.42.0"}}, nil)).
			WithChannel(func(context.Context) channel.Channel { return channel.Stable }, running)
		c.Check(context.Background(), false)
		if s := c.State(); s.Hub != "1.42.0" || s.HubAhead {
			t.Errorf("%s: %+v", running, s)
		}
	}
	if New(nil).running != version.Version {
		t.Error("running")
	}
}

func TestWhatWasKnownOfAnotherChannelIsNotKept(t *testing.T) {
	ch := channel.Beta
	c := New(fixed(map[channel.Channel][2]string{channel.Beta: {"1.50.0", "1.45.0"}}, nil)).
		WithChannel(func(context.Context) channel.Channel { return ch }, "1.44.0")
	c.Check(context.Background(), false)
	// Stable while stable.json is not there yet (404).
	ch = channel.Stable
	c.ChannelChanged(context.Background())
	s := c.State()
	if s.Daemon != "" || s.Hub != "" || s.HubAhead || s.Error != "Stable の gasho-daemon の版は、まだ公開されていません。" ||
		s.HubError != "Stable の Gasho サーバーの版は、まだ公開されていません。" {
		t.Errorf("%+v", s)
	}
}

func TestAChannelSetDuringALookUpIsLookedUpAfterIt(t *testing.T) {
	ch := channel.Beta
	var mu sync.Mutex
	started, release := make(chan struct{}), make(chan struct{})
	first := true
	var asked []channel.Channel
	c := New(func(_ context.Context, which Which, got channel.Channel) (string, error) {
		mu.Lock()
		if which == Hub {
			asked = append(asked, got)
		}
		wait := first && which == Hub
		if wait {
			first = false
		}
		mu.Unlock()
		if wait {
			close(started)
			<-release
		}
		return "1.0.0", nil
	}).WithChannel(func(context.Context) channel.Channel {
		mu.Lock()
		defer mu.Unlock()
		return ch
	}, "1.0.0")
	done := make(chan struct{})
	go func() {
		c.Check(context.Background(), false)
		close(done)
	}()
	<-started
	mu.Lock()
	ch = channel.Stable
	mu.Unlock()
	c.ChannelChanged(context.Background())
	close(release)
	<-done
	if s := c.State(); s.Channel != channel.Stable || s.Checking {
		t.Errorf("%+v", s)
	}
	if len(asked) != 2 || asked[1] != channel.Stable {
		t.Errorf("%v", asked)
	}
}
