// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package serve starts gasho-hub (`start`), as src/serve.rs of the Rust gasho-hub does: it binds the port, opens
// hub.db (and migrates it), makes the Laravel Go application, and serves with a plain net/http server, in front of
// the application, the relay (a request to open a WebSocket), the API (/api/..., the application) and the files of the
// screen (any other path). The timers run beside it, outside Laravel Go (package timers).
//
// The application is an http.Handler (*laravel.App); App.Serve would make the server itself with the application as
// its only handler, and run Laravel Go's own Ticks, so gasho-hub makes its own http.Server instead.
package serve

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/catalog"
	"github.com/4rtofl/Gasho.Hub/go/internal/config"
	"github.com/4rtofl/Gasho.Hub/go/internal/files"
	"github.com/4rtofl/Gasho.Hub/go/internal/hubdb"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/latest"
	"github.com/4rtofl/Gasho.Hub/go/internal/machinehost"
	"github.com/4rtofl/Gasho.Hub/go/internal/media"
	"github.com/4rtofl/Gasho.Hub/go/internal/netallow"
	"github.com/4rtofl/Gasho.Hub/go/internal/origins"
	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
	"github.com/4rtofl/Gasho.Hub/go/internal/port"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
	"github.com/4rtofl/Gasho.Hub/go/internal/selfupdate"
	"github.com/4rtofl/Gasho.Hub/go/internal/service"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
	"github.com/4rtofl/Gasho.Hub/go/internal/timers"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
	"github.com/4rtofl/Gasho.Hub/go/internal/webport"
	"github.com/4rtofl/Gasho.Hub/go/internal/ws"
)

// ErrPortInUse is the error of a port another program listens on (another Gasho server, the one being replaced and
// still running). It is not a failure of a version on trial: the service tries again.
var ErrPortInUse = port.ErrInUse

// Start serves until ctx ends, then stops taking connections and starting timers, and waits for the requests, the
// WebSocket connections and the timers' runs in progress within one deadline (Laravel Go's server shutdown timeout:
// 20 s, as no setting of the shell reaches it). A version on trial (started by an update) is confirmed once it has
// been up for a while with its checks passed; when it fails to start, why is kept for the version before (package
// selfupdate).
func Start(ctx context.Context, cfg config.Config, setup selfupdate.Setup) error {
	w := &wiring{}
	u := newUpdater(cfg, setup, w)
	u.Load()
	err := serve(ctx, cfg, u, w)
	switch {
	// Another Gasho server on the port (the one being replaced, still running) is not a failure of this version: the
	// service tries again.
	case err == nil, errors.Is(err, ErrPortInUse):
		u.StoppedOnTrial()
	default:
		u.RecordFailure(err.Error())
	}
	return err
}

// wiring is what the updater reaches once serve has made it: the database to copy, and the relay.
type wiring struct {
	mu     sync.Mutex
	appCtx context.Context
	hub    *relay.Hub
}

func (w *wiring) get() (context.Context, *relay.Hub) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.appCtx, w.hub
}

func (w *wiring) set(appCtx context.Context, hub *relay.Hub) {
	w.mu.Lock()
	w.appCtx, w.hub = appCtx, hub
	w.mu.Unlock()
}

// newUpdater is the update of this Gasho server: how it was installed, and the database it copies.
func newUpdater(cfg config.Config, setup selfupdate.Setup, w *wiring) *selfupdate.Updater {
	return selfupdate.New(selfupdate.Options{
		Setup:    setup,
		Version:  version.Version,
		Node:     service.Node(),
		Releases: install.ReleasesBase(),
		DBFile:   cfg.DBFile,
		CopyDB: func(_ context.Context, to string) error {
			appCtx, _ := w.get()
			if appCtx == nil {
				return errors.New("the database is not open yet")
			}
			return app.CopyDB(appCtx, to)
		},
		InFlight: func() int {
			if _, hub := w.get(); hub != nil {
				return hub.InFlight()
			}
			return 0
		},
		Hold: func(why string) {
			if _, hub := w.get(); hub != nil {
				hub.Hold(why)
			}
		},
		Changed: func() {
			if _, hub := w.get(); hub != nil {
				hub.ServerChanged()
			}
		},
		Exit:  os.Exit,
		Drain: selfupdate.Drain,
		Poll:  selfupdate.DrainPoll,
	})
}

