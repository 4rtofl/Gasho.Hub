// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	laravel "go.laravel.com"
	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
	"github.com/4rtofl/Gasho.Hub/go/internal/serve"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
	"github.com/4rtofl/Gasho.Hub/go/internal/ws"
)

type hubT struct {
	t   *testing.T
	url string
	ctx context.Context
	hub *relay.Hub
	app *laravel.App
	src relay.Sources
	// dbFile is the file of hub.db.
	dbFile string
	// handler answers the requests of the relay running (serve), and stop stops it.
	handler http.Handler
	stop    func()
}

func start(t *testing.T) *hubT {
	t.Helper()
	return startWith(t, relay.Sources{})
}

// startWith is start with what the relay hands on from other features.
func startWith(t *testing.T, src relay.Sources) *hubT {
	t.Helper()
	dir := t.TempDir()
	dbFile := filepath.Join(dir, "hub.db")
	a, err := app.New(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	if _, err := app.Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	h := &hubT{t: t, ctx: a.Context(context.Background()), app: a, src: src, dbFile: dbFile}
	h.serve(src)
	return h
}

// serve starts the relay on hub.db with src, as gasho-hub starts it. It is stopped as the test ends, before hub.db is
// closed and its folder removed, as gasho-hub stops it (serve.stop): its connections end, and what they leave the relay
// to write to hub.db is written. A write left over would race the folder's removal (4rtofl/Gasho.Hub#269).
func (h *hubT) serve(src relay.Sources) {
	h.t.Helper()
	hub, err := relay.New(h.ctx, src)
	if err != nil {
		h.t.Fatal(err)
	}
	relayCtx, endConnections := context.WithCancel(context.Background())
	r := &ws.Relay{Serve: hub.Serve, Context: relayCtx}
	h.handler = serve.Handler(h.app, r, serve.PluginFiles(h.ctx, src.Plugins))
	s := httptest.NewServer(h.handler)
	var once sync.Once
	stop := func() {
		once.Do(func() {
			deadline, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			hub.Stop()
			endConnections()
			if err := r.Wait(deadline); err != nil {
				h.t.Errorf("the relay's connections did not end: %v", err)
			}
			if err := hub.Wait(deadline); err != nil {
				h.t.Errorf("the relay did not take what its connections left: %v", err)
			}
			// The requests (hijacked connections aside) have ended.
			s.Close()
		})
	}
	h.t.Cleanup(stop)
	h.url, h.hub, h.stop = s.URL, hub, stop
}

// restart is the relay started again on the same hub.db, as when gasho-hub restarts: the one before stops, its
// connections ended, and what they left written.
func (h *hubT) restart() {
	h.t.Helper()
	h.stop()
	h.serve(relay.Sources{})
}

func (h *hubT) code() string {
	h.t.Helper()
	p, err := store.CreatePairingCode(h.ctx, "", "cli", time.Now().UnixMilli())
	if err != nil {
		h.t.Fatal(err)
	}
	return p.Code
}

func (h *hubT) post(path string, body any, headers map[string]string) (int, http.Header, map[string]any) {
	h.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", h.url+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(data, &out)
	return res.StatusCode, res.Header, out
}

type peer struct {
	t *testing.T
	c *websocket.Conn
}

func (h *hubT) dial(path string, headers http.Header) (*peer, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.url, "http")+path, &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		return nil, err
	}
	c.SetReadLimit(64 << 20)
	h.t.Cleanup(func() { c.CloseNow() })
	return &peer{h.t, c}, nil
}

func (p *peer) send(m any) {
	p.t.Helper()
	b, _ := json.Marshal(m)
	if err := p.c.Write(context.Background(), websocket.MessageText, b); err != nil {
		p.t.Fatal(err)
	}
}

// next is the next message of one of the types ("": of any type).
func (p *peer) next(types ...string) map[string]any {
	p.t.Helper()
	return p.nextWithin(5*time.Second, types...)
}

// nextWithin is next, waiting for it up to d.
func (p *peer) nextWithin(d time.Duration, types ...string) map[string]any {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	for {
		_, data, err := p.c.Read(ctx)
		if err != nil {
			p.t.Fatalf("waiting for %s: %v", strings.Join(types, " or "), err)
		}
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			p.t.Fatal(err)
		}
		if typ, _ := m["type"].(string); slices.Contains(types, "") || slices.Contains(types, typ) {
			return m
		}
	}
}

// notSent pings and reads up to the pong: what was sent to the peer before it (all that was taken before the ping)
// holds no message of the type.
func (p *peer) notSent(typ string) {
	p.t.Helper()
	p.send(map[string]any{"type": "ping"})
	for {
		m := p.next("")
		if m["type"] == typ {
			p.t.Fatalf("sent: %v", m)
		}
		if m["type"] == "pong" {
			return
		}
	}
}

// closed is the close code the peer got.
func (p *peer) closed() websocket.StatusCode {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		if _, _, err := p.c.Read(ctx); err != nil {
			return websocket.CloseStatus(err)
		}
	}
}

// Wait, as the Gasho server stops, stops the relay and ends it once what is left is taken; it gives up as its context
// ends while an event is still being taken. Called before Stop, or again, it does the same (4rtofl/Gasho.Hub#269).
func TestWaitEndsTheRelayOnceWhatIsLeftIsTakenOrGivesUpAsItsContextEnds(t *testing.T) {
	var holding atomic.Bool
	held, hold := make(chan struct{}, 1), make(chan struct{})
	h := startWith(t, relay.Sources{Latest: func() (any, bool) {
		if holding.Load() {
			select {
			case held <- struct{}{}:
			default:
			}
			<-hold
		}
		return nil, false
	}})
	// Let go before the relay is stopped as the test ends, should it end first.
	release := sync.OnceFunc(func() { close(hold) })
	t.Cleanup(release)
	machine, _, browser, cookie := h.registered("1.40.0")
	// All the browser was sent so far is read.
	browser.send(map[string]any{"type": "ping"})
	browser.next("pong")
	// The snapshot of a page that connects is held, and the event loop with it.
	holding.Store(true)
	page, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	<-held
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := h.hub.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("while held: %v", err)
	}
	release()
	for i := range 2 {
		if err := h.hub.Wait(context.Background()); err != nil {
			t.Fatalf("wait %d: %v", i, err)
		}
	}
	// What asks the event loop is answered at once: it has ended.
	if got := h.hub.Media(machine, "s1", "/tmp/a.png", 0, 0); got.Status != 503 || got.Error != relay.ErrStopped.Error() {
		t.Fatalf("media: %+v", got)
	}
	if _, err := h.hub.Idle(context.Background()); !errors.Is(err, relay.ErrStopped) {
		t.Fatalf("idle: %v", err)
	}
	// Stopped: the snapshot is not sent, nor anything after it is taken.
	browser.send(map[string]any{"type": "ping"})
	for _, p := range []*peer{page, browser} {
		read, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		_, data, err := p.c.Read(read)
		cancel()
		if err == nil {
			t.Fatalf("sent after Wait: %s", data)
		}
	}
}

func TestPairingRegistersAMachineWithItsTokenAndABrowserWithACookie(t *testing.T) {
	h := start(t)
	status, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "  ubuntu   box "}, nil)
	if status != 201 || m["name"] != "ubuntu box" || m["token"] == nil || m["deviceId"] == nil {
		t.Fatalf("machine: %d %v", status, m)
	}
	// Sloppy input of the code is taken: lower case, spaced.
	code := strings.ToLower(strings.Replace(h.code(), "-", " ", 1))
	// Secure behind an HTTPS proxy.
	status, headers, b := h.post("/api/pair", map[string]any{"code": code, "kind": "browser", "name": "iPhone"}, map[string]string{"X-Forwarded-Proto": "https"})
	cookie := headers.Get("Set-Cookie")
	if status != 201 || b["token"] != nil || !regexp.MustCompile(`^gasho_device=[0-9a-f-]{36}\.[A-Za-z0-9_-]{43}; Path=/; HttpOnly; SameSite=Strict; Max-Age=34560000; Secure$`).MatchString(cookie) {
		t.Fatalf("browser: %d %v %q", status, b, cookie)
	}
	used := h.code()
	h.post("/api/pair", map[string]any{"code": used, "kind": "browser", "name": "a"}, nil)
	for _, c := range []struct {
		body    any
		headers map[string]string
		status  int
		error   string
	}{
		{map[string]any{"code": used, "kind": "browser", "name": "b"}, nil, 400, "the code is wrong, used or expired"},
		{map[string]any{"code": h.code(), "kind": "robot", "name": "b"}, nil, 400, "kind must be browser, machine or senju"},
		{map[string]any{"code": h.code(), "kind": "browser", "name": "   "}, nil, 400, "name must be 1-60 characters"},
		{map[string]any{"code": h.code(), "kind": "browser", "name": strings.Repeat("x", 61)}, nil, 400, "name must be 1-60 characters"},
		{nil, nil, 500, "internal error"},
		{map[string]any{}, map[string]string{"Origin": "http://evil.example"}, 403, "cross-origin request"},
		{map[string]any{}, map[string]string{"Content-Type": "text/plain"}, 415, "send application/json"},
	} {
		if status, _, m := h.post("/api/pair", c.body, c.headers); status != c.status || m["error"] != c.error {
			t.Errorf("%v %v: %d %v", c.body, c.headers, status, m)
		}
	}
}

func TestTheRelay(t *testing.T) {
	h := start(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	cookie := strings.Split(headers.Get("Set-Cookie"), ";")[0]
	machine := m["deviceId"].(string)

	// Not registered: a browser without its cookie, a daemon with a wrong token or without hello.
	if p, err := h.dial("/ws/client", nil); err != nil || p.closed() != relay.CloseUnauthorized {
		t.Fatalf("no cookie: %v", err)
	}
	if p, _ := h.dial("/ws/daemon", nil); true {
		p.send(map[string]any{"type": "hello", "machineId": machine, "token": "wrong"})
		if code := p.closed(); code != relay.CloseInvalidCredentials {
			t.Fatalf("wrong token: %v", code)
		}
	}
	if p, _ := h.dial("/ws/daemon", nil); true {
		p.send(map[string]any{"type": "sessions", "sessions": []any{}})
		if code := p.closed(); code != relay.CloseInvalidCredentials {
			t.Fatalf("no hello: %v", code)
		}
	}

	browser, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	// A working server registered after the relay started is known once it says hello, as in the Rust gasho-hub.
	snapshot := browser.next("snapshot")
	if machines := snapshot["machines"].([]any); len(machines) != 0 {
		t.Fatalf("snapshot: %v", snapshot)
	}
	// Offline: answered at once.
	browser.send(map[string]any{"type": "transcript.get", "machine": machine, "sessionId": "s1", "limit": 50})
	if page := browser.next("transcript.page"); page["error"] != "working server がオフラインです。" {
		t.Fatalf("offline: %v", page)
	}

	daemon, _ := h.dial("/ws/daemon", nil)
	daemon.send(map[string]any{"type": "hello", "machineId": machine, "token": m["token"], "daemonVersion": "0.41.0"})
	daemon.next("welcome")
	if got := browser.next("machine")["machine"].(map[string]any); got["connected"] != true || got["daemonVersion"] != "0.41.0" {
		t.Fatalf("machine: %v", got)
	}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{map[string]any{"sessionId": "s1", "cwd": "/x", "status": "idle"}}})
	if got := browser.next("machine")["machine"].(map[string]any); len(got["sessions"].([]any)) != 1 {
		t.Fatalf("sessions: %v", got)
	}

	// A hook reaches the browser with its machine.
	daemon.send(map[string]any{"type": "hook", "event": map[string]any{"sessionId": "s1", "event": "PreToolUse", "at": 1765000000000, "toolName": "Bash"}})
	event := browser.next("event")["event"].(map[string]any)
	if event["machine"] != machine || event["toolName"] != "Bash" {
		t.Fatalf("event: %v", event)
	}

	// transcript.get to the working server, and its page back, 15 MB included.
	big := strings.Repeat("a", 15<<20)
	browser.send(map[string]any{"type": "transcript.get", "machine": machine, "sessionId": "s1", "limit": 9999, "before": 10})
	get := daemon.next("transcript.get")
	if get["limit"] != float64(500) || get["before"] != float64(10) || get["sessionId"] != "s1" || get["requestId"] == nil {
		t.Fatalf("transcript.get: %v", get)
	}
	entry := map[string]any{"uuid": "u1", "role": "assistant", "blocks": []any{map[string]any{"type": "text", "text": big}}}
	daemon.send(map[string]any{"type": "transcript.page", "requestId": get["requestId"], "sessionId": "s1", "entries": []any{entry}, "start": 0, "total": 1})
	// With -race, encoding and decoding 15 MB of JSON (by the working server, gasho-hub and the browser) is some 30 times
	// slower, more than the 5 seconds next waits on a slow runner.
	page := browser.nextWithin(20*time.Second, "transcript.page")
	if page["machine"] != machine || page["requestId"] != nil || page["entries"].([]any)[0].(map[string]any)["blocks"].([]any)[0].(map[string]any)["text"] != big {
		t.Fatalf("transcript.page: %d entries", len(page["entries"].([]any)))
	}
	browser.send(map[string]any{"type": "transcript.get", "machine": machine, "sessionId": "s1", "limit": 1.5})
	if page := browser.next("transcript.page"); page["error"] != "読む範囲の指定が正しくありません。" {
		t.Fatalf("a limit that is not an integer: %v", page)
	}

	// A request under way when the working server goes is answered.
	browser.send(map[string]any{"type": "transcript.get", "machine": machine, "sessionId": "s1", "limit": 5})
	daemon.next("transcript.get")
	daemon.c.Close(websocket.StatusNormalClosure, "")
	if got := browser.next("machine")["machine"].(map[string]any); got["connected"] != false {
		t.Fatalf("disconnected: %v", got)
	}
	if page := browser.next("transcript.page"); page["error"] != "working server との接続が切れました。" {
		t.Fatalf("gone: %v", page)
	}
}

