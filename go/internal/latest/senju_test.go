// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package latest_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/latest"
)

// gasho-senju's latest version (4rtofl/Gasho.Epic#1979, 4rtofl/Gasho.Hub#438).

// told is what the screens are told (LatestVersions), without its time.
func told(t *testing.T, text json.RawMessage) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(text, &m); err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	delete(m, "checkedAt")
	return m
}

// gasho-senju's latest.json is read from GASHO_SENJU_RELEASES with the two others, at the same times: what the screens
// are told has `senju`, and they are told again when it changes.
func TestTheLatestGashoSenjuIsLookedUpWithTheOthersAndToldAsItChanges(t *testing.T) {
	var mu sync.Mutex
	senju := "0.3.0"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/daemon/latest.json":
			_, _ = w.Write([]byte(`{"version":"1.103.0","platforms":{}}`))
		case "/hub/latest.json":
			_, _ = w.Write([]byte(`{"version":"1.99.0","platforms":{}}`))
		case "/senju/latest.json":
			_, _ = w.Write([]byte(`{"version":"` + senju + `","platforms":{}}`))
		default:
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	t.Setenv(latest.DaemonReleasesEnv, srv.URL+"/daemon")
	t.Setenv(latest.HubReleasesEnv, srv.URL+"/hub")
	t.Setenv(latest.SenjuReleasesEnv, srv.URL+"/senju/")
	a, err := app.New(filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx := a.Context(context.Background())

	c := latest.New(latest.ReleasesLookup())
	changes, stop := c.Subscribe()
	defer stop()
	c.Check(ctx, false)
	want := map[string]any{"daemon": "1.103.0", "hub": "1.99.0", "senju": "0.3.0"}
	if got := told(t, c.Latest()); !reflect.DeepEqual(got, want) {
		t.Fatalf("told %v, want %v", got, want)
	}
	if got := c.State().Senju; got != "0.3.0" {
		t.Fatalf("state: %q", got)
	}
	// Looking up, then what was found.
	if m := told(t, <-changes); m["checking"] != true {
		t.Fatalf("first: %v", m)
	}
	if got := told(t, <-changes); !reflect.DeepEqual(got, want) {
		t.Fatalf("watchers told %v, want %v", got, want)
	}

	// A newer gasho-senju is published: the watchers (the relay, which tells the screens) are told it.
	mu.Lock()
	senju = "0.4.0"
	mu.Unlock()
	c.Check(ctx, false)
	if m := told(t, <-changes); m["checking"] != true || m["senju"] != "0.3.0" {
		t.Fatalf("looking up again: %v", m)
	}
	want["senju"] = "0.4.0"
	if got := told(t, <-changes); !reflect.DeepEqual(got, want) {
		t.Fatalf("watchers told %v, want %v", got, want)
	}
}

// The default place of gasho-senju's releases is https://gasho.4rtofl.org/senju.
func TestGashoSenjusReleasesAreAtGashoByDefault(t *testing.T) {
	if latest.SenjuReleasesEnv != "GASHO_SENJU_RELEASES" || latest.DefaultSenjuReleases != "https://gasho.4rtofl.org/senju" {
		t.Fatalf("%s %s", latest.SenjuReleasesEnv, latest.DefaultSenjuReleases)
	}
}

// While gasho-senju's latest.json cannot be read (not published yet, or an error), gasho-daemon's and the Gasho server's
// are told as before, with no error of theirs, and there is no `senju`.
func TestWithoutGashoSenjusLatestJSONTheOthersAreToldAsBefore(t *testing.T) {
	for name, answer := range map[string]struct {
		version string
		err     error
	}{
		"not published": {"", nil},
		"an error":      {"", errors.New("HTTP 500")},
	} {
		t.Run(name, func(t *testing.T) {
			c := latest.New(func(_ context.Context, which latest.Which) (string, error) {
				switch which {
				case latest.Daemon:
					return "1.103.0", nil
				case latest.Hub:
					return "1.99.0", nil
				}
				return answer.version, answer.err
			})
			c.Check(context.Background(), false)
			want := map[string]any{"daemon": "1.103.0", "hub": "1.99.0"}
			if got := told(t, c.Latest()); !reflect.DeepEqual(got, want) {
				t.Fatalf("told %v, want %v", got, want)
			}
		})
	}
}

// gasho-senju's failing changes nothing of the others' errors either: each is looked up on its own.
func TestTheOthersErrorsAreToldWhateverGashoSenjusIs(t *testing.T) {
	c := latest.New(func(_ context.Context, which latest.Which) (string, error) {
		switch which {
		case latest.Daemon:
			return "", errors.New("HTTP 500")
		case latest.Hub:
			return "", nil
		}
		return "0.3.0", nil
	})
	c.Check(context.Background(), false)
	want := map[string]any{
		"error":    "最新の版を調べられませんでした：HTTP 500",
		"hubError": "Gasho サーバーの版は、まだ公開されていません。",
		"senju":    "0.3.0",
	}
	if got := told(t, c.Latest()); !reflect.DeepEqual(got, want) {
		t.Fatalf("told %v, want %v", got, want)
	}
}
