// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
	"github.com/4rtofl/Gasho.Hub/go/internal/webrelease"
)

// serveWebRelease serves version as a release that moves to gasho-web: its manifest says gashoWeb, and its tarball has
// gasho-hub alone.
func serveWebRelease(t *testing.T, version string) (string, *atomic.Int64) {
	t.Helper()
	dir := t.TempDir()
	releaseIn(t, dir, version, false, false)
	out := filepath.Join(t.TempDir(), "t.tar.gz")
	if b, err := exec.Command("tar", "-czf", out, "-C", dir, "gasho-hub").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	tarball, err := os.ReadFile(out)
	must(t, err)
	sum := sha256.Sum256(tarball)
	file := "gasho-hub-" + install.Machine() + ".tar.gz"
	manifest := fmt.Sprintf(`{"version":"%s","gashoWeb":true,"platforms":{"%s":{"file":"%s","sha256":"%s","size":%d}}}`,
		version, install.Machine(), file, hex.EncodeToString(sum[:]), len(tarball))
	asked := &atomic.Int64{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hub/" + version + "/manifest.json":
			_, _ = w.Write([]byte(manifest))
		case "/hub/" + version + "/" + file:
			asked.Add(1)
			_, _ = w.Write(tarball)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/hub", asked
}

// webRun is an update from 1.1.0, which serves the screen, with the gasho-daemons and the port setting given; gasho-web
// is got ready by prepare (one that puts a folder in web-release/ by default).
type webRun struct {
	*updating
	prepared atomic.Int64
	asked    atomic.Int64
}

func newWebRun(t *testing.T, s setup, releases string, setting PortSetting, notFollowing func() []relay.NotFollowing, prepare func() error) *webRun {
	t.Helper()
	o := defaults()
	o.version = "1.1.0"
	o.releases = releases
	w := &webRun{updating: newRun(s, o)}
	w.u.o.PortSetting = func() PortSetting { return setting }
	// Where 1.1.0 serves its screen.
	w.u.o.HubPort = 7740
	w.u.o.WebReleases = "http://127.0.0.1:9/web"
	w.u.o.NotFollowing = func(context.Context) ([]relay.NotFollowing, error) {
		w.asked.Add(1)
		return notFollowing(), nil
	}
	w.u.o.PrepareWeb = func(_ context.Context, l install.Layout, base string) (webrelease.Prepared, error) {
		equal(t, base, "http://127.0.0.1:9/web")
		w.prepared.Add(1)
		if prepare != nil {
			if err := prepare(); err != nil {
				return webrelease.Prepared{}, err
			}
		}
		dir := filepath.Join(webrelease.Dir(l), "1.0.0")
		must(t, os.MkdirAll(dir, 0o755))
		return webrelease.Prepared{Version: "1.0.0", Dir: dir}, nil
	}
	return w
}

func webSetup(t *testing.T) setup {
	s := newSetup(t)
	releaseIn(t, install.VersionDir(s.layout, "1.1.0"), "1.1.0", false, true)
	must(t, SwitchTo(s.layout, "1.1.0"))
	return s
}

func none() []relay.NotFollowing { return []relay.NotFollowing{} }

func TestAnUpdateThatMovesToGashoWebGetsItReadyBeforeTheSwitch(t *testing.T) {
	s := webSetup(t)
	releases, asked := serveWebRelease(t, "1.2.0")
	r := newWebRun(t, s, releases, PortSetting{}, none, nil)
	r.u.Load()
	equal(t, r.u.Start("1.2.0")["ok"], true)
	equal(t, r.settled(t), UpdateExitCode)
	equal(t, r.steps(), []string{"install", "check", "drain", "restart"})
	equal(t, asked.Load(), int64(1))
	equal(t, r.prepared.Load(), int64(1))
	// Asked before anything was downloaded, and again once the commands under way were done.
	equal(t, r.asked.Load(), int64(2))
	// gasho-hub alone: no screen beside it.
	equal(t, CurrentVersion(s.layout), "1.2.0")
	equal(t, names(install.VersionDir(s.layout, "1.2.0")), []string{"gasho-hub"})
	equal(t, names(webrelease.Dir(s.layout)), []string{"1.0.0"})
}

func TestAnUpdateThatMovesToGashoWebWaitsForTheGashoDaemonsThatCannotFollow(t *testing.T) {
	s := webSetup(t)
	releases, asked := serveWebRelease(t, "1.2.0")
	r := newWebRun(t, s, releases, PortSetting{}, func() []relay.NotFollowing {
		return []relay.NotFollowing{{Name: "mac"}, {Name: "ubuntu", Said: true}}
	}, nil)
	r.u.Load()
	r.u.Start("1.2.0")
	equal(t, r.settled(t), -1)
	e := r.u.Info()["failed"].(map[string]any)["error"].(string)
	for _, want := range []string{"Gasho サーバーはこのまま動いています", "先に gasho-daemon を上げてください（mac）", "GASHO_HUB_URL でつないでいる gasho-daemon（ubuntu）", "ポートを 7742 にしてください"} {
		if !strings.Contains(e, want) {
			t.Errorf("%s: no %s", e, want)
		}
	}
	// Nothing downloaded, nothing changed.
	equal(t, asked.Load(), int64(0))
	equal(t, r.prepared.Load(), int64(0))
	equal(t, CurrentVersion(s.layout), "1.1.0")
	equal(t, names(s.layout.Versions), []string{"1.1.0"})
	equal(t, exists(webrelease.Dir(s.layout)), false)
}

// What a gasho-daemon follows by itself (4rtofl/Gasho.Daemon#389): another port or http:// to https:// on the host it
// registered with. For any other URL, the screen and the log say to register it again, with the URL when web.env has it.
func TestAnUpdateThatWaitsForAGashoDaemonSaysWhichURLsNeedItRegisteredAgain(t *testing.T) {
	for name, c := range map[string]struct {
		setting PortSetting
		server  string
	}{
		"web.env names the Gasho server": {PortSetting{WebHubURL: "https://gasho.example.ts.net:8443"}, "https://gasho.example.ts.net:8443"},
		"web.env does not name it":       {PortSetting{}, "<新しい URL>"},
	} {
		t.Run(name, func(t *testing.T) {
			s := webSetup(t)
			releases, _ := serveWebRelease(t, "1.2.0")
			r := newWebRun(t, s, releases, c.setting, func() []relay.NotFollowing { return []relay.NotFollowing{{Name: "mac"}} }, nil)
			var mu sync.Mutex
			var log []string
			r.u.o.Log = func(line string) {
				mu.Lock()
				defer mu.Unlock()
				log = append(log, line)
			}
			r.u.Load()
			r.u.Start("1.2.0")
			equal(t, r.settled(t), -1)
			shown := r.u.Info()["failed"].(map[string]any)["error"].(string)
			mu.Lock()
			logged := strings.Join(log, "\n")
			mu.Unlock()
			for _, want := range []string{
				"同じホストの中での変更（ポートの変更と、http:// から https:// への変更）だけです",
				"別のホストの URL や、https:// から http:// に変わるときは",
				"gasho-daemon register --server " + c.server + " --code <登録コード>",
			} {
				if !strings.Contains(shown, want) {
					t.Errorf("the screen: %s: no %s", shown, want)
				}
				if !strings.Contains(logged, want) {
					t.Errorf("the log: %s: no %s", logged, want)
				}
			}
		})
	}
}

// An update waits for no more than before: gasho-daemons that follow, whatever URL web.env has.
func TestAnUpdateDoesNotWaitForGashoDaemonsThatFollowWhateverURLWebEnvHas(t *testing.T) {
	s := webSetup(t)
	releases, _ := serveWebRelease(t, "1.2.0")
	r := newWebRun(t, s, releases, PortSetting{WebHubURL: "https://gasho.example.ts.net:8443"}, none, nil)
	r.u.Load()
	r.u.Start("1.2.0")
	equal(t, r.settled(t), UpdateExitCode)
	equal(t, CurrentVersion(s.layout), "1.2.0")
}

func TestAGashoDaemonThatConnectsDuringTheUpdateIsAskedAboutToo(t *testing.T) {
	s := webSetup(t)
	releases, _ := serveWebRelease(t, "1.2.0")
	var calls atomic.Int64
	r := newWebRun(t, s, releases, PortSetting{}, func() []relay.NotFollowing {
		if calls.Add(1) == 1 {
			return none()
		}
		return []relay.NotFollowing{{Name: "mac"}}
	}, nil)
	r.u.Load()
	r.u.Start("1.2.0")
	equal(t, r.settled(t), -1)
	if e := r.u.Info()["failed"].(map[string]any)["error"].(string); !strings.Contains(e, "（mac）") {
		t.Error(e)
	}
	// New commands are taken again; the gasho-web got ready is not kept.
	equal(t, r.held(), []string{Holding, ""})
	equal(t, CurrentVersion(s.layout), "1.1.0")
	equal(t, exists(webrelease.Dir(s.layout)), false)
}

func TestAnUpdateThatMovesToGashoWebStopsWhenGashoWebIsNotReady(t *testing.T) {
	s := webSetup(t)
	releases, _ := serveWebRelease(t, "1.2.0")
	r := newWebRun(t, s, releases, PortSetting{}, none, func() error {
		return errors.New("gasho-web のリリースがまだありません（http://127.0.0.1:9/web/latest.json が 404）。")
	})
	r.u.Load()
	r.u.Start("1.2.0")
	equal(t, r.settled(t), -1)
	e := r.u.Info()["failed"].(map[string]any)["error"].(string)
	equal(t, e, "画面を受け持つ gasho-web を用意できなかったので、更新をやめました（Gasho サーバーは 1.1.0 のまま、画面もこれまでどおり動いています）：gasho-web のリリースがまだありません（http://127.0.0.1:9/web/latest.json が 404）。")
	// The version downloaded for it is not kept either; new commands were never held.
	equal(t, CurrentVersion(s.layout), "1.1.0")
	equal(t, names(s.layout.Versions), []string{"1.1.0"})
	equal(t, r.held(), []string{})
	equal(t, exists(webrelease.Dir(s.layout)), false)
	// It can be tried again.
	equal(t, r.u.Start("1.2.0")["ok"], true)
	equal(t, r.settled(t), -1)
}

func TestAnUpdateThatMovesToGashoWebStopsForAPortHubEnvSaysThatGashoWebWants(t *testing.T) {
	s := webSetup(t)
	releases, asked := serveWebRelease(t, "1.2.0")
	r := newWebRun(t, s, releases, PortSetting{HubPort: "7740", HubEnv: "/home/u/.config/gasho/hub.env"}, none, nil)
	r.u.Load()
	r.u.Start("1.2.0")
	equal(t, r.settled(t), -1)
	e := r.u.Info()["failed"].(map[string]any)["error"].(string)
	equal(t, e, "hub.env（/home/u/.config/gasho/hub.env）に GASHO_HUB_PORT=7740 があるので、画面を gasho-web に分ける更新をやめました（Gasho サーバーはこのまま動いています）。gasho-web が 7740 を使うので、その行を消してから、もう一度更新してください（Gasho サーバーは 7742 に移ります）。")
	equal(t, asked.Load(), int64(0))
	equal(t, r.asked.Load(), int64(0))
}

func TestAGashoServerThatKeepsItsPortNeedsNoGashoDaemonToFollow(t *testing.T) {
	s := webSetup(t)
	releases, _ := serveWebRelease(t, "1.2.0")
	setting := PortSetting{HubPort: "8000", WebHubURL: "http://box:8000"}
	r := newWebRun(t, s, releases, setting, func() []relay.NotFollowing { return []relay.NotFollowing{{Name: "mac"}} }, nil)
	r.u.Load()
	r.u.Start("1.2.0")
	equal(t, r.settled(t), UpdateExitCode)
	equal(t, r.asked.Load(), int64(0))
	equal(t, r.prepared.Load(), int64(1))
}

// A gasho-daemon connected with GASHO_HUB_URL never follows; on 7742 already, the Gasho server leaves none behind.
func TestAGashoServerOn7742AlreadyNeedsNoGashoDaemonToFollow(t *testing.T) {
	s, r := screenless(t)
	releaseIn(t, install.VersionDir(s.layout, "1.2.1"), "1.2.1", false, false)
	r.u.o.HubPort = 7742
	r.u.o.PortSetting = func() PortSetting { return PortSetting{} }
	r.u.o.NotFollowing = func(context.Context) ([]relay.NotFollowing, error) {
		return []relay.NotFollowing{{Name: "ubuntu", Said: true}}, nil
	}
	r.u.o.PrepareWeb = func(context.Context, install.Layout, string) (webrelease.Prepared, error) {
		return webrelease.Prepared{}, nil
	}
	r.u.Load()
	r.u.Start("1.2.1")
	code := r.settled(t)
	equal(t, r.u.Info()["failed"], nil)
	equal(t, code, UpdateExitCode)
	equal(t, CurrentVersion(s.layout), "1.2.1")
}

func TestGoingBackOrToAVersionThatServesTheScreenAsksNothingOfGashoWeb(t *testing.T) {
	s := webSetup(t)
	releaseIn(t, install.VersionDir(s.layout, "1.0.4"), "1.0.4", false, true)
	r := newWebRun(t, s, "http://127.0.0.1:9/hub", PortSetting{}, func() []relay.NotFollowing { return []relay.NotFollowing{{Name: "mac"}} }, nil)
	r.u.Load()
	r.u.Start("1.0.4")
	equal(t, r.settled(t), UpdateExitCode)
	equal(t, r.asked.Load(), int64(0))
	equal(t, r.prepared.Load(), int64(0))
	// 1.0.4 serves the screen on gasho-web's port: gasho-web gives it up first.
	equal(t, r.web.calls(), []string{"stop"})
}

func TestAVersionInstalledAlreadyMovesToGashoWebWhenItHasNoScreen(t *testing.T) {
	s := webSetup(t)
	releaseIn(t, install.VersionDir(s.layout, "1.2.0"), "1.2.0", false, false)
	// Nothing is downloaded: the releases are not there.
	r := newWebRun(t, s, "http://127.0.0.1:9/hub", PortSetting{}, none, nil)
	r.u.Load()
	r.u.Start("1.2.0")
	equal(t, r.settled(t), UpdateExitCode)
	equal(t, r.prepared.Load(), int64(1))
	equal(t, CurrentVersion(s.layout), "1.2.0")
}

func TestThePortSettingSaysHowToKeepAPort(t *testing.T) {
	for _, c := range []struct {
		s    PortSetting
		want string
	}{
		{PortSetting{}, ""},
		{PortSetting{HubPort: "7742"}, ""},
		{PortSetting{HubPort: "8000", WebHubURL: "http://box:8000"}, ""},
		{PortSetting{HubPort: "7740", WebPort: "8080", WebHubURL: ""}, "に GASHO_HUB_URL=http://<このマシンのホスト名>:7740 と書いてから"},
		{PortSetting{HubPort: "8080", WebPort: "8080", WebHubURL: "http://box:8080"}, "gasho-web が 8080 を使うので、その行を消してから"},
		{PortSetting{HubPort: "8000", WebEnv: "/w/web.env"}, "その行を消して Gasho サーバーを 7742 に移すか、gasho-web の web.env（/w/web.env）に GASHO_HUB_URL=http://<このマシンのホスト名>:8000 と書いてから、もう一度更新してください。"},
	} {
		err := c.s.Check()
		if c.want == "" {
			if err != nil {
				t.Errorf("%+v: %v", c.s, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c.s, err)
		}
	}
}

func TestThePortSettingIsReadFromTheEnvironmentAndWebEnv(t *testing.T) {
	dir := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(dir, "gasho"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "gasho", "web.env"), []byte("GASHO_WEB_PORT=8080\nGASHO_HUB_URL=http://box:8000 # the server\n"), 0o644))
	env := map[string]string{"HOME": "/home/u", "XDG_CONFIG_HOME": dir, "GASHO_HUB_PORT": "8000"}
	getenv := func(k string) string { return env[k] }
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	got := PortSettingOf(getenv, lookup)
	equal(t, got, PortSetting{HubPort: "8000", HubEnv: filepath.Join(dir, "gasho", "hub.env"), WebEnv: filepath.Join(dir, "gasho", "web.env"), WebPort: "8080", WebHubURL: "http://box:8000"})
	env["GASHO_WEB_ENV"] = "off"
	delete(env, "GASHO_HUB_PORT")
	got = PortSettingOf(getenv, lookup)
	equal(t, got.WebEnv+got.WebPort+got.HubPort, "")
	equal(t, got.Moves(), true)
}

