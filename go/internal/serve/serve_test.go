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
	"os"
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

// apps/hub/test/service.test.ts:186 (4rtofl/Gasho 3cbef57): a port counts as in use while something listens on it.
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

// server is the handler of `start` on a temporary hub.db and screen, with the relay's Serve given.
func server(t *testing.T, serve ws.Serve) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	web := filepath.Join(dir, "web")
	if err := os.MkdirAll(filepath.Join(web, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"index.html":                 "<!doctype html>",
		"assets/index-AbCd1234.js":   "console.log(1)",
		"sw.js":                      "",
		"manifest.webmanifest":       "{}",
		"assets/clip.mp3":            "0123456789",
		"assets/nested/deep/file.js": "x",
	} {
		file := filepath.Join(web, name)
		_ = os.MkdirAll(filepath.Dir(file), 0o755)
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, err := app.New(filepath.Join(dir, "data", "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	if _, err := app.Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	relay := &ws.Relay{Serve: serve}
	s := httptest.NewServer(Handler(a, relay, &files.Files{WebDist: web}))
	t.Cleanup(s.Close)
	return s, web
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

// server.test.ts:190 (4rtofl/Gasho 3cbef57): only the hashed files under assets/ are cached for good; the browser asks
// again for the others, and never keeps the Service Worker; a path the screen routes itself gets index.html.
func TestTheFilesOfTheScreen(t *testing.T) {
	s, web := server(t, nil)
	for _, c := range []struct{ path, cache, typ, body string }{
		{"/assets/index-AbCd1234.js", "public, max-age=31536000, immutable", "text/javascript; charset=utf-8", "console.log(1)"},
		{"/manifest.webmanifest", "no-cache", "application/manifest+json", "{}"},
		{"/sw.js", "no-store", "text/javascript; charset=utf-8", ""},
		{"/sessions/x", "no-cache", "text/html; charset=utf-8", "<!doctype html>"},
		{"/", "no-cache", "text/html; charset=utf-8", "<!doctype html>"},
		{"/assets", "no-cache", "text/html; charset=utf-8", "<!doctype html>"},
		{"/ws/client", "no-cache", "text/html; charset=utf-8", "<!doctype html>"},
		{"/a%20b", "no-cache", "text/html; charset=utf-8", "<!doctype html>"},
	} {
		a := ask(t, "GET", s.URL+c.path, nil)
		if a.status != 200 || a.headers.Get("Cache-Control") != c.cache || a.headers.Get("Content-Type") != c.typ || a.body != c.body {
			t.Errorf("%s: %+v", c.path, a)
		}
		// What the TypeScript gasho-hub answers to a request without Range stays as it was.
		if a.headers.Get("Accept-Ranges") != "" || a.headers.Get("Last-Modified") != "" {
			t.Errorf("%s: headers %v", c.path, a.headers)
		}
	}
	if a := ask(t, "GET", s.URL+"/%E0%A4", nil); a.status != 400 || a.body != "bad request" {
		t.Errorf("a path that is not decoded: %+v", a)
	}
	if a := ask(t, "GET", s.URL+"/%2e%2e/%2e%2e/etc/passwd", nil); a.status != 403 || a.body != "" {
		t.Errorf("a path out of the screen: %+v", a)
	}
	// A plugin's files are for registered browsers only.
	if a := ask(t, "GET", s.URL+"/plugins/x/0123456789abcdef/web.js", nil); a.status != 401 || a.body != "this browser is not registered" {
		t.Errorf("a plugin's file: %+v", a)
	}
	if os.Getuid() != 0 {
		locked := filepath.Join(web, "locked.txt")
		if err := os.WriteFile(locked, nil, 0); err != nil {
			t.Fatal(err)
		}
		if a := ask(t, "GET", s.URL+"/locked.txt", nil); a.status != 500 || a.body != "internal error" || a.headers.Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Errorf("a file found but not opened: %+v", a)
		}
	}
	if err := os.Remove(filepath.Join(web, "index.html")); err != nil {
		t.Fatal(err)
	}
	if a := ask(t, "GET", s.URL+"/sessions/x", nil); a.status != 503 || a.body != "gasho-web is not built yet (npm run web:build)" {
		t.Errorf("no screen: %+v", a)
	}
}

func TestAFileIsSentInPartsForARange(t *testing.T) {
	s, _ := server(t, nil)
	a := ask(t, "GET", s.URL+"/assets/clip.mp3", map[string]string{"Range": "bytes=2-5"})
	if a.status != 206 || a.body != "2345" || a.headers.Get("Content-Range") != "bytes 2-5/10" ||
		a.headers.Get("Accept-Ranges") != "bytes" || a.headers.Get("Content-Type") != "audio/mpeg" ||
		a.headers.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("%+v", a)
	}
	if a := ask(t, "GET", s.URL+"/assets/clip.mp3", map[string]string{"Range": "bytes=-3"}); a.status != 206 || a.body != "789" {
		t.Fatalf("the last bytes: %+v", a)
	}
	if a := ask(t, "GET", s.URL+"/assets/clip.mp3", map[string]string{"Range": "bytes=20-"}); a.status != 416 || a.headers.Get("Content-Range") != "bytes */10" {
		t.Fatalf("out of the file: %+v", a)
	}
	if a := ask(t, "HEAD", s.URL+"/assets/clip.mp3", nil); a.status != 200 || a.headers.Get("Content-Length") != "10" || a.body != "" {
		t.Fatalf("HEAD: %+v", a)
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
