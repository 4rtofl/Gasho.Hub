// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/hubself"
	"github.com/4rtofl/Gasho.Hub/go/internal/netallow"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
)

// An address not in GASHO_ALLOW_NETS gets 403 "forbidden" before any part of gasho-hub sees the request; the LAN (the
// default) and an IPv4 address mapped into IPv6 pass.
func TestOnlyTheAllowedNetworksMayConnect(t *testing.T) {
	list, err := netallow.New(netallow.ParseNets(""))
	if err != nil {
		t.Fatal(err)
	}
	h := Allow(list, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	for remote, want := range map[string]int{
		"127.0.0.1:5000":          204,
		"[::ffff:192.168.1.5]:80": 204,
		"[fe80::1]:80":            204,
		"8.8.8.8:5000":            403,
		"[2001:db8::1]:80":        403,
		"nonsense":                403,
	} {
		r := httptest.NewRequest("GET", "/api/health", nil)
		r.RemoteAddr = remote
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || want == 403 && w.Body.String() != "forbidden" {
			t.Errorf("%s: %d %q", remote, w.Code, w.Body)
		}
	}
}

// This Gasho server asking itself, with its mark, through the URL gasho-web tells of is answered "self": true from any
// address (a relay may be one not allowed); without the mark, or with another, as before. The mark is not answered.
func TestThisGashoServerIsToldItIsItselfOnlyWithItsMark(t *testing.T) {
	list, err := netallow.New(netallow.ParseNets("tailscale"))
	if err != nil {
		t.Fatal(err)
	}
	h := Allow(list, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	ask := func(method, path, mark string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = "8.8.8.8:5000"
		if mark != "" {
			r.Header.Set(hubself.Header, mark)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := ask("GET", "/api/health", hubself.Mark())
	var said map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &said) != nil || said["self"] != true || said["version"] != version.Version {
		t.Fatalf("%d %q", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), hubself.Mark()) || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%q %v", w.Body, w.Header())
	}
	other := strings.Repeat("0", len(hubself.Mark()))
	for _, c := range []struct{ method, path, mark string }{
		{"GET", "/api/health", ""},
		{"GET", "/api/health", other},
		{"GET", "/api/health", hubself.Mark()[:10]},
		{"POST", "/api/health", hubself.Mark()},
		{"GET", "/api/me", hubself.Mark()},
	} {
		if w := ask(c.method, c.path, c.mark); w.Code != 403 || w.Body.String() != "forbidden" {
			t.Errorf("%v: %d %q", c, w.Code, w.Body)
		}
	}
}
