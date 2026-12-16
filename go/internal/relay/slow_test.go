// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

// A screen that reads slower than it is sent to, or not at all (4rtofl/Gasho.Epic#912): it holds up no other relay,
// and one too far behind is cut, to catch up from its snapshot once it connects again.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

// manySessions is a working server's list of n sessions of about size bytes in all, as a gasho-daemon sends it while
// Claude works: round is the tokens of the first two, for each round to be a change of the tokens alone.
func manySessions(n, size, round int) map[string]any {
	pad := strings.Repeat("x", size/n)
	list := make([]any, 0, n)
	for i := range n {
		tokens := 1
		if i < 2 {
			tokens = round
		}
		list = append(list, map[string]any{"sessionId": fmt.Sprintf("s%02d", i), "cwd": "/x", "status": "idle", "name": pad,
			"tokens": map[string]any{"input": tokens}})
	}
	return map[string]any{"type": "sessions", "sessions": list}
}

// page is a page of a conversation of n entries of size bytes each, in answer to the transcript.get relayed.
func page(get map[string]any, n, size int) map[string]any {
	text := strings.Repeat("y", size)
	entries := make([]any, 0, n)
	for i := range n {
		entries = append(entries, map[string]any{"uuid": fmt.Sprintf("u%d", i), "role": "assistant",
			"blocks": []any{map[string]any{"type": "text", "text": text}}})
	}
	return map[string]any{"type": "transcript.page", "requestId": get["requestId"], "sessionId": "s00", "entries": entries,
		"start": 0, "total": n}
}

// lockedLog is gasho-hub's log, read while the relay writes it.
type lockedLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// While a screen that takes the whole machine reads nothing, gasho-daemon sends a list of 72 KB 20 times a second:
// the other screen is told each within 300 ms, and its pings, and another working server's appends, are relayed at
// once.
func TestAScreenThatReadsNothingHoldsUpNothingElse(t *testing.T) {
	h := start(t)
	machine, daemon, slow, cookie := h.registered("1.10.0")
	fast := h.browserOf(cookie)
	fast.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}})
	fast.send(map[string]any{"type": "ping"})
	fast.next("pong")
	daemon.send(manySessions(58, 72<<10, 1))
	fast.next("machine.sessions")
	_, _, other := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "mac"}, nil)
	second, err := h.dial("/ws/daemon", nil)
	if err != nil {
		t.Fatal(err)
	}
	second.send(map[string]any{"type": "hello", "machineId": other["deviceId"], "token": other["token"], "daemonVersion": "1.10.0"})
	second.next("welcome")

	// The slow screen asks for a page of 12 MB, and reads neither it nor anything after it.
	slow.send(map[string]any{"type": "transcript.get", "machine": machine, "sessionId": "s00", "limit": 50})
	daemon.send(page(daemon.next("transcript.get"), 12, 1<<20))
	// Taken (and waited for, up to writeWait) before what is measured.
	daemon.send(map[string]any{"type": "transcript.append", "sessionId": "s00", "entries": []any{}})
	fast.next("transcript.append")

	// The other screen's reader: when each list was told, and the appends and pongs.
	type told struct {
		seq int
		at  time.Time
	}
	lists := make(chan told, 1024)
	appended, ponged := make(chan struct{}, 16), make(chan struct{}, 16)
	go func() {
		for {
			_, data, err := fast.c.Read(context.Background())
			if err != nil {
				return
			}
			at := time.Now()
			var m struct {
				Type    string `json:"type"`
				Machine string `json:"machine"`
				Seq     int    `json:"seq"`
			}
			_ = json.Unmarshal(data, &m)
			switch m.Type {
			case "machine.sessions":
				if m.Machine == machine {
					lists <- told{m.Seq, at}
				}
			case "transcript.append":
				appended <- struct{}{}
			case "pong":
				ponged <- struct{}{}
			}
		}
	}()
	within := func(ch chan struct{}, what string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s did not come", what)
		}
	}

	// 8 seconds of lists, 20 a second: the first was seq 1.
	const rate, rounds = 20, 160
	messages := make([][]byte, rounds)
	for i := range messages {
		messages[i], _ = json.Marshal(manySessions(58, 72<<10, i+2))
	}
	sentAt := make([]time.Time, rounds)
	sent := make(chan error, 1)
	go func() {
		every := time.NewTicker(time.Second / rate)
		defer every.Stop()
		for i, msg := range messages {
			<-every.C
			sentAt[i] = time.Now()
			if err := daemon.c.Write(context.Background(), websocket.MessageText, msg); err != nil {
				sent <- err
				return
			}
		}
		sent <- nil
	}()
	var slowest time.Duration
	checks := 0
	for done := false; !done; {
		select {
		case err := <-sent:
			if err != nil {
				t.Fatal(err)
			}
			done = true
		default:
		}
		start := time.Now()
		second.send(map[string]any{"type": "transcript.append", "sessionId": "t1", "entries": []any{}})
		within(appended, "transcript.append")
		fast.send(map[string]any{"type": "ping"})
		within(ponged, "pong")
		slowest = max(slowest, time.Since(start))
		checks++
		time.Sleep(10 * time.Millisecond)
	}
	t.Logf("the slowest append and pong: %v (%d)", slowest, checks)
	if slowest > 300*time.Millisecond {
		t.Fatalf("the relay was held up %v", slowest)
	}

	// Every list was told, each within 300 ms.
	var latest, total time.Duration
	var last time.Time
	for i := range rounds {
		var got told
		select {
		case got = <-lists:
		case <-time.After(5 * time.Second):
			t.Fatalf("%d of %d lists told", i, rounds)
		}
		if got.seq != i+2 {
			t.Fatalf("list %d told as seq %d", i+2, got.seq)
		}
		late := got.at.Sub(sentAt[i])
		latest, total, last = max(latest, late), total+late, got.at
	}
	perSecond := float64(rounds) / last.Sub(sentAt[0]).Seconds()
	t.Logf("told %.1f a second, %v late at most, %v on average", perSecond, latest, total/rounds)
	if perSecond < 19 || latest > 300*time.Millisecond || total/rounds > 100*time.Millisecond {
		t.Fatalf("told %.1f a second, %v late at most, %v on average", perSecond, latest, total/rounds)
	}
}