// ---- 1.2.0: the version that serves no screen ----

// screenless makes the setup of a version that serves no screen, 1.2.0, running: the one before, 1.1.0, served it.
func screenless(t *testing.T) (setup, *updating) {
	s := newSetup(t)
	releaseIn(t, install.VersionDir(s.layout, "1.1.0"), "1.1.0", false, true)
	releaseIn(t, install.VersionDir(s.layout, "1.2.0"), "1.2.0", false, false)
	must(t, SwitchTo(s.layout, "1.2.0"))
	o := defaults()
	o.version = "1.2.0"
	return s, newRun(s, o)
}

func TestGoingBackToAVersionThatServesTheScreenStopsGashoWebFirst(t *testing.T) {
	s, r := screenless(t)
	r.u.Load()
	r.u.Start("1.1.0")
	equal(t, r.settled(t), UpdateExitCode)
	equal(t, r.web.calls(), []string{"stop"})
	equal(t, CurrentVersion(s.layout), "1.1.0")
}

func TestGoingBackToAVersionBeforeThatServesNoScreenAsksForNoScreen(t *testing.T) {
	s, r := screenless(t)
	releaseIn(t, install.VersionDir(s.layout, "1.2.1"), "1.2.1", false, false)
	must(t, SwitchTo(s.layout, "1.2.1"))
	must(t, os.WriteFile(s.layout.UpdateFile, []byte(`{"from":"1.2.0","to":"1.2.1","at":1}`), 0o644))
	r.u.o.Version = "1.2.1"
	r.u.Load()
	equal(t, r.u.Info()["previous"], "1.2.0")
	r.u.Start("1.2.0")
	code := r.settled(t)
	equal(t, r.u.Info()["failed"], nil)
	equal(t, code, UpdateExitCode)
	equal(t, CurrentVersion(s.layout), "1.2.0")
	trial, _ := ReadTrial(s.layout.TrialFile)
	equal(t, []string{trial.From, trial.To}, []string{"1.2.1", "1.2.0"})
	// gasho-web goes on serving the screen.
	equal(t, r.web.calls(), []string{})
}

