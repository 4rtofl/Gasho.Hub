// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/channel"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

func TestTheReleaseChannelIsBetaUntilSetAndEveryoneIsToldOfIt(t *testing.T) {
	changed := make(chan struct{}, 4)
	h := startWith(t, relay.Sources{ChannelChanged: func() { changed <- struct{}{} }})

	// Nothing set: Beta, in the snapshot and to a gasho-daemon as it connects.
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	cookie := strings.Split(headers.Get("Set-Cookie"), ";")[0]
	browser, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	if s := browser.next("snapshot")["server"].(map[string]any); s["releaseChannel"] != "beta" {
		t.Fatalf("snapshot: %v", s)
	}
	daemon, _ := h.dial("/ws/daemon", nil)
	daemon.send(map[string]any{"type": "hello", "machineId": m["deviceId"], "token": m["token"], "daemonVersion": "1.40.0"})
	daemon.next("welcome")
	if got := daemon.next("release.channel"); got["channel"] != "beta" {
		t.Fatalf("hello: %v", got)
	}
	browser.next("machine")

	// Set to Stable: kept, and told to the browsers, the gasho-daemons and the look-ups of the latest versions.
	browser.send(map[string]any{"type": "server.channel.set", "requestId": "a", "channel": "stable"})
	if s := browser.next("server")["server"].(map[string]any); s["releaseChannel"] != "stable" {
		t.Fatalf("server: %v", s)
	}
	if got := daemon.next("release.channel"); got["channel"] != "stable" {
		t.Fatalf("daemon: %v", got)
	}
	if r := browser.next("server.result"); r["requestId"] != "a" || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("result: %v", r)
	}
	<-changed
	if c, err := channel.Get(h.ctx); c != channel.Stable || err != nil {
		t.Fatalf("kept: %q %v", c, err)
	}

	// The same again: answered, nothing to tell.
	browser.send(map[string]any{"type": "server.channel.set", "requestId": "b", "channel": "stable"})
	if r := browser.next("server", "server.result"); r["type"] != "server.result" || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("same: %v", r)
	}
	select {
	case <-changed:
		t.Fatal("told of no change")
	default:
	}

	// Not a channel.
	for i, bad := range []any{"nightly", "", 1, nil} {
		rid := string(rune('c' + i))
		browser.send(map[string]any{"type": "server.channel.set", "requestId": rid, "channel": bad})
		if r := browser.next("server.result"); r["requestId"] != rid || r["result"].(map[string]any)["error"] != "チャネルの指定が正しくありません（beta か stable）。" {
			t.Fatalf("%v: %v", bad, r)
		}
	}

	// Kept across a restart: a gasho-daemon that connects again is told Stable.
	h.restart()
	again, _ := h.dial("/ws/daemon", nil)
	again.send(map[string]any{"type": "hello", "machineId": m["deviceId"], "token": m["token"], "daemonVersion": "1.40.0"})
	again.next("welcome")
	if got := again.next("release.channel"); got["channel"] != "stable" {
		t.Fatalf("again: %v", got)
	}
	other, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	if s := other.next("snapshot")["server"].(map[string]any); s["releaseChannel"] != "stable" {
		t.Fatalf("snapshot again: %v", s)
	}

	// Back to Beta.
	other.send(map[string]any{"type": "server.channel.set", "requestId": "z", "channel": "beta"})
	if got := again.next("release.channel"); got["channel"] != "beta" {
		t.Fatalf("beta: %v", got)
	}
}
