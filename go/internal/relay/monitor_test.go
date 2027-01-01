// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// The load of a working server, sent to the screens that watch it only (docs/monitor.md, 4rtofl/Gasho.Hub#468).

// monitorHub is a registered working server, whose gasho-daemon may connect again and again, and a screen's cookie.
type monitorHub struct {
	*hubT
	machine, token, cookie string
}

func startMonitor(t *testing.T) *monitorHub {
	t.Helper()
	h := start(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	return &monitorHub{h, m["deviceId"].(string), m["token"].(string), strings.Split(headers.Get("Set-Cookie"), ";")[0]}
}

func (h *monitorHub) hello() map[string]any {
	return map[string]any{"type": "hello", "machineId": h.machine, "token": h.token, "daemonVersion": "1.300.0"}
}

func canMonitor(said any) map[string]any {
	return map[string]any{"type": "capabilities", "canLaunch": true, "canMonitor": said}
}

// connect is the working server's gasho-daemon connected, before it says what it can do.
func (h *monitorHub) connect() *peer {
	h.t.Helper()
	d, err := h.dial("/ws/daemon", nil)
	if err != nil {
		h.t.Fatal(err)
	}
	d.send(h.hello())
	d.next("welcome")
	return d
}

// daemon is the working server's gasho-daemon connected, which said that it can monitor.
func (h *monitorHub) daemon() *peer {
	h.t.Helper()
	d := h.connect()
	d.send(canMonitor(true))
	return d
}

func sampleOf(at int) map[string]any {
	return map[string]any{"at": float64(at), "cpu": map[string]any{"usage": 12.5, "cores": []any{1.0, 24.0}},
		"gpus": []any{map[string]any{"id": "0000:01:00.0", "unreadable": "driver"}}, "later": "x"}
}

func tell(daemon *peer, at int) {
	daemon.t.Helper()
	daemon.send(map[string]any{"type": "monitor", "sample": sampleOf(at)})
}

func watch(screen *peer, machine string) {
	screen.t.Helper()
	m := map[string]any{"type": "monitor.watch"}
	if machine != "" {
		m["machine"] = machine
	}
	screen.send(m)
}

// wantSets is that the gasho-daemon was sent these monitor.set and no other since it was last asked, by what was taken
// of the screens (heard) and of itself before.
func wantSets(daemon *peer, want ...bool) {
	daemon.t.Helper()
	daemon.send(map[string]any{"type": "worktree.name", "requestId": "taken"})
	var got []bool
	for {
		m := daemon.next("monitor.set", "worktree.name.result")
		if m["type"] != "monitor.set" {
			break
		}
		if on, ok := m["on"].(bool); !ok || len(m) != 2 {
			daemon.t.Fatalf("monitor.set: %v", m)
		} else {
			got = append(got, on)
		}
	}
	if !reflect.DeepEqual(got, want) {
		daemon.t.Fatalf("monitor.set: %v, want %v", got, want)
	}
}

// heard is once all the screen sent was taken.
func heard(screen *peer) {
	screen.t.Helper()
	screen.send(map[string]any{"type": "ping"})
	screen.next("pong")
}

// wantSamples is that the screen was sent the samples of these times and no other since it was last asked; 0 is that
// it was told they stopped. What the gasho-daemon sent is taken before (wantSets).
func (h *monitorHub) wantSamples(screen *peer, want ...int) {
	h.t.Helper()
	screen.send(map[string]any{"type": "ping"})
	got := []map[string]any{}
	for {
		m := screen.next("machine.monitor", "pong")
		if m["type"] == "pong" {
			break
		}
		got = append(got, m)
	}
	wanted := []map[string]any{}
	for _, at := range want {
		m := map[string]any{"type": "machine.monitor", "machine": h.machine}
		if at != 0 {
			m["sample"] = sampleOf(at)
		}
		wanted = append(wanted, m)
	}
	if !reflect.DeepEqual(got, wanted) {
		h.t.Fatalf("machine.monitor: %v, want %v", got, wanted)
	}
}

// pages waits until n screens are connected.
func (h *monitorHub) pages(n int) {
	h.t.Helper()
	for end := time.Now().Add(5 * time.Second); h.hub.Pages() != n; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			h.t.Fatalf("%d screens connected, want %d", h.hub.Pages(), n)
		}
	}
}

