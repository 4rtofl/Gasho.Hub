// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package push is Web Push to the browsers that asked for it: push.ts of the TypeScript gasho-hub (4rtofl/Gasho.Legacy
// 3cbef57) and src/push.rs of the Rust one, as go/internal/push. The VAPID keys (RFC 8292) are kept in hub.db's meta as
// the TypeScript gasho-hub keeps them (a JWK of the P-256 private key, under "vapid"), and the browsers' subscriptions
// in push_subscriptions. Each function works on the database ctx.
//
// What a browser is told (snapshot.push, push: Info) is here; subscribing and unsubscribing (push.subscribe,
// push.unsubscribe), the encryption of a message (RFC 8291) and its sending (Notify) are in Send.cs. The keys are
// .NET's (System.Security.Cryptography, which OpenSSL does on Linux).

namespace Gasho.Hub.Push;

using System.Security.Cryptography;
using System.Text.Json;
using System.Text.Json.Serialization;
using Gasho.Hub.Db;
using Gasho.Hub.Json;

public static partial class push
{
    /// <summary>Who sends, as the push services see it (VAPID sub): a URL of the project, no personal contact.</summary>
    public const string DefaultVAPIDSubject = "https://github.com/4rtofl/Gasho";

    /// <summary>The kinds of notification a subscription may ask for.</summary>
    public static readonly List<string> NotificationKinds = ["done", "permission", "idle", "error"];

    /// <summary>The key of the VAPID keys in meta.</summary>
    const string vapidKey = "vapid";

    /// <summary>GASHO_VAPID_SUBJECT, or DefaultVAPIDSubject when it is unset or empty (src/serve.rs).</summary>
    public static string SubjectFromEnv() => os.Getenv("GASHO_VAPID_SUBJECT") is { Length: > 0 } s ? s : DefaultVAPIDSubject;

    /// <summary>The VAPID keys.</summary>
    public record struct Keys
    {
        /// <summary>The P-256 private key.</summary>
        public ECDiffieHellman Secret { get; set; }

        /// <summary>The uncompressed P-256 point (65 bytes), base64url: browsers subscribe with it.</summary>
        public string PublicKey { get; set; }
    }

    internal static Keys keysOf(ECDiffieHellman secret) => new() { Secret = secret, PublicKey = b64.Encode(publicBytes(secret)) };

    // ---- P-256, as Go's crypto/ecdh has it ----

    /// <summary>The order of P-256's group: a private key is a number from 1 to n - 1.</summary>
    static readonly byte[] p256Order = Convert.FromHexString("FFFFFFFF00000000FFFFFFFFFFFFFFFFBCE6FAADA7179E84F3B9CAC2FC632551");

    /// <summary>ecdh.P256().NewPrivateKey: the key of the 32 bytes d (big-endian), its public key made of it.</summary>
    internal static ECDiffieHellman newPrivateKey(byte[] d)
    {
        if (d.Length != 32 || d.All(b => b == 0) || d.AsSpan().SequenceCompareTo(p256Order) >= 0)
        {
            throw new GoError("crypto/ecdh: invalid private key");
        }
        var key = ECDiffieHellman.Create();
        try
        {
            key.ImportParameters(new ECParameters { Curve = ECCurve.NamedCurves.nistP256, D = d });
        }
        catch (CryptographicException e)
        {
            key.Dispose();
            throw new GoError("crypto/ecdh: invalid private key", e);
        }
        return key;
    }

    /// <summary>ecdh.P256().NewPublicKey: the key of an uncompressed point (65 bytes: 4, x, y) of the curve.</summary>
    internal static ECDiffieHellman newPublicKey(byte[] point)
    {
        if (point.Length != 65 || point[0] != 4)
        {
            throw new GoError("crypto/ecdh: invalid public key");
        }
        var key = ECDiffieHellman.Create();
        try
        {
            key.ImportParameters(new ECParameters
            {
                Curve = ECCurve.NamedCurves.nistP256,
                Q = new ECPoint { X = point[1..33], Y = point[33..65] },
            });
        }
        catch (CryptographicException e)
        {
            key.Dispose();
            throw new GoError("crypto/ecdh: invalid public key", e);
        }
        return key;
    }

    /// <summary>ecdh.P256().GenerateKey.</summary>
    internal static ECDiffieHellman generateKey() => ECDiffieHellman.Create(ECCurve.NamedCurves.nistP256);

    /// <summary>PublicKey().Bytes(): the uncompressed point, 0x04 || x || y.</summary>
    internal static byte[] publicBytes(ECDiffieHellman key)
    {
        var q = key.ExportParameters(false).Q;
        return [4, .. q.X!, .. q.Y!];
    }

    /// <summary>Bytes(): the private key's d, 32 bytes.</summary>
    static byte[] privateBytes(ECDiffieHellman key) => key.ExportParameters(true).D!;

    // ---- base64url ----

