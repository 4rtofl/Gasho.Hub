// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// withPlugins starts the relay with two plugins: shell, with the permission terminal, and plain, without it.
func withPlugins(t *testing.T) *hubT {
	t.Helper()
	dir := t.TempDir()
	for id, extra := range map[string]string{"shell": `,"permissions":["terminal"]`, "plain": ""} {
		folder := filepath.Join(dir, "plugins", id)
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := `{"id":"` + id + `","name":"` + strings.ToUpper(id[:1]) + id[1:] + `","version":"1.0.0","api":"1.22","wasm":{"api":"2.0","daemon":"daemon.wasm"}` + extra + `}`
		for name, data := range map[string]string{"gasho-plugin.json": manifest, "daemon.wasm": "\x00asm"} {
			if err := os.WriteFile(filepath.Join(folder, name), []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	registry := plugins.NewRegistry(filepath.Join(dir, "plugins"), filepath.Join(dir, "cache"))
	registry.Scan()
	for _, id := range []string{"shell", "plain"} {
		if e, ok := registry.Get(id); !ok || e.Revision == nil {
			t.Fatalf("plugin %s: %+v", id, e)
		}
	}
	return startWith(t, relay.Sources{Plugins: registry})
}

// browserOf is another browser's page, with the cookie of a registered one.
func (h *hubT) browserOf(cookie string) *peer {
	h.t.Helper()
	b, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		h.t.Fatal(err)
	}
	b.next("snapshot")
	return b
}

// open opens a terminal of the session s1 from a browser, through to the working server: its id.
func open(t *testing.T, machine string, browser, daemon *peer, rid string) string {
	t.Helper()
	browser.send(map[string]any{"type": "terminal.open", "requestId": rid, "plugin": "shell", "machine": machine, "sessionId": "s1", "cols": 80, "rows": 24})
	o := daemon.next("terminal.open")
	id, _ := o["terminal"].(string)
	if id == "" || o["sessionId"] != "s1" || o["cols"] != float64(80) || o["rows"] != float64(24) {
		t.Fatalf("terminal.open: %v", o)
	}
	daemon.send(map[string]any{"type": "terminal.opened", "terminal": id})
	if r := browser.next("terminal.opened"); r["requestId"] != rid || r["terminal"] != id || r["machine"] != machine || r["error"] != nil {
		t.Fatalf("terminal.opened: %v", r)
	}
	return id
}

// event is the browser's next event of the operations log of the name.
func event(t *testing.T, p *peer, name string) map[string]any {
	t.Helper()
	for {
		if e := p.next("event")["event"].(map[string]any); e["event"] == name {
			return e
		}
	}
}

// nothingBefore reads a browser's messages up to its next pong: none of them is of the type.
func nothingBefore(t *testing.T, p *peer, typ string) {
	t.Helper()
	p.send(map[string]any{"type": "ping"})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		_, data, err := p.c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		_ = json.Unmarshal(data, &m)
		switch m["type"] {
		case typ:
			t.Fatalf("got %v", m)
		case "pong":
			return
		}
	}
}

func TestTerminalsGoOnlyToTheBrowsersThatOpenedThem(t *testing.T) {
	h := withPlugins(t)
	machine, daemon, a, cookie := h.registered("1.0.0")
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{map[string]any{"sessionId": "s1", "cwd": "/home/rg/repos/Bobert", "status": "idle", "managed": true}}})
	a.next("machine")
	openFrom := func(p *peer, rid, plugin string) map[string]any {
		p.send(map[string]any{"type": "terminal.open", "requestId": rid, "plugin": plugin, "machine": machine, "sessionId": "s1", "cols": 80, "rows": 24})
		return p.next("terminal.opened")
	}

	// A gasho-daemon that does not say it has terminals is to be updated.
	if r := openFrom(a, "old", "shell"); r["requestId"] != "old" || r["error"] != "この working server の gasho-daemon は古いため、ターミナルを開けません。gasho-daemon を更新してください。" {
		t.Fatalf("old daemon: %v", r)
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canTerminal": true})
	if m := a.next("machine")["machine"].(map[string]any); m["canTerminal"] != true {
		t.Fatalf("canTerminal: %v", m)
	}
	// A plugin without the permission terminal, or none, cannot open one.
	if r := openFrom(a, "plain", "plain"); r["error"] != "Plain には、ターミナルを開く権限（terminal）がありません。" {
		t.Fatalf("plain: %v", r)
	}
	if r := openFrom(a, "none", "nope"); r["error"] != "このプラグインはありません。" {
		t.Fatalf("none: %v", r)
	}
	a.send(map[string]any{"type": "terminal.open", "requestId": "big", "plugin": "shell", "machine": machine, "sessionId": "s1", "cols": 80, "rows": 1000})
	if r := a.next("terminal.opened"); !strings.HasPrefix(r["error"].(string), "端末の大きさは") {
		t.Fatalf("size: %v", r)
	}

	// Opened: recorded, and relayed with an id of the relay's; two browsers have one each, a third none.
	b, c := h.browserOf(cookie), h.browserOf(cookie)
	a.send(map[string]any{"type": "terminal.open", "requestId": "a1", "plugin": "shell", "machine": machine, "sessionId": "s1", "cols": 80, "rows": 24})
	if e := event(t, a, "Gasho:terminal.open"); !strings.HasPrefix(e["summary"].(string), "Shell：/home/rg/repos/Bobert (by ") {
		t.Fatalf("audit: %v", e)
	}
	o := daemon.next("terminal.open")
	ta := o["terminal"].(string)
	daemon.send(map[string]any{"type": "terminal.opened", "terminal": ta})
	if r := a.next("terminal.opened"); r["requestId"] != "a1" || r["terminal"] != ta {
		t.Fatalf("opened: %v", r)
	}
	tb := open(t, machine, b, daemon, "b1")
	if ta == tb {
		t.Fatal("one id for two opens")
	}
	daemon.send(map[string]any{"type": "terminal.output", "terminal": tb, "data": "\x1b[2Jb", "reset": true})
	daemon.send(map[string]any{"type": "terminal.output", "terminal": ta, "data": "\x1b[2Ja", "reset": true})
	if out := a.next("terminal.output"); out["terminal"] != ta || out["data"] != "\x1b[2Ja" || out["reset"] != true {
		t.Fatalf("a's output: %v", out)
	}
	if out := b.next("terminal.output"); out["terminal"] != tb || out["data"] != "\x1b[2Jb" {
		t.Fatalf("b's output: %v", out)
	}
	nothingBefore(t, c, "terminal.output")
	nothingBefore(t, a, "terminal.output")

	// Keys and sizes go to the working server from the browser that opened the terminal only; keys are not recorded.
	b.send(map[string]any{"type": "terminal.input", "terminal": ta, "data": "not b's"})
	a.send(map[string]any{"type": "terminal.input", "terminal": ta, "data": "secret-password\r"})
	if in := daemon.next("terminal.input"); in["terminal"] != ta || in["data"] != "secret-password\r" {
		t.Fatalf("input: %v", in)
	}
	b.send(map[string]any{"type": "terminal.input", "terminal": tb, "data": "ls\t"})
	if in := daemon.next("terminal.input"); in["terminal"] != tb || in["data"] != "ls\t" {
		t.Fatalf("b's input: %v", in)
	}
	a.send(map[string]any{"type": "terminal.resize", "terminal": ta, "cols": 0, "rows": 24})
	a.send(map[string]any{"type": "terminal.resize", "terminal": ta, "cols": 100, "rows": 30})
	if r := daemon.next("terminal.resize"); r["terminal"] != ta || r["cols"] != float64(100) || r["rows"] != float64(30) {
		t.Fatalf("resize: %v", r)
	}
	if n, err := db.SelectOne[int64](h.ctx, "SELECT COUNT(*) FROM events WHERE data LIKE '%secret%' OR data LIKE '%ls\t%'"); err != nil || n != 0 {
		t.Fatalf("keys recorded: %d %v", n, err)
	}

	// Closed: recorded; the shell goes on, and nothing more comes to the browser.
	a.send(map[string]any{"type": "terminal.close", "terminal": ta})
	event(t, a, "Gasho:terminal.close")
	if cl := daemon.next("terminal.close"); cl["terminal"] != ta {
		t.Fatalf("close: %v", cl)
	}
	daemon.send(map[string]any{"type": "terminal.output", "terminal": ta, "data": "late"})
	nothingBefore(t, a, "terminal.output")

	// Ended: recorded; gasho-daemon says it exited.
	b.send(map[string]any{"type": "terminal.end", "terminal": tb})
	event(t, b, "Gasho:terminal.end")
	daemon.next("terminal.end")
	daemon.send(map[string]any{"type": "terminal.exit", "terminal": tb, "code": 0})
	if x := b.next("terminal.exit"); x["terminal"] != tb || x["code"] != float64(0) {
		t.Fatalf("exit: %v", x)
	}

	// A plugin disabled can open none, and its terminals close.
	tc := open(t, machine, c, daemon, "c1")
	a.send(map[string]any{"type": "plugin.enable", "requestId": "off", "plugin": "shell", "enabled": false})
	if x := c.next("terminal.exit"); x["terminal"] != tc || x["error"] != "Shell は無効になっています。" {
		t.Fatalf("disabled: %v", x)
	}
	if cl := daemon.next("terminal.close"); cl["terminal"] != tc {
		t.Fatalf("disabled close: %v", cl)
	}
	if r := openFrom(c, "c2", "shell"); r["error"] != "Shell は無効になっています。" {
		t.Fatalf("open disabled: %v", r)
	}
	// Enabled again before another page opens one: what two connections send is not taken in a fixed order, so its
	// answer is waited for (not the answer to "off", still unread).
	a.send(map[string]any{"type": "plugin.enable", "requestId": "on", "plugin": "shell", "enabled": true})
	for a.next("plugin.result")["requestId"] != "on" {
	}

	// A page that goes closes its terminals; a working server that goes ends them.
	tc = open(t, machine, c, daemon, "c3")
	c.c.Close(websocket.StatusNormalClosure, "")
	if cl := daemon.next("terminal.close"); cl["terminal"] != tc {
		t.Fatalf("page gone: %v", cl)
	}
	ta = open(t, machine, a, daemon, "a2")
	daemon.c.Close(websocket.StatusNormalClosure, "")
	if x := a.next("terminal.exit"); x["terminal"] != ta || x["error"] != "working server との接続が切れました。" {
		t.Fatalf("daemon gone: %v", x)
	}
}

