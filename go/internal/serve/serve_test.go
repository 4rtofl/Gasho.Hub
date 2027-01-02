// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/files"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/netallow"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
	"github.com/4rtofl/Gasho.Hub/go/internal/timers"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
	"github.com/4rtofl/Gasho.Hub/go/internal/webport"
	"github.com/4rtofl/Gasho.Hub/go/internal/ws"
)

// apps/hub/test/service.test.ts:186 (4rtofl/Gasho.Legacy 3cbef57): a port counts as in use while something
// listens on it.
func TestAPortCountsAsInUseWhileSomethingListensOnIt(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := held.Addr().(*net.TCPAddr).Port
	// Not a failure of a version on trial: the service tries again.
	_, err = Bind("127.0.0.1", port)
	if !errors.Is(err, ErrPortInUse) {
		t.Fatalf("the port in use was not said as such: %v", err)
	}
	if want := "port " + strconv.Itoa(port) + " on 127.0.0.1 is in use (another Gasho server?); trying again later"; err.Error() != want {
		t.Fatalf("%q, want %q", err, want)
	}
	held.Close()
	l, err := Bind("127.0.0.1", port)
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
}

// A program that has 0.0.0.0 for IPv4 alone (gasho-web, on 7740) has the port of gasho-hub on 0.0.0.0 too, though
// macOS would let [::] open beside it (#31).
func TestAPortHeldForIPv4AloneCountsAsInUse(t *testing.T) {
	held, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	port := held.Addr().(*net.TCPAddr).Port
	if l, err := Bind("0.0.0.0", port); !errors.Is(err, ErrPortInUse) {
		if l != nil {
			l.Close()
		}
		t.Fatalf("the port held for IPv4 alone was not said as in use: %v", err)
	}
}

