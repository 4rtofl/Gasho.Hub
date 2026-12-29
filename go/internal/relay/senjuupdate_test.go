// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// Updating a gasho-senju from Gasho (4rtofl/Gasho.Epic#1979, 4rtofl/Gasho.Hub#438, docs/senju.md).

// senjuStatusWith is a gasho-senju's status that says whether it can be updated from Gasho.
func senjuStatusWith(update map[string]any) map[string]any {
	status := senjuStatus(false)
	status["update"] = update
	return status
}

// canUpdate is a Senju that told it can be updated; noProgress one that tells no update under way.
func canUpdate(s map[string]any) bool {
	u, _ := s["update"].(map[string]any)
	return running(s) && u != nil && u["canUpdate"] == true
}

func noProgress(s map[string]any) bool {
	u, _ := s["update"].(map[string]any)
	return canUpdate(s) && u["progress"] == nil
}

// updatable is a Senju connected that told it can be updated, and a browser told so.
func (h *hubT) updatable(browser *peer) (id, token string, senju *peer) {
	h.t.Helper()
	id, token = h.pairSenju("desktop")
	senju = h.senjuSays(id, token)
	senju.next("welcome")
	senju.send(senjuStatusWith(map[string]any{"canUpdate": true}))
	toldSenju(h.t, browser, id, canUpdate)
	return id, token, senju
}

func senjuUpdate(rid, device, version string) map[string]any {
	return map[string]any{"type": "senju.update", "requestId": rid, "device": device, "version": version}
}

// The latest versions the relay is handed reach a screen as it connects, and the screens connected when they change,
// with gasho-senju's among them.
func TestTheLatestGashoSenjuReachesTheScreens(t *testing.T) {
	h := startWith(t, relay.Sources{Latest: func() (any, bool) {
		return json.RawMessage(`{"checkedAt":1,"daemon":"1.103.0","hub":"1.99.0","senju":"0.3.0"}`), true
	}})
	_, _, _, cookie := h.registered("1.91.0")
	page, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	if l, _ := page.next("snapshot")["latest"].(map[string]any); l["senju"] != "0.3.0" || l["daemon"] != "1.103.0" || l["hub"] != "1.99.0" {
		t.Fatalf("snapshot: %v", l)
	}
	h.hub.LatestChanged(json.RawMessage(`{"checkedAt":2,"daemon":"1.103.0","hub":"1.99.0","senju":"0.4.0"}`))
	if l, _ := page.next("latest")["latest"].(map[string]any); l["senju"] != "0.4.0" {
		t.Fatalf("latest: %v", l)
	}
}

