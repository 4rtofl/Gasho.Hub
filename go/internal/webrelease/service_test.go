package webrelease

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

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
	t.Setenv("FAKE_GASHO_HUB", "http://127.0.0.1:7742")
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
	// Already answering: nothing more is done; a gasho-web that tells of another port is refused.
	err := Ensure(context.Background(), l, port, 7750, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "gasho-web が教える Gasho サーバーのポート（7742）が、このポート（7750）と違います。") {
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
	t.Setenv("FAKE_GASHO_HUB", "http://127.0.0.1:7742")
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
