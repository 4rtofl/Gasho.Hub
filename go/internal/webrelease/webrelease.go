// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package webrelease gets gasho-web (4rtofl/Gasho.Web), the screen of Gasho, ready for the update that moves the Gasho
// server off port 7740 (4rtofl/Gasho.Epic#4, Gasho.Hub#29). The version that serves the screen still (1.1.x) takes
// the latest release of gasho-web from where its install.sh takes it, checks its size and SHA-256, unpacks it in
// web-release/<version>/ of its layout, and runs it once on a free port of the loopback to see that it starts and
// serves. It installs nothing: gasho-web's own folders, its service and ~/.local/bin are left as they are, so that
// nothing of gasho-web runs (or starts with the machine, racing for 7740) while this version serves the screen. The
// version the update switches to runs that gasho-web's `install` once it has moved off 7740, as install.sh would.
//
// web-release/ holds one version at most. Whatever fails, it is removed: nothing is left half done.
package webrelease

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/release"
)

const (
	// ReleasesEnv is where gasho-web's releases are (the name and default of gasho-web's install.sh).
	ReleasesEnv = "GASHO_WEB_RELEASES"
	// DefaultReleases is gasho.4rtofl.org/web.
	DefaultReleases = "https://gasho.4rtofl.org/web"
	// Program is gasho-web's program in a release, and Web its screen beside it.
	Program = "gasho-web"
	Web     = "web"
	// ConfigPath is what gasho-web answers with its version (and where the screen connects).
	ConfigPath     = "/web/config.json"
	versionTimeout = 30 * time.Second
	stopTimeout    = 5 * time.Second
)

// StartTimeout is how long gasho-web may take to answer when it is tried.
var StartTimeout = 30 * time.Second

// ReleasesBase is GASHO_WEB_RELEASES, else gasho.4rtofl.org/web, without a trailing slash.
func ReleasesBase() string {
	if b := os.Getenv(ReleasesEnv); b != "" {
		return strings.TrimRight(b, "/")
	}
	return DefaultReleases
}

// InstallCommand is how to install gasho-web by hand.
func InstallCommand() string { return "curl -fsSL " + ReleasesBase() + "/install.sh | sh" }

// Dir is web-release/ of the layout.
func Dir(l install.Layout) string { return filepath.Join(l.Root, "web-release") }

// Prepared is the gasho-web in web-release/.
type Prepared struct {
	Version string
	// Dir is its folder (web-release/<version>), with gasho-web and web/ side by side.
	Dir string
}

// Program is its gasho-web.
func (p Prepared) Program() string { return filepath.Join(p.Dir, Program) }

// Whole says whether dir holds a whole release of gasho-web: gasho-web that may be run, and its screen.
func Whole(dir string) bool {
	return install.Executable(filepath.Join(dir, Program)) && install.IsFile(filepath.Join(dir, Web, "index.html"))
}

// Find is the gasho-web in web-release/; false when there is none, or it is not whole. A hidden folder (one being
// put together) is not one.
func Find(l install.Layout) (Prepared, bool) {
	entries, _ := os.ReadDir(Dir(l))
	for _, e := range entries {
		name := e.Name()
		if !install.IsVersion(name) {
			continue
		}
		dir := filepath.Join(Dir(l), name)
		if Whole(dir) {
			return Prepared{Version: name, Dir: dir}, true
		}
	}
	return Prepared{}, false
}

// Remove removes web-release/ and all in it.
func Remove(l install.Layout) error { return os.RemoveAll(Dir(l)) }

// Env is the environment gasho-web is run with: this process's, without the Gasho server's settings (hub.env is read
// into it, and gasho-web would take a value set in the environment over its own web.env) nor the marks of the service
// (gasho-web would take itself for its own service). gasho-web's own GASHO_WEB_HOME, GASHO_WEB_ENV and
// GASHO_WEB_RELEASES are kept; extra (NAME=value) is added.
func Env(extra ...string) []string {
	keep := map[string]bool{"GASHO_WEB_HOME": true, "GASHO_WEB_ENV": true, ReleasesEnv: true}
	drop := map[string]bool{"INVOCATION_ID": true, "XPC_SERVICE_NAME": true, "LISTEN_FDS": true, "LISTEN_PID": true, "NOTIFY_SOCKET": true}
	out := []string{}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if drop[name] || (strings.HasPrefix(name, "GASHO_") && !keep[name]) {
			continue
		}
		out = append(out, kv)
	}
	return append(out, extra...)
}

func errText(err error) string {
	if pe, ok := errors.AsType[*os.PathError](err); ok {
		return pe.Err.Error()
	}
	if le, ok := errors.AsType[*os.LinkError](err); ok {
		return le.Err.Error()
	}
	return err.Error()
}

// Prepare puts the latest release of gasho-web (from base, as ReleasesBase) in web-release/, in place of what is there,
// and checks that it starts (Check). The error says why not, in words for the screen; web-release/ is removed then.
func Prepare(ctx context.Context, l install.Layout, base string) (Prepared, error) {
	p, err := prepare(ctx, l, base)
	if err != nil {
		_ = Remove(l)
		return Prepared{}, err
	}
	return p, nil
}

