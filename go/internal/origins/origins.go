// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package origins says which pages (by their Origin) may use gasho-hub from a browser: its own, the screen served by
// gasho-web on another port of the same host name (GASHO_WEB_PORT), and the origins added in hub.env
// (GASHO_HUB_ALLOW_ORIGINS). The API (/api/, package app), the relay's /ws/client (package ws), and the plugins' files
// and the media (package serve) ask it alike. It does not depend on Laravel Go.
package origins

import (
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rs/cors"

	"github.com/4rtofl/Gasho.Hub/go/internal/ws"
)

// DefaultWebPort is gasho-web's port when GASHO_WEB_PORT is not set (4rtofl/Gasho.Epic#4).
const DefaultWebPort = 7740

// Answer is what the policy says of a request's Origin.
type Answer int

const (
	// Refused: another origin, not allowed; or one that cannot be read.
	Refused Answer = iota
	// Same: gasho-hub's own (the Origin's host is the request's Host), as before gasho-web.
	Same
	// Allowed: another origin that is allowed (gasho-web's, or one added); it gets the CORS headers.
	Allowed
)

// Policy is who is allowed. Its zero value allows gasho-hub's own origin only.
type Policy struct {
	// WebPort is gasho-web's port: a page of the request's host name on it is allowed. 0 for none.
	WebPort int
	// Extra are the origins added (scheme://host[:port], as Parse writes them).
	Extra []string
}

// Parse reads GASHO_HUB_ALLOW_ORIGINS: origins separated by commas (spaces around them and empty ones are let go).
// Each is written as a browser sends it (lower case, without the scheme's own port).
func Parse(list string) ([]string, error) {
	var out []string
	for item := range strings.SplitSeq(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		origin, ok := normalize(item)
		if !ok {
			return nil, fmt.Errorf("GASHO_HUB_ALLOW_ORIGINS: not an origin (scheme://host[:port]): %s", item)
		}
		out = append(out, origin)
	}
	return out, nil
}

// ParsePort reads GASHO_WEB_PORT.
func ParsePort(value string) (int, error) {
	n, err := strconv.ParseUint(value, 10, 16)
	if err != nil {
		return 0, fmt.Errorf("GASHO_WEB_PORT is not a port: %s", value)
	}
	return int(n), nil
}

// normalize writes an origin as a browser sends it: scheme://host[:port], lower case, without the scheme's own port.
// A path, a query or user information makes it not an origin.
func normalize(origin string) (string, bool) {
	scheme, rest, ok := strings.Cut(origin, "://")
	if !ok || strings.ContainsAny(rest, "/?#@") {
		return "", false
	}
	host, ok := ws.URLHost(origin)
	if !ok {
		return "", false
	}
	return strings.ToLower(scheme) + "://" + host, true
}

// Check says what the policy says of origin (the request's Origin) for a request to host (its Host).
func (p Policy) Check(origin, host string) Answer {
	authority, ok := ws.URLHost(origin)
	if !ok {
		return Refused
	}
	if authority == strings.ToLower(host) {
		return Same
	}
	normalized, ok := normalize(origin)
	if !ok {
		return Refused
	}
	if slices.Contains(p.Extra, normalized) {
		return Allowed
	}
	if p.WebPort == 0 {
		return Refused
	}
	scheme, _, _ := strings.Cut(normalized, "://")
	var port string
	switch scheme {
	case "http":
		port = "80"
	case "https":
		port = "443"
	default:
		return Refused
	}
	name, p2 := splitHost(authority)
	if p2 != "" {
		port = p2
	}
	hostName, _ := splitHost(strings.ToLower(host))
	if name == "" || name != hostName || port != strconv.Itoa(p.WebPort) {
		return Refused
	}
	return Allowed
}

// Permits says whether origin may use gasho-hub from a page: its own, or one allowed.
func (p Policy) Permits(origin, host string) bool { return p.Check(origin, host) != Refused }

// splitHost is a host and its port ("" when it has none); an IPv6 address keeps its brackets.
func splitHost(authority string) (host, port string) {
	if h, p, err := net.SplitHostPort(authority); err == nil {
		if strings.Contains(h, ":") {
			h = "[" + h + "]"
		}
		return h, p
	}
	return authority, ""
}

// Refuses says whether a request is to be refused (403): it carries a cookie (a browser's credentials) from a page of
// another origin that is not allowed. One without a cookie is answered, without the CORS headers, so a browser does
// not let the page read it.
func (p Policy) Refuses(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	return origin != "" && r.Header.Get("Cookie") != "" && p.Check(origin, r.Host) == Refused
}

// PreflightMaxAge is how long a browser may keep an answer to a preflight.
const PreflightMaxAge = 10 * time.Minute

// Files gives the plugins' files and the media (plain net/http, outside Laravel Go) the CORS headers for an allowed
// origin, with credentials, as the API has them (Laravel Go's HandleCORS, package app); a request with a cookie from
// an origin not allowed is refused (Refuses).
func (p Policy) Files(next http.Handler) http.Handler {
	c := cors.New(cors.Options{
		AllowOriginVaryRequestFunc: func(r *http.Request, origin string) (bool, []string) {
			return p.Check(origin, r.Host) == Allowed, nil
		},
		AllowedMethods:   []string{http.MethodGet, http.MethodHead},
		AllowedHeaders:   []string{"*"},
		AllowCredentials: true,
		MaxAge:           int(PreflightMaxAge / time.Second),
	})
	return c.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.Refuses(r) {
			http.Error(w, "cross-origin request", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	}))
}