// What a gasho-senju says of updating it in its status reaches the browsers as SenjuInfo.update, kept to what is
// expected; a gasho-senju that says nothing of it has none.
func TestWhatASenjuSaysOfUpdatingItReachesTheBrowsers(t *testing.T) {
	h := start(t)
	_, _, browser, cookie := h.registered("1.91.0")
	old, oldToken := h.pairSenju("old")
	h.connectSenju(old, oldToken, browser)
	id, token := h.pairSenju("desktop")
	senju := h.senjuSays(id, token)
	senju.next("welcome")

	senju.send(senjuStatusWith(map[string]any{"canUpdate": true, "junk": 1}))
	s := toldSenju(t, browser, id, canUpdate)
	if want := map[string]any{"canUpdate": true}; !reflect.DeepEqual(s["update"], want) {
		t.Fatalf("update: %v", s["update"])
	}

	// An update under way, one that failed, one rolled back: each with the fields of SenjuUpdateInfo only.
	senju.send(senjuStatusWith(map[string]any{
		"canUpdate":  true,
		"progress":   map[string]any{"version": "0.4.0", "step": "install", "at": 1700000000000, "junk": 1},
		"failed":     map[string]any{"version": "0.3.5", "error": "確かめられませんでした", "at": 1600000000000},
		"rolledBack": map[string]any{"from": "0.3.4", "to": "0.3.0", "error": "起動しませんでした", "at": 1500000000000},
	}))
	s = toldSenju(t, browser, id, func(s map[string]any) bool { return canUpdate(s) && !noProgress(s) })
	want := map[string]any{
		"canUpdate":  true,
		"progress":   map[string]any{"version": "0.4.0", "step": "install", "at": float64(1700000000000)},
		"failed":     map[string]any{"version": "0.3.5", "error": "確かめられませんでした", "at": float64(1600000000000)},
		"rolledBack": map[string]any{"from": "0.3.4", "to": "0.3.0", "error": "起動しませんでした", "at": float64(1500000000000)},
	}
	if !reflect.DeepEqual(s["update"], want) {
		t.Fatalf("update: %v", s["update"])
	}

	// One that cannot be updated from Gasho says why; a step that is none is left out.
	senju.send(senjuStatusWith(map[string]any{"canUpdate": false, "reason": "パッケージで入れたものは、Gasho から更新できません。",
		"progress": map[string]any{"version": "0.4.0", "step": "download", "at": 1}}))
	s = toldSenju(t, browser, id, func(s map[string]any) bool {
		u, _ := s["update"].(map[string]any)
		return u != nil && u["canUpdate"] == false
	})
	if want := map[string]any{"canUpdate": false, "reason": "パッケージで入れたものは、Gasho から更新できません。"}; !reflect.DeepEqual(s["update"], want) {
		t.Fatalf("update: %v", s["update"])
	}

	// A status without update again: none; what is not an update is none either.
	senju.send(senjuStatus(false))
	toldSenju(t, browser, id, func(s map[string]any) bool { return running(s) && s["update"] == nil })
	senju.send(senjuStatusWith(map[string]any{"canUpdate": "yes"}))
	senju.send(senjuStatusWith(map[string]any{"canUpdate": true}))
	toldSenju(t, browser, id, func(s map[string]any) bool {
		if u, has := s["update"]; has && !reflect.DeepEqual(u, map[string]any{"canUpdate": true}) {
			t.Fatalf("update: %v", u)
		}
		return canUpdate(s)
	})

	// A page that connects is told the same in its snapshot; the gasho-senju that said nothing has no update.
	page, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	list := map[string]any{"devices": page.next("snapshot")["senju"]}
	if s := senjuOf(t, list, id); !reflect.DeepEqual(s["update"], map[string]any{"canUpdate": true}) {
		t.Fatalf("snapshot: %v", s)
	}
	if s := senjuOf(t, list, old); s["connected"] != true {
		t.Fatalf("snapshot: %v", s)
	} else if _, has := s["update"]; has {
		t.Fatalf("a gasho-senju that said nothing of it: %v", s)
	}
}

// The Senjus a gasho-daemon is told never have `update`: it drops a message with a field it does not know. What only
// changes `update` is not told to it again.
func TestAGashoDaemonIsToldTheSenjusWithoutUpdate(t *testing.T) {
	h := start(t)
	_, daemon, browser, _ := h.senjuDaemon()
	id, token := h.pairSenju("desktop")
	senju := h.senjuSays(id, token)
	senju.next("welcome")
	senju.send(senjuStatusWith(map[string]any{"canUpdate": true}))
	toldSenju(t, browser, id, canUpdate)
	s := toldSenju(t, daemon, id, running)
	if _, has := s["update"]; has {
		t.Fatalf("a gasho-daemon told update: %v", s)
	}

	// Only the update changes: the browsers are told, the gasho-daemon is not.
	senju.send(senjuStatusWith(map[string]any{"canUpdate": true,
		"progress": map[string]any{"version": "0.4.0", "step": "install", "at": 1}}))
	toldSenju(t, browser, id, func(s map[string]any) bool { return canUpdate(s) && !noProgress(s) })

	// The next thing it is told of the Senjus is the policy set after that (it was not told of the update's progress),
	// and has no update either.
	browser.send(map[string]any{"type": "senju.policy.set", "requestId": "p", "device": id, "policy": "view"})
	resultOf(t, browser, "p")
	s = senjuOf(t, daemon.next("senju"), id)
	if _, has := s["update"]; has || s["policy"] != "view" {
		t.Fatalf("a gasho-daemon told: %v", s)
	}

	// A gasho-daemon that says it handles the Senjus afterwards is told them without update too.
	daemon.send(map[string]any{"type": "capabilities"})
	daemon.send(map[string]any{"type": "capabilities", "canSenju": true})
	s = senjuOf(t, daemon.next("senju"), id)
	if _, has := s["update"]; has || s["connected"] != true {
		t.Fatalf("a gasho-daemon told: %v", s)
	}
}

