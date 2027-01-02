// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package latest is the latest published versions of gasho-daemon, of the Gasho server and of gasho-senju: latest.ts of the
// TypeScript gasho-hub (4rtofl/Gasho.Legacy 3cbef57), which asked npm, and src/latest.rs of the Rust one, which reads
// them from gasho.4rtofl.org (Gasho.Hub#4): <base>/latest.json is the latest release's manifest.json,
// {"version": "1.2.3", "platforms": {...}}, and is 404 while there are pre-releases only. Browsers show them beside
// what each working server, the Gasho server and each Senju run, and offer the updates. gasho-senju's was added with
// the update of the Senjus from Gasho (4rtofl/Gasho.Epic#1979): looked up with the two others, at the same times.
//
// The relay puts Check.Latest in snapshot.latest (absent with GASHO_LATEST_CHECK=off: Enabled) and passes each new
// state on to browsers (Subscribe). A browser's latest.check is Check.Check(ctx, true), which the relay is to call.
//
// They are always the latest releases' (<base>/latest.json): the Gasho server has no release channel any more
// (4rtofl/Gasho.Hub#333, docs/compatibility.md). The screen offers an update only to a newer version than the one
// running.
package latest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"go.laravel.com/httpclient"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
)

const (
	// DaemonReleasesEnv is where gasho-daemon's releases are (the same name and default as gasho-daemon's
	// install.rs).
	DaemonReleasesEnv     = "GASHO_DAEMON_RELEASES"
	DefaultDaemonReleases = "https://gasho.4rtofl.org/daemon"
	// HubReleasesEnv is where the Gasho server's releases are.
	HubReleasesEnv     = "GASHO_HUB_RELEASES"
	DefaultHubReleases = "https://gasho.4rtofl.org/hub"
	// SenjuReleasesEnv is where gasho-senju's releases are.
	SenjuReleasesEnv     = "GASHO_SENJU_RELEASES"
	DefaultSenjuReleases = "https://gasho.4rtofl.org/senju"
	// CheckEnv set to "off" turns the look-ups off.
	CheckEnv = "GASHO_LATEST_CHECK"
)

// Interval is how often the versions are looked up (timers.rs's latest timer).
const Interval = 30 * time.Minute

const (
	// minRecheckMs: a browser's "check now" does not look them up again sooner than this after the last time.
	minRecheckMs  int64 = 15_000
	lookupTimeout       = 60 * time.Second
	// jsonLimit: a latest.json is a few hundred bytes; past this it is not one.
	jsonLimit = 1024 * 1024
)

// Enabled says whether the versions are looked up: not with GASHO_LATEST_CHECK=off.
func Enabled() bool { return os.Getenv(CheckEnv) != "off" }

// Which is which program's version.
type Which int

const (
	Daemon Which = iota
	Hub
	Senju
)

// Lookup looks a latest version up: the version, "" while none is published (404), or why it could not be read.
type Lookup func(ctx context.Context, which Which) (string, error)

// Compare is -1, 0 or 1 as a is older than, the same as, or newer than b (x.y.z, each part a number; a part that is
// not counts as 0).
func Compare(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		x, y := part(pa, i), part(pb, i)
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}
	}
	return 0
}

func part(parts []string, i int) uint64 {
	if i >= len(parts) {
		return 0
	}
	var n uint64
	for _, r := range parts[i] {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + uint64(r-'0')
	}
	return n
}

// IsVersion is x.y.z, each part 1 to 9 digits (latest.ts's VERSION_RE).
func IsVersion(v string) bool {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if len(p) < 1 || len(p) > 9 {
			return false
		}
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				return false
			}
		}
	}
	return true
}

// ParseLatest is the version a latest.json says. It fails when it is not JSON or says no version.
func ParseLatest(text []byte) (string, error) {
	var v any
	if err := json.Unmarshal(text, &v); err != nil {
		return "", fmt.Errorf("latest.json が JSON ではありません：%v", err)
	}
	if m, ok := v.(map[string]any); ok {
		if s, ok := m["version"].(string); ok && IsVersion(s) {
			return s, nil
		}
	}
	return "", errors.New("latest.json に版がありません。")
}

// FetchLatest reads <base>/latest.json with Laravel Go's HTTP client, from the application of ctx.
func FetchLatest(ctx context.Context, base string) (string, error) {
	url := strings.TrimRight(base, "/") + "/latest.json"
	res, err := httpclient.UserAgent("gasho-hub/"+version.Version).
		AcceptJSON().
		TotalTimeout(lookupTimeout).
		Get(ctx, url)
	if err != nil {
		return "", fmt.Errorf("%s を読めませんでした：%v", url, err)
	}
	switch res.Status {
	case 200:
	case 404:
		return "", nil
	default:
		return "", fmt.Errorf("%s を読めませんでした：HTTP %d", url, res.Status)
	}
	if len(res.Body) > jsonLimit {
		return "", fmt.Errorf("%s を読めませんでした：大きすぎます", url)
	}
	v, err := ParseLatest(res.Body)
	if err != nil {
		return "", fmt.Errorf("%s: %v", url, err)
	}
	return v, nil
}

func base(env, def string) string {
	if b := os.Getenv(env); b != "" {
		return b
	}
	return def
}

