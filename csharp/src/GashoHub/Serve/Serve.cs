// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The rest of go/internal/serve/serve.go beside Start.cs (Start, Bind, Handler and ErrPortInUse are there): the media
// and the plugins' files shared with the origins allowed (Shared), the files of the screen, and the timers of gasho-hub
// (Timers).

namespace Gasho.Hub.Serve;

using Gasho.Hub.Auth;
using Gasho.Hub.Db;
using Gasho.Hub.Files;
using Gasho.Hub.Media;
using Gasho.Hub.Origins;
using Gasho.Hub.Relay;
using Gasho.Hub.Store;
using Gasho.Hub.Timers;
using Microsoft.AspNetCore.Http;

public static partial class serve
{
    /// <summary>Serves any path but /api/ and the WebSocket relay: the media of sessions (/media/, read through the
    /// relay), and the rest (next).</summary>
    static RequestDelegate screen(db.DB appCtx, relay.Hub hub, files.Files next, origins.Policy allowed) =>
        Shared(new media.Media { Ctx = appCtx, Read = hub.Media, Next = next.ServeHTTP }.ServeHTTP, allowed);

    /// <summary>Gives the media (/media/) and the plugins' files (/plugins/) to the pages of the origins allowed too
    /// (gasho-web's, on another port), with the CORS headers (origins.Policy.Files); the screen's own files are left as
    /// they are.</summary>
    public static RequestDelegate Shared(RequestDelegate screen, origins.Policy allowed)
    {
        var shared = allowed.Files(screen);
        return context =>
        {
            string p = http.EscapedPath(context.Request);
            if (p.StartsWith("/media/", StringComparison.Ordinal) || p.StartsWith("/plugins/", StringComparison.Ordinal))
            {
                return shared(context);
            }
            return screen(context);
        };
    }

    /// <summary>The timers of gasho-hub (src/timers.rs): old events, notifications and pairing codes forgotten every
    /// hour. The plugin catalog read every 6 hours and the latest versions looked up every 30 minutes are Start's, with
    /// what they read. The relay's own (its heartbeat, revocations made from the command line, the time-outs of
    /// requests) are its own.</summary>
    public static List<timers.Timer> Timers() =>
    [
        new timers.Timer
        {
            Name = "prune",
            Every = TimeSpan.FromHours(1),
            Run = (ctx, _) =>
            {
                store.Prune(ctx, auth.NowMs());
                return Task.CompletedTask;
            },
        },
    ];

    /// <summary>Says whether a request comes from a registered browser (its cookie gasho_device), as hub.db (ctx) knows
    /// it.</summary>
    internal static bool registeredBrowser(db.DB ctx, HttpRequest r)
    {
        if (auth.ParseDeviceCookie(r.Headers.Cookie.ToString()) is not var (id, token))
        {
            return false;
        }
        return store.VerifyDevice(ctx, id, token, store.Browser) is not null;
    }
}