// Conditions 1 and 6.
func TestTheLoadOfAWorkingServerGoesOnlyToTheScreenThatWatchesIt(t *testing.T) {
	h := startMonitor(t)
	a, b := h.browserOf(h.cookie), h.browserOf(h.cookie)
	d := h.daemon()
	wantSets(d)
	for a.next("machine")["machine"].(map[string]any)["canMonitor"] != true {
	}
	watch(b, "another")
	heard(b)
	watch(a, h.machine)
	heard(a)
	wantSets(d, true)
	tell(d, 1)
	tell(d, 2)
	wantSets(d)
	h.wantSamples(a, 1, 2)
	h.wantSamples(b)
	// Saying it again changes nothing, nor does what is not a working server.
	watch(a, h.machine)
	for _, wrong := range []any{nil, 1, "", []any{h.machine}} {
		a.send(map[string]any{"type": "monitor.watch", "machine": wrong})
	}
	heard(a)
	tell(d, 3)
	wantSets(d)
	h.wantSamples(a, 3)
	// Another working server takes its place.
	watch(a, "another")
	heard(a)
	wantSets(d, false)
}

// Condition 2.
func TestTheLoadIsReadUntilTheLastScreenStopsWatching(t *testing.T) {
	h := startMonitor(t)
	a, b := h.browserOf(h.cookie), h.browserOf(h.cookie)
	d := h.daemon()
	watch(a, h.machine)
	watch(b, h.machine)
	heard(a)
	heard(b)
	wantSets(d, true)
	watch(a, "")
	heard(a)
	tell(d, 1)
	wantSets(d)
	h.wantSamples(a)
	h.wantSamples(b, 1)
	watch(b, "")
	heard(b)
	wantSets(d, false)
	// One on its way then reaches no screen, and the gasho-daemon is told again.
	tell(d, 2)
	wantSets(d, false)
	h.wantSamples(a)
	h.wantSamples(b)
	// And it starts again.
	watch(a, h.machine)
	heard(a)
	wantSets(d, true)
}

// Condition 3: a connection that ends, or whose registration is taken away, watches no more.
func TestAScreenGoneWatchesNoMore(t *testing.T) {
	h := startMonitor(t)
	a, b := h.browserOf(h.cookie), h.browserOf(h.cookie)
	_, headers, device := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPad"}, nil)
	revoked := h.browserOf(strings.Split(headers.Get("Set-Cookie"), ";")[0])
	d := h.daemon()
	for _, s := range []*peer{a, b, revoked} {
		watch(s, h.machine)
		heard(s)
	}
	wantSets(d, true)
	a.c.CloseNow()
	h.pages(2)
	tell(d, 1)
	wantSets(d)
	h.wantSamples(b, 1)
	b.c.CloseNow()
	h.pages(1)
	wantSets(d)
	h.hub.DeviceRevoked(device["deviceId"].(string))
	h.pages(0)
	wantSets(d, false)
}

// Condition 3, of the only screen there is: its connection ending is enough.
func TestTheOnlyScreenGoneStopsTheLoad(t *testing.T) {
	h := startMonitor(t)
	a := h.browserOf(h.cookie)
	d := h.daemon()
	watch(a, h.machine)
	heard(a)
	wantSets(d, true)
	a.c.CloseNow()
	h.pages(0)
	wantSets(d, false)
	wantSets(d)
}

