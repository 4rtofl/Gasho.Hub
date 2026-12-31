// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const checkTooOld = "この working server の gasho-daemon は古いため、worktree が残っているかを確かめられません。gasho-daemon を更新してください。"

// 4rtofl/Gasho.Epic#1082: worktree.check is relayed to a gasho-daemon that says canCheckWorktrees and to no other, its
// answer goes back as it is, and it is not recorded as an operation.
func TestWhetherWorktreesAreGoneIsAskedOfTheWorkingServer(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.170.0")
	refused := func(ask map[string]any, want string) {
		t.Helper()
		browser.send(ask)
		if r := browser.next("command.result"); r["requestId"] != ask["requestId"] || !reflect.DeepEqual(r["result"], map[string]any{"ok": false, "error": want}) {
			t.Fatalf("refused: %v", r)
		}
	}
	paths := []any{"/w/a", "/w/b/", "/w/日本語"}
	ask := func(id string, paths []any) map[string]any {
		return map[string]any{"type": "worktree.check", "requestId": id, "machine": machine, "paths": paths}
	}

	// An older gasho-daemon is not sent it: it would not answer. Only true says it can.
	refused(ask("a", paths), checkTooOld)
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canCheckWorktrees": "yes"})
	if m := browser.next("machine")["machine"].(map[string]any); m["canCheckWorktrees"] != nil {
		t.Fatalf("copied: %v", m)
	}
	refused(ask("b", paths), checkTooOld)
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canCheckWorktrees": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canCheckWorktrees"] != true {
		t.Fatalf("capabilities: %v", m)
	}
	// One that is not right is not sent either.
	refused(ask("c", []any{"w/a"}), "確かめる worktree の指定が正しくありません。")

	// Had one of those been relayed, it would come first.
	browser.send(ask("d", paths))
	relayed := daemon.next("worktree.check")
	if relayed["requestId"] == "d" || relayed["machine"] != nil || !reflect.DeepEqual(relayed["paths"], paths) {
		t.Fatalf("relayed: %v", relayed)
	}
	result := map[string]any{"ok": true, "gone": []any{"/w/b/"}}
	daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": result})
	if r := browser.next("command.result"); r["requestId"] != "d" || r["machine"] != machine || !reflect.DeepEqual(r["result"], result) {
		t.Fatalf("result: %v", r)
	}
	// Only a read: no operation is recorded.
	browser.notSent("event")
}

// 4rtofl/Gasho.Epic#1082: that a worktree was removed is told to every connected screen, with its working server.
func TestARemovedWorktreeIsToldToEveryScreen(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.registered("1.170.0")
	screens := []*peer{browser, h.browserOf(cookie), h.browserOf(cookie)}
	daemon.send(map[string]any{"type": "worktree.removed"})
	for i, s := range screens {
		if m := s.next("worktree.removed"); !reflect.DeepEqual(m, map[string]any{"type": "worktree.removed", "machine": machine}) {
			t.Fatalf("screen %d: %v", i, m)
		}
		s.notSent("event")
	}
}

// 4rtofl/Gasho.Epic#1082: what the connection before said of worktree.check ends with a new hello, before the
// capabilities of the new one: a gasho-daemon that went back to an older version is not asked.
func TestANewConnectionDoesNotKeepThatItCanCheckWorktrees(t *testing.T) {
	h := start(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	browser, err := h.dial("/ws/client", http.Header{"Cookie": {strings.Split(headers.Get("Set-Cookie"), ";")[0]}})
	if err != nil {
		t.Fatal(err)
	}
	browser.next("snapshot")
	connect := func(version string) *peer {
		t.Helper()
		d, err := h.dial("/ws/daemon", nil)
		if err != nil {
			t.Fatal(err)
		}
		d.send(map[string]any{"type": "hello", "machineId": m["deviceId"], "token": m["token"], "daemonVersion": version})
		d.next("welcome")
		return d
	}
	// told waits for the working server as the connection of that version has it.
	told := func(version string) map[string]any {
		t.Helper()
		for {
			x := browser.next("machine")["machine"].(map[string]any)
			if x["connected"] == true && x["daemonVersion"] == version {
				return x
			}
		}
	}
	says := func(d *peer, version string, can bool) {
		t.Helper()
		d.send(map[string]any{"type": "capabilities", "canLaunch": true, "canCheckWorktrees": can})
		if got := told(version)["canCheckWorktrees"] == true; got != can {
			t.Fatalf("capabilities of %s: %v", version, got)
		}
	}

	first := connect("1.170.0")
	told("1.170.0")
	says(first, "1.170.0", true)

	second := connect("1.169.0")
	if x := told("1.169.0"); x["canCheckWorktrees"] != nil {
		t.Fatalf("kept after hello: %v", x)
	}
	browser.send(map[string]any{"type": "worktree.check", "requestId": "a", "machine": m["deviceId"], "paths": []any{"/w/a"}})
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != checkTooOld {
		t.Fatalf("before the capabilities: %v", r)
	}
	says(second, "1.169.0", false)

	third := connect("1.171.0")
	told("1.171.0")
	says(third, "1.171.0", true)
}
