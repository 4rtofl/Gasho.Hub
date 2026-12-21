// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// The Gasho server has no release channel and no On/Off of Beta features any more (4rtofl/Gasho.Hub#333); what the
// apps still read of them is answered as it was (docs/compatibility.md).

// mobileBeta are the ids of the Beta features Gasho.Mobile says it knows (its BETA_FEATURES, Gasho.Mobile c6e0b85).
var mobileBeta = []any{"prompt-tools", "unified-accounts", "session-tab-pin", "senju", "reply-data-table"}

// formerTrial are the ids of the Beta features on trial when the list (go/internal/beta/features.json) was taken
// away, in its order: every one is told, but wasm-plugins (Gasho.Mobile knows no wasm; gasho-daemon says wasmApi).
var formerTrial = []any{"sidebar-items", "unified-accounts", "prompt-tools", "qwen-code", "worktree-remove-background",
	"session-tab-pin", "reactions", "senju", "reply-data-table", "ctrl-enter-send", "chat-attachments",
	"session-account-switch", "scheduled-messages", "tab-question-bubble", "plugin-session-run", "antigravity-usage",
	"cvp-model-label", "tab-shortcuts", "model-catalog", "github-ref-cards"}

// mobileFeatureFields are the fields of Gasho.Mobile's BetaFeature (core/protocol Beta.kt), judge left out: it is
// optional there.
var mobileFeatureFields = []string{"chosen", "default", "description", "enabled", "epic", "id", "missing", "name", "on", "requires", "status"}

// daemonNotSent asks the Gasho server something it answers (worktree.name) and reads up to the answer: what was sent
// to the gasho-daemon before it holds no message of the type.
func daemonNotSent(t *testing.T, daemon *peer, typ string) {
	t.Helper()
	daemon.send(map[string]any{"type": "worktree.name", "requestId": "not-sent", "path": "/home/rg/x", "name": "x"})
	for {
		m := daemon.next("")
		if m["type"] == typ {
			t.Fatalf("sent: %v", m)
		}
		if m["type"] == "worktree.name.result" && m["requestId"] == "not-sent" {
			return
		}
	}
}

// Neither server.channel.set nor beta.set is taken, nor answered (as an older Gasho server passed what it did not
// know by): nothing is kept in hub.db, nobody is told a channel.
func TestNoReleaseChannelNorOnOffIsSetOrKept(t *testing.T) {
	h := start(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, _, _, cookie := h.registered("1.40.0")
	browser, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	if s := browser.next("snapshot")["server"].(map[string]any); s["releaseChannel"] != nil {
		t.Fatalf("snapshot: %v", s)
	}

	// A gasho-daemon is told no channel as it connects.
	daemon, _ := h.dial("/ws/daemon", nil)
	daemon.send(map[string]any{"type": "hello", "machineId": m["deviceId"], "token": m["token"], "daemonVersion": "1.40.0"})
	daemon.next("welcome")
	daemonNotSent(t, daemon, "release.channel")

	browser.send(map[string]any{"type": "server.channel.set", "requestId": "a", "channel": "stable"})
	browser.send(map[string]any{"type": "beta.set", "requestId": "b", "id": "senju", "on": false})
	browser.notSent("server.result")
	daemonNotSent(t, daemon, "release.channel")
	daemonNotSent(t, daemon, "beta")

	if v, kept, err := store.GetMeta(h.ctx, "release_channel"); kept || err != nil {
		t.Fatalf("release_channel: %q %v %v", v, kept, err)
	}
	if n, err := db.Select[int64](h.ctx, "SELECT COUNT(*) FROM beta_features"); err != nil || n[0] != 0 {
		t.Fatalf("beta_features: %v %v", n, err)
	}
}

// Gasho.Mobile says the Beta features it knows and reads them in the snapshot's beta and in beta: each is told as it
// was, every field there, and On and enabled whatever was chosen before, the gasho-daemons and the channel hub.db
// kept.
func TestGashoMobileIsToldTheBetaFeaturesItKnowsAsOnAndEnabled(t *testing.T) {
	h := start(t)
	// What an older Gasho server kept: Stable, and senju turned Off.
	if err := store.SetMeta(h.ctx, "release_channel", "stable"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(h.ctx, "INSERT INTO beta_features (id, choice) VALUES ('senju', 0)"); err != nil {
		t.Fatal(err)
	}
	h.restart()
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "Pixel"}, nil)
	cookie := strings.Split(headers.Get("Set-Cookie"), ";")[0]
	phone, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}

	// No gasho-daemon is connected: told enabled all the same.
	check := func(where string, told map[string]any) {
		t.Helper()
		info := told["beta"].(map[string]any)
		if info["channel"] != "beta" || !reflect.DeepEqual(info["concluded"], []any{}) {
			t.Fatalf("%s: %v", where, info)
		}
		for _, id := range mobileBeta {
			f := featureIn(t, told, id.(string))
			var keys []string
			for k := range f {
				if k != "judge" {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			if !slices.Equal(keys, mobileFeatureFields) {
				t.Fatalf("%s: %s: fields %v", where, id, keys)
			}
			if f["on"] != true || f["enabled"] != true || f["chosen"] != false || f["default"] != true ||
				!reflect.DeepEqual(f["missing"], []any{}) || f["status"] != "trial" || f["name"] == "" || f["epic"] == "" {
				t.Fatalf("%s: %s: %v", where, id, f)
			}
		}
	}
	snapshot := phone.next("snapshot")
	var ids []any
	for _, f := range snapshot["beta"].(map[string]any)["features"].([]any) {
		ids = append(ids, f.(map[string]any)["id"])
	}
	if !reflect.DeepEqual(ids, formerTrial) {
		t.Fatalf("ids %v, want %v", ids, formerTrial)
	}
	check("snapshot", snapshot)
	phone.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}, "beta": mobileBeta})
	check("beta", phone.next("beta"))

	// What it is told does not change as gasho-daemons come and go: not told again.
	_, daemon, _, _ := h.registered("1.40.0")
	daemon.c.CloseNow()
	phone.notSent("beta")
}

