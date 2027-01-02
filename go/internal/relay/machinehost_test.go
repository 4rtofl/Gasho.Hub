// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"reflect"
	"testing"
	"time"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// The machine that gasho-daemon, gasho-senju and gasho-hub run on, as the screens are told it (4rtofl/Gasho.Hub#470).

const markA, markB = "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"

func hostA() map[string]any {
	return map[string]any{"mark": markA, "os": "linux", "osName": "Ubuntu"}
}

// senjuWithHost connects a gasho-senju whose hello has host (left out when nil), and returns once told (a browser or a
// gasho-daemon) is told its state.
func (h *hubT) senjuWithHost(id, token string, host any, told *peer) *peer {
	h.t.Helper()
	p, err := h.dial("/ws/senju", nil)
	if err != nil {
		h.t.Fatal(err)
	}
	hello := map[string]any{"type": "hello", "deviceId": id, "token": token, "senjuVersion": "9.0.0", "platform": "x11"}
	if host != nil {
		hello["host"] = host
	}
	p.send(hello)
	p.next("welcome")
	p.send(senjuStatus(false))
	toldSenju(h.t, told, id, running)
	return p
}

// 1
func TestTheScreensAreToldTheMachineOfAGashoDaemonAndOfASenju(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.registered("9.0.0")
	daemon.send(map[string]any{"type": "capabilities", "canSenju": true, "host": hostA()})
	if m := browser.next("machine")["machine"].(map[string]any); !reflect.DeepEqual(m["host"], hostA()) {
		t.Fatalf("machine: %v", m["host"])
	}
	daemon.next("senju")
	id, token := h.pairSenju("desk")
	h.senjuWithHost(id, token, hostA(), browser)

	// A gasho-daemon drops a message with a field it does not know: it is not told the Senju's.
	if s := toldSenju(t, daemon, id, running); s["host"] != nil {
		t.Fatalf("a gasho-daemon is told: %v", s)
	}
	snapshot := h.browserOfSnapshot(cookie)
	if s := snapshot["senju"].([]any)[0].(map[string]any); !reflect.DeepEqual(s["host"], hostA()) {
		t.Fatalf("senju: %v", s)
	}

	// Kept while they are offline and as gasho-hub starts again, so that they still show as one machine.
	h.restart()
	snapshot = h.browserOfSnapshot(cookie)
	m, s := snapshot["machines"].([]any)[0].(map[string]any), snapshot["senju"].([]any)[0].(map[string]any)
	if m["id"] != machine || m["connected"] != false || !reflect.DeepEqual(m["host"], hostA()) {
		t.Fatalf("the machine after a restart: %v", m)
	}
	if s["connected"] != false || !reflect.DeepEqual(s["host"], hostA()) {
		t.Fatalf("the Senju after a restart: %v", s)
	}
}

// 2
func TestTheGashoServersOwnMachineIsToldWithTheSameMark(t *testing.T) {
	h := startWith(t, relay.Sources{Server: func() map[string]any {
		info := relay.ServerInfo("")
		info["host"] = hostA()
		return info
	}})
	_, daemon, browser, cookie := h.registered("9.0.0")
	daemon.send(map[string]any{"type": "capabilities", "host": hostA()})
	browser.next("machine")
	snapshot := h.browserOfSnapshot(cookie)
	server := snapshot["server"].(map[string]any)["host"].(map[string]any)
	m := snapshot["machines"].([]any)[0].(map[string]any)["host"].(map[string]any)
	if server["mark"] != markA || m["mark"] != server["mark"] {
		t.Fatalf("server %v, machine %v", server, m)
	}
}

// 3
func TestThoseThatTellNoMachineAreListedAsBefore(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.registered("1.92.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "host": hostA()})
	browser.next("machine")
	// gasho-daemon went back to a version that does not tell it.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true})
	m := browser.next("machine")["machine"].(map[string]any)
	if _, there := m["host"]; there || m["id"] != machine || m["canLaunch"] != true {
		t.Fatalf("machine: %v", m)
	}
	id, token := h.pairSenju("desk")
	first := h.senjuWithHost(id, token, hostA(), browser)
	h.senjuWithHost(id, token, nil, browser)
	first.closed()
	for _, when := range []string{"connected", "restarted"} {
		snapshot := h.browserOfSnapshot(cookie)
		m := snapshot["machines"].([]any)[0].(map[string]any)
		s := snapshot["senju"].([]any)[0].(map[string]any)
		_, ofMachine := m["host"]
		_, ofSenju := s["host"]
		if ofMachine || ofSenju || m["id"] != machine || s["id"] != id {
			t.Fatalf("%s: %v %v", when, m, s)
		}
		if when == "connected" {
			h.restart()
		}
	}
}

// Only what a screen can read is passed on: a mark of another form could say something of the machine.
func TestWhatIsNotAMachineIsLeftOut(t *testing.T) {
	h := start(t)
	_, daemon, browser, _ := h.registered("9.0.0")
	for _, c := range []struct{ said, told any }{
		{"my-laptop", nil},
		{map[string]any{}, nil},
		{map[string]any{"mark": "my-laptop", "os": "plan9", "osName": "  "}, nil},
		{map[string]any{"mark": markB + "0", "os": "macos", "serial": "C02"}, map[string]any{"os": "macos"}},
		{map[string]any{"mark": markB, "osName": 3}, map[string]any{"mark": markB}},
	} {
		daemon.send(map[string]any{"type": "capabilities", "host": c.said})
		if got := browser.next("machine")["machine"].(map[string]any)["host"]; !reflect.DeepEqual(got, c.told) {
			t.Errorf("%v: %v, want %v", c.said, got, c.told)
		}
	}
}

// A device revoked leaves nothing of its machine in hub.db.
func TestTheMachineOfADeviceRevokedIsForgotten(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("9.0.0")
	daemon.send(map[string]any{"type": "capabilities", "host": hostA()})
	browser.next("machine")
	kept := func() int64 {
		n, err := db.SelectOne[int64](h.ctx, "SELECT count(*) FROM device_hosts")
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := kept(); n != 1 {
		t.Fatalf("%d kept", n)
	}
	if ok, err := store.RevokeDevice(h.ctx, machine, time.Now().UnixMilli()); err != nil || !ok {
		t.Fatalf("revoke: %v %v", ok, err)
	}
	if n := kept(); n != 0 {
		t.Fatalf("%d kept after the device was revoked", n)
	}
}
