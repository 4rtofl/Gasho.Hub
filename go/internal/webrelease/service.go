// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package webrelease

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/hubself"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
)

// gasho-web as installed (its own layout and service, which `gasho-web install` and `service install` set up): the
// version that serves no screen starts it once it has moved off gasho-web's port (Ensure), and stops it (Stop) when
// it goes back to a version that serves the screen there itself. Its files are never removed nor written here.

const (
	// SystemdUnit and LaunchdLabel are gasho-web's service (4rtofl/Gasho.Web go/internal/service).
	SystemdUnit  = "gasho-web"
	LaunchdLabel = "local.gasho.web"
	// WellKnownPath is where gasho-web says where the Gasho server is.
	WellKnownPath = "/.well-known/gasho-hub"
	// InstallTimeout is how long `gasho-web install` may take: it waits for the trial of a version it takes over from
	// (its own GASHO_WEB_PROBATION_MS, 60 s, and two minutes more).
	InstallTimeout = 5 * time.Minute
	serviceTimeout = 2 * time.Minute
)

// AnswerTimeout is how long gasho-web may take to answer once its service is started.
var AnswerTimeout = 60 * time.Second

// goos is the system gasho-web's service is for (a variable for the tests of both).
var goos = runtime.GOOS

// WebRoot is gasho-web's layout: GASHO_WEB_HOME, else $XDG_DATA_HOME/gasho/web (~/.local/share/gasho/web).
func WebRoot() string {
	if root := os.Getenv("GASHO_WEB_HOME"); root != "" {
		return root
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(install.HomeDir(), ".local", "share")
	}
	return filepath.Join(data, "gasho", "web")
}

// Installed is the gasho-web installed (`current`'s); false when there is none.
func Installed() (string, bool) {
	program := filepath.Join(WebRoot(), "current", Program)
	return program, install.Executable(program)
}

// ServiceFile is gasho-web's service's file; false on a system without systemd or launchd.
func ServiceFile() (string, bool) {
	home := install.HomeDir()
	switch goos {
	case "linux":
		config := os.Getenv("XDG_CONFIG_HOME")
		if config == "" {
			config = filepath.Join(home, ".config")
		}
		return filepath.Join(config, "systemd", "user", SystemdUnit+".service"), true
	case "darwin":
		return filepath.Join(home, "Library", "LaunchAgents", LaunchdLabel+".plist"), true
	}
	return "", false
}

func launchdTarget() string { return fmt.Sprintf("gui/%d/%s", os.Getuid(), LaunchdLabel) }

// StopCommands stop gasho-web's service and keep it from starting with the machine (or the login), its file left as
// it is: systemd's stop and disable; launchd's bootout (it may fail: the agent was not loaded) and disable.
func StopCommands() [][]string {
	if goos == "darwin" {
		return [][]string{{"launchctl", "bootout", launchdTarget()}, {"launchctl", "disable", launchdTarget()}}
	}
	return [][]string{{"systemctl", "--user", "stop", SystemdUnit}, {"systemctl", "--user", "disable", SystemdUnit}}
}

// EnableCommands undo StopCommands' disable, before gasho-web's `service install` starts it again (launchd refuses to
// bootstrap an agent disabled; systemd's is enabled by `service install` itself).
func EnableCommands() [][]string {
	if goos == "darwin" {
		return [][]string{{"launchctl", "enable", launchdTarget()}}
	}
	return nil
}

func runQuiet(ctx context.Context, argv []string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c := exec.CommandContext(ctx, argv[0], argv[1:]...)
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %v%s", strings.Join(argv, " "), err, tail(string(out)))
	}
	return nil
}

