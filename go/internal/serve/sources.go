// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package serve

import (
	"context"

	"github.com/4rtofl/Gasho.Hub/go/internal/catalog"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/latest"
	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
	"github.com/4rtofl/Gasho.Hub/go/internal/push"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
	"github.com/4rtofl/Gasho.Hub/go/internal/selfupdate"
)

// features are what the relay shows of the other parts of gasho-hub (relay::start of the Rust gasho-hub): the plugin
// catalog, the installed plugins, the latest versions, Web Push and the update of the Gasho server. The screen is
// gasho-web's (4rtofl/Gasho.Epic#4): ServerInfo has no build of a screen, so that no page reloads for one.
type features struct {
	catalog  *catalog.Source
	registry *plugins.Registry
	latest   *latest.Check // nil when the latest versions are not looked up (GASHO_LATEST_CHECK=off)
	push     *push.Push
	appCtx   context.Context
	updater  *selfupdate.Updater
	// host is the machine gasho-hub runs on, for the screens (package machinehost); nil in the tests.
	host map[string]any
}

// newFeatures makes them; ctx is the application's (hub.db, and Laravel Go's HTTP client for latest).
func newFeatures(ctx context.Context, pluginsDir, pluginCacheDir string, u *selfupdate.Updater) (*features, error) {
	p, err := push.New(ctx, push.SubjectFromEnv())
	if err != nil {
		return nil, err
	}
	f := &features{
		catalog:  catalog.FromEnv(),
		registry: plugins.NewRegistry(pluginsDir, pluginCacheDir),
		push:     p,
		appCtx:   ctx,
		updater:  u,
	}
	if latest.Enabled() {
		f.latest = latest.New(latest.ReleasesLookup())
	}
	return f, nil
}

// sources is what the relay asks of them.
func (f *features) sources() relay.Sources {
	src := relay.Sources{
		Catalog:       func() any { return f.catalog.Get() },
		Plugins:       f.registry,
		PluginManager: &plugins.Manager{Registry: f.registry, Catalog: f.catalog},
		Server: func() map[string]any {
			info := relay.ServerInfo("")
			if f.updater != nil {
				info["update"] = f.updater.Info()
			}
			if f.host != nil {
				info["host"] = f.host
			}
			return info
		},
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
	// to refresh.
	src.CatalogRead = func(refresh bool) {
		age := int64(catalog.MaxAgeMs)
		if refresh {
			age = 0
		}
		f.catalog.Read(f.appCtx, age)
	}
	if f.updater != nil {
		src.Update = f.updater.Start
	}
	if f.latest != nil {
		src.Latest = func() (any, bool) { return f.latest.Latest(), true }
		// latest.check: looked up again now; the browsers hear of it as it changes (start).
		src.LatestCheck = func() { f.latest.Check(f.appCtx, true) }
	}
	return src
}

// start reads them and tells the relay what changes, until ctx ends (relay::start and serve.rs of the Rust gasho-hub).
func (f *features) start(ctx, appCtx context.Context, hub *relay.Hub) {
	// Before the first scan, so that the relay takes in what it read (its generation) before any browser connects.
	follow(ctx, f.registry.Subscribe, func() { hub.PluginsChanged(f.registry.Generation()) })
	f.registry.Start(ctx)
	follow(ctx, f.catalog.Subscribe, hub.CatalogChanged)
	if f.latest != nil {
		changes, stop := f.latest.Subscribe()
		hublog.Go(func() {
			defer stop()
			for {
				select {
				case <-ctx.Done():
					return
				case v := <-changes:
					hub.LatestChanged(v)
				}
			}
		})
		f.latest.Start(appCtx)
	}
	f.catalog.Start(appCtx)
}

func follow(ctx context.Context, subscribe func() (<-chan struct{}, func()), changed func()) {
	changes, stop := subscribe()
	hublog.Go(func() {
		defer stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-changes:
				changed()
			}
		}
	})
}