// An older gasho-daemon, that says the Beta features it knows (betaFeatures) and turns on those it is told enabled
// (beta), is told every one it knows of those that were on trial; a newer one, that says none, is told nothing of
// them.
func TestAnOlderGashoDaemonIsToldTheBetaFeaturesItKnowsEnabled(t *testing.T) {
	h := start(t)
	_, older, _, _ := h.registered("1.102.0")
	older.send(map[string]any{"type": "capabilities", "betaFeatures": []any{"reply-data-table", "senju", "gone", "Not an id"}})
	if got := enabledOf(older.next("beta")); !reflect.DeepEqual(got, []any{"senju", "reply-data-table"}) {
		t.Fatalf("older: %v", got)
	}

	_, newer, _, _ := h.registered("1.103.0")
	newer.send(map[string]any{"type": "capabilities", "canLaunch": true})
	daemonNotSent(t, newer, "beta")
}

// The Senjus are always taken; a gasho-daemon that says it handles them (canSenju), or an older one that says it
// knows the Beta feature senju, is told them; one that says neither is not.
func TestTheSenjusAreTakenAndToldToAGashoDaemonThatSaysCanSenju(t *testing.T) {
	h := start(t)
	// senju turned Off before, on Stable: it makes no difference now.
	if err := store.SetMeta(h.ctx, "release_channel", "stable"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(h.ctx, "INSERT INTO beta_features (id, choice) VALUES ('senju', 0)"); err != nil {
		t.Fatal(err)
	}
	h.restart()
	machine, daemon, browser, cookie := h.registered("1.103.0")
	daemon.send(map[string]any{"type": "capabilities", "canSenju": true})
	daemon.next("senju")
	if m := browser.next("machine")["machine"].(map[string]any); m["id"] != machine || m["canSenju"] != true {
		t.Fatalf("machine: %v", m)
	}
	daemonNotSent(t, daemon, "beta")

	id, token := h.pairSenju("desktop")
	h.connectSenju(id, token, daemon)
	browser.send(map[string]any{"type": "senju.policy.set", "requestId": "p", "device": id, "policy": "operate"})
	if r := resultOf(t, browser, "p"); r["ok"] != true {
		t.Fatalf("policy.set: %v", r)
	}

	// Said again without it: told no more.
	daemon.send(map[string]any{"type": "capabilities"})
	daemon.send(screenRequest("r1", "s1", id, screenshot, ""))
	daemon.send(map[string]any{"type": "worktree.name", "requestId": "w", "path": "/home/rg/x", "name": "x"})
	if m := daemon.next("screen.result", "worktree.name.result"); m["type"] != "worktree.name.result" {
		t.Fatalf("relayed without canSenju: %v", m)
	}

	// An older gasho-daemon that says it knows senju.
	_, older, _, _ := h.registered("1.102.0")
	older.send(map[string]any{"type": "capabilities", "betaFeatures": []any{"senju"}})
	older.next("senju")

	// The snapshot has the Senjus.
	if page := h.browserOfSnapshot(cookie); senjuOf(t, map[string]any{"devices": page["senju"]}, id)["name"] != "desktop" {
		t.Fatalf("snapshot: %v", page["senju"])
	}
}

// featureIn is the state of the Beta feature id in what a browser was told (beta of a snapshot or of a beta message).
func featureIn(t *testing.T, m map[string]any, id string) map[string]any {
	t.Helper()
	for _, f := range m["beta"].(map[string]any)["features"].([]any) {
		if f.(map[string]any)["id"] == id {
			return f.(map[string]any)
		}
	}
	t.Fatalf("no %s: %v", id, m["beta"])
	return nil
}

// enabledOf is enabled of what a gasho-daemon was told.
func enabledOf(m map[string]any) []any { return m["enabled"].([]any) }
