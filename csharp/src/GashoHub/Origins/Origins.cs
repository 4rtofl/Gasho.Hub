// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package origins says which pages (by their Origin) may use gasho-hub from a browser: its own, the screen served by
// gasho-web on another port of the same host name (GASHO_WEB_PORT), and the origins added in hub.env
// (GASHO_HUB_ALLOW_ORIGINS), as go/internal/origins does. The API, the relay's /ws/client, and the plugins' files and
// the media ask it alike.
//
// go/internal/origins/origins.go. Files gives the CORS headers as github.com/rs/cors (v1.11.1) does with the options the
// Go gasho-hub gives it.

namespace Gasho.Hub.Origins;

using Gasho.Hub.Ws;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.Primitives;

public static class origins
{
    /// <summary>What the policy says of a request's Origin.</summary>
    public enum Answer
    {
        /// <summary>Another origin, not allowed; or one that cannot be read.</summary>
        Refused,

        /// <summary>gasho-hub's own (the Origin's host is the request's Host), as before gasho-web.</summary>
        Same,

        /// <summary>Another origin that is allowed (gasho-web's, or one added); it gets the CORS headers.</summary>
        Allowed,
    }

    // Go's names of the answers: origins.Refused, origins.Same, origins.Allowed.
    public const Answer Refused = Answer.Refused;
    public const Answer Same = Answer.Same;
    public const Answer Allowed = Answer.Allowed;

    /// <summary>Who is allowed. Its default allows gasho-hub's own origin only.</summary>
    public record struct Policy
    {
        /// <summary>gasho-web's port: a page of the request's host name on it is allowed. 0 for none.</summary>
        public int WebPort { get; set; }

        /// <summary>The origins added (scheme://host[:port], as Parse writes them); null for none.</summary>
        public List<string>? Extra { get; set; }

        /// <summary>What the policy says of origin (the request's Origin) for a request to host (its Host).</summary>
        public readonly Answer Check(string origin, string host)
        {
            if (ws.URLHost(origin) is not { } authority)
            {
                return Answer.Refused;
            }
            if (authority == strings.ToLower(host))
            {
                return Answer.Same;
            }
            if (normalize(origin) is not { } normalized)
            {
                return Answer.Refused;
            }
            if (Extra is not null && Extra.Contains(normalized))
            {
                return Answer.Allowed;
            }
            if (WebPort == 0)
            {
                return Answer.Refused;
            }
            string port;
            switch (strings.Cut(normalized, "://").Before)
            {
                case "http":
                    port = "80";
                    break;
                case "https":
                    port = "443";
                    break;
                default:
                    return Answer.Refused;
            }
            var (name, p2) = splitHost(authority);
            if (p2 != "")
            {
                port = p2;
            }
            var (hostName, _) = splitHost(strings.ToLower(host));
            if (name == "" || name != hostName || port != strconv.Itoa(WebPort))
            {
                return Answer.Refused;
            }
            return Answer.Allowed;
        }

        /// <summary>Whether origin may use gasho-hub from a page: its own, or one allowed.</summary>
        public readonly bool Permits(string origin, string host) => Check(origin, host) != Answer.Refused;

        /// <summary>Whether a request is to be refused (403): it carries a cookie (a browser's credentials) from a page of
        /// another origin that is not allowed.</summary>
        public readonly bool Refuses(HttpRequest r)
        {
            string origin = first(r.Headers.Origin);
            return origin != "" && first(r.Headers.Cookie) != "" && Check(origin, r.Host.Value ?? "") == Answer.Refused;
        }

        /// <summary>Gives the plugins' files and the media the CORS headers for an allowed origin, with credentials; a
        /// request with a cookie from an origin not allowed is refused (Refuses).</summary>
        public readonly RequestDelegate Files(RequestDelegate next)
        {
            var p = this;
            // cors.Options: AllowOriginVaryRequestFunc (Check is Allowed), AllowedMethods GET and HEAD, AllowedHeaders "*",
            // AllowCredentials, MaxAge PreflightMaxAge; an answer to a preflight is 204 (OptionsSuccessStatus), without
            // the handler.
            return async context =>
            {
                var r = context.Request;
                var headers = context.Response.Headers;
                bool allowed(string origin) => p.Check(origin, r.Host.Value ?? "") == Answer.Allowed;
                if (r.Method == "OPTIONS" && first(r.Headers.AccessControlRequestMethod) != "")
                {
                    headers.Append("Vary", "Origin, Access-Control-Request-Method, Access-Control-Request-Headers");
                    string origin = first(r.Headers.Origin);
                    if (origin != "" && allowed(origin) && methodAllowed(first(r.Headers.AccessControlRequestMethod)))
                    {
                        headers.AccessControlAllowOrigin = r.Headers.Origin;
                        headers.AccessControlAllowMethods = r.Headers.AccessControlRequestMethod;
                        var requested = r.Headers.AccessControlRequestHeaders;
                        if (requested.Count > 0 && !string.IsNullOrEmpty(requested[0]))
                        {
                            headers.AccessControlAllowHeaders = requested;
                        }
                        headers.AccessControlAllowCredentials = "true";
                        headers.AccessControlMaxAge = strconv.Itoa((long)PreflightMaxAge.TotalSeconds);
                    }
                    context.Response.StatusCode = StatusCodes.Status204NoContent;
                    return;
                }
                headers.Append("Vary", "Origin");
                string o = first(r.Headers.Origin);
                if (o != "" && allowed(o) && methodAllowed(r.Method))
                {
                    headers.AccessControlAllowOrigin = r.Headers.Origin;
                    headers.AccessControlAllowCredentials = "true";
                }
                if (p.Refuses(r))
                {
                    await http.Error(context, "cross-origin request", StatusCodes.Status403Forbidden);
                    return;
                }
                await next(context);
            };
        }
    }

