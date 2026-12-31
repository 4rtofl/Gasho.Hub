// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package latest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/latest"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// The latest versions are the latest releases' (<base>/latest.json), whatever channel an older Gasho server kept in
// hub.db; what the screens are told has no channel and no hubAhead (4rtofl/Gasho.Hub#333).
func TestTheLatestVersionsAreTheNewestWhateverChannelWasKept(t *testing.T) {
	// gasho-daemon's and the Gasho server's are looked up at once.
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/daemon/latest.json":
			_, _ = w.Write([]byte(`{"version":"1.103.0","platforms":{}}`))
		case "/hub/latest.json":
			_, _ = w.Write([]byte(`{"version":"1.99.0","platforms":{}}`))
		case "/daemon/stable/latest.json", "/hub/stable/latest.json":
			_, _ = w.Write([]byte(`{"version":"1.42.0","platforms":{}}`))
		case "/senju/latest.json":
			w.WriteHeader(404)
		default:
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	t.Setenv(latest.DaemonReleasesEnv, srv.URL+"/daemon")
	t.Setenv(latest.HubReleasesEnv, srv.URL+"/hub")
	// gasho-senju's is not published here (senju_test.go).
	t.Setenv(latest.SenjuReleasesEnv, srv.URL+"/senju")
	a, err := app.New(filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := app.Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	ctx := a.Context(context.Background())
	if err := store.SetMeta(ctx, "release_channel", "stable"); err != nil {
		t.Fatal(err)
	}

	c := latest.New(latest.ReleasesLookup())
	c.Check(ctx, false)
	var told map[string]any
	if err := json.Unmarshal(c.Latest(), &told); err != nil {
		t.Fatal(err)
	}
	delete(told, "checkedAt")
	if want := map[string]any{"daemon": "1.103.0", "hub": "1.99.0"}; !reflect.DeepEqual(told, want) {
		t.Fatalf("told %v, want %v", told, want)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, path := range asked {
		if path != "/daemon/latest.json" && path != "/hub/latest.json" && path != "/senju/latest.json" {
			t.Fatalf("asked %v", asked)
		}
	}
}