// failOnStart: for the checks of the trial (scripts/check-install.sh, check-update.sh), the version named in
// GASHO_HUB_FAIL_ON_START fails as it starts, so that it goes back to the one before.
func failOnStart() error {
	if os.Getenv("GASHO_HUB_FAIL_ON_START") == version.Version {
		return fmt.Errorf("GASHO_HUB_FAIL_ON_START=%s: stopped as told", version.Version)
	}
	return nil
}

// selfCheck is how a version on trial checks itself before it is confirmed: it answers (any answer counts: a narrow
// GASHO_ALLOW_NETS answers 403 to the loopback).
func selfCheck(cfg config.Config) error {
	host := cfg.Host
	switch host {
	case "0.0.0.0", "":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	asked := func() error {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(cfg.Port)), 10*time.Second)
		if err != nil {
			return err
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		if _, err := c.Write([]byte("GET /api/health HTTP/1.0\r\nHost: localhost\r\n\r\n")); err != nil {
			return err
		}
		head := make([]byte, 12)
		if _, err := io.ReadFull(c, head); err != nil {
			return err
		}
		if !strings.HasPrefix(string(head), "HTTP/") {
			return errors.New("not an HTTP answer")
		}
		return nil
	}
	if err := asked(); err != nil {
		if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
			return errors.New("/api/health に答えませんでした：時間切れ")
		}
		return fmt.Errorf("/api/health に答えませんでした：%v", err)
	}
	return nil
}

