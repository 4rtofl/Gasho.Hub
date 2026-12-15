// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package origins says which pages (by their Origin) may use gasho-hub from a browser: its own, the screen served by
// gasho-web on another port of the same host name (GASHO_WEB_PORT), and the origins added in hub.env
// (GASHO_HUB_ALLOW_ORIGINS), as go/internal/origins does. The API, the relay's /ws/client, and the plugins' files and
// the media ask it alike.
//
// What config reads (Parse, ParsePort) is here already (4rtofl/Gasho.Hub#205); the checks are 4rtofl/Gasho.Hub#209's.

namespace Gasho.Hub.Origins;

using Gasho.Hub.Ws;
using Microsoft.AspNetCore.Http;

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
        public readonly Answer Check(string origin, string host) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

        /// <summary>Whether origin may use gasho-hub from a page: its own, or one allowed.</summary>
        public readonly bool Permits(string origin, string host) => Check(origin, host) != Answer.Refused;

        /// <summary>Whether a request is to be refused (403): it carries a cookie (a browser's credentials) from a page of
        /// another origin that is not allowed.</summary>
        public readonly bool Refuses(HttpRequest r) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

        /// <summary>Gives the plugins' files and the media the CORS headers for an allowed origin, with credentials; a
        /// request with a cookie from an origin not allowed is refused (Refuses).</summary>
        public readonly RequestDelegate Files(RequestDelegate next) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");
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
