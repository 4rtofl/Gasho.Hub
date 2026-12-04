package serve

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
	"unicode/utf16"

	"github.com/fsnotify/fsnotify"

	"github.com/4rtofl/Gasho.Hub/go/internal/catalog"
	"github.com/4rtofl/Gasho.Hub/go/internal/latest"
	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
	"github.com/4rtofl/Gasho.Hub/go/internal/push"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// webBuildSettle: the build of the screen writes several files in a row; its build.json is read again this long after
// the last change (WEB_BUILD_SETTLE of the Rust gasho-hub).
const webBuildSettle = 300 * time.Millisecond

// features are what the relay shows of the other parts of gasho-hub (relay::start of the Rust gasho-hub): the plugin
// catalog, the installed plugins, the latest versions, Web Push and the screen it serves. Only what a snapshot shows of
// them is moved yet (Gasho.Hub#13); installing plugins, media, the catalog's API, latest.check and
// updating are not.
type features struct {
	catalog  *catalog.Source
	registry *plugins.Registry
	retained *plugins.Retained
	latest   *latest.Check // nil when the latest versions are not looked up (GASHO_LATEST_CHECK=off)
	push     *push.Push
	webDist  string
	appCtx   context.Context
}

// newFeatures makes them; ctx is the application's (hub.db, and Laravel Go's HTTP client for latest).
func newFeatures(ctx context.Context, pluginsDir, pluginCacheDir, webDist string) (*features, error) {
	p, err := push.New(ctx, push.SubjectFromEnv())
	if err != nil {
		return nil, err
	}
	f := &features{
		catalog:  catalog.FromEnv(),
		registry: plugins.NewRegistry(pluginsDir, pluginCacheDir),
		retained: &plugins.Retained{},
		push:     p,
		webDist:  webDist,
		appCtx:   ctx,
	}
	if latest.Enabled() {
		f.latest = latest.New(latest.ReleasesLookup())
	}
	return f, nil
}

// sources is what the relay asks of them.
func (f *features) sources() relay.Sources {
	src := relay.Sources{
		Catalog: func() any { return f.catalog.Get() },
		PluginInfos: func(ctx context.Context, machines []relay.PluginMachine) (any, error) {
			return plugins.Infos(ctx, f.registry.Entries(), func(e plugins.Entry, enabled bool) map[string]plugins.DaemonState {
				states := make(map[string]plugins.DaemonState, len(machines))
				for _, m := range machines {
					// What the gasho-daemons say of their plugins (plugin.status) is not moved yet: a connected one
					// counts as one that said nothing.
					states[m.ID] = plugins.DaemonStateOf(e, enabled, m.Connected, nil)
				}
				return states
			})
		},
		PluginDaemonEntries: f.daemonEntries,
		PluginEvents:        func() any { return f.retained.Events() },
		Server:              func() map[string]any { return relay.ServerInfo(webBuildOf(f.webDist)) },
		PushInfo: func(ctx context.Context, device string) (any, error) {
			return f.push.Info(ctx, device)
		},
		PushSubscribe: func(ctx context.Context, device string, subscription, kinds any) error {
			_, err := f.push.Subscribe(ctx, device, subscription, kinds)
			return err
		},
		PushUnsubscribe: func(ctx context.Context, device string, endpoint any) error {
			return f.push.Unsubscribe(ctx, device, endpoint)
		},
		// Sent in the application's context: its database, and Laravel Go's HTTP client.
		Notify: func(n map[string]any, label string, badge int, onScreen []string) {
			f.push.Notify(f.appCtx, n, label, badge, onScreen)
		},
	}
	// A browser's "read again" (plugin.catalog.get): the catalog is read when older than its age, or now when asked
	// to refresh. The rest of the catalog's API is not moved yet.
	src.CatalogRead = func(refresh bool) {
		age := int64(catalog.MaxAgeMs)
		if refresh {
			age = 0
		}
		f.catalog.Read(f.appCtx, age)
	}
	if f.latest != nil {
		src.Latest = func() (any, bool) { return f.latest.Latest(), true }
	}
	return src
}

// daemonEntries is the plugins with a daemon part, as gasho-daemons are told to run them (plugin_daemon_entries).
func (f *features) daemonEntries(ctx context.Context) (any, error) {
	out := []any{}
	for _, e := range f.registry.Entries() {
		if e.Revision == nil || !e.Revision.Manifest.Has("daemon") {
			continue
		}
		run, err := plugins.Enabled(ctx, e.ID)
		if err != nil {
			return nil, err
		}
		settings, err := plugins.Values(ctx, e.ID, e.Revision.Manifest)
		if err != nil {
			return nil, err
		}
		entry := map[string]any{"id": e.ID, "hash": e.Revision.Hash, "run": run, "settings": settings}
		if permissions, ok := e.Revision.Manifest.Get("permissions"); ok {
			if list, ok := permissions.([]any); ok {
				for _, p := range list {
					if p == "session.notification" {
						entry["sessionStop"] = true
					}
				}
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

// start reads them and tells the relay what changes, until ctx ends (relay::start and serve.rs of the Rust gasho-hub).
func (f *features) start(ctx, appCtx context.Context, hub *relay.Hub) {
	f.registry.Start(ctx)
	follow(ctx, f.registry.Subscribe, hub.PluginsChanged)
	follow(ctx, f.catalog.Subscribe, hub.CatalogChanged)
	if f.latest != nil {
		changes, stop := f.latest.Subscribe()
		go func() {
			defer stop()
			for {
				select {
				case <-ctx.Done():
					return
				case v := <-changes:
					hub.LatestChanged(v)
				}
			}
		}()
		f.latest.Start(appCtx)
	}
	watchWebBuild(ctx, f.webDist, hub.ServerChanged)
	f.catalog.Start(appCtx)
}

func follow(ctx context.Context, subscribe func() (<-chan struct{}, func()), changed func()) {
	changes, stop := subscribe()
	go func() {
		defer stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-changes:
				changed()
			}
		}
	}()
}

// webBuildOf is the build of the screen in webDist (its build.json's build), as the TypeScript gasho-hub's webBuildOf
// reads it: "" when there is none.
func webBuildOf(webDist string) string {
	data, err := os.ReadFile(filepath.Join(webDist, "build.json"))
	if err != nil {
		return ""
	}
	var v struct {
		Build any `json:"build"`
	}
	if json.Unmarshal(data, &v) != nil {
		return ""
	}
	build, ok := v.Build.(string)
	if !ok || build == "" || len(utf16.Encode([]rune(build))) > 100 {
		return ""
	}
	return build
}

// watchWebBuild tells changed when the screen in webDist is rebuilt (its build.json says another build), for pages to
// reload: the folder is watched (not what is under it), and read once its changes settle.
func watchWebBuild(ctx context.Context, webDist string, changed func()) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return
	}
	if w.Add(webDist) != nil {
		w.Close()
		return
	}
	go func() {
		defer w.Close()
		last := webBuildOf(webDist)
		var settle <-chan time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-w.Events:
				if !ok {
					return
				}
				settle = time.After(webBuildSettle)
			case <-w.Errors:
			case <-settle:
				settle = nil
				if now := webBuildOf(webDist); now != last {
					last = now
					changed()
				}
			}
		}
	}()
}
