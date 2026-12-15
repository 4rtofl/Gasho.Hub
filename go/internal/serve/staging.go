// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/files"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// IdleSource is what GET /staging/idle tells: the relay's Idle.
type IdleSource interface {
	Idle(ctx context.Context) (relay.Idle, error)
}

// Staging answers GET /staging/idle in the staging stage of an Epic's PR (on: GASHO_STAGING=1; 4rtofl/Gasho.Epic#614,
// docs/staging.md) with when a person last did something on a screen and how many sessions are at work:
// {"lastUserInputAt": RFC 3339 or null, "busySessions": n}. The stage's front desk puts the slot to sleep by it. Off,
// /staging/idle is not there (404; the screen's files would answer it with the page that links to gasho-web), and
// next answers every other request as before.
func Staging(on bool, idle IdleSource, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/staging/idle" || r.Header.Values("Upgrade") != nil {
			next.ServeHTTP(w, r)
			return
		}
		if !on {
			files.Text(w, http.StatusNotFound, "not found")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		got, err := idle.Idle(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		var last any
		if got.LastUserInputAt > 0 {
			last = time.UnixMilli(got.LastUserInputAt).UTC().Format(time.RFC3339Nano)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{"lastUserInputAt": last, "busySessions": got.BusySessions})
	})
}
