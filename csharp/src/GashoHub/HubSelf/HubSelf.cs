// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package hubself is how a Gasho server tells itself from another through the URL it is reached at (Gasho.Hub#36): a
// relay (Tailscale Serve and the like) between gasho-web's GASHO_HUB_URL and this Gasho server's port gives no port to
// compare. Each start has a random mark, kept in memory only; a request to /api/health carrying it in Header is
// answered "self": true by the Gasho server that has it. The mark itself is never answered: one who does not have it
// learns, from an answer, only that a guess of it was wrong.
//
// go/internal/hubself/hubself.go.

namespace Gasho.Hub.HubSelf;

using System.Security.Cryptography;
using Microsoft.AspNetCore.Http;

public static partial class hubself
{
    /// <summary>Carries the mark of this start in a request to /api/health.</summary>
    public const string Header = "X-Gasho-Hub-Self";

    /// <summary>Where a Gasho server is asked whether it is the one with the mark.</summary>
    public const string HealthPath = "/api/health";

    static readonly string mark = Convert.ToHexStringLower(RandomNumberGenerator.GetBytes(32));

    /// <summary>This start's mark, for a request of this Gasho server to the URL it is reached at.</summary>
    public static string Mark() => mark;

    /// <summary>Whether r asks this Gasho server, with its mark, whether it is itself: GET HealthPath with Header equal
    /// to the mark (compared in constant time).</summary>
    public static bool Asks(HttpRequest r)
    {
        if (r.Method != "GET" || r.Path.Value != HealthPath)
        {
            return false;
        }
        // r.Header.Get: the first value.
        var values = r.Headers[Header];
        string got = values.Count > 0 ? values[0] ?? "" : "";
        return got != "" && CryptographicOperations.FixedTimeEquals(utf8.Encode(got), utf8.Encode(mark));
    }
}
