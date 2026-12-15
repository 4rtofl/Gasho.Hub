// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package netallow is who may connect at all, by source address: netallow.ts of the TypeScript gasho-hub
// (4rtofl/Gasho.Legacy 3cbef57) and src/netallow.rs of the Rust one. Registration (package auth) decides what they may
// do. It does not depend on Laravel Go.
package netallow

import (
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// LanNets is this machine and private LAN ranges (IPv4 private and link-local, IPv6 ULA and link-local).
var LanNets = []string{
	"127.0.0.0/8",
	"::1/128",
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"169.254.0.0/16",
	"fc00::/7",
	"fe80::/10",
}

// TailscaleNets is Tailscale's address ranges, for global access through Tailscale.
var TailscaleNets = []string{"100.64.0.0/10", "fd7a:115c:a1e0::/48"}

// ParseNets reads GASHO_ALLOW_NETS: CIDRs separated by commas, and the aliases "lan" and "tailscale". Empty (or only
// white space) is "lan".
func ParseNets(spec string) []string {
	if strings.TrimSpace(spec) == "" {
		return append([]string(nil), LanNets...)
	}
	var out []string
	for part := range strings.SplitSeq(spec, ",") {
		part = strings.TrimSpace(part)
		switch part {
		case "":
		case "lan":
			out = append(out, LanNets...)
		case "tailscale":
			out = append(out, TailscaleNets...)
		default:
			out = append(out, part)
		}
	}
	return out
}

// AllowList is the networks that may connect.
type AllowList struct {
	nets []netip.Prefix
}

// New reads the networks. It fails, with the message of the TypeScript gasho-hub, for a network that is not one.
func New(nets []string) (*AllowList, error) {
	list := make([]netip.Prefix, 0, len(nets))
	for _, cidr := range nets {
		a, p, hasPrefix := strings.Cut(cidr, "/")
		addr, err := netip.ParseAddr(a)
		// Rust's IpAddr takes no zone ("fe80::1%eth0").
		if err != nil || addr.Zone() != "" {
			return nil, fmt.Errorf("GASHO_ALLOW_NETS: not an IP network: %s", cidr)
		}
		bits := addr.BitLen()
		if hasPrefix {
			n, ok := parseU8(p)
			if !ok || n > bits {
				return nil, fmt.Errorf("GASHO_ALLOW_NETS: bad prefix: %s", cidr)
			}
			bits = n
		}
		prefix, err := addr.Prefix(bits)
		if err != nil {
			return nil, fmt.Errorf("GASHO_ALLOW_NETS: bad prefix: %s", cidr)
		}
		list = append(list, prefix)
	}
	return &AllowList{nets: list}, nil
}

// parseU8 reads a prefix length as Rust's u8::from_str does: digits, after an optional "+".
func parseU8(s string) (int, bool) {
	s = strings.TrimPrefix(s, "+")
	if s == "" || strings.ContainsAny(s, "+-") {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, 8)
	if err != nil {
		return 0, false
	}
	return int(n), true
}

// Allows says whether addr may connect. An IPv4 address mapped into IPv6 ("::ffff:192.168.1.5") counts as the IPv4
// one; a zone ("fe80::1%eth0") is not looked at.
func (l *AllowList) Allows(addr netip.Addr) bool {
	addr = Normalize(addr).WithZone("")
	for _, n := range l.nets {
		if n.Contains(addr) {
			return true
		}
	}
	return false
}

// AllowsIP is Allows for a net.IP (false for one that is not an address).
func (l *AllowList) AllowsIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	return ok && l.Allows(addr)
}

// Normalize makes "::ffff:192.168.1.5" 192.168.1.5.
func Normalize(addr netip.Addr) netip.Addr {
	if addr.Is4In6() {
		return addr.Unmap()
	}
	return addr
}
