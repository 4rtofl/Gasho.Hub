// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// The Senjus (the Beta feature senju, docs/senju.md).

// pairSenju registers a Senju: its device id and token.
func (h *hubT) pairSenju(name string) (string, string) {
	h.t.Helper()
	status, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "senju", "name": name}, nil)
	if status != 201 || m["token"] == nil || m["deviceId"] == nil || m["name"] != name {
		h.t.Fatalf("pair a Senju: %d %v", status, m)
	}
	return m["deviceId"].(string), m["token"].(string)
}

// senjuSays connects a gasho-senju and says hello; welcome is not waited for.
func (h *hubT) senjuSays(id, token string) *peer {
	h.t.Helper()
	p, err := h.dial("/ws/senju", nil)
	if err != nil {
		h.t.Fatal(err)
	}
	p.send(map[string]any{"type": "hello", "deviceId": id, "token": token, "senjuVersion": "0.1.0", "platform": "x11"})
	return p
}

// connectSenju connects a gasho-senju, said hello and welcomed, which tells its state: one screen, not stopped. It
// returns once told (a browser or a gasho-daemon told the Senjus) is told that state: the relay has taken it, before
// anything sent on another connection.
func (h *hubT) connectSenju(id, token string, told *peer) *peer {
	h.t.Helper()
	p := h.senjuSays(id, token)
	p.next("welcome")
	p.send(senjuStatus(false))
	toldSenju(h.t, told, id, running)
	return p
}

// toldSenju reads what p is told of the Senjus until the Senju id is as ok says, and returns it: what the Senju sent on
// its own connection was taken, as the test goes on on another.
func toldSenju(t *testing.T, p *peer, id string, ok func(s map[string]any) bool) map[string]any {
	t.Helper()
	for {
		devices, _ := p.next("senju")["devices"].([]any)
		for _, d := range devices {
			if s := d.(map[string]any); s["id"] == id && ok(s) {
				return s
			}
		}
	}
}

// running is a Senju connected that told its screens and is not stopped (senjuStatus(false)).
func running(s map[string]any) bool {
	screens, _ := s["screens"].([]any)
	return s["connected"] == true && len(screens) > 0 && s["stopped"] == nil
}

// stopped is a Senju that told it stopped (senjuStatus(true)).
func stopped(s map[string]any) bool { return s["stopped"] == true }

func senjuStatus(stopped bool) map[string]any {
	return map[string]any{"type": "status", "stopped": stopped,
		"screens": []any{map[string]any{"id": "0", "name": "Xvfb", "primary": true, "width": 1440, "height": 900, "junk": 1}}}
}

// senjuDaemon is a working server whose gasho-daemon knows the Beta feature senju and was told the Senjus, and a
// browser.
func (h *hubT) senjuDaemon() (machine string, daemon, browser *peer, cookie string) {
	h.t.Helper()
	machine, daemon, browser, cookie = h.registered("1.91.0")
	h.daemonKnowsSenju(daemon)
	browser.next("machine")
	return machine, daemon, browser, cookie
}

// daemonKnowsSenju: the gasho-daemon says it knows the Beta feature senju, and is told it is enabled, and the Senjus.
func (h *hubT) daemonKnowsSenju(daemon *peer) {
	h.t.Helper()
	daemon.send(map[string]any{"type": "capabilities", "betaFeatures": []any{"senju"}})
	if enabled := enabledOf(daemon.next("beta")); !slices.Contains(enabled, any("senju")) {
		h.t.Fatalf("beta: %v", enabled)
	}
	daemon.next("senju")
}

// senjuOf is the Senju id of a senju message.
func senjuOf(t *testing.T, m map[string]any, id string) map[string]any {
	t.Helper()
	for _, d := range m["devices"].([]any) {
		if d.(map[string]any)["id"] == id {
			return d.(map[string]any)
		}
	}
	t.Fatalf("no Senju %s: %v", id, m)
	return nil
}

// screenRequest is a gasho-daemon's screen.request of a command.
func screenRequest(rid, session, device string, command map[string]any, permissionID string) map[string]any {
	m := map[string]any{"type": "screen.request", "requestId": rid, "sessionId": session, "device": device, "command": command}
	if permissionID != "" {
		m["permissionId"] = permissionID
	}
	return m
}

