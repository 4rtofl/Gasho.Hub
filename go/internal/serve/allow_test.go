// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package serve

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/netallow"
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
