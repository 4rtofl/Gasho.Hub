// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package webport

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// env is an environment with a home of its own.
func env(t *testing.T, vars map[string]string) (home string, getenv func(string) string) {
	t.Helper()
	home = t.TempDir()
	return home, func(name string) string {
		if name == "HOME" || name == "USERPROFILE" {
			return home
		}
		return vars[name]
	}
}

func write(t *testing.T, file, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

type lines struct {
	mu   sync.Mutex
	said []string
}

func (l *lines) log(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.said = append(l.said, s)
}

func (l *lines) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.said, "\n")
}

func TestThePortAndTheURLAreHubEnvsThenWebEnvsThenTheDefaults(t *testing.T) {
	for _, c := range []struct {
		name   string
		vars   map[string]string
		webEnv string
		port   int
		url    string
		says   string
	}{
		{name: "nothing said", port: 7740},
		{name: "web.env", webEnv: "GASHO_WEB_PORT=8000\nGASHO_HUB_URL=https://gasho.example.ts.net:8443/\n", port: 8000, url: "https://gasho.example.ts.net:8443", says: "hub.env"},
		{name: "hub.env first", vars: map[string]string{"GASHO_WEB_PORT": "8001", "GASHO_HUB_URL": " https://hub.example "}, webEnv: "GASHO_WEB_PORT=8000\nGASHO_HUB_URL=https://web.example\n", port: 8001, url: "https://hub.example"},
		{name: "taken no port", vars: map[string]string{"GASHO_WEB_PORT": "0"}, webEnv: "GASHO_WEB_PORT=8000\n", port: 0},
		{name: "a URL that is not one is said and let go", vars: map[string]string{"GASHO_HUB_URL": "gasho.example:7742"}, port: 7740, says: "GASHO_HUB_URL is not an http(s) URL of the Gasho server: gasho.example:7742"},
		{name: "then web.env's is used", vars: map[string]string{"GASHO_HUB_URL": "ftp://x"}, webEnv: "GASHO_HUB_URL=http://web.example:7742\n", port: 7740, url: "http://web.example:7742", says: "ftp://x"},
		{name: "a port of web.env that is not one", webEnv: "GASHO_WEB_PORT=http\n", port: 7740, says: "GASHO_WEB_PORT is not a port: http"},
		{name: "web.env not read", vars: map[string]string{"GASHO_WEB_ENV": "off"}, webEnv: "GASHO_WEB_PORT=8000\n", port: 7740},
	} {
		home, getenv := env(t, c.vars)
		if c.webEnv != "" {
			write(t, filepath.Join(home, ".config/gasho/web.env"), c.webEnv)
		}
		var said lines
		s := Read(getenv, said.log)
		if s.Port != c.port || s.URL != c.url {
			t.Errorf("%s: %+v", c.name, s)
		}
		if !strings.Contains(said.text(), c.says) || c.says == "" && said.text() != "" {
			t.Errorf("%s: said %q", c.name, said.text())
		}
	}
}

func TestAHubURLIsAnHTTPURLWithNoMoreThanAPath(t *testing.T) {
	for value, want := range map[string]string{"": "", "http://h:7742/": "http://h:7742", "https://h/gasho/": "https://h/gasho"} {
		if got, err := ParseURL(value); err != nil || got != want {
			t.Errorf("%q: %q %v", value, got, err)
		}
	}
	for _, value := range []string{"h:7742", "ws://h", "http://", "http://u:p@h", "http://h?x=1", "http://h#x"} {
		if got, err := ParseURL(value); err == nil {
			t.Errorf("%q was taken: %q", value, got)
		}
	}
}

func TestTheGashoServerIsOnTheHostNameItWasAskedWith(t *testing.T) {
	s := Settings{}
	for host, want := range map[string]string{
		"gasho.example:7740": "http://gasho.example:7742",
		"gasho.example":      "http://gasho.example:7742",
		"192.168.1.5:7740":   "http://192.168.1.5:7742",
		"[::1]:7740":         "http://[::1]:7742",
		"[::1]":              "http://[::1]:7742",
		"":                   "http://127.0.0.1:7742",
		`x"><script>:7740`:   "http://127.0.0.1:7742",
	} {
		if got := s.HubURL(host, 7742); got != want {
			t.Errorf("%q: %s, want %s", host, got, want)
		}
	}
	if got := (Settings{URL: "https://hub.example"}).HubURL("gasho.example:7740", 7742); got != "https://hub.example" {
		t.Error(got)
	}
}

func ask(t *testing.T, method, url string, header ...string) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, string(body)
}

func page(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "page") }