    /// <summary>The methods a CORS request may use: rs/cors's isMethodAllowed, with OPTIONS (a preflight) always.</summary>
    static bool methodAllowed(string method) => method is "OPTIONS" or "GET" or "HEAD";

    /// <summary>r.Header.Get: the first value of a header, or "".</summary>
    static string first(StringValues values) => values.Count > 0 ? values[0] ?? "" : "";

    /// <summary>A host and its port ("" when it has none); an IPv6 address keeps its brackets.</summary>
    static (string Host, string Port) splitHost(string authority) =>
        splitHostPort(authority) is var (h, p) ? (h.Contains(':', StringComparison.Ordinal) ? "[" + h + "]" : h, p) : (authority, "");

    /// <summary>net.SplitHostPort: null where it fails.</summary>
    static (string Host, string Port)? splitHostPort(string hostport)
    {
        int j = 0, k = 0;
        // The port starts after the last colon.
        int i = hostport.LastIndexOf(':');
        if (i < 0)
        {
            return null;
        }
        string host;
        if (hostport[0] == '[')
        {
            // Expect the first ']' just before the last ':'.
            int end = hostport.IndexOf(']');
            if (end < 0 || end + 1 != i)
            {
                return null;
            }
            host = hostport[1..end];
            (j, k) = (1, end + 1);
        }
        else
        {
            host = hostport[..i];
            if (host.Contains(':', StringComparison.Ordinal))
            {
                return null;
            }
        }
        if (hostport.AsSpan(j).Contains('[') || hostport.AsSpan(k).Contains(']'))
        {
            return null;
        }
        return (host, hostport[(i + 1)..]);
    }

        /// <summary>gasho-web's port when GASHO_WEB_PORT is not set (4rtofl/Gasho.Epic#4).</summary>
        public const int DefaultWebPort = 7740;

        /// <summary>How long a browser may keep an answer to a preflight.</summary>
        public static readonly TimeSpan PreflightMaxAge = TimeSpan.FromMinutes(10);

        /// <summary>Reads GASHO_HUB_ALLOW_ORIGINS: origins separated by commas (spaces around them and empty ones are let go).
        /// Each is written as a browser sends it (lower case, without the scheme's own port). Null for none.</summary>
        public static List<string>? Parse(string list)
        {
            List<string>? output = null;
            foreach (var part in list.Split(','))
            {
                string item = strings.TrimSpace(part);
                if (item == "")
                {
                    continue;
                }
                string? origin = normalize(item) ?? throw new GoError($"GASHO_HUB_ALLOW_ORIGINS: not an origin (scheme://host[:port]): {item}");
                (output ??= []).Add(origin);
            }
            return output;
        }

        /// <summary>Reads GASHO_WEB_PORT.</summary>
        public static int ParsePort(string value) =>
            (int?)strconv.ParseUint(value, 16) ?? throw new GoError($"GASHO_WEB_PORT is not a port: {value}");

        /// <summary>An origin as a browser sends it: scheme://host[:port], lower case, without the scheme's own port. A path,
        /// a query or user information makes it not an origin (null).</summary>
        internal static string? normalize(string origin)
        {
            int cut = origin.IndexOf("://", StringComparison.Ordinal);
            if (cut < 0)
            {
                return null;
            }
            string scheme = origin[..cut], rest = origin[(cut + 3)..];
            if (rest.AsSpan().IndexOfAny("/?#@") >= 0)
            {
                return null;
            }
            string? host = ws.URLHost(origin);
            return host is null ? null : scheme.ToLowerInvariant() + "://" + host;
        }
}