func TestGoingBackToAVersionThatServesTheScreenNeedsItsFiles(t *testing.T) {
	for _, file := range []string{"web/index.html", "web/build.json"} {
		t.Run(file, func(t *testing.T) {
			s, r := screenless(t)
			must(t, os.Remove(filepath.Join(install.VersionDir(s.layout, "1.1.0"), file)))
			r.u.Load()
			r.u.Start("1.1.0")
			equal(t, r.settled(t), -1)
			e := r.u.Info()["failed"].(map[string]any)["error"].(string)
			equal(t, e, "入れた Gasho サーバー 1.1.0 に "+file+" がありません。")
			equal(t, r.web.calls(), []string{})
			equal(t, CurrentVersion(s.layout), "1.2.0")
		})
	}
}

func TestGoingBackStopsWhenGashoWebDoesNotStop(t *testing.T) {
	s, r := screenless(t)
	r.web.failing["stop"] = errors.New("launchctl disable: failed")
	r.u.Load()
	r.u.Start("1.1.0")
	equal(t, r.settled(t), -1)
	e := r.u.Info()["failed"].(map[string]any)["error"].(string)
	equal(t, e, "gasho-web を止められなかったので、1.1.0 に戻るのをやめました：launchctl disable: failed")
	// Started again; this version stays, taking new commands again.
	equal(t, r.web.calls(), []string{"stop", "ensure"})
	equal(t, CurrentVersion(s.layout), "1.2.0")
	equal(t, r.held(), []string{Holding, ""})
}