// The hooks of tools are not kept in hub.db (4rtofl/Gasho.Epic#44). While gasho-hub runs, a browser that connects is
// given them among the other events, by their time; once it restarts they are gone, and the other hooks and the
// operations are still there.
func TestHooksOfToolsAreGivenWhileTheRelayRunsButNotKept(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.registered("0.41.0")
	const at = 1765000000000
	hook := func(event string, at int64) {
		t.Helper()
		daemon.send(map[string]any{"type": "hook", "event": map[string]any{"sessionId": "s1", "event": event, "at": at}})
		if got := browser.next("event")["event"].(map[string]any); got["event"] != event || got["machine"] != machine {
			t.Fatalf("event: %v", got)
		}
	}
	hook("UserPromptSubmit", at)
	hook("PreToolUse", at+1)
	// An operation, as a relayed command records it.
	if err := store.AddEvent(h.ctx, map[string]any{"machine": machine, "sessionId": "s1", "event": "Gasho:session.input", "at": at + 2}); err != nil {
		t.Fatal(err)
	}
	hook("PostToolUse", at+3)
	// Told after the Stop, though it happened before it.
	hook("Stop", at+5)
	hook("PostToolUseFailure", at+4)

	names := func(events any) []string {
		t.Helper()
		var out []string
		for _, e := range events.([]any) {
			out = append(out, e.(map[string]any)["event"].(string))
		}
		return out
	}
	snapshot := func() map[string]any {
		t.Helper()
		p, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
		if err != nil {
			t.Fatal(err)
		}
		return p.next("snapshot")
	}
	kept, err := db.Select[string](h.ctx, "SELECT event FROM events ORDER BY at")
	if want := []string{"UserPromptSubmit", "Gasho:session.input", "Stop"}; err != nil || !slices.Equal(kept, want) {
		t.Fatalf("kept in hub.db: %v %v", kept, err)
	}
	if got, want := names(snapshot()["events"]), []string{"UserPromptSubmit", "PreToolUse", "Gasho:session.input", "PostToolUse", "PostToolUseFailure", "Stop"}; !slices.Equal(got, want) {
		t.Fatalf("snapshot.events: %v", got)
	}

	h.restart()
	again := snapshot()
	if got, want := names(again["events"]), []string{"UserPromptSubmit", "Gasho:session.input", "Stop"}; !slices.Equal(got, want) {
		t.Fatalf("snapshot.events after a restart: %v", got)
	}
	if got := names(again["operations"]); !slices.Equal(got, []string{"Gasho:session.input"}) {
		t.Fatalf("snapshot.operations after a restart: %v", got)
	}
}

// A screen that asks for the latest operations only (?operations=latest) is sent 20 of them, and the times of the
// instructions of 48 hours (sentAt): counted as the screen counts them (sentTrend of Gasho.Web), they are what it
// counted among the operations of 48 hours, which a screen that does not ask is still sent (4rtofl/Gasho.Epic#45).
func TestAScreenThatAsksForTheLatestOperationsCountsTheInstructionsFromTheirTimes(t *testing.T) {
	h := start(t)
	machine, _, _, cookie := h.registered("0.41.0")
	const hour = 3_600_000
	base := time.Now().UnixMilli()
	add := func(event string, at int64) {
		t.Helper()
		if err := store.AddEvent(h.ctx, map[string]any{"machine": machine, "sessionId": "s1", "event": event, "at": at}); err != nil {
			t.Fatal(err)
		}
	}
	var inputs []int64
	// One too old to count, one of the 24 hours before, then six of the last 24 hours.
	for _, ago := range []int64{50 * hour, 30 * hour, 23*hour + 30*60_000, 21 * hour, 15 * hour, 9 * hour, 3 * hour, hour} {
		add("Gasho:session.input", base-ago)
		if ago < 48*hour {
			inputs = append(inputs, base-ago)
		}
	}
	for i := range int64(30) {
		add("Gasho:session.rename", base-50*60_000+i*60_000)
	}
	add("Stop", base-10*60_000)

	snapshot := func(path string) map[string]any {
		t.Helper()
		p, err := h.dial(path, http.Header{"Cookie": {cookie}})
		if err != nil {
			t.Fatal(err)
		}
		return p.next("snapshot")
	}
	whole, latest := snapshot("/ws/client"), snapshot("/ws/client?operations=latest")

	all := whole["operations"].([]any)
	if _, has := whole["sentAt"]; has || len(all) != 37 {
		t.Fatalf("a screen that does not ask: %d operations, sentAt %v", len(all), whole["sentAt"])
	}
	if got := latest["operations"].([]any); !reflect.DeepEqual(got, all[len(all)-20:]) {
		t.Fatalf("the latest operations: %v", got)
	}
	var sentAt []int64
	for _, at := range latest["sentAt"].([]any) {
		sentAt = append(sentAt, int64(at.(float64)))
	}
	if !slices.Equal(sentAt, inputs) {
		t.Fatalf("sentAt: %v, want %v", sentAt, inputs)
	}

	var counted []int64
	for _, e := range all {
		if e := e.(map[string]any); e["event"] == "Gasho:session.input" {
			counted = append(counted, int64(e["at"].(float64)))
		}
	}
	// At the snapshot, and as the screen's clock goes on (the steps move with it).
	for _, now := range []int64{base, base + 90*60_000, base + 5*hour} {
		trend, previous := sentTrend(counted, now)
		if gotTrend, gotPrevious := sentTrend(sentAt, now); gotTrend != trend || gotPrevious != previous {
			t.Errorf("at +%dms: %v %d, counted among the operations %v %d", now-base, gotTrend, gotPrevious, trend, previous)
		}
	}
	if trend, previous := sentTrend(sentAt, base); trend != [12]int{1, 1, 0, 0, 1, 0, 0, 1, 0, 0, 1, 1} || previous != 1 {
		t.Errorf("counted: %v %d", trend, previous)
	}
}

// sentTrend is sentTrend of Gasho.Web's home screen: the instructions of the last 24 hours in twelve 2-hour steps,
// and those of the 24 hours before.
func sentTrend(sent []int64, now int64) (trend [12]int, previous int) {
	const hour = 3_600_000
	start := now - 24*hour
	for _, at := range sent {
		switch {
		case at >= start && at < now:
			trend[(at-start)/(2*hour)]++
		case at >= now-48*hour && at < start:
			previous++
		}
	}
	return trend, previous
}

// registered is a working server said hello and a browser connected, both registered.
func (h *hubT) registered(version string) (machine string, daemon, browser *peer, cookie string) {
	h.t.Helper()
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	cookie = strings.Split(headers.Get("Set-Cookie"), ";")[0]
	machine = m["deviceId"].(string)
	browser, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		h.t.Fatal(err)
	}
	snapshot := browser.next("snapshot")
	if snapshot["heartbeat"] != true || snapshot["server"].(map[string]any)["defaultAgent"] != "claude" {
		h.t.Fatalf("snapshot: %v", snapshot)
	}
	daemon, _ = h.dial("/ws/daemon", nil)
	daemon.send(map[string]any{"type": "hello", "machineId": machine, "token": m["token"], "daemonVersion": version})
	daemon.next("welcome")
	daemon.next("plugins")
	browser.next("machine")
	return machine, daemon, browser, cookie
}

func TestCommandsAreCheckedRelayedRecordedAndAnswered(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("0.41.0")
	session := map[string]any{"sessionId": "s1", "cwd": "/home/rg/repos/Bobert", "title": "整理", "status": "idle", "managed": true}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{session}})
	browser.next("machine")

	// Wrong: answered at once, not relayed.
	browser.send(map[string]any{"type": "session.input", "requestId": "a", "machine": machine, "sessionId": "s1", "text": "  "})
	if r := browser.next("command.result"); r["requestId"] != "a" || r["result"].(map[string]any)["error"] != "入力が空です。" {
		t.Fatalf("empty input: %v", r)
	}
	browser.send(map[string]any{"type": "session.input", "requestId": "b", "machine": "nowhere", "sessionId": "s1", "text": "x"})
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != "この working server はオフラインです。" {
		t.Fatalf("offline: %v", r)
	}

	// Relayed with a request id of the relay's, recorded in the operations log, and its result goes back.
	browser.send(map[string]any{"type": "session.input", "requestId": "c", "machine": machine, "sessionId": "s1", "text": "直して", "model": "opus"})
	event := browser.next("event")["event"].(map[string]any)
	if event["event"] != "Gasho:session.input" || !strings.HasPrefix(event["summary"].(string), "直して [model: opus] (by ") {
		t.Fatalf("audit: %v", event)
	}
	input := daemon.next("session.input")
	if input["requestId"] == "c" || input["machine"] != nil || input["text"] != "直して" {
		t.Fatalf("relayed: %v", input)
	}
	daemon.send(map[string]any{"type": "command.result", "requestId": input["requestId"], "result": map[string]any{"ok": true}})
	if r := browser.next("command.result"); r["requestId"] != "c" || r["machine"] != machine || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("result: %v", r)
	}

	// The default effort is kept, told to every browser and gasho-daemon, and given to launches.
	browser.send(map[string]any{"type": "defaultEffort.set", "requestId": "d", "effort": "high"})
	if s := browser.next("server")["server"].(map[string]any); s["defaultEffort"] != "high" {
		t.Fatalf("server: %v", s)
	}
	if d := daemon.next("launch.defaults"); d["effort"] != "high" {
		t.Fatalf("launch.defaults: %v", d)
	}
	if r := browser.next("server.result"); r["requestId"] != "d" || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("server.result: %v", r)
	}
	browser.send(map[string]any{"type": "session.launch", "requestId": "e", "machine": machine, "cwd": "/home/rg"})
	launch := daemon.next("session.launch")
	if launch["effort"] != "high" {
		t.Fatalf("launch: %v", launch)
	}
	daemon.send(map[string]any{"type": "command.result", "requestId": launch["requestId"], "result": map[string]any{"ok": true}})
	browser.next("command.result")

	// While the Gasho server updates itself, commands wait; listings go on.
	h.hub.Hold(relay.Updating)
	browser.send(map[string]any{"type": "session.interrupt", "requestId": "f", "machine": machine, "sessionId": "s1"})
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != relay.Updating {
		t.Fatalf("held: %v", r)
	}
	h.hub.Hold("")

	// A hook is kept, and a Stop of a session Gasho started is a notification, which can be read.
	daemon.send(map[string]any{"type": "hook", "event": map[string]any{"sessionId": "s1", "event": "Stop", "at": 1000, "summary": "終わりました"}})
	browser.next("event")
	n := browser.next("notification")["notification"].(map[string]any)
	if n["title"] != "整理 の応答が終わりました" || n["body"] != "終わりました" || n["read"] != false {
		t.Fatalf("notification: %v", n)
	}
	browser.send(map[string]any{"type": "notification.read", "ids": []any{n["id"]}})
	browser.next("notification.read")
	if read, err := db.SelectOne[int64](h.ctx, "SELECT read FROM notifications WHERE id = ?", n["id"]); err != nil || read != 1 {
		t.Fatalf("read: %d %v", read, err)
	}

	// A command under way when the working server's registration is revoked fails; the machine goes.
	browser.send(map[string]any{"type": "session.interrupt", "requestId": "g", "machine": machine, "sessionId": "s1"})
	daemon.next("session.interrupt")
	h.hub.DeviceRevoked(machine)
	if r := browser.next("command.result"); r["requestId"] != "g" || r["result"].(map[string]any)["error"] != "working server の登録が外されました。" {
		t.Fatalf("revoked: %v", r)
	}
	if m := browser.next("machine.removed"); m["id"] != machine {
		t.Fatalf("removed: %v", m)
	}
	if code := daemon.closed(); code != relay.CloseInvalidCredentials {
		t.Fatalf("daemon closed: %v", code)
	}
}

// A question whose hook ran out (or never reached gasho-daemon) is one Claude Code asks in the terminal: gasho-daemon
// marks it unanswerable, the browsers are told so, and an answer to it from Gasho is refused, not relayed to go
// nowhere. A question without the mark is answered as before (4rtofl/Gasho.Hub#102, docs/questions.md).
func TestAQuestionThatCanNoLongerBeAnsweredFromGashoIsToldAndItsAnswersAreRefused(t *testing.T) {
	h := start(t)
	machine, daemon, old, cookie := h.registered("1.27.2")
	browser, _ := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	browser.next("snapshot")
	browser.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}})
	browser.send(map[string]any{"type": "ping"})
	browser.next("pong")
	question := func(unanswerable any) map[string]any {
		q := map[string]any{
			"id": "p1", "toolName": "AskUserQuestion", "input": "{}", "at": 1000, "summary": "どちら？",
			"questions": []any{map[string]any{"question": "どちら？", "options": []any{map[string]any{"label": "赤"}, map[string]any{"label": "青"}}}},
		}
		if unanswerable != nil {
			q["unanswerable"] = unanswerable
		}
		return q
	}
	asking := func(q map[string]any) {
		t.Helper()
		daemon.send(map[string]any{"type": "sessions", "sessions": []any{map[string]any{
			"sessionId": "s1", "cwd": "/x", "status": "waiting", "managed": true, "terminal": "Bobert-s1", "permissionRequests": []any{q},
		}}})
	}
	told := func(m map[string]any) any {
		return m["sessions"].([]any)[0].(map[string]any)["permissionRequests"].([]any)[0].(map[string]any)["unanswerable"]
	}
	answer := func(id string, decision string) {
		browser.send(map[string]any{"type": "permission.answer", "requestId": id, "machine": machine, "sessionId": "s1",
			"permissionId": "p1", "decision": decision, "answers": []any{map[string]any{"picked": []any{0}}}})
	}

	// Without the mark (an older gasho-daemon), an answer goes to gasho-daemon as before.
	asking(question(nil))
	if u := told(old.next("machine")["machine"].(map[string]any)); u != nil {
		t.Fatalf("machine: %v", u)
	}
	browser.next("machine.sessions")
	answer("a", "allow")
	browser.next("event")
	relayed := daemon.next("permission.answer")
	daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": map[string]any{"ok": true}})
	if r := browser.next("command.result"); r["requestId"] != "a" || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("answered: %v", r)
	}

	// Marked: told as it is, to the browsers that take the whole machine and to those that take what changed.
	asking(question("expired"))
	if u := told(old.next("machine")["machine"].(map[string]any)); u != "expired" {
		t.Fatalf("machine: %v", u)
	}
	changed := browser.next("machine.sessions")
	if u := told(changed); u != "expired" {
		t.Fatalf("machine.sessions: %v", u)
	}
	// With the name of the session's terminal, for the screen to say how to answer there.
	if s := changed["sessions"].([]any)[0].(map[string]any); s["terminal"] != "Bobert-s1" {
		t.Fatalf("terminal: %v", s)
	}
	// Any answer, a deny too, is refused and not relayed or recorded.
	for i, decision := range []string{"allow", "always", "deny"} {
		id := "b" + strconv.Itoa(i)
		answer(id, decision)
		r := browser.next("command.result", "event")
		if r["type"] != "command.result" || r["requestId"] != id || r["result"].(map[string]any)["error"] != "この質問は Gasho から答えられなくなりました。ターミナルで答えてください。" {
			t.Fatalf("%s: %v", decision, r)
		}
	}

	// A reason this gasho-hub does not know refuses it too; an empty one does not.
	asking(question("later"))
	browser.next("machine.sessions")
	answer("c", "allow")
	if r := browser.next("command.result"); r["result"].(map[string]any)["ok"] != false {
		t.Fatalf("later: %v", r)
	}
	asking(question(""))
	browser.next("machine.sessions")
	browser.send(map[string]any{"type": "permission.answer", "requestId": "d", "machine": machine, "sessionId": "s1",
		"permissionId": "p1", "decision": "deny", "message": "やめて"})
	browser.next("event")
	// The first answer gasho-daemon gets since the one answered before: none of those refused reached it.
	if relayed := daemon.next("permission.answer"); relayed["message"] != "やめて" {
		t.Fatalf("relayed: %v", relayed)
	}
}

