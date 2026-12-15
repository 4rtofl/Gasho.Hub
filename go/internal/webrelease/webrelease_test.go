// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package webrelease

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
)

// The test binary is the fake gasho-web of the releases here: FAKE_GASHO_WEB says what it does.
//
//	ok        says its version (FAKE_GASHO_WEB_VERSION), and `start` serves /web/config.json on GASHO_WEB_PORT
//	exits     `start` ends at once, saying why
//	silent    `start` listens and answers nothing but 404
//	gashoenv  `start` ends unless the environment is clean of the Gasho server's settings and the service's marks
func TestMain(m *testing.M) {
	mode := os.Getenv("FAKE_GASHO_WEB")
	if mode == "" {
		os.Exit(m.Run())
	}
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(os.Getenv("FAKE_GASHO_WEB_VERSION"))
		os.Exit(0)
	}
	// `install` and `service install` start it in the background, adding its process to FAKE_GASHO_WEB_PID.
	if len(os.Args) > 1 && (os.Args[1] == "install" || os.Args[1] == "service") {
		if mode == "noinstall" {
			fmt.Fprintln(os.Stderr, "cannot install")
			os.Exit(3)
		}
		// install puts itself in gasho-web's layout, as `current`.
		if os.Args[1] == "install" {
			current := filepath.Join(WebRoot(), "current")
			self, _ := os.ReadFile(os.Args[0])
			_ = os.MkdirAll(current, 0o755)
			_ = os.WriteFile(filepath.Join(current, Program), self, 0o755)
		}
		// A second start finds the port taken and ends.
		c := exec.Command(os.Args[0], "start")
		c.Env = append(os.Environ(), "GASHO_WEB_HOST=127.0.0.1")
		if err := c.Start(); err != nil {
			os.Exit(1)
		}
		f, err := os.OpenFile(os.Getenv("FAKE_GASHO_WEB_PID"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintln(f, c.Process.Pid)
			f.Close()
		}
		os.Exit(0)
	}
	switch mode {
	case "exits":
		fmt.Fprintln(os.Stderr, "GASHO_HUB_URL is not an http(s) URL of the Gasho server: x")
		os.Exit(1)
	case "gashoenv":
		for _, name := range []string{"GASHO_HUB_PORT", "INVOCATION_ID", "GASHO_HUB_LAUNCHER"} {
			if _, set := os.LookupEnv(name); set {
				fmt.Fprintln(os.Stderr, name+" is set")
				os.Exit(1)
			}
		}
		if os.Getenv("GASHO_WEB_HOST") != "127.0.0.1" {
			os.Exit(1)
		}
	}
	// As installed, it reads its port from its web.env: here, FAKE_GASHO_WEB_PORT.
	port := os.Getenv("GASHO_WEB_PORT")
	if port == "" {
		port = os.Getenv("FAKE_GASHO_WEB_PORT")
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(os.Getenv("GASHO_WEB_HOST"), port))
	if err != nil {
		os.Exit(1)
	}
	mux := http.NewServeMux()
	mux.HandleFunc(ConfigPath, func(w http.ResponseWriter, r *http.Request) {
		if mode == "silent" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"version": os.Getenv("FAKE_GASHO_WEB_VERSION")})
	})
	mux.HandleFunc(WellKnownPath, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"hub": os.Getenv("FAKE_GASHO_HUB")})
	})
	go func() { _ = http.Serve(ln, mux) }()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM)
	<-stop
	os.Exit(0)
}

func fake(t *testing.T, mode, v string) {
	t.Setenv("FAKE_GASHO_WEB", mode)
	t.Setenv("FAKE_GASHO_WEB_VERSION", v)
}

// tarball is a release of the fake gasho-web: the test binary as gasho-web, and web/index.html (unless noWeb).
func tarball(t *testing.T, noWeb bool) []byte {
	t.Helper()
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	add := func(name string, mode int64, data []byte) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write(data)
	}
	add("gasho-web", 0o755, self)
	if !noWeb {
		_ = tw.WriteHeader(&tar.Header{Name: "web/", Mode: 0o755, Typeflag: tar.TypeDir})
		add("web/index.html", 0o644, []byte("<!doctype html>"))
	}
	_ = tw.Close()
	_ = gz.Close()
	return b.Bytes()
}

