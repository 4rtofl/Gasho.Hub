// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package serve

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/latest"
)

// With GASHO_LATEST_CHECK=off no latest.json is read, gasho-senju's neither (4rtofl/Gasho.Hub#438): there is nothing
// that looks the versions up, the relay has no snapshot.latest, and a screen's latest.check does nothing.
func TestNoLatestJSONIsReadWithTheLookUpsOff(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = w.Write([]byte(`{"version":"9.9.9","platforms":{}}`))
	}))
	defer srv.Close()
	t.Setenv(latest.CheckEnv, "off")
	t.Setenv(latest.DaemonReleasesEnv, srv.URL+"/daemon")
	t.Setenv(latest.HubReleasesEnv, srv.URL+"/hub")
	t.Setenv(latest.SenjuReleasesEnv, srv.URL+"/senju")
	a, err := app.New(filepath.Join(t.TempDir(), "data", "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := app.Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	ctx := a.Context(context.Background())
	f, err := newFeatures(ctx, t.TempDir(), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	src := f.sources()
	if f.latest != nil || src.Latest != nil || src.LatestCheck != nil {
		t.Fatalf("the versions are looked up: %v %v %v", f.latest != nil, src.Latest != nil, src.LatestCheck != nil)
	}
	if n := asked.Load(); n != 0 {
		t.Fatalf("read %d times", n)
	}

	// Turned on, the same places are read, gasho-senju's among them.
	t.Setenv(latest.CheckEnv, "")
	on, err := newFeatures(ctx, t.TempDir(), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if on.latest == nil {
		t.Fatal("not looked up when on")
	}
	on.latest.Check(ctx, false)
	if s := on.latest.State(); s.Senju != "9.9.9" || asked.Load() != 3 {
		t.Fatalf("on: %+v, read %d times", s, asked.Load())
	}
}