var (
	screenshot = map[string]any{"type": "screenshot"}
	click      = map[string]any{"type": "click", "x": 10, "y": 20}
)

// refusedOf is the kind of refusal of a gasho-daemon's next screen.result, of request rid ("" when it was not refused).
func refusedOf(t *testing.T, daemon *peer, rid string) string {
	t.Helper()
	r := daemon.next("screen.result")
	if r["requestId"] != rid {
		t.Fatalf("screen.result: %v", r)
	}
	refused, _ := r["result"].(map[string]any)["refused"].(map[string]any)
	if refused == nil {
		return ""
	}
	if refused["reason"] == "" {
		t.Fatalf("no reason: %v", r)
	}
	return refused["kind"].(string)
}

// passes: the command of request rid reaches the Senju, which answers it, and the answer reaches the gasho-daemon.
func passes(t *testing.T, daemon, senju *peer, rid string) map[string]any {
	t.Helper()
	got := senju.next("screen.request")
	if got["requestId"] == rid {
		t.Fatalf("the gasho-daemon's request id was passed on: %v", got)
	}
	senju.send(map[string]any{"type": "screen.result", "requestId": got["requestId"], "result": map[string]any{"text": "ok"}})
	if kind := refusedOf(t, daemon, rid); kind != "" {
		t.Fatalf("refused: %s", kind)
	}
	return got
}

// A Senju registers as a working server does, with its token; the devices list it with its kind.
func TestASenjuIsPairedWithItsTokenAndListedAmongTheDevices(t *testing.T) {
	h := start(t)
	_, _, _, cookie := h.registered("1.91.0")
	id, _ := h.pairSenju("デスクトップ")
	req, _ := http.NewRequest("GET", h.url+"/api/devices", nil)
	req.Header.Set("Cookie", cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	var list []map[string]any
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("%s: %v", data, err)
	}
	found := false
	for _, d := range list {
		if d["id"] == id {
			found = d["kind"] == "senju" && d["name"] == "デスクトップ"
		}
	}
	if !found {
		t.Fatalf("devices: %s", data)
	}
}

