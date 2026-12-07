package relay_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/files"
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
}

func start(t *testing.T) *hubT {
	t.Helper()
	return startWith(t, relay.Sources{})
}

// startWith is start with what the relay hands on from other features.
func startWith(t *testing.T, src relay.Sources) *hubT {
	t.Helper()
	dir := t.TempDir()
	a, err := app.New(filepath.Join(dir, "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	if _, err := app.Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	ctx := a.Context(context.Background())
	h, err := relay.New(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(serve.Handler(a, &ws.Relay{Serve: h.Serve}, &files.Files{WebPort: 7740}))
	t.Cleanup(s.Close)
	return &hubT{t, s.URL, ctx, h}
}

func (h *hubT) code() string {
	h.t.Helper()
	p, err := store.CreatePairingCode(h.ctx, "cli", time.Now().UnixMilli())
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

// next is the next message of one of the types.
func (p *peer) next(types ...string) map[string]any {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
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
		if typ, _ := m["type"].(string); slices.Contains(types, typ) {
			return m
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
		{map[string]any{"code": h.code(), "kind": "robot", "name": "b"}, nil, 400, "kind must be browser or machine"},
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

	// A hook is kept and reaches the browser with its machine.
	daemon.send(map[string]any{"type": "hook", "event": map[string]any{"sessionId": "s1", "event": "PreToolUse", "at": 1765000000000, "toolName": "Bash"}})
	event := browser.next("event")["event"].(map[string]any)
	if event["machine"] != machine || event["toolName"] != "Bash" {
		t.Fatalf("event: %v", event)
	}
	if n, err := db.SelectOne[int64](h.ctx, "SELECT count(*) FROM events WHERE at = 1765000000000"); err != nil || n != 1 {
		t.Fatalf("events kept: %d %v", n, err)
	}

	// transcript.get to the working server, and its page back, 15 MB included.
	big := strings.Repeat("a", 15<<20)
	browser.send(map[string]any{"type": "transcript.get", "machine": machine, "sessionId": "s1", "limit": 9999, "before": 10})
	get := daemon.next("transcript.get")
	if get["limit"] != float64(500) || get["before"] != float64(10) || get["sessionId"] != "s1" || get["requestId"] == nil {
		t.Fatalf("transcript.get: %v", get)
	}
	daemon.send(map[string]any{"type": "transcript.page", "requestId": get["requestId"], "sessionId": "s1", "entries": []any{big}, "start": 0, "total": 1})
	page := browser.next("transcript.page")
	if page["machine"] != machine || page["requestId"] != nil || page["entries"].([]any)[0] != big {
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
	for _, table := range []string{"machines", "devices", "events", "notifications", "token_days"} {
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

	// Once a write works again (another page connects), browsers hear that it is over.
	h.failWrites(false)
	if _, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}}); err != nil {
		t.Fatal(err)
	}
	if s := browser.next("server")["server"].(map[string]any); s["dbWriteFailed"] != nil {
		t.Fatalf("server: %v", s)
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
