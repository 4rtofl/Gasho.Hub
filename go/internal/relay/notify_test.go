// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import "testing"

// session is hub.test.ts's session.
func session(t *testing.T) any {
	return js(t, `{"sessionId":"s1","cwd":"/home/rg/repos/Bobert","title":"プラグインの整理","status":"idle","rcMode":"server","prLinks":[],"managed":true}`)
}

// apps/hub/test/hub.test.ts:309 (4rtofl/Gasho.Legacy 3cbef57); src/notify.rs.
func TestNotificationForCoversPermissionIdleAndErrorsAndIgnoresOtherEvents(t *testing.T) {
	s := session(t)
	kind := func(ev string, id string) any {
		n := notificationFor("m", js(t, ev), s, id)
		if n == nil {
			return nil
		}
		return n["kind"]
	}
	if k := kind(`{"sessionId":"s1","at":1,"event":"Notification","notificationType":"permission_prompt"}`, "1"); k != "permission" {
		t.Error(k)
	}
	if k := kind(`{"sessionId":"s1","at":1,"event":"Notification","notificationType":"idle_prompt"}`, "2"); k != "idle" {
		t.Error(k)
	}
	if k := kind(`{"sessionId":"s1","at":1,"event":"StopFailure"}`, "3"); k != "error" {
		t.Error(k)
	}
	if k := kind(`{"sessionId":"s1","at":1,"event":"PreToolUse"}`, "4"); k != nil {
		t.Error(k)
	}
	if n := notificationFor("m", js(t, `{"sessionId":"s1","at":1,"event":"Stop"}`), undefined, "5"); n["title"] != "s1 の応答が終わりました" {
		t.Error(n)
	}
}

func TestNotificationsSayWhatTheSessionWaitsFor(t *testing.T) {
	s := js(t, `{"sessionId":"s1","cwd":"/home/rg/repos/Bobert/","status":"waiting","permissionRequests":[
		{"id":"p1","toolName":"Bash","summary":"ls"},{"id":"p2","toolName":"AskUserQuestion","questions":[{}],"summary":"どちら？"}]}`)
	n := notificationFor("m", js(t, `{"sessionId":"s1","at":1,"event":"Notification","notificationType":"permission_prompt","summary":"x"}`), s, "1")
	if n["title"] != "Bobert が質問しています" || n["body"] != "どちら？" {
		t.Error(n)
	}
	// What a plugin says of a Stop is shown in its place, and kept cut to what a notification holds.
	ev := js(t, `{"sessionId":"s1","at":1,"event":"Stop","summary":"終わり","notification":{"plugin":"pr-watch","title":"  PR を出しました  ","body":" ","extra":1}}`).(map[string]any)
	n = notificationFor("m", ev, s, "2")
	if n["title"] != "PR を出しました" || n["plugin"] != "pr-watch" || defined(get(n, "body")) {
		t.Error(n)
	}
	if got := string(encode(boundedHook(ev)["notification"])); got != `{"plugin":"pr-watch","title":"PR を出しました"}` {
		t.Error(got)
	}
	if _, ok := boundedHook(js(t, `{"notification":{"title":3}}`).(map[string]any))["notification"]; ok {
		t.Error("a notification that cannot be shown is left out")
	}
	if l := sessionLabel(undefined, "0123456789"); l != "01234567" {
		t.Error(l)
	}
}

// The gate of #91: idle_prompt after a reported Stop, and a Stop of a turn Claude Code began by itself while the last
// notification is unread, are dropped.
func TestNotificationGate(t *testing.T) {
	g := newNotificationGate()
	unread := true
	pass := func(ev string, id string) bool {
		e := js(t, ev)
		return g.pass("m", e, notificationFor("m", e, undefined, id), func(string) bool { return unread })
	}
	if !pass(`{"sessionId":"s","event":"Stop","at":1}`, "a") {
		t.Error("a Stop is notified")
	}
	if pass(`{"sessionId":"s","event":"Notification","notificationType":"idle_prompt","at":2}`, "b") {
		t.Error("idle_prompt after a Stop is dropped")
	}
	pass(`{"sessionId":"s","event":"PreToolUse","at":3}`, "")
	if !pass(`{"sessionId":"s","event":"Notification","notificationType":"idle_prompt","at":4}`, "c") {
		t.Error("idle_prompt after something else is notified")
	}
	pass(`{"sessionId":"s","event":"UserPromptSubmit","automatic":true,"at":5}`, "")
	if pass(`{"sessionId":"s","event":"Stop","at":6}`, "d") {
		t.Error("a Stop of an automatic turn is dropped while the last is unread")
	}
	if g.lastOf("m", "s") != "c" {
		t.Error(g.lastOf("m", "s"))
	}
	pass(`{"sessionId":"s","event":"UserPromptSubmit","automatic":true,"at":7}`, "")
	unread = false
	if !pass(`{"sessionId":"s","event":"Stop","at":8}`, "e") {
		t.Error("a Stop of an automatic turn is notified once the last was read")
	}
	if pass(`{"sessionId":"s","event":"SessionEnd","at":9}`, "") || g.lastOf("m", "s") != "" {
		t.Error("SessionEnd forgets the session")
	}
}