// The kinds of notification the screens show on their home are the Gasho server's: all until they are changed, told
// to every browser when one changes them, and kept over a restart (4rtofl/Gasho.Epic#165).
func TestTheKindsOfNotificationOnTheHomeAreToldToEveryBrowserAndKept(t *testing.T) {
	h := start(t)
	_, _, pc, cookie := h.registered("0.41.0")
	connect := func() *peer {
		t.Helper()
		p, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	kinds := func(m map[string]any) []any {
		t.Helper()
		list, _ := m["server"].(map[string]any)["homeNotificationKinds"].([]any)
		return list
	}
	result := func(p *peer, requestID string) map[string]any {
		t.Helper()
		r := p.next("server.result")
		if r["requestId"] != requestID {
			t.Fatalf("server.result: %v", r)
		}
		return r["result"].(map[string]any)
	}
	phone := connect()
	if got := kinds(phone.next("snapshot")); !slices.Equal(got, []any{"done", "permission", "idle", "error"}) {
		t.Fatalf("never changed: %v", got)
	}

	pc.send(map[string]any{"type": "homeNotificationKinds.set", "requestId": "a", "kinds": []any{"error", "permission", "error"}})
	for _, p := range []*peer{pc, phone} {
		if got := kinds(p.next("server")); !slices.Equal(got, []any{"permission", "error"}) {
			t.Fatalf("told: %v", got)
		}
	}
	if r := result(pc, "a"); r["ok"] != true {
		t.Fatalf("set: %v", r)
	}

	// A list with something else in it, or no list, changes nothing.
	pc.send(map[string]any{"type": "homeNotificationKinds.set", "requestId": "b", "kinds": []any{"done", "plugin"}})
	pc.send(map[string]any{"type": "homeNotificationKinds.set", "requestId": "c", "kinds": "done"})
	for _, id := range []string{"b", "c"} {
		if r := result(pc, id); r["error"] != "通知の種類の指定が正しくありません。" {
			t.Fatalf("wrong %s: %v", id, r)
		}
	}

	h.restart()
	if got := kinds(connect().next("snapshot")); !slices.Equal(got, []any{"permission", "error"}) {
		t.Fatalf("after a restart: %v", got)
	}

	// None is kept as none, not taken for never changed.
	again := connect()
	again.next("snapshot")
	again.send(map[string]any{"type": "homeNotificationKinds.set", "requestId": "d", "kinds": []any{}})
	if got := kinds(again.next("server")); got == nil || len(got) != 0 {
		t.Fatalf("none: %v", got)
	}
	if got := kinds(connect().next("snapshot")); got == nil || len(got) != 0 {
		t.Fatalf("none, connecting: %v", got)
	}
}

// The home's button that reads all its notifications at once (4rtofl/Gasho.Epic#342) sends their ids in one
// notification.read: every browser is told, they are kept read, and the ones it left out (of kinds the home does not
// show) stay unread.
func TestNotificationsReadTogetherAreToldToEveryBrowserAndTheOthersStayUnread(t *testing.T) {
	h := start(t)
	_, daemon, pc, cookie := h.registered("1.24.0")
	sessions := []any{}
	for _, id := range []string{"s1", "s2", "s3"} {
		sessions = append(sessions, map[string]any{"sessionId": id, "cwd": "/x/" + id, "title": id, "status": "idle", "managed": true})
	}
	daemon.send(map[string]any{"type": "sessions", "sessions": sessions})
	pc.next("machine")
	phone, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	phone.next("snapshot")

	ids := map[string]any{}
	for _, hook := range []struct{ session, event string }{{"s1", "Stop"}, {"s2", "Stop"}, {"s3", "StopFailure"}} {
		daemon.send(map[string]any{"type": "hook", "event": map[string]any{"sessionId": hook.session, "event": hook.event, "at": 1000, "summary": "x"}})
		ids[hook.session] = pc.next("notification")["notification"].(map[string]any)["id"]
		phone.next("notification")
	}

	read := []any{ids["s1"], ids["s2"]}
	pc.send(map[string]any{"type": "notification.read", "ids": read})
	for _, p := range []*peer{pc, phone} {
		if m := p.next("notification.read"); !reflect.DeepEqual(m["ids"], read) {
			t.Fatalf("told: %v", m)
		}
	}
	later, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	unread := map[any]bool{}
	for _, n := range later.next("snapshot")["notifications"].([]any) {
		unread[n.(map[string]any)["id"]] = n.(map[string]any)["read"] == false
	}
	if unread[ids["s1"]] || unread[ids["s2"]] || !unread[ids["s3"]] || len(unread) != 3 {
		t.Fatalf("kept: %v", unread)
	}
}

func TestAChatIsLaunchedOnlyByAGashoDaemonThatKnowsItsProfileAndIsMarkedForTheBrowsers(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.registered("1.24.0")
	differ, _ := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	differ.next("snapshot")
	differ.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}})
	differ.send(map[string]any{"type": "ping"})
	differ.next("pong")
	result := func(requestID string) map[string]any {
		t.Helper()
		r := browser.next("command.result")
		if r["requestId"] != requestID {
			t.Fatalf("command.result: %v", r)
		}
		return r["result"].(map[string]any)
	}
	answer := func(launch map[string]any, requestID string) {
		t.Helper()
		daemon.send(map[string]any{"type": "command.result", "requestId": launch["requestId"], "result": map[string]any{"ok": true}})
		if r := result(requestID); r["ok"] != true {
			t.Fatalf("result: %v", r)
		}
	}
	browser.send(map[string]any{"type": "defaultEffort.set", "requestId": "d", "effort": "high"})
	browser.next("server")
	differ.next("server")
	daemon.next("launch.defaults")
	browser.next("server.result")
	chat := map[string]any{"type": "session.launch", "requestId": "a", "machine": machine, "cwd": "/home/rg/.gasho/chats/c1", "profile": "chat"}

	// A gasho-daemon that does not tell its profiles would start an ordinary session: the chat is not relayed.
	browser.send(chat)
	if r := result("a"); r["error"] != "この working server の gasho-daemon は古いため、チャットを起動できません。gasho-daemon を更新してください。" {
		t.Fatalf("old gasho-daemon: %v", r)
	}

	// The profiles it tells reach the browsers, those this Gasho server does not know too, each once.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "profiles": []any{"chat", "later", 3, "", "chat"}})
	m := browser.next("machine")["machine"].(map[string]any)
	if got, _ := json.Marshal(m["profiles"]); string(got) != `["chat","later"]` {
		t.Fatalf("profiles: %s", got)
	}
	differ.next("machine")

	// A profile that is not one is refused before anything else.
	chat["requestId"], chat["profile"] = "b", "later"
	browser.send(chat)
	if r := result("b"); r["error"] != "起動の設定の指定が正しくありません。" {
		t.Fatalf("unknown profile: %v", r)
	}

	// A chat goes to gasho-daemon with its profile and, as every launch does, the default effort; the audit log names it.
	chat["requestId"], chat["profile"] = "c", "chat"
	browser.send(chat)
	if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "/home/rg/.gasho/chats/c1 [profile: chat] [effort: high] (by ") {
		t.Fatalf("audit: %v", e)
	}
	differ.next("event")
	launch := daemon.next("session.launch")
	if launch["profile"] != "chat" || launch["effort"] != "high" || launch["cwd"] != "/home/rg/.gasho/chats/c1" {
		t.Fatalf("relayed: %v", launch)
	}
	answer(launch, "c")

	// What the browser chose is kept.
	chat["requestId"], chat["effort"], chat["model"] = "d", "low", "sonnet"
	browser.send(chat)
	browser.next("event")
	differ.next("event")
	if launch := daemon.next("session.launch"); launch["profile"] != "chat" || launch["effort"] != "low" || launch["model"] != "sonnet" {
		t.Fatalf("chosen: %v", launch)
	} else {
		answer(launch, "d")
	}

	// A launch without a profile goes as it did.
	browser.send(map[string]any{"type": "session.launch", "requestId": "e", "machine": machine, "cwd": "/home/rg"})
	browser.next("event")
	differ.next("event")
	if launch := daemon.next("session.launch"); launch["profile"] != nil || launch["effort"] != "high" {
		t.Fatalf("ordinary: %v", launch)
	} else {
		answer(launch, "e")
	}

	// The mark gasho-daemon puts on a chat's session reaches every browser, in the whole machine and in a diff.
	chatSession := map[string]any{"sessionId": "s1", "cwd": "/home/rg/.gasho/chats/c1", "status": "idle", "managed": true, "profile": "chat"}
	ordinary := map[string]any{"sessionId": "s2", "cwd": "/home/rg", "status": "idle", "managed": true}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{chatSession, ordinary}})
	sessions := browser.next("machine")["machine"].(map[string]any)["sessions"].([]any)
	if len(sessions) != 2 || sessions[0].(map[string]any)["profile"] != "chat" || sessions[1].(map[string]any)["profile"] != nil {
		t.Fatalf("machine: %v", sessions)
	}
	changed := differ.next("machine.sessions")["sessions"].([]any)
	if len(changed) != 2 || changed[0].(map[string]any)["profile"] != "chat" || changed[1].(map[string]any)["profile"] != nil {
		t.Fatalf("machine.sessions: %v", changed)
	}
}

// A plugin's useResumeSession (plugin API 1.24, 4rtofl/Gasho.Epic#209) sends session.resume and session.wake as Gasho's own
// screens do: the browser lets only a plugin with the permission session.launch send them, and gasho-hub relays them alike.
func TestASessionIsResumedAndWokenThroughTheRelay(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.24.0")
	result := func(requestID string) map[string]any {
		t.Helper()
		r := browser.next("command.result")
		if r["requestId"] != requestID {
			t.Fatalf("command.result: %v", r)
		}
		return r["result"].(map[string]any)
	}

	// A gasho-daemon that does not say it can resume is not sent session.resume.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true})
	browser.next("machine")
	browser.send(map[string]any{"type": "session.resume", "requestId": "a", "machine": machine, "sessionId": "old"})
	if r := result("a"); r["error"] != "この working server の gasho-daemon は古いため、過去の会話を一覧にも開き直しもできません。gasho-daemon を更新してください。" {
		t.Fatalf("old gasho-daemon: %v", r)
	}

	// session.resume reaches gasho-daemon, and the session it opened again comes back to the browser.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canResume": true})
	browser.next("machine")
	browser.send(map[string]any{"type": "session.resume", "requestId": "b", "machine": machine, "sessionId": "old"})
	if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "old (by ") {
		t.Fatalf("audit: %v", e)
	}
	resume := daemon.next("session.resume")
	if resume["sessionId"] != "old" {
		t.Fatalf("relayed: %v", resume)
	}
	daemon.send(map[string]any{"type": "command.result", "requestId": resume["requestId"], "result": map[string]any{"ok": true, "sessionId": "new"}})
	if r := result("b"); r["ok"] != true || r["sessionId"] != "new" {
		t.Fatalf("result: %v", r)
	}

	// A failure comes back as gasho-daemon says it.
	browser.send(map[string]any{"type": "session.resume", "requestId": "c", "machine": machine, "sessionId": "gone"})
	browser.next("event")
	resume = daemon.next("session.resume")
	daemon.send(map[string]any{"type": "command.result", "requestId": resume["requestId"], "result": map[string]any{"ok": false, "error": "会話が見つかりません。"}})
	if r := result("c"); r["ok"] != false || r["error"] != "会話が見つかりません。" {
		t.Fatalf("failed: %v", r)
	}

	// session.wake reaches gasho-daemon too.
	browser.send(map[string]any{"type": "session.wake", "requestId": "d", "machine": machine, "sessionId": "new"})
	browser.next("event")
	wake := daemon.next("session.wake")
	if wake["sessionId"] != "new" {
		t.Fatalf("relayed: %v", wake)
	}
	daemon.send(map[string]any{"type": "command.result", "requestId": wake["requestId"], "result": map[string]any{"ok": true}})
	if r := result("d"); r["ok"] != true {
		t.Fatalf("result: %v", r)
	}
}

// Fast (4rtofl/Gasho.Epic#780, 4rtofl/Gasho.Hub#202): a working server that can switches it is told so in its features
// and Claude Code's operations, a session's fast reaches the screens, an input with fast is sent only to a gasho-daemon
// that can, and it is written in the record's summary with Ultracode.
func TestFastIsToldRelayedAndRecordedOnlyForAGashoDaemonThatCan(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.11.0")
	claude := map[string]any{"status": "available", "canLaunch": true, "operations": []any{"model", "effort", "ultracode"}}
	daemon.send(map[string]any{"type": "capabilities", "features": []any{"model", "effort", "ultracode"}, "agents": map[string]any{"claude": claude}})
	browser.next("machine")
	session := map[string]any{"sessionId": "c1", "cwd": "/home/rg", "status": "idle", "managed": true, "fast": true}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{session}})
	if s := browser.next("machine")["machine"].(map[string]any)["sessions"].([]any)[0].(map[string]any); s["fast"] != true {
		t.Fatalf("session: %v", s)
	}
	input := map[string]any{"type": "session.input", "requestId": "a", "machine": machine, "sessionId": "c1", "text": "直して", "fast": true}
	browser.send(input)
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != "この working server の gasho-daemon は古いため、次のものを扱えません：Fast。gasho-daemon を更新してください。" {
		t.Fatalf("an old gasho-daemon: %v", r)
	}

	claude["operations"] = []any{"model", "effort", "ultracode", "fast"}
	daemon.send(map[string]any{"type": "capabilities", "features": []any{"model", "effort", "ultracode", "fast"}, "agents": map[string]any{"claude": claude}})
	m := browser.next("machine")["machine"].(map[string]any)
	if got := asJSON(m["features"]); got != `["model","effort","ultracode","fast"]` {
		t.Fatalf("features: %s", got)
	}
	if got := asJSON(m["agents"].(map[string]any)["claude"].(map[string]any)["operations"]); got != `["model","effort","ultracode","fast"]` {
		t.Fatalf("operations: %s", got)
	}
	input["requestId"], input["ultracode"] = "b", false
	browser.send(input)
	if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "直して [ultracode: off] [fast: on] (by ") {
		t.Fatalf("audit: %v", e)
	}
	if got := daemon.next("session.input"); got["fast"] != true || got["ultracode"] != false || got["text"] != "直して" {
		t.Fatalf("relayed: %v", got)
	}
	input["requestId"], input["fast"] = "c", "on"
	browser.send(input)
	if r := browser.next("command.result"); r["requestId"] != "c" || r["result"].(map[string]any)["error"] != "Fast の指定が正しくありません。" {
		t.Fatalf("not a boolean: %v", r)
	}
	input["requestId"], input["fast"], input["text"] = "d", false, "/fast on"
	browser.send(input)
	if r := browser.next("command.result"); r["requestId"] != "d" || r["result"].(map[string]any)["error"] != "/fast は Gasho から送れません。入力欄のツールのボタンで切り替えてください。" {
		t.Fatalf("/fast: %v", r)
	}
}

