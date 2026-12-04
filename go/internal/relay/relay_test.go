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
}

func start(t *testing.T) *hubT {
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
	h, err := relay.New(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(serve.Handler(a, &ws.Relay{Serve: h.Serve}, &files.Files{WebDist: dir}))
	t.Cleanup(s.Close)
	return &hubT{t, s.URL, ctx}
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

// next is the next message of the type.
func (p *peer) next(typ string) map[string]any {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		_, data, err := p.c.Read(ctx)
		if err != nil {
			p.t.Fatalf("waiting for %s: %v", typ, err)
		}
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			p.t.Fatal(err)
		}
		if m["type"] == typ {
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
	// Not Secure behind a proxy yet (pair in package app).
	status, headers, b := h.post("/api/pair", map[string]any{"code": code, "kind": "browser", "name": "iPhone"}, map[string]string{"X-Forwarded-Proto": "https"})
	cookie := headers.Get("Set-Cookie")
	if status != 201 || b["token"] != nil || !regexp.MustCompile(`^gasho_device=[0-9a-f-]{36}\.[A-Za-z0-9_-]{43}; Path=/; HttpOnly; SameSite=Strict; Max-Age=34560000$`).MatchString(cookie) {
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