// server is the handler of `start` on a temporary hub.db, with the relay's Serve given.
func server(t *testing.T, serve ws.Serve) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	a, err := app.New(filepath.Join(dir, "data", "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	if _, err := app.Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	relay := &ws.Relay{Serve: serve}
	s := httptest.NewServer(Handler(a, relay, &files.Files{HubURL: func(host string) string { return (webport.Settings{}).HubURL(host, 7742) }}))
	t.Cleanup(s.Close)
	return s, dir
}

type answer struct {
	status  int
	headers http.Header
	body    string
}

func ask(t *testing.T, method, url string, headers map[string]string) answer {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	// net/http sends req.Host, not a Host header.
	if host := headers["Host"]; host != "" {
		req.Host = host
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return answer{res.StatusCode, res.Header, string(body)}
}

func TestTheAPIAnswersHealthWithItsVersionAndNotFoundForTheRest(t *testing.T) {
	s, _ := server(t, nil)
	a := ask(t, "GET", s.URL+"/api/health", nil)
	if a.status != 200 || a.headers.Get("Content-Type") != "application/json; charset=utf-8" || a.headers.Get("Cache-Control") != "no-store" {
		t.Fatalf("%+v", a)
	}
	var health map[string]any
	if err := json.Unmarshal([]byte(a.body), &health); err != nil || health["ok"] != true || health["version"] != version.Version {
		t.Fatalf("%s (%v)", a.body, err)
	}
	for _, c := range []struct{ method, path string }{{"POST", "/api/health"}, {"GET", "/api/nothing-here"}, {"DELETE", "/api/x/y"}} {
		a := ask(t, c.method, s.URL+c.path, nil)
		if a.status != 404 || strings.TrimSpace(a.body) != `{"error":"not found"}` {
			t.Errorf("%s %s: %+v", c.method, c.path, a)
		}
	}
	// The global middleware is gone: any host name is served, and no header is added.
	a = ask(t, "GET", s.URL+"/api/health", map[string]string{"Host": "gasho.example"})
	if a.status != 200 || a.headers.Get("X-Frame-Options") != "" || a.headers.Get("X-Content-Type-Options") != "" {
		t.Fatalf("another host: %+v", a)
	}
}

// The screen is the app's (4rtofl/Gasho.Epic#1020): a browser that opens the Gasho server is shown how to get it, with
// the Gasho server's URL on the host name it opened it with. A file of the screen asked for by a page of before is not
// found.
func TestABrowserThatOpensTheGashoServerIsShownHowToGetTheApp(t *testing.T) {
	s, _ := server(t, nil)
	for _, c := range []struct{ path, host, hub string }{
		{"/", "", "http://127.0.0.1:7742"},
		{"/sessions/x", "gasho.example:7742", "http://gasho.example:7742"},
		{"/ws/client", "[::1]:7742", "http://[::1]:7742"},
	} {
		a := ask(t, "GET", s.URL+c.path, map[string]string{"Host": c.host})
		if a.status != 200 || a.headers.Get("Content-Type") != "text/html; charset=utf-8" || a.headers.Get("Cache-Control") != "no-store" ||
			!strings.Contains(a.body, "<code>"+c.hub+"</code>") || !strings.Contains(a.body, "Gasho Canary") {
			t.Errorf("%s (%s): %+v", c.path, c.host, a)
		}
	}
	if a := ask(t, "HEAD", s.URL+"/", nil); a.status != 200 || a.body != "" {
		t.Errorf("HEAD: %+v", a)
	}
	for _, path := range []string{"/assets/index-AbCd1234.js", "/sw.js", "/manifest.webmanifest", "/index.html"} {
		if a := ask(t, "GET", s.URL+path, nil); a.status != 404 || a.body != "not found" {
			t.Errorf("%s: %+v", path, a)
		}
	}
	if a := ask(t, "POST", s.URL+"/", nil); a.status != 405 {
		t.Errorf("POST: %+v", a)
	}
	// A plugin's files are for registered browsers only.
	if a := ask(t, "GET", s.URL+"/plugins/x/0123456789abcdef/web.js", nil); a.status != 401 || a.body != "this browser is not registered" {
		t.Errorf("a plugin's file: %+v", a)
	}
}

// What gasho-hub answers on gasho-web's port, once it has it: where the Gasho server is and the guide, to the networks
// allowed alone.
func TestOnGashoWebsPortThereAreOnlyTheWellKnownPathAndTheGuide(t *testing.T) {
	hubURL := func(host string) string { return (webport.Settings{}).HubURL(host, 7742) }
	allowed := func(nets string) string {
		list, err := netallow.New(netallow.ParseNets(nets))
		if err != nil {
			t.Fatal(err)
		}
		s := httptest.NewServer(OnWebPort(list, hubURL))
		t.Cleanup(s.Close)
		return s.URL
	}
	url := allowed("127.0.0.0/8")
	if a := ask(t, "GET", url+webport.WellKnownPath, map[string]string{"Host": "gasho.example:7740"}); a.status != 200 || strings.TrimSpace(a.body) != `{"hub":"http://gasho.example:7742"}` {
		t.Errorf("%+v", a)
	}
	if a := ask(t, "GET", url+"/", nil); a.status != 200 || !strings.Contains(a.body, "Gasho Canary") {
		t.Errorf("%+v", a)
	}
	for _, path := range []string{"/api/health", "/ws/daemon", "/plugins/x/0123456789abcdef/web.js"} {
		if a := ask(t, "GET", url+path, nil); a.status != 404 {
			t.Errorf("%s: %+v", path, a)
		}
	}
	refused := allowed("10.0.0.0/8")
	for _, path := range []string{"/", webport.WellKnownPath} {
		if a := ask(t, "GET", refused+path, nil); a.status != 403 || a.body != "forbidden" {
			t.Errorf("%s from a network not allowed: %+v", path, a)
		}
	}
}

func dial(t *testing.T, url string, headers http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http"), &websocket.DialOptions{HTTPHeader: headers})
	if err == nil {
		// A screen reads what the relay sends whatever its size (a snapshot, with the Beta features' list, is over the
		// 32 KiB a connection reads by default).
		conn.SetReadLimit(ws.MaxMessage)
	}
	return conn, res, err
}

func TestTheRelayTakesConnectionsOnItsTwoPaths(t *testing.T) {
	kinds := make(chan ws.Kind, 2)
	s, _ := server(t, func(ctx context.Context, conn *websocket.Conn, kind ws.Kind, r *http.Request) {
		kinds <- kind
		ws.Hold(ctx, conn, kind, r)
	})
	for path, want := range map[string]ws.Kind{"/ws/daemon": ws.Daemon, "/ws/client": ws.Client} {
		conn, _, err := dial(t, s.URL+path, nil)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if got := <-kinds; got != want {
			t.Errorf("%s: kind %v", path, got)
		}
		conn.Close(websocket.StatusNormalClosure, "")
	}
	// The browser's page must be of this server; a working server's gasho-daemon sends no Origin.
	host := strings.TrimPrefix(s.URL, "http://")
	if conn, _, err := dial(t, s.URL+"/ws/client", http.Header{"Origin": {"http://" + host}}); err != nil {
		t.Fatalf("same origin: %v", err)
	} else {
		conn.Close(websocket.StatusNormalClosure, "")
	}
	for path, origin := range map[string]string{"/ws/client": "http://evil.example", "/ws/nothing-here": ""} {
		h := http.Header{}
		if origin != "" {
			h.Set("Origin", origin)
		}
		_, res, err := dial(t, s.URL+path, h)
		if err == nil || res == nil || res.StatusCode != 403 {
			t.Errorf("%s (Origin %q): %v %v", path, origin, res, err)
		}
	}
}

// The largest message of the TypeScript gasho-hub (16 MB), text and binary, both ways; one byte more is refused.
func TestMessagesUpTo16MBPassBothWays(t *testing.T) {
	s, _ := server(t, func(ctx context.Context, conn *websocket.Conn, _ ws.Kind, _ *http.Request) {
		for {
			kind, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if err := conn.Write(ctx, kind, data); err != nil {
				return
			}
		}
	})
	conn, _, err := dial(t, s.URL+"/ws/daemon", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(ws.MaxMessage + 1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, kind := range []websocket.MessageType{websocket.MessageText, websocket.MessageBinary} {
		big := bytes.Repeat([]byte("a"), ws.MaxMessage)
		if err := conn.Write(ctx, kind, big); err != nil {
			t.Fatal(err)
		}
		got, data, err := conn.Read(ctx)
		if err != nil || got != kind || !bytes.Equal(data, big) {
			t.Fatalf("%v: %v %v, %d bytes", kind, got, err, len(data))
		}
	}
	if err := conn.Write(ctx, websocket.MessageBinary, make([]byte, ws.MaxMessage+1)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := conn.Read(ctx); websocket.CloseStatus(err) != websocket.StatusMessageTooBig {
		t.Fatalf("one byte more: %v", err)
	}
}

func TestStoppingEndsTheConnections(t *testing.T) {
	relayCtx, stop := context.WithCancel(context.Background())
	relay := &ws.Relay{Context: relayCtx}
	s := httptest.NewServer(relay)
	defer s.Close()
	conn, _, err := dial(t, s.URL+"/ws/daemon", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	stop()
	deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := relay.Wait(deadline); err != nil {
		t.Fatalf("the connection did not end: %v", err)
	}
	if _, _, err := conn.Read(deadline); err == nil {
		t.Fatal("the connection is still open")
	}
}

// What the relay writes to hub.db as a gasho-daemon's connection ends (its sessions with their latest tokens, and when
// it was last seen) is there once the Gasho server has stopped, hub.db closed as Start closes it: the relay takes what
// its connections left before (4rtofl/Gasho.Hub#269). Nothing more is sent to the browsers meanwhile, and the stop
// takes far less than its timeout.
func TestWhatTheRelayWritesAsItsConnectionsEndIsKeptWhenTheServerStops(t *testing.T) {
	dbFile := filepath.Join(t.TempDir(), "hub.db")
	application, err := app.New(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Migrate(context.Background(), application); err != nil {
		t.Fatal(err)
	}
	appCtx := application.Context(context.Background())
	hub, err := relay.New(appCtx, relay.Sources{})
	if err != nil {
		t.Fatal(err)
	}
	relayCtx, stopRelay := context.WithCancel(context.Background())
	defer stopRelay()
	r := &ws.Relay{Serve: hub.Serve, Context: relayCtx}
	server := &http.Server{Handler: Handler(application, r, &files.Files{HubURL: func(host string) string { return (webport.Settings{}).HubURL(host, 7742) }})}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(listener) }()
	url := "http://" + listener.Addr().String()

	pair := func(kind string) (map[string]any, http.Header) {
		t.Helper()
		p, err := store.CreatePairingCode(appCtx, "", "cli", time.Now().UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]any{"code": p.Code, "kind": kind, "name": kind})
		res, err := http.Post(url+"/api/pair", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var m map[string]any
		if err := json.NewDecoder(res.Body).Decode(&m); err != nil || res.StatusCode != http.StatusCreated {
			t.Fatalf("pair %s: %d %v %v", kind, res.StatusCode, m, err)
		}
		return m, res.Header
	}
	machine, _ := pair("machine")
	_, headers := pair("browser")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	next := func(c *websocket.Conn, typ string) map[string]any {
		t.Helper()
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				t.Fatalf("waiting for %s: %v", typ, err)
			}
			var m map[string]any
			if err := json.Unmarshal(data, &m); err != nil {
				t.Fatal(err)
			}
			if m["type"] == typ {
				return m
			}
		}
	}
	send := func(c *websocket.Conn, m map[string]any) {
		t.Helper()
		b, _ := json.Marshal(m)
		if err := c.Write(ctx, websocket.MessageText, b); err != nil {
			t.Fatal(err)
		}
	}
	browser, _, err := dial(t, url+"/ws/client", http.Header{"Cookie": {strings.Split(headers.Get("Set-Cookie"), ";")[0]}})
	if err != nil {
		t.Fatal(err)
	}
	defer browser.CloseNow()
	// A browser reads a snapshot of any size (the list of the Beta features alone is tens of KB).
	browser.SetReadLimit(ws.MaxMessage + 1)
	next(browser, "snapshot")
	daemon, _, err := dial(t, url+"/ws/daemon", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer daemon.CloseNow()
	send(daemon, map[string]any{"type": "hello", "machineId": machine["deviceId"], "token": machine["token"], "daemonVersion": "1.40.0"})
	next(daemon, "welcome")
	next(browser, "machine")
	session := func(tokens int) map[string]any {
		return map[string]any{"type": "sessions", "sessions": []any{map[string]any{"sessionId": "s1", "cwd": "/x", "status": "busy",
			"tokens": map[string]any{"input": tokens}, "tokenHours": []any{[]any{0, map[string]any{"input": tokens}}}}}}
	}
	// A new session is written at once; its tokens alone are not, until the gasho-daemon goes away.
	send(daemon, session(1))
	next(browser, "machine")
	send(daemon, session(2))
	next(browser, "machine")
	// All the browser was sent so far is read.
	send(browser, map[string]any{"type": "ping"})
	next(browser, "pong")
	before := time.Now().UnixMilli()

	var log bytes.Buffer
	restore := hublog.WriteTo(&log)
	started := time.Now()
	err = stop(application, server, func() {
		hub.Stop()
		stopRelay()
	}, r, hub.Wait, timers.Start(appCtx, hublog.Slog(), hublog.Crash))
	took := time.Since(started)
	restore()
	if err != nil {
		t.Fatal(err)
	}
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}
	timeout := application.Config().Server.ShutdownTimeout
	if !strings.Contains(log.String(), "stopped\n") || strings.Contains(log.String(), "still in progress") || took >= timeout {
		t.Fatalf("stopped in %s (timeout %s): %s", took, timeout, log.String())
	}
	t.Logf("stopped in %s (timeout %s)", took, timeout)
	// The browser was sent nothing after the stop: not the working server going offline.
	for {
		_, data, err := browser.Read(ctx)
		if err != nil {
			break
		}
		t.Fatalf("sent after the stop: %s", data)
	}

	again, err := app.New(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	kept, err := db.SelectOne[struct {
		LastSeen int64  `db:"last_seen"`
		Sessions string `db:"sessions"`
	}](again.Context(context.Background()), "SELECT last_seen, sessions FROM machines WHERE id = ?", machine["deviceId"])
	if err != nil || !strings.Contains(kept.Sessions, `"input":2`) || kept.LastSeen < before {
		t.Fatalf("kept: %+v %v (stopped after %d)", kept, err, before)
	}
}
