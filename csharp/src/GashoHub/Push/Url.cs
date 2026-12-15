// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What push reads of a push service's URL as Go's net/url (Go 1.27) parses it: whether it is one, its scheme and its
// host. The path, the query and the fragment are only checked, as url.Parse checks them.

namespace Gasho.Hub.Push;

public static partial class push
{
    /// <summary>Go's net/url, for what push reads of a URL.</summary>
    internal static class url
    {
        /// <summary>A URL as url.Parse gives it: its scheme (in lower case), whether it is opaque, and its host
        /// (host[:port], its %XX decoded).</summary>
        internal sealed class URL
        {
            public string Scheme { get; init; } = "";

            public string Opaque { get; init; } = "";

            public string Host { get; init; } = "";

            /// <summary>The host without its port, and without the brackets of an IPv6 address.</summary>
            public string Hostname() => splitHostPort(Host).Host;

            /// <summary>The port, "" when there is none.</summary>
            public string Port() => splitHostPort(Host).Port;
        }

        /// <summary>url.Parse: throws, with Go's message, for what it cannot read.</summary>
        public static URL Parse(string rawURL)
        {
            var (u, frag, _) = strings.Cut(rawURL, "#");
            URL parsed;
            try
            {
                parsed = parse(u);
            }
            catch (GoError e)
            {
                throw new GoError($"parse {quote(u)}: {e.Message}", e);
            }
            if (frag != "")
            {
                try
                {
                    unescape(frag, mode.fragment);
                }
                catch (GoError e)
                {
                    throw new GoError($"parse {quote(rawURL)}: {e.Message}", e);
                }
            }
            return parsed;
        }

        /// <summary>url.Parse, null when it fails.</summary>
        public static URL? TryParse(string rawURL)
        {
            try
            {
                return Parse(rawURL);
            }
            catch (GoError)
            {
                return null;
            }
        }

        /// <summary>%q of a string without control characters (url.Parse refuses them).</summary>
        static string quote(string s) => "\"" + s.Replace("\\", "\\\\", StringComparison.Ordinal).Replace("\"", "\\\"", StringComparison.Ordinal) + "\"";

        static URL parse(string rawURL)
        {
            foreach (char c in rawURL)
            {
                if (c < ' ' || c == 0x7f)
                {
                    throw new GoError("net/url: invalid control character in URL");
                }
            }
            if (rawURL == "*")
            {
                return new URL();
            }
            var (scheme, rest) = getScheme(rawURL);
            scheme = scheme.ToLowerInvariant();
            if (rest.EndsWith('?') && rest.Count(c => c == '?') == 1)
            {
                rest = rest[..^1];
            }
            else
            {
                rest = strings.Cut(rest, "?").Before;
            }
            if (!rest.StartsWith('/'))
            {
                if (scheme != "")
                {
                    // Rootless paths per RFC 3986 are opaque.
                    return new URL { Scheme = scheme, Opaque = rest };
                }
                if (strings.Cut(rest, "/").Before.Contains(':', StringComparison.Ordinal))
                {
                    throw new GoError("first path segment in URL cannot contain colon");
                }
            }
            string host = "";
            if ((scheme != "" || !rest.StartsWith("///", StringComparison.Ordinal)) && rest.StartsWith("//", StringComparison.Ordinal))
            {
                string authority = rest[2..];
                rest = "";
                int i = authority.IndexOf('/', StringComparison.Ordinal);
                if (i >= 0)
                {
                    rest = authority[i..];
                    authority = authority[..i];
                }
                host = parseAuthority(scheme, authority);
            }
            unescape(rest, mode.path);
            return new URL { Scheme = scheme, Host = host };
        }

        static (string Scheme, string After) getScheme(string rawURL)
        {
            for (int i = 0; i < rawURL.Length; i++)
            {
                char c = rawURL[i];
                if (char.IsAsciiLetter(c))
                {
                    continue;
                }
                if (char.IsAsciiDigit(c) || c is '+' or '-' or '.')
                {
                    if (i == 0)
                    {
                        return ("", rawURL);
                    }
                    continue;
                }
                if (c == ':')
                {
                    if (i == 0)
                    {
                        throw new GoError("missing protocol scheme");
                    }
                    return (rawURL[..i], rawURL[(i + 1)..]);
                }
                // An invalid character: there is no valid scheme.
                return ("", rawURL);
            }
            return ("", rawURL);
        }

        static string parseAuthority(string scheme, string authority)
        {
            int i = authority.LastIndexOf('@');
            string host = parseHost(scheme, i < 0 ? authority : authority[(i + 1)..]);
            if (i < 0)
            {
                return host;
            }
            string userinfo = authority[..i];
            if (!validUserinfo(userinfo))
            {
                throw new GoError("net/url: invalid userinfo");
            }
            foreach (var part in userinfo.Split(':', 2))
            {
                unescape(part, mode.userPassword);
            }
            return host;
        }