func TestAModelOfAnAgentsListIsSentOnlyToAGashoDaemonThatListsThem(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.11.0")
	session := map[string]any{"sessionId": "c1", "cwd": "/home/rg", "status": "idle", "managed": true, "agent": "codex"}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{session}})
	browser.next("machine")
	codex := map[string]any{"status": "available", "canLaunch": true, "operations": []any{}}
	daemon.send(map[string]any{"type": "capabilities", "features": []any{"model", "effort"}, "agents": map[string]any{"codex": codex}})
	browser.next("machine")
	input := map[string]any{"type": "session.input", "requestId": "a", "machine": machine, "sessionId": "c1", "text": "直して", "agentModel": "gpt-6-luna"}
	browser.send(input)
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != "この working server の gasho-daemon は古いため、次のものを扱えません：モデル。gasho-daemon を更新してください。" {
		t.Fatalf("not listed: %v", r)
	}

	codex["operations"] = []any{"model", "effort"}
	codex["models"] = []any{
		map[string]any{"id": "gpt-6-luna", "name": "GPT-6-Luna", "efforts": []any{"low", "High!", "high", "low"}, "defaultEffort": "low"},
		map[string]any{"id": "no id", "name": "X", "efforts": []any{}},
	}
	daemon.send(map[string]any{"type": "capabilities", "features": []any{"model", "effort"}, "agents": map[string]any{"codex": codex}})
	m := browser.next("machine")["machine"].(map[string]any)
	got, _ := json.Marshal(m["agents"].(map[string]any)["codex"].(map[string]any)["models"])
	if string(got) != `[{"defaultEffort":"low","efforts":["low","high"],"id":"gpt-6-luna","name":"GPT-6-Luna"}]` {
		t.Fatalf("models: %s", got)
	}
	input["requestId"], input["agentEffort"] = "b", "high"
	browser.send(input)
	if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "直して [model: gpt-6-luna] [effort: high] (by ") {
		t.Fatalf("audit: %v", e)
	}
	if got := daemon.next("session.input"); got["agentModel"] != "gpt-6-luna" || got["agentEffort"] != "high" {
		t.Fatalf("relayed: %v", got)
	}
	input["requestId"], input["agentEffort"] = "c", "High!"
	browser.send(input)
	if r := browser.next("command.result"); r["requestId"] != "c" || r["result"].(map[string]any)["error"] != "Effort の指定が正しくありません。" {
		t.Fatalf("wrong effort: %v", r)
	}
}

// Qwen Code (4rtofl/Gasho.Epic#793) is launched as Antigravity is: only on a gasho-daemon that says it can, with its
// thinking off ("none") if asked, and with no account; its defaults are kept as Antigravity's are.
func TestAQwenCodeSessionIsLaunchedOnlyOnAGashoDaemonThatKnowsIt(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.24.0")
	result := func(requestID string) map[string]any {
		t.Helper()
		r := browser.next("command.result")
		if r["requestId"] != requestID {
			t.Fatalf("command.result: %v", r)
		}
		return r["result"].(map[string]any)
	}
	launch := map[string]any{"type": "session.launch", "requestId": "a", "machine": machine, "cwd": "/home/rg", "agent": "qwen", "effort": "none"}

	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "agents": map[string]any{"claude": map[string]any{"status": "available", "canLaunch": true}}})
	browser.next("machine")
	browser.send(launch)
	if r := result("a"); r["error"] != "この working server では Qwen Code を使えません。Qwen Code を入れ、gasho-daemon を更新してください。" {
		t.Fatalf("not told: %v", r)
	}

	qwen := map[string]any{"status": "loginRequired", "version": "0.30.0", "canLaunch": true, "operations": []any{"effort", "files", "skills"}}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "agents": map[string]any{"qwen": qwen}})
	if m := browser.next("machine")["machine"].(map[string]any); asJSON(m["agents"]) != `{"qwen":{"canLaunch":true,"operations":["effort","files","skills"],"status":"loginRequired","version":"0.30.0"}}` {
		t.Fatalf("agents: %v", m["agents"])
	}
	launch["requestId"] = "b"
	browser.send(launch)
	browser.next("event")
	if got := daemon.next("session.launch"); got["agent"] != "qwen" || got["effort"] != "none" || got["model"] != nil {
		t.Fatalf("relayed: %v", got)
	}

	// "none" is Qwen Code's alone; and Qwen Code has no accounts.
	browser.send(map[string]any{"type": "session.launch", "requestId": "c", "machine": machine, "cwd": "/home/rg", "effort": "none"})
	if r := result("c"); r["error"] != "Effort の指定が正しくありません。" {
		t.Fatalf("claude none: %v", r)
	}
	launch["requestId"], launch["account"] = "d", "home"
	browser.send(launch)
	if r := result("d"); r["error"] != "Qwen Code のセッションでは、アカウントを選べません。" {
		t.Fatalf("account: %v", r)
	}

	browser.send(map[string]any{"type": "agentDefault.set", "requestId": "e", "agent": "qwen", "field": "effort", "value": "none"})
	browser.next("server.result")
	if d := daemon.next("agent.defaults"); asJSON(d["defaults"]) != `{"qwen":{"effort":"none"}}` {
		t.Fatalf("defaults: %v", d)
	}
}

// Antigravity (4rtofl/Gasho.Epic#79) is launched as Codex is: only on a gasho-daemon that says it can, since an older one
// would launch Claude Code in its place, and without Claude Code's defaults, which are not its own.
func TestAnAntigravitySessionIsLaunchedOnlyOnAGashoDaemonThatKnowsIt(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.registered("1.24.0")
	result := func(requestID string) map[string]any {
		t.Helper()
		r := browser.next("command.result")
		if r["requestId"] != requestID {
			t.Fatalf("command.result: %v", r)
		}
		return r["result"].(map[string]any)
	}
	for id, m := range map[string]map[string]any{"a": {"type": "defaultModel.set", "model": "opus"}, "b": {"type": "defaultEffort.set", "effort": "high"}} {
		m["requestId"] = id
		browser.send(m)
		browser.next("server.result")
		daemon.next("launch.defaults")
	}
	launch := map[string]any{"type": "session.launch", "requestId": "c", "machine": machine, "cwd": "/home/rg", "agent": "antigravity"}

	// A gasho-daemon that does not tell Antigravity: agy is not installed, or gasho-daemon does not know it.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "agents": map[string]any{"claude": map[string]any{"status": "available", "canLaunch": true}}})
	browser.next("machine")
	browser.send(launch)
	if r := result("c"); r["error"] != "この working server では Antigravity を使えません。agy を入れて、gasho-daemon を更新してください。" {
		t.Fatalf("not told: %v", r)
	}
	// One that tells it but does not launch it.
	antigravity := map[string]any{"status": "available", "version": "1.5.26", "operations": []any{"effort", "files", "skills"}}
	agents := map[string]any{"antigravity": antigravity}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "agents": agents})
	browser.next("machine")
	launch["requestId"] = "d"
	browser.send(launch)
	if r := result("d"); r["error"] != "この working server の gasho-daemon は古いため、Antigravity のセッションを起動できません。gasho-daemon を更新してください。" {
		t.Fatalf("cannot launch: %v", r)
	}

	// One that launches it is sent the launch as the browser asked, without Claude Code's default model and effort.
	antigravity["canLaunch"] = true
	// "chat" says it launches Antigravity as a chat too (4rtofl/Gasho.Epic#649): the screen is told it as it is.
	antigravity["operations"] = []any{"model", "effort", "files", "skills", "fork", "chat"}
	antigravity["models"] = []any{
		map[string]any{"id": "gemini-4-neon", "name": "Gemini 4 Neon", "efforts": []any{"low", "medium", "high", "xhigh"}, "defaultEffort": "high"},
		map[string]any{"id": "gemini-pro-orchestrator", "name": "Gemini Pro Orchestrator", "efforts": []any{}},
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "agents": agents})
	m := browser.next("machine")["machine"].(map[string]any)
	if got := asJSON(m["agents"]); got != `{"antigravity":{"canLaunch":true,"models":[{"defaultEffort":"high","efforts":["low","medium","high","xhigh"],"id":"gemini-4-neon","name":"Gemini 4 Neon"},{"efforts":[],"id":"gemini-pro-orchestrator","name":"Gemini Pro Orchestrator"}],"operations":["model","effort","files","skills","fork","chat"],"status":"available","version":"1.5.26"}}` {
		t.Fatalf("agents: %s", got)
	}
	launch["requestId"] = "e"
	browser.send(launch)
	if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "/home/rg [antigravity] (by ") {
		t.Fatalf("audit: %v", e)
	}
	got := daemon.next("session.launch")
	if got["agent"] != "antigravity" || got["model"] != nil || got["effort"] != nil || got["cwd"] != "/home/rg" {
		t.Fatalf("relayed: %v", got)
	}
	daemon.send(map[string]any{"type": "command.result", "requestId": got["requestId"], "result": map[string]any{"ok": true, "sessionId": "a1"}})
	if r := result("e"); r["ok"] != true || r["sessionId"] != "a1" {
		t.Fatalf("result: %v", r)
	}

	// An input to its session switches the model and the thinking level of the agent's own list.
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{map[string]any{"sessionId": "a1", "cwd": "/home/rg", "status": "idle", "managed": true, "agent": "antigravity", "model": "gemini-4-neon", "agentEffort": "high"}}})
	browser.next("machine")
	browser.send(map[string]any{"type": "session.input", "requestId": "f", "machine": machine, "sessionId": "a1", "text": "直して", "agentModel": "gemini-pro-orchestrator", "agentEffort": "low"})
	browser.next("event")
	if got := daemon.next("session.input"); got["agentModel"] != "gemini-pro-orchestrator" || got["agentEffort"] != "low" {
		t.Fatalf("input: %v", got)
	}

	// Claude Code's launches still start with its defaults.
	browser.send(map[string]any{"type": "session.launch", "requestId": "g", "machine": machine, "cwd": "/home/rg", "agent": "claude"})
	browser.next("event")
	if got := daemon.next("session.launch"); got["model"] != "opus" || got["effort"] != "high" {
		t.Fatalf("claude: %v", got)
	}

	// Antigravity can be the default agent, which is kept for every browser.
	browser.send(map[string]any{"type": "defaultAgent.set", "requestId": "h", "agent": "antigravity"})
	if s := browser.next("server")["server"].(map[string]any); s["defaultAgent"] != "antigravity" {
		t.Fatalf("server: %v", s)
	}
	browser.next("server.result")
	other, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	if s := other.next("snapshot")["server"].(map[string]any); s["defaultAgent"] != "antigravity" {
		t.Fatalf("read again: %v", s)
	}
	browser.send(map[string]any{"type": "defaultAgent.set", "requestId": "i", "agent": "gemini"})
	if r := browser.next("server.result")["result"].(map[string]any); r["error"] != "エージェントの指定が正しくありません。" {
		t.Fatalf("unknown agent: %v", r)
	}

	// Its default model and thinking level are kept apart from Claude Code's and Codex's, as any the agent may name
	// (which ones it offers differs between working servers), and told to gasho-daemon in agent.defaults.
	for id, m := range map[string]map[string]any{"j": {"field": "model", "value": "gemini-pro-orchestrator"}, "k": {"field": "effort", "value": "xhigh"}} {
		m["type"], m["requestId"], m["agent"] = "agentDefault.set", id, "antigravity"
		browser.send(m)
		browser.next("server")
		if r := browser.next("server.result"); r["requestId"] != id || r["result"].(map[string]any)["ok"] != true {
			t.Fatalf("agentDefault.set %v: %v", m, r)
		}
		daemon.next("agent.defaults")
	}
	browser.send(map[string]any{"type": "agentDefault.set", "requestId": "l", "agent": "antigravity", "field": "effort", "value": "X high"})
	if r := browser.next("server.result")["result"].(map[string]any); r["error"] != "Effort の指定が正しくありません。" {
		t.Fatalf("wrong effort: %v", r)
	}
	again, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	if s := again.next("snapshot")["server"].(map[string]any); asJSON(s["agentDefaults"]) != `{"antigravity":{"effort":"xhigh","model":"gemini-pro-orchestrator"}}` || s["defaultModel"] != "opus" || s["defaultEffort"] != "high" {
		t.Fatalf("read again: %v", s)
	}
	// A gasho-daemon that connects is told them, besides Claude Code's in launch.defaults.
	_, _, mac := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "mac"}, nil)
	connecting, _ := h.dial("/ws/daemon", nil)
	connecting.send(map[string]any{"type": "hello", "machineId": mac["deviceId"], "token": mac["token"], "daemonVersion": "1.24.0"})
	connecting.next("welcome")
	if d := connecting.next("launch.defaults"); d["model"] != "opus" || d["effort"] != "high" {
		t.Fatalf("launch.defaults: %v", d)
	}
	if d := connecting.next("agent.defaults"); asJSON(d["defaults"]) != `{"antigravity":{"effort":"xhigh","model":"gemini-pro-orchestrator"}}` {
		t.Fatalf("agent.defaults: %v", d)
	}
}