    /// <summary>base64.RawURLEncoding.</summary>
    internal static class b64
    {
        public static string Encode(ReadOnlySpan<byte> b) => Convert.ToBase64String(b).TrimEnd('=').Replace('+', '-').Replace('/', '_');

        /// <summary>DecodeString: null for what it cannot read (padding, a character not of the alphabet, a last lone
        /// one). Line ends are passed over; the bits left over in the last character are not looked at.</summary>
        public static byte[]? Decode(string s)
        {
            var clean = new System.Text.StringBuilder(s.Length + 3);
            foreach (char c in s)
            {
                if (c is '\r' or '\n')
                {
                    continue;
                }
                if (!(char.IsAsciiLetterOrDigit(c) || c is '-' or '_'))
                {
                    return null;
                }
                clean.Append(c switch { '-' => '+', '_' => '/', _ => c });
            }
            if (clean.Length % 4 == 1)
            {
                return null;
            }
            while (clean.Length % 4 != 0)
            {
                clean.Append('=');
            }
            return Convert.FromBase64String(clean.ToString());
        }
    }

    // ---- the JWK ----

    /// <summary>A P-256 private key as a JWK (RFC 7517), as the Rust gasho-hub writes it and node:crypto exports it.
    /// </summary>
    internal readonly record struct jwk(
        [property: JsonPropertyName("kty")] string Kty,
        [property: JsonPropertyName("crv")] string Crv,
        [property: JsonPropertyName("x")] string X,
        [property: JsonPropertyName("y")] string Y,
        [property: JsonPropertyName("d")] string D);

    /// <summary>Writes a private key as a JWK.</summary>
    public static string ToJWK(ECDiffieHellman secret)
    {
        byte[] pub = publicBytes(secret); // 0x04 || x || y
        var k = new jwk("EC", "P-256", b64.Encode(pub.AsSpan(1, 32)), b64.Encode(pub.AsSpan(33, 32)), b64.Encode(privateBytes(secret)));
        return JsonSerializer.Serialize(k, types.jwk);
    }

    /// <summary>json.Unmarshal of a JWK into its struct: names matched as Go matches them (exactly, or else in any case;
    /// the last one given wins), a property of another type an error, null nothing.</summary>
    static jwk readJWK(string s)
    {
        var v = json.Unmarshal(s);
        if (v is null)
        {
            return new jwk("", "", "", "", "");
        }
        if (v is not Dictionary<string, object?> fields)
        {
            throw new json.Error($"json: cannot unmarshal {kindOf(v)} into Go value of type push.jwk");
        }
        string[] names = ["kty", "crv", "x", "y", "d"];
        var got = new string[names.Length];
        Array.Fill(got, "");
        foreach (var (key, value) in fields)
        {
            int i = Array.FindIndex(names, n => n.Equals(key, StringComparison.OrdinalIgnoreCase));
            if (i < 0)
            {
                continue;
            }
            switch (value)
            {
                case string text:
                    got[i] = text;
                    break;
                case null:
                    break;
                default:
                    throw new json.Error($"json: cannot unmarshal {kindOf(value)} into Go struct field jwk.{names[i]} of type string");
            }
        }
        return new jwk(got[0], got[1], got[2], got[3], got[4]);
    }

    /// <summary>The kind of a JSON value, as encoding/json names it in its errors.</summary>
    static string kindOf(object v) => v switch
    {
        string => "string",
        bool => "bool",
        List<object?> => "array",
        Dictionary<string, object?> => "object",
        _ => "number",
    };

    /// <summary>Reads a private key from a JWK: of the curve P-256, with x and y those of d.</summary>
    public static ECDiffieHellman FromJWK(string s)
    {
        var k = readJWK(s);
        if (k.Kty != "EC" || k.Crv != "P-256")
        {
            throw new GoError("not a P-256 key");
        }
        if (b64.Decode(k.D) is not { Length: 32 } d)
        {
            throw new GoError("a bad d");
        }
        var secret = newPrivateKey(d);
        byte[]? x = b64.Decode(k.X), y = b64.Decode(k.Y);
        byte[] pub = publicBytes(secret);
        if (x is null || y is null || !x.AsSpan().SequenceEqual(pub.AsSpan(1, 32)) || !y.AsSpan().SequenceEqual(pub.AsSpan(33, 32)))
        {
            secret.Dispose();
            throw new GoError("x and y are not those of d");
        }
        return secret;
    }

    // ---- meta ----

    /// <summary>A value of meta; null when it is not there.</summary>
    internal static string? getMeta(db.DB ctx, string key)
    {
        var values = db.Select<string>(ctx, "SELECT value FROM meta WHERE key = ?", key);
        return values.Count == 0 ? null : values[0];
    }