func serve(ctx context.Context, cfg config.Config, u *selfupdate.Updater, w *wiring) error {
	if err := failOnStart(); err != nil {
		return err
	}
	allowNets := netallow.ParseNets(cfg.AllowNets)
	allow, err := netallow.New(allowNets)
	if err != nil {
		return err
	}
	// Updated to from a version that serves the screen itself: back at once, its port left as it is.
	if err := u.CannotTakeOver(); err != nil {
		return err
	}
	// Before the database: another Gasho server on the port is not a failure of this version.
	listener, err := Bind(cfg.Host, cfg.Port)
	if err != nil {
		return err
	}
	defer listener.Close()
	application, err := app.New(cfg.DBFile)
	if err != nil {
		return err
	}
	defer application.Close()
	if _, err := app.Migrate(ctx, application); err != nil {
		return err
	}
	appCtx := application.Context(context.Background())
	// Old rows are forgotten as the server starts, and every hour after (Timers). They may wait: on a full disk, the
	// Gasho server starts all the same.
	if err := store.Prune(appCtx, auth.NowMs()); err != nil {
		hublog.Warnf("hub.db: cannot forget old rows: %v", err)
	}
	// Then the free pages they left, when there are many, are given back to the disk, once, before the relay and the
	// requests reach hub.db (hubdb.Shrink). They too may wait.
	shrink(appCtx)
	devices, err := db.SelectOne[int64](appCtx, "SELECT count(*) FROM devices")
	if err != nil {
		return err
	}
	f, err := newFeatures(appCtx, cfg.PluginsDir, cfg.PluginCacheDir, u)
	if err != nil {
		return err
	}
	f.host = machinehost.Host()

	// The WebSocket connections end when the server stops (a hijacked connection is not one that Shutdown waits for).
	relayCtx, stopRelay := context.WithCancel(context.Background())
	defer stopRelay()
	src := f.sources()
	// The plugins' hub parts run in gasho-plugin-host, beside gasho-hub in a release (4rtofl/Gasho.Hub#335).
	host := cfg.PluginHost
	if host == "" {
		host = install.PluginHostIn(filepath.Dir(install.ThisProgram()))
	}
	src.PluginHost = &relay.PluginHost{Path: host, CacheDir: cfg.PluginHostCacheDir, DataDir: cfg.PluginDataDir}
	hub, err := relay.New(appCtx, src)
	if err != nil {
		return err
	}
	w.set(appCtx, hub)
	f.start(relayCtx, appCtx, hub)
	app.OnDevices(app.DeviceEvents{Revoked: hub.DeviceRevoked, Renamed: hub.DeviceRenamed, HandedOver: hub.HandedOver})
	app.AllowOrigins(cfg.Origins)
	web := webport.Read(os.Getenv, hublog.Warn)
	hubURL := func(host string) string { return web.HubURL(host, cfg.Port) }
	relay := &ws.Relay{Serve: hub.Serve, Context: relayCtx, Permits: cfg.Origins.Permits}
	server := &http.Server{
		Handler:           Allow(allow, webport.WellKnown(hubURL, Handler(application, relay, screen(appCtx, hub, f.files(appCtx, hubURL), cfg.Origins)))),
		ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:          hublog.HTTPErrors(),
	}
	logger := hublog.Slog()
	// The timers' runs reach the database through the application's context, not through a request's.
	running := timers.Start(appCtx, logger, hublog.Crash, placed(append(Timers(),
		// Read once as the relay started (f.start); again every interval from now.
		timers.Timer{Name: "catalog", Every: catalog.ReadEvery, Run: func(ctx context.Context) error {
			f.catalog.Read(ctx, 0)
			return nil
		}},
		timers.Timer{Name: "latest", Every: latest.Interval, Run: func(ctx context.Context) error {
			if f.latest != nil {
				f.latest.Check(ctx, false)
			}
			return nil
		}},
	))...)

	hublog.Start(fmt.Sprintf("gasho-hub %s listening on %s (db: %s)", version.Version, listener.Addr(), cfg.DBFile))
	hublog.Logf("allowed networks: %s", strings.Join(allowNets, ", "))
	hublog.Logf("allowed screens: gasho-web on port %d%s", cfg.Origins.WebPort, strings.Join(append([]string{""}, cfg.Origins.Extra...), ", "))
	if devices == 0 {
		hublog.Log(`no devices are registered yet; run "gasho-hub pair" to get a code`)
	}
	if u.OnTrial() {
		// Confirmed once up for a while with its checks passed; else it ends, and its next start goes back.
		trialMs := selfupdate.TrialMsFromEnv()
		hublog.Logf("on trial: confirmed in %d s if all is well", trialMs/1000)
		trial := time.AfterFunc(time.Duration(trialMs)*time.Millisecond, func() {
			defer hublog.Crash()
			if err := selfCheck(cfg); err != nil {
				hublog.Errorf("stopped: %v", err)
				u.RecordFailure(err.Error())
				os.Exit(1)
			}
			u.Confirm()
		})
		defer trial.Stop()
	} else {
		u.Prune()
	}
	// gasho-web's port, once it is free, for as long as this Gasho server serves.
	takerCtx, stopTaker := context.WithCancel(ctx)
	taken := make(chan struct{})
	hublog.Go(func() {
		defer close(taken)
		takeWebPort(takerCtx, cfg, web.Port, OnWebPort(allow, hubURL))
	})
	defer func() {
		stopTaker()
		<-taken
	}()
	served := make(chan error, 1)
	hublog.Go(func() { served <- server.Serve(listener) })
	select {
	case err := <-served:
		_ = running.Stop(context.Background())
		return err
	case <-ctx.Done():
	}
	return stop(application, server, func() {
		hub.Stop()
		stopRelay()
	}, relay, hub.Wait, running)
}

// takeWebPort has gasho-web's port taken once it is free (webport.Taker), and serves handler there until ctx ends; not
// when it is told not to (GASHO_WEB_PORT=0), or the port is this Gasho server's own.
func takeWebPort(ctx context.Context, cfg config.Config, port int, handler http.Handler) {
	if port == 0 || port == cfg.Port {
		return
	}
	wait := time.Duration(0)
	if webport.Installed(os.Getenv) {
		wait = webport.FreeFor
	}
	webport.Taker{Host: cfg.Host, Port: port, Wait: wait, Every: webport.Every, Handler: handler, Log: hublog.Log, Warn: hublog.Warn}.Run(ctx)
}

