// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package serve

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

type idleOf relay.Idle

func (i idleOf) Idle(context.Context) (relay.Idle, error) { return relay.Idle(i), nil }

func get(t *testing.T, h http.Handler, method, path string) (int, string, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, rec.Header().Get("Content-Type"), string(body)
}

// GET /staging/idle is there only with GASHO_STAGING=1 (4rtofl/Gasho.Epic#614); without it, a 404, and every other
// path is answered as before.
func TestStagingIdleIsThereOnlyInTheStagingStage(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	at := time.Date(2026, 12, 11, 3, 4, 5, 678_000_000, time.UTC)

	on := Staging(true, idleOf{LastUserInputAt: at.UnixMilli(), BusySessions: 2}, next)
	code, kind, body := get(t, on, "GET", "/staging/idle")
	var got map[string]any
	if err := json.Unmarshal([]byte(body), &got); err != nil || code != 200 || kind != "application/json" {
		t.Fatalf("%d %s %q", code, kind, body)
	}
	if got["lastUserInputAt"] != "2026-12-11T03:04:05.678Z" || got["busySessions"] != float64(2) {
		t.Fatalf("%v", got)
	}
	// No one yet: null.
	_, _, body = get(t, Staging(true, idleOf{}, next), "GET", "/staging/idle")
	if body != "{\"busySessions\":0,\"lastUserInputAt\":null}\n" {
		t.Fatalf("%q", body)
	}
	if code, _, _ := get(t, on, "POST", "/staging/idle"); code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d", code)
	}
	if code, _, _ := get(t, on, "GET", "/staging/other"); code != http.StatusTeapot {
		t.Fatalf("other path: %d", code)
	}

	off := Staging(false, idleOf{BusySessions: 1}, next)
	if code, _, _ := get(t, off, "GET", "/staging/idle"); code != http.StatusNotFound {
		t.Fatalf("off: %d", code)
	}
	if code, _, _ := get(t, off, "GET", "/"); code != http.StatusTeapot {
		t.Fatalf("off, other path: %d", code)
	}
}