// A gasho-daemon's command goes to the Senju once its policy lets it, with the fields gasho-senju knows, and its answer
// comes back with those gasho-daemon knows. One that cannot go is refused by the Gasho server.
func TestAScreenCommandIsRelayedAndRefusedWhenItCannotGo(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.senjuDaemon()
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		map[string]any{"sessionId": "s1", "cwd": "/home/rg", "name": "画面の確かめ", "status": "busy", "managed": true}}})
	browser.next("machine")
	id, token := h.pairSenju("desktop")

	// Not connected yet: unknown to the relay, then not told its state.
	daemon.send(screenRequest("r1", "s1", id, screenshot, ""))
	if kind := refusedOf(t, daemon, "r1"); kind != "offline" {
		t.Fatalf("unknown: %s", kind)
	}
	senju := h.senjuSays(id, token)
	senju.next("welcome")
	if s := senjuOf(t, browser.next("senju"), id); s["connected"] != true || s["version"] != "0.1.0" || s["platform"] != "x11" || s["policy"] != "ask" {
		t.Fatalf("connected: %v", s)
	}
	daemon.next("senju")
	daemon.send(screenRequest("r2", "s1", id, screenshot, ""))
	if kind := refusedOf(t, daemon, "r2"); kind != "offline" {
		t.Fatalf("no status: %s", kind)
	}
	senju.send(senjuStatus(false))
	s := senjuOf(t, browser.next("senju"), id)
	want := []any{map[string]any{"id": "0", "name": "Xvfb", "primary": true, "width": float64(1440), "height": float64(900)}}
	if !reflect.DeepEqual(s["screens"], want) {
		t.Fatalf("screens: %v", s["screens"])
	}
	daemon.next("senju")

	// Asked for every level (the default): nothing goes without the person's leave.
	daemon.send(screenRequest("r3", "s1", id, screenshot, ""))
	if kind := refusedOf(t, daemon, "r3"); kind != "notAllowed" {
		t.Fatalf("ask: %s", kind)
	}

	// Viewing is not asked for: the screenshot goes, with the session, the fields gasho-senju knows only.
	browser.send(map[string]any{"type": "senju.policy.set", "requestId": "a", "device": id, "policy": "view"})
	if s := senjuOf(t, browser.next("senju"), id); s["policy"] != "view" {
		t.Fatalf("policy: %v", s)
	}
	if r := resultOf(t, browser, "a"); r["ok"] != true {
		t.Fatalf("policy.set: %v", r)
	}
	if s := senjuOf(t, daemon.next("senju"), id); s["policy"] != "view" {
		t.Fatalf("daemon told: %v", s)
	}
	daemon.send(screenRequest("r4", "s1", id, map[string]any{"type": "screenshot", "screen": "0", "unknown": true}, ""))
	got := senju.next("screen.request")
	if !reflect.DeepEqual(got["session"], map[string]any{"machine": machine, "sessionId": "s1", "name": "画面の確かめ"}) ||
		!reflect.DeepEqual(got["command"], map[string]any{"type": "screenshot", "screen": "0"}) {
		t.Fatalf("passed on: %v", got)
	}
	senju.send(map[string]any{"type": "screen.result", "requestId": got["requestId"], "result": map[string]any{
		"image": map[string]any{"mime": "image/png", "data": "iVBORw0=", "width": 1440, "height": 900, "screen": "0", "extra": 1},
		"text":  "撮りました", "later": "a field gasho-daemon does not know"}})
	result := daemon.next("screen.result")
	wantResult := map[string]any{"image": map[string]any{"mime": "image/png", "data": "iVBORw0=", "width": float64(1440), "height": float64(900), "screen": "0"}, "text": "撮りました"}
	if result["requestId"] != "r4" || !reflect.DeepEqual(result["result"], wantResult) {
		t.Fatalf("result: %v", result)
	}
	// Operating is still asked for; a command it cannot read is refused.
	daemon.send(screenRequest("r5", "s1", id, click, ""))
	if kind := refusedOf(t, daemon, "r5"); kind != "notAllowed" {
		t.Fatalf("click on view: %s", kind)
	}
	daemon.send(screenRequest("r6", "s1", id, map[string]any{"type": "zoom", "x": 1}, ""))
	if kind := refusedOf(t, daemon, "r6"); kind != "unsupported" {
		t.Fatalf("zoom without its size: %s", kind)
	}

	// Waiting for the person, stopped, set off: refused, each with its kind.
	senju.send(map[string]any{"type": "status", "stopped": false, "needsHuman": "ロック画面を解いてください", "screens": []any{}})
	if s := senjuOf(t, browser.next("senju"), id); s["needsHuman"] != "ロック画面を解いてください" {
		t.Fatalf("needsHuman: %v", s)
	}
	daemon.send(screenRequest("r7", "s1", id, screenshot, ""))
	if kind := refusedOf(t, daemon, "r7"); kind != "needsHuman" {
		t.Fatalf("needsHuman: %s", kind)
	}
	senju.send(senjuStatus(true))
	if s := senjuOf(t, browser.next("senju"), id); s["stopped"] != true {
		t.Fatalf("stopped: %v", s)
	}
	daemon.send(screenRequest("r8", "s1", id, screenshot, ""))
	if kind := refusedOf(t, daemon, "r8"); kind != "stopped" {
		t.Fatalf("stopped: %s", kind)
	}
	senju.send(senjuStatus(false))
	toldSenju(t, browser, id, running)
	browser.send(map[string]any{"type": "senju.policy.set", "requestId": "b", "device": id, "policy": "off"})
	resultOf(t, browser, "b")
	daemon.send(screenRequest("r9", "s1", id, screenshot, ""))
	if kind := refusedOf(t, daemon, "r9"); kind != "policy" {
		t.Fatalf("off: %s", kind)
	}
	browser.send(map[string]any{"type": "senju.policy.set", "requestId": "c", "device": id, "policy": "everything"})
	if r := resultOf(t, browser, "c"); r["ok"] != false {
		t.Fatalf("a wrong policy: %v", r)
	}

	// The policy is kept with the device: a browser connecting after a restart is told it.
	browser.send(map[string]any{"type": "senju.policy.set", "requestId": "d", "device": id, "policy": "operate"})
	resultOf(t, browser, "d")
	daemon.send(screenRequest("r10", "s1", id, click, ""))
	if got := passes(t, daemon, senju, "r10"); !reflect.DeepEqual(got["command"], map[string]any{"type": "click", "x": float64(10), "y": float64(20)}) {
		t.Fatalf("click: %v", got)
	}

	// A command under way when the Senju goes is refused; after that, it is offline.
	daemon.send(screenRequest("r11", "s1", id, screenshot, ""))
	senju.next("screen.request")
	senju.c.Close(websocket.StatusNormalClosure, "")
	if kind := refusedOf(t, daemon, "r11"); kind != "offline" {
		t.Fatalf("gone under way: %s", kind)
	}
	if s := senjuOf(t, browser.next("senju"), id); s["connected"] != false || len(s["screens"].([]any)) != 0 {
		t.Fatalf("gone: %v", s)
	}
	daemon.send(screenRequest("r12", "s1", id, screenshot, ""))
	if kind := refusedOf(t, daemon, "r12"); kind != "offline" {
		t.Fatalf("offline: %s", kind)
	}

	h.restart()
	page, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	if s := senjuOf(t, map[string]any{"devices": page.next("snapshot")["senju"]}, id); s["policy"] != "operate" || s["connected"] != false {
		t.Fatalf("after a restart: %v", s)
	}

	// A wrong token, or another device's, is refused.
	bad := h.senjuSays(id, "wrong")
	if code := bad.closed(); code != relay.CloseInvalidCredentials {
		t.Fatalf("wrong token: %v", code)
	}
}

