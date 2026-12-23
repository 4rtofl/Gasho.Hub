// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package selfupdate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/4rtofl/Gasho.Hub/go/internal/config"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/origins"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
	"github.com/4rtofl/Gasho.Hub/go/internal/webrelease"
)

// The update to a version that moves to gasho-web (its manifest says gashoWeb: 4rtofl/Gasho.Epic#4, Gasho.Hub#29):
// that version serves no screen; gasho-web serves it on 7740, and the Gasho server moves to 7742, unless hub.env says
// its port. The version that runs now, which serves the screen on 7740, checks before anything changes that the move
// leaves no one behind, and gets gasho-web ready (package webrelease); the version it switches to installs and starts
// gasho-web once it has moved off 7740. Whatever fails here, this version stays as it is, on its port, with its screen.

// HubPort is the port of the Gasho server once it moves to gasho-web, unless hub.env says another
// (4rtofl/Gasho.Epic#4: 7741 is gasho-daemon's port for Claude Code's hooks).
const HubPort = config.DefaultPort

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
// follows the Gasho server to its new port. It says too which URLs a gasho-daemon does not follow to, and how to
// register it again then: with server, the URL gasho-web tells of (web.env's GASHO_HUB_URL, "" when it is not set).
func NotFollowingError(list []relay.NotFollowing, server string) error {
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
	if server == "" {
		server = "<新しい URL>"
	}
	return fmt.Errorf("%s済んでから、もう一度更新してください。更新のあとに gasho-daemon が自分で付いていくのは、同じホストの中での変更（ポートの変更と、http:// から https:// への変更）だけです。別のホストの URL や、https:// から http:// に変わるときは、更新のあとに、その機械で gasho-daemon register --server %s --code <登録コード> を実行して、登録し直してください。", text, server)
}

// readyToMove checks, before an update to a version that moves to gasho-web, that the port setting allows it and, when
// the Gasho server moves to another port than the one it is on, that every gasho-daemon connected follows it.
func (u *Updater) readyToMove(ctx context.Context) (PortSetting, error) {
	s := u.o.PortSetting()
	if err := s.Check(); err != nil {
		return s, err
	}
	if !s.Moves() || u.o.HubPort == HubPort {
		return s, nil
	}
	if u.o.NotFollowing == nil {
		return s, nil
	}
	list, err := u.o.NotFollowing(ctx)
	if err != nil {
		return s, fmt.Errorf("つながっている gasho-daemon を確かめられなかったので、更新をやめました：%v", err)
	}
	return s, NotFollowingError(list, s.WebHubURL)
}

// ---- since 1.2.0: gasho-web serves the screen ----

// WebControl starts and stops gasho-web (package webrelease), for the version that serves no screen.
type WebControl interface {
	// Ensure has gasho-web serve the screen: installs the one in web-release/, and starts its service unless it
	// answers already.
	Ensure(ctx context.Context) error
	// Stop stops gasho-web's service and keeps it from starting with the machine, for a version that serves the
	// screen itself on its port.
	Stop(ctx context.Context) error
	// Answers says whether gasho-web answers on its port now.
	Answers(ctx context.Context) bool
}

// webControl is WebControl on this machine: gasho-web on the port web.env gives it, telling of this Gasho server on
// hubPort.
type webControl struct {
	l       install.Layout
	hubPort int
	setting func() PortSetting
	log     func(string)
}

func (w webControl) Ensure(ctx context.Context) error {
	return webrelease.Ensure(ctx, w.l, w.setting().webPort(), w.hubPort, w.log)
}

func (w webControl) Stop(ctx context.Context) error { return webrelease.Stop(ctx) }

func (w webControl) Answers(ctx context.Context) bool {
	return webrelease.Answers(ctx, w.setting().webPort(), 0)
}

// WebStartedFile is the rollback (its at) after which this Gasho server started gasho-web again (StartsWeb), so that
// it does so once.
func WebStartedFile(l install.Layout) string { return filepath.Join(l.Root, "web-started.json") }