func prepare(ctx context.Context, l install.Layout, base string) (Prepared, error) {
	manifest, ok, err := release.FetchLatest(ctx, base)
	if err != nil {
		return Prepared{}, fmt.Errorf("gasho-web のリリースを調べられませんでした：%v", err)
	}
	if !ok {
		return Prepared{}, fmt.Errorf("gasho-web のリリースがまだありません（%s/latest.json が 404）。", base)
	}
	v := manifest.Version
	machine := install.Machine()
	asset, ok := manifest.Platforms[machine]
	if !ok {
		return Prepared{}, fmt.Errorf("gasho-web %s には、このマシン（%s）のものがありません。", v, machine)
	}
	if err := Remove(l); err != nil {
		return Prepared{}, fmt.Errorf("%s: %v", Dir(l), errText(err))
	}
	root := Dir(l)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return Prepared{}, fmt.Errorf("%s: %v", root, errText(err))
	}
	staged := filepath.Join(root, fmt.Sprintf(".%s-%d-%s", v, os.Getpid(), strconv.FormatInt(time.Now().UnixMilli(), 36)))
	tarball := staged + ".tar.gz"
	defer os.Remove(tarball)
	defer os.RemoveAll(staged)
	if err := release.Download(ctx, release.AssetURL(base, v, asset), asset, tarball); err != nil {
		return Prepared{}, fmt.Errorf("gasho-web %s を取ってこられませんでした：%v", v, err)
	}
	if err := os.Mkdir(staged, 0o755); err != nil {
		return Prepared{}, fmt.Errorf("%s: %v", staged, errText(err))
	}
	if err := release.Unpack(tarball, staged); err != nil {
		return Prepared{}, fmt.Errorf("gasho-web %s を展開できませんでした：%v", v, err)
	}
	if !Whole(staged) {
		return Prepared{}, fmt.Errorf("gasho-web %s の tarball に、gasho-web と web/index.html がそろっていません。", v)
	}
	if err := Check(ctx, staged, v); err != nil {
		return Prepared{}, err
	}
	dir := filepath.Join(root, v)
	if err := os.Rename(staged, dir); err != nil {
		return Prepared{}, fmt.Errorf("%s: %v", dir, errText(err))
	}
	return Prepared{Version: v, Dir: dir}, nil
}

// Check runs the gasho-web in dir: it says version to `version`, and `start` on a free port of the loopback answers
// ConfigPath as that version (or 403: its GASHO_ALLOW_NETS leaves the loopback out) before StartTimeout; then it is
// stopped. It reads its own web.env as the service will, so that a mistake there is found now.
func Check(ctx context.Context, dir, v string) error {
	program := filepath.Join(dir, Program)
	said, err := runVersion(ctx, program, dir)
	if err != nil {
		return fmt.Errorf("gasho-web %s が起動しませんでした：%v", v, err)
	}
	if said != v {
		if said == "" {
			said = "不明な版"
		}
		return fmt.Errorf("取ってきた gasho-web が %s ではなく %s でした。", v, said)
	}
	port, err := freePort()
	if err != nil {
		return fmt.Errorf("gasho-web %s を試すポートを用意できませんでした：%v", v, err)
	}
	return tryStart(ctx, program, dir, v, port)
}

func runVersion(ctx context.Context, program, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, program, "version")
	c.Dir = dir
	c.Env = Env()
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	if err := c.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", errors.New("時間がかかりすぎたので止めました")
		}
		return "", fmt.Errorf("%v%s", err, tail(stderr.String()))
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	return strings.TrimSpace(lines[len(lines)-1]), nil
}

// tail is the end of what a program said, for a message: "" when it said nothing.
func tail(said string) string {
	lines := strings.Split(strings.TrimSpace(strings.ToValidUTF8(said, "�")), "\n")
	text := strings.TrimSpace(strings.Join(lines[max(0, len(lines)-5):], "\n"))
	if text == "" {
		return ""
	}
	return "：" + text
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

// lockedBuffer is what a running program says, read while it runs.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func tryStart(ctx context.Context, program, dir, v string, port int) error {
	c := exec.Command(program, "start")
	c.Dir = dir
	c.Env = Env("GASHO_WEB_HOST=127.0.0.1", "GASHO_WEB_PORT="+strconv.Itoa(port))
	said := &lockedBuffer{}
	c.Stdout, c.Stderr = said, said
	if err := c.Start(); err != nil {
		return fmt.Errorf("gasho-web %s が起動しませんでした：%v", v, err)
	}
	ended := make(chan error, 1)
	go func() { ended <- c.Wait() }()
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		_ = c.Process.Signal(syscall.SIGTERM)
		select {
		case <-ended:
		case <-time.After(stopTimeout):
			_ = c.Process.Kill()
			<-ended
		}
	}
	defer stop()
	url := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) + ConfigPath
	client := &http.Client{Timeout: 5 * time.Second}
	until := time.Now().Add(StartTimeout)
	last := ""
	for {
		answered, why := answers(ctx, client, url, v)
		if answered {
			return nil
		}
		if why != "" {
			last = why
		}
		select {
		case err := <-ended:
			stopped = true
			return fmt.Errorf("gasho-web %s が起動してすぐ止まりました（%v）%s", v, err, tail(said.String()))
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		if !time.Now().Before(until) {
			if last == "" {
				last = "答えがありません"
			}
			return fmt.Errorf("gasho-web %s が %d 秒のうちに %s に答えませんでした（%s）%s", v, int(StartTimeout.Seconds()), ConfigPath, last, tail(said.String()))
		}
	}
}

// answers says whether url is gasho-web v's ConfigPath (any version's when v is ""), or why not ("" while nothing
// listens yet).
func answers(ctx context.Context, client *http.Client, url, v string) (bool, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, err.Error()
	}
	res, err := client.Do(req)
	if err != nil {
		return false, ""
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 64*1024))
	if res.StatusCode == http.StatusForbidden {
		return true, ""
	}
	var config struct {
		Version string `json:"version"`
	}
	if res.StatusCode != http.StatusOK || json.Unmarshal(body, &config) != nil {
		return false, fmt.Sprintf("HTTP %d", res.StatusCode)
	}
	if v != "" && config.Version != v {
		return false, fmt.Sprintf("版が %s でした", config.Version)
	}
	return true, ""
}