// OnWebPort is what gasho-hub answers on gasho-web's port, to the addresses allowed: where the Gasho server is
// (webport.WellKnown) and how to get the app (files.Guide), and nothing else.
func OnWebPort(allow *netallow.AllowList, hubURL func(host string) string) http.Handler {
	return Allow(allow, webport.WellKnown(hubURL, webport.Only(files.Guide(hubURL))))
}

// screen serves any path but /api/ and the WebSocket relay: the media of sessions (/media/) and the images plugins show
// (/plugin-assets/), both read through the relay, and the rest (next).
func screen(appCtx context.Context, hub *relay.Hub, next *files.Files, allowed origins.Policy) http.Handler {
	assets := &media.Assets{Ctx: appCtx, Read: hub.PluginAsset, Next: next}
	return Shared(&media.Media{Ctx: appCtx, Read: hub.Media, Next: assets}, allowed)
}

// Shared gives the media (/media/) and the plugins' files (/plugins/) and images (/plugin-assets/) to the pages of the origins allowed too
// (gasho-web's, on another port), with the CORS headers (origins.Policy.Files); the screen's own files are left as
// they are.
func Shared(screen http.Handler, allowed origins.Policy) http.Handler {
	shared := allowed.Files(screen)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := r.URL.EscapedPath(); strings.HasPrefix(p, "/media/") || strings.HasPrefix(p, "/plugins/") || strings.HasPrefix(p, "/plugin-assets/") {
			shared.ServeHTTP(w, r)
			return
		}
		screen.ServeHTTP(w, r)
	})
}

// files serves the installed plugins' files to registered browsers, and shows a browser that opens this Gasho server,
// at hubURL, how to get the app.
func (f *features) files(appCtx context.Context, hubURL func(host string) string) *files.Files {
	served := PluginFiles(appCtx, f.registry)
	served.HubURL = hubURL
	return served
}

// PluginFiles serves the files of the plugins of registry (nil: none) to registered browsers, and their components
// (plugin API 2) to registered gasho-daemons too.
func PluginFiles(appCtx context.Context, registry *plugins.Registry) *files.Files {
	f := &files.Files{
		Registered: func(r *http.Request) (bool, error) { return registeredBrowser(appCtx, r) },
		Machine:    func(r *http.Request) (bool, error) { return registeredMachine(appCtx, r) },
	}
	if registry != nil {
		f.PluginFile, f.PluginComponent = registry.FilePath, registry.ComponentPath
	}
	return f
}

// registeredMachine says whether a request comes from a registered gasho-daemon: Authorization: Bearer <machine
// id>.<token>, the id and token of its hello.
func registeredMachine(ctx context.Context, r *http.Request) (bool, error) {
	credentials, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return false, nil
	}
	id, token, ok := strings.Cut(credentials, ".")
	if !ok || id == "" || token == "" {
		return false, nil
	}
	d, err := store.VerifyDevice(ctx, id, token, store.Machine)
	return d != nil, err
}

// shrink gives back the free pages of hub.db (hubdb.Shrink). It fails (on a full disk, VACUUM has no room for its
// copy) without stopping the start: it is said, and hub.db is as it was.
func shrink(ctx context.Context) {
	started := time.Now()
	freed, err := hubdb.Shrink(ctx)
	if freed > 0 {
		hublog.Logf("hub.db: gave back %.1f MB of free pages in %d ms", float64(freed)/(1<<20), time.Since(started).Milliseconds())
	}
	if err != nil {
		hublog.Warnf("hub.db: cannot give back its free pages: %v", err)
	}
}

