// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
)

// handed is what a gasho-daemon used without a Gasho server hands over as it is registered (HandoverRequest).
func handed() map[string]any {
	return map[string]any{
		"meta":             map[string]any{"default_agent": "codex", "default_effort": "high", "default_model_codex": "gpt-5.6-luna", "home_notification_kinds": `["done","error"]`},
		"headings":         []any{heading("in-review", "レビュー待ち"), heading("h-1", "完了")},
		"worktreeHeadings": map[string]any{"/w/a": "h-1"},
		"worktreeNames":    map[string]any{"/w/a": "一覧"},
		"sidebarItems":     map[string]any{"order": []any{"devices", "home"}, "hidden": []any{}},
	}
}

// pairMachine registers a working server: its id and its token.
func (h *hubT) pairMachine() (string, string) {
	h.t.Helper()
	status, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	if status != http.StatusCreated {
		h.t.Fatalf("pair: %d %v", status, m)
	}
	return m["deviceId"].(string), m["token"].(string)
}

func (h *hubT) handOver(machine, token string, body any) (int, map[string]any) {
	h.t.Helper()
	status, _, answer := h.post("/api/handover", body, map[string]string{"Authorization": "Bearer " + machine + "." + token})
	return status, answer
}

// tellsRelay has the API tell the relay of a handover, as serve.Start does.
func (h *hubT) tellsRelay() {
	app.OnDevices(app.DeviceEvents{Revoked: h.hub.DeviceRevoked, Renamed: h.hub.DeviceRenamed, HandedOver: h.hub.HandedOver})
	h.t.Cleanup(func() { app.OnDevices(app.DeviceEvents{}) })
}

func (h *hubT) connect(machine, token string) *peer {
	h.t.Helper()
	d, err := h.dial("/ws/daemon", nil)
	if err != nil {
		h.t.Fatal(err)
	}
	d.send(map[string]any{"type": "hello", "machineId": machine, "token": token, "daemonVersion": "1.300.0"})
	d.next("welcome")
	return d
}

// 4rtofl/Gasho.Hub#455, 1: what was set on a gasho-daemon used directly is on the screens of the Gasho server it is
// registered with: on one that is open, on one opened later, and after a restart.
func TestWhatADaemonHandsOverIsOnTheScreens(t *testing.T) {
	h := start(t)
	h.tellsRelay()
	_, other, browser, cookie := h.registered("1.300.0")
	machine, token := h.pairMachine()
	if status, answer := h.handOver(machine, token, handed()); status != http.StatusOK || answer["ok"] != true {
		t.Fatalf("handover: %d %v", status, answer)
	}

	info := browser.next("server")
	want := []any{heading("in-review", "レビュー待ち"), heading("h-1", "完了")}
	if got := headingsOf(t, info); !reflect.DeepEqual(got, want) {
		t.Fatalf("headings: %v", got)
	}
	server := info["server"].(map[string]any)
	if server["defaultAgent"] != "codex" || server["defaultEffort"] != "high" {
		t.Fatalf("defaults: %v", server)
	}
	if d := server["agentDefaults"]; !reflect.DeepEqual(d, map[string]any{"codex": map[string]any{"model": "gpt-5.6-luna"}}) {
		t.Fatalf("agentDefaults: %v", d)
	}
	if k := server["homeNotificationKinds"]; !reflect.DeepEqual(k, []any{"done", "error"}) {
		t.Fatalf("homeNotificationKinds: %v", k)
	}
	if s := server["sidebarItems"]; !reflect.DeepEqual(s, map[string]any{"order": []any{"devices", "home"}, "hidden": []any{}}) {
		t.Fatalf("sidebarItems: %v", s)
	}
	// The gasho-daemons connected are told the defaults too.
	if d := other.next("launch.defaults"); d["effort"] != "high" {
		t.Fatalf("launch.defaults: %v", d)
	}
	other.next("agent.defaults")

	// The gasho-daemon connects after it handed over: its worktrees are where they were.
	check := func(when string, m map[string]any) {
		t.Helper()
		if got := placedOf(m); !reflect.DeepEqual(got, map[string]any{"/w/a": "h-1"}) {
			t.Fatalf("%s: worktreeHeadings: %v", when, got)
		}
		if got := m["machine"].(map[string]any)["worktreeNames"]; !reflect.DeepEqual(got, map[string]any{"/w/a": "一覧"}) {
			t.Fatalf("%s: worktreeNames: %v", when, got)
		}
	}
	h.connect(machine, token)
	check("as it connects", browser.next("machine"))
	check("a screen opened later", machineIn(t, h.browserOfSnapshot(cookie), machine))
	h.restart()
	check("after a restart", machineIn(t, h.browserOfSnapshot(cookie), machine))
}

// A gasho-daemon already connected hands over too: its worktrees are told at once.
func TestAHandoverOfAConnectedDaemonIsToldAtOnce(t *testing.T) {
	h := start(t)
	h.tellsRelay()
	_, _, browser, _ := h.registered("1.300.0")
	machine, token := h.pairMachine()
	h.connect(machine, token)
	browser.next("machine")
	if status, _ := h.handOver(machine, token, handed()); status != http.StatusOK {
		t.Fatalf("handover: %d", status)
	}
	if got := placedOf(browser.next("machine")); !reflect.DeepEqual(got, map[string]any{"/w/a": "h-1"}) {
		t.Fatalf("worktreeHeadings: %v", got)
	}
}