        static string parseHost(string scheme, string host)
        {
            int open = host.LastIndexOf('[');
            if (open > 0)
            {
                throw new GoError("invalid IP-literal");
            }
            if (open == 0)
            {
                // An IP-Literal of RFC 3986 and RFC 6874: "[fe80::1]", "[fe80::1%25en0]", "[fe80::1]:80".
                int close = host.LastIndexOf(']');
                if (close < 0)
                {
                    throw new GoError("missing ']' in host");
                }
                string colonPort = host[(close + 1)..];
                if (!validOptionalPort(colonPort))
                {
                    throw new GoError($"invalid port {quote(colonPort)} after host");
                }
                string unescapedColonPort = unescape(colonPort, mode.host);
                string hostname = host[1..close];
                string unescapedHostname;
                int zone = hostname.IndexOf("%25", StringComparison.Ordinal);
                if (zone >= 0)
                {
                    unescapedHostname = unescape(hostname[..zone], mode.host) + unescape(hostname[zone..], mode.zone);
                }
                else
                {
                    unescapedHostname = unescape(hostname, mode.host);
                }
                // Only an IPv6 address may be in brackets (RFC 3986): no IPv4, though an IPv4-mapped one may.
                if (!isIPv6(unescapedHostname))
                {
                    throw new GoError(isIPv4(unescapedHostname) ? "invalid IP-literal" : $"invalid host: ParseAddr({quote(unescapedHostname)}): unable to parse IP");
                }
                return "[" + unescapedHostname + "]" + unescapedColonPort;
            }
            int colon = host.IndexOf(':', StringComparison.Ordinal);
            if (colon >= 0)
            {
                int last = host.LastIndexOf(':');
                // Colons in the host of an http or https URL: the first one starts the port (Go's urlstrictcolons).
                if (last != colon && scheme != "http" && scheme != "https")
                {
                    colon = last;
                }
                string colonPort = host[colon..];
                if (!validOptionalPort(colonPort))
                {
                    throw new GoError($"invalid port {quote(colonPort)} after host");
                }
            }
            return unescape(host, mode.host);
        }

        static bool validOptionalPort(string port) => port == "" || port[0] == ':' && port[1..].All(char.IsAsciiDigit);

        static (string Host, string Port) splitHostPort(string hostPort)
        {
            string host = hostPort, port = "";
            int colon = host.LastIndexOf(':');
            if (colon >= 0 && validOptionalPort(host[colon..]))
            {
                port = host[(colon + 1)..];
                host = host[..colon];
            }
            if (host.StartsWith('[') && host.EndsWith(']'))
            {
                host = host[1..^1];
            }
            return (host, port);
        }

        static bool validUserinfo(string s)
        {
            foreach (char c in s)
            {
                if (char.IsAsciiLetterOrDigit(c) || "-._:~!$&'()*+,;=%@".Contains(c, StringComparison.Ordinal))
                {
                    continue;
                }
                return false;
            }
            return true;
        }

        /// <summary>netip.ParseAddr of an IPv4 address: four decimal numbers, no leading zeros.</summary>
        static bool isIPv4(string s)
        {
            var parts = s.Split('.');
            return parts.Length == 4 && parts.All(p => p.Length is >= 1 and <= 3 && (p.Length == 1 || p[0] != '0') && p.All(char.IsAsciiDigit) && int.Parse(p, System.Globalization.CultureInfo.InvariantCulture) <= 255);
        }

        /// <summary>netip.ParseAddr of an IPv6 address, with a zone or not (fe80::1%en0).</summary>
        static bool isIPv6(string s)
        {
            var (address, zone, zoned) = strings.Cut(s, "%");
            if (zoned && zone == "" || !address.Contains(':', StringComparison.Ordinal))
            {
                return false;
            }
            return System.Net.IPAddress.TryParse(address, out var ip) && ip.AddressFamily == System.Net.Sockets.AddressFamily.InterNetworkV6;
        }

        enum mode
        {
            path,
            host,
            zone,
            userPassword,
            fragment,
        }

        /// <summary>Whether a byte of a host is to be escaped (shouldEscape of encodeHost and encodeZone).</summary>
        static bool hostEscapes(int c) => !(char.IsAsciiLetterOrDigit((char)c) || "!$&'()*+,;=:[]<>\"-_.~".Contains((char)c, StringComparison.Ordinal));

        /// <summary>unescape: s with its %XX decoded; throws for one that is not (an EscapeError), and in a host for a
        /// character that may not be there or an ASCII one escaped (an InvalidHostError).</summary>
        static string unescape(string s, mode m)
        {
            for (int i = 0; i < s.Length;)
            {
                char c = s[i];
                if (c == '%')
                {
                    if (i + 2 >= s.Length || !char.IsAsciiHexDigit(s[i + 1]) || !char.IsAsciiHexDigit(s[i + 2]))
                    {
                        string bad = s[i..];
                        throw new GoError($"invalid URL escape {quote(bad.Length > 3 ? bad[..3] : bad)}");
                    }
                    int v = Convert.ToInt32(s.Substring(i + 1, 2), 16);
                    // In a host, %-encoding is only for bytes that are not ASCII, but %25 (a zone's %).
                    if (m == mode.host && v < 0x80 && s.Substring(i, 3) != "%25")
                    {
                        throw new GoError($"invalid URL escape {quote(s.Substring(i, 3))}");
                    }
                    if (m == mode.zone && s.Substring(i, 3) != "%25" && v != ' ' && hostEscapes(v))
                    {
                        throw new GoError($"invalid URL escape {quote(s.Substring(i, 3))}");
                    }
                    i += 3;
                    continue;
                }
                if (m is mode.host or mode.zone && c < 0x80 && hostEscapes(c))
                {
                    throw new GoError($"invalid character {quote(c.ToString())} in host name");
                }
                i++;
            }
            if (!s.Contains('%', StringComparison.Ordinal))
            {
                return s;
            }
            var bytes = new List<byte>(s.Length);
            int start = 0;
            for (int i = s.IndexOf('%', StringComparison.Ordinal); i >= 0; i = s.IndexOf('%', start))
            {
                bytes.AddRange(utf8.Encode(s[start..i]));
                bytes.Add(Convert.ToByte(s.Substring(i + 1, 2), 16));
                start = i + 3;
            }
            bytes.AddRange(utf8.Encode(s[start..]));
            return utf8.Decode(bytes.ToArray());
        }
    }
}