// StartsWeb says whether this start of the Gasho server starts gasho-web's service: on trial, as it takes the screen
// over; and once after a version that serves the screen itself went back to it by itself (rollback.json), as gasho-web
// was stopped for that version. Otherwise gasho-web, enabled as a service, starts by itself with the login or the
// machine: one stopped by its user is left stopped (4rtofl/Gasho.Hub#29).
func (u *Updater) StartsWeb() bool {
	if u.OnTrial() {
		return true
	}
	back, ok := ReadRecord(u.Layout().RollbackFile)
	if !ok || back.To != u.o.Version || !ServesScreen(install.VersionDir(u.Layout(), back.From)) {
		return false
	}
	done, ok := readJSON(WebStartedFile(u.Layout()))
	at, _ := done["rollbackAt"].(float64)
	return !ok || int64(at) != back.At
}

// webStarted records that gasho-web was started again after the rollback on record.
func (u *Updater) webStarted() {
	if back, ok := ReadRecord(u.Layout().RollbackFile); ok {
		_ = WriteJSON(WebStartedFile(u.Layout()), object{{"rollbackAt", back.At}})
	}
}

// WebAnswers says whether gasho-web answers on its port (WebControl.Answers).
func (u *Updater) WebAnswers(ctx context.Context) bool { return u.o.Web.Answers(ctx) }

// NotReadyForWeb is why this version, on trial after one that served the screen itself, does not take over from it:
// no gasho-web was got ready (web-release/) nor is installed. The version before (1.1.0 and after) gets it ready as it
// updates; 1.0.x, the TypeScript one and install.sh do not. Checked before the port is taken: it goes back at once.
func (u *Updater) NotReadyForWeb() error {
	u.mu.Lock()
	trial, has := u.s.trial, u.s.hasTrial
	u.mu.Unlock()
	if !has || !ServesScreen(install.VersionDir(u.Layout(), trial.From)) {
		return nil
	}
	if _, ok := webrelease.Find(u.Layout()); ok {
		return nil
	}
	if _, ok := webrelease.Installed(); ok {
		return nil
	}
	return fmt.Errorf("画面を受け持つ gasho-web が用意されていないので、Gasho サーバー %s は %s に戻ります（ポートも画面もそのまま）。%s へは、Gasho サーバー 1.1.0 以降の「端末」の画面から上げてください（1.0.x・TypeScript 版からは、先に %s で 1.1.0 を入れてください）。", u.o.Version, trial.From, u.o.Version, "curl -fsSL "+install.ReleasesBase()+"/install.sh | GASHO_HUB_VERSION=1.1.0 sh")
}

// ManagesWeb says whether this Gasho server starts gasho-web: installed by install.sh and run as the service.
func (u *Updater) ManagesWeb() bool { return u.managed() && u.o.Setup.Service }

// EnsureWeb has gasho-web serve the screen (WebControl.Ensure). On trial, when it cannot, why is recorded, and gasho-web
// is stopped for a version before that serves the screen itself, which takes the port back as this one ends. One that
// serves no screen needs gasho-web left as it is.
func (u *Updater) EnsureWeb(ctx context.Context) error {
	err := u.o.Web.Ensure(ctx)
	u.mu.Lock()
	trial, onTrial := u.s.trial, u.s.hasTrial
	u.mu.Unlock()
	if !onTrial {
		u.webStarted()
		return err
	}
	if err == nil {
		return nil
	}
	err = fmt.Errorf("画面を受け持つ gasho-web を起動できなかったので、前の版に戻ります：%v", err)
	u.RecordFailure(err.Error())
	if ServesScreen(install.VersionDir(u.Layout(), trial.From)) {
		if serr := u.o.Web.Stop(ctx); serr != nil {
			u.o.Log(fmt.Sprintf("could not stop gasho-web: %v", serr))
		}
	}
	return err
}
