// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

func pairApp(t *testing.T) (http.Handler, context.Context) {
	t.Helper()
	a, err := New(filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	if _, err := Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	return a, a.Context(context.Background())
}

func postPair(h http.Handler, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "http://127.0.0.1:7740/api/pair", strings.NewReader(body))
	r.RemoteAddr = "192.0.2.7:50000"
	r.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// The device cookie is Secure behind an HTTPS proxy (X-Forwarded-Proto: https, from any proxy), and not otherwise.
func TestTheCookieIsSecureBehindAnHTTPSProxy(t *testing.T) {
	h, ctx := pairApp(t)
	for _, c := range []struct {
		proto  string
		secure bool
	}{{"", false}, {"http", false}, {"https", true}, {"HTTPS", true}} {
		code, err := store.CreatePairingCode(ctx, "", "cli", auth.NowMs())
		if err != nil {
			t.Fatal(err)
		}
		headers := map[string]string{}
		if c.proto != "" {
			headers["X-Forwarded-Proto"] = c.proto
		}
		w := postPair(h, `{"code":"`+code.Code+`","kind":"browser","name":"iPhone"}`, headers)
		cookie := w.Header().Get("Set-Cookie")
		if w.Code != 201 || strings.HasSuffix(cookie, "; Secure") != c.secure {
			t.Errorf("X-Forwarded-Proto %q: %d %q", c.proto, w.Code, cookie)
		}
	}
}

// Wrong codes are counted by the socket's address: an X-Forwarded-For of its own on each try changes nothing.
func TestTheLimitIsNotLedByXForwardedFor(t *testing.T) {
	h, _ := pairApp(t)
	for i := range 10 {
		w := postPair(h, `{"code":"AAAA-AAAA","kind":"browser","name":"x"}`, map[string]string{"X-Forwarded-For": "198.51.100." + string(rune('1'+i))})
		if w.Code != 400 {
			t.Fatalf("try %d: %d %s", i, w.Code, w.Body)
		}
	}
	w := postPair(h, `{"code":"AAAA-AAAA","kind":"browser","name":"x"}`, map[string]string{"X-Forwarded-For": "203.0.113.9"})
	if w.Code != 429 || !strings.Contains(w.Body.String(), "too many attempts; wait a few minutes") {
		t.Fatalf("the 11th: %d %s", w.Code, w.Body)
	}
}

// The wrong codes sent to one application do not count for another, so a test that sends some leaves none to the tests
// after it, those of other packages too (4rtofl/Gasho.Epic#870).
func TestTheLimitIsOfOneApplication(t *testing.T) {
	const wrong = `{"code":"AAAA-AAAA","kind":"browser","name":"x"}`
	h, _ := pairApp(t)
	for range 10 {
		postPair(h, wrong, nil)
	}
	if w := postPair(h, wrong, nil); w.Code != 429 {
		t.Fatalf("the 11th: %d %s", w.Code, w.Body)
	}
	other, _ := pairApp(t)
	if w := postPair(other, wrong, nil); w.Code != 400 {
		t.Fatalf("another application: %d %s", w.Code, w.Body)
	}
}