// A browser that does not keep up with a terminal's output loses some of it, and is drawn the screen again once it
// has caught up; meanwhile the relay goes on for every other browser.
func TestATerminalsOutputHoldsUpNothingElse(t *testing.T) {
	h := withPlugins(t)
	machine, daemon, slow, cookie := h.registered("1.0.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canTerminal": true})
	slow.next("machine")
	id := open(t, machine, slow, daemon, "s")
	fast := h.browserOf(cookie)

	// The slow browser reads nothing while gasho-daemon sends 24 MB of output.
	chunk := strings.Repeat("y\r\n", 64<<10/3)
	flooded := make(chan error, 1)
	go func() {
		msg, _ := json.Marshal(map[string]any{"type": "terminal.output", "terminal": id, "data": chunk})
		for range 384 {
			if err := daemon.c.Write(context.Background(), websocket.MessageText, msg); err != nil {
				flooded <- err
				return
			}
		}
		flooded <- nil
	}()
	// Meanwhile another working server's session is relayed to the other browser, and it is answered, at once.
	_, _, other := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "mac"}, nil)
	second, err := h.dial("/ws/daemon", nil)
	if err != nil {
		t.Fatal(err)
	}
	second.send(map[string]any{"type": "hello", "machineId": other["deviceId"], "token": other["token"], "daemonVersion": "1.0.0"})
	second.next("welcome")
	var slowest time.Duration
	rounds := 0
	for done := false; !done; {
		select {
		case err := <-flooded:
			if err != nil {
				t.Fatal(err)
			}
			done = true
		default:
		}
		start := time.Now()
		second.send(map[string]any{"type": "transcript.append", "sessionId": "s2", "entries": []any{}})
		fast.next("transcript.append")
		fast.send(map[string]any{"type": "ping"})
		fast.next("pong")
		slowest = max(slowest, time.Since(start))
		rounds++
	}
	t.Logf("the slowest: %v (%d rounds)", slowest, rounds)
	if slowest > 300*time.Millisecond {
		t.Fatalf("the relay was held up %v", slowest)
	}

	// Once the slow browser reads what it was sent, gasho-daemon is asked to draw the terminal again, and what it
	// draws reaches the browser.
	got := make(chan map[string]any, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for {
			_, data, err := slow.c.Read(ctx)
			if err != nil {
				got <- nil
				return
			}
			var m map[string]any
			_ = json.Unmarshal(data, &m)
			if m["type"] == "terminal.output" && m["reset"] == true {
				got <- m
				return
			}
		}
	}()
	if r := daemon.next("terminal.redraw"); r["terminal"] != id {
		t.Fatalf("redraw: %v", r)
	}
	daemon.send(map[string]any{"type": "terminal.output", "terminal": id, "data": "screen", "reset": true})
	if m := <-got; m == nil || m["data"] != "screen" {
		t.Fatalf("drawn again: %v", m)
	}
}

