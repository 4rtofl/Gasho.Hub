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
	"strings"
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

func TestGoingBackOrToAVersionThatServesTheScreenAsksNothingOfGashoWeb(t *testing.T) {
	s := webSetup(t)
	releaseIn(t, install.VersionDir(s.layout, "1.0.4"), "1.0.4", false, true)
	r := newWebRun(t, s, "http://127.0.0.1:9/hub", PortSetting{}, func() []relay.NotFollowing { return []relay.NotFollowing{{Name: "mac"}} }, nil)
	r.u.Load()
	r.u.Start("1.0.4")
	equal(t, r.settled(t), UpdateExitCode)
	equal(t, r.asked.Load(), int64(0))
	equal(t, r.prepared.Load(), int64(0))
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
