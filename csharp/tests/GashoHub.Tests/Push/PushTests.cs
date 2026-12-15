// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/push/push_test.go.

namespace Gasho.Hub.Tests.Push;

using Gasho.Hub.App;
using Gasho.Hub.Db;
using Gasho.Hub.Json;
using Gasho.Hub.Push;

public sealed class PushTests : IDisposable
{
    readonly T t = new();
    readonly List<IDisposable> opened = [];

    public void Dispose()
    {
        foreach (var o in opened)
        {
            o.Dispose();
        }
        t.Dispose();
    }

    /// <summary>The database of an application on a new, migrated hub.db.</summary>
    internal static db.DB hubDB(T t, List<IDisposable> opened)
    {
        var a = app.New(Path.Combine(t.TempDir(), "hub.db"));
        opened.Add(a);
        app.Migrate(a);
        return a.DB;
    }

    static Dictionary<string, object?> fields(string jwk) => (Dictionary<string, object?>)json.Unmarshal(jwk)!;

    [Fact]
    public void TestAJWKOfNodeIsRead()
    {
        // As node:crypto exports a P-256 private key: its keys in another order.
        using var secret = push.generateKey();
        var k = fields(push.ToJWK(secret));
        string node = utf8.Decode(json.Marshal(new Dictionary<string, object?> { ["kty"] = "EC", ["x"] = k["x"], ["y"] = k["y"], ["crv"] = "P-256", ["d"] = k["d"] }));
        using var read = push.FromJWK(node);
        Assert.Equal(push.keysOf(secret).PublicKey, push.keysOf(read).PublicKey);
        var p = push.b64.Decode(push.keysOf(secret).PublicKey);
        Assert.True(p is { Length: 65 } && p[0] == 4, $"public key {p?.Length} bytes");
        // x and y of another key.
        using var other = push.generateKey();
        var o = fields(push.ToJWK(other));
        k["x"] = o["x"];
        string wrong = utf8.Decode(json.Marshal(k));
        Assert.Throws<GoError>(() => push.FromJWK(wrong));
    }

    [Fact]
    public void TestTheVAPIDKeysAreMadeOnceAndKept()
    {
        var ctx = hubDB(t, opened);
        var first = push.New(ctx, push.DefaultVAPIDSubject);
        var again = push.New(ctx, push.DefaultVAPIDSubject);
        Assert.True(first.Keys().PublicKey == again.Keys().PublicKey && first.Keys().PublicKey != "", "made again");
        string? saved = push.getMeta(ctx, "vapid");
        Assert.NotNull(saved);
        var k = fields(saved);
        Assert.True(k["kty"] is "EC" && k["crv"] is "P-256" && k["d"] is string { Length: > 0 }, saved);
        // A key that cannot be read is made again.
        push.setMeta(ctx, "vapid", "nope");
        var remade = push.New(ctx, push.DefaultVAPIDSubject);
        Assert.NotEqual(first.Keys().PublicKey, remade.Keys().PublicKey);
        Assert.NotEqual("nope", push.getMeta(ctx, "vapid"));
    }

    [Fact]
    public void TestABrowserIsToldThePublicKeyAndItsSubscriptions()
    {
        var ctx = hubDB(t, opened);
        var p = push.New(ctx, push.DefaultVAPIDSubject);
        var info = p.Info(ctx, "d1");
        Assert.Equal($$"""{"publicKey":"{{p.Keys().PublicKey}}","subscriptions":[]}""", info.ToString());
        foreach (var row in new object[][]
        {
            ["https://push.example/b", "d1", """["done","idle"]""", 2],
            ["https://push.example/a", "d1", "nope", 1],
            ["https://push.example/c", "d2", """["error"]""", 0],
        })
        {
            db.Exec(ctx, "INSERT INTO push_subscriptions (endpoint, device_id, p256dh, auth, kinds, created_at) VALUES (?, ?, 'p', 'a', ?, ?)", row);
        }
        info = p.Info(ctx, "d1");
        string want = $$"""{"publicKey":"{{p.Keys().PublicKey}}","subscriptions":[{"endpoint":"https://push.example/a","kinds":[]},{"endpoint":"https://push.example/b","kinds":["done","idle"]}]}""";
        Assert.Equal(want, info.ToString());
    }
}