// slowLine is a connection that hands on what it reads at rate bytes a second.
type slowLine struct {
	net.Conn
	rate int
	due  time.Time
}

func (l *slowLine) Read(p []byte) (int, error) {
	n, err := l.Conn.Read(p)
	if now := time.Now(); l.due.Before(now) {
		l.due = now
	}
	l.due = l.due.Add(time.Duration(n) * time.Second / time.Duration(l.rate))
	time.Sleep(time.Until(l.due))
	return n, err
}

// slowBrowserOf is browserOf over a line of rate bytes a second, with little more than what it read taken by the
// system: on Linux, it would take some MB of what the relay writes, and leave the relay little still to write.
func (h *hubT) slowBrowserOf(cookie string, rate int) *peer {
	h.t.Helper()
	s := httptest.NewUnstartedServer(h.handler)
	s.Config.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		if err := c.(*net.TCPConn).SetWriteBuffer(64 << 10); err != nil {
			h.t.Error(err)
		}
		return ctx
	}
	s.Start()
	h.t.Cleanup(s.Close)
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		if err := c.(*net.TCPConn).SetReadBuffer(64 << 10); err != nil {
			return nil, err
		}
		return &slowLine{Conn: c, rate: rate}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(s.URL, "http")+"/ws/client", &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": {cookie}},
		HTTPClient: &http.Client{Transport: &http.Transport{DialContext: dial}},
	})
	if err != nil {
		h.t.Fatal(err)
	}
	c.SetReadLimit(64 << 20)
	h.t.Cleanup(func() { c.CloseNow() })
	b := &peer{h.t, c}
	b.next("snapshot")
	return b
}