// A screen with more than 32 MB left to write is cut, and said in the log; once it connects again its snapshot has
// the latest list. The other screen goes on.
func TestAScreenFarBehindIsCutAndCatchesUpFromItsSnapshot(t *testing.T) {
	log := &lockedLog{}
	t.Cleanup(hublog.WriteTo(log))
	h := start(t)
	machine, daemon, slow, cookie := h.registered("1.10.0")
	fast := h.browserOf(cookie)
	fast.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}})
	daemon.send(manySessions(58, 72<<10, 1))
	fast.next("machine.sessions")

	// The slow screen asks for 4 pages of 15 MB, and reads nothing.
	for range 4 {
		slow.send(map[string]any{"type": "transcript.get", "machine": machine, "sessionId": "s00", "limit": 50})
	}
	for range 4 {
		daemon.send(page(daemon.next("transcript.get"), 15, 1<<20))
	}
	// The lists told after them reach the other screen.
	for i := range 20 {
		daemon.send(manySessions(58, 72<<10, i+2))
	}
	for fast.next("machine.sessions")["seq"] != float64(21) {
	}

	// The slow screen's connection was cut (closed with no code: 1006), with a line of the log.
	if code := slow.closed(); code != -1 {
		t.Fatalf("closed with %d", code)
	}
	if l := log.String(); !strings.Contains(l, `cut the connection of browser "iPhone"`) {
		t.Fatalf("log: %s", l)
	}
	fast.send(map[string]any{"type": "ping"})
	fast.next("pong")

	// Connected again, it is told the latest list in its snapshot.
	again, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	m := again.next("snapshot")["machines"].([]any)[0].(map[string]any)
	if m["sessionsSeq"] != float64(21) || len(m["sessions"].([]any)) != 58 {
		t.Fatalf("snapshot: sessionsSeq %v", m["sessionsSeq"])
	}
}

// A page of 16 MB read slowly, while the lists told meanwhile wait behind it, does not cut the screen: it reads them
// all.
func TestAScreenReadingALargePageSlowlyIsNotCut(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.10.0")
	daemon.send(manySessions(58, 72<<10, 1))
	browser.next("machine")
	browser.send(map[string]any{"type": "transcript.get", "machine": machine, "sessionId": "s00", "limit": 50})
	daemon.send(page(daemon.next("transcript.get"), 16, 1_040_000))
	// 3 seconds of lists, 20 a second, before it reads.
	for i := range 60 {
		daemon.send(manySessions(58, 72<<10, i+2))
		time.Sleep(50 * time.Millisecond)
	}
	if p := browser.nextWithin(20*time.Second, "transcript.page"); len(p["entries"].([]any)) != 16 {
		t.Fatalf("page: %d entries", len(p["entries"].([]any)))
	}
	for browser.next("machine")["machine"].(map[string]any)["sessionsSeq"] != float64(61) {
	}
	browser.send(map[string]any{"type": "ping"})
	browser.next("pong")
}