// ReleasesLookup is the look-ups of gasho.4rtofl.org (or what GASHO_DAEMON_RELEASES, GASHO_HUB_RELEASES and
// GASHO_SENJU_RELEASES say), read as it is made.
func ReleasesLookup() Lookup {
	daemon := base(DaemonReleasesEnv, DefaultDaemonReleases)
	hub := base(HubReleasesEnv, DefaultHubReleases)
	senju := base(SenjuReleasesEnv, DefaultSenjuReleases)
	return func(ctx context.Context, which Which) (string, error) {
		switch which {
		case Daemon:
			return FetchLatest(ctx, daemon)
		case Senju:
			return FetchLatest(ctx, senju)
		}
		return FetchLatest(ctx, hub)
	}
}

// State is the latest versions as browsers get them (LatestVersions in @gasho/protocol).
type State struct {
	Checking  bool   `json:"checking,omitempty"`
	CheckedAt int64  `json:"checkedAt,omitempty"`
	Daemon    string `json:"daemon,omitempty"`
	Error     string `json:"error,omitempty"`
	Hub       string `json:"hub,omitempty"`
	HubError  string `json:"hubError,omitempty"`
	// Senju is gasho-senju's: absent while it could not be looked up yet. It has no error of its own: the screens
	// offer no update of a Senju without it.
	Senju string `json:"senju,omitempty"`
}

// Check is the latest versions, kept and looked up again.
type Check struct {
	lookup   Lookup
	mu       sync.Mutex
	state    State
	watchers map[chan json.RawMessage]struct{}
}

// New keeps the versions lookup finds.
func New(lookup Lookup) *Check {
	return &Check{lookup: lookup, watchers: map[chan json.RawMessage]struct{}{}}
}

// State is what is known now.
func (c *Check) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Latest is what is known now, in JSON: snapshot.latest.
func (c *Check) Latest() json.RawMessage {
	b, _ := json.Marshal(c.State())
	return b
}

// Subscribe gives a channel that gets each new state (Latest), and the function that stops it. A receiver that falls
// behind gets the newest state in place of the one it had not read.
func (c *Check) Subscribe() (<-chan json.RawMessage, func()) {
	ch := make(chan json.RawMessage, 16)
	c.mu.Lock()
	c.watchers[ch] = struct{}{}
	c.mu.Unlock()
	return ch, func() {
		c.mu.Lock()
		delete(c.watchers, ch)
		c.mu.Unlock()
	}
}

// emit tells the watchers of the state; c.mu is held.
func (c *Check) emit() {
	b, _ := json.Marshal(c.state)
	for ch := range c.watchers {
		select {
		case ch <- b:
			continue
		default:
		}
		// Full: the oldest makes way.
		select {
		case <-ch:
		default:
		}
		select {
		case ch <- b:
		default:
		}
	}
}

// Start looks the versions up now, in its own goroutine; the timer looks them up again every Interval.
func (c *Check) Start(ctx context.Context) {
	hublog.Go(func() { c.Check(ctx, false) })
}

// Check looks the versions up, unless a look-up is under way (or, when a browser asked, one was just done: what is
// known is said again).
func (c *Check) Check(ctx context.Context, asked bool) {
	c.mu.Lock()
	if c.state.Checking {
		c.mu.Unlock()
		return
	}
	if asked && c.state.CheckedAt != 0 && auth.NowMs()-c.state.CheckedAt < minRecheckMs {
		c.emit()
		c.mu.Unlock()
		return
	}
	c.state.Checking = true
	c.emit()
	c.mu.Unlock()
	c.lookUp(ctx)
	c.mu.Lock()
	c.emit()
	c.mu.Unlock()
}

// lookUp looks the versions up and keeps them; c.state.Checking is set, and lookUp clears it.
func (c *Check) lookUp(ctx context.Context) {
	// Each on its own: the Gasho server's is not there until its first release (404).
	type found struct {
		version string
		err     error
	}
	daemonCh := make(chan found, 1)
	hublog.Go(func() {
		v, err := c.lookup(ctx, Daemon)
		daemonCh <- found{v, err}
	})
	senjuCh := make(chan found, 1)
	hublog.Go(func() {
		v, err := c.lookup(ctx, Senju)
		senjuCh <- found{v, err}
	})
	hv, herr := c.lookup(ctx, Hub)
	d, s := <-daemonCh, <-senjuCh

	c.mu.Lock()
	defer c.mu.Unlock()
	before := c.state
	next := State{CheckedAt: auth.NowMs()}
	switch {
	case d.err != nil:
		next.Daemon = before.Daemon
		next.Error = "最新の版を調べられませんでした：" + d.err.Error()
	case d.version == "":
		next.Daemon = before.Daemon
		next.Error = "gasho-daemon の版は、まだ公開されていません。"
	default:
		next.Daemon = d.version
	}
	switch {
	case herr != nil:
		next.Hub = before.Hub
		next.HubError = "Gasho サーバーの最新の版を調べられませんでした：" + herr.Error()
	case hv == "":
		next.Hub = before.Hub
		next.HubError = "Gasho サーバーの版は、まだ公開されていません。"
	default:
		next.Hub = hv
	}
	// gasho-senju's: the one known is kept while it cannot be read, as the two others.
	next.Senju = before.Senju
	if s.err == nil && s.version != "" {
		next.Senju = s.version
	}
	c.state = next
}
