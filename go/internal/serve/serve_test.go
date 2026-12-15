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

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/files"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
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

// server is the handler of `start` on a temporary hub.db, with gasho-web on 7740 and the relay's Serve given.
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
	s := httptest.NewServer(Handler(a, relay, &files.Files{WebPort: 7740}))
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

// gasho-web serves the screen (4rtofl/Gasho.Epic#4): a browser that opens the Gasho server is shown a link to it, on
// the host name it opened the Gasho server with; it is not redirected. A file of the screen asked for by a page of
// before is not found.
func TestABrowserThatOpensTheGashoServerIsShownWhereGashoWebIs(t *testing.T) {
	s, _ := server(t, nil)
	for _, c := range []struct{ path, host, link string }{
		{"/", "", "http://127.0.0.1:7740/"},
		{"/sessions/x", "gasho.example:7742", "http://gasho.example:7740/"},
		{"/", "gasho.example", "http://gasho.example:7740/"},
		{"/ws/client", "[::1]:7742", "http://[::1]:7740/"},
	} {
		a := ask(t, "GET", s.URL+c.path, map[string]string{"Host": c.host})
		if a.status != 200 || a.headers.Get("Content-Type") != "text/html; charset=utf-8" || a.headers.Get("Cache-Control") != "no-store" ||
			!strings.Contains(a.body, `<a href="`+c.link+`">`) || !strings.Contains(a.body, "gasho-web に移りました") {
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

func dial(t *testing.T, url string, headers http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http"), &websocket.DialOptions{HTTPHeader: headers})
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