func TestAnUpdateToANewerVersionLeavesGashoWebAsItIs(t *testing.T) {
	s, r := screenless(t)
	releaseIn(t, install.VersionDir(s.layout, "1.2.1"), "1.2.1", false, false)
	r.u.o.NotFollowing = func(context.Context) ([]relay.NotFollowing, error) { return none(), nil }
	r.u.o.PortSetting = func() PortSetting { return PortSetting{} }
	r.u.o.PrepareWeb = func(context.Context, install.Layout, string) (webrelease.Prepared, error) {
		return webrelease.Prepared{}, nil
	}
	r.u.Load()
	r.u.Start("1.2.1")
	equal(t, r.settled(t), UpdateExitCode)
	equal(t, r.web.calls(), []string{})
}

// onTrial is 1.2.0 on trial after from, as the service started it.
func onTrial(t *testing.T, s setup, r *updating, from string) {
	t.Helper()
	must(t, WriteJSON(s.layout.TrialFile, trialJSON(Trial{From: from, To: "1.2.0", At: 1, Starts: 1})))
	r.u.Load()
	equal(t, r.u.OnTrial(), true)
}

func TestAVersionThatServesNoScreenDoesNotTakeOverWithoutGashoWeb(t *testing.T) {
	s, r := screenless(t)
	// Not on trial (installed by install.sh, started again): nothing to check.
	r.u.Load()
	must(t, r.u.NotReadyForWeb())
	onTrial(t, s, r, "1.1.0")
	err := r.u.NotReadyForWeb()
	if err == nil || !strings.HasPrefix(err.Error(), "画面を受け持つ gasho-web が用意されていないので、Gasho サーバー 1.2.0 は 1.1.0 に戻ります（ポートも画面もそのまま）。") ||
		!strings.Contains(err.Error(), "GASHO_HUB_VERSION=1.1.0 sh") {
		t.Fatal(err)
	}
	// gasho-web got ready by 1.1.0.
	dir := filepath.Join(webrelease.Dir(s.layout), "1.0.0")
	must(t, os.MkdirAll(filepath.Join(dir, "web"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "web", "index.html"), nil, 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "gasho-web"), []byte("#!/bin/sh\n"), 0o755))
	must(t, r.u.NotReadyForWeb())
	must(t, webrelease.Remove(s.layout))
	// gasho-web installed (and stopped as this version went back to 1.1.0 before).
	current := filepath.Join(webrelease.WebRoot(), "current")
	must(t, os.MkdirAll(current, 0o755))
	must(t, os.WriteFile(filepath.Join(current, "gasho-web"), []byte("#!/bin/sh\n"), 0o755))
	must(t, r.u.NotReadyForWeb())
}

