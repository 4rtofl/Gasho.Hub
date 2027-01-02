// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package serve

import (
	"net"
	"net/http"
	"net/netip"
	"sync"

	"github.com/4rtofl/Gasho.Hub/go/internal/files"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/netallow"
)

// Allow checks who may connect first, for every request (route of src/serve.rs): an address not in GASHO_ALLOW_NETS
// is answered 403 "forbidden" before any part of gasho-hub sees the request.
func Allow(list *netallow.AllowList, next http.Handler) http.Handler {
	var logged sync.Map
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		hublog.Warnf("refused a connection from %s (not in GASHO_ALLOW_NETS)", address)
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
