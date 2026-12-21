// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"testing"
)

// A gasho-daemon that takes the tables of a session.launch says canLaunchTables, which the screens are told in its
// machine; a session.launch's tables, a boolean, is relayed as it is, and one that is not is refused
// (4rtofl/Gasho.Daemon#352).
func TestTheTablesOfALaunchAreRelayedAndCanLaunchTablesIsTold(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.103.0")

	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canLaunchTables": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canLaunchTables"] != true {
		t.Fatalf("machine: %v", m)
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canLaunchTables": "yes"})
	if m := browser.next("machine")["machine"].(map[string]any); m["canLaunchTables"] != nil {
		t.Fatalf("not a boolean: %v", m)
	}

	browser.send(map[string]any{"type": "session.launch", "requestId": "a", "machine": machine, "cwd": "/home/rg", "tables": true})
	if launch := daemon.next("session.launch"); launch["tables"] != true || launch["cwd"] != "/home/rg" {
		t.Fatalf("launch: %v", launch)
	}

	browser.send(map[string]any{"type": "session.launch", "requestId": "b", "machine": machine, "cwd": "/home/rg", "tables": "yes"})
	r := browser.next("command.result")
	if r["requestId"] != "b" || r["result"].(map[string]any)["ok"] != false || r["result"].(map[string]any)["error"] != "返答の表の指定が正しくありません。" {
		t.Fatalf("refused: %v", r)
	}
}