// A screen far over 1 MiB (1,000 lines, each word of its own color) reaches a browser of 2 MB a second whole, drawn
// once, and so does what is typed while it is on its way (4rtofl/Gasho.Epic#1607).
func TestALargeScreenReachesASlowBrowserDrawnOnce(t *testing.T) {
	h := withPlugins(t)
	machine, daemon, browser, cookie := h.registered("1.0.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canTerminal": true})
	browser.next("machine")
	slow := h.slowBrowserOf(cookie, 2_000_000)
	id := open(t, machine, slow, daemon, "s")

	var words strings.Builder
	for i := 0; words.Len() < 2_100_000; i++ {
		fmt.Fprintf(&words, "\x1b[38;2;%d;%d;%dmword ", i%256, i/256%256, i%7)
	}
	// Sent as gasho-daemon sends it: in pieces of 64 KB, the last one shorter.
	want, sent := words.String(), 0
	for rest := want; rest != ""; {
		n := min(len(rest), 64<<10)
		msg := map[string]any{"type": "terminal.output", "terminal": id, "data": rest[:n]}
		if sent == 0 {
			msg["reset"] = true
		}
		b, _ := json.Marshal(msg)
		sent += len(b)
		if err := daemon.c.Write(context.Background(), websocket.MessageText, b); err != nil {
			t.Fatal(err)
		}
		rest = rest[n:]
	}
	for _, key := range []string{"$ ", "l", "s"} {
		daemon.send(map[string]any{"type": "terminal.output", "terminal": id, "data": key})
		want += key
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	var got strings.Builder
	for got.Len() < len(want) {
		_, data, err := slow.c.Read(ctx)
		if err != nil {
			t.Fatalf("%d of %d bytes of the screen came: %v", got.Len(), len(want), err)
		}
		var m struct {
			Type, Data string
			Reset      bool
		}
		_ = json.Unmarshal(data, &m)
		if m.Type != "terminal.output" {
			continue
		}
		if m.Reset != (got.Len() == 0) {
			t.Fatalf("reset %v after %d bytes", m.Reset, got.Len())
		}
		got.WriteString(m.Data)
	}
	t.Logf("%d bytes of messages in %v", sent, time.Since(start))
	if got.String() != want {
		t.Fatal("not the screen that was sent")
	}
}

// Output that goes on after the screen was drawn is dropped over 1 MiB not written, as before: the room a large screen
// has is not for it. The browser reads none of 7 MiB, less than that room, and is drawn the screen again.
func TestOutputAfterTheScreenHasNotTheRoomOfAScreen(t *testing.T) {
	h := withPlugins(t)
	machine, daemon, browser, cookie := h.registered("1.0.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canTerminal": true})
	browser.next("machine")
	slow := h.slowBrowserOf(cookie, 50_000_000)
	id := open(t, machine, slow, daemon, "s")

	daemon.send(map[string]any{"type": "terminal.output", "terminal": id, "data": "$ yes\r\n", "reset": true})
	flow := strings.Repeat("y", 64<<10)
	for range 7 << 20 / len(flow) {
		daemon.send(map[string]any{"type": "terminal.output", "terminal": id, "data": flow})
	}
	// All of it was taken before the browser reads.
	daemon.send(map[string]any{"type": "transcript.append", "sessionId": "s1", "entries": []any{}})
	browser.next("transcript.append")
	go func() {
		for {
			if _, _, err := slow.c.Read(context.Background()); err != nil {
				return
			}
		}
	}()
	if r := daemon.next("terminal.redraw"); r["terminal"] != id {
		t.Fatalf("redraw: %v", r)
	}
}
