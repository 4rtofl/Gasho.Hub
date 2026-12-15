// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package serve

import (
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"sync"

	"github.com/4rtofl/Gasho.Hub/go/internal/files"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/hubself"
	"github.com/4rtofl/Gasho.Hub/go/internal/netallow"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
)

// Allow checks who may connect first, for every request (route of src/serve.rs): an address not in GASHO_ALLOW_NETS
// is answered 403 "forbidden" before any part of gasho-hub sees the request. This Gasho server asking itself through
// the URL gasho-web tells of (hubself.Asks) is answered before: the relay it comes through may be an address not
// allowed, and only this Gasho server has the mark (Gasho.Hub#36).
func Allow(list *netallow.AllowList, next http.Handler) http.Handler {
	var logged sync.Map
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hubself.Asks(r) {
			itself(w)
			return
		}
		peer, ok := peerAddr(r.RemoteAddr)
		if !ok || !list.Allows(peer) {
			refused(&logged, peer, ok)
			files.Text(w, http.StatusForbidden, "forbidden")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// refused logs each address refused once.
func refused(logged *sync.Map, peer netip.Addr, ok bool) {
	address := "unknown"
	if ok {
		address = netallow.Normalize(peer).String()
	}
	if _, seen := logged.LoadOrStore(address, true); !seen {
		hublog.Logf("refused a connection from %s (not in GASHO_ALLOW_NETS)", address)
	}
}

func peerAddr(remote string) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return netip.Addr{}, false
	}
	addr, err := netip.ParseAddr(host)
	return addr, err == nil
}

// itself answers /api/health as the API does, with "self": true.
func itself(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(struct {
		OK       bool   `json:"ok"`
		Version  string `json:"version"`
		Protocol int    `json:"protocol"`
		Self     bool   `json:"self"`
	}{true, version.Version, version.Protocol, true})
}
