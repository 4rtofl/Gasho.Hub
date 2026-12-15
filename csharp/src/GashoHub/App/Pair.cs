// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The pairing of devices: POST /api/pair, what the API's changes check, and `pair`: go/internal/app/pair.go.

namespace Gasho.Hub.App;

using System.Globalization;
using System.Text.Json.Serialization;
using Gasho.Hub.Auth;
using Gasho.Hub.HubDb;
using Gasho.Hub.Json;
using Gasho.Hub.Migrations;
using Gasho.Hub.Store;
using Gasho.Hub.Ws;
using Microsoft.AspNetCore.Http;

public static partial class app
{
    const int maxName = 60;
    const int maxBody = 64 * 1024;

    /// <summary>Slows down guessing pairing codes: 10 wrong ones in 10 minutes from one address.</summary>
    internal static auth.RateLimiter pairLimiter = auth.NewRateLimiter(10, 10 * 60_000);

    /// <summary>What a working server is answered as it registers: its token too.</summary>
    internal readonly record struct pairedMachine(
        [property: JsonPropertyName("deviceId")] string DeviceID,
        [property: JsonPropertyName("name")] string Name,
        [property: JsonPropertyName("token")] string Token);

    /// <summary>What a browser is answered as it registers: its token is its cookie.</summary>
    internal readonly record struct pairedBrowser(
        [property: JsonPropertyName("deviceId")] string DeviceID,
        [property: JsonPropertyName("name")] string Name);

    /// <summary>POST /api/pair (server.ts of the TypeScript gasho-hub, web.rs of the Rust one): a browser or a working
    /// server registers with a pairing code. A working server and a Senju get their token in the answer; a browser gets
    /// it as its cookie.
    ///
    /// The cookie is Secure when the request came over HTTPS, as Laravel Go's kernel reads it of a proxy
    /// (X-Forwarded-Proto; every proxy is trusted: proxies). The limit on wrong codes is by the socket's address,
    /// whatever X-Forwarded-For says.</summary>
    static async Task<Response> pair(Request r)
    {
        if (r.Method != HttpMethods.Post)
        {
            return notFound(r);
        }
        if (checkSameOrigin(r) is { } refused)
        {
            return refused;
        }
        string ip = peer(r);
        if (pairLimiter.Blocked(ip, auth.NowMs()))
        {
            return Error(StatusCodes.Status429TooManyRequests, "too many attempts; wait a few minutes");
        }
        var (body, res) = await readJSON(r);
        if (res is not null)
        {
            return res;
        }
        (var props, res) = @object(body!);
        if (res is not null)
        {
            return res;
        }
        var fields = props!;
        if (store.ParseKind(jsonString(fields.GetValueOrDefault("kind")) ?? "") is not { } kind)
        {
            return Error(StatusCodes.Status400BadRequest, "kind must be browser, machine or senju");
        }
        (string name, res) = cleanName(fields.GetValueOrDefault("name"));
        if (res is not null)
        {
            return res;
        }
        bool consumed = false;
        if (jsonString(fields.GetValueOrDefault("code")) is { } code)
        {
            try
            {
                consumed = store.ConsumePairingCode(r.Context, code, auth.NowMs());
            }
            catch (GoError e)
            {
                return internalError(e);
            }
        }
        if (!consumed)
        {
            pairLimiter.Fail(ip, auth.NowMs());
            return Error(StatusCodes.Status400BadRequest, "the code is wrong, used or expired");
        }
        store.Device device;
        string token;
        try
        {
            (device, token) = store.CreateDevice(r.Context, kind, name, auth.NowMs());
        }
        catch (GoError e)
        {
            return internalError(e);
        }
        // A Senju connects with its token as a working server does.
        if (kind == store.Machine || kind == store.Senju)
        {
            return JSON(StatusCodes.Status201Created, new pairedMachine(device.ID, device.Name, token), types.pairedMachine);
        }
        return JSON(StatusCodes.Status201Created, new pairedBrowser(device.ID, device.Name), types.pairedBrowser)
            .WithHeader("Set-Cookie", auth.Cookie(device.ID, token, r.IsSecure()));
    }

    static Response internalError(Exception e)
    {
        logError($"api error {fmt.V(e)}");
        return Error(StatusCodes.Status500InternalServerError, "internal error");
    }

    /// <summary>Blocks requests from other sites: a change must be JSON (which forms cannot send), from the same origin
    /// or one allowed (gasho-web's: AllowOrigins). Null when it may go on.</summary>
    static Response? checkSameOrigin(Request r)
    {
        string origin = r.Header("Origin");
        if (origin != "")
        {
            if (ws.URLHost(origin) is null)
            {
                return Error(StatusCodes.Status403Forbidden, "bad origin");
            }
            if (!allowed.Permits(origin, r.Host))
            {
                return Error(StatusCodes.Status403Forbidden, "cross-origin request");
            }
        }
        if (r.Method != HttpMethods.Get && !r.Header("Content-Type").StartsWith("application/json", StringComparison.Ordinal))
        {
            return Error(StatusCodes.Status415UnsupportedMediaType, "send application/json");
        }
        return null;
    }