// A browser's senju.update goes to that gasho-senju as update, with a request id of the Gasho server's, and the
// gasho-senju's update.result comes back to the browser that asked as server.result.
func TestASenjuUpdateGoesToItsGashoSenjuAndItsResultComesBack(t *testing.T) {
	h := start(t)
	_, _, browser, cookie := h.registered("1.91.0")
	id, _, senju := h.updatable(browser)
	other, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	other.next("snapshot")

	browser.send(senjuUpdate("u1", id, "0.4.0"))
	got := senju.next("update")
	hubID, _ := got["requestId"].(string)
	if want := map[string]any{"type": "update", "requestId": hubID, "version": "0.4.0"}; hubID == "" || hubID == "u1" || !reflect.DeepEqual(got, want) {
		t.Fatalf("update: %v", got)
	}
	// Its progress is told as it goes; an answer to another request is not this one's.
	senju.send(senjuStatusWith(map[string]any{"canUpdate": true,
		"progress": map[string]any{"version": "0.4.0", "step": "install", "at": 1}}))
	toldSenju(t, browser, id, func(s map[string]any) bool { return canUpdate(s) && !noProgress(s) })
	senju.send(map[string]any{"type": "update.result", "requestId": "u1", "ok": false, "error": "no such request"})
	senju.send(map[string]any{"type": "update.result", "requestId": hubID, "ok": true})
	if r := resultOf(t, browser, "u1"); !reflect.DeepEqual(r, map[string]any{"ok": true}) {
		t.Fatalf("result: %v", r)
	}
	// Answered once, and to the browser that asked only.
	senju.send(map[string]any{"type": "update.result", "requestId": hubID, "ok": false, "error": "again"})
	senju.send(senjuStatusWith(map[string]any{"canUpdate": true}))
	toldSenju(t, browser, id, noProgress)
	browser.notSent("server.result")
	other.notSent("server.result")

	// One the gasho-senju refuses comes back with why.
	browser.send(senjuUpdate("u2", id, "0.1.0"))
	got = senju.next("update")
	senju.send(map[string]any{"type": "update.result", "requestId": got["requestId"], "ok": false, "error": "今より古いバージョンには更新できません。"})
	if r := resultOf(t, browser, "u2"); !reflect.DeepEqual(r, map[string]any{"ok": false, "error": "今より古いバージョンには更新できません。"}) {
		t.Fatalf("refused by the gasho-senju: %v", r)
	}
	browser.send(senjuUpdate("u3", id, "0.4.0"))
	got = senju.next("update")
	senju.send(map[string]any{"type": "update.result", "requestId": got["requestId"], "ok": false})
	if r := resultOf(t, browser, "u3"); r["ok"] != false || r["error"] == nil || r["error"] == "" {
		t.Fatalf("refused without why: %v", r)
	}
}

