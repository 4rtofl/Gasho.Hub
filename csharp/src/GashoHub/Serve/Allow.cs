// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Who may connect at all, checked first for every request (go/internal/serve/allow.go).

namespace Gasho.Hub.Serve;

using System.Collections.Concurrent;
using System.Net;
using Gasho.Hub.Files;
using Gasho.Hub.HubLog;
using Gasho.Hub.HubSelf;
using Gasho.Hub.Json;
using Gasho.Hub.NetAllow;
using Gasho.Hub.Version;
using Microsoft.AspNetCore.Http;

public static partial class serve
{
    /// <summary>Checks who may connect first, for every request (route of src/serve.rs): an address not in
    /// GASHO_ALLOW_NETS is answered 403 "forbidden" before any part of gasho-hub sees the request. This Gasho server
    /// asking itself through the URL gasho-web tells of (hubself.Asks) is answered before: the relay it comes through
    /// may be an address not allowed, and only this Gasho server has the mark (Gasho.Hub#36).</summary>
    public static RequestDelegate Allow(netallow.AllowList list, RequestDelegate next)
    {
        var logged = new ConcurrentDictionary<string, bool>();
        return context =>
        {
            if (hubself.Asks(context.Request))
            {
                return itself(context);
            }
            var peer = context.Connection.RemoteIpAddress;
            if (peer is null || !list.Allows(peer))
            {
                refused(logged, peer);
                return files.Text(context, StatusCodes.Status403Forbidden, "forbidden");
            }
            return next(context);
        };
    }

    /// <summary>Logs each address refused once.</summary>
    static void refused(ConcurrentDictionary<string, bool> logged, IPAddress? peer)
    {
        string address = peer is null ? "unknown" : netallow.Normalize(peer).ToString();
        if (logged.TryAdd(address, true))
        {
            hublog.Log($"refused a connection from {address} (not in GASHO_ALLOW_NETS)");
        }
    }

    /// <summary>Answers /api/health as the API does, with "self": true.</summary>
    static async Task itself(HttpContext context)
    {
        var w = context.Response;
        w.Headers.ContentType = "application/json; charset=utf-8";
        w.Headers.CacheControl = "no-store";
        // Go's json.Encoder of a struct: its fields in their order, and a line end.
        byte[] body = utf8.Encode($"{{\"ok\":true,\"version\":{utf8.Decode(json.Marshal(version.Version))},\"protocol\":{version.Protocol},\"self\":true}}\n");
        await w.Body.WriteAsync(body);
    }
}