// Only a registered gasho-daemon hands over, and only what is as expected is taken.
func TestAHandoverIsOfARegisteredDaemon(t *testing.T) {
	h := start(t)
	h.tellsRelay()
	_, _, _, cookie := h.registered("1.300.0")
	machine, token := h.pairMachine()
	before := headingsOf(t, h.browserOfSnapshot(cookie))
	if status, _ := h.handOver(machine, "wrong", handed()); status != http.StatusUnauthorized {
		t.Fatalf("a wrong token: %d", status)
	}
	if status, _, _ := h.post("/api/handover", handed(), map[string]string{"Cookie": cookie}); status != http.StatusUnauthorized {
		t.Fatalf("a browser: %d", status)
	}
	for _, wrong := range []any{[]any{}, map[string]any{"headings": "x"}, map[string]any{"meta": map[string]any{"default_agent": 1}}} {
		if status, _ := h.handOver(machine, token, wrong); status != http.StatusBadRequest {
			t.Fatalf("%v: %d", wrong, status)
		}
	}
	if got := headingsOf(t, h.browserOfSnapshot(cookie)); !reflect.DeepEqual(got, before) {
		t.Fatalf("headings: %v", got)
	}
	// As many worktrees as a person may have named: more than the other requests may bring.
	names := map[string]any{}
	for i := range 2000 {
		names["/w/"+strings.Repeat("x", 60)+string(rune('a'+i%26))+strings.Repeat("y", i/26)] = "名前"
	}
	if status, answer := h.handOver(machine, token, map[string]any{"meta": map[string]any{}, "headings": []any{}, "worktreeHeadings": map[string]any{}, "worktreeNames": names}); status != http.StatusOK {
		t.Fatalf("many names: %d %v", status, answer)
	}
}

// 4rtofl/Gasho.Hub#455, 4: a handover that fails on its way leaves nothing of it, and is taken when it comes again.
func TestAHandoverThatFailsLeavesNothingAndIsTakenAgain(t *testing.T) {
	h := start(t)
	h.tellsRelay()
	_, _, _, cookie := h.registered("1.300.0")
	machine, token := h.pairMachine()
	before := h.browserOfSnapshot(cookie)["server"]
	// What is written last fails, as on a full disk.
	if _, err := db.Exec(h.ctx, "CREATE TRIGGER full BEFORE INSERT ON worktree_headings BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END"); err != nil {
		t.Fatal(err)
	}
	if status, answer := h.handOver(machine, token, handed()); status != http.StatusInternalServerError || answer["error"] == nil {
		t.Fatalf("handover: %d %v", status, answer)
	}
	if got := h.browserOfSnapshot(cookie)["server"]; !reflect.DeepEqual(got, before) {
		t.Fatalf("something of it was left: %v", got)
	}
	if n, err := db.SelectOne[int64](h.ctx, "SELECT count(*) FROM worktree_names"); err != nil || n != 0 {
		t.Fatalf("worktree_names: %d %v", n, err)
	}
	if _, err := db.Exec(h.ctx, "DROP TRIGGER full"); err != nil {
		t.Fatal(err)
	}
	if status, answer := h.handOver(machine, token, handed()); status != http.StatusOK {
		t.Fatalf("again: %d %v", status, answer)
	}
	if got := headingsOf(t, h.browserOfSnapshot(cookie)); len(got) != 2 || !reflect.DeepEqual(got[1], heading("h-1", "完了")) {
		t.Fatalf("headings: %v", got)
	}
}

// 4rtofl/Gasho.Hub#455, 5: a gasho-daemon that hands nothing over registers and works as before.
func TestADaemonThatHandsNothingOverWorksAsBefore(t *testing.T) {
	h := start(t)
	h.tellsRelay()
	machine, daemon, browser, cookie := h.registered("1.24.0")
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{map[string]any{"sessionId": "s1", "cwd": "/w/a", "title": "整理", "status": "idle", "managed": true}}})
	browser.next("machine")
	browser.send(map[string]any{"type": "session.input", "requestId": "a", "machine": machine, "sessionId": "s1", "text": "直して"})
	input := daemon.next("session.input")
	daemon.send(map[string]any{"type": "command.result", "requestId": input["requestId"], "result": map[string]any{"ok": true}})
	if r := browser.next("command.result"); r["requestId"] != "a" || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("result: %v", r)
	}
	snapshot := h.browserOfSnapshot(cookie)
	if got := headingsOf(t, snapshot); !reflect.DeepEqual(got, []any{heading("in-progress", "進行中"), heading("in-review", "レビュー待ち")}) {
		t.Fatalf("headings: %v", got)
	}
	if m := machineIn(t, snapshot, machine)["machine"].(map[string]any); m["worktreeHeadings"] != nil || m["worktreeNames"] != nil {
		t.Fatalf("machine: %v", m)
	}
}
