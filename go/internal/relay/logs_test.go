// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// The logs of gasho-daemon, gasho-senju and gasho-hub, read on a screen (docs/logs.md, 4rtofl/Gasho.Hub#467). The
// conditions are those of that issue.

func canReadLogs(said any) map[string]any {
	return map[string]any{"type": "capabilities", "canLaunch": true, "canReadLogs": said}
}

func senjuReadsLogs(said any) map[string]any {
	status := senjuStatus(false)
	status["canReadLogs"] = said
	return status
}

// logsHub is a hub with a working server and a Senju registered, neither of them connected, and a screen that is.
type logsHub struct {
	*monitorHub
	senju, senjuToken string
	screen            *peer
}

func startLogs(t *testing.T) *logsHub {
	t.Helper()
	// Never the log of the gasho-hub of who runs the tests.
	t.Setenv("GASHO_HUB_RUNLOG", filepath.Join(t.TempDir(), "log"))
	h := startMonitor(t)
	id, token := h.pairSenju("desktop")
	return &logsHub{h, id, token, h.browserOf(h.cookie)}
}

// readable is the working server's gasho-daemon connected, which said that it reads its log.
func (h *logsHub) readable() *peer {
	h.t.Helper()
	d := h.connect()
	d.send(canReadLogs(true))
	allTaken(d)
	return d
}

// readableSenju is the Senju's gasho-senju connected, which said that it reads its log.
func (h *logsHub) readableSenju() *peer {
	h.t.Helper()
	heard(h.screen)
	s := h.senjuSays(h.senju, h.senjuToken)
	s.next("welcome")
	s.send(senjuReadsLogs(true))
	toldSenju(h.t, h.screen, h.senju, func(s map[string]any) bool { return running(s) && s["canReadLogs"] == true })
	return s
}

// comeAndGone has the gasho-daemon and the gasho-senju connect once, and go: the hub knows both from then on.
func (h *logsHub) comeAndGone() {
	h.t.Helper()
	h.readable().c.CloseNow()
	for h.screen.next("machine")["machine"].(map[string]any)["connected"] != false {
	}
	h.readableSenju().c.CloseNow()
	toldSenju(h.t, h.screen, h.senju, func(s map[string]any) bool { return s["connected"] == false })
}

// allTaken is once all the gasho-daemon sent was taken; it was sent no log.get meanwhile.
func allTaken(daemon *peer) {
	daemon.t.Helper()
	daemon.send(map[string]any{"type": "worktree.name", "requestId": "taken"})
	if m := daemon.next("log.get", "worktree.name.result"); m["type"] == "log.get" {
		daemon.t.Fatalf("asked: %v", m)
	}
}

func (h *logsHub) ask(rid, target string, more map[string]any) map[string]any {
	m := map[string]any{"type": "log.get", "requestId": rid, "target": target, "limit": 100}
	switch target {
	case "daemon":
		m["machine"] = h.machine
	case "senju":
		m["device"] = h.senju
	}
	maps.Copy(m, more)
	return m
}

func logLine(at int, text string) map[string]any {
	return map[string]any{"at": float64(at), "level": "warn", "source": "hub_client", "text": text}
}

func logPage(rid any, lines ...any) map[string]any {
	if lines == nil {
		lines = []any{}
	}
	return map[string]any{"type": "log.page", "requestId": rid, "lines": lines}
}

func wantPage(screen *peer, want map[string]any) {
	screen.t.Helper()
	if got := screen.next("log.page"); !reflect.DeepEqual(got, want) {
		screen.t.Fatalf("log.page: %v\nwant %v", got, want)
	}
}

// wantNoLog is that the screen's next log.page refuses its request rid for reason, and says why to people.
func wantNoLog(screen *peer, rid, reason string) {
	screen.t.Helper()
	got := screen.next("log.page")
	why, _ := got["error"].(string)
	if want := logPage(rid); why == "" {
		screen.t.Fatalf("no error: %v", got)
	} else if want["reason"], want["error"] = reason, why; !reflect.DeepEqual(got, want) {
		screen.t.Fatalf("log.page: %v, want %v", got, want)
	}
}

// wantNoPage is that the screen was sent no log.page since it was last asked.
func wantNoPage(screen *peer) {
	screen.t.Helper()
	screen.notSent("log.page")
}

// Conditions 1 and 2: two screens that ask at once, by the same request id, each get what they asked for, and another
// gets nothing. What is asked is passed on with the parts of the query alone, under ids of the hub's own.
func TestAPageOfALogReachesTheScreenThatAskedAlone(t *testing.T) {
	for _, target := range []string{"daemon", "senju"} {
		t.Run(target, func(t *testing.T) {
			h := startLogs(t)
			asked := h.readableSenju
			if target == "daemon" {
				asked = h.readable
			}
			p := asked()
			a, b, other := h.screen, h.browserOf(h.cookie), h.browserOf(h.cookie)
			query := map[string]any{"cursor": "20270102-000:10", "since": 5.0, "until": 9.0, "level": "warn", "text": "Hub", "limit": 20.0}
			ask := h.ask("1", target, query)
			ask["junk"] = 1
			a.send(ask)
			first := p.next("log.get")
			b.send(h.ask("1", target, map[string]any{"limit": 9999}))
			second := p.next("log.get")
			ids := []any{first["requestId"], second["requestId"]}
			if ids[0] == ids[1] || ids[0] == "1" || ids[1] == "1" {
				t.Errorf("the ids passed on: %v", ids)
			}
			query["type"], query["requestId"] = "log.get", ids[0]
			if !reflect.DeepEqual(first, query) {
				t.Errorf("passed on: %v, want %v", first, query)
			}
			if want := map[string]any{"type": "log.get", "requestId": ids[1], "limit": 500.0}; !reflect.DeepEqual(second, want) {
				t.Errorf("passed on: %v, want %v", second, want)
			}

			// Answered the other way around.
			p.send(logPage(ids[1], logLine(2, "b")))
			wantPage(b, logPage("1", logLine(2, "b")))
			page := logPage(ids[0], logLine(4, "a\nb"), map[string]any{"at": 3.0, "level": "debug", "text": ""})
			page["cursor"], page["skipped"] = "20270101-003:7", 2.0
			p.send(page)
			page["requestId"] = "1"
			wantPage(a, page)
			// An answer is taken once.
			p.send(logPage(ids[0], logLine(5, "again")))
			a.send(h.ask("2", target, nil))
			last := p.next("log.get")["requestId"]
			refused := logPage(last)
			refused["error"], refused["reason"] = "切っています。", "off"
			p.send(refused)
			refused["requestId"] = "2"
			wantPage(a, refused)
			for _, screen := range []*peer{a, b, other} {
				wantNoPage(screen)
			}
		})
	}
}