    /// <summary>The address the request came from: the socket's, not X-Forwarded-For's, which anyone may write when
    /// every proxy is trusted.</summary>
    static string peer(Request r)
    {
        var ip = r.Http.Connection.RemoteIpAddress;
        if (ip is null)
        {
            return "unknown";
        }
        if (ip.IsIPv4MappedToIPv6)
        {
            ip = ip.MapToIPv4();
        }
        return ip.ToString();
    }

    /// <summary>Reads the body as JSON: {} when empty. Null and the answer to give when it is not.</summary>
    static async Task<(byte[]? Body, Response? Res)> readJSON(Request r)
    {
        byte[] data;
        try
        {
            data = await readAtMost(r.Http.Request.Body, maxBody + 1, r.Http.RequestAborted);
        }
        catch (Exception e) when (e is IOException or BadHttpRequestException or OperationCanceledException)
        {
            return (null, Error(StatusCodes.Status413PayloadTooLarge, "request too large"));
        }
        if (data.Length > maxBody)
        {
            return (null, Error(StatusCodes.Status413PayloadTooLarge, "request too large"));
        }
        if (data.Length == 0)
        {
            return ("{}"u8.ToArray(), null);
        }
        if (!json.Valid(data))
        {
            return (null, Error(StatusCodes.Status400BadRequest, "invalid JSON"));
        }
        return (data, null);
    }

    /// <summary>io.ReadAll(io.LimitReader(body, n)).</summary>
    static async Task<byte[]> readAtMost(Stream body, int n, CancellationToken ct)
    {
        var buffer = new MemoryStream();
        var chunk = new byte[16 * 1024];
        while (buffer.Length < n)
        {
            int read = await body.ReadAsync(chunk.AsMemory(0, (int)Math.Min(chunk.Length, n - buffer.Length)), ct);
            if (read == 0)
            {
                break;
            }
            buffer.Write(chunk, 0, read);
        }
        return buffer.ToArray();
    }

    /// <summary>The properties of a body as JavaScript reads them: null has none to read (a TypeError, answered with
    /// 500); anything else but an object has none.</summary>
    static (Dictionary<string, object?>? Fields, Response? Res) @object(byte[] body)
    {
        var v = json.Unmarshal(body);
        if (v is null)
        {
            return (null, Error(StatusCodes.Status500InternalServerError, "internal error"));
        }
        return (v as Dictionary<string, object?> ?? new Dictionary<string, object?>(StringComparer.Ordinal), null);
    }

    /// <summary>A property that is a string; null when it is anything else.</summary>
    static string? jsonString(object? v) => v as string;

    /// <summary>A device's name: trimmed, its runs of white space made one space, 1 to 60 characters (as JavaScript
    /// counts them).</summary>
    static (string Name, Response? Res) cleanName(object? v)
    {
        string s = jsonString(v) ?? "";
        string name = string.Join(' ', s.Split((char[]?)null, StringSplitOptions.RemoveEmptyEntries));
        if (name.Length == 0 || name.Length > maxName)
        {
            return ("", Error(StatusCodes.Status400BadRequest, $"name must be 1-{maxName} characters"));
        }
        return (name, null);
    }

    /// <summary>`pair`: it issues a registration code (valid for 10 minutes, single use).</summary>
    public static void Pair(App a, TextWriter stdout)
    {
        hubdb.Migrate(a.DB, migrations.All);
        var p = store.CreatePairingCode(a.DB, "cli", auth.NowMs());
        stdout.Write($"""
            registration code: {p.Code}
            valid until {LocalTime(p.ExpiresAt)} (single use)
            - browser: open the screen (gasho-web, http://<this server>:7740) and enter the code
            - working server: curl -fsSL https://gasho.4rtofl.org/daemon/install.sh | sh -s -- --server http://<this server>:7742 --code <code>

            """.ReplaceLineEndings("\n"));
    }

    /// <summary>A time as Date.prototype.toLocaleString() writes it in en-US: "12/3/2026, 3:04:05 PM".</summary>
    public static string LocalTime(long ms) =>
        DateTimeOffset.FromUnixTimeMilliseconds(ms).ToLocalTime().ToString("M/d/yyyy, h:mm:ss tt", CultureInfo.InvariantCulture);
}

[JsonSerializable(typeof(app.pairedMachine))]
[JsonSerializable(typeof(app.pairedBrowser))]
internal sealed partial class appJson;
