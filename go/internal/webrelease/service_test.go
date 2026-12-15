// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package webrelease

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/hubself"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
)

// home makes gasho-web's layout and service be looked for in a temporary home, and systemctl say what it is asked.
func home(t *testing.T) (asked string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, ".local", "share"))
	t.Setenv("GASHO_WEB_HOME", "")
	t.Setenv("GASHO_WEB_ENV", "off")
	was := goos
	goos = "linux"
	t.Cleanup(func() { goos = was })
	bin := t.TempDir()
	asked = filepath.Join(bin, "asked")
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\necho \"$*\" >>"+asked+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	return asked
}

func said(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func port(t *testing.T) int {
	t.Helper()
	n, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// started is where the fake gasho-web says the process it started is; it is ended with the test.
func started(t *testing.T) {
	t.Helper()
	pid := filepath.Join(t.TempDir(), "pid")
	t.Setenv("FAKE_GASHO_WEB_PID", pid)
	t.Cleanup(func() {
		data, _ := os.ReadFile(pid)
		for _, line := range strings.Fields(string(data)) {
			if n, err := strconv.Atoi(line); err == nil {
				_ = syscall.Kill(n, syscall.SIGTERM)
			}
		}
	})
}

// hub is a Gasho server: this one (it answers its mark as serve.Allow does) or another (it answers /api/health without
// "self"). Its URL is given.
func hub(t *testing.T, this bool) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != hubself.HealthPath {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "self": this && hubself.Asks(r)})
	}))
	t.Cleanup(s.Close)
	return s.URL
}

// relay is a relay before target on another port (as Tailscale Serve is), its URL given.
func relay(t *testing.T, target string) string {
	t.Helper()
	to, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(httputil.NewSingleHostReverseProxy(to))
	t.Cleanup(s.Close)
	return s.URL
}

func TestStoppingGashoWebStopsAndDisablesItsServiceWhenThereIsOne(t *testing.T) {
	asked := home(t)
	if err := Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := said(t, asked); got != "" {
		t.Fatalf("no service, but asked %q", got)
	}
	unit, _ := ServiceFile()
	if err := os.MkdirAll(filepath.Dir(unit), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unit, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := said(t, asked); got != "--user stop gasho-web\n--user disable gasho-web\n" {
		t.Fatalf("%q", got)
	}
	// The unit is left as it is.
	if !install.IsFile(unit) {
		t.Fatal("the unit is gone")
	}
}

func TestLaunchdIsAskedToBootOutAndDisableGashoWeb(t *testing.T) {
	was := goos
	goos = "darwin"
	t.Cleanup(func() { goos = was })
	target := "gui/" + strconv.Itoa(os.Getuid()) + "/local.gasho.web"
	got := StopCommands()
	if len(got) != 2 || strings.Join(got[0], " ") != "launchctl bootout "+target || strings.Join(got[1], " ") != "launchctl disable "+target {
		t.Fatal(got)
	}
	if e := EnableCommands(); len(e) != 1 || strings.Join(e[0], " ") != "launchctl enable "+target {
		t.Fatal(e)
	}
}

func TestTheGashoWebGotReadyIsInstalledAndTakenAwayFromWebRelease(t *testing.T) {
	home(t)
	started(t)
	fake(t, "ok", "1.0.0")
	l := install.LayoutIn(t.TempDir())
	port := port(t)
	t.Setenv("FAKE_GASHO_WEB_PORT", strconv.Itoa(port))
	t.Setenv("FAKE_GASHO_HUB", hub(t, true))
	dir := filepath.Join(Dir(l), "1.0.0")
	self, _ := os.ReadFile(os.Args[0])
	if err := os.MkdirAll(filepath.Join(dir, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "web", "index.html"), nil, 0o644)
	if err := os.WriteFile(filepath.Join(dir, Program), self, 0o755); err != nil {
		t.Fatal(err)
	}
	var logged []string
	if err := Ensure(context.Background(), l, port, 7742, func(s string) { logged = append(logged, s) }); err != nil {
		t.Fatal(err, logged)
	}
	if _, err := os.Stat(Dir(l)); !os.IsNotExist(err) {
		t.Fatalf("web-release/ is left: %v", err)
	}
}

func TestGashoWebMayTellOfThisGashoServerThroughARelayOnAnotherPort(t *testing.T) {
	home(t)
	started(t)
	fake(t, "ok", "1.0.0")
	l := install.LayoutIn(t.TempDir())
	port := port(t)
	t.Setenv("FAKE_GASHO_WEB_PORT", strconv.Itoa(port))
	current := filepath.Join(WebRoot(), "current")
	self, _ := os.ReadFile(os.Args[0])
	_ = os.MkdirAll(current, 0o755)
	if err := os.WriteFile(filepath.Join(current, Program), self, 0o755); err != nil {
		t.Fatal(err)
	}
	// Through a relay (another port, with a path as GASHO_HUB_URL may have): this Gasho server, whatever its port.
	t.Setenv("FAKE_GASHO_HUB", relay(t, hub(t, true))+"/")
	var logged []string
	if err := Ensure(context.Background(), l, port, 7742, func(s string) { logged = append(logged, s) }); err != nil {
		t.Fatal(err, logged)
	}
	if !strings.Contains(strings.Join(logged, "\n"), "which reaches this Gasho server") {
		t.Fatal(logged)
	}
}

func TestGashoWebTellingOfAnotherGashoServerOrOfNoneIsRefused(t *testing.T) {
	home(t)
	started(t)
	fake(t, "ok", "1.0.0")
	was := SelfWait
	SelfWait = time.Second
	t.Cleanup(func() { SelfWait = was })
	l := install.LayoutIn(t.TempDir())
	port := port(t)
	t.Setenv("FAKE_GASHO_WEB_PORT", strconv.Itoa(port))
	current := filepath.Join(WebRoot(), "current")
	self, _ := os.ReadFile(os.Args[0])
	_ = os.MkdirAll(current, 0o755)
	if err := os.WriteFile(filepath.Join(current, Program), self, 0o755); err != nil {
		t.Fatal(err)
	}
	// gasho-web, started once, tells of one URL: what answers there changes.
	var there atomic.Pointer[http.Handler]
	told := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		(*there.Load()).ServeHTTP(w, r)
	}))
	t.Cleanup(told.Close)
	t.Setenv("FAKE_GASHO_HUB", told.URL)
	to := func(target string) http.Handler {
		u, _ := url.Parse(target)
		p := httputil.NewSingleHostReverseProxy(u)
		p.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusBadGateway) }
		return p
	}
	store(&there, to(hub(t, false)))
	err := Ensure(context.Background(), l, port, 7742, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "gasho-web が教える Gasho サーバー（"+told.URL+"）が、この Gasho サーバー（ポート 7742）ではありません") {
		t.Fatal(err)
	}
	// Nothing answers there (a relay says 502).
	closed, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	store(&there, to("http://127.0.0.1:"+strconv.Itoa(closed)))
	err = Ensure(context.Background(), l, port, 7742, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "gasho-web が教える Gasho サーバー（"+told.URL+"）につながりませんでした：HTTP 502") {
		t.Fatal(err)
	}
	// A relay that sends elsewhere (a sign-in) is not followed.
	store(&there, http.RedirectHandler(hub(t, true)+"/api/health", http.StatusFound))
	err = Ensure(context.Background(), l, port, 7742, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "HTTP 302 で答えましたが、この Gasho サーバーではありません") {
		t.Fatal(err)
	}
	// Then this Gasho server, through the relay.
	store(&there, to(hub(t, true)))
	if err := Ensure(context.Background(), l, port, 7742, func(string) {}); err != nil {
		t.Fatal(err)
	}
}