// releases serves gasho-web v (the tarball given) as gasho.4rtofl.org/web does; nil serves no release (404).
func releases(t *testing.T, v string, data []byte) string {
	t.Helper()
	file := "gasho-web-" + install.Machine() + ".tar.gz"
	sum := sha256.Sum256(data)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case data == nil:
			http.NotFound(w, r)
		case r.URL.Path == "/latest.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"version": v, "platforms": map[string]any{
				install.Machine(): map[string]any{"file": file, "sha256": hex.EncodeToString(sum[:]), "size": len(data)},
			}})
		case r.URL.Path == "/"+v+"/"+file:
			_, _ = w.Write(data)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func layout(t *testing.T) install.Layout {
	t.Helper()
	// gasho-web reads its web.env from here: none.
	t.Setenv("GASHO_WEB_ENV", "off")
	return install.LayoutIn(t.TempDir())
}

func TestTheLatestGashoWebIsPutInWebReleaseOnceItStarts(t *testing.T) {
	l := layout(t)
	fake(t, "gashoenv", "1.0.0")
	// The Gasho server's settings and the service's marks are not passed on.
	t.Setenv("GASHO_HUB_PORT", "7740")
	t.Setenv("INVOCATION_ID", "x")
	t.Setenv("GASHO_HUB_LAUNCHER", "1")
	// One left by an update before is replaced.
	if err := os.MkdirAll(filepath.Join(Dir(l), "0.9.0", "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := Prepare(context.Background(), l, releases(t, "1.0.0", tarball(t, false)))
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != "1.0.0" || p.Dir != filepath.Join(Dir(l), "1.0.0") {
		t.Fatal(p)
	}
	entries, _ := os.ReadDir(Dir(l))
	if len(entries) != 1 {
		t.Fatalf("web-release/ holds %d entries", len(entries))
	}
	found, ok := Find(l)
	if !ok || found != p {
		t.Fatal(found, ok)
	}
}

func TestNothingIsLeftInWebReleaseWhenGashoWebIsNotReady(t *testing.T) {
	for name, c := range map[string]struct {
		mode, said string
		data       []byte
		want       string
	}{
		"no release":      {"ok", "1.0.0", nil, "gasho-web のリリースがまだありません"},
		"no screen":       {"ok", "1.0.0", tarball(t, true), "gasho-web 1.0.0 の tarball に、gasho-web と web/index.html がそろっていません。"},
		"another version": {"ok", "1.0.1", tarball(t, false), "取ってきた gasho-web が 1.0.0 ではなく 1.0.1 でした。"},
		"ends at once":    {"exits", "1.0.0", tarball(t, false), "gasho-web 1.0.0 が起動してすぐ止まりました"},
	} {
		t.Run(name, func(t *testing.T) {
			l := layout(t)
			fake(t, c.mode, c.said)
			_, err := Prepare(context.Background(), l, releases(t, "1.0.0", c.data))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("%v, want %s", err, c.want)
			}
			if _, err := os.Stat(Dir(l)); !os.IsNotExist(err) {
				t.Fatalf("web-release/ is left: %v", err)
			}
			if _, ok := Find(l); ok {
				t.Fatal("found one")
			}
		})
	}
}

func TestAGashoWebThatDoesNotAnswerIsNotReady(t *testing.T) {
	was := StartTimeout
	StartTimeout = 2 * time.Second
	t.Cleanup(func() { StartTimeout = was })
	l := layout(t)
	fake(t, "silent", "1.0.0")
	_, err := Prepare(context.Background(), l, releases(t, "1.0.0", tarball(t, false)))
	if err == nil || !strings.Contains(err.Error(), "に答えませんでした（HTTP 404）") {
		t.Fatal(err)
	}
}
