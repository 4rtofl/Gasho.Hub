// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package netallow is who may connect at all, by source address: netallow.ts of the TypeScript gasho-hub (4rtofl/Gasho
// 3cbef57) and src/netallow.rs of the Rust one. Registration (package auth) decides what they may do. It does not
// depend on Laravel Go.

namespace Gasho.Hub.NetAllow;

using System.Net;

public static partial class netallow
{
    /// <summary>This machine and private LAN ranges (IPv4 private and link-local, IPv6 ULA and link-local).</summary>
    public static readonly List<string> LanNets =
    [
        "127.0.0.0/8",
        "::1/128",
        "10.0.0.0/8",
        "172.16.0.0/12",
        "192.168.0.0/16",
        "169.254.0.0/16",
        "fc00::/7",
        "fe80::/10",
    ];

    /// <summary>Tailscale's address ranges, for global access through Tailscale.</summary>
    public static readonly List<string> TailscaleNets = ["100.64.0.0/10", "fd7a:115c:a1e0::/48"];

    /// <summary>Makes "::ffff:192.168.1.5" 192.168.1.5.</summary>
    public static IPAddress Normalize(IPAddress addr) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Reads GASHO_ALLOW_NETS: CIDRs separated by commas, and the aliases "lan" and "tailscale". Empty (or only
    /// white space) is "lan".</summary>
    public static List<string> ParseNets(string spec) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>The networks that may connect.</summary>
    public sealed class AllowList
    {
        /// <summary>Says whether addr may connect. An IPv4 address mapped into IPv6 ("::ffff:192.168.1.5") counts as the
        /// IPv4 one; a zone ("fe80::1%eth0") is not looked at.</summary>
        public bool Allows(IPAddress addr) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

        /// <summary>Allows for a net.IP (false for one that is not an address).</summary>
        public bool AllowsIP(IPAddress? ip) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");
    }

    /// <summary>Reads the networks. It fails, with the message of the TypeScript gasho-hub, for a network that is not
    /// one.</summary>
    public static AllowList New(List<string> nets) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");
}