// senju.update is refused with why, and nothing is sent to a gasho-senju, for a device that is not a Senju, a Senju not
// connected, one that told nothing of updating it, one that cannot be updated, and a version that is none.
func TestASenjuUpdateThatCannotGoIsRefusedWithWhy(t *testing.T) {
	h := start(t)
	machine, _, browser, _ := h.registered("1.91.0")
	refused := func(rid, device string, version any, why string) {
		t.Helper()
		browser.send(map[string]any{"type": "senju.update", "requestId": rid, "device": device, "version": version})
		r := resultOf(t, browser, rid)
		if e, _ := r["error"].(string); r["ok"] != false || e == "" || !strings.Contains(e, why) {
			t.Fatalf("%s: %v", rid, r)
		}
	}

	// Unknown: no such device, and a working server is no Senju.
	refused("a1", "no-such-device", "0.4.0", "登録されていません")
	refused("a2", machine, "0.4.0", "登録されていません")

	// Connected, its status not told yet (one that went is not connected: below).
	id, token := h.pairSenju("desktop")
	senju := h.senjuSays(id, token)
	senju.next("welcome")
	toldSenju(t, browser, id, func(s map[string]any) bool { return s["connected"] == true })
	refused("b2", id, "0.4.0", "つながっていません")

	// It told its status without update: a gasho-senju that does not know the update.
	senju.send(senjuStatus(false))
	toldSenju(t, browser, id, running)
	refused("c1", id, "0.4.0", "対応していません")

	// It cannot be updated from Gasho: its own reason, or one of the Gasho server's.
	senju.send(senjuStatusWith(map[string]any{"canUpdate": false, "reason": "パッケージで入れたものは、Gasho から更新できません。"}))
	toldSenju(t, browser, id, func(s map[string]any) bool { return s["update"] != nil })
	refused("d1", id, "0.4.0", "パッケージで入れたものは、Gasho から更新できません。")
	senju.send(senjuStatusWith(map[string]any{"canUpdate": false}))
	toldSenju(t, browser, id, func(s map[string]any) bool {
		u, _ := s["update"].(map[string]any)
		return u != nil && u["reason"] == nil
	})
	refused("d2", id, "0.4.0", "更新できません")

	// It can: a version that is none is refused all the same.
	senju.send(senjuStatusWith(map[string]any{"canUpdate": true}))
	toldSenju(t, browser, id, canUpdate)
	refused("e1", id, "latest", "バージョン")
	refused("e2", id, nil, "バージョン")
	refused("e3", id, "0.4.0-beta", "バージョン")

	// Nothing of all that reached the gasho-senju: the first update it gets is the one that can go.
	browser.send(senjuUpdate("f1", id, "0.5.0"))
	if got := senju.next("update", "screen.request"); got["type"] != "update" || got["version"] != "0.5.0" {
		t.Fatalf("reached the gasho-senju: %v", got)
	}
	// While it is being updated, another update of it is refused.
	refused("f2", id, "0.5.0", "更新しています")

	// Gone, it is not connected again.
	senju.c.Close(websocket.StatusNormalClosure, "")
	resultOf(t, browser, "f1")
	toldSenju(t, browser, id, func(s map[string]any) bool { return s["connected"] == false })
	refused("g1", id, "0.4.0", "つながっていません")
}

// A gasho-senju that goes before it answers (it restarts into the new version, or its connection is cut) leaves no
// browser waiting: the one that asked is told so. One whose device is revoked meanwhile is answered too.
func TestASenjuThatGoesBeforeItsResultLeavesNoBrowserWaiting(t *testing.T) {
	h := start(t)
	_, _, browser, _ := h.registered("1.91.0")
	id, token, senju := h.updatable(browser)

	browser.send(senjuUpdate("u1", id, "0.4.0"))
	senju.next("update")
	senju.c.Close(websocket.StatusNormalClosure, "")
	if r := resultOf(t, browser, "u1"); r["ok"] != false || !strings.Contains(r["error"].(string), "切れました") {
		t.Fatalf("gone: %v", r)
	}

	// Replaced by a new connection of the same device before it answered.
	senju = h.senjuSays(id, token)
	senju.next("welcome")
	senju.send(senjuStatusWith(map[string]any{"canUpdate": true}))
	toldSenju(t, browser, id, canUpdate)
	browser.send(senjuUpdate("u2", id, "0.4.0"))
	senju.next("update")
	again := h.senjuSays(id, token)
	again.next("welcome")
	if r := resultOf(t, browser, "u2"); r["ok"] != false {
		t.Fatalf("replaced: %v", r)
	}

	// Its registration revoked before it answered.
	again.send(senjuStatusWith(map[string]any{"canUpdate": true}))
	toldSenju(t, browser, id, canUpdate)
	browser.send(senjuUpdate("u3", id, "0.4.0"))
	again.next("update")
	h.hub.DeviceRevoked(id)
	if r := resultOf(t, browser, "u3"); r["ok"] != false {
		t.Fatalf("revoked: %v", r)
	}
}

