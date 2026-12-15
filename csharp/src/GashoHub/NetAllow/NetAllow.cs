// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package netallow is who may connect at all, by source address: netallow.ts of the TypeScript gasho-hub
// (4rtofl/Gasho.Legacy 3cbef57) and src/netallow.rs of the Rust one. Registration (package auth) decides what they may
// do. It does not depend on Laravel Go.
//
// go/internal/netallow/netallow.go. The networks are read as Go's net/netip reads them (ParseAddr), which takes less
// than .NET's IPAddress.Parse does ("10.1", "010.0.0.1", "[::1]").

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
    public static IPAddress Normalize(IPAddress addr) => addr.IsIPv4MappedToIPv6 ? addr.MapToIPv4() : addr;

    /// <summary>Reads GASHO_ALLOW_NETS: CIDRs separated by commas, and the aliases "lan" and "tailscale". Empty (or only
    /// white space) is "lan".</summary>
    public static List<string> ParseNets(string spec)
    {
        if (strings.TrimSpace(spec) == "")
        {
            return [.. LanNets];
        }
        var output = new List<string>();
        foreach (var item in spec.Split(','))
        {
            string part = strings.TrimSpace(item);
            switch (part)
            {
                case "":
                    break;
                case "lan":
                    output.AddRange(LanNets);
                    break;
                case "tailscale":
                    output.AddRange(TailscaleNets);
                    break;
                default:
                    output.Add(part);
                    break;
            }
        }
        return output;
    }

    /// <summary>The networks that may connect.</summary>
    public sealed class AllowList
    {
        /// <summary>Each network's address (4 bytes or 16, as netip.Prefix keeps it), masked to its prefix.</summary>
        readonly List<(byte[] Addr, int Bits)> nets;

        internal AllowList(List<(byte[] Addr, int Bits)> nets) => this.nets = nets;

        /// <summary>Says whether addr may connect. An IPv4 address mapped into IPv6 ("::ffff:192.168.1.5") counts as the
        /// IPv4 one; a zone ("fe80::1%eth0") is not looked at.</summary>
        public bool Allows(IPAddress addr)
        {
            byte[] a = Normalize(addr).GetAddressBytes();
            foreach (var (n, bits) in nets)
            {
                // netip.Prefix.Contains: an address of the other family is not in it.
                if (n.Length == a.Length && sameBits(n, a, bits))
                {
                    return true;
                }
            }
            return false;
        }

        /// <summary>Allows for a net.IP (false for one that is not an address).</summary>
        public bool AllowsIP(IPAddress? ip) => ip is not null && Allows(ip);
    }

    /// <summary>Reads the networks. It fails, with the message of the TypeScript gasho-hub, for a network that is not
    /// one.</summary>
    public static AllowList New(List<string> nets)
    {
        var list = new List<(byte[], int)>(nets.Count);
        foreach (var cidr in nets)
        {
            var (a, p, hasPrefix) = strings.Cut(cidr, "/");
            // Rust's IpAddr takes no zone ("fe80::1%eth0").
            if (parseAddr(a) is not var (addr, zone) || zone != "")
            {
                throw new GoError($"GASHO_ALLOW_NETS: not an IP network: {cidr}");
            }
            int bits = addr.Length * 8;
            if (hasPrefix)
            {
                if (parseU8(p) is not { } n || n > bits)
                {
                    throw new GoError($"GASHO_ALLOW_NETS: bad prefix: {cidr}");
                }
                bits = n;
            }
            list.Add((mask(addr, bits), bits));
        }
        return new AllowList(list);
    }

    /// <summary>Reads a prefix length as Rust's u8::from_str does: digits, after an optional "+".</summary>
    static int? parseU8(string s)
    {
        s = strings.TrimPrefix(s, "+");
        if (s == "" || strings.ContainsAny(s, "+-"))
        {
            return null;
        }
        int n = 0;
        foreach (char c in s)
        {
            if (c is < '0' or > '9')
            {
                return null;
            }
            n = n * 10 + (c - '0');
            if (n > byte.MaxValue)
            {
                return null;
            }
        }
        return n;
    }

    /// <summary>addr with the bits after the first bits cleared (netip.Addr.Prefix).</summary>
    static byte[] mask(byte[] addr, int bits)
    {
        var m = (byte[])addr.Clone();
        for (int i = 0; i < m.Length; i++)
        {
            int keep = Math.Clamp(bits - i * 8, 0, 8);
            m[i] &= (byte)(0xFF00 >> keep);
        }
        return m;
    }

    /// <summary>Whether the first bits of a and b are the same.</summary>
    static bool sameBits(byte[] a, byte[] b, int bits)
    {
        for (int i = 0; i < a.Length && bits > 0; i++, bits -= 8)
        {
            int keep = Math.Min(bits, 8);
            byte m = (byte)(0xFF00 >> keep);
            if ((a[i] & m) != (b[i] & m))
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>netip.ParseAddr: the address (4 bytes for IPv4, 16 for IPv6) and its zone ("" for none); null where it
    /// fails.</summary>
    internal static (byte[] Addr, string Zone)? parseAddr(string s)
    {
        foreach (char c in s)
        {
            switch (c)
            {
                case '.':
                    return parseIPv4(s) is { } v4 ? (v4, "") : null;
                case ':':
                    return parseIPv6(s);
                case '%':
                    // An IPv6 address with a zone, without the address.
                    return null;
            }
        }
        return null;
    }

    /// <summary>netip's parseIPv4Fields: four decimal fields of 0-255, without leading zeros.</summary>
    static bool parseIPv4Fields(ReadOnlySpan<char> s, Span<byte> fields)
    {
        int val = 0, pos = 0, digLen = 0;
        for (int i = 0; i < s.Length; i++)
        {
            char c = s[i];
            if (c is >= '0' and <= '9')
            {
                if (digLen == 1 && val == 0)
                {
                    return false;
                }
                val = val * 10 + (c - '0');
                digLen++;
                if (val > 255)
                {
                    return false;
                }
            }
            else if (c == '.')
            {
                if (i == 0 || i == s.Length - 1 || s[i - 1] == '.' || pos == 3)
                {
                    return false;
                }
                fields[pos++] = (byte)val;
                val = 0;
                digLen = 0;
            }
            else
            {
                return false;
            }
        }
        if (pos < 3)
        {
            return false;
        }
        fields[3] = (byte)val;
        return true;
    }

    static byte[]? parseIPv4(string s)
    {
        var ip = new byte[4];
        return parseIPv4Fields(s, ip) ? ip : null;
    }

    /// <summary>netip's parseIPv6.</summary>
    static (byte[] Addr, string Zone)? parseIPv6(string input)
    {
        ReadOnlySpan<char> s = input;
        string zone = "";
        int z = input.IndexOf('%');
        if (z >= 0)
        {
            s = input.AsSpan(0, z);
            zone = input[(z + 1)..];
            if (zone == "")
            {
                return null;
            }
        }
        var ip = new byte[16];
        int ellipsis = -1;
        if (s.Length >= 2 && s[0] == ':' && s[1] == ':')
        {
            ellipsis = 0;
            s = s[2..];
            if (s.IsEmpty)
            {
                return (ip, zone);
            }
        }
        int i = 0;
        while (i < 16)
        {
            int off = 0;
            uint acc = 0;
            for (; off < s.Length; off++)
            {
                char c = s[off];
                if (c is >= '0' and <= '9')
                {
                    acc = (acc << 4) + (uint)(c - '0');
                }
                else if (c is >= 'a' and <= 'f')
                {
                    acc = (acc << 4) + (uint)(c - 'a' + 10);
                }
                else if (c is >= 'A' and <= 'F')
                {
                    acc = (acc << 4) + (uint)(c - 'A' + 10);
                }
                else
                {
                    break;
                }
                if (off > 3 || acc > ushort.MaxValue)
                {
                    return null;
                }
            }
            if (off == 0)
            {
                return null;
            }
            // Followed by a dot: an IPv4 address at the end.
            if (off < s.Length && s[off] == '.')
            {
                if (ellipsis < 0 && i != 12 || i + 4 > 16 || !parseIPv4Fields(s, ip.AsSpan(i, 4)))
                {
                    return null;
                }
                s = [];
                i += 4;
                break;
            }
            ip[i] = (byte)(acc >> 8);
            ip[i + 1] = (byte)acc;
            i += 2;
            s = s[off..];
            if (s.IsEmpty)
            {
                break;
            }
            if (s[0] != ':' || s.Length == 1)
            {
                return null;
            }
            s = s[1..];
            if (s[0] == ':')
            {
                if (ellipsis >= 0)
                {
                    return null;
                }
                ellipsis = i;
                s = s[1..];
                if (s.IsEmpty)
                {
                    break;
                }
            }
        }
        if (!s.IsEmpty)
        {
            return null;
        }
        if (i < 16)
        {
            if (ellipsis < 0)
            {
                return null;
            }
            int n = 16 - i;
            for (int j = i - 1; j >= ellipsis; j--)
            {
                ip[j + n] = ip[j];
            }
            Array.Clear(ip, ellipsis, n);
        }
        else if (ellipsis >= 0)
        {
            // The :: must stand for one field of zeros at least.
            return null;
        }
        return (ip, zone);
    }
}
