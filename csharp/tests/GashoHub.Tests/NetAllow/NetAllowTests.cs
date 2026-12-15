// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/netallow/netallow_test.go.

namespace Gasho.Hub.Tests.NetAllow;

using System.Net;
using Gasho.Hub.NetAllow;

public sealed class NetAllowTests
{
    static netallow.AllowList mustNew(List<string> nets) => netallow.New(nets);

    static IPAddress ip(string a) => IPAddress.Parse(a);

    [Fact]
    public void TestLanByDefaultAndAliases()
    {
        var wrong = new List<string>();
        var lan = mustNew(netallow.ParseNets(""));
        foreach (var (a, want) in new (string, bool)[] { ("127.0.0.1", true), ("::ffff:192.168.1.5", true), ("fe80::1", true), ("8.8.8.8", false), ("100.100.1.1", false) })
        {
            if (lan.Allows(ip(a)) != want)
            {
                wrong.Add($"lan {a}: want {want}");
            }
        }
        var ts = mustNew(netallow.ParseNets("tailscale, 8.8.8.8"));
        foreach (var (a, want) in new (string, bool)[] { ("100.100.1.1", true), ("8.8.8.8", true), ("127.0.0.1", false) })
        {
            if (ts.Allows(ip(a)) != want)
            {
                wrong.Add($"tailscale {a}: want {want}");
            }
        }
        Assert.True(wrong.Count == 0, string.Join("\n", wrong));
    }

    [Fact]
    public void TestBadNetworksAreRefused()
    {
        var wrong = new List<string>();
        foreach (var (cidr, want) in new (string, string)[]
        {
            ("nope", "GASHO_ALLOW_NETS: not an IP network: nope"),
            ("10.0.0.0/x", "GASHO_ALLOW_NETS: bad prefix: 10.0.0.0/x"),
            ("10.0.0.0/33", "GASHO_ALLOW_NETS: bad prefix: 10.0.0.0/33"),
            ("fe80::1%eth0", "GASHO_ALLOW_NETS: not an IP network: fe80::1%eth0"),
        })
        {
            try
            {
                netallow.New([cidr]);
                wrong.Add($"{cidr}: taken, want {want}");
            }
            catch (GoError e) when (e.Message != want)
            {
                wrong.Add($"{cidr}: {e.Message}, want {want}");
            }
            catch (GoError)
            {
            }
        }
        try
        {
            netallow.New(["10.0.0.0/+8"]);
        }
        catch (GoError e)
        {
            wrong.Add($"a prefix Rust reads: {e.Message}");
        }
        Assert.True(wrong.Count == 0, string.Join("\n", wrong));
    }

    // apps/hub/test/auth.test.ts:39 (4rtofl/Gasho.Legacy 3cbef57).
    [Fact]
    public void TestAllowListLanByDefaultTailscaleOnRequestPublicAddressesRefused()
    {
        var wrong = new List<string>();
        var lan = mustNew(netallow.ParseNets(""));
        foreach (var a in new[] { "127.0.0.1", "::1", "::ffff:192.168.1.5", "192.168.1.5", "10.1.2.3", "172.20.0.1", "fe80::1", "fd00::1" })
        {
            if (!lan.Allows(ip(a)))
            {
                wrong.Add($"{a} should be allowed");
            }
        }
        foreach (var a in new[] { "8.8.8.8", "::ffff:1.1.1.1", "2001:db8::1", "100.64.1.1", "172.32.0.1" })
        {
            if (lan.Allows(ip(a)))
            {
                wrong.Add($"{a} should be refused");
            }
        }
        if (!mustNew(netallow.ParseNets("lan,tailscale")).Allows(ip("100.101.102.103")))
        {
            wrong.Add("tailscale");
        }
        var custom = mustNew(netallow.ParseNets("192.168.10.0/24"));
        if (!custom.Allows(ip("192.168.10.9")) || custom.Allows(ip("127.0.0.1")))
        {
            wrong.Add("custom");
        }
        Assert.Throws<GoError>(() => netallow.New(["not-an-ip/8"]));
        if (!netallow.Normalize(ip("::ffff:10.0.0.1")).Equals(ip("10.0.0.1")))
        {
            wrong.Add("normalize");
        }
        // net.ParseIP gives 16 bytes for an IPv4 address; net.IPv4(...).To4() gives 4.
        if (!lan.AllowsIP(ip("192.168.1.5").MapToIPv6()) || !lan.AllowsIP(new IPAddress([10, 0, 0, 1])))
        {
            wrong.Add("net.IP");
        }
        Assert.True(wrong.Count == 0, string.Join("\n", wrong));
    }
}
