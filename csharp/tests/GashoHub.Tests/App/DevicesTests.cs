// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/app/devices_test.go.

namespace Gasho.Hub.Tests.App;

using System.Net;
using Gasho.Hub.App;
using Gasho.Hub.Auth;
using Gasho.Hub.Json;
using Gasho.Hub.Store;

[Collection(AppCollection.Name)]
public sealed class DevicesTests : IDisposable
{
    readonly T t = new();
    readonly List<Action> cleanup = [];

    public void Dispose()
    {
        foreach (var undo in Enumerable.Reverse(cleanup))
        {
            undo();
        }
        t.Dispose();
    }

    // A registered browser lists the devices, renames one and revokes one; the relay hears of both; revoking itself
    // takes its cookie away. Without its cookie, it is told it is not registered.
    [Fact]
    public async Task TestTheDevicesAPI()
    {
        var (h, ctx) = PairTests.pairApp(t, cleanup);
        var revoked = new List<string>();
        var renamed = new List<string>();
        app.OnDevices(new app.DeviceEvents
        {
            Revoked = revoked.Add,
            Renamed = (id, name) => renamed.Add(id + " " + name),
        });
        cleanup.Add(() => app.OnDevices(default));
        var (me, token) = store.CreateDevice(ctx, store.Browser, "iPhone", 1);
        var (machine, _) = store.CreateDevice(ctx, store.Machine, "ubuntu", 2);
        string cookie = auth.DeviceCookie + "=" + me.ID + "." + token;
        Task<httptest.Recorded> call(string method, string path, string body, bool withCookie)
        {
            var c = httptest.NewRequest(method, "http://127.0.0.1:7740" + path, body);
            c.Connection.RemoteIpAddress = IPAddress.Parse("127.0.0.1");
            c.Connection.RemotePort = 5000;
            c.Request.Headers.ContentType = "application/json";
            if (withCookie)
            {
                c.Request.Headers.Cookie = cookie;
            }
            return httptest.Serve(h.ServeHTTP, c);
        }

        var w = await call("GET", "/api/devices", "", false);
        Assert.True(w.Code == 401 && w.Text.Contains("this browser is not registered", StringComparison.Ordinal), $"without the cookie: {w}");
        w = await call("GET", "/api/devices", "", true);
        var list = json.Unmarshal(w.Body) as List<object?>;
        Assert.True(w.Code == 200 && list is { Count: 2 } && list[0] is Dictionary<string, object?> first && first["current"] is true &&
            list[1] is Dictionary<string, object?> second && second["current"] is false && second["kind"] is "machine", $"list: {w}");
        w = await call("GET", "/api/me", "", true);
        Assert.True(w.Code == 200 && w.Text.Contains("\"current\":true", StringComparison.Ordinal), $"me: {w}");
        w = await call("PATCH", "/api/devices/" + machine.ID, """{"name":"  build   box "}""", true);
        Assert.True(w.Code == 200 && renamed.Count == 1 && renamed[0] == machine.ID + " build box", $"rename: {w} {string.Join(",", renamed)}");
        w = await call("DELETE", "/api/devices/" + machine.ID, "", true);
        Assert.True(w.Code == 200 && w.Header.SetCookie.ToString() == "" && revoked.Count == 1, $"revoke: {w} {string.Join(",", revoked)}");
        w = await call("DELETE", "/api/devices/" + machine.ID, "", true);
        Assert.True(w.Code == 404 && w.Text.Contains("no such device", StringComparison.Ordinal), $"revoke again: {w}");
        w = await call("GET", "/api/devices/" + machine.ID, "", true);
        Assert.True(w.Code == 404, $"GET of a device: {w}");
        w = await call("DELETE", "/api/devices/" + me.ID, "", true);
        Assert.True(w.Code == 200 && w.Header.SetCookie.ToString() == auth.ClearCookie(), $"revoke itself: {w}");
        w = await call("GET", "/api/me", "", true);
        Assert.True(w.Code == 401, $"after revoking itself: {w}");
    }
}