// Stop stops gasho-web's service, if it is set up, so that its port is free for a version that serves the screen
// itself: it does not start again with the machine. What failed is said; the steps after it are run anyway.
func Stop(ctx context.Context) error {
	file, ok := ServiceFile()
	if !ok || !install.IsFile(file) {
		return nil
	}
	var errs []error
	for i, argv := range StopCommands() {
		// launchd's bootout fails when the agent is not loaded.
		if err := runQuiet(ctx, argv, serviceTimeout); err != nil && !(goos == "darwin" && i == 0) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Answers says whether gasho-web answers ConfigPath on port of the loopback (as any version, or 403: its
// GASHO_ALLOW_NETS leaves the loopback out), waiting up to wait.
func Answers(ctx context.Context, port int, wait time.Duration) bool {
	u := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) + ConfigPath
	client := &http.Client{Timeout: 5 * time.Second}
	until := time.Now().Add(wait)
	for {
		if ok, _ := answers(ctx, client, u, ""); ok {
			return true
		}
		if !time.Now().Before(until) || ctx.Err() != nil {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// HubSaid is the URL of the Gasho server gasho-web on port says it is (WellKnownPath, asked on the loopback); "" with
// no error when it does not tell the loopback (403).
func HubSaid(ctx context.Context, port int) (*url.URL, error) {
	u := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) + WellKnownPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 64*1024))
	if res.StatusCode == http.StatusForbidden {
		return nil, nil
	}
	var said struct {
		Hub string `json:"hub"`
	}
	if res.StatusCode != http.StatusOK || json.Unmarshal(body, &said) != nil {
		return nil, fmt.Errorf("%s が HTTP %d で答えました", WellKnownPath, res.StatusCode)
	}
	hub, err := url.Parse(said.Hub)
	if err != nil || hub.Host == "" || (hub.Scheme != "http" && hub.Scheme != "https") {
		return nil, fmt.Errorf("%s が Gasho サーバーの所を言いませんでした（%q）", WellKnownPath, said.Hub)
	}
	return hub, nil
}

// SelfWait is how long this Gasho server keeps asking itself through the URL gasho-web tells of (IsThisHub): a relay
// may answer 502 until this Gasho server serves (it has its port, and serves once its database is open).
var SelfWait = 30 * time.Second

// IsThisHub checks that hub, the URL gasho-web tells of, reaches this Gasho server, directly or through a relay
// (Tailscale Serve and the like): asked there with this start's mark (package hubself), it answers "self": true.
// Another Gasho server, or anything else, does not. Not followed: a redirect (a relay's sign-in, say).
func IsThisHub(ctx context.Context, hub *url.URL) error {
	health := hub.JoinPath(hubself.HealthPath)
	client := &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	ask := func() (retry bool, err error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, health.String(), nil)
		if err != nil {
			return false, err
		}
		req.Header.Set(hubself.Header, hubself.Mark())
		res, err := client.Do(req)
		if err != nil {
			return true, err
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(res.Body, 64*1024))
		if res.StatusCode >= 500 {
			return true, fmt.Errorf("HTTP %d で答えました", res.StatusCode)
		}
		var said struct {
			Self bool `json:"self"`
		}
		if res.StatusCode != http.StatusOK || json.Unmarshal(body, &said) != nil || !said.Self {
			return false, errNotThisHub{res.StatusCode}
		}
		return false, nil
	}
	until := time.Now().Add(SelfWait)
	for {
		retry, err := ask()
		if err == nil {
			return nil
		}
		if !retry || !time.Now().Before(until) || ctx.Err() != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// errNotThisHub: what answered at the URL is not this Gasho server.
type errNotThisHub struct{ status int }

func (e errNotThisHub) Error() string {
	return fmt.Sprintf("HTTP %d で答えましたが、この Gasho サーバーではありません", e.status)
}

// Ensure has gasho-web serve the screen on webPort, telling of the Gasho server on hubPort: the gasho-web in
// web-release/ is installed (its `install`, as install.sh runs it) and taken away from there; then, unless gasho-web
// answers already, its service is enabled again and started (`service install`). It ends once gasho-web answers and
// tells of a URL that reaches this Gasho server (IsThisHub; hubPort is said when it does not). log takes what it says.
func Ensure(ctx context.Context, l install.Layout, webPort, hubPort int, log func(string)) error {
	prepared, hasPrepared := Find(l)
	if hasPrepared {
		log(fmt.Sprintf("installing gasho-web %s from %s", prepared.Version, prepared.Dir))
		if err := runLogged(ctx, []string{prepared.Program(), "install"}, prepared.Dir, InstallTimeout, log); err != nil {
			// gasho-web's install ends with 1 when the version it took over from came back: it runs still.
			if !Answers(ctx, webPort, 0) {
				return fmt.Errorf("gasho-web %s を入れられませんでした：%v", prepared.Version, err)
			}
			log(fmt.Sprintf("gasho-web %s did not take over, the version before runs: %v", prepared.Version, err))
		}
	}
	// Not answering (yet): its service was stopped and disabled when this Gasho server went back to a version that served
	// the screen, and an install of the version installed already may have left it so (gasho-web before
	// 4rtofl/Gasho.Web#430). `service install` starts it, or restarts it when it runs already.
	if !Answers(ctx, webPort, 0) {
		program, ok := Installed()
		if !ok {
			return fmt.Errorf("gasho-web が入っていません（%s）。%s で入れてください。", filepath.Join(WebRoot(), "current"), InstallCommand())
		}
		for _, argv := range EnableCommands() {
			if err := runQuiet(ctx, argv, serviceTimeout); err != nil {
				return fmt.Errorf("gasho-web の常駐を有効にできませんでした：%v", err)
			}
		}
		log("starting gasho-web's service")
		if err := runLogged(ctx, []string{program, "service", "install"}, filepath.Dir(program), serviceTimeout, log); err != nil {
			return fmt.Errorf("gasho-web の常駐を始められませんでした：%v", err)
		}
		if !Answers(ctx, webPort, AnswerTimeout) {
			return fmt.Errorf("gasho-web が %d 秒のうちに %d で答えませんでした。", int(AnswerTimeout.Seconds()), webPort)
		}
	}
	hub, err := HubSaid(ctx, webPort)
	if err != nil {
		return fmt.Errorf("gasho-web に Gasho サーバーの所を尋ねられませんでした：%v", err)
	}
	// Not the port compared: a relay between gasho-web's GASHO_HUB_URL and this port gives another (Gasho.Hub#36).
	if hub != nil {
		if err := IsThisHub(ctx, hub); err != nil {
			if errors.As(err, new(errNotThisHub)) {
				return fmt.Errorf("gasho-web が教える Gasho サーバー（%s）が、この Gasho サーバー（ポート %d）ではありません（%v）。gasho-web の web.env の GASHO_HUB_URL を直してください。", hub, hubPort, err)
			}
			return fmt.Errorf("gasho-web が教える Gasho サーバー（%s）につながりませんでした：%v。gasho-web の web.env の GASHO_HUB_URL と、その先の中継を確かめてください。", hub, err)
		}
		log(fmt.Sprintf("gasho-web tells of %s, which reaches this Gasho server", hub))
	}
	if hasPrepared {
		if err := Remove(l); err != nil {
			log(fmt.Sprintf("could not remove %s: %v", Dir(l), err))
		}
	}
	log(fmt.Sprintf("gasho-web serves the screen on port %d", webPort))
	return nil
}

// runLogged runs a gasho-web command (with Env), giving what it says to log line by line.
func runLogged(ctx context.Context, argv []string, dir string, timeout time.Duration, log func(string)) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c := exec.CommandContext(ctx, argv[0], argv[1:]...)
	c.Dir = dir
	c.Env = Env()
	out, err := c.CombinedOutput()
	for _, line := range strings.Split(strings.TrimSpace(strings.ToValidUTF8(string(out), "�")), "\n") {
		if line != "" {
			log("gasho-web: " + line)
		}
	}
	if ctx.Err() == context.DeadlineExceeded {
		return errors.New("時間がかかりすぎたので止めました")
	}
	if err != nil {
		return fmt.Errorf("%v%s", err, tail(string(out)))
	}
	return nil
}