func TestCodexDefaultsAreKeptApartFromClaudeCodesAndToldInAMessageOfTheirOwn(t *testing.T) {
	h := start(t)
	_, daemon, browser, _ := h.registered("1.11.0")
	set := func(id string, m map[string]any) map[string]any {
		t.Helper()
		m["type"], m["requestId"] = "agentDefault.set", id
		browser.send(m)
		return browser.next("server.result")["result"].(map[string]any)
	}
	browser.send(map[string]any{"type": "defaultModel.set", "requestId": "a", "model": "opus"})
	browser.next("server.result")

	if r := set("b", map[string]any{"agent": "codex", "field": "model", "value": "gpt-5.6-luna"}); r["ok"] != true {
		t.Fatalf("model: %v", r)
	}
	if d := daemon.next("agent.defaults"); asJSON(d["defaults"]) != `{"codex":{"model":"gpt-5.6-luna"}}` {
		t.Fatalf("agent.defaults: %v", d)
	}
	// Every browser is told before the one that asked hears it was done.
	browser.send(map[string]any{"type": "agentDefault.set", "requestId": "c", "agent": "codex", "field": "effort", "value": "low"})
	s := browser.next("server")["server"].(map[string]any)
	if s["defaultModel"] != "opus" || asJSON(s["agentDefaults"]) != `{"codex":{"effort":"low","model":"gpt-5.6-luna"}}` {
		t.Fatalf("server: %v", s)
	}
	if r := browser.next("server.result"); r["requestId"] != "c" || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("effort: %v", r)
	}
	daemon.next("agent.defaults")
	for id, m := range map[string]map[string]any{
		"エージェントの指定が正しくありません。":  {"agent": "claude", "field": "model", "value": "opus"},
		"既定の項目の指定が正しくありません。":   {"agent": "codex", "field": "ultracode", "value": "on"},
		"Effort の指定が正しくありません。": {"agent": "codex", "field": "effort", "value": "High!"},
	} {
		if r := set("d", m); r["error"] != id {
			t.Fatalf("%v: %v", m, r)
		}
	}

	// A gasho-daemon that connects gets Claude Code's in launch.defaults as before (an older one reads nothing else
	// there), and Codex's in agent.defaults.
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "mac"}, nil)
	other, _ := h.dial("/ws/daemon", nil)
	other.send(map[string]any{"type": "hello", "machineId": m["deviceId"], "token": m["token"], "daemonVersion": "1.11.0"})
	other.next("welcome")
	if d := other.next("launch.defaults"); asJSON(d) != `{"model":"opus","type":"launch.defaults"}` {
		t.Fatalf("launch.defaults: %v", d)
	}
	if d := other.next("agent.defaults"); asJSON(d["defaults"]) != `{"codex":{"effort":"low","model":"gpt-5.6-luna"}}` {
		t.Fatalf("agent.defaults on connecting: %v", d)
	}

	// Without a value: the agent's own default.
	set("e", map[string]any{"agent": "codex", "field": "model"})
	if d := daemon.next("agent.defaults"); asJSON(d["defaults"]) != `{"codex":{"effort":"low"}}` {
		t.Fatalf("cleared: %v", d)
	}
}

func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestWhatWorkingServersTellReachesTheBrowsers(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.registered("0.41.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canReadUsage": true, "canEnd": "yes",
		"features": []any{"model", "nope"}, "models": []any{map[string]any{"id": "opus", "name": "Opus"}, map[string]any{"id": "x", "name": "X"}}})
	m := browser.next("machine")["machine"].(map[string]any)
	if m["canLaunch"] != true || m["canReadUsage"] != true || m["canEnd"] != nil || len(m["features"].([]any)) != 1 || len(m["models"].([]any)) != 1 {
		t.Fatalf("capabilities: %v", m)
	}
	daemon.send(map[string]any{"type": "memory", "memory": map[string]any{"total": 8, "used": 3}})
	if got := browser.next("machine.memory"); got["machine"] != machine || got["memory"].(map[string]any)["used"] != float64(3) {
		t.Fatalf("memory: %v", got)
	}

	// The plan usage is read when asked for, once.
	browser.send(map[string]any{"type": "usage.get", "machine": machine, "maxAgeMs": 0})
	if u := browser.next("machine.usage")["usage"].(map[string]any); u["reading"] != true {
		t.Fatalf("reading: %v", u)
	}
	daemon.next("usage.get")
	daemon.send(map[string]any{"type": "usage", "error": "読めません"})
	if u := browser.next("machine.usage")["usage"].(map[string]any); u["error"] != "読めません" || u["reading"] != nil {
		t.Fatalf("usage: %v", u)
	}

	daemon.send(map[string]any{"type": "token.days", "days": []any{[]any{time.Now().Format("2006-01-02"), 42}, []any{"x", 1}}})
	if d := browser.next("token.days.update"); len(d["days"].([]any)) != 1 {
		t.Fatalf("token.days.update: %v", d)
	}
	browser.send(map[string]any{"type": "token.days.get"})
	if d := browser.next("token.days"); d["reported"] != true || len(d["days"].(map[string]any)[machine].([]any)) != 1 {
		t.Fatalf("token.days: %v", d)
	}

	// A worktree named by its working server is told to every browser, and kept.
	daemon.send(map[string]any{"type": "worktree.name", "requestId": "w", "path": "/home/rg/wt", "name": " 修正 "})
	if r := daemon.next("worktree.name.result"); r["requestId"] != "w" || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("worktree.name: %v", r)
	}
	if m := browser.next("machine")["machine"].(map[string]any); m["worktreeNames"].(map[string]any)["/home/rg/wt"] != "修正" {
		t.Fatalf("worktreeNames: %v", m)
	}

	// A browser that connects later is given all of it; once the working server goes, its memory is forgotten.
	later, _ := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	snapshot := later.next("snapshot")
	if len(snapshot["memory"].(map[string]any)) != 1 || len(snapshot["usage"].(map[string]any)) != 1 || len(snapshot["machines"].([]any)) != 1 {
		t.Fatalf("snapshot: %v", snapshot)
	}
	daemon.c.Close(websocket.StatusNormalClosure, "")
	if got := browser.next("machine")["machine"].(map[string]any); got["connected"] != false {
		t.Fatalf("gone: %v", got)
	}
	if got := browser.next("machine.memory"); got["memory"] != nil {
		t.Fatalf("memory forgotten: %v", got)
	}
}

// failWrites makes the writes of what the relay keeps of what passes through it fail, as on a full disk, or work again.
func (h *hubT) failWrites(fail bool) {
	h.t.Helper()
	h.failWritesOf(fail, "machines", "devices", "events", "notifications", "token_days")
}

// failWritesOf makes the writes of the tables fail, as on a full disk, or work again.
func (h *hubT) failWritesOf(fail bool, tables ...string) {
	h.t.Helper()
	for _, table := range tables {
		for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
			name := "fail_" + table + "_" + strings.ToLower(op)
			q := "DROP TRIGGER " + name
			if fail {
				q = "CREATE TRIGGER " + name + " BEFORE " + op + " ON " + table + " BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END"
			}
			if _, err := db.Unprepared(h.ctx, q); err != nil {
				h.t.Fatal(err)
			}
		}
	}
}

// isNotSaved says whether e is what is answered when hub.db could not keep what: with the database's own error, as the
// trigger of failWritesOf raises it (on a full disk, "database or disk is full (13)").
func isNotSaved(e any, what string) bool {
	s, _ := e.(string)
	return strings.HasPrefix(s, what+"を保存できませんでした（hub.db に書き込めません：") && strings.HasSuffix(s, "database or disk is full (1811)）。")
}

// While hub.db cannot be written, what the relay keeps is lost and all else goes on; browsers are told that the writes
// fail, and that they work again (4rtofl/Gasho.Epic#40).
func TestTheRelayGoesOnWhileHubDbCannotBeWritten(t *testing.T) {
	pushed := make(chan map[string]any, 1)
	h := startWith(t, relay.Sources{
		Update: func(string) map[string]any { return map[string]any{"ok": true} },
		Notify: func(n map[string]any, _ string, _ int, _ []string) { pushed <- n },
	})
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	cookie := strings.Split(headers.Get("Set-Cookie"), ";")[0]
	machine := m["deviceId"].(string)
	h.failWrites(true)

	// A browser that connects meanwhile is given its snapshot, and hears of all that follows.
	browser, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	failed, _ := browser.next("snapshot")["server"].(map[string]any)["dbWriteFailed"].(map[string]any)
	if e, _ := failed["error"].(string); !strings.Contains(e, "database or disk is full") || failed["since"] == nil || failed["at"] == nil {
		t.Fatalf("dbWriteFailed: %v", failed)
	}
	daemon, _ := h.dial("/ws/daemon", nil)
	daemon.send(map[string]any{"type": "hello", "machineId": machine, "token": m["token"], "daemonVersion": "1.7.0"})
	daemon.next("welcome")
	if got := browser.next("machine")["machine"].(map[string]any); got["connected"] != true {
		t.Fatalf("machine: %v", got)
	}
	session := map[string]any{"sessionId": "s1", "cwd": "/x", "title": "整理", "status": "idle", "managed": true}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{session}})
	if got := browser.next("machine")["machine"].(map[string]any); len(got["sessions"].([]any)) != 1 {
		t.Fatalf("sessions: %v", got)
	}
	daemon.send(map[string]any{"type": "token.days", "days": []any{[]any{time.Now().Format("2006-01-02"), 42}}})
	browser.next("token.days.update")

	// A hook, its notification and Web Push.
	daemon.send(map[string]any{"type": "hook", "event": map[string]any{"sessionId": "s1", "event": "Stop", "at": 1000, "summary": "終わりました"}})
	browser.next("event")
	n := browser.next("notification")["notification"].(map[string]any)
	select {
	case p := <-pushed:
		if p["id"] != n["id"] {
			t.Fatalf("web push: %v", p)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no web push")
	}
	// Marking what was not kept as read changes nothing, which tells nothing of the writes: browsers are not told they work.
	browser.send(map[string]any{"type": "notification.read", "ids": []any{n["id"]}})
	if m := browser.next("notification.read", "server"); m["type"] != "notification.read" {
		t.Fatalf("told: %v", m)
	}

	// Commands are relayed and answered, as is an update of the Gasho server.
	browser.send(map[string]any{"type": "session.input", "requestId": "c", "machine": machine, "sessionId": "s1", "text": "直して"})
	browser.next("event")
	input := daemon.next("session.input")
	daemon.send(map[string]any{"type": "command.result", "requestId": input["requestId"], "result": map[string]any{"ok": true}})
	if r := browser.next("command.result"); r["requestId"] != "c" || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("command.result: %v", r)
	}
	browser.send(map[string]any{"type": "hub.update", "requestId": "u", "version": "9.9.9"})
	if r := browser.next("server.result"); r["requestId"] != "u" || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("server.result: %v", r)
	}

	// A working server that goes is told of, and a request waiting for it is answered at once.
	browser.send(map[string]any{"type": "transcript.get", "machine": machine, "sessionId": "s1", "limit": 5})
	daemon.next("transcript.get")
	daemon.c.Close(websocket.StatusNormalClosure, "")
	if got := browser.next("machine")["machine"].(map[string]any); got["connected"] != false {
		t.Fatalf("gone: %v", got)
	}
	if page := browser.next("transcript.page"); page["error"] != "working server との接続が切れました。" {
		t.Fatalf("answered: %v", page)
	}
	if kept, err := db.SelectOne[int64](h.ctx, "SELECT (SELECT count(*) FROM events) + (SELECT count(*) FROM notifications)"); err != nil || kept != 0 {
		t.Fatalf("kept: %d %v", kept, err)
	}

	// A write of one table that works (another page connects: devices) does not end the failures of the others.
	h.failWrites(false)
	if _, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}}); err != nil {
		t.Fatal(err)
	}
	browser.notSent("server")
	// Once each table that failed is written again, browsers hear that it is over.
	daemon, _ = h.dial("/ws/daemon", nil)
	daemon.send(map[string]any{"type": "hello", "machineId": machine, "token": m["token"], "daemonVersion": "1.7.0"})
	daemon.next("welcome")
	daemon.send(map[string]any{"type": "token.days", "days": []any{[]any{time.Now().Format("2006-01-02"), 43}}})
	browser.next("token.days.update")
	browser.notSent("server")
	daemon.send(map[string]any{"type": "hook", "event": map[string]any{"sessionId": "s1", "event": "Stop", "at": 2000, "summary": "終わりました"}})
	if s := browser.next("server")["server"].(map[string]any); s["dbWriteFailed"] != nil {
		t.Fatalf("server: %v", s)
	}
}

// A choice a browser asks hub.db to keep, which it cannot write, is answered with what was not kept and why, not left
// unanswered (the screen told of a time-out; 4rtofl/Gasho.Epic#450); nothing changes, and no one is told of a change.
func TestAChoiceThatHubDbCannotKeepIsAnsweredWithWhy(t *testing.T) {
	h := start(t)
	_, daemon, browser, cookie := h.registered("1.24.0")
	h.failWritesOf(true, "meta", "sidebar_items")
	for _, c := range []struct {
		what string
		msg  map[string]any
	}{
		{"既定のエージェント", map[string]any{"type": "defaultAgent.set", "agent": "codex"}},
		{"既定の Effort", map[string]any{"type": "defaultEffort.set", "effort": "high"}},
		{"既定のモデル", map[string]any{"type": "defaultModel.set", "model": "opus"}},
		{"エージェントの既定", map[string]any{"type": "agentDefault.set", "agent": "codex", "field": "model", "value": "gpt-5.6-luna"}},
		{"ホームの通知の種類", map[string]any{"type": "homeNotificationKinds.set", "kinds": []any{"error"}}},
		{"サイドバーの項目", map[string]any{"type": "sidebarItems.set", "order": []any{"devices"}, "hidden": []any{}}},
		{"オーケストレーションの設定", map[string]any{"type": "orchestration.set", "settings": map[string]any{"commander": map[string]any{"agent": "codex"}}}},
	} {
		rid := c.msg["type"].(string)
		c.msg["requestId"] = rid
		browser.send(c.msg)
		r := browser.next("server.result", "server")
		if r["type"] != "server.result" || r["requestId"] != rid {
			t.Fatalf("%s: %v", rid, r)
		}
		if got := r["result"].(map[string]any); got["ok"] != false || !isNotSaved(got["error"], c.what) {
			t.Fatalf("%s: %v", rid, got)
		}
	}
	browser.notSent("server")

	// Nothing was kept: a browser that connects is told the defaults.
	s := h.browserOfSnapshot(cookie)["server"].(map[string]any)
	if s["defaultAgent"] != "claude" || s["defaultEffort"] != nil || s["defaultModel"] != nil || asJSON(s["agentDefaults"]) != "{}" ||
		s["sidebarItems"] != nil || asJSON(s["orchestration"]) != "{}" {
		t.Fatalf("kept: %v", s)
	}
	if got := s["homeNotificationKinds"]; !slices.Equal(got.([]any), []any{"done", "permission", "idle", "error"}) {
		t.Fatalf("kinds: %v", got)
	}

	// Once hub.db is written again, the same choice is kept; and it is the first the gasho-daemon is told of.
	h.failWritesOf(false, "meta", "sidebar_items")
	browser.send(map[string]any{"type": "defaultEffort.set", "requestId": "again", "effort": "high"})
	if s := browser.next("server")["server"].(map[string]any); s["defaultEffort"] != "high" {
		t.Fatalf("server: %v", s)
	}
	if r := browser.next("server.result"); r["requestId"] != "again" || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("again: %v", r)
	}
	if d := daemon.next("launch.defaults", "agent.defaults"); d["type"] != "launch.defaults" || d["effort"] != "high" || d["model"] != nil {
		t.Fatalf("daemon: %v", d)
	}
}

