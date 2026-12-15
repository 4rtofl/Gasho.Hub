// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// GET /staging/idle, in the staging stage of an Epic's PR (go/internal/serve/staging.go).

namespace Gasho.Hub.Serve;

using Gasho.Hub.Relay;
using Microsoft.AspNetCore.Http;

public static partial class serve
{
    /// <summary>What GET /staging/idle tells: the relay's Idle (relay.Hub.Idle).</summary>
    public interface IdleSource
    {
        /// <summary>When a person last did something and how many sessions are at work.</summary>
        Task<relay.Idle> Idle(CancellationToken ct);
    }

    /// <summary>Answers GET /staging/idle in the staging stage of an Epic's PR (on: GASHO_STAGING=1;
    /// 4rtofl/Gasho.Epic#614, docs/staging.md) with when a person last did something on a screen and how many sessions
    /// are at work: {"lastUserInputAt": RFC 3339 or null, "busySessions": n}. The stage's front desk puts the slot to
    /// sleep by it. Off, /staging/idle is not there (404; the screen's files would answer it with the page that links to
    /// gasho-web), and next answers every other request as before.</summary>
    public static RequestDelegate Staging(bool on, IdleSource idle, RequestDelegate next) => throw new NotImplementedException("4rtofl/Gasho.Hub#216");
}
