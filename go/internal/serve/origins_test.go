// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/channel"
	"github.com/4rtofl/Gasho.Hub/go/internal/files"
	"github.com/4rtofl/Gasho.Hub/go/internal/origins"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
	"github.com/4rtofl/Gasho.Hub/go/internal/ws"
)

// webPort is gasho-web's port in these tests: the screen is served there, gasho-hub on httptest's port.
const webPort = 17740

// screenOnAnotherPort is gasho-hub as start serves it with gasho-web on webPort and one origin added: the API, the
// relay, the plugins' files (one plugin, "p") and the media (a stand-in that answers "media").
func screenOnAnotherPort(t *testing.T) (s *httptest.Server, ctx context.Context) {
	t.Helper()
	dir := t.TempDir()
	plugin := filepath.Join(dir, "plugin", "web.js")
	for file, body := range map[string]string{plugin: "export default 1"} {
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
	ctx = a.Context(context.Background())
	policy := origins.Policy{WebPort: webPort, Extra: []string{"https://gasho.example:8443"}}
	app.AllowOrigins(policy)
	t.Cleanup(func() { app.AllowOrigins(origins.Policy{}) })
	f := &files.Files{
		WebPort:    webPort,
		Registered: func(r *http.Request) (bool, error) { return registeredBrowser(ctx, r) },
		PluginFile: func(id, _, rel string) (string, bool) { return plugin, id == "p" && rel == "web.js" },
	}
	screen := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/media/") {
			if ok, _ := registeredBrowser(ctx, r); !ok {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte("media"))
			return
		}
		f.ServeHTTP(w, r)
	})
	s = httptest.NewServer(Handler(a, &ws.Relay{Permits: policy.Permits}, Shared(screen, policy)))
	t.Cleanup(s.Close)
	return s, ctx
}

// pairFrom registers a browser from a page of origin, and gives its cookie. A page of another origin gets the CORS
// headers; gasho-hub's own does not.
func pairFrom(t *testing.T, s *httptest.Server, ctx context.Context, origin string) string {
	t.Helper()
	code, err := store.CreatePairingCode(ctx, "cli", auth.NowMs())
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("POST", s.URL+"/api/pair", strings.NewReader(`{"kind":"browser","name":"web","code":"`+code.Code+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	cors := origin
	if origin == s.URL {
		cors = ""
	}
	if res.StatusCode != 201 || res.Header.Get("Access-Control-Allow-Origin") != cors || (cors != "") != (res.Header.Get("Access-Control-Allow-Credentials") == "true") {
		t.Fatalf("pair from %s: %d %v", origin, res.StatusCode, res.Header)
	}
	// SameSite=Strict is by site (the host name), not by port: a page of gasho-web, of the same host name, sends it.
	cookie := res.Header.Get("Set-Cookie")
	if !strings.Contains(cookie, "SameSite=Strict") || !strings.Contains(cookie, "HttpOnly") || !strings.Contains(cookie, "Path=/") {
		t.Fatalf("cookie: %s", cookie)
	}
	name, _, _ := strings.Cut(cookie, ";")
	return name
}

func TestAScreenOnAnotherPortOfTheSameHostLogsInAndUsesTheAPIAndTheRelay(t *testing.T) {
	s, ctx := screenOnAnotherPort(t)
	webOrigin := "http://127.0.0.1:" + "17740"
	cookie := pairFrom(t, s, ctx, webOrigin)

	// The preflight of a change with credentials.
	pre := ask(t, "OPTIONS", s.URL+"/api/devices", map[string]string{
		"Origin": webOrigin, "Access-Control-Request-Method": "PATCH", "Access-Control-Request-Headers": "content-type",
	})
	if pre.status/100 != 2 || pre.headers.Get("Access-Control-Allow-Origin") != webOrigin ||
		pre.headers.Get("Access-Control-Allow-Credentials") != "true" || !strings.Contains(pre.headers.Get("Access-Control-Allow-Methods"), "PATCH") {
		t.Fatalf("preflight: %+v", pre)
	}

	me := ask(t, "GET", s.URL+"/api/me", map[string]string{"Origin": webOrigin, "Cookie": cookie})
	if me.status != 200 || me.headers.Get("Access-Control-Allow-Origin") != webOrigin || me.headers.Get("Access-Control-Allow-Credentials") != "true" ||
		!strings.Contains(strings.Join(me.headers.Values("Vary"), ","), "Origin") {
		t.Fatalf("/api/me: %+v", me)
	}
	// A change from gasho-web's page is let through as one from gasho-hub's own (checkSameOrigin).
	req, _ := http.NewRequest("POST", s.URL+"/api/pairing-codes", strings.NewReader("{}"))
	req.Header.Set("Origin", webOrigin)
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 201 {
		t.Fatalf("/api/pairing-codes: %d", res.StatusCode)
	}

	conn, _, err := dial(t, s.URL+"/ws/client", http.Header{"Origin": {webOrigin}, "Cookie": {cookie}})
	if err != nil {
		t.Fatalf("/ws/client: %v", err)
	}
	conn.Close(websocket.StatusNormalClosure, "")

	for _, path := range []string{"/plugins/p/h/web.js", "/media/s1/a.png"} {
		a := ask(t, "GET", s.URL+path, map[string]string{"Origin": webOrigin, "Cookie": cookie})
		if a.status != 200 || a.headers.Get("Access-Control-Allow-Origin") != webOrigin || a.headers.Get("Access-Control-Allow-Credentials") != "true" {
			t.Errorf("%s: %+v", path, a)
		}
	}
	// The origin added in hub.env, as gasho-web's.
	added := "https://gasho.example:8443"
	if a := ask(t, "GET", s.URL+"/api/me", map[string]string{"Origin": added, "Cookie": cookie}); a.status != 200 || a.headers.Get("Access-Control-Allow-Origin") != added {
		t.Errorf("added origin: %+v", a)
	}
}

func TestAPageOfAnOriginNotAllowedIsRefusedWithCredentials(t *testing.T) {
	s, ctx := screenOnAnotherPort(t)
	cookie := pairFrom(t, s, ctx, "http://127.0.0.1:17740")
	for _, origin := range []string{
		"http://evil.example",
		"http://127.0.0.1:8080",      // another port of the same host
		"http://localhost:17740",     // gasho-web's port of another host name
		"https://gasho.example:8444", // not the one added
		"null",
	} {
		for _, path := range []string{"/api/me", "/plugins/p/h/web.js", "/media/s1/a.png"} {
			a := ask(t, "GET", s.URL+path, map[string]string{"Origin": origin, "Cookie": cookie})
			if a.status != 403 || a.headers.Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("%s from %s: %+v", path, origin, a)
			}
		}
		// Without credentials it is answered, but without the CORS headers: the browser does not let the page read it.
		if a := ask(t, "GET", s.URL+"/api/health", map[string]string{"Origin": origin}); a.status != 200 || a.headers.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("/api/health from %s: %+v", origin, a)
		}
		if a := ask(t, "OPTIONS", s.URL+"/api/me", map[string]string{"Origin": origin, "Access-Control-Request-Method": "GET"}); a.headers.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("preflight from %s: %+v", origin, a)
		}
		if _, res, err := dial(t, s.URL+"/ws/client", http.Header{"Origin": {origin}, "Cookie": {cookie}}); err == nil || res == nil || res.StatusCode != 403 {
			t.Errorf("/ws/client from %s: %v %v", origin, res, err)
		}
	}
	// /ws/daemon does not look at Origin, as before.
	conn, _, err := dial(t, s.URL+"/ws/daemon", http.Header{"Origin": {"http://evil.example"}})
	if err != nil {
		t.Fatalf("/ws/daemon: %v", err)
	}
	conn.Close(websocket.StatusNormalClosure, "")
}

