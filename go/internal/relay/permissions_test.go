// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

// The permission setting of a Codex session, changed from a screen with its conversation kept (4rtofl/Gasho.Epic#1842,
// 4rtofl/Gasho.Hub#484, docs/sessions.md).

import (
	"strings"
	"testing"
)

// setPermissions is a command that gives the session s1 a permission setting.
func setPermissions(requestID, machine string, permission any) map[string]any {
	return map[string]any{"type": "session.setPermissions", "requestId": requestID, "machine": machine, "sessionId": "s1", "permission": permission}
}

// permissionsHub is a hub with a working server that has a Codex session, s1, and says the capabilities given.
func permissionsHub(t *testing.T, capabilities map[string]any) (machine string, daemon, browser *peer) {
	t.Helper()
	h := start(t)
	machine, daemon, browser, _ = h.registered("1.150.0")
	daemon.send(changed(map[string]any{"type": "capabilities", "canLaunch": true}, capabilities))
	browser.next("machine")
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		map[string]any{"sessionId": "s1", "cwd": "/x", "status": "idle", "managed": true, "agent": "codex", "name": "指示"},
	}})
	browser.next("machine")
	return machine, daemon, browser
}

// That a gasho-daemon changes the permissions of a session is told to the screens, when it says true only, and no
// longer once it does not say it.
func TestCanSetPermissionsIsTold(t *testing.T) {
	h := start(t)
	_, daemon, browser, _ := h.registered("1.150.0")
	for _, c := range []struct{ said, want any }{{true, true}, {nil, nil}, {"true", nil}, {1, nil}, {true, true}, {false, nil}} {
		daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canSetPermissions": c.said})
		m := browser.next("machine")["machine"].(map[string]any)
		if got := m["canSetPermissions"]; got != c.want {
			t.Errorf("said %v: %v", c.said, got)
		}
	}
}

// A permission setting reaches gasho-daemon as it is, is recorded with the session's name, and its answer reaches the
// browser.
func TestSettingThePermissionsOfASessionIsRelayedAndRecorded(t *testing.T) {
	machine, daemon, browser := permissionsHub(t, map[string]any{"canSetPermissions": true})
	refused := "このセッションでは、この権限を選べません。"
	for _, c := range []struct {
		permission string
		result     map[string]any
	}{
		{"read-only", map[string]any{"ok": true}},
		{"full-access", map[string]any{"ok": true}},
		{"permission-profile:team-dev_1.0", map[string]any{"ok": true}},
		{"permission-profile:gone", map[string]any{"ok": false, "error": refused}},
	} {
		browser.send(setPermissions("a", machine, c.permission))
		event := browser.next("event")["event"].(map[string]any)
		if event["event"] != "Gasho:session.setPermissions" || event["sessionId"] != "s1" || event["machine"] != machine ||
			!strings.HasPrefix(event["summary"].(string), "指示 [permission: "+c.permission+"] (by ") {
			t.Errorf("%s: recorded: %v", c.permission, event)
		}
		got := daemon.next("session.setPermissions")
		if got["sessionId"] != "s1" || got["permission"] != c.permission || got["requestId"] == "a" {
			t.Errorf("%s: relayed: %v", c.permission, got)
		}
		daemon.send(map[string]any{"type": "command.result", "requestId": got["requestId"], "result": c.result})
		r := browser.next("command.result")
		if r["requestId"] != "a" || asJSON(r["result"]) != asJSON(c.result) {
			t.Errorf("%s: answered: %v", c.permission, r)
		}
	}
}

// A session with no name is recorded with its title.
func TestSettingThePermissionsOfASessionWithNoNameIsRecordedWithItsTitle(t *testing.T) {
	machine, daemon, browser := permissionsHub(t, map[string]any{"canSetPermissions": true})
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		map[string]any{"sessionId": "s1", "cwd": "/x", "status": "idle", "managed": true, "agent": "codex", "title": "題"},
	}})
	browser.next("machine")
	browser.send(setPermissions("a", machine, "ask"))
	if event := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(event["summary"].(string), "題 [permission: ask] (by ") {
		t.Errorf("recorded: %v", event)
	}
}