// The Gasho server lets a command go on the person's leave it recorded itself, not on what gasho-daemon says: an answer
// "allow" lets one command go, "always" and screen.grant the session's, until screen.revoke, the session's end, or the
// Senju stopping. Only one session may operate a Senju.
func TestOnlyWhatThePersonAllowedReachesTheSenju(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.senjuDaemon()
	id, token := h.pairSenju("desktop")
	senju := h.connectSenju(id, token, daemon)
	ask := func(pid, level string, holder bool) map[string]any {
		screen := map[string]any{"device": id, "deviceName": "desktop", "level": level}
		if holder {
			screen["holder"] = map[string]any{"machine": "m", "sessionId": "s2"}
		}
		return map[string]any{"id": pid, "toolName": "mcp__gasho__screen", "input": "{}", "at": 1, "screen": screen}
	}
	sessions := func(s1Asks ...any) {
		daemon.send(map[string]any{"type": "sessions", "sessions": []any{
			// gasho-daemon says s1 may operate: the Gasho server does not take it as leave.
			map[string]any{"sessionId": "s1", "cwd": "/home/rg", "status": "waiting", "managed": true, "permissionRequests": s1Asks,
				"screenGrants": []any{map[string]any{"device": id, "deviceName": "desktop", "level": "operate"}}},
			map[string]any{"sessionId": "s2", "cwd": "/home/rg", "status": "busy", "managed": true}}})
		browser.next("machine")
	}
	answer := func(rid, session, pid, decision string) {
		browser.send(map[string]any{"type": "permission.answer", "requestId": rid, "machine": machine, "sessionId": session, "permissionId": pid, "decision": decision})
		if got := daemon.next("permission.answer"); got["permissionId"] != pid {
			t.Fatalf("answer relayed: %v", got)
		}
	}
	sessions(ask("p1", "view", false))
	daemon.send(screenRequest("r1", "s1", id, screenshot, ""))
	if kind := refusedOf(t, daemon, "r1"); kind != "notAllowed" {
		t.Fatalf("gasho-daemon's grant: %s", kind)
	}

	// "allow": that question's command, once, of that session only.
	answer("a", "s1", "p1", "allow")
	daemon.send(screenRequest("r2", "s2", id, screenshot, "p1"))
	if kind := refusedOf(t, daemon, "r2"); kind != "notAllowed" {
		t.Fatalf("another session: %s", kind)
	}
	daemon.send(screenRequest("r3", "s1", id, screenshot, "p1"))
	passes(t, daemon, senju, "r3")
	daemon.send(screenRequest("r4", "s1", id, screenshot, "p1"))
	if kind := refusedOf(t, daemon, "r4"); kind != "notAllowed" {
		t.Fatalf("allow twice: %s", kind)
	}

	// "always" to operate: s1 operates for the rest of the session, and is the operator.
	sessions(ask("p2", "operate", false))
	browser.send(map[string]any{"type": "permission.answer", "requestId": "b", "machine": machine, "sessionId": "s1", "permissionId": "p2", "decision": "always"})
	if s := senjuOf(t, browser.next("senju"), id); !reflect.DeepEqual(s["operator"], map[string]any{"machine": machine, "sessionId": "s1"}) {
		t.Fatalf("operator: %v", s)
	}
	// The gasho-daemon is told the new operator before the answer.
	if s := senjuOf(t, daemon.next("senju"), id); field(s["operator"], "sessionId") != "s1" {
		t.Fatalf("daemon told: %v", s)
	}
	daemon.next("permission.answer")
	for _, rid := range []string{"r5", "r6"} {
		daemon.send(screenRequest(rid, "s1", id, click, ""))
		passes(t, daemon, senju, rid)
	}

	// screen.grant moves operating to s2; s1 keeps viewing.
	browser.send(map[string]any{"type": "screen.grant", "requestId": "c", "machine": machine, "sessionId": "s2", "device": id, "level": "operate"})
	if s := senjuOf(t, browser.next("senju"), id); field(s["operator"], "sessionId") != "s2" {
		t.Fatalf("moved: %v", s)
	}
	daemon.next("screen.grant")
	daemon.send(screenRequest("r7", "s1", id, click, ""))
	if kind := refusedOf(t, daemon, "r7"); kind != "notAllowed" {
		t.Fatalf("s1 after the move: %s", kind)
	}
	daemon.send(screenRequest("r8", "s1", id, screenshot, ""))
	passes(t, daemon, senju, "r8")
	daemon.send(screenRequest("r9", "s2", id, click, ""))
	passes(t, daemon, senju, "r9")

	// Operating once while s2 operates: held.
	sessions(ask("p3", "operate", false))
	answer("d", "s1", "p3", "allow")
	daemon.send(screenRequest("r10", "s1", id, click, "p3"))
	if kind := refusedOf(t, daemon, "r10"); kind != "held" {
		t.Fatalf("operating once while held: %s", kind)
	}
	// With a holder, "allow" is not offered: one answered anyway lets nothing go.
	sessions(ask("p4", "operate", true))
	answer("e", "s1", "p4", "allow")
	daemon.send(screenRequest("r11", "s1", id, click, "p4"))
	if kind := refusedOf(t, daemon, "r11"); kind != "notAllowed" {
		t.Fatalf("allow with a holder: %s", kind)
	}

	// screen.revoke takes s2's grant and its operating back.
	browser.send(map[string]any{"type": "screen.revoke", "requestId": "f", "machine": machine, "sessionId": "s2", "device": id})
	if s := senjuOf(t, browser.next("senju"), id); s["operator"] != nil {
		t.Fatalf("revoked: %v", s)
	}
	daemon.next("screen.revoke")
	daemon.send(screenRequest("r12", "s2", id, click, ""))
	if kind := refusedOf(t, daemon, "r12"); kind != "notAllowed" {
		t.Fatalf("after revoke: %s", kind)
	}

	// The Senju stopping forgets every grant of it: s1's viewing too.
	senju.send(senjuStatus(true))
	toldSenju(t, browser, id, stopped)
	senju.send(senjuStatus(false))
	toldSenju(t, browser, id, running)
	daemon.send(screenRequest("r13", "s1", id, screenshot, ""))
	if kind := refusedOf(t, daemon, "r13"); kind != "notAllowed" {
		t.Fatalf("after a stop: %s", kind)
	}

	// The session's end forgets its grants.
	browser.send(map[string]any{"type": "screen.grant", "requestId": "g", "machine": machine, "sessionId": "s2", "device": id, "level": "operate"})
	browser.next("senju")
	daemon.next("screen.grant")
	daemon.send(screenRequest("r14", "s2", id, click, ""))
	passes(t, daemon, senju, "r14")
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{}})
	if s := senjuOf(t, browser.next("senju"), id); s["operator"] != nil {
		t.Fatalf("ended: %v", s)
	}
	daemon.send(screenRequest("r15", "s2", id, click, ""))
	if kind := refusedOf(t, daemon, "r15"); kind != "notAllowed" {
		t.Fatalf("after the end: %s", kind)
	}
}

