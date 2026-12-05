package selfupdate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/4rtofl/Gasho.Hub/go/internal/config"
	"github.com/4rtofl/Gasho.Hub/go/internal/origins"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// The update to a version that moves to gasho-web (its manifest says gashoWeb: 4rtofl/Gasho.Epic#4, Gasho.Hub#29):
// that version serves no screen; gasho-web serves it on 7740, and the Gasho server moves to 7742, unless hub.env says
// its port. The version that runs now, which serves the screen on 7740, checks before anything changes that the move
// leaves no one behind, and gets gasho-web ready (package webrelease); the version it switches to installs and starts
// gasho-web once it has moved off 7740. Whatever fails here, this version stays as it is, on its port, with its screen.

// HubPort is the port of the Gasho server once it moves to gasho-web, unless hub.env says another
// (4rtofl/Gasho.Epic#4: 7741 is gasho-daemon's port for Claude Code's hooks).
const HubPort = 7742

// PortSetting is what decides where the Gasho server and gasho-web listen after the move.
type PortSetting struct {
	// HubPort is GASHO_HUB_PORT ("" when it is not set: the Gasho server moves to HubPort).
	HubPort string
	// HubEnv is hub.env ("" when it is not read).
	HubEnv string
	// WebEnv is gasho-web's web.env ("" when it is not read), and what it says of GASHO_WEB_PORT and GASHO_HUB_URL.
	WebEnv    string
	WebPort   string
	WebHubURL string
}

// WebEnvFile is gasho-web's web.env, as gasho-web finds it: GASHO_WEB_ENV, or $XDG_CONFIG_HOME/gasho/web.env
// (~/.config/gasho/web.env); "" for GASHO_WEB_ENV=off.
func WebEnvFile(getenv func(string) string) string {
	switch v := getenv("GASHO_WEB_ENV"); v {
	case "off":
		return ""
	case "":
	default:
		return v
	}
	dir := getenv("XDG_CONFIG_HOME")
	if dir == "" {
		dir = filepath.Join(getenv("HOME"), ".config")
	}
	return filepath.Join(dir, "gasho", "web.env")
}

// PortSettingOf reads the setting from the environment (hub.env is read into it) and web.env.
func PortSettingOf(getenv func(string) string, lookup func(string) (string, bool)) PortSetting {
	s := PortSetting{HubEnv: config.EnvFile(getenv), WebEnv: WebEnvFile(getenv)}
	if v, ok := lookup("GASHO_HUB_PORT"); ok {
		s.HubPort = strings.TrimSpace(v)
	}
	if s.WebEnv != "" {
		config.ReadEnvFile(s.WebEnv, func(name, value string) {
			switch name {
			case "GASHO_WEB_PORT":
				s.WebPort = value
			case "GASHO_HUB_URL":
				s.WebHubURL = value
			}
		}, func(string) {})
	}
	return s
}

// PortSettingFromEnv is PortSettingOf this process's environment.
func PortSettingFromEnv() PortSetting { return PortSettingOf(os.Getenv, os.LookupEnv) }

// Moves says whether the Gasho server moves to HubPort (hub.env does not say its port).
func (s PortSetting) Moves() bool { return s.HubPort == "" }

func (s PortSetting) webPort() int {
	if n, err := origins.ParsePort(s.WebPort); s.WebPort != "" && err == nil {
		return n
	}
	return origins.DefaultWebPort
}

func (s PortSetting) hubEnvShown() string {
	if s.HubEnv == "" {
		return "環境変数"
	}
	return "hub.env（" + s.HubEnv + "）"
}

func (s PortSetting) webEnvShown() string {
	if s.WebEnv == "" {
		return "gasho-web の web.env"
	}
	return "gasho-web の web.env（" + s.WebEnv + "）"
}

// Check says why the move cannot go on with this setting, in words for the screen; nil when it can. When the Gasho
// server keeps the port hub.env gives, gasho-web must not want it, and must be told where the Gasho server is unless
// it is HubPort (gasho-web's default). The Gasho server never writes web.env.
func (s PortSetting) Check() error {
	if s.Moves() {
		return nil
	}
	port, err := strconv.ParseUint(s.HubPort, 10, 16)
	if err != nil {
		return nil // FromEnv refused it already; this version would not run.
	}
	stop := fmt.Sprintf("%sに GASHO_HUB_PORT=%s があるので、画面を gasho-web に分ける更新をやめました（Gasho サーバーはこのまま動いています）。", s.hubEnvShown(), s.HubPort)
	if int(port) == s.webPort() {
		return fmt.Errorf("%sgasho-web が %d を使うので、その行を消してから、もう一度更新してください（Gasho サーバーは %d に移ります）。", stop, port, HubPort)
	}
	if int(port) == HubPort || s.WebHubURL != "" {
		return nil
	}
	return fmt.Errorf("%sその行を消して Gasho サーバーを %d に移すか、%sに GASHO_HUB_URL=http://<このマシンのホスト名>:%d と書いてから、もう一度更新してください。", stop, HubPort, s.webEnvShown(), port)
}

// NotFollowingError is why the move waits for the gasho-daemons connected, in words for the screen; nil when every one
// follows the Gasho server to its new port.
func NotFollowingError(list []relay.NotFollowing) error {
	if len(list) == 0 {
		return nil
	}
	var old, byURL []string
	for _, d := range list {
		if d.Said {
			byURL = append(byURL, d.Name)
		} else {
			old = append(old, d.Name)
		}
	}
	text := fmt.Sprintf("つながっている gasho-daemon のうち、Gasho サーバーが %d に移ったあとにつなぎ直せないものがあるので、更新をやめました（Gasho サーバーはこのまま動いています）。", HubPort)
	if len(old) > 0 {
		text += fmt.Sprintf("先に gasho-daemon を上げてください（%s）。", strings.Join(old, "、"))
	}
	if len(byURL) > 0 {
		text += fmt.Sprintf("GASHO_HUB_URL でつないでいる gasho-daemon（%s）は、つなぎ先を覚え直せないので、GASHO_HUB_URL を外すか、ポートを %d にしてください。", strings.Join(byURL, "、"), HubPort)
	}
	return fmt.Errorf("%s済んでから、もう一度更新してください。", text)
}

// readyToMove checks, before an update to a version that moves to gasho-web, that the port setting allows it and, when
// the Gasho server moves, that every gasho-daemon connected follows it.
func (u *Updater) readyToMove(ctx context.Context) (PortSetting, error) {
	s := u.o.PortSetting()
	if err := s.Check(); err != nil {
		return s, err
	}
	if !s.Moves() {
		return s, nil
	}
	if u.o.NotFollowing == nil {
		return s, nil
	}
	list, err := u.o.NotFollowing(ctx)
	if err != nil {
		return s, fmt.Errorf("つながっている gasho-daemon を確かめられなかったので、更新をやめました：%v", err)
	}
	return s, NotFollowingError(list)
}