func TestAVersionThatServesNoScreenOnTrialAfterAnotherSuchNeedsNothingReady(t *testing.T) {
	s, r := screenless(t)
	releaseIn(t, install.VersionDir(s.layout, "1.1.9"), "1.1.9", false, false)
	onTrial(t, s, r, "1.1.9")
	must(t, r.u.NotReadyForWeb())
}

func TestGashoWebThatDoesNotStartOnTrialIsRecordedAndStopped(t *testing.T) {
	s, r := screenless(t)
	r.web.failing["ensure"] = errors.New("gasho-web が 60 秒のうちに 7740 で答えませんでした。")
	r.u.Load()
	// Not on trial: said, nothing recorded.
	if err := r.u.EnsureWeb(context.Background()); err == nil {
		t.Fatal("no error")
	}
	equal(t, exists(s.layout.LastErrorFile), false)
	equal(t, r.web.calls(), []string{"ensure"})
	onTrial(t, s, r, "1.1.0")
	err := r.u.EnsureWeb(context.Background())
	want := "画面を受け持つ gasho-web を起動できなかったので、前の版に戻ります：gasho-web が 60 秒のうちに 7740 で答えませんでした。"
	if err == nil || err.Error() != want {
		t.Fatal(err)
	}
	equal(t, r.web.calls(), []string{"ensure", "ensure", "stop"})
	last, ok := readJSON(s.layout.LastErrorFile)
	equal(t, ok, true)
	equal(t, last["message"], want)
	// Its next start goes back to 1.1.0 with why.
	equal(t, StartOnTrial(s.layout, "1.2.0", func(string) {}, 2), "1.1.0")
	back, ok := ReadRecord(s.layout.RollbackFile)
	equal(t, ok, true)
	equal(t, *back.Error, want)
}