func store(p *atomic.Pointer[http.Handler], h http.Handler) { p.Store(&h) }

func TestNothingAtTheURLToldIsSaid(t *testing.T) {
	closed, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	was := SelfWait
	SelfWait = time.Second
	t.Cleanup(func() { SelfWait = was })
	u, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(closed))
	err = IsThisHub(context.Background(), u)
	if err == nil || errors.As(err, new(errNotThisHub)) || !strings.Contains(err.Error(), "connection refused") {
		t.Fatal(err)
	}
}

func TestAStoppedGashoWebIsStartedAgainByItsService(t *testing.T) {
	asked := home(t)
	started(t)
	fake(t, "ok", "1.0.0")
	l := install.LayoutIn(t.TempDir())
	port := port(t)
	t.Setenv("FAKE_GASHO_WEB_PORT", strconv.Itoa(port))
	t.Setenv("FAKE_GASHO_HUB", hub(t, true))
	// Nothing ready nor installed.
	err := Ensure(context.Background(), l, port, 7742, func(string) {})
	if err == nil || !strings.HasPrefix(err.Error(), "gasho-web が入っていません") {
		t.Fatal(err)
	}
	current := filepath.Join(WebRoot(), "current")
	self, _ := os.ReadFile(os.Args[0])
	if err := os.MkdirAll(current, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(current, Program), self, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(context.Background(), l, port, 7742, func(string) {}); err != nil {
		t.Fatal(err)
	}
	// systemd's unit is enabled by `service install` itself.
	if got := said(t, asked); got != "" {
		t.Fatalf("%q", got)
	}
}

func TestAGashoWebThatDoesNotInstallNorAnswerIsSaid(t *testing.T) {
	home(t)
	fake(t, "noinstall", "1.0.0")
	was := AnswerTimeout
	AnswerTimeout = time.Second
	t.Cleanup(func() { AnswerTimeout = was })
	l := install.LayoutIn(t.TempDir())
	dir := filepath.Join(Dir(l), "1.0.0")
	self, _ := os.ReadFile(os.Args[0])
	_ = os.MkdirAll(filepath.Join(dir, "web"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "web", "index.html"), nil, 0o644)
	_ = os.WriteFile(filepath.Join(dir, Program), self, 0o755)
	err := Ensure(context.Background(), l, port(t), 7742, func(string) {})
	if err == nil || !strings.HasPrefix(err.Error(), "gasho-web 1.0.0 を入れられませんでした") || !strings.Contains(err.Error(), "cannot install") {
		t.Fatal(err)
	}
	// Left for the next start to try again.
	if _, ok := Find(l); !ok {
		t.Fatal("web-release/ is gone")
	}
}