// What was recorded lasts while the gasho-daemon's connection does: one that says hello again starts with nothing.
func TestAGashoDaemonConnectingAgainStartsWithNoGrant(t *testing.T) {
	h := start(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	machine, daemonToken := m["deviceId"].(string), m["token"]
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	browser, err := h.dial("/ws/client", http.Header{"Cookie": {strings.Split(headers.Get("Set-Cookie"), ";")[0]}})
	if err != nil {
		t.Fatal(err)
	}
	browser.next("snapshot")
	daemon, err := h.dial("/ws/daemon", nil)
	if err != nil {
		t.Fatal(err)
	}
	daemon.send(map[string]any{"type": "hello", "machineId": machine, "token": daemonToken, "daemonVersion": "1.91.0"})
	daemon.next("welcome")
	h.daemonKnowsSenju(daemon)
	browser.next("machine")
	id, token := h.pairSenju("desktop")
	senju := h.connectSenju(id, token, browser)
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{map[string]any{"sessionId": "s1", "cwd": "/home/rg", "status": "busy", "managed": true}}})
	browser.next("machine")
	browser.send(map[string]any{"type": "screen.grant", "requestId": "a", "machine": machine, "sessionId": "s1", "device": id, "level": "view"})
	daemon.next("screen.grant")
	daemon.send(screenRequest("r1", "s1", id, screenshot, ""))
	passes(t, daemon, senju, "r1")

	// Its connection is cut and it says hello again: the grant is gone (gasho-daemon asks the person again).
	daemon.c.Close(websocket.StatusNormalClosure, "")
	browser.next("machine")
	daemon, err = h.dial("/ws/daemon", nil)
	if err != nil {
		t.Fatal(err)
	}
	daemon.send(map[string]any{"type": "hello", "machineId": machine, "token": daemonToken, "daemonVersion": "1.91.0"})
	daemon.next("welcome")
	h.daemonKnowsSenju(daemon)
	daemon.send(screenRequest("r2", "s1", id, screenshot, ""))
	if kind := refusedOf(t, daemon, "r2"); kind != "notAllowed" {
		t.Fatalf("connected again: %s", kind)
	}
}

