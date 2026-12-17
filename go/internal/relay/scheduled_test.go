// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"strings"
	"testing"
)

// Messages sent at a time (4rtofl/Gasho.Epic#849, the Beta feature scheduled-messages): the commands are relayed only to
// a gasho-daemon that says it can (it says so while the feature is enabled for it), checked before, and recorded; the
// list it tells reaches the screens as MachineInfo.scheduledMessages.
func TestScheduledMessagesAreRelayedOnlyToAGashoDaemonThatCanAndOnlyRightlyMadeAndTheirListReachesTheScreens(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.99.0")
	result := func(requestID string) map[string]any {
		t.Helper()
		r := browser.next("command.result")
		if r["requestId"] != requestID {
			t.Fatalf("command.result: %v", r)
		}
		return r["result"].(map[string]any)
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canScheduleMessages"] != nil {
		t.Fatalf("not said: %v", m)
	}

	// One that does not say it can (older, or the feature is not enabled for it) is not sent it: it would not answer.
	create := map[string]any{"type": "schedule.create", "requestId": "a", "machine": machine, "sessionId": "s1", "text": "続けて", "sendAt": float64(1_797_552_000_000)}
	browser.send(create)
	if r := result("a"); r["error"] != "この working server の gasho-daemon は古いため、メッセージを予約できません。gasho-daemon を更新し、Beta 機能「メッセージの予約」を On にしてください。" {
		t.Fatalf("older: %v", r)
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canScheduleMessages": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canScheduleMessages"] != true {
		t.Fatalf("said: %v", m)
	}

	// What is wrongly made is answered without being relayed.
	for id, cmd := range map[string]map[string]any{
		"b": {"type": "schedule.create", "text": "続けて", "sendAt": 1},
		"c": {"type": "schedule.create", "sessionId": "s1", "text": "  ", "sendAt": 1},
		"d": {"type": "schedule.create", "sessionId": "s1", "text": strings.Repeat("x", 20_001), "sendAt": 1},
		"e": {"type": "schedule.create", "sessionId": "s1", "text": 2, "sendAt": 1},
		"f": {"type": "schedule.create", "sessionId": "s1", "text": "続けて"},
		"g": {"type": "schedule.create", "sessionId": "s1", "text": "続けて", "sendAt": 1.5},
		"h": {"type": "schedule.create", "sessionId": "s1", "text": "続けて", "sendAt": "tomorrow"},
		"i": {"type": "schedule.edit", "sendAt": 1},
		"j": {"type": "schedule.edit", "id": "m1", "sendAt": -1},
		"k": {"type": "schedule.cancel", "id": ""},
		"l": {"type": "schedule.cancel", "id": strings.Repeat("x", 101)},
	} {
		cmd["requestId"], cmd["machine"] = id, machine
		browser.send(cmd)
		if r := result(id); r["ok"] != false || r["error"] == "" {
			t.Fatalf("%s: %v", id, r)
		}
	}

	// Rightly made, each reaches gasho-daemon, and its answer the browser.
	for _, c := range []struct {
		cmd     map[string]any
		summary string
	}{
		{create, "続けて [at: 2026-12-18T00:00Z]"},
		{map[string]any{"type": "schedule.edit", "id": "m1", "sendAt": float64(1_797_555_600_000)}, "m1 [at: 2026-12-18T01:00Z]"},
		{map[string]any{"type": "schedule.cancel", "id": "m1"}, "m1"},
	} {
		c.cmd["requestId"], c.cmd["machine"] = "r", machine
		browser.send(c.cmd)
		event := browser.next("event")["event"].(map[string]any)
		if event["event"] != "Gasho:"+c.cmd["type"].(string) || !strings.HasPrefix(event["summary"].(string), c.summary+" (by ") {
			t.Fatalf("audit: %v", event)
		}
		relayed := daemon.next(c.cmd["type"].(string))
		for _, k := range []string{"sessionId", "text", "sendAt", "id"} {
			if want, ok := c.cmd[k]; ok && relayed[k] != want {
				t.Fatalf("relayed %s: %v", k, relayed)
			}
		}
		daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": map[string]any{"ok": true, "scheduledId": "m1"}})
		if r := result("r"); r["ok"] != true {
			t.Fatalf("result: %v", r)
		}
	}

	// The list gasho-daemon tells reaches the screens, without what is not a scheduled message.
	waiting := map[string]any{"id": "m1", "sessionId": "s1", "text": "続けて", "sendAt": 1_797_552_000_000, "createdAt": 1, "state": "waiting"}
	failed := map[string]any{"id": "m2", "sessionId": "s1", "text": "朝", "sendAt": 1, "createdAt": 1, "state": "failed", "error": "送る時刻に、送り先のセッションがありませんでした"}
	daemon.send(map[string]any{"type": "scheduledMessages", "messages": []any{waiting, map[string]any{"id": "x"}, failed, "nope"}})
	list := browser.next("machine")["machine"].(map[string]any)["scheduledMessages"].([]any)
	if len(list) != 2 || list[0].(map[string]any)["id"] != "m1" || list[1].(map[string]any)["error"] != failed["error"] {
		t.Fatalf("scheduledMessages: %v", list)
	}
	daemon.send(map[string]any{"type": "scheduledMessages", "messages": []any{}})
	if list := browser.next("machine")["machine"].(map[string]any)["scheduledMessages"].([]any); len(list) != 0 {
		t.Fatalf("emptied: %v", list)
	}
}