// Condition 4: started again on each connection, once it says it can; the screens hear that the samples stopped.
func TestAGashoDaemonConnectedAgainIsAskedAgainWhileWatched(t *testing.T) {
	h := startMonitor(t)
	a, other := h.browserOf(h.cookie), h.browserOf(h.cookie)
	watch(a, h.machine)
	heard(a)
	first := h.daemon()
	wantSets(first, true)
	tell(first, 1)
	wantSets(first)
	h.wantSamples(a, 1)
	first.c.CloseNow()
	for a.next("machine.monitor", "machine")["type"] != "machine.monitor" {
	}

	second := h.connect()
	wantSets(second)
	second.send(canMonitor(true))
	wantSets(second, true)
	// What it can do is said again on every change, which starts nothing twice.
	second.send(canMonitor(true))
	wantSets(second)

	// Replaced before gasho-hub knew that it ended.
	third := h.connect()
	wantSets(third)
	h.wantSamples(a, 0)
	third.send(canMonitor(true))
	wantSets(third, true)
	tell(third, 3)
	wantSets(third)
	h.wantSamples(a, 3)
	h.wantSamples(other)

	// No screen watches as it connects again.
	watch(a, "")
	heard(a)
	wantSets(third, false)
	fourth := h.daemon()
	wantSets(fourth)
	h.wantSamples(a)
}

// Condition 4, as gasho-hub starts again: the same whichever connects first.
func TestTheLoadIsReadAgainAfterGashoHubRestarts(t *testing.T) {
	for _, screenFirst := range []bool{true, false} {
		h := startMonitor(t)
		a := h.browserOf(h.cookie)
		d := h.daemon()
		watch(a, h.machine)
		heard(a)
		wantSets(d, true)
		h.restart()
		if screenFirst {
			a = h.browserOf(h.cookie)
			watch(a, h.machine)
			heard(a)
			d = h.daemon()
		} else {
			d = h.daemon()
			wantSets(d)
			a = h.browserOf(h.cookie)
			heard(a)
			wantSets(d)
			watch(a, h.machine)
			heard(a)
		}
		wantSets(d, true)
		tell(d, 1)
		wantSets(d)
		h.wantSamples(a, 1)
	}
}

// Condition 5: only true says so, and only for the connection it was said on.
func TestAGashoDaemonThatCannotMonitorIsNotAsked(t *testing.T) {
	h := startMonitor(t)
	a := h.browserOf(h.cookie)
	watch(a, h.machine)
	heard(a)
	shown := func(d *peer, want any) {
		t.Helper()
		wantSets(d)
		var last map[string]any
		a.send(map[string]any{"type": "ping"})
		for m := a.next("machine", "pong"); m["type"] != "pong"; m = a.next("machine", "pong") {
			last = m["machine"].(map[string]any)
		}
		if last == nil || last["canMonitor"] != want {
			t.Fatalf("canMonitor: %v, want %v", last, want)
		}
	}
	old := h.connect()
	shown(old, nil)
	for _, said := range []any{nil, false, "yes", 1} {
		old.send(canMonitor(said))
		shown(old, nil)
	}
	// Nor is one that sends what was not asked of it listened to, or asked to stop.
	tell(old, 1)
	wantSets(old)
	h.wantSamples(a)
	watch(a, "")
	heard(a)
	tell(old, 2)
	wantSets(old)
	watch(a, h.machine)
	heard(a)
	wantSets(old)

	d := h.daemon()
	wantSets(d, true)
	// An older one put back in its place.
	back := h.connect()
	shown(back, nil)
	h.wantSamples(a)
}

// One that no longer says it can is told once to stop, as it may still be reading, and the screens hear that the samples
// stopped. One that was not reading is told nothing.
func TestAGashoDaemonThatCanMonitorNoLonger(t *testing.T) {
	h := startMonitor(t)
	a := h.browserOf(h.cookie)
	d := h.daemon()
	watch(a, h.machine)
	heard(a)
	wantSets(d, true)
	d.send(map[string]any{"type": "capabilities", "canLaunch": true})
	wantSets(d, false)
	h.wantSamples(a, 0)
	d.send(canMonitor(nil))
	tell(d, 1)
	wantSets(d)
	h.wantSamples(a)
	d.send(canMonitor(true))
	wantSets(d, true)
	watch(a, "")
	heard(a)
	wantSets(d, false)
	d.send(canMonitor(nil))
	wantSets(d)
}