// A session or an entry of a conversation without the fields a browser reads of each would stop it drawing the
// sidebar or the conversation (4rtofl/Gasho.Epic#46): it is left out, the others reach the browsers as they came.
func TestSessionsAndEntriesWithoutTheirFieldsAreLeftOut(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.registered("0.41.0")
	good := map[string]any{"sessionId": "s1", "cwd": "/w/a", "status": "idle", "worktree": map[string]any{"path": "/w/a", "repo": "/w/main", "branch": "fix"}}
	noRepo := map[string]any{"sessionId": "s2", "cwd": "/w/b", "status": "idle", "worktree": map[string]any{"path": "/w/b"}}
	noCwd := map[string]any{"sessionId": "s3", "status": "idle"}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{good, noRepo, noCwd}})
	sessions := browser.next("machine")["machine"].(map[string]any)["sessions"].([]any)
	if len(sessions) != 1 || sessions[0].(map[string]any)["sessionId"] != "s1" {
		t.Fatalf("sessions: %v", sessions)
	}
	if kept, err := db.SelectOne[string](h.ctx, "SELECT sessions FROM machines WHERE id = ?", machine); err != nil || strings.Contains(kept, "s2") || !strings.Contains(kept, "s1") {
		t.Fatalf("kept: %s %v", kept, err)
	}

	said := map[string]any{"uuid": "u1", "role": "assistant", "blocks": []any{map[string]any{"type": "text", "text": "<b>済み</b>"}}}
	// Where a Stop hook kept Claude going (the paged session screen, docs/session-paging.md): an entry with no blocks, which goes as it came.
	stopped := map[string]any{"uuid": "h1", "role": "system", "blocks": []any{}, "stopBlocked": true}
	broken := []any{
		map[string]any{"uuid": "u2", "role": "assistant"},
		map[string]any{"uuid": "u3", "role": "user", "blocks": []any{map[string]any{"text": "型がない"}}},
		map[string]any{"uuid": "u4", "role": "user", "blocks": []any{map[string]any{"type": "text"}}},
		"u5",
	}
	daemon.send(map[string]any{"type": "transcript.append", "sessionId": "s1", "entries": append([]any{said, stopped}, broken...)})
	if got := browser.next("transcript.append")["entries"].([]any); len(got) != 2 || got[0].(map[string]any)["uuid"] != "u1" || got[1].(map[string]any)["stopBlocked"] != true {
		t.Fatalf("transcript.append: %v", got)
	}
	browser.send(map[string]any{"type": "transcript.get", "machine": machine, "sessionId": "s1", "limit": 50})
	get := daemon.next("transcript.get")
	daemon.send(map[string]any{"type": "transcript.page", "requestId": get["requestId"], "sessionId": "s1", "entries": append(broken, said, stopped), "start": 0, "total": 6})
	if got := browser.next("transcript.page")["entries"].([]any); len(got) != 2 || got[0].(map[string]any)["blocks"].([]any)[0].(map[string]any)["text"] != "<b>済み</b>" || got[1].(map[string]any)["stopBlocked"] != true {
		t.Fatalf("transcript.page: %v", got)
	}

	// What an earlier gasho-hub kept is not told once it restarts, while the working server is offline.
	if err := store.SaveMachine(h.ctx, map[string]any{"id": machine, "lastSeen": 1, "sessions": []any{good, noRepo}}); err != nil {
		t.Fatal(err)
	}
	h.restart()
	later, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	m := later.next("snapshot")["machines"].([]any)[0].(map[string]any)
	if sessions := m["sessions"].([]any); m["connected"] != false || len(sessions) != 1 || sessions[0].(map[string]any)["sessionId"] != "s1" {
		t.Fatalf("restarted: %v", m)
	}
}

func TestBrowsersThatTakeThemAreToldOnlyTheSessionsThatChanged(t *testing.T) {
	h := start(t)
	machine, daemon, whole, cookie := h.registered("1.10.0")
	browser, _ := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if m := browser.next("snapshot")["machines"].([]any)[0].(map[string]any); m["sessionsSeq"] != float64(0) {
		t.Fatalf("snapshot: %v", m)
	}
	browser.send(map[string]any{"type": "features", "features": []any{"machine.sessions", "later"}})
	browser.send(map[string]any{"type": "ping"})
	browser.next("pong")
	kept := func() string {
		t.Helper()
		s, err := db.SelectOne[string](h.ctx, "SELECT sessions FROM machines WHERE id = ?", machine)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	session := func(id, status string, tokens int) map[string]any {
		return map[string]any{"sessionId": id, "cwd": "/x", "status": status, "tokens": map[string]any{"input": tokens}, "tokenHours": []any{[]any{0, map[string]any{"input": tokens}}}}
	}
	type told struct {
		seq      float64
		ids      []any
		sessions []string
	}
	diff := func(want told) {
		t.Helper()
		got := browser.next("machine.sessions")
		var sessions []string
		for _, s := range got["sessions"].([]any) {
			b, _ := json.Marshal(s)
			sessions = append(sessions, string(b))
		}
		if got["machine"] != machine || got["seq"] != want.seq || len(got["ids"].([]any)) != len(want.ids) || len(sessions) != len(want.sessions) {
			t.Fatalf("machine.sessions: %v, want %v", got, want)
		}
		for i := range want.ids {
			if got["ids"].([]any)[i] != want.ids[i] {
				t.Fatalf("ids: %v, want %v", got["ids"], want.ids)
			}
		}
		for i := range want.sessions {
			if !strings.Contains(sessions[i], want.sessions[i]) {
				t.Fatalf("sessions: %v, want %v", sessions, want.sessions)
			}
		}
		// The other browser gets the whole machine, as it did.
		if m := whole.next("machine")["machine"].(map[string]any); m["sessionsSeq"] != want.seq || len(m["sessions"].([]any)) != len(want.ids) {
			t.Fatalf("machine: %v", m)
		}
	}

	daemon.send(map[string]any{"type": "sessions", "sessions": []any{session("s1", "busy", 1), session("s2", "idle", 5)}})
	diff(told{1, []any{"s1", "s2"}, []string{`"sessionId":"s1"`, `"sessionId":"s2"`}})
	if s := kept(); !strings.Contains(s, `"s2"`) {
		t.Fatalf("kept: %s", s)
	}

	// Only the tokens: the session that changed, and nothing written.
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{session("s1", "busy", 2), session("s2", "idle", 5)}})
	diff(told{2, []any{"s1", "s2"}, []string{`"input":2`}})
	if s := kept(); !strings.Contains(s, `"input":1`) {
		t.Fatalf("tokens alone were written: %s", s)
	}

	// The same list again is no change; a state, and a session gone, are written at once with the latest tokens.
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{session("s1", "busy", 2), session("s2", "idle", 5)}})
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{session("s1", "idle", 3)}})
	diff(told{3, []any{"s1"}, []string{`"status":"idle"`}})
	if s := kept(); !strings.Contains(s, `"input":3`) || strings.Contains(s, `"s2"`) {
		t.Fatalf("kept: %s", s)
	}
	// A list in another order is told by its ids alone.
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{session("s2", "idle", 5), session("s1", "idle", 3)}})
	diff(told{4, []any{"s2", "s1"}, []string{`"sessionId":"s2"`}})
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{session("s1", "idle", 3), session("s2", "idle", 5)}})
	diff(told{5, []any{"s1", "s2"}, nil})

	// Asked for again (a browser that missed one), the whole machine; a page that connects later gets it in its snapshot.
	browser.send(map[string]any{"type": "machine.get", "machine": machine})
	if m := browser.next("machine")["machine"].(map[string]any); m["sessionsSeq"] != float64(5) || len(m["sessions"].([]any)) != 2 {
		t.Fatalf("machine.get: %v", m)
	}
	later, _ := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if m := later.next("snapshot")["machines"].([]any)[0].(map[string]any); m["sessionsSeq"] != float64(5) || len(m["sessions"].([]any)) != 2 {
		t.Fatalf("snapshot: %v", m)
	}
}

// The TypeScript gasho-hub exits at once on SIGTERM: once the Gasho server stops, browsers are told of nothing more,
// not even of a working server whose connection was cut first (hub.test.ts:819, its restart).
func TestNothingIsSentOnceTheRelayStops(t *testing.T) {
	h := start(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	cookie := strings.Split(headers.Get("Set-Cookie"), ";")[0]
	browser, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	browser.next("snapshot")
	daemon, _ := h.dial("/ws/daemon", nil)
	daemon.send(map[string]any{"type": "hello", "machineId": m["deviceId"], "token": m["token"], "daemonVersion": "0.37.0"})
	daemon.next("welcome")
	browser.next("machine")
	browser.next("plugins")

	h.hub.Stop()
	daemon.c.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, data, err := browser.c.Read(ctx); err == nil {
		t.Fatalf("sent after the relay stopped: %s", data)
	}
}

// A page that says which conversations it shows (transcript.watch) is sent what is added to those only; one that never
// says it (an older screen) is sent everything, and so is a page connected again (after gasho-hub restarted) until it
// says it again (4rtofl/Gasho.Hub#56).
// The paged session screen (docs/session-paging.md): a waiting input taken back is relayed to a gasho-daemon
// that says it can, and recorded with its text; the list of turns is asked for with a page and comes back in it; a
// turn that began or changed reaches the pages that show its conversation.
func TestTheMessagesOfTheSessionPagingAreRelayed(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.registered("1.51.0")
	waiting := map[string]any{"id": "r7", "text": "/compact", "next": true}
	session := map[string]any{"sessionId": "s1", "cwd": "/x", "status": "busy", "managed": true, "pendingInputs": 1, "queuedInputs": []any{waiting}}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{session}})
	if got := browser.next("machine")["machine"].(map[string]any); got["sessions"].([]any)[0].(map[string]any)["queuedInputs"] == nil {
		t.Fatalf("the waiting inputs reach the browser: %v", got)
	}

	// An older gasho-daemon, which does not say it can, is not sent it.
	cancel := map[string]any{"type": "session.cancelInput", "requestId": "a", "machine": machine, "sessionId": "s1", "inputId": "r7"}
	browser.send(cancel)
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != "この working server の gasho-daemon は古いため、送った指示を取り消せません。gasho-daemon を更新してください。" {
		t.Fatalf("older: %v", r)
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canCancelInput": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canCancelInput"] != true {
		t.Fatalf("capabilities: %v", m)
	}
	cancel["requestId"] = "b"
	browser.send(cancel)
	event := browser.next("event")["event"].(map[string]any)
	if event["event"] != "Gasho:session.cancelInput" || !strings.HasPrefix(event["summary"].(string), "/compact (by ") {
		t.Fatalf("audit: %v", event)
	}
	relayed := daemon.next("session.cancelInput")
	if relayed["inputId"] != "r7" || relayed["sessionId"] != "s1" || relayed["requestId"] == "b" {
		t.Fatalf("relayed: %v", relayed)
	}
	daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": map[string]any{"ok": true}})
	if r := browser.next("command.result"); r["requestId"] != "b" || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("result: %v", r)
	}

	// The turns are asked for only by a page that wants them, and come back with the page.
	browser.send(map[string]any{"type": "transcript.get", "machine": machine, "sessionId": "s1", "limit": 80})
	plain := daemon.next("transcript.get")
	if plain["turns"] != nil {
		t.Fatalf("not asked: %v", plain)
	}
	daemon.send(map[string]any{"type": "transcript.page", "requestId": plain["requestId"], "sessionId": "s1", "entries": []any{}, "start": 0, "total": 0})
	browser.next("transcript.page")
	browser.send(map[string]any{"type": "transcript.get", "machine": machine, "sessionId": "s1", "limit": 80, "turns": true})
	get := daemon.next("transcript.get")
	if get["turns"] != true {
		t.Fatalf("asked: %v", get)
	}
	turn := map[string]any{"index": 0, "uuid": "u1", "prompt": "直して", "title": map[string]any{"text": "直して commit", "state": "done", "by": "haiku"}}
	daemon.send(map[string]any{"type": "transcript.page", "requestId": get["requestId"], "sessionId": "s1", "entries": []any{}, "start": 0, "total": 0, "turns": []any{turn}})
	if page := browser.next("transcript.page"); len(page["turns"].([]any)) != 1 {
		t.Fatalf("page: %v", page)
	}

	// A turn goes where the conversation's appends go: to the pages that show it.
	other := h.browserOf(cookie)
	browser.send(map[string]any{"type": "transcript.watch", "sessions": []any{map[string]any{"machine": machine, "sessionId": "s1"}}})
	other.send(map[string]any{"type": "transcript.watch", "sessions": []any{}})
	// Each connection is read on its own: both watches are taken before the gasho-daemon tells the turn.
	browser.notSent("transcript.turn")
	other.notSent("transcript.turn")
	daemon.send(map[string]any{"type": "transcript.turn", "sessionId": "s1", "turn": turn})
	if m := browser.next("transcript.turn"); m["machine"] != machine || m["sessionId"] != "s1" || m["turn"].(map[string]any)["uuid"] != "u1" {
		t.Fatalf("transcript.turn: %v", m)
	}
	other.notSent("transcript.turn")
	// One without its turn is not relayed.
	daemon.send(map[string]any{"type": "transcript.turn", "sessionId": "s1"})
	browser.notSent("transcript.turn")
}

// The Beta feature session-tab-pin (docs/session-tab-pin.md): a session's pinned reaches the browsers as gasho-daemon
// tells it, and pinning is relayed to a gasho-daemon that says it can, and recorded with the session's name.
func TestPinningASessionIsRelayed(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.90.0")
	session := map[string]any{"sessionId": "s1", "cwd": "/x", "status": "idle", "managed": true, "name": "指示", "pinned": true}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{session}})
	if got := browser.next("machine")["machine"].(map[string]any); got["sessions"].([]any)[0].(map[string]any)["pinned"] != true {
		t.Fatalf("pinned reaches the browser: %v", got)
	}

	// An older gasho-daemon, which does not say it can, is not sent it: it would not answer.
	pin := map[string]any{"type": "session.pin", "requestId": "a", "machine": machine, "sessionId": "s1", "pinned": false}
	browser.send(pin)
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != "この working server の gasho-daemon は古いため、タブを固定できません。gasho-daemon を更新してください。" {
		t.Fatalf("older: %v", r)
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canPinSessions": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canPinSessions"] != true {
		t.Fatalf("capabilities: %v", m)
	}
	pin["requestId"] = "b"
	browser.send(pin)
	event := browser.next("event")["event"].(map[string]any)
	if event["event"] != "Gasho:session.pin" || !strings.HasPrefix(event["summary"].(string), "指示 [unpin] (by ") {
		t.Fatalf("audit: %v", event)
	}
	relayed := daemon.next("session.pin")
	if relayed["pinned"] != false || relayed["sessionId"] != "s1" || relayed["requestId"] == "b" {
		t.Fatalf("relayed: %v", relayed)
	}
	daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": map[string]any{"ok": true}})
	if r := browser.next("command.result"); r["requestId"] != "b" || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("result: %v", r)
	}
}

