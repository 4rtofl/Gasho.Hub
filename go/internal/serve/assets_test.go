// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package serve

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/origins"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
	"github.com/4rtofl/Gasho.Hub/go/internal/ws"
)

// The images of plugins (/plugin-assets/) are asked of the relay for a registered browser alone, also from a page of an
// origin allowed (gasho-web's), which may read the answer; not from any other (4rtofl/Gasho.Hub#403).
func TestThePluginsImagesAreForRegisteredBrowsersOfTheOriginsAllowed(t *testing.T) {
	a, err := app.New(filepath.Join(t.TempDir(), "data", "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	if _, err := app.Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	ctx := a.Context(context.Background())
	policy := origins.Policy{WebPort: webPort}
	app.AllowOrigins(policy)
	t.Cleanup(func() { app.AllowOrigins(origins.Policy{}) })
	hub, err := relay.New(ctx, relay.Sources{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		hub.Stop()
		_ = hub.Wait(context.Background())
	})
	s := httptest.NewServer(Handler(a, &ws.Relay{Permits: policy.Permits}, screen(ctx, hub, PluginFiles(ctx, webPort, nil), policy)))
	t.Cleanup(s.Close)
	web := "http://127.0.0.1:17740"
	path := s.URL + "/plugin-assets/m/hello/" + strings.Repeat("0a", 32)

	if r := ask(t, "GET", path, map[string]string{"Origin": web}); r.status != http.StatusUnauthorized {
		t.Errorf("not registered: %+v", r)
	}
	cookie := pairFrom(t, s, ctx, web)
	// The relay has no working server m: it was asked.
	for _, origin := range []string{web, ""} {
		headers := map[string]string{"Cookie": cookie}
		if origin != "" {
			headers["Origin"] = origin
		}
		if r := ask(t, "GET", path, headers); r.status != http.StatusServiceUnavailable && r.status != http.StatusNotFound || r.headers.Get("Access-Control-Allow-Origin") != origin {
			t.Errorf("from %q: %+v", origin, r)
		}
	}
	if r := ask(t, "GET", path, map[string]string{"Origin": "http://evil.example", "Cookie": cookie}); r.status != http.StatusForbidden || r.headers.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("from an origin not allowed: %+v", r)
	}
}