func field(v any, key string) any {
	m, _ := v.(map[string]any)
	return m[key]
}

// While the Beta feature senju is Off, nothing is done: Senjus are closed, commands are not relayed, nothing is told.
func TestNothingIsDoneWhileTheBetaFeatureSenjuIsOff(t *testing.T) {
	h := start(t)
	_, daemon, browser, cookie := h.senjuDaemon()
	id, token := h.pairSenju("desktop")
	senju := h.connectSenju(id, token, browser)

	browser.send(map[string]any{"type": "beta.set", "requestId": "a", "id": "senju", "on": false})
	resultOf(t, browser, "a")
	if code := senju.closed(); code != relay.CloseSenjuDisabled {
		t.Fatalf("closed: %v", code)
	}
	if enabled := enabledOf(daemon.next("beta")); slices.Contains(enabled, any("senju")) {
		t.Fatalf("daemon: %v", enabled)
	}
	if again := h.senjuSays(id, token); again.closed() != relay.CloseSenjuDisabled {
		t.Fatal("a Senju is taken while Off")
	}
	daemon.send(screenRequest("r1", "s1", id, screenshot, ""))
	daemon.send(map[string]any{"type": "worktree.name", "requestId": "w", "path": "/home/rg/x", "name": "x"})
	if m := daemon.next("screen.result", "worktree.name.result"); m["type"] != "worktree.name.result" {
		t.Fatalf("relayed while Off: %v", m)
	}
	browser.send(map[string]any{"type": "senju.policy.set", "requestId": "b", "device": id, "policy": "operate"})
	if r := resultOf(t, browser, "b"); r["ok"] != false {
		t.Fatalf("policy.set while Off: %v", r)
	}
	browser.notSent("senju")
	page, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	if s, has := page.next("snapshot")["senju"]; has {
		t.Fatalf("snapshot: %v", s)
	}

	// On again: Senjus are taken, and everyone is told them.
	browser.send(map[string]any{"type": "beta.set", "requestId": "c", "id": "senju", "on": nil})
	if s := senjuOf(t, browser.next("senju"), id); s["connected"] != false {
		t.Fatalf("on again: %v", s)
	}
	daemon.next("senju")
	h.connectSenju(id, token, browser)
}