// Conditions 1 and 2: only who was asked answers, on the connection it was asked on, and with a log.page.
func TestAnAnswerOfAnotherIsNotTaken(t *testing.T) {
	h := startLogs(t)
	d, s := h.readable(), h.readableSenju()
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "other"}, nil)
	other, err := h.dial("/ws/daemon", nil)
	if err != nil {
		t.Fatal(err)
	}
	other.send(map[string]any{"type": "hello", "machineId": m["deviceId"], "token": m["token"], "daemonVersion": "1.300.0"})
	other.next("welcome")
	other.send(canReadLogs(true))
	allTaken(other)

	a := h.screen
	a.send(h.ask("d", "daemon", nil))
	toDaemon := d.next("log.get")["requestId"]
	a.send(h.ask("s", "senju", nil))
	toSenju := s.next("log.get")["requestId"]

	for _, rid := range []any{toDaemon, toSenju} {
		other.send(logPage(rid, logLine(1, "false")))
	}
	allTaken(other)
	d.send(logPage(toSenju, logLine(1, "false")))
	// Of another kind, and of no request.
	d.send(map[string]any{"type": "file", "requestId": toDaemon, "file": map[string]any{"text": "false"}})
	d.send(map[string]any{"type": "transcript.page", "requestId": toDaemon, "entries": []any{}, "start": 0, "total": 0})
	d.send(logPage("d", logLine(1, "false")))
	d.send(logPage(nil, logLine(1, "false")))
	allTaken(d)
	s.send(logPage(toDaemon, logLine(1, "false")))
	s.send(logPage(toSenju, logLine(2, "true")))
	wantPage(a, logPage("s", logLine(2, "true")))
	d.send(logPage(toDaemon, logLine(3, "true")))
	wantPage(a, logPage("d", logLine(3, "true")))
	wantNoPage(a)

	// Nor does a log.page answer what else was asked.
	a.send(map[string]any{"type": "transcript.get", "machine": h.machine, "sessionId": "s1", "limit": 10})
	rid := d.next("transcript.get")["requestId"]
	d.send(logPage(rid, logLine(1, "false")))
	d.send(map[string]any{"type": "transcript.page", "requestId": rid, "sessionId": "s1", "entries": []any{}, "start": 0, "total": 0})
	if m := a.next("log.page", "transcript.page"); m["type"] != "transcript.page" || m["error"] != nil {
		t.Errorf("%v", m)
	}
}

// What a screen asked for is forgotten as it goes, and another that asked is answered.
func TestTheRequestOfAScreenGoneIsForgotten(t *testing.T) {
	h := startLogs(t)
	d := h.readable()
	gone := h.browserOf(h.cookie)
	gone.send(h.ask("1", "daemon", nil))
	first := d.next("log.get")["requestId"]
	h.pages(2)
	gone.c.CloseNow()
	h.pages(1)
	h.screen.send(h.ask("1", "daemon", nil))
	second := d.next("log.get")["requestId"]
	d.send(logPage(first, logLine(1, "of the one gone")))
	d.send(logPage(second, logLine(2, "x")))
	wantPage(h.screen, logPage("1", logLine(2, "x")))
	wantNoPage(h.screen)
}

// One that does not answer is given up after 15 seconds, by a timer, and its late answer is not taken.
func TestALogNotAnsweredInTimeIsGivenUp(t *testing.T) {
	h := startLogs(t)
	d, s := h.readable(), h.readableSenju()
	const wait = 300 * time.Millisecond
	if before := h.hub.LogsWait(wait); before != 15*time.Second {
		t.Errorf("waits for %v", before)
	}
	for target, p := range map[string]*peer{"daemon": d, "senju": s} {
		asked := time.Now()
		h.screen.send(h.ask(target, target, nil))
		rid := p.next("log.get")["requestId"]
		wantNoLog(h.screen, target, "timeout")
		if took := time.Since(asked); took < wait {
			t.Errorf("%s: given up after %v", target, took)
		}
		p.send(logPage(rid, logLine(1, "late")))
		// One that is answered is not given up as well.
		h.screen.send(h.ask("answered", target, nil))
		p.send(logPage(p.next("log.get")["requestId"], logLine(2, "x")))
		wantPage(h.screen, logPage("answered", logLine(2, "x")))
	}
	time.Sleep(wait + 200*time.Millisecond)
	allTaken(d)
	wantNoPage(h.screen)
}

