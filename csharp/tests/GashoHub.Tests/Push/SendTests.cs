// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/push/send_test.go.

namespace Gasho.Hub.Tests.Push;

using System.Buffers.Binary;
using System.Security.Cryptography;
using System.Text;
using Gasho.Hub.Db;
using Gasho.Hub.Json;
using Gasho.Hub.Push;

public sealed class SendTests : IDisposable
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

    // The example of RFC 8291 (section 5): the same keys and salt give the same message.
    [Fact]
    public void TestTheExampleOfRFC8291()
    {
        using var ephemeral = push.newPrivateKey(push.fromB64url("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw")!);
        byte[] salt = push.fromB64url("DGv6ra1nlYgDCS1FRnbzlw")!;
        byte[] body = push.EncryptPayload(Encoding.UTF8.GetBytes("When I grow up, I want to be a watermelon"),
            "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
            "BTBZMqHH6r4Tts7J_aSIgg", salt, ephemeral);
        const string want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN";
        Assert.Equal(want, push.b64.Encode(body));
    }

    /// <summary>Decrypts an aes128gcm message as the browser does (RFC 8291), with its key and secret.</summary>
    static byte[] decrypt(byte[] body, ECDiffieHellman ua, byte[] authSecret)
    {
        byte[] salt = body[..16];
        Assert.Equal(4096u, BinaryPrimitives.ReadUInt32BigEndian(body.AsSpan(16, 4)));
        int idlen = body[20];
        byte[] asPublic = body[21..(21 + idlen)];
        byte[] data = body[(21 + idlen)..];
        using var a = push.newPublicKey(asPublic);
        byte[] shared = ua.DeriveRawSecretAgreement(a.PublicKey);
        byte[] info = [.. "WebPush: info\0"u8, .. push.publicBytes(ua), .. asPublic];
        byte[] ikm = HKDF.DeriveKey(HashAlgorithmName.SHA256, shared, 32, authSecret, info);
        byte[] cek = HKDF.DeriveKey(HashAlgorithmName.SHA256, ikm, 16, salt, "Content-Encoding: aes128gcm\0"u8.ToArray());
        byte[] nonce = HKDF.DeriveKey(HashAlgorithmName.SHA256, ikm, 12, salt, "Content-Encoding: nonce\0"u8.ToArray());
        using var gcm = new AesGcm(cek, 16);
        var plain = new byte[data.Length - 16];
        gcm.Decrypt(nonce, data.AsSpan(0, data.Length - 16), data.AsSpan(data.Length - 16), plain);
        Assert.True(plain[^1] == 2, "the last record's delimiter");
        return plain[..^1];
    }

    // apps/hub/test/push.test.ts:82 (4rtofl/Gasho.Legacy 3cbef57).
    [Fact]
    public void TestTheEncryptionIsWhatABrowserDecrypts()
    {
        using var ua = push.generateKey();
        byte[] authSecret = RandomNumberGenerator.GetBytes(16);
        string p256dh = push.b64.Encode(push.publicBytes(ua)), authKey = push.b64.Encode(authSecret);
        byte[] text = json.Marshal(new Dictionary<string, object?> { ["title"] = "こんにちは" });
        byte[] body = push.EncryptFor(text, p256dh, authKey);
        Assert.Equal(text, decrypt(body, ua, authSecret));
        // A new salt and key each time.
        byte[] again = push.EncryptFor(text, p256dh, authKey);
        Assert.False(again.AsSpan(0, 86).SequenceEqual(body.AsSpan(0, 86)), "the same salt and key");
    }

    /// <summary>Checks a VAPID header and gives its JWT's parts, decoded.</summary>
    static (Dictionary<string, object?> Header, Dictionary<string, object?> Claims) verifyVAPID(string h, string publicKey)
    {
        Assert.StartsWith("vapid t=", h, StringComparison.Ordinal);
        var (tok, k, ok) = strings.Cut(h["vapid t=".Length..], ", k=");
        Assert.True(ok && k == publicKey, h);
        var parts = tok.Split('.');
        Assert.Equal(3, parts.Length);
        var header = (Dictionary<string, object?>)json.Unmarshal(push.fromB64url(parts[0])!)!;
        var claims = (Dictionary<string, object?>)json.Unmarshal(push.fromB64url(parts[1])!)!;
        byte[] raw = push.fromB64url(k)!;
        Assert.Equal(65, raw.Length);
        byte[] sig = push.fromB64url(parts[2])!;
        Assert.Equal(64, sig.Length);
        using var key = ECDsa.Create(new ECParameters
        {
            Curve = ECCurve.NamedCurves.nistP256,
            Q = new ECPoint { X = raw[1..33], Y = raw[33..65] },
        });
        Assert.True(key.VerifyData(Encoding.ASCII.GetBytes(parts[0] + "." + parts[1]), sig, HashAlgorithmName.SHA256, DSASignatureFormat.IeeeP1363FixedFieldConcatenation), "not signed with the key");
        return (header, claims);
    }

    // apps/hub/test/push.test.ts:91 (4rtofl/Gasho.Legacy 3cbef57), with the clock given.
    [Fact]
    public void TestTheVAPIDHeaderIsAJWTForThePushServicesOriginSignedWithTheKeyBrowsersSubscribeWith()
    {
        using var secret = push.generateKey();
        var keys = push.keysOf(secret);
        // Date.UTC(2026, 10, 16)
        const long now = 1_794_787_200_000;
        string h = push.VAPIDAuthorization("https://web.push.apple.com/QGxx/abc", keys, push.DefaultVAPIDSubject, now);
        var (header, claims) = verifyVAPID(h, keys.PublicKey);
        Assert.Equal(new Dictionary<string, object?> { ["typ"] = "JWT", ["alg"] = "ES256" }, header);
        Assert.Equal(new Dictionary<string, object?> { ["aud"] = "https://web.push.apple.com", ["exp"] = (double)(now / 1000 + 12 * 3600), ["sub"] = "https://github.com/4rtofl/Gasho" }, claims);
    }

    [Theory]
    [InlineData("https://fcm.googleapis.com:443/fcm/send/x", "https://fcm.googleapis.com")]
    [InlineData("https://Push.Example:8443/x", "https://push.example:8443")]
    [InlineData("https://[::1]:8443/x", "https://[::1]:8443")]
    [InlineData("https://[::1]/x", "https://[::1]")]
    public void TestAVAPIDTokenIsSignedForTheOrigin(string endpoint, string aud)
    {
        using var secret = push.generateKey();
        var keys = push.keysOf(secret);
        string h = push.VAPIDAuthorization(endpoint, keys, push.DefaultVAPIDSubject, 1_000_000);
        var (_, claims) = verifyVAPID(h, keys.PublicKey);
        Assert.True(claims["aud"] is string a && a == aud && claims["exp"] is double exp && exp == 1000 + 12 * 3600, $"{endpoint}: {utf8.Decode(json.Marshal(claims))}");
    }

    [Fact]
    public void TestTheLockScreenSaysNoMoreThanWhatHappened()
    {
        var n = new Dictionary<string, object?> { ["kind"] = "permission", ["machine"] = "m 1", ["sessionId"] = "s/1", ["title"] = "x が権限の確認を待っています" };
        string got = utf8.Decode(push.marshal(push.PayloadOf(n, "Bobert", 2)));
        const string want = """{"title":"Bobert","body":"確認を待っています","kind":"permission","tag":"m 1/s/1","url":"/#/s/m%201/s%2F1","badge":2}""";
        Assert.Equal(want, got);
    }

    // apps/hub/test/push.test.ts:354 (4rtofl/Gasho.Legacy 3cbef57).
    [Fact]
    public void TestTheLockScreenShowsAPluginsTitleAndGashosFixedWordsForTheOthers()
    {
        var n = new Dictionary<string, object?> { ["id"] = "1", ["machine"] = "m", ["sessionId"] = "s", ["at"] = 1.0, ["kind"] = "done", ["title"] = "s の応答が終わりました", ["body"] = "会話の中身", ["read"] = false };
        Assert.Equal("応答が終わりました", push.PayloadOf(n, "s", 0).Body);
        n["title"] = "#5 のレビューが終わりました";
        n["plugin"] = "github-review";
        var said = push.PayloadOf(n, "s", 0);
        Assert.True(said.Body == "#5 のレビューが終わりました" && said.Kind == "done", $"{said}");
    }

    [Fact]
    public void TestSubscriptionsAreChecked()
    {
        using var ua = push.generateKey();
        string p256dh = push.b64.Encode(push.publicBytes(ua));
        string authKey = push.b64.Encode(Enumerable.Repeat((byte)1, 16).ToArray());
        static Dictionary<string, object?> sub(string endpoint, Dictionary<string, object?> keys) => new() { ["endpoint"] = endpoint, ["keys"] = keys };
        var good = new Dictionary<string, object?> { ["p256dh"] = p256dh, ["auth"] = authKey };
        Assert.True(push.CheckSubscription(sub("https://push.example/x", good)) is not null, "a good one");
        // The scheme in any case, as new URL() reads it.
        Assert.True(push.CheckSubscription(sub("HTTPS://push.example/x", good)) is not null, "HTTPS");
        // Padded base64url is read as Buffer.from reads it.
        Assert.True(push.CheckSubscription(sub("https://push.example/x", new() { ["p256dh"] = p256dh + "=", ["auth"] = authKey + "==" })) is not null, "padded");
        foreach (var (name, v) in new Dictionary<string, object?>
        {
            ["http"] = sub("http://push.example/x", good),
            ["not a URL"] = sub("not a url", good),
            ["no //"] = sub("https:x", good),
            ["one /"] = sub("https:/x", good),
            ["backslash"] = sub(@"https:\\x", good),
            ["too long"] = sub("https://" + new string('x', 1020), good),
            ["auth"] = sub("https://push.example/x", new() { ["p256dh"] = p256dh, ["auth"] = "AAAA" }),
            ["point"] = sub("https://push.example/x", new() { ["p256dh"] = push.b64.Encode(new byte[65]), ["auth"] = authKey }),
            ["no keys"] = new Dictionary<string, object?> { ["endpoint"] = "https://push.example/x" },
            ["nil"] = null,
            ["a string"] = "https://push.example/x",
        })
        {
            Assert.True(push.CheckSubscription(v) is null, $"{name} taken");
        }
        Assert.Equal((string[])["done", "idle"], push.CheckKinds(new List<object?> { "idle", "done", "x", 1.0 }));
        var none = push.CheckKinds("done");
        Assert.NotNull(none);
        Assert.Empty(none);
    }

    static void device(db.DB ctx, string id, bool revoked) =>
        db.Exec(ctx, "INSERT INTO devices (id, kind, name, token_hash, created_at, last_seen_at, revoked_at) VALUES (?, 'browser', ?, ?, 0, 0, ?)",
            id, id, "h-" + id, revoked ? 1 : null);

    static List<string> endpoints(List<push.Subscription> subs) => [.. subs.Select(s => s.DeviceID + " " + s.Endpoint)];

    // push.test.ts:124 (4rtofl/Gasho.Legacy 3cbef57), what the database keeps.
    [Fact]
    public void TestSubscriptionsAreKeptPerBrowserMovedWithTheirEndpointAndOnlyTheNewestFew()
    {
        var ctx = PushTests.hubDB(t, opened);
        device(ctx, "a", false);
        device(ctx, "b", false);
        device(ctx, "gone", true);
        var p = push.New(ctx, push.DefaultVAPIDSubject);
        using var ua = push.generateKey();
        var keys = new Dictionary<string, object?> { ["p256dh"] = push.b64.Encode(push.publicBytes(ua)), ["auth"] = push.b64.Encode(new byte[16]) };
        bool subscribe(string dev, string endpoint, params object?[] kinds) =>
            p.Subscribe(ctx, dev, new Dictionary<string, object?> { ["endpoint"] = endpoint, ["keys"] = keys }, kinds.ToList());
        Assert.True(subscribe("a", "https://p.example/1", "done", "bogus", "permission") && !subscribe("a", "http://p.example/1", "done"), "checked");
        var subs = push.SubscriptionsOf(ctx, "a");
        Assert.True(subs.Count == 1 && subs[0].Kinds.SequenceEqual(["done", "permission"]), string.Join(",", endpoints(subs)));
        // Another browser cannot drop it; the browser itself can; what is not a string drops nothing.
        p.Unsubscribe(ctx, "b", "https://p.example/1");
        p.Unsubscribe(ctx, "a", 42.0);
        Assert.Single(push.SubscriptionsOf(ctx, "a"));
        // The same endpoint subscribed by another browser moves to it.
        subscribe("b", "https://p.example/1", "done");
        Assert.Equal((string[])["b https://p.example/1"], endpoints(push.Subscriptions(ctx)));
        p.Unsubscribe(ctx, "b", "https://p.example/1");
        // Only the newest few per browser: created_at, then endpoint, orders them.
        for (int i = 0; i < 7; i++)
        {
            subscribe("a", "https://p.example/n" + (char)('0' + i), "done");
        }
        subs = push.SubscriptionsOf(ctx, "a");
        Assert.True(subs.Count == push.maxPerDevice, string.Join(",", endpoints(subs)));
        // A revoked browser's subscription, left by an older Gasho server, is not sent to.
        db.Exec(ctx, """INSERT INTO push_subscriptions (endpoint, device_id, p256dh, auth, kinds, created_at) VALUES ('https://p.example/old', 'gone', 'p', 'a', '["done"]', 0)""");
        var all = push.Subscriptions(ctx);
        Assert.DoesNotContain(all, s => s.DeviceID == "gone");
        Assert.True(all.Count == push.maxPerDevice, string.Join(",", endpoints(all)));
    }
}