func TestTheWellKnownPathSaysWhereTheGashoServerIs(t *testing.T) {
	s := httptest.NewServer(WellKnown(func(string) string { return "http://hub.example:7742" }, http.HandlerFunc(page)))
	defer s.Close()
	status, header, body := ask(t, "GET", s.URL+WellKnownPath)
	if status != 200 || strings.TrimSpace(body) != `{"hub":"http://hub.example:7742"}` || header.Get("Content-Type") != "application/json" ||
		header.Get("Cache-Control") != "no-store" || header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("%d %v %q", status, header, body)
	}
	if status, _, body := ask(t, "HEAD", s.URL+WellKnownPath); status != 200 || body != "" {
		t.Errorf("HEAD: %d %q", status, body)
	}
	if status, header, _ := ask(t, "POST", s.URL+WellKnownPath); status != 405 || header.Get("Allow") != "GET, HEAD" {
		t.Errorf("POST: %d %v", status, header)
	}
	if status, _, body := ask(t, "GET", s.URL+"/"); status != 200 || body != "page" {
		t.Errorf("another path: %d %q", status, body)
	}
}

// What gasho-hub answers on its own port is not answered on gasho-web's.
func TestOnThePortTakenThereIsNothingOfTheGashoServer(t *testing.T) {
	s := httptest.NewServer(Only(http.HandlerFunc(page)))
	defer s.Close()
	for _, path := range []string{"/api/health", "/api/pair", "/ws/client", "/ws/daemon", "/media/x", "/plugins/x/y/web.js", "/%61pi/health"} {
		if status, _, body := ask(t, "GET", s.URL+path); status != 404 || body == "page" {
			t.Errorf("%s: %d %q", path, status, body)
		}
	}
	if status, _, _ := ask(t, "GET", s.URL+"/", "Upgrade", "websocket", "Connection", "Upgrade"); status != 404 {
		t.Errorf("a WebSocket: %d", status)
	}
	if status, _, body := ask(t, "GET", s.URL+"/sessions/x"); status != 200 || body != "page" {
		t.Errorf("the page: %d %q", status, body)
	}
}

func TestGashoWebIsInstalledWhenItsProgramOrItsServiceIsThere(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("there is no gasho-web for Windows")
	}
	home, getenv := env(t, nil)
	if Installed(getenv) {
		t.Fatal("nothing is there")
	}
	write(t, filepath.Join(home, ".local/share/gasho/web/current/gasho-web"), "")
	if !Installed(getenv) {
		t.Error("its program is there")
	}
	was := goos
	defer func() { goos = was }()
	for system, file := range map[string]string{"linux": ".config/systemd/user/gasho-web.service", "darwin": "Library/LaunchAgents/local.gasho.web.plist"} {
		goos = system
		home, getenv := env(t, nil)
		write(t, filepath.Join(home, file), "")
		if !Installed(getenv) {
			t.Errorf("%s: its service is there", system)
		}
	}
}

func free(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func hold(t *testing.T, port int) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// taking runs a Taker of port; it is stopped, and waited for, by stop.
func taking(t *testing.T, port int, wait time.Duration) (said *lines, stop func()) {
	t.Helper()
	said = &lines{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		Taker{Host: "127.0.0.1", Port: port, Wait: wait, Every: 10 * time.Millisecond, Handler: http.HandlerFunc(page), Log: said.log}.Run(ctx)
	}()
	stop = func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("it did not stop")
		}
	}
	t.Cleanup(stop)
	return said, stop
}

func answers(port int) bool {
	res, err := (&http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Get("http://127.0.0.1:" + strconv.Itoa(port) + "/")
	if err != nil {
		return false
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return string(body) == "page"
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited for %s", what)
		}
	}
}

func TestThePortIsTakenOnceItIsFreeAndGivenBackAtTheEnd(t *testing.T) {
	port := free(t)
	held := hold(t, port)
	said, stop := taking(t, port, 0)
	until(t, "the port in use to be said", func() bool { return strings.Contains(said.text(), "in use") })
	time.Sleep(100 * time.Millisecond)
	if n := strings.Count(said.text(), "in use"); n != 1 {
		t.Errorf("said %d times", n)
	}
	held.Close()
	until(t, "the port to be taken", func() bool { return answers(port) })
	stop()
	hold(t, port).Close()
}

// gasho-web is started again within a moment as it is updated: its port is not taken from it meanwhile.
func TestWithGashoWebInstalledThePortIsTakenOnlyOnceItHasBeenFreeForAWhile(t *testing.T) {
	port := free(t)
	held := hold(t, port)
	taking(t, port, 400*time.Millisecond)
	for range 3 {
		held.Close()
		time.Sleep(100 * time.Millisecond)
		held = hold(t, port)
		time.Sleep(50 * time.Millisecond)
	}
	held.Close()
	since := time.Now()
	until(t, "the port to be taken", func() bool { return answers(port) })
	if waited := time.Since(since); waited < 350*time.Millisecond {
		t.Errorf("taken after %s", waited)
	}
}