// The version before serves no screen either: gasho-web, stopped, would leave no screen at all.
func TestGashoWebThatDoesNotStartOnTrialIsLeftForAVersionBeforeThatServesNoScreen(t *testing.T) {
	s, r := screenless(t)
	releaseIn(t, install.VersionDir(s.layout, "1.1.9"), "1.1.9", false, false)
	r.web.failing["ensure"] = errors.New("gasho-web が教える Gasho サーバー（http://box:7742）につながりませんでした")
	onTrial(t, s, r, "1.1.9")
	err := r.u.EnsureWeb(context.Background())
	want := "画面を受け持つ gasho-web を起動できなかったので、前の版に戻ります：gasho-web が教える Gasho サーバー（http://box:7742）につながりませんでした"
	if err == nil || err.Error() != want {
		t.Fatal(err)
	}
	equal(t, r.web.calls(), []string{"ensure"})
	equal(t, StartOnTrial(s.layout, "1.2.0", func(string) {}, 2), "1.1.9")
	back, ok := ReadRecord(s.layout.RollbackFile)
	equal(t, ok, true)
	equal(t, *back.Error, want)
}

func TestGoingBackByItselfToAVersionThatServesTheScreenStopsGashoWeb(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemctl stands in for the service manager")
	}
	s, _ := screenless(t)
	// gasho-web's service, and a systemctl that says what it was asked.
	unit := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "systemd", "user", "gasho-web.service")
	must(t, os.MkdirAll(filepath.Dir(unit), 0o755))
	must(t, os.WriteFile(unit, []byte("[Service]\n"), 0o644))
	bin := t.TempDir()
	asked := filepath.Join(bin, "asked")
	must(t, os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\necho \"$*\" >>"+asked+"\n"), 0o755))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	must(t, WriteJSON(s.layout.TrialFile, trialJSON(Trial{From: "1.1.0", To: "1.2.0", At: 1, Starts: 1})))
	equal(t, StartOnTrial(s.layout, "1.2.0", func(string) {}, 2), "1.1.0")
	said, err := os.ReadFile(asked)
	must(t, err)
	equal(t, string(said), "--user stop gasho-web\n--user disable gasho-web\n")
	// Back from one that serves no screen either: gasho-web stays.
	must(t, os.Remove(asked))
	releaseIn(t, install.VersionDir(s.layout, "1.1.9"), "1.1.9", false, false)
	must(t, SwitchTo(s.layout, "1.2.0"))
	must(t, WriteJSON(s.layout.TrialFile, trialJSON(Trial{From: "1.1.9", To: "1.2.0", At: 1, Starts: 1})))
	equal(t, StartOnTrial(s.layout, "1.2.0", func(string) {}, 3), "1.1.9")
	equal(t, exists(asked), false)
}