// What it can do ends with its connection, for the screens there are and for one that comes meanwhile.
func TestAWorkingServerOfflineIsNotSaidToMonitor(t *testing.T) {
	h := startMonitor(t)
	a := h.browserOf(h.cookie)
	d := h.daemon()
	for a.next("machine")["machine"].(map[string]any)["canMonitor"] != true {
	}
	d.c.CloseNow()
	m := a.next("machine")["machine"].(map[string]any)
	if m["connected"] != false || m["canMonitor"] != nil {
		t.Errorf("told as it goes: connected %v, canMonitor %v", m["connected"], m["canMonitor"])
	}
	m = h.browserOfSnapshot(h.cookie)["machines"].([]any)[0].(map[string]any)
	if m["connected"] != false || m["canMonitor"] != nil {
		t.Errorf("snapshot: connected %v, canMonitor %v", m["connected"], m["canMonitor"])
	}
}

// A working server whose registration is taken away sends no more samples: the screens hear it before it is removed.
func TestTheLoadOfAWorkingServerRevokedStops(t *testing.T) {
	h := startMonitor(t)
	a, other := h.browserOf(h.cookie), h.browserOf(h.cookie)
	d := h.daemon()
	watch(a, h.machine)
	heard(a)
	wantSets(d, true)
	h.hub.DeviceRevoked(h.machine)
	if m := a.next("machine.monitor", "machine.removed"); !reflect.DeepEqual(m, map[string]any{"type": "machine.monitor", "machine": h.machine}) {
		t.Fatalf("first: %v", m)
	}
	a.next("machine.removed")
	h.wantSamples(a)
	h.wantSamples(other)
}

// A sample of the connection replaced, taken after the new one is asked, is not passed on.
func TestALateSampleOfTheConnectionBeforeIsDropped(t *testing.T) {
	h := startMonitor(t)
	a := h.browserOf(h.cookie)
	watch(a, h.machine)
	heard(a)
	before := h.daemon()
	wantSets(before, true)

	waiting, release := h.hub.Stall()
	defer release()
	after, err := h.dial("/ws/daemon", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Its connection, hello and capabilities.
	after.send(h.hello())
	after.send(canMonitor(true))
	if !waiting(3) {
		t.Fatal("the new connection's messages did not come")
	}
	tell(before, 1)
	before.send(canMonitor(nil))
	if !waiting(5) {
		t.Fatal("the late messages did not come")
	}
	release()
	after.next("welcome")
	tell(after, 2)
	wantSets(after, true)
	h.wantSamples(a, 0, 2)
}

// What is not a sample, or is over 16 KB, is not passed on; one of 16 KB is, as it came.
func TestOnlyASampleOfAFitSizeIsPassedOn(t *testing.T) {
	h := startMonitor(t)
	a := h.browserOf(h.cookie)
	d := h.daemon()
	watch(a, h.machine)
	heard(a)
	wantSets(d, true)
	for _, wrong := range []any{nil, 1, "x", []any{}, map[string]any{}, map[string]any{"at": "1"}} {
		d.send(map[string]any{"type": "monitor", "sample": wrong})
	}
	d.send(map[string]any{"type": "monitor"})
	// of is a sample of that many bytes.
	of := func(size int) map[string]any {
		return map[string]any{"at": 1.0, "x": strings.Repeat("a", size-len(`{"at":1,"x":""}`))}
	}
	d.send(map[string]any{"type": "monitor", "sample": of(16<<10 + 1)})
	wantSets(d)
	h.wantSamples(a)
	d.send(map[string]any{"type": "monitor", "sample": of(16 << 10)})
	if m := a.next("machine.monitor"); !reflect.DeepEqual(m["sample"], of(16<<10)) {
		t.Fatalf("a sample of 16 KB: %d members", len(m))
	}
}