// placed has the error of a run that panics say where it did: package timers goes on after one, and logs it, but knows
// no other package of gasho-hub.
func placed(all []timers.Timer) []timers.Timer {
	for i, t := range all {
		all[i].Run = func(ctx context.Context) (err error) {
			defer func() {
				if p := recover(); p != nil {
					err = fmt.Errorf("panic: %v (%s)", p, hublog.PanicPlace())
				}
			}()
			return t.Run(ctx)
		}
	}
	return all
}

// Timers are the timers of gasho-hub (src/timers.rs): old events, notifications and pairing codes forgotten every
// hour. The plugin catalog read every 6 hours and the latest versions looked up every 30 minutes are Start's, with
// what they read.
// The relay's own (its heartbeat, revocations made from the command line, the time-outs of requests) are its own.
func Timers() []timers.Timer {
	return []timers.Timer{
		{Name: "prune", Every: time.Hour, Run: func(ctx context.Context) error { return store.Prune(ctx, auth.NowMs()) }},
	}
}

// stop stops the Gasho server within its shutdown timeout: the requests, the relay's connections, and then what their
// end left the relay to write to hub.db (relayEvents, relay.Hub.Wait), before the caller closes hub.db; the timers'
// runs beside them.
func stop(application *laravel.App, server *http.Server, stopRelay func(), relay *ws.Relay, relayEvents func(context.Context) error, running *timers.Running) error {
	timeout := application.Config().Server.ShutdownTimeout
	hublog.Logf("stopping (waiting up to %s)", timeout)
	deadline, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var requests, connections, events, runs error
	var wait sync.WaitGroup
	wait.Go(func() {
		defer hublog.Crash()
		if requests = server.Shutdown(deadline); requests != nil {
			_ = server.Close()
		}
	})
	wait.Go(func() {
		defer hublog.Crash()
		stopRelay()
		connections = relay.Wait(deadline)
		// Each connection, as it ends, leaves an event that writes to hub.db (a working server's last time seen): taken
		// before hub.db is closed, not cut by it (4rtofl/Gasho.Hub#269).
		events = relayEvents(deadline)
	})
	wait.Go(func() {
		defer hublog.Crash()
		runs = running.Stop(deadline)
	})
	wait.Wait()
	if requests != nil || connections != nil || events != nil || runs != nil {
		hublog.Warnf("stopped with work still in progress (requests: %v, connections: %v, relay: %v, timers: %v)", requests, connections, events, runs)
	} else {
		hublog.Log("stopped")
	}
	return nil
}

// registeredBrowser says whether a request comes from a registered browser (its cookie gasho_device), as hub.db
// (ctx) knows it.
func registeredBrowser(ctx context.Context, r *http.Request) (bool, error) {
	id, token, ok := auth.ParseDeviceCookie(r.Header.Get("Cookie"))
	if !ok {
		return false, nil
	}
	d, err := store.VerifyDevice(ctx, id, token, store.Browser)
	return d != nil, err
}

// Bind listens on host:port, unless another program has it, said as such (ErrPortInUse): one answers there (on
// macOS, listening alone would not tell one that has the port for IPv4 alone; package port), or it cannot be listened
// on.
func Bind(host string, p int) (net.Listener, error) {
	listener, err := port.Listen(host, p)
	if errors.Is(err, port.ErrInUse) {
		return nil, portInUse(fmt.Sprintf("port %d on %s is in use (another Gasho server?); trying again later", p, host))
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", net.JoinHostPort(host, strconv.Itoa(p)), err)
	}
	return listener, nil
}

// portInUse is ErrPortInUse, said with the port and the host.
type portInUse string

func (e portInUse) Error() string        { return string(e) }
func (e portInUse) Is(target error) bool { return target == ErrPortInUse }

// Handler says which part answers a request: the relay for a request to open a WebSocket, the application for /api/,
// and the files of the screen for any other path.
func Handler(api, relay, screen http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Values("Upgrade") != nil:
			relay.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.EscapedPath(), "/api/"):
			api.ServeHTTP(w, r)
		default:
			screen.ServeHTTP(w, r)
		}
	})
}
