// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// runLog has the relay log to a file of its own. wait waits for a line of the file with all of words, and gives it.
func runLog(t *testing.T) (wait func(words ...string) hublog.Line) {
	t.Helper()
	dir := t.TempDir()
	f := hublog.Open(hublog.Options{Dir: dir, Sweep: hublog.SweepOff})
	restore := hublog.Use(f, false)
	t.Cleanup(func() {
		restore()
		f.Close()
	})
	return func(words ...string) hublog.Line {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			page, err := hublog.NewReader(dir).Page(hublog.Query{Limit: 1000})
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range page.Lines {
				if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(l.Text, w) }) {
					return l
				}
			}
			if time.Now().After(end) {
				t.Fatalf("no line with %q: %+v", words, page.Lines)
			}
		}
	}
}

// Condition 8 of 4rtofl/Gasho.Hub#466: a gasho-daemon that connects, and its connection that ends, are each logged; so
// are a browser's and a Senju's.
func TestConnectionsAndTheirEndsAreLogged(t *testing.T) {
	wait := runLog(t)
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.40.0")
	wait("gasho-daemon", `"ubuntu"`, machine, "1.40.0", " connected")
	wait("browser", `"iPhone"`, " connected")
	daemon.c.Close(websocket.StatusNormalClosure, "")
	if l := wait("gasho-daemon", `"ubuntu"`, machine, "disconnected", "1000"); l.From != "relay" || l.Level != hublog.LevelInfo {
		t.Errorf("%+v", l)
	}
	browser.c.CloseNow()
	wait("browser", `"iPhone"`, "disconnected")

	id, token := h.pairSenju("desktop")
	senju := h.senjuSays(id, token)
	senju.next("welcome")
	wait("gasho-senju", `"desktop"`, id, " connected")
	senju.c.Close(websocket.StatusGoingAway, "")
	wait("gasho-senju", `"desktop"`, id, "disconnected", "1001")
}

// What the other end says as it connects and as it leaves may be anything, a conversation or a code too: it is not logged.
func TestWhatTheOtherEndSaysIsNotLogged(t *testing.T) {
	wait := runLog(t)
	h := start(t)
	machine, daemon, browser, _ := h.registered("abcd ef23 as it connects")
	const said = "abcd ef23, as she told me"
	daemon.c.Close(websocket.StatusCode(4321), said)
	browser.c.Close(websocket.StatusNormalClosure, said)
	for _, l := range []hublog.Line{
		wait("gasho-daemon", machine, " connected"),
		wait("gasho-daemon", machine, "disconnected", "4321"),
		wait("browser", `"iPhone"`, "disconnected", "1000"),
	} {
		if strings.Contains(l.Text, "ef23") || strings.Contains(l.Text, "told me") {
			t.Errorf("%+v", l)
		}
	}
}

// A connection refused is logged with why, without what it came with.
func TestConnectionsRefusedAreLogged(t *testing.T) {
	wait := runLog(t)
	h := start(t)
	const token = "not-the-token-of-it"
	page, err := h.dial("/ws/client", http.Header{"Cookie": {"gasho_device=0b5f7a52-1c1e-4f39-9a57-0e6a4c0a9d11." + token}})
	if err != nil || page.closed() != relay.CloseUnauthorized {
		t.Fatal(err)
	}
	lines := []hublog.Line{wait("browser", "127.0.0.1", "not registered")}
	for path, hello := range map[string]map[string]any{
		"/ws/daemon": {"type": "hello", "machineId": "0b5f7a52-1c1e-4f39-9a57-0e6a4c0a9d11", "token": token},
		"/ws/senju":  {"type": "hello", "deviceId": "0b5f7a52-1c1e-4f39-9a57-0e6a4c0a9d11", "token": token},
	} {
		p, err := h.dial(path, nil)
		if err != nil {
			t.Fatal(err)
		}
		p.send(hello)
		if code := p.closed(); code != relay.CloseInvalidCredentials {
			t.Fatalf("%s: %d", path, code)
		}
		lines = append(lines, wait("gasho-"+strings.TrimPrefix(path, "/ws/"), "127.0.0.1", "invalid credentials"))
	}
	for _, l := range lines {
		if l.Level != hublog.LevelWarn || strings.Contains(l.Text, token) {
			t.Errorf("%+v", l)
		}
	}
}