// gasho-web is started by the Gasho server on trial, and once after a version that serves the screen went back to it;
// otherwise it starts by itself as a service, and one its user stopped is left stopped.
func TestGashoWebIsStartedOnTrialAndOnceAfterGoingBackOnly(t *testing.T) {
	s, r := screenless(t)
	r.u.Load()
	equal(t, r.u.StartsWeb(), false)
	// 1.1.0 failed as it started, and went back to 1.2.0 by itself.
	must(t, WriteJSON(s.layout.RollbackFile, object{{"from", "1.1.0"}, {"to", "1.2.0"}, {"error", "x"}, {"at", int64(5)}}))
	equal(t, r.u.StartsWeb(), true)
	r.web.failing["ensure"] = errors.New("did not answer")
	if err := r.u.EnsureWeb(context.Background()); err == nil {
		t.Fatal("no error")
	}
	// Once, whether it started or not.
	equal(t, r.u.StartsWeb(), false)
	// A later rollback is another.
	must(t, WriteJSON(s.layout.RollbackFile, object{{"from", "1.1.0"}, {"to", "1.2.0"}, {"error", "x"}, {"at", int64(9)}}))
	equal(t, r.u.StartsWeb(), true)
	// Back from a version that serves no screen either: gasho-web was not stopped for it.
	releaseIn(t, install.VersionDir(s.layout, "1.1.9"), "1.1.9", false, false)
	must(t, WriteJSON(s.layout.RollbackFile, object{{"from", "1.1.9"}, {"to", "1.2.0"}, {"error", "x"}, {"at", int64(12)}}))
	equal(t, r.u.StartsWeb(), false)
	// On trial: always.
	onTrial(t, s, r, "1.1.0")
	equal(t, r.u.StartsWeb(), true)
}
