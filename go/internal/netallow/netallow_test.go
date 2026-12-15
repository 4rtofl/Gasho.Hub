// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package netallow

import (
	"net"
	"net/netip"
	"testing"
)

func mustNew(t *testing.T, nets []string) *AllowList {
	t.Helper()
	l, err := New(nets)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func ip(a string) netip.Addr { return netip.MustParseAddr(a) }

func TestLanByDefaultAndAliases(t *testing.T) {
	lan := mustNew(t, ParseNets(""))
	for a, want := range map[string]bool{
		"127.0.0.1": true, "::ffff:192.168.1.5": true, "fe80::1": true, "8.8.8.8": false, "100.100.1.1": false,
	} {
		if lan.Allows(ip(a)) != want {
			t.Errorf("lan %s: want %v", a, want)
		}
	}
	ts := mustNew(t, ParseNets("tailscale, 8.8.8.8"))
	for a, want := range map[string]bool{"100.100.1.1": true, "8.8.8.8": true, "127.0.0.1": false} {
		if ts.Allows(ip(a)) != want {
			t.Errorf("tailscale %s: want %v", a, want)
		}
	}
}

func TestBadNetworksAreRefused(t *testing.T) {
	for cidr, want := range map[string]string{
		"nope":         "GASHO_ALLOW_NETS: not an IP network: nope",
		"10.0.0.0/x":   "GASHO_ALLOW_NETS: bad prefix: 10.0.0.0/x",
		"10.0.0.0/33":  "GASHO_ALLOW_NETS: bad prefix: 10.0.0.0/33",
		"fe80::1%eth0": "GASHO_ALLOW_NETS: not an IP network: fe80::1%eth0",
	} {
		_, err := New([]string{cidr})
		if err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %q", cidr, err, want)
		}
	}
	if _, err := New([]string{"10.0.0.0/+8"}); err != nil {
		t.Errorf("a prefix Rust reads: %v", err)
	}
}

// apps/hub/test/auth.test.ts:39 (4rtofl/Gasho.Legacy 3cbef57).
func TestAllowListLanByDefaultTailscaleOnRequestPublicAddressesRefused(t *testing.T) {
	lan := mustNew(t, ParseNets(""))
	for _, a := range []string{"127.0.0.1", "::1", "::ffff:192.168.1.5", "192.168.1.5", "10.1.2.3", "172.20.0.1", "fe80::1", "fd00::1"} {
		if !lan.Allows(ip(a)) {
			t.Errorf("%s should be allowed", a)
		}
	}
	for _, a := range []string{"8.8.8.8", "::ffff:1.1.1.1", "2001:db8::1", "100.64.1.1", "172.32.0.1"} {
		if lan.Allows(ip(a)) {
			t.Errorf("%s should be refused", a)
		}
	}
	if !mustNew(t, ParseNets("lan,tailscale")).Allows(ip("100.101.102.103")) {
		t.Error("tailscale")
	}
	custom := mustNew(t, ParseNets("192.168.10.0/24"))
	if !custom.Allows(ip("192.168.10.9")) || custom.Allows(ip("127.0.0.1")) {
		t.Error("custom")
	}
	if _, err := New([]string{"not-an-ip/8"}); err == nil {
		t.Error("not-an-ip/8")
	}
	if Normalize(ip("::ffff:10.0.0.1")) != ip("10.0.0.1") {
		t.Error("normalize")
	}
	if !lan.AllowsIP(net.ParseIP("192.168.1.5")) || !lan.AllowsIP(net.IPv4(10, 0, 0, 1).To4()) {
		t.Error("net.IP")
	}
}
