// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The API of the registered devices (me, logout, devices, pairing-codes, devices/{id}) and the commands `devices` and
// `revoke`: go/internal/app/devices.go.

namespace Gasho.Hub.App;

using System.Text.Json.Serialization;
using Gasho.Hub.Auth;
using Gasho.Hub.HubDb;
using Gasho.Hub.Migrations;
using Gasho.Hub.Store;
using Microsoft.AspNetCore.Http;

public static partial class app
{
    /// <summary>How the relay hears of a device revoked or renamed through the API, to close its connections or rename
    /// the working server (DeviceChange of the Rust gasho-hub). serve sets it as it starts the relay.</summary>
    public record struct DeviceEvents
    {
        /// <summary>A device revoked (its id).</summary>
        public Action<string>? Revoked { get; set; }

        /// <summary>A device renamed (its id, its new name).</summary>
        public Action<string, string>? Renamed { get; set; }
    }

    static DeviceEvents deviceEvents;

    /// <summary>Sets who hears of devices revoked or renamed through the API.</summary>
    public static void OnDevices(DeviceEvents e) => deviceEvents = e;

    internal readonly record struct done([property: JsonPropertyName("ok")] bool OK);

    /// <summary>A device as the API shows it (DeviceInfo of the protocol), and whether it is the browser asking.
    /// </summary>
    internal readonly record struct listed(
        [property: JsonPropertyName("id")] string ID,
        [property: JsonPropertyName("kind")] string Kind,
        [property: JsonPropertyName("name")] string Name,
        [property: JsonPropertyName("createdAt")] long CreatedAt,
        [property: JsonPropertyName("lastSeenAt"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] long? LastSeenAt,
        [property: JsonPropertyName("current")] bool Current);

    /// <summary>A pairing code issued for another device.</summary>
    internal readonly record struct issued(
        [property: JsonPropertyName("code")] string Code,
        [property: JsonPropertyName("expiresAt")] long ExpiresAt);

    /// <summary>The registered browser asking, or the answer to give when it is not one (401).</summary>
    static (store.Device? Device, Response? Res) browser(Request r)
    {
        if (auth.ParseDeviceCookie(r.Header("Cookie")) is not { } cookie)
        {
            return (null, Error(StatusCodes.Status401Unauthorized, "this browser is not registered"));
        }
        store.Device? d;
        try
        {
            d = store.VerifyDevice(r.Context, cookie.ID, cookie.Token, store.Browser);
        }
        catch (GoError e)
        {
            return (null, internalError(e));
        }
        if (d is null)
        {
            return (null, Error(StatusCodes.Status401Unauthorized, "this browser is not registered"));
        }
        return (d, null);
    }

    /// <summary>GET /api/me: the browser asking.</summary>
    static Task<Response> me(Request r)
    {
        if (r.Method != HttpMethods.Get)
        {
            return Task.FromResult(notFound(r));
        }
        var (d, res) = browser(r);
        if (res is not null)
        {
            return Task.FromResult(res);
        }
        var b = d!.Value;
        return Task.FromResult(JSON(StatusCodes.Status200OK, new listed(b.ID, b.Kind.Value, b.Name, b.CreatedAt, null, true), types.listed));
    }

    /// <summary>POST /api/logout: the browser asking revokes itself and loses its cookie.</summary>
    static Task<Response> logout(Request r)
    {
        if (r.Method != HttpMethods.Post)
        {
            return Task.FromResult(notFound(r));
        }
        if (checkSameOrigin(r) is { } refused)
        {
            return Task.FromResult(refused);
        }
        var (d, res) = browser(r);
        if (res is not null)
        {
            return Task.FromResult(res);
        }
        try
        {
            revokeDevice(r, d!.Value.ID);
        }
        catch (GoError e)
        {
            return Task.FromResult(internalError(e));
        }
        return Task.FromResult(JSON(StatusCodes.Status200OK, new done(true), types.done).WithHeader("Set-Cookie", auth.ClearCookie()));
    }

    /// <summary>GET /api/devices: the devices not revoked, oldest first.</summary>
    static Task<Response> devices(Request r)
    {
        if (r.Method != HttpMethods.Get)
        {
            return Task.FromResult(notFound(r));
        }
        var (d, res) = browser(r);
        if (res is not null)
        {
            return Task.FromResult(res);
        }
        List<store.Device> list;
        try
        {
            list = store.ListDevices(r.Context);
        }
        catch (GoError e)
        {
            return Task.FromResult(internalError(e));
        }
        var output = list.Select(x => new listed(x.ID, x.Kind.Value, x.Name, x.CreatedAt, x.LastSeenAt, x.ID == d!.Value.ID)).ToList();
        return Task.FromResult(JSON(StatusCodes.Status200OK, output, types.ListListed));
    }

    /// <summary>POST /api/pairing-codes: a registered browser issues a pairing code for another device.</summary>
    static Task<Response> pairingCodes(Request r)
    {
        if (r.Method != HttpMethods.Post)
        {
            return Task.FromResult(notFound(r));
        }
        if (checkSameOrigin(r) is { } refused)
        {
            return Task.FromResult(refused);
        }
        var (d, res) = browser(r);
        if (res is not null)
        {
            return Task.FromResult(res);
        }
        store.PairingCode code;
        try
        {
            code = store.CreatePairingCode(r.Context, "device:" + d!.Value.ID, auth.NowMs());
        }
        catch (GoError e)
        {
            return Task.FromResult(internalError(e));
        }
        return Task.FromResult(JSON(StatusCodes.Status201Created, new issued(code.Code, code.ExpiresAt), types.issued));
    }

    /// <summary>A device id as the TypeScript gasho-hub's route takes it: 36 of 0-9, a-f and "-".</summary>
    static bool isDeviceID(string id)
    {
        if (id.Length != 36)
        {
            return false;
        }
        foreach (char c in id)
        {
            if (!(c is >= '0' and <= '9' or >= 'a' and <= 'f' or '-'))
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>DELETE (revoke) and PATCH (rename) of /api/devices/{id}.</summary>
    static async Task<Response> device(Request r)
    {
        string id = strings.TrimPrefix(r.Path, "/api/devices/");
        if (!isDeviceID(id) || r.Method != HttpMethods.Patch && r.Method != HttpMethods.Delete)
        {
            return notFound(r);
        }
        if (checkSameOrigin(r) is { } refused)
        {
            return refused;
        }
        var (me, res) = browser(r);
        if (res is not null)
        {
            return res;
        }
        if (r.Method == HttpMethods.Delete)
        {
            bool revoked;
            try
            {
                revoked = revokeDevice(r, id);
            }
            catch (GoError e)
            {
                return internalError(e);
            }
            if (!revoked)
            {
                return Error(StatusCodes.Status404NotFound, "no such device");
            }
            var answer = JSON(StatusCodes.Status200OK, new done(true), types.done);
            if (id == me!.Value.ID)
            {
                answer = answer.WithHeader("Set-Cookie", auth.ClearCookie());
            }
            return answer;
        }
        var (body, bad) = await readJSON(r);
        if (bad is not null)
        {
            return bad;
        }
        (var fields, bad) = @object(body!);
        if (bad is not null)
        {
            return bad;
        }
        (string name, bad) = cleanName(fields!.GetValueOrDefault("name"));
        if (bad is not null)
        {
            return bad;
        }
        bool renamed;
        try
        {
            renamed = store.RenameDevice(r.Context, id, name);
        }
        catch (GoError e)
        {
            return internalError(e);
        }
        if (!renamed)
        {
            return Error(StatusCodes.Status404NotFound, "no such device");
        }
        deviceEvents.Renamed?.Invoke(id, name);
        return JSON(StatusCodes.Status200OK, new done(true), types.done);
    }

    /// <summary>Revokes a device, and has the relay close its connections.</summary>
    static bool revokeDevice(Request r, string id)
    {
        if (!store.RevokeDevice(r.Context, id, auth.NowMs()))
        {
            return false;
        }
        deviceEvents.Revoked?.Invoke(id);
        return true;
    }

    /// <summary>`devices`: the devices not revoked.</summary>
    public static void Devices(App a, TextWriter stdout)
    {
        hubdb.Migrate(a.DB, migrations.All);
        foreach (var d in store.ListDevices(a.DB))
        {
            string seen = d.LastSeenAt is { } at ? LocalTime(at) : "never";
            stdout.Write($"{d.ID}  {d.Kind.Value,-7}  {d.Name}  (last seen: {seen})\n");
        }
    }

    /// <summary>`revoke &lt;id&gt;`: a running Gasho server notices within 30 s and disconnects it.</summary>
    public static void Revoke(App a, string id, TextWriter stdout)
    {
        hubdb.Migrate(a.DB, migrations.All);
        if (store.RevokeDevice(a.DB, id, auth.NowMs()))
        {
            stdout.Write($"revoked {id}\n");
        }
        else
        {
            stdout.Write($"no active device {id}\n");
        }
    }
}

[JsonSerializable(typeof(app.done))]
[JsonSerializable(typeof(app.listed))]
[JsonSerializable(typeof(List<app.listed>), TypeInfoPropertyName = "ListListed")]
[JsonSerializable(typeof(app.issued))]
internal sealed partial class appJson;