// The clone palette (docs/clone-palette.md): the repositories a working server's gh can clone are asked
// of a gasho-daemon that says it can, and not of an older one; the list is not recorded as an operation.
func TestTheRepositoriesGhCanCloneAreAskedOfTheWorkingServer(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.52.0")

	// An older gasho-daemon, which does not say it can, is not sent it: it would not answer.
	ask := map[string]any{"type": "repo.cloneable", "requestId": "a", "machine": machine}
	browser.send(ask)
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != "この working server の gasho-daemon は古いため、GitHub のリポジトリの一覧を出せません。gasho-daemon を更新してください。" {
		t.Fatalf("older: %v", r)
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canListCloneable": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canListCloneable"] != true {
		t.Fatalf("capabilities: %v", m)
	}

	// Had the first been relayed, it would come first, and its answer would go back as "a".
	ask["requestId"] = "b"
	browser.send(ask)
	relayed := daemon.next("repo.cloneable")
	if relayed["requestId"] == "b" || relayed["machine"] != nil {
		t.Fatalf("relayed: %v", relayed)
	}
	repos := []any{map[string]any{"owner": "4rtofl", "name": "Gasho.Web", "language": "TypeScript"}}
	daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": map[string]any{"ok": true, "cloneable": repos}})
	r := browser.next("command.result")
	if r["requestId"] != "b" || r["machine"] != machine || len(r["result"].(map[string]any)["cloneable"].([]any)) != 1 {
		t.Fatalf("result: %v", r)
	}
	// Only a read: no operation is recorded.
	browser.notSent("event")
}

// The Beta feature github-ref-cards (docs/github-ref-cards.md): the Issues and PRs of a reply are read with the working
// server's gh, asked of a gasho-daemon that says it can and not of one that does not (an older one, or one the feature
// is off for); the answer goes back as it is, and is not recorded as an operation.
func TestTheIssuesAndPRsOfAReplyAreReadWithTheWorkingServersGh(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.108.0")

	refs := []any{
		map[string]any{"owner": "4rtofl", "repo": "Gasho.Epic", "number": float64(1156)},
		map[string]any{"owner": "4rtofl", "repo": "Gasho.Hub", "number": float64(9999)},
	}
	ask := map[string]any{"type": "github.refs", "requestId": "a", "machine": machine, "refs": refs}
	browser.send(ask)
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != "この working server の gasho-daemon は古いため、GitHub の Issue・PR を読めません。gasho-daemon を更新してください。" {
		t.Fatalf("older: %v", r)
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canReadGitHubRefs": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canReadGitHubRefs"] != true {
		t.Fatalf("capabilities: %v", m)
	}

	// One that is not right is not sent either.
	browser.send(map[string]any{"type": "github.refs", "requestId": "x", "machine": machine, "refs": []any{}})
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != "Issue・PR の指定が正しくありません。" {
		t.Fatalf("wrong: %v", r)
	}

	// Had the first two been relayed, they would come first, and their answers would go back as "a" and "x".
	ask["requestId"] = "b"
	browser.send(ask)
	relayed := daemon.next("github.refs")
	if relayed["requestId"] == "b" || relayed["machine"] != nil || len(relayed["refs"].([]any)) != 2 {
		t.Fatalf("relayed: %v", relayed)
	}
	item := map[string]any{
		"kind": "issue", "title": "カード", "url": "https://github.com/4rtofl/Gasho.Epic/issues/1156", "state": "open",
		"draft": false, "author": map[string]any{"login": "4rna-y", "avatarUrl": "https://avatars.githubusercontent.com/u/1", "bot": false},
		"createdAt": "2026-12-20T00:00:00Z", "labels": []any{"beta"}, "comments": float64(0),
		"subIssues": map[string]any{"completed": float64(0), "total": float64(3)},
	}
	answer := []any{
		map[string]any{"owner": "4rtofl", "repo": "Gasho.Epic", "number": float64(1156), "item": item},
		map[string]any{"owner": "4rtofl", "repo": "Gasho.Hub", "number": float64(9999), "item": nil},
	}
	daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": map[string]any{"ok": true, "githubRefs": answer}})
	r := browser.next("command.result")
	if r["requestId"] != "b" || r["machine"] != machine || !reflect.DeepEqual(r["result"].(map[string]any)["githubRefs"], answer) {
		t.Fatalf("result: %v", r)
	}
	// Why gh could not read them goes back too.
	ask["requestId"] = "c"
	browser.send(ask)
	relayed = daemon.next("github.refs")
	daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": map[string]any{"ok": false, "error": "gh にログインしていません。", "githubError": "gh-auth"}})
	if r := browser.next("command.result"); r["requestId"] != "c" || r["result"].(map[string]any)["githubError"] != "gh-auth" {
		t.Fatalf("error: %v", r)
	}
	// Only a read: no operation is recorded.
	browser.notSent("event")
}

// 4rtofl/Gasho.Epic#2117 / 4rtofl/Gasho.Hub#448 conditions 1, 2, 3, 4: github.refs.resolve is relayed to a
// gasho-daemon that says canResolveGitHubRefs, refused for an older one or invalid inputs, only copies the flag to
// MachineInfo when true, and does not record an operation.
func TestBareGitHubRefNumbersAreResolvedWithTheWorkingServersHaiku(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.169.0")

	ask := map[string]any{
		"type":       "github.refs.resolve",
		"requestId":  "a",
		"machine":    machine,
		"sessionId":  "s1",
		"messageKey": "m1",
		"text":       "#123 と #1",
		"numbers":    []any{float64(123), float64(1)},
		"defaultRepo": map[string]any{
			"owner": "4rtofl",
			"repo":  "Gasho.Epic",
		},
		"repos": []any{
			map[string]any{"owner": "4rtofl", "repo": "Gasho.GPUI"},
		},
		"context": []any{
			map[string]any{"role": "user", "text": "Gasho.GPUI の話"},
		},
	}
	// Condition 3: older gasho-daemon without canResolveGitHubRefs is refused before relaying.
	browser.send(ask)
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != "この working server の gasho-daemon は古いため、文脈から GitHub のリポジトリを推定できません。gasho-daemon を更新してください。" {
		t.Fatalf("older: %v", r)
	}

	// Condition 4: canResolveGitHubRefs is copied to MachineInfo only when true.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canResolveGitHubRefs": false})
	if m := browser.next("machine")["machine"].(map[string]any); m["canResolveGitHubRefs"] != nil {
		t.Fatalf("false capability copied: %v", m)
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canResolveGitHubRefs": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canResolveGitHubRefs"] != true {
		t.Fatalf("capabilities: %v", m)
	}

	// Condition 2: invalid input is refused before relaying.
	browser.send(map[string]any{
		"type":       "github.refs.resolve",
		"requestId":  "x",
		"machine":    machine,
		"sessionId":  "s1",
		"messageKey": "m1",
		"text":       "#123",
		"numbers":    []any{},
	})
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != "文脈推定の指定が正しくありません。" {
		t.Fatalf("wrong: %v", r)
	}

	// Condition 1: valid request is relayed and its answer goes back as-is.
	ask["requestId"] = "b"
	browser.send(ask)
	relayed := daemon.next("github.refs.resolve")
	if relayed["requestId"] == "b" || relayed["machine"] != nil || relayed["sessionId"] != "s1" || len(relayed["numbers"].([]any)) != 2 {
		t.Fatalf("relayed: %v", relayed)
	}
	resolved := []any{
		map[string]any{"number": float64(123), "repo": map[string]any{"owner": "4rtofl", "repo": "Gasho.GPUI"}},
		map[string]any{"number": float64(1), "repo": nil},
	}
	daemon.send(map[string]any{
		"type":      "command.result",
		"requestId": relayed["requestId"],
		"result":    map[string]any{"ok": true, "resolvedGitHubRefs": resolved},
	})
	r := browser.next("command.result")
	if r["requestId"] != "b" || r["machine"] != machine || !reflect.DeepEqual(r["result"].(map[string]any)["resolvedGitHubRefs"], resolved) {
		t.Fatalf("result: %v", r)
	}
	// Only a read: no operation is recorded.
	browser.notSent("event")
}

func TestTranscriptAppendsGoToThePagesThatShowTheConversation(t *testing.T) {
	h := start(t)
	machine, daemon, a, cookie := h.registered("1.0.0")
	b, old := h.browserOf(cookie), h.browserOf(cookie)
	watch := func(p *peer, sessions ...string) {
		list := []any{}
		for _, s := range sessions {
			list = append(list, map[string]any{"machine": machine, "sessionId": s})
		}
		p.send(map[string]any{"type": "transcript.watch", "sessions": list})
	}
	added := func(session string) {
		daemon.send(map[string]any{"type": "transcript.append", "sessionId": session, "entries": []any{map[string]any{"uuid": "u", "role": "assistant", "blocks": []any{}}}})
	}
	got := func(p *peer, session string) {
		t.Helper()
		if m := p.next("transcript.append"); m["machine"] != machine || m["sessionId"] != session || len(m["entries"].([]any)) != 1 {
			t.Fatalf("transcript.append: %v", m)
		}
	}

	// A shows x, B the home screen.
	watch(a, "x")
	watch(b)
	a.notSent("transcript.append")
	b.notSent("transcript.append")
	added("x")
	got(a, "x")
	got(old, "x")
	b.notSent("transcript.append")
	// What no page shows reaches the older screen only.
	added("y")
	got(old, "y")
	a.notSent("transcript.append")
	b.notSent("transcript.append")

	// A list that is not one is not taken.
	a.send(map[string]any{"type": "transcript.watch", "sessions": "x"})
	a.send(map[string]any{"type": "transcript.watch", "sessions": []any{map[string]any{"machine": machine}}})
	a.notSent("transcript.append")
	added("x")
	got(a, "x")
	got(old, "x")

	// A closed x.
	watch(a)
	a.notSent("transcript.append")
	added("x")
	got(old, "x")
	a.notSent("transcript.append")

	// Connected again, as after gasho-hub restarted: everything, until the page says again what it shows.
	a.c.CloseNow()
	again := h.browserOf(cookie)
	added("y")
	got(again, "y")
	got(old, "y")
	watch(again, "x")
	again.notSent("transcript.append")
	added("y")
	got(old, "y")
	again.notSent("transcript.append")
	added("x")
	got(again, "x")
}

