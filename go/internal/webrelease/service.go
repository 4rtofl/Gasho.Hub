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

// HubPortSaid is the port of the Gasho server gasho-web on port says it is (WellKnownPath, asked on the loopback);
// 0 with no error when it does not tell the loopback (403).
func HubPortSaid(ctx context.Context, port int) (int, error) {
	u := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) + WellKnownPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 64*1024))
	if res.StatusCode == http.StatusForbidden {
		return 0, nil
	}
	var said struct {
		Hub string `json:"hub"`
	}
	if res.StatusCode != http.StatusOK || json.Unmarshal(body, &said) != nil {
		return 0, fmt.Errorf("%s が HTTP %d で答えました", WellKnownPath, res.StatusCode)
	}
	hub, err := url.Parse(said.Hub)
	if err != nil || hub.Host == "" {
		return 0, fmt.Errorf("%s が Gasho サーバーの所を言いませんでした（%q）", WellKnownPath, said.Hub)
	}
	p := hub.Port()
	if p == "" {
		if hub.Scheme == "https" {
			return 443, nil
		}
		return 80, nil
	}
	return strconv.Atoi(p)
}

// Ensure has gasho-web serve the screen on webPort, telling of the Gasho server on hubPort: the gasho-web in
// web-release/ is installed (its `install`, as install.sh runs it) and taken away from there; then, unless gasho-web
// answers already, its service is enabled again and started (`service install`). It ends once gasho-web answers and
// says where the Gasho server is. log takes what it says.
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
	// Not answering (yet): its service, stopped and disabled as this Gasho server went back to a version that served the
	// screen, is not started again by an install of the version installed already. `service install` starts it, or
	// restarts it when it runs already.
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
	said, err := HubPortSaid(ctx, webPort)
	if err != nil {
		return fmt.Errorf("gasho-web に Gasho サーバーの所を尋ねられませんでした：%v", err)
	}
	if said != 0 && said != hubPort {
		return fmt.Errorf("gasho-web が教える Gasho サーバーのポート（%d）が、このポート（%d）と違います。gasho-web の web.env の GASHO_HUB_URL を直してください。", said, hubPort)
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
