// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package port is how gasho-hub takes its port, and tells that another program has it (another Gasho server: the
// version being replaced, still running; or gasho-web, which serves the screen on 7740).
//
// Listening is not enough to tell it: on macOS, gasho-hub listening on 0.0.0.0 opens [::] for IPv4 and IPv6 at once
// (Go's "tcp"), and the system lets it open beside a program that has 0.0.0.0 for IPv4 alone; both would then take
// connections on the port. So, before it listens, gasho-hub asks whether anything answers there (Answered), and takes
// the port only when nothing does. It keeps listening on IPv6 too (Tailscale's IPv6 addresses). It is gasho-web's
// (4rtofl/Gasho.Web go/internal/port), as is.
package port

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

// ErrInUse is the error of a port another program listens on.
var ErrInUse = errors.New("port in use")

// dialTimeout is how long a probe waits for an answer; one on this machine answers (or is refused) at once.
const dialTimeout = 500 * time.Millisecond

// probes are the addresses that tell whether something listens on host's port: the loopback addresses for a host that
// is every address (0.0.0.0, ::, "") or a loopback one, else host itself.
func probes(host string) []string {
	switch host {
	case "", "0.0.0.0", "::", "127.0.0.1", "::1", "localhost":
		return []string{"127.0.0.1", "::1"}
	}
	return []string{host}
}

// Answered says whether a program answers on host's port (a connection is taken there).
func Answered(host string, port int) bool {
	for _, p := range probes(host) {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(p, strconv.Itoa(port)), dialTimeout)
		if err == nil {
			c.Close()
			return true
		}
	}
	return false
}

// Listen takes host:port, unless another program has it (ErrInUse).
func Listen(host string, port int) (net.Listener, error) {
	inUse := fmt.Errorf("%w: %s", ErrInUse, net.JoinHostPort(host, strconv.Itoa(port)))
	if Answered(host, port) {
		return nil, inUse
	}
	l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if sys.AddrInUse(err) {
		return nil, inUse
	}
	return l, err
}

// InUse says whether another program has host:port: it answers there, or the port cannot be listened on.
func InUse(host string, port int) bool {
	l, err := Listen(host, port)
	if err != nil {
		return errors.Is(err, ErrInUse)
	}
	l.Close()
	return false
}
