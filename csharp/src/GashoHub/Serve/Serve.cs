// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The rest of go/internal/serve/serve.go beside Start.cs (Start, Bind, Handler and ErrPortInUse are there): the media
// and the plugins' files shared with the origins allowed (Shared), and the timers of gasho-hub (Timers).

namespace Gasho.Hub.Serve;

using Gasho.Hub.Origins;
using Gasho.Hub.Timers;
using Microsoft.AspNetCore.Http;

public static partial class serve
{
    /// <summary>Gives the media (/media/) and the plugins' files (/plugins/) to the pages of the origins allowed too
    /// (gasho-web's, on another port), with the CORS headers (origins.Policy.Files); the screen's own files are left as
    /// they are.</summary>
    public static RequestDelegate Shared(RequestDelegate screen, origins.Policy allowed) => throw new NotImplementedException("4rtofl/Gasho.Hub#216");

    /// <summary>The timers of gasho-hub (src/timers.rs): old events, notifications and pairing codes forgotten every
    /// hour. The plugin catalog read every 6 hours and the latest versions looked up every 30 minutes are Start's, with
    /// what they read. The relay's own (its heartbeat, revocations made from the command line, the time-outs of
    /// requests) are its own.</summary>
    public static List<timers.Timer> Timers() => throw new NotImplementedException("4rtofl/Gasho.Hub#216");
}