// A gasho-senju that connects again after an update says its new version in its hello, and the update of its new
// status takes the place of the one before.
func TestASenjuConnectedAgainAfterAnUpdateIsToldWithItsNewVersion(t *testing.T) {
	h := start(t)
	_, _, browser, _ := h.registered("1.91.0")
	id, token, senju := h.updatable(browser)
	browser.send(senjuUpdate("u1", id, "0.4.0"))
	got := senju.next("update")
	senju.send(senjuStatusWith(map[string]any{"canUpdate": true,
		"progress": map[string]any{"version": "0.4.0", "step": "restart", "at": 2}}))
	senju.send(map[string]any{"type": "update.result", "requestId": got["requestId"], "ok": true})
	if r := resultOf(t, browser, "u1"); r["ok"] != true {
		t.Fatalf("result: %v", r)
	}
	senju.c.Close(websocket.StatusNormalClosure, "")
	toldSenju(t, browser, id, func(s map[string]any) bool { return s["connected"] == false })

	// The new version connects: no update of the connection before is told as its own.
	p, err := h.dial("/ws/senju", nil)
	if err != nil {
		t.Fatal(err)
	}
	p.send(map[string]any{"type": "hello", "deviceId": id, "token": token, "senjuVersion": "0.4.0", "platform": "x11"})
	p.next("welcome")
	s := toldSenju(t, browser, id, func(s map[string]any) bool { return s["connected"] == true })
	if _, has := s["update"]; has || s["version"] != "0.4.0" {
		t.Fatalf("connected again: %v", s)
	}
	p.send(senjuStatusWith(map[string]any{"canUpdate": true}))
	s = toldSenju(t, browser, id, running)
	if s["version"] != "0.4.0" || !reflect.DeepEqual(s["update"], map[string]any{"canUpdate": true}) {
		t.Fatalf("after the update: %v", s)
	}

	// One that came back as the version before says so in its new status.
	p.send(senjuStatusWith(map[string]any{"canUpdate": true,
		"rolledBack": map[string]any{"from": "0.5.0", "to": "0.4.0", "at": 3}}))
	s = toldSenju(t, browser, id, func(s map[string]any) bool {
		u, _ := s["update"].(map[string]any)
		return u != nil && u["rolledBack"] != nil
	})
	want := map[string]any{"canUpdate": true, "rolledBack": map[string]any{"from": "0.5.0", "to": "0.4.0", "at": float64(3)}}
	if !reflect.DeepEqual(s["update"], want) {
		t.Fatalf("rolled back: %v", s["update"])
	}
}

// senju.update is taken from those senju.policy.set is taken from: a registered browser's connection. A gasho-daemon's
// and a gasho-senju's are not answered, and nothing goes to the Senju; no connection is made without a registration.
func TestASenjuUpdateIsTakenOnlyFromWhereThePolicyIs(t *testing.T) {
	h := start(t)
	_, daemon, browser, _ := h.senjuDaemon()
	id, _, senju := h.updatable(browser)
	otherID, otherToken := h.pairSenju("laptop")
	other := h.connectSenju(otherID, otherToken, browser)

	// From a gasho-daemon and from another gasho-senju: neither senju.update nor senju.policy.set does anything.
	daemon.send(senjuUpdate("d1", id, "9.9.9"))
	daemon.send(map[string]any{"type": "senju.policy.set", "requestId": "d2", "device": id, "policy": "operate"})
	other.send(senjuUpdate("s1", id, "8.8.8"))
	other.send(map[string]any{"type": "senju.policy.set", "requestId": "s2", "device": id, "policy": "operate"})
	// What each sent after them was taken: so were they.
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		map[string]any{"sessionId": "s1", "cwd": "/home/rg", "status": "busy", "managed": true}}})
	browser.next("machine")
	other.send(senjuStatus(true))
	if s := toldSenju(t, browser, otherID, stopped); s["policy"] != "ask" {
		t.Fatalf("policy: %v", s)
	}
	browser.notSent("server.result")

	// From the browser, both are taken; the update the gasho-senju gets first is the browser's.
	browser.send(map[string]any{"type": "senju.policy.set", "requestId": "b1", "device": id, "policy": "view"})
	if s := toldSenju(t, browser, id, func(s map[string]any) bool { return s["policy"] != "ask" }); s["policy"] != "view" {
		t.Fatalf("policy: %v", s)
	}
	resultOf(t, browser, "b1")
	browser.send(senjuUpdate("b2", id, "0.4.0"))
	got := senju.next("update")
	if got["version"] != "0.4.0" {
		t.Fatalf("an update of another's reached the gasho-senju: %v", got)
	}
	senju.send(map[string]any{"type": "update.result", "requestId": got["requestId"], "ok": true})
	if r := resultOf(t, browser, "b2"); r["ok"] != true {
		t.Fatalf("result: %v", r)
	}

	// Without a registered browser's cookie there is no connection to send it on.
	if p, err := h.dial("/ws/client", nil); err == nil {
		p.send(senjuUpdate("x1", id, "7.7.7"))
		if code := p.closed(); code != relay.CloseUnauthorized {
			t.Fatalf("an unregistered browser: %v", code)
		}
	}
}