func writeLog(t *testing.T, name string, lines ...string) {
	t.Helper()
	dir := os.Getenv("GASHO_HUB_RUNLOG")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Condition 3.
func TestTheLogOfGashoHubIsReadWithAQueryAndACursor(t *testing.T) {
	h := startLogs(t)
	a := h.screen
	// A folder that is not there yet is a log without lines.
	a.send(h.ask("0", "hub", nil))
	wantPage(a, logPage("0"))

	writeLog(t, "20270101-000.jsonl", `{"at":"2027-01-01T00:00:00.001Z","level":"info","from":"serve","text":"one"}`)
	writeLog(t, "20270102-000.jsonl",
		`{"at":"2027-01-02T00:00:00.000Z","level":"error","from":"panic","text":"two\nlines"}`,
		`{"at":"2027-01-02T00:00:01.000Z","level":"warn","from":"relay","text":"three, token=not-to-be-read"}`,
		`{"at":"2027-01-02T00:00:02.000Z","level":"info","from":"relay","text":"four"}`,
		`{"at":"20`)
	line := func(at int, level, source, text string) any {
		return map[string]any{"at": float64(at), "level": level, "source": source, "text": text}
	}
	const day = 1798848000000
	one, two := line(day-86400000+1, "info", "serve", "one"), line(day, "error", "panic", "two\nlines")
	three, four := line(day+1000, "warn", "relay", "three, token=…"), line(day+2000, "info", "relay", "four")
	for name, c := range map[string]struct {
		query map[string]any
		want  []any
	}{
		"all":   {nil, []any{four, three, two, one}},
		"level": {map[string]any{"level": "warn"}, []any{three, two}},
		"text":  {map[string]any{"text": "RELAY"}, []any{four, three}},
		"none":  {map[string]any{"text": "nowhere"}, []any{}},
		"times": {map[string]any{"since": day, "until": day + 1000}, []any{two}},
	} {
		a.send(h.ask(name, "hub", c.query))
		got := a.next("log.page")
		delete(got, "skipped")
		if want := logPage(name, c.want...); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}

	// From cursor to cursor, past the end of a file.
	var all []any
	more := map[string]any{"limit": 1}
	for range 10 {
		a.send(h.ask("page", "hub", more))
		got := a.next("log.page")
		all = append(all, got["lines"].([]any)...)
		if got["cursor"] == nil {
			break
		}
		more["cursor"] = got["cursor"]
		if strings.ContainsAny(got["cursor"].(string), `/\`) {
			t.Errorf("a cursor with a path: %v", got["cursor"])
		}
	}
	if want := []any{four, three, two, one}; !reflect.DeepEqual(all, want) {
		t.Errorf("page by page: %v, want %v", all, want)
	}

	t.Setenv("GASHO_HUB_RUNLOG", "off")
	a.send(h.ask("off", "hub", nil))
	wantNoLog(a, "off", "off")
	notAFolder := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notAFolder, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GASHO_HUB_RUNLOG", notAFolder)
	a.send(h.ask("file", "hub", nil))
	wantNoLog(a, "file", "unreadable")
}

// A page of gasho-hub's own log has 64 KiB of texts at most, and goes on from where it was cut.
func TestAPageOfGashoHubsLogIsOfAFitSize(t *testing.T) {
	h := startLogs(t)
	lines := make([]string, 100)
	for i := range lines {
		lines[i] = fmt.Sprintf(`{"at":"2027-01-02T00:00:00.000Z","level":"info","from":"x","text":"%d %s"}`, i, strings.Repeat("x", 1000))
	}
	writeLog(t, "20270102-000.jsonl", lines...)
	n, query := 0, map[string]any{"limit": 500}
	for pages := 0; ; pages++ {
		h.screen.send(h.ask("1", "hub", query))
		got := h.screen.next("log.page")
		size := 0
		for _, l := range got["lines"].([]any) {
			text := l.(map[string]any)["text"].(string)
			if !strings.HasPrefix(text, fmt.Sprint(99-n, " ")) {
				t.Fatalf("line %d: %.10s", n, text)
			}
			size += len(text)
			n++
		}
		if size > 64<<10 || pages > 5 {
			t.Fatalf("page %d of %d bytes", pages, size)
		}
		if got["cursor"] == nil {
			break
		}
		query["cursor"] = got["cursor"]
	}
	if n != 100 {
		t.Errorf("%d lines", n)
	}
}

// Of gasho-hub's own log one page is read at a time and 8 wait: what is asked beyond is refused, and the rest answered.
func TestTooManyRequestsForGashoHubsLogAreRefused(t *testing.T) {
	h := startLogs(t)
	waiting, release := h.hub.Stall()
	defer release()
	for i := range 12 {
		h.screen.send(h.ask(fmt.Sprint(i), "hub", nil))
	}
	if !waiting(12) {
		t.Fatal("the requests did not come")
	}
	release()
	for i := 9; i < 12; i++ {
		wantNoLog(h.screen, fmt.Sprint(i), "timeout")
	}
	for i := range 9 {
		wantPage(h.screen, logPage(fmt.Sprint(i)))
	}
	h.screen.send(h.ask("after", "hub", nil))
	wantPage(h.screen, logPage("after"))
}

// Condition 4: a browser that is not registered, and one whose registration was taken away, ask for nothing.
func TestALogIsReadByRegisteredScreensOnly(t *testing.T) {
	h := startLogs(t)
	d := h.readable()
	s := h.readableSenju()
	for name, cookie := range map[string]string{"none": "", "false": h.cookie + "x"} {
		p, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
		if err != nil {
			t.Fatal(err)
		}
		// It may be closed before it asks.
		for _, target := range []string{"daemon", "senju", "hub"} {
			b, _ := json.Marshal(h.ask("1", target, nil))
			_ = p.c.Write(t.Context(), websocket.MessageText, b)
		}
		if code := p.closed(); code != 4401 {
			t.Errorf("%s: closed with %d", name, code)
		}
	}
	allTaken(d)
	// Nor does a gasho-daemon or a gasho-senju.
	d.send(h.ask("1", "hub", nil))
	d.send(h.ask("1", "senju", nil))
	allTaken(d)
	s.send(h.ask("1", "daemon", nil))
	// What it was asked comes first, had it been asked for more.
	h.screen.send(h.ask("1", "senju", map[string]any{"text": "of the screen"}))
	if m := s.next("log.get", "log.page"); m["text"] != "of the screen" {
		t.Errorf("sent: %v", m)
	}
	allTaken(d)
	id, _, _ := auth.ParseDeviceCookie(h.cookie)
	h.hub.DeviceRevoked(id)
	if code := h.screen.closed(); code != 4401 {
		t.Errorf("revoked: closed with %d", code)
	}
}

// Condition 5: one that did not say that it reads its log, or said so on a connection before, is asked nothing.
func TestAnOlderOneIsNotAskedForItsLog(t *testing.T) {
	h := startLogs(t)
	a := h.screen
	machine := func() map[string]any {
		t.Helper()
		heard(a)
		a.send(map[string]any{"type": "machine.get", "machine": h.machine})
		return a.next("machine")["machine"].(map[string]any)
	}
	old := h.connect()
	for _, said := range []any{nil, false, "yes", 1} {
		old.send(canReadLogs(said))
		allTaken(old)
		if m := machine(); m["canReadLogs"] != nil {
			t.Errorf("said %v: %v", said, m["canReadLogs"])
		}
		a.send(h.ask("1", "daemon", nil))
		wantNoLog(a, "1", "unsupported")
		allTaken(old)
	}
	h.readable()
	if m := machine(); m["canReadLogs"] != true {
		t.Errorf("canReadLogs: %v", m["canReadLogs"])
	}
	// The version before is put back.
	back := h.connect()
	if m := machine(); m["canReadLogs"] != nil {
		t.Errorf("as it connects again: %v", m["canReadLogs"])
	}
	a.send(h.ask("2", "daemon", nil))
	wantNoLog(a, "2", "unsupported")
	allTaken(back)

	h.readableSenju()
	older := h.senjuSays(h.senju, h.senjuToken)
	older.next("welcome")
	for _, said := range []any{nil, false, "yes"} {
		status := senjuReadsLogs(said)
		status["needsHuman"] = fmt.Sprint(said)
		older.send(status)
		toldSenju(t, a, h.senju, func(s map[string]any) bool {
			return s["needsHuman"] == fmt.Sprint(said) && s["canReadLogs"] == nil
		})
		a.send(h.ask("3", "senju", nil))
		wantNoLog(a, "3", "unsupported")
	}
	// It was asked nothing until it says that it can.
	older.send(senjuReadsLogs(true))
	toldSenju(t, a, h.senju, func(s map[string]any) bool { return s["canReadLogs"] == true })
	a.send(h.ask("4", "senju", map[string]any{"text": "first"}))
	if m := older.next("log.get"); m["text"] != "first" {
		t.Errorf("asked before: %v", m)
	}
}

// Condition 6: what is not connected, or goes before it answers, is said to be offline; what is not registered is no
// one to ask.
func TestTheLogOfOneNotConnectedIsRefused(t *testing.T) {
	h := startLogs(t)
	a := h.screen
	h.comeAndGone()
	for _, target := range []string{"daemon", "senju"} {
		a.send(h.ask(target, target, nil))
		wantNoLog(a, target, "offline")
	}
	for name, ask := range map[string]map[string]any{
		"machine": h.ask("machine", "daemon", map[string]any{"machine": "nowhere"}),
		// Each of the other kind.
		"senju as a machine": h.ask("senju as a machine", "daemon", map[string]any{"machine": h.senju}),
		"machine as a senju": h.ask("machine as a senju", "senju", map[string]any{"device": h.machine}),
		"no machine":         h.ask("no machine", "daemon", map[string]any{"machine": nil}),
		"no target":          h.ask("no target", "gpui", nil),
	} {
		a.send(ask)
		wantNoLog(a, name, "invalid")
	}

	t.Run("gone", func(t *testing.T) {
		d, s := h.readable(), h.readableSenju()
		a.send(h.ask("d", "daemon", nil))
		d.next("log.get")
		a.send(h.ask("s", "senju", nil))
		s.next("log.get")
		d.c.CloseNow()
		wantNoLog(a, "d", "offline")
		s.c.CloseNow()
		wantNoLog(a, "s", "offline")
		a.send(h.ask("d2", "daemon", nil))
		wantNoLog(a, "d2", "offline")
		a.send(h.ask("s2", "senju", nil))
		wantNoLog(a, "s2", "offline")
		if m := h.browserOfSnapshot(h.cookie)["machines"].([]any)[0].(map[string]any); m["canReadLogs"] != nil {
			t.Errorf("offline, and canReadLogs: %v", m["canReadLogs"])
		}
	})

	// What the connection before was asked is over as it is replaced, and its late answer is not taken.
	t.Run("replaced", func(t *testing.T) {
		before, senjuBefore := h.readable(), h.readableSenju()
		a.send(h.ask("d", "daemon", nil))
		rid := before.next("log.get")["requestId"]
		a.send(h.ask("s", "senju", nil))
		senjuRid := senjuBefore.next("log.get")["requestId"]
		waiting, release := h.hub.Stall()
		defer release()
		after, err := h.dial("/ws/daemon", nil)
		if err != nil {
			t.Fatal(err)
		}
		after.send(h.hello())
		after.send(canReadLogs(true))
		if !waiting(3) {
			t.Fatal("the new connection's messages did not come")
		}
		senjuAfter := h.senjuSays(h.senju, h.senjuToken)
		senjuAfter.send(senjuReadsLogs(true))
		if !waiting(6) {
			t.Fatal("the new gasho-senju's messages did not come")
		}
		before.send(logPage(rid, logLine(1, "late")))
		senjuBefore.send(logPage(senjuRid, logLine(1, "late")))
		if !waiting(8) {
			t.Fatal("the late answers did not come")
		}
		release()
		wantNoLog(a, "d", "offline")
		wantNoLog(a, "s", "offline")
		after.next("welcome")
		// Nor is the id of before one of the new connection's.
		after.send(logPage(rid, logLine(1, "late")))
		allTaken(after)
		a.send(h.ask("d", "daemon", nil))
		after.send(logPage(after.next("log.get")["requestId"], logLine(2, "x")))
		wantPage(a, logPage("d", logLine(2, "x")))
		a.send(h.ask("s", "senju", nil))
		senjuAfter.send(logPage(senjuAfter.next("log.get")["requestId"], logLine(2, "x")))
		wantPage(a, logPage("s", logLine(2, "x")))
	})

	t.Run("revoked", func(t *testing.T) {
		d, s := h.readable(), h.readableSenju()
		a.send(h.ask("d", "daemon", nil))
		d.next("log.get")
		a.send(h.ask("s", "senju", nil))
		s.next("log.get")
		h.hub.DeviceRevoked(h.machine)
		wantNoLog(a, "d", "offline")
		h.hub.DeviceRevoked(h.senju)
		wantNoLog(a, "s", "offline")
		a.send(h.ask("d2", "daemon", nil))
		wantNoLog(a, "d2", "invalid")
		a.send(h.ask("s2", "senju", nil))
		wantNoLog(a, "s2", "invalid")
	})
}

// A query that is none is refused, whoever is asked, and passed on to no one. One without a request id has no answer.
func TestAQueryThatIsNoneIsRefused(t *testing.T) {
	h := startLogs(t)
	d := h.readable()
	for what, query := range map[string]map[string]any{
		"limit":  {"limit": "many"},
		"cursor": {"cursor": 5}, "long cursor": {"cursor": strings.Repeat("9", 500)},
		"since": {"since": "today"}, "until": {"until": 1.5},
		"level": {"level": "loud"}, "text": {"text": strings.Repeat("あ", 201)}, "no text": {"text": []any{}},
	} {
		for _, target := range []string{"daemon", "hub"} {
			h.screen.send(h.ask(what, target, query))
			wantNoLog(h.screen, what, "invalid")
		}
	}
	h.screen.send(h.ask("path", "hub", map[string]any{"cursor": "../hub.db:0"}))
	wantNoLog(h.screen, "path", "invalid")
	for _, rid := range []any{nil, "", 5, strings.Repeat("x", 101)} {
		h.screen.send(h.ask("", "daemon", map[string]any{"requestId": rid}))
	}
	wantNoPage(h.screen)
	allTaken(d)
	// As long as it may be; a limit is taken as the nearest.
	h.screen.send(h.ask("1", "daemon", map[string]any{"text": strings.Repeat("😀", 200), "limit": -5}))
	if m := d.next("log.get"); m["text"] != strings.Repeat("😀", 200) || m["limit"] != 1.0 {
		t.Errorf("passed on: %v", m)
	}
}

// A page that is none, or of more lines than asked for, or too large, is not passed on: the screen is told so at once.
func TestAPageThatIsNoneIsNotPassedOn(t *testing.T) {
	h := startLogs(t)
	d, s := h.readable(), h.readableSenju()
	with := func(key string, value any) map[string]any {
		m := logPage(nil, logLine(1, "x"))
		m[key] = value
		return m
	}
	line := func(key string, value any) map[string]any {
		l := logLine(1, "x")
		l[key] = value
		return logPage(nil, l)
	}
	for what, page := range map[string]map[string]any{
		"more lines than asked": logPage(nil, logLine(3, "a"), logLine(2, "b"), logLine(1, "c")),
		"too large":             logPage(nil, logLine(1, strings.Repeat("x", 1<<20))),
		"no lines":              with("lines", nil),
		"lines that are none":   with("lines", "x"),
		"a line that is none":   with("lines", []any{"x"}),
		"no time":               line("at", nil),
		"no level":              line("level", "loud"),
		"no text":               line("text", 5),
		"no source":             line("source", 5),
		"no cursor":             with("cursor", 5),
		"a long cursor":         with("cursor", strings.Repeat("9", 500)),
		"no skipped":            with("skipped", -1),
	} {
		for target, p := range map[string]*peer{"daemon": d, "senju": s} {
			h.screen.send(h.ask(what, target, map[string]any{"limit": 2}))
			page["requestId"] = p.next("log.get")["requestId"]
			p.send(page)
			wantNoLog(h.screen, what, "unreadable")
		}
	}
	// One line may be long by itself, and what is not known of a page is left out.
	h.screen.send(h.ask("1", "daemon", nil))
	long := logLine(1, strings.Repeat("x", 200<<10))
	page := logPage(d.next("log.get")["requestId"], maps.Collect(maps.All(long)))
	page["junk"], page["lines"].([]any)[0].(map[string]any)["junk"] = 1, 1
	d.send(page)
	wantPage(h.screen, logPage("1", long))
	// A refusal has no lines; one for a reason that is not known is a refusal all the same.
	h.screen.send(h.ask("2", "daemon", nil))
	page = logPage(d.next("log.get")["requestId"], logLine(1, "x"))
	page["error"], page["reason"], page["cursor"] = "なにか", "later", "20270102-000:1"
	d.send(page)
	want := logPage("2")
	want["error"], want["reason"] = "なにか", "unreadable"
	wantPage(h.screen, want)
}

// A gasho-daemon drops a message with a field it does not know: that a Senju reads its log is told to the screens alone.
func TestAGashoDaemonIsNotToldWhichSenjuReadsItsLog(t *testing.T) {
	h := startLogs(t)
	d := h.connect()
	h.daemonKnowsSenju(d)
	h.readableSenju()
	s := toldSenju(t, d, h.senju, running)
	if said, has := s["canReadLogs"]; has {
		t.Errorf("told: %v", said)
	}
	snapshot := h.browserOfSnapshot(h.cookie)
	if s := senjuOf(t, map[string]any{"devices": snapshot["senju"]}, h.senju); s["canReadLogs"] != true {
		t.Errorf("the snapshot's Senju: %v", s)
	}
	if server := snapshot["server"].(map[string]any); server["canReadLogs"] != true {
		t.Errorf("the snapshot's server: %v", server)
	}
}

// That a log was asked for, answered or refused is not logged: each page would add to what is read.
func TestNothingIsLoggedOfReadingALog(t *testing.T) {
	h := startLogs(t)
	h.comeAndGone()
	d := h.readable()
	a := h.screen
	heard(a)
	var said bytes.Buffer
	restore := hublog.WriteTo(&said)
	a.send(h.ask("1", "daemon", nil))
	d.send(logPage(d.next("log.get")["requestId"], logLine(1, "x")))
	wantPage(a, logPage("1", logLine(1, "x")))
	a.send(h.ask("2", "daemon", nil))
	d.send(map[string]any{"type": "log.page", "requestId": d.next("log.get")["requestId"]})
	wantNoLog(a, "2", "unreadable")
	d.send(logPage("unasked"))
	allTaken(d)
	a.send(h.ask("3", "hub", nil))
	wantPage(a, logPage("3"))
	a.send(h.ask("4", "senju", nil))
	wantNoLog(a, "4", "offline")
	a.send(h.ask("5", "daemon", map[string]any{"limit": nil}))
	wantNoLog(a, "5", "invalid")
	t.Setenv("GASHO_HUB_RUNLOG", "off")
	a.send(h.ask("6", "hub", nil))
	wantNoLog(a, "6", "off")
	restore()
	if said.Len() > 0 {
		t.Errorf("logged: %s", &said)
	}
}

// What is hidden is not found either: each part of it that is found, or not, would tell of the next character. So the
// text and the source are looked through as they are sent.
func TestWhatIsHiddenOfALogIsNotFound(t *testing.T) {
	h := startLogs(t)
	a := h.screen
	// As a version wrote it that did not know them for secrets.
	const key, word = "ghp_abcdefghijklmnopqrstuvwxyz0123456789", "hunter2hunter2"
	writeLog(t, "20270102-000.jsonl",
		`{"at":"2027-01-02T00:00:00.000Z","level":"info","from":"relay `+key+`","text":"one"}`,
		`{"at":"2027-01-02T00:00:01.000Z","level":"info","from":"relay","text":"two token=`+word+` and `+key+`"}`)
	source, text := hublog.Redact("relay "+key), hublog.Redact("two token="+word+" and "+key)
	if strings.Contains(source+text, "abc") || strings.Contains(text, "hunter") {
		t.Fatalf("not hidden: %q %q", source, text)
	}
	const day = 1798848000000
	one := map[string]any{"at": float64(day), "level": "info", "source": source, "text": "one"}
	two := map[string]any{"at": float64(day + 1000), "level": "info", "source": "relay", "text": text}
	for sought, want := range map[string][]any{
		"": {two, one}, "TWO TOKEN=": {two}, "relay": {two, one}, "…": {two, one},
		key: nil, key[:5]: nil, key[:12]: nil, key[10:]: nil, strings.ToUpper(key): nil, "relay " + key[:5]: nil,
		word: nil, word[:3]: nil, word[7:]: nil, "token=" + word[:1]: nil,
	} {
		a.send(h.ask("1", "hub", map[string]any{"text": sought}))
		if got := a.next("log.page"); !reflect.DeepEqual(got, logPage("1", want...)) {
			t.Errorf("%q: %v, want %v", sought, got, want)
		}
	}
}

// A panic while a page is read ends that request alone: gasho-hub goes on, and the next are read.
func TestAPanicOfReadingALogEndsThatRequestAlone(t *testing.T) {
	h := startLogs(t)
	writeLog(t, "20270102-000.jsonl", `{"at":"2027-01-02T00:00:00.000Z","level":"info","from":"x","text":"one"}`)
	// With a log that was never opened, what hides secrets panics.
	restore := hublog.Use(&hublog.File{}, true)
	defer func() { restore() }()
	// More than wait at once: none of them keeps its place.
	for i := range 20 {
		h.screen.send(h.ask(fmt.Sprint(i), "hub", nil))
		wantNoLog(h.screen, fmt.Sprint(i), "unreadable")
	}
	restore()
	restore = func() {}
	h.screen.send(h.ask("after", "hub", nil))
	if got := h.screen.next("log.page"); len(got["lines"].([]any)) != 1 || got["error"] != nil {
		t.Errorf("after: %v", got)
	}
}

// A page has 500 lines at most, however many are asked for.
func TestAPageOfGashoHubsLogHas500LinesAtMost(t *testing.T) {
	h := startLogs(t)
	lines := make([]string, 501)
	for i := range lines {
		lines[i] = fmt.Sprintf(`{"at":"2027-01-02T00:00:00.000Z","level":"info","from":"x","text":"%d"}`, i)
	}
	writeLog(t, "20270102-000.jsonl", lines...)
	h.screen.send(h.ask("1", "hub", map[string]any{"limit": 100000}))
	got := h.screen.next("log.page")
	if n := len(got["lines"].([]any)); n != 500 || got["cursor"] == nil {
		t.Fatalf("%d lines, cursor %v", n, got["cursor"])
	}
	h.screen.send(h.ask("2", "hub", map[string]any{"cursor": got["cursor"]}))
	if got = h.screen.next("log.page"); len(got["lines"].([]any)) != 1 || got["cursor"] != nil {
		t.Errorf("the rest: %v", got)
	}
}

// A page looks through 8 MiB at most, and says where to go on from though it found nothing.
func TestAPageOfGashoHubsLogLooksThrough8MiBAtMost(t *testing.T) {
	h := startLogs(t)
	line := func(text string) string {
		return `{"at":"2027-01-02T00:00:00.000Z","level":"info","from":"x","text":"` + text + `"}`
	}
	// 1 KiB each, with its line end.
	full := line(strings.Repeat("some words ", 100))
	full = line(strings.Repeat("some words ", 100)[:1023-(len(full)-1100)])
	lines := append([]string{line("needle")}, slices.Repeat([]string{full}, 8<<10)...)
	writeLog(t, "20270102-000.jsonl", lines...)
	h.screen.send(h.ask("1", "hub", map[string]any{"text": "needle"}))
	got := h.screen.next("log.page")
	if len(got["lines"].([]any)) != 0 || got["error"] != nil || got["cursor"] != fmt.Sprintf("20270102-000:%d", len(lines[0])+1) {
		t.Fatalf("the first: %v", got)
	}
	h.screen.send(h.ask("2", "hub", map[string]any{"text": "needle", "cursor": got["cursor"]}))
	if got = h.screen.next("log.page"); len(got["lines"].([]any)) != 1 || got["cursor"] != nil {
		t.Errorf("the next: %v", got)
	}
}

// A connection is of one registration: one that says hello as another is closed, as what is asked of the first would go to
// the other and be answered by it. What was asked of it is over, and the other's own connection goes on.
func TestAConnectionIsOfOneRegistration(t *testing.T) {
	h := startLogs(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "other"}, nil)
	otherMachine, machineToken := m["deviceId"].(string), m["token"].(string)
	otherSenju, senjuToken := h.pairSenju("other")
	a := h.screen
	for target, c := range map[string]struct {
		key, other string
		connect    func() *peer
		// connectOther is the other, connected by itself.
		connectOther func() *peer
		hello, again map[string]any
		says         map[string]any
	}{
		"daemon": {"machine", otherMachine, h.readable,
			func() *peer {
				p := h.hubT.connect(otherMachine, machineToken)
				p.send(canReadLogs(true))
				allTaken(p)
				return p
			},
			map[string]any{"type": "hello", "machineId": otherMachine, "token": machineToken, "daemonVersion": "1.300.0"},
			map[string]any{"type": "hello", "machineId": h.machine, "token": h.token, "daemonVersion": "1.300.0"}, canReadLogs(true)},
		"senju": {"device", otherSenju, h.readableSenju,
			func() *peer {
				heard(a)
				p := h.senjuSays(otherSenju, senjuToken)
				p.next("welcome")
				p.send(senjuReadsLogs(true))
				toldSenju(t, a, otherSenju, func(s map[string]any) bool { return running(s) && s["canReadLogs"] == true })
				return p
			},
			map[string]any{"type": "hello", "deviceId": otherSenju, "token": senjuToken, "senjuVersion": "0.1.0", "platform": "x11"},
			map[string]any{"type": "hello", "deviceId": h.senju, "token": h.senjuToken, "senjuVersion": "0.1.0", "platform": "x11"}, senjuReadsLogs(true)},
	} {
		t.Run(target, func(t *testing.T) {
			other, p := c.connectOther(), c.connect()
			a.send(h.ask("before", target, nil))
			rid := p.next("log.get")["requestId"]
			p.send(c.hello)
			p.send(logPage(rid, logLine(1, "of the other")))
			if code := p.closed(); code != relay.CloseInvalidCredentials {
				t.Fatalf("closed with %d", code)
			}
			wantNoLog(a, "before", "offline")
			a.send(h.ask("after", target, nil))
			wantNoLog(a, "after", "offline")
			a.send(h.ask("other", target, map[string]any{c.key: c.other}))
			other.send(logPage(other.next("log.get")["requestId"], logLine(2, "x")))
			wantPage(a, logPage("other", logLine(2, "x")))

			// As itself it may say hello again.
			p = c.connect()
			p.send(c.again)
			p.next("welcome")
			heard(a)
			p.send(c.says)
			if target == "daemon" {
				allTaken(p)
			} else {
				toldSenju(t, a, h.senju, func(s map[string]any) bool { return s["canReadLogs"] == true })
			}
			a.send(h.ask("again", target, nil))
			p.send(logPage(p.next("log.get")["requestId"], logLine(3, "y")))
			wantPage(a, logPage("again", logLine(3, "y")))
		})
	}
}

// A page has 64 KiB of texts and sources at most, in bytes as gasho-log counts them, but for one line by itself.
func TestAPageOfMoreThanItMayHoldIsNotPassedOn(t *testing.T) {
	h := startLogs(t)
	d, s := h.readable(), h.readableSenju()
	line := func(source, text int) map[string]any {
		return map[string]any{"at": 1.0, "level": "info", "source": strings.Repeat("s", source), "text": strings.Repeat("x", text)}
	}
	wide := map[string]any{"at": 1.0, "level": "info", "text": strings.Repeat("あ", 10<<10)}
	const most = 64 << 10
	for what, c := range map[string]struct {
		lines []any
		ok    bool
	}{
		"just as much":              {[]any{line(10, most/2), line(20, most/2-30)}, true},
		"a byte more":               {[]any{line(10, most/2), line(20, most/2-29)}, false},
		"a byte more, of sources":   {[]any{line(most/2, 0), line(most/2+1, 0)}, false},
		"as much, of sources":       {[]any{line(most/2, 0), line(most/2, 0)}, true},
		"in bytes, as much":         {[]any{wide, wide, line(0, most-60<<10)}, true},
		"in bytes, a byte more":     {[]any{wide, wide, line(0, most-60<<10+1)}, false},
		"one line":                  {[]any{line(1, most)}, true},
		"one line, and one of none": {[]any{line(1, most), line(0, 0)}, false},
	} {
		for target, p := range map[string]*peer{"daemon": d, "senju": s} {
			h.screen.send(h.ask(what, target, nil))
			p.send(logPage(p.next("log.get")["requestId"], c.lines...))
			if c.ok {
				wantPage(h.screen, logPage(what, c.lines...))
			} else {
				wantNoLog(h.screen, what, "unreadable")
			}
		}
	}
}

// A connection that was closed for saying hello as another is over at once, though it is not gone yet: what it sent before
// it knew is not taken, and does not take the place of the first's new connection; nor is it asked for anything.
func TestAConnectionOfAnotherRegistrationIsOverAtOnce(t *testing.T) {
	h := startLogs(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "other"}, nil)
	otherSenju, senjuToken := h.pairSenju("other")
	a := h.screen
	daemonHello := func(id, token any) map[string]any {
		return map[string]any{"type": "hello", "machineId": id, "token": token, "daemonVersion": "1.300.0"}
	}
	senjuHello := func(id, token any) map[string]any {
		return map[string]any{"type": "hello", "deviceId": id, "token": token, "senjuVersion": "0.1.0", "platform": "x11"}
	}
	for target, c := range map[string]struct {
		path              string
		connect           func() *peer
		asItself, asOther map[string]any
		says              map[string]any
	}{
		"daemon": {"/ws/daemon", h.readable, daemonHello(h.machine, h.token), daemonHello(m["deviceId"], m["token"]), canReadLogs(true)},
		"senju":  {"/ws/senju", h.readableSenju, senjuHello(h.senju, h.senjuToken), senjuHello(otherSenju, senjuToken), senjuReadsLogs(true)},
	} {
		dial := func(t *testing.T) *peer {
			p, err := h.dial(c.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			return p
		}
		// inTurn has the relay take what is sent in this order, all at once.
		inTurn := func(t *testing.T, sends ...func()) {
			waiting, release := h.hub.Stall()
			defer release()
			for i, send := range sends {
				send()
				if !waiting(i + 1) {
					t.Fatalf("%d did not come", i)
				}
			}
		}
		t.Run(target+", its new connection", func(t *testing.T) {
			old, next := c.connect(), dial(t)
			inTurn(t,
				func() { old.send(c.asOther) },
				func() { next.send(c.asItself) },
				func() { next.send(c.says) },
				func() { old.send(c.asItself) },
				func() { old.send(c.says) },
				func() { a.send(h.ask("1", target, nil)) })
			next.next("welcome")
			next.send(logPage(next.next("log.get")["requestId"], logLine(1, "x")))
			wantPage(a, logPage("1", logLine(1, "x")))
			if code := old.closed(); code != relay.CloseInvalidCredentials {
				t.Errorf("closed with %d", code)
			}
			// Nor is the new one over as the old one goes.
			a.send(h.ask("2", target, nil))
			next.send(logPage(next.next("log.get")["requestId"], logLine(2, "y")))
			wantPage(a, logPage("2", logLine(2, "y")))
		})
		t.Run(target+", until it is gone", func(t *testing.T) {
			// It reads nothing, so that it is not gone for a while. What it was asked would wait for that, or its time.
			old := c.connect()
			before := h.hub.LogsWait(200 * time.Millisecond)
			defer h.hub.LogsWait(before)
			inTurn(t,
				func() { old.send(c.asOther) },
				func() { a.send(h.ask("1", target, nil)) },
				func() { old.send(c.asItself) },
				func() { old.send(c.says) },
				func() { a.send(h.ask("2", target, nil)) })
			wantNoLog(a, "1", "offline")
			wantNoLog(a, "2", "offline")
			if code := old.closed(); code != relay.CloseInvalidCredentials {
				t.Errorf("closed with %d", code)
			}
		})
	}
}