    internal static void setMeta(db.DB ctx, string key, string value) =>
        db.Exec(ctx, "INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value);

    /// <summary>The VAPID keys in the database, made and kept the first time. A key that cannot be read is made again:
    /// the subscriptions made with the old one stop working, and the browsers subscribe again.</summary>
    public static Keys VAPIDKeys(db.DB ctx)
    {
        if (getMeta(ctx, vapidKey) is { } saved)
        {
            try
            {
                return keysOf(FromJWK(saved));
            }
            catch (GoError)
            {
            }
        }
        var secret = generateKey();
        setMeta(ctx, vapidKey, ToJWK(secret));
        return keysOf(secret);
    }

    // ---- the subscriptions ----

    /// <summary>A browser's Web Push subscription, as kept.</summary>
    public record struct Subscription
    {
        /// <summary>The push service's URL.</summary>
        public string Endpoint { get; set; }

        /// <summary>The browser's device id.</summary>
        public string DeviceID { get; set; }

        /// <summary>The browser's P-256 public key, base64url.</summary>
        public string P256dh { get; set; }

        /// <summary>The browser's authentication secret, base64url.</summary>
        public string Auth { get; set; }

        /// <summary>The kinds of notification it asked for.</summary>
        public List<string> Kinds { get; set; }
    }

    /// <summary>A row of push_subscriptions.</summary>
    static Subscription subscriptionOf(db.Row r) => new()
    {
        Endpoint = r.Str("endpoint"),
        DeviceID = r.Str("device_id"),
        P256dh = r.Str("p256dh"),
        Auth = r.Str("auth"),
        // Kinds that cannot be read are none.
        Kinds = kindsOf(r.Str("kinds")),
    };

    /// <summary>json.Unmarshal of kept kinds into []string: null is none, as an error is.</summary>
    static List<string> kindsOf(string kinds)
    {
        if (!json.TryUnmarshal(utf8.Encode(kinds), out var v) || v is not List<object?> list)
        {
            return [];
        }
        var output = new List<string>(list.Count);
        foreach (var x in list)
        {
            switch (x)
            {
                case string s:
                    output.Add(s);
                    break;
                case null:
                    output.Add("");
                    break;
                default:
                    return [];
            }
        }
        return output;
    }

    /// <summary>A browser's subscriptions, oldest first.</summary>
    public static List<Subscription> SubscriptionsOf(db.DB ctx, string deviceID) =>
        db.Select(ctx, "SELECT endpoint, device_id, p256dh, auth, kinds FROM push_subscriptions WHERE device_id = ? ORDER BY created_at, endpoint",
            subscriptionOf, deviceID);

    /// <summary>What a browser is told (snapshot.push): the public key, and its subscriptions.</summary>
    public record struct Info
    {
        /// <summary>The VAPID public key (json: publicKey).</summary>
        [JsonPropertyName("publicKey")]
        public string PublicKey { get; set; }

        /// <summary>The browser's subscriptions (json: subscriptions).</summary>
        [JsonPropertyName("subscriptions")]
        public List<InfoSubscription> Subscriptions { get; set; }
    }

    /// <summary>A subscription as its browser is told of it.</summary>
    public record struct InfoSubscription
    {
        /// <summary>The push service's URL (json: endpoint).</summary>
        [JsonPropertyName("endpoint")]
        public string Endpoint { get; set; }

        /// <summary>The kinds of notification it asked for (json: kinds).</summary>
        [JsonPropertyName("kinds")]
        public List<string> Kinds { get; set; }
    }

    /// <summary>Web Push with the VAPID keys of the database.</summary>
    public sealed partial class Push
    {
        readonly Keys keys;

        internal Push(Keys keys, string subject)
        {
            this.keys = keys;
            Subject = subject;
        }

        /// <summary>Who sends (VAPID sub).</summary>
        public string Subject { get; set; }

        /// <summary>What the browser deviceID is told, in JSON: snapshot.push.</summary>
        public json.RawMessage Info(db.DB ctx, string deviceID)
        {
            var subs = SubscriptionsOf(ctx, deviceID);
            var info = new Info
            {
                PublicKey = keys.PublicKey,
                Subscriptions = [.. subs.Select(s => new InfoSubscription { Endpoint = s.Endpoint, Kinds = s.Kinds })],
            };
            return new json.RawMessage(JsonSerializer.SerializeToUtf8Bytes(info, types.Info));
        }

        /// <summary>The VAPID keys.</summary>
        public Keys Keys() => keys;
    }

    /// <summary>Reads the VAPID keys of the database ctx (made the first time).</summary>
    public static Push New(db.DB ctx, string subject) => new(VAPIDKeys(ctx), subject);

    /// <summary>The types push writes, as json.Marshal writes them.</summary>
    static readonly pushJson types = new(json.Options.Html());
}

/// <summary>The types push writes, by System.Text.Json's source generator (no reflection under NativeAOT).</summary>
[JsonSerializable(typeof(push.jwk))]
[JsonSerializable(typeof(push.Info))]
internal sealed partial class pushJson : JsonSerializerContext;
