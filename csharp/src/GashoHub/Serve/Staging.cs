// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// GET /staging/idle, in the staging stage of an Epic's PR (go/internal/serve/staging.go).

namespace Gasho.Hub.Serve;

using Gasho.Hub.Files;
using Gasho.Hub.Json;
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

    /// <summary>The relay as an IdleSource: Go's *relay.Hub is one by its method Idle.</summary>
    sealed class hubIdle(relay.Hub hub) : IdleSource
    {
        public Task<relay.Idle> Idle(CancellationToken ct) => hub.Idle(ct);
    }

    /// <summary>Answers GET /staging/idle in the staging stage of an Epic's PR (on: GASHO_STAGING=1;
    /// 4rtofl/Gasho.Epic#614, docs/staging.md) with when a person last did something on a screen and how many sessions
    /// are at work: {"lastUserInputAt": RFC 3339 or null, "busySessions": n}. The stage's front desk puts the slot to
    /// sleep by it. Off, /staging/idle is not there (404; the screen's files would answer it with the page that links to
    /// gasho-web), and next answers every other request as before.</summary>
    public static RequestDelegate Staging(bool on, IdleSource idle, RequestDelegate next) => async context =>
    {
        var r = context.Request;
        if (r.Path.Value != "/staging/idle" || r.Headers.ContainsKey("Upgrade"))
        {
            await next(context);
            return;
        }
        var w = context.Response;
        if (!on)
        {
            await files.Text(context, StatusCodes.Status404NotFound, "not found");
            return;
        }
        if (r.Method != HttpMethods.Get && r.Method != HttpMethods.Head)
        {
            w.Headers.Allow = "GET, HEAD";
            await http.Error(context, "method not allowed", StatusCodes.Status405MethodNotAllowed);
            return;
        }
        relay.Idle got;
        try
        {
            got = await idle.Idle(context.RequestAborted);
        }
        catch (Exception e) when (e is TimeoutException or OperationCanceledException)
        {
            // Go's context.DeadlineExceeded and context.Canceled, as err.Error() says them.
            await http.Error(context, e is TimeoutException ? "context deadline exceeded" : "context canceled", StatusCodes.Status503ServiceUnavailable);
            return;
        }
        object? last = null;
        if (got.LastUserInputAt > 0)
        {
            // time.RFC3339Nano: the fraction of a second without its trailing zeros, none when it is 0.
            last = DateTimeOffset.FromUnixTimeMilliseconds(got.LastUserInputAt).UtcDateTime.ToString("yyyy-MM-dd'T'HH:mm:ss.FFFFFFF'Z'", System.Globalization.CultureInfo.InvariantCulture);
        }
        w.Headers.ContentType = "application/json";
        w.Headers.CacheControl = "no-store";
        // Go's json.Encoder: a line end after the value.
        byte[] body = [.. json.Marshal(new Dictionary<string, object?> { ["lastUserInputAt"] = last, ["busySessions"] = (long)got.BusySessions }), (byte)'\n'];
        await w.Body.WriteAsync(body);
    };
}