// A session at work is told with when its work started and the tokens it had written then (work), the same to every
// browser and through waiting for an answer and a restart of gasho-hub, until its work ends. docs/sessions.md.
func TestASessionAtWorkIsToldWhenItsWorkStartedAndItsTokensThen(t *testing.T) {
	h := start(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	cookie := strings.Split(headers.Get("Set-Cookie"), ";")[0]
	var daemon, browser *peer
	connect := func() {
		t.Helper()
		browser, _ = h.dial("/ws/client", http.Header{"Cookie": {cookie}})
		browser.next("snapshot")
		daemon, _ = h.dial("/ws/daemon", nil)
		daemon.send(map[string]any{"type": "hello", "machineId": m["deviceId"], "token": m["token"], "daemonVersion": "1.10.0"})
		daemon.next("welcome")
		browser.next("machine")
	}
	connect()
	session := func(id, status string, output any, more ...any) map[string]any {
		s := map[string]any{"sessionId": id, "cwd": "/x", "status": status}
		if output != nil {
			s["tokens"] = map[string]any{"input": 1, "output": output, "cacheWrite": 0, "cacheRead": 0}
		}
		for i := 0; i+1 < len(more); i += 2 {
			s[more[i].(string)] = more[i+1]
		}
		return s
	}
	told := func(m map[string]any) map[string]map[string]any {
		got := map[string]map[string]any{}
		for _, s := range m["sessions"].([]any) {
			s := s.(map[string]any)
			w, _ := s["work"].(map[string]any)
			got[s["sessionId"].(string)] = w
		}
		return got
	}
	send := func(list ...any) map[string]map[string]any {
		t.Helper()
		daemon.send(map[string]any{"type": "sessions", "sessions": list})
		return told(browser.next("machine")["machine"].(map[string]any))
	}
	codex := []any{"agent", "codex"}

	// Out of work: no work. Into it: from now, with the tokens written so far; without tokens (Claude Code's not
	// counted yet) none, and Codex's (none reported yet) from none.
	work := send(session("s1", "idle", 100), session("s2", "idle", nil), session("s3", "idle", nil, codex...))
	if work["s1"] != nil || work["s2"] != nil || work["s3"] != nil {
		t.Fatalf("idle: %v", work)
	}
	before := float64(time.Now().UnixMilli())
	work = send(session("s1", "busy", 100), session("s2", "busy", nil), session("s3", "busy", nil, codex...))
	started := work["s1"]["startedAt"]
	if f, _ := started.(float64); f < before || work["s1"]["outputTokens"] != float64(100) {
		t.Fatalf("busy: %v", work["s1"])
	}
	if _, ok := work["s2"]["outputTokens"]; ok || work["s2"]["startedAt"] == nil {
		t.Fatalf("busy without tokens: %v", work["s2"])
	}
	if work["s3"]["outputTokens"] != float64(0) {
		t.Fatalf("busy, Codex: %v", work["s3"])
	}

	// The tokens and the waiting are the same work; tokens that come later are not its count's start. A browser that
	// connects then is told the same.
	time.Sleep(5 * time.Millisecond)
	send(session("s1", "busy", 180), session("s2", "busy", 20), session("s3", "busy", 7, codex...))
	work = send(session("s1", "waiting", 200), session("s2", "busy", 30), session("s3", "busy", 9, codex...))
	if work["s1"]["startedAt"] != started || work["s1"]["outputTokens"] != float64(100) || work["s3"]["outputTokens"] != float64(0) {
		t.Fatalf("waiting: %v", work)
	}
	if _, ok := work["s2"]["outputTokens"]; ok {
		t.Fatalf("tokens that came later: %v", work["s2"])
	}
	later, _ := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if got := told(later.next("snapshot")["machines"].([]any)[0].(map[string]any)); got["s1"]["startedAt"] != started || got["s1"]["outputTokens"] != float64(100) {
		t.Fatalf("snapshot: %v", got)
	}

	// Through a restart of gasho-hub, from the list kept in hub.db, and on as the working server tells it again.
	h.restart()
	connect()
	work = send(session("s1", "busy", 250), session("s2", "idle", 40), session("s3", "busy", 12, codex...))
	if work["s1"]["startedAt"] != started || work["s1"]["outputTokens"] != float64(100) {
		t.Fatalf("after a restart: %v", work["s1"])
	}

	// Its end takes it away; the next work starts anew.
	if work["s2"] != nil {
		t.Fatalf("ended: %v", work["s2"])
	}
	work = send(session("s1", "idle", 260), session("s2", "busy", 40), session("s3", "busy", 12, codex...))
	if work["s1"] != nil || work["s2"]["outputTokens"] != float64(40) {
		t.Fatalf("ended, and started: %v", work)
	}
	time.Sleep(5 * time.Millisecond)
	work = send(session("s1", "busy", 260), session("s2", "busy", 40), session("s3", "busy", 12, codex...))
	if work["s1"]["startedAt"] == started || work["s1"]["outputTokens"] != float64(260) {
		t.Fatalf("the next work: %v", work["s1"])
	}
}

// The automations of a working server (4rtofl/Gasho.Hub#114, docs/automations.md): its gasho-daemon's list reaches the
// browsers in MachineInfo, a browser pauses one and reads what they started through the gasho-daemon that has them,
// and a gasho-daemon that does not say it answers them is not asked.
func TestTheAutomationsOfAWorkingServerAreListedPausedAndTheirRunsRead(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.registered("1.51.0")

	browser.send(map[string]any{"type": "automation.set", "requestId": "a", "machine": machine, "id": "a1", "enabled": false})
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != "この working server の gasho-daemon は古いため、自動処理を扱えません。gasho-daemon を更新してください。" {
		t.Fatalf("too old: %v", r)
	}

	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canAutomations": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canAutomations"] != true {
		t.Fatalf("machine: %v", m)
	}
	review := map[string]any{"id": "a1", "name": "triage", "enabled": true, "createdAt": 1, "activeSince": 1, "prompt": "/auto-review-triage {number}",
		"trigger": map[string]any{"type": "review", "repo": "o/r", "body": "判定: ❌ Reject"}, "folder": map[string]any{"type": "worktree"}}
	// One of an event gasho-hub does not know of (a session that stopped; 4rtofl/Gasho.Epic#1251) is passed as it is.
	answer := map[string]any{"id": "a3", "name": "answer", "enabled": true, "createdAt": 1, "activeSince": 1, "prompt": "{session}",
		"trigger": map[string]any{"type": "session", "in": "/w/epic", "state": "ended", "body": "❓"}, "folder": map[string]any{"type": "worktree"}}
	daemon.send(map[string]any{"type": "automations", "automations": []any{review, answer, "not one", map[string]any{"name": "no id"}}})
	got, _ := json.Marshal(browser.next("machine")["machine"].(map[string]any)["automations"])
	want, _ := json.Marshal([]any{review, answer})
	if string(got) != string(want) {
		t.Fatalf("automations: %s", got)
	}
	// A browser that connects later has them in its snapshot.
	later, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	ms := later.next("snapshot")["machines"].([]any)
	if got, _ := json.Marshal(ms[0].(map[string]any)["automations"]); string(got) != string(want) {
		t.Fatalf("snapshot: %s", got)
	}

	// Pausing is checked, recorded with the automation's name, relayed and answered; the new list follows.
	browser.send(map[string]any{"type": "automation.set", "requestId": "b", "machine": machine, "id": "a1"})
	if r := browser.next("command.result"); r["requestId"] != "b" || r["result"].(map[string]any)["error"] != "止めるか再開するかの指定が正しくありません。" {
		t.Fatalf("wrong: %v", r)
	}
	browser.send(map[string]any{"type": "automation.set", "requestId": "c", "machine": machine, "id": "a1", "enabled": false})
	if e := browser.next("event")["event"].(map[string]any); e["event"] != "Gasho:automation.set" || !strings.HasPrefix(e["summary"].(string), "[pause] triage (a1) (by ") {
		t.Fatalf("audit: %v", e)
	}
	set := daemon.next("automation.set")
	if set["id"] != "a1" || set["enabled"] != false || set["requestId"] == "c" {
		t.Fatalf("relayed: %v", set)
	}
	paused := map[string]any{}
	for k, v := range review {
		paused[k] = v
	}
	paused["enabled"] = false
	daemon.send(map[string]any{"type": "automations", "automations": []any{paused}})
	if a := browser.next("machine")["machine"].(map[string]any)["automations"].([]any)[0].(map[string]any); a["enabled"] != false {
		t.Fatalf("paused: %v", a)
	}
	daemon.send(map[string]any{"type": "command.result", "requestId": set["requestId"], "result": map[string]any{"ok": true}})
	if r := browser.next("command.result"); r["requestId"] != "c" || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("result: %v", r)
	}

	// The runs are read through the gasho-daemon, and not written in the operations log.
	browser.send(map[string]any{"type": "automation.runs", "requestId": "d", "machine": machine, "id": "a1", "limit": 501})
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != "記録の数の指定が正しくありません。" {
		t.Fatalf("limit: %v", r)
	}
	browser.send(map[string]any{"type": "automation.runs", "requestId": "e", "machine": machine, "id": "a1", "limit": 20})
	runs := daemon.next("automation.runs")
	if runs["id"] != "a1" || runs["limit"] != float64(20) {
		t.Fatalf("relayed: %v", runs)
	}
	run := map[string]any{"id": "r1", "automationId": "a1", "name": "triage", "at": 5, "sessionId": "s1",
		"event": map[string]any{"kind": "review", "at": 4, "repo": "o/r", "number": 12, "state": "commented"}}
	stopped := map[string]any{"id": "r2", "automationId": "a3", "name": "answer", "at": 7, "sessionId": "s3",
		"event": map[string]any{"kind": "session", "at": 6, "state": "question", "title": "#241 直す", "sessionId": "s2", "cwd": "/w/epic/1"}}
	daemon.send(map[string]any{"type": "command.result", "requestId": runs["requestId"], "result": map[string]any{"ok": true, "automationRuns": []any{stopped, run}}})
	r := browser.next("command.result")
	got, _ = json.Marshal(r["result"].(map[string]any)["automationRuns"])
	want, _ = json.Marshal([]any{stopped, run})
	if r["requestId"] != "e" || string(got) != string(want) {
		t.Fatalf("runs: %v", r)
	}
	browser.notSent("event")
}

// The Reactions (4rtofl/Gasho.Epic#823, docs/automations.md): a browser makes one, renames it or changes its emoji,
// removes it, runs it now and has its conversation started again, through a gasho-daemon that says canReactions; what
// is wrong is answered without being relayed, an older gasho-daemon is not asked, and the runs it tells as they are
// added and filled in reach the browsers.
func TestReactionsAreMadeChangedRemovedRunAndTheirRunsTold(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.51.0")
	result := func(id string) map[string]any {
		t.Helper()
		r := browser.next("command.result")
		if r["requestId"] != id {
			t.Fatalf("result of %s: %v", id, r)
		}
		return r["result"].(map[string]any)
	}

	// A gasho-daemon that answers only automation.set and automation.runs is not sent the others (were they relayed,
	// the gasho-daemon would find them before those below, named "old").
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canAutomations": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canAutomations"] != true || m["canReactions"] != nil {
		t.Fatalf("machine: %v", m)
	}
	tooOld := "この working server の gasho-daemon は古いため、Reactions を扱えません。gasho-daemon を更新してください。"
	for i, c := range []map[string]any{
		{"type": "automation.create", "name": "old"}, {"type": "automation.edit", "id": "old", "name": "old"},
		{"type": "automation.remove", "id": "old"}, {"type": "automation.run", "id": "old"}, {"type": "automation.chat", "id": "old"},
	} {
		c["requestId"], c["machine"] = "old"+strconv.Itoa(i), machine
		browser.send(c)
		if r := result("old" + strconv.Itoa(i)); r["error"] != tooOld {
			t.Fatalf("%s too old: %v", c["type"], r)
		}
	}

	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canAutomations": true, "canReactions": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canReactions"] != true {
		t.Fatalf("machine: %v", m)
	}

	// Made: a wrong name is answered at once; a right one is recorded and relayed, and the gasho-daemon answers with
	// the Reaction and its conversation's session.
	browser.send(map[string]any{"type": "automation.create", "requestId": "a", "machine": machine, "name": " ", "emoji": "🔧"})
	if r := result("a"); r["error"] != "名前は 1〜80 文字で入れてください。" {
		t.Fatalf("wrong name: %v", r)
	}
	browser.send(map[string]any{"type": "automation.create", "requestId": "b", "machine": machine, "name": "ci-fix", "emoji": "🔧🔧"})
	if r := result("b"); r["error"] != "絵文字の指定が正しくありません。" {
		t.Fatalf("wrong emoji: %v", r)
	}
	browser.send(map[string]any{"type": "automation.create", "requestId": "c", "machine": machine, "name": "ci-fix", "emoji": "🔧"})
	if e := browser.next("event")["event"].(map[string]any); e["event"] != "Gasho:automation.create" || !strings.HasPrefix(e["summary"].(string), "[create] ci-fix [emoji: 🔧] (by ") {
		t.Fatalf("audit: %v", e)
	}
	create := daemon.next("automation.create")
	if create["name"] != "ci-fix" || create["emoji"] != "🔧" || create["requestId"] == "c" {
		t.Fatalf("relayed: %v", create)
	}
	draft := map[string]any{"id": "a2", "name": "ci-fix", "emoji": "🔧", "draft": true, "enabled": false, "createdAt": 1, "activeSince": 1, "chatSessionId": "s9"}
	daemon.send(map[string]any{"type": "automations", "automations": []any{draft}})
	got, _ := json.Marshal(browser.next("machine")["machine"].(map[string]any)["automations"])
	if want, _ := json.Marshal([]any{draft}); string(got) != string(want) {
		t.Fatalf("draft: %s", got)
	}
	daemon.send(map[string]any{"type": "command.result", "requestId": create["requestId"], "result": map[string]any{"ok": true, "automationId": "a2", "sessionId": "s9"}})
	if r := result("c"); r["ok"] != true || r["automationId"] != "a2" || r["sessionId"] != "s9" {
		t.Fatalf("made: %v", r)
	}
	// Its conversation's session says the Reaction it is of.
	chat := map[string]any{"sessionId": "s9", "cwd": "/home/rg", "status": "idle", "managed": true, "automationId": "a2"}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{chat}})
	if s := browser.next("machine")["machine"].(map[string]any)["sessions"].([]any)[0].(map[string]any); s["automationId"] != "a2" {
		t.Fatalf("session: %v", s)
	}

	// Renamed, and the emoji taken away with null: recorded with the name it had.
	browser.send(map[string]any{"type": "automation.edit", "requestId": "d", "machine": machine, "id": "a2", "name": "ci", "emoji": nil})
	if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "[edit] ci-fix (a2) [name: ci] [emoji: none] (by ") {
		t.Fatalf("audit: %v", e)
	}
	edit := daemon.next("automation.edit")
	if emoji, has := edit["emoji"]; edit["id"] != "a2" || edit["name"] != "ci" || !has || emoji != nil {
		t.Fatalf("relayed: %v", edit)
	}
	daemon.send(map[string]any{"type": "command.result", "requestId": edit["requestId"], "result": map[string]any{"ok": true}})
	if r := result("d"); r["ok"] != true {
		t.Fatalf("edited: %v", r)
	}

	// Run now, its conversation started again and removed: each recorded and relayed, and the answer comes back.
	for _, c := range []struct{ typ, summary string }{
		{"automation.run", "[run] ci-fix (a2)"}, {"automation.chat", "[chat] ci-fix (a2)"}, {"automation.remove", "[remove] ci-fix (a2)"},
	} {
		browser.send(map[string]any{"type": c.typ, "requestId": c.typ, "machine": machine})
		if r := result(c.typ); r["error"] != "自動処理の指定が正しくありません。" {
			t.Fatalf("%s without an id: %v", c.typ, r)
		}
		browser.send(map[string]any{"type": c.typ, "requestId": c.typ, "machine": machine, "id": "a2"})
		if e := browser.next("event")["event"].(map[string]any); e["event"] != "Gasho:"+c.typ || !strings.HasPrefix(e["summary"].(string), c.summary+" (by ") {
			t.Fatalf("audit: %v", e)
		}
		relayed := daemon.next(c.typ)
		if relayed["id"] != "a2" {
			t.Fatalf("relayed: %v", relayed)
		}
		answer := map[string]any{"ok": true}
		if c.typ != "automation.remove" {
			answer["sessionId"] = "s10"
		}
		daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": answer})
		if r := result(c.typ); r["ok"] != true || r["sessionId"] != answer["sessionId"] {
			t.Fatalf("%s: %v", c.typ, r)
		}
	}

	// A run told as it is added or filled in goes to every browser with its working server, not kept; a summary longer
	// than 4000 is cut there, and what is not a run is not told.
	run := map[string]any{"id": "r1", "automationId": "a2", "name": "ci-fix", "at": 5, "sessionId": "s1", "finishedAt": 9,
		"summary": strings.Repeat("あ", 4001), "event": map[string]any{"kind": "manual", "at": 5}}
	daemon.send(map[string]any{"type": "automationRun", "run": run})
	told := browser.next("automationRun")
	r := told["run"].(map[string]any)
	if told["machine"] != machine || r["id"] != "r1" || r["finishedAt"] != float64(9) || r["summary"] != strings.Repeat("あ", 4000) || r["event"].(map[string]any)["kind"] != "manual" {
		t.Fatalf("run: %v", told)
	}
	// Of a session that stopped: with that session, and its folder.
	event := map[string]any{"kind": "session", "at": 6, "state": "ended", "title": "#241 直す", "sessionId": "s2", "cwd": "/w/epic/1"}
	daemon.send(map[string]any{"type": "automationRun", "run": map[string]any{"id": "r4", "automationId": "a2", "name": "ci-fix", "at": 7, "event": event}})
	got, _ = json.Marshal(browser.next("automationRun")["run"].(map[string]any)["event"])
	if want, _ := json.Marshal(event); string(got) != string(want) {
		t.Fatalf("event: %s", got)
	}
	daemon.send(map[string]any{"type": "automationRun", "run": map[string]any{"id": "r2"}})
	daemon.send(map[string]any{"type": "automationRun", "run": "r3"})
	browser.notSent("automationRun")
}