// An older gasho-daemon, which does not say it can, is not sent it: it would not answer. Nor is one sent a setting
// that is wrongly made. The next setting relayed is the first it hears of.
func TestSettingThePermissionsOfASessionIsRefusedWithoutBeingRelayed(t *testing.T) {
	machine, daemon, browser := permissionsHub(t, nil)
	for _, permission := range []string{"read-only", "permission-profile:team-dev_1.0"} {
		browser.send(setPermissions("old", machine, permission))
		if e := refusal(t, browser, "old"); e != "この working server の gasho-daemon は古いため、セッションの権限を変えられません。gasho-daemon を更新してください。" {
			t.Errorf("%s: %v", permission, e)
		}
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canSetPermissions": true})
	browser.next("machine")

	for _, permission := range []any{nil, "", strings.Repeat("x", 129), "-ask", "read only", "ask\n", 1} {
		browser.send(setPermissions("bad", machine, permission))
		if e := refusal(t, browser, "bad"); e != "権限の指定が正しくありません。" {
			t.Errorf("%v: %v", permission, e)
		}
	}
	noSession := setPermissions("none", machine, "ask")
	delete(noSession, "sessionId")
	browser.send(noSession)
	if e := refusal(t, browser, "none"); e != "セッションの指定が正しくありません。" {
		t.Errorf("no sessionId: %v", e)
	}

	browser.send(setPermissions("next", machine, "workspace-write"))
	if got := daemon.next("session.setPermissions"); got["permission"] != "workspace-write" {
		t.Errorf("relayed though refused: %v", got)
	}
}

// What gasho-daemon tells of a session's permissions reaches the screens as it is, whatever is in it.
func TestThePermissionsOfASessionReachTheBrowserAsTheyAre(t *testing.T) {
	_, daemon, browser := permissionsHub(t, map[string]any{"canSetPermissions": true})
	permissions := map[string]any{
		"current": "permission-profile:team-dev_1.0",
		"options": []any{map[string]any{"id": "read-only", "name": "Read Only"}, map[string]any{"id": "permission-profile:team-dev_1.0"}},
		"later":   map[string]any{"unknown": true},
	}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		map[string]any{"sessionId": "s1", "cwd": "/x", "status": "idle", "managed": true, "agent": "codex", "permissions": permissions},
	}})
	m := browser.next("machine")["machine"].(map[string]any)
	if got := m["sessions"].([]any)[0].(map[string]any)["permissions"]; asJSON(got) != asJSON(permissions) {
		t.Errorf("permissions: %v", got)
	}
}

// That a gasho-daemon changes permissions ends with its connection: an older one put back in its place, of the same
// working server, is not sent a setting before it has said what it can do.
func TestANewConnectionDoesNotKeepThatItSetsPermissions(t *testing.T) {
	h := start(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	browser := h.browserOf(strings.Split(headers.Get("Set-Cookie"), ";")[0])
	machine := m["deviceId"].(string)
	connect := func(version string) *peer {
		t.Helper()
		d, err := h.dial("/ws/daemon", nil)
		if err != nil {
			t.Fatal(err)
		}
		d.send(map[string]any{"type": "hello", "machineId": machine, "token": m["token"], "daemonVersion": version})
		d.next("welcome")
		return d
	}
	told := func(version string) map[string]any {
		t.Helper()
		for {
			x := browser.next("machine")["machine"].(map[string]any)
			if x["connected"] == true && x["daemonVersion"] == version {
				return x
			}
		}
	}
	can := map[string]any{"type": "capabilities", "canLaunch": true, "canSetPermissions": true}
	first := connect("1.200.0")
	told("1.200.0")
	first.send(can)
	if x := told("1.200.0"); x["canSetPermissions"] != true {
		t.Fatalf("capabilities: %v", x)
	}

	second := connect("1.199.0")
	if x := told("1.199.0"); x["canSetPermissions"] != nil {
		t.Errorf("kept after hello: %v", x)
	}
	browser.send(setPermissions("old", machine, "full-access"))
	if e := refusal(t, browser, "old"); e != "この working server の gasho-daemon は古いため、セッションの権限を変えられません。gasho-daemon を更新してください。" {
		t.Errorf("before its capabilities: %v", e)
	}

	// The next setting relayed is the first it hears of.
	second.send(can)
	told("1.199.0")
	browser.send(setPermissions("next", machine, "read-only"))
	if got := second.next("session.setPermissions"); got["permission"] != "read-only" {
		t.Errorf("relayed though refused: %v", got)
	}
}