// What is served now keeps working: gasho-hub's own screen (its own origin), the Vite dev server's proxy
// (GASHO_HUB_DEV: it passes the page's Host and Origin on, both the dev server's), and the E2E tests (the built screen
// served by gasho-hub itself).
func TestTheScreensServedNowKeepWorking(t *testing.T) {
	s, ctx := screenOnAnotherPort(t)
	own := s.URL
	cookie := pairFrom(t, s, ctx, own)
	vite := map[string]string{"Host": "localhost:5173", "Origin": "http://localhost:5173", "Cookie": cookie}
	for _, headers := range []map[string]string{{"Origin": own, "Cookie": cookie}, vite} {
		for _, path := range []string{"/api/me", "/plugins/p/h/web.js"} {
			if a := ask(t, "GET", s.URL+path, headers); a.status != 200 || a.headers.Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("%s (%v): %+v", path, headers, a)
			}
		}
		h := http.Header{}
		for k, v := range headers {
			if k != "Host" {
				h.Set(k, v)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(s.URL, "http")+"/ws/client", &websocket.DialOptions{HTTPHeader: h, Host: headers["Host"]})
		cancel()
		if err != nil {
			t.Fatalf("/ws/client (%v): %v", headers, err)
		}
		conn.Close(websocket.StatusNormalClosure, "")
	}
	// The screen's own files are not shared with other origins.
	if a := ask(t, "GET", s.URL+"/", map[string]string{"Origin": "http://127.0.0.1:17740"}); a.status != 200 || a.headers.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("/: %+v", a)
	}
}

func TestHealthAnswersTheProtocol(t *testing.T) {
	s, ctx := screenOnAnotherPort(t)
	a := ask(t, "GET", s.URL+"/api/health", nil)
	var health struct {
		OK       bool
		Version  string
		Protocol *int
	}
	if err := json.Unmarshal([]byte(a.body), &health); err != nil || !health.OK || health.Version != version.Version || health.Protocol == nil || *health.Protocol != version.Protocol {
		t.Fatalf("%s (%v)", a.body, err)
	}
	// The release channel, for gasho-web: Beta while none is set.
	if want := `{"ok":true,"version":"` + version.Version + `","protocol":1,"channel":"beta"}`; strings.TrimSpace(a.body) != want {
		t.Fatalf("%s, want %s", a.body, want)
	}
	if err := channel.Set(ctx, channel.Stable); err != nil {
		t.Fatal(err)
	}
	if a := ask(t, "GET", s.URL+"/api/health", nil); !strings.HasSuffix(strings.TrimSpace(a.body), `"channel":"stable"}`) {
		t.Fatalf("stable: %s", a.body)
	}
}
