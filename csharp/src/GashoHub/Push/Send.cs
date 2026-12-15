// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The write side of Web Push: subscribing and unsubscribing (push.subscribe, push.unsubscribe), the VAPID header
// (RFC 8292), the encryption of a message (RFC 8291, aes128gcm) and its sending (push.ts of the TypeScript gasho-hub,
// src/push.rs of the Rust one): go/internal/push/send.go. The keys, ECDH, HKDF, AES-GCM and ECDSA are .NET's
// (System.Security.Cryptography); the requests are sent as Laravel Go's HTTP client sends them.

namespace Gasho.Hub.Push;

using System.Buffers.Binary;
using System.Net;
using System.Net.Http.Headers;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;
using Gasho.Hub.Auth;
using Gasho.Hub.Db;
using Gasho.Hub.HubLog;
using Gasho.Hub.Json;

public static partial class push
{
    /// <summary>The subscriptions kept per browser: a browser has one per Service Worker, so more are left over ones.
    /// </summary>
    internal const int maxPerDevice = 5;
    const int maxEndpoint = 1024;

    /// <summary>How long a push service keeps a message for a phone that is off (s).</summary>
    const int ttlS = 24 * 3600;

    static readonly TimeSpan sendTimeout = TimeSpan.FromSeconds(15);

    /// <summary>The record size of aes128gcm (rs): the one record is smaller.</summary>
    const uint recordSize = 4096;

    /// <summary>The lock screen's text for each kind (with the session's name as the title).</summary>
    static string kindText(string kind) => kind switch
    {
        "done" => "応答が終わりました",
        "permission" => "確認を待っています",
        "idle" => "入力を待っています",
        _ => "エラーで止まりました",
    };

    /// <summary>Reads base64url as Buffer.from(s, "base64url") reads it: padding and what is not of the alphabet are
    /// passed over, and a last lone character is dropped.</summary>
    internal static byte[]? fromB64url(string s)
    {
        var clean = new StringBuilder(s.Length);
        foreach (char c in s)
        {
            if (char.IsAsciiLetterOrDigit(c) || c is '-' or '_')
            {
                clean.Append(c);
            }
        }
        if (clean.Length % 4 == 1)
        {
            clean.Length--;
        }
        // Not strict, as Buffer.from: the bits left over in the last character are passed over.
        return b64.Decode(clean.ToString());
    }

    /// <summary>A string's length in JavaScript: its UTF-16 units.</summary>
    static int jsLen(string s) => s.Length;

    /// <summary>JavaScript's slice(0, n): the first n UTF-16 units (a pair cut in two is dropped).</summary>
    static string jsSlice(string s, int n)
    {
        if (s.Length <= n)
        {
            return s;
        }
        return char.IsHighSurrogate(s[n - 1]) && char.IsLowSurrogate(s[n]) ? s[..(n - 1)] : s[..n];
    }

    /// <summary>JavaScript's encodeURIComponent: all but A-Z a-z 0-9 - _ . ! ~ * ' ( ) is escaped, as the bytes of its
    /// UTF-8.</summary>
    static string encodeURIComponent(string s)
    {
        const string keep = "-_.!~*'()";
        const string hex = "0123456789ABCDEF";
        var b = new StringBuilder();
        foreach (byte c in utf8.Encode(s))
        {
            if (c < 0x80 && (char.IsAsciiLetterOrDigit((char)c) || keep.Contains((char)c, StringComparison.Ordinal)))
            {
                b.Append((char)c);
                continue;
            }
            b.Append('%').Append(hex[c >> 4]).Append(hex[c & 15]);
        }
        return b.ToString();
    }

    /// <summary>A subscription a browser sent, checked (checkSubscription of push.ts): an https endpoint, and keys of
    /// the right sizes. Null when it is not one.</summary>
    public static (string Endpoint, string P256dh, string AuthKey)? CheckSubscription(object? v)
    {
        var s = v as Dictionary<string, object?>;
        if (s?.GetValueOrDefault("endpoint") is not string endpoint || jsLen(endpoint) > maxEndpoint)
        {
            return null;
        }
        if (url.TryParse(endpoint) is not { } u || !u.Scheme.Equals("https", StringComparison.OrdinalIgnoreCase) || u.Host == "")
        {
            return null;
        }
        var keys = s.GetValueOrDefault("keys") as Dictionary<string, object?>;
        if (keys?.GetValueOrDefault("p256dh") is not string p256dh || keys.GetValueOrDefault("auth") is not string authKey ||
            jsLen(p256dh) > 200 || jsLen(authKey) > 100)
        {
            return null;
        }
        var point = fromB64url(p256dh);
        if (point is not { Length: 65 } || point[0] != 4 || fromB64url(authKey) is not { Length: 16 })
        {
            return null;
        }
        return (endpoint, p256dh, authKey);
    }

    /// <summary>The kinds a browser asked for that there are, in NotificationKinds' order.</summary>
    public static List<string> CheckKinds(object? v)
    {
        var output = new List<string>();
        if (v is not List<object?> list)
        {
            return output;
        }
        foreach (var k in NotificationKinds)
        {
            if (list.Any(x => x is string s && s == k))
            {
                output.Add(k);
            }
        }
        return output;
    }

    /// <summary>A URL's origin as new URL(endpoint).origin writes it: the scheme and host in lower case, without the
    /// default port. (Push services have ASCII hosts; one in Unicode is not written in punycode here.)</summary>
    static string origin(string endpoint)
    {
        var u = url.Parse(endpoint);
        string scheme = u.Scheme.ToLowerInvariant();
        if (u.Host == "")
        {
            throw new GoError("invalid URL: no host");
        }
        string host = u.Hostname().ToLowerInvariant();
        string port = u.Port();
        if (port == "443" && scheme == "https" || port == "80" && scheme == "http")
        {
            port = "";
        }
        if (port != "")
        {
            return scheme + "://" + (host.Contains(':', StringComparison.Ordinal) ? "[" + host + "]" : host) + ":" + port;
        }
        if (host.Contains(':', StringComparison.Ordinal))
        {
            host = "[" + host + "]";
        }
        return scheme + "://" + host;
    }

    /// <summary>The claims of a VAPID JWT.</summary>
    internal readonly record struct claims(
        [property: JsonPropertyName("aud")] string Aud,
        [property: JsonPropertyName("exp")] long Exp,
        [property: JsonPropertyName("sub")] string Sub);

    /// <summary>The Authorization header for a push service (RFC 8292): a JWT signed with the VAPID key, for the
    /// endpoint's origin, and the public key.</summary>
    public static string VAPIDAuthorization(string endpoint, Keys keys, string subject, long nowMs)
    {
        string aud = origin(endpoint);
        string header = b64.Encode("""{"typ":"JWT","alg":"ES256"}"""u8);
        // 12 hours, as the push services accept at most 24.
        long exp = nowMs / 1000;
        string body = b64.Encode(JsonSerializer.SerializeToUtf8Bytes(new claims(aud, exp + 12 * 3600, subject), sendTypes.claims));
        using var key = ECDsa.Create(keys.Secret.ExportParameters(true));
        // ES256: r and s, 32 bytes each (IEEE P1363).
        byte[] signature = key.SignData(Encoding.ASCII.GetBytes(header + "." + body), HashAlgorithmName.SHA256, DSASignatureFormat.IeeeP1363FixedFieldConcatenation);
        return "vapid t=" + header + "." + body + "." + b64.Encode(signature) + ", k=" + keys.PublicKey;
    }

    /// <summary>Encrypts a message for a subscription (RFC 8291, Content-Encoding aes128gcm, one record), with the
    /// ephemeral key and salt (16 bytes) given (new ones for each message, but for tests).</summary>
    public static byte[] EncryptPayload(byte[] plaintext, string p256dh, string authKey, byte[] salt, ECDiffieHellman ephemeral)
    {
        byte[] uaPublic = fromB64url(p256dh) ?? [];
        byte[] authSecret = fromB64url(authKey) ?? [];
        using var ua = newPublicKey(uaPublic);
        byte[] shared = ephemeral.DeriveRawSecretAgreement(ua.PublicKey);
        byte[] asPublic = publicBytes(ephemeral);
        byte[] keyInfo = [.. "WebPush: info\0"u8, .. uaPublic, .. asPublic];
        byte[] ikm = HKDF.DeriveKey(HashAlgorithmName.SHA256, shared, 32, authSecret, keyInfo);
        byte[] cek = HKDF.DeriveKey(HashAlgorithmName.SHA256, ikm, 16, salt, "Content-Encoding: aes128gcm\0"u8.ToArray());
        byte[] nonce = HKDF.DeriveKey(HashAlgorithmName.SHA256, ikm, 12, salt, "Content-Encoding: nonce\0"u8.ToArray());
        // The last (and only) record ends with the delimiter 2, without padding.
        byte[] record = [.. plaintext, 2];
        int head = salt.Length + 4 + 1 + asPublic.Length;
        var output = new byte[head + record.Length + AesGcm.TagByteSizes.MaxSize];
        salt.CopyTo(output, 0);
        BinaryPrimitives.WriteUInt32BigEndian(output.AsSpan(salt.Length), recordSize);
        output[salt.Length + 4] = (byte)asPublic.Length;
        asPublic.CopyTo(output, salt.Length + 5);
        using var gcm = new AesGcm(cek, AesGcm.TagByteSizes.MaxSize);
        gcm.Encrypt(nonce, record, output.AsSpan(head, record.Length), output.AsSpan(head + record.Length));
        return output;
    }

    /// <summary>Encrypts a message for a subscription, with a new salt and ephemeral key.</summary>
    public static byte[] EncryptFor(byte[] plaintext, string p256dh, string authKey)
    {
        byte[] salt = RandomNumberGenerator.GetBytes(16);
        using var ephemeral = generateKey();
        return EncryptPayload(plaintext, p256dh, authKey, salt, ephemeral);
    }

    /// <summary>What a notification says on the lock screen.</summary>
    public record struct Payload
    {
        /// <summary>json: title.</summary>
        [JsonPropertyName("title")]
        public string Title { get; set; }

        /// <summary>json: body.</summary>
        [JsonPropertyName("body")]
        public string Body { get; set; }

        /// <summary>json: kind.</summary>
        [JsonPropertyName("kind")]
        public string Kind { get; set; }

        /// <summary>json: tag.</summary>
        [JsonPropertyName("tag")]
        public string Tag { get; set; }

        /// <summary>json: url.</summary>
        [JsonPropertyName("url")]
        public string URL { get; set; }

        /// <summary>The app icon's badge (json: badge).</summary>
        [JsonPropertyName("badge")]
        public int Badge { get; set; }
    }

    /// <summary>What a notification says on the lock screen: the session's name and what happened, nothing of the
    /// conversation. A plugin's notification says what its title says (written for this, without the body).</summary>
    public static Payload PayloadOf(Dictionary<string, object?> n, string label, int badge)
    {
        string s(string k) => n.GetValueOrDefault(k) as string ?? "";
        string body = kindText(s("kind"));
        if (n.ContainsKey("plugin"))
        {
            body = s("title");
        }
        return new Payload
        {
            Title = label,
            Body = body,
            Kind = s("kind"),
            Tag = s("machine") + "/" + s("sessionId"),
            URL = "/#/s/" + encodeURIComponent(s("machine")) + "/" + encodeURIComponent(s("sessionId")),
            Badge = badge,
        };
    }

    /// <summary>A payload as json.Marshal writes it.</summary>
    internal static byte[] marshal(Payload p) => JsonSerializer.SerializeToUtf8Bytes(p, sendTypes.Payload);

    // ---- the subscriptions in the database ----

    static void saveSubscription(db.DB ctx, Subscription s, long now)
    {
        string kinds = utf8.Decode(JsonSerializer.SerializeToUtf8Bytes(s.Kinds, sendTypes.ListString));
        db.Exec(ctx, """
            INSERT INTO push_subscriptions (endpoint, device_id, p256dh, auth, kinds, created_at) VALUES (?, ?, ?, ?, ?, ?)
            		ON CONFLICT(endpoint) DO UPDATE SET device_id = excluded.device_id, p256dh = excluded.p256dh,
            		  auth = excluded.auth, kinds = excluded.kinds
            """, s.Endpoint, s.DeviceID, s.P256dh, s.Auth, kinds, now);
    }

    /// <summary>Forgets a subscription, whichever browser's it is.</summary>
    static void deleteSubscription(db.DB ctx, string endpoint) =>
        db.Exec(ctx, "DELETE FROM push_subscriptions WHERE endpoint = ?", endpoint);

    /// <summary>Forgets a subscription if it is deviceID's.</summary>
    static void deleteSubscriptionOf(db.DB ctx, string endpoint, string deviceID) =>
        db.Exec(ctx, "DELETE FROM push_subscriptions WHERE endpoint = ? AND device_id = ?", endpoint, deviceID);

    /// <summary>The subscriptions of the browsers still registered, oldest first. One left by an older Gasho server for
    /// a browser revoked since is not.</summary>
    public static List<Subscription> Subscriptions(db.DB ctx) =>
        db.Select(ctx, """
            SELECT p.endpoint, p.device_id, p.p256dh, p.auth, p.kinds FROM push_subscriptions p JOIN devices d ON d.id = p.device_id
            		 WHERE d.revoked_at IS NULL ORDER BY p.created_at, p.endpoint
            """, subscriptionOf);

    // ---- Push ----

    /// <summary>What sends the messages, as Laravel Go's HTTP client of an application: its User-Agent, gzip asked for
    /// (as Go's transport asks), HTTP/2 when the push service offers it, 10 s to connect.</summary>
    static readonly HttpClient client = new(new SocketsHttpHandler
    {
        AutomaticDecompression = DecompressionMethods.GZip,
        ConnectTimeout = TimeSpan.FromSeconds(10),
        PooledConnectionIdleTimeout = TimeSpan.FromSeconds(90),
        UseCookies = false,
    })
    {
        DefaultRequestVersion = HttpVersion.Version20,
        DefaultVersionPolicy = HttpVersionPolicy.RequestVersionOrLower,
        Timeout = Timeout.InfiniteTimeSpan,
    };

    /// <summary>The User-Agent of Laravel Go's HTTP client of an application (Laravel Go v0.2.0, whose version says
    /// 0.1.0).</summary>
    const string userAgent = "Laravel-Go/0.1.0";

    public sealed partial class Push
    {
        /// <summary>Keeps a browser's subscription (false when it is not one), and only its newest few.</summary>
        public bool Subscribe(db.DB ctx, string deviceID, object? subscription, object? kinds)
        {
            if (CheckSubscription(subscription) is not { } given)
            {
                return false;
            }
            var (endpoint, p256dh, authKey) = given;
            var sub = new Subscription { Endpoint = endpoint, DeviceID = deviceID, P256dh = p256dh, Auth = authKey, Kinds = CheckKinds(kinds) };
            saveSubscription(ctx, sub, auth.NowMs());
            var all = SubscriptionsOf(ctx, deviceID);
            foreach (var old in all.Take(Math.Max(0, all.Count - maxPerDevice)))
            {
                if (old.Endpoint != endpoint)
                {
                    deleteSubscription(ctx, old.Endpoint);
                }
            }
            return true;
        }

        /// <summary>Forgets a browser's subscription; another browser's is left (endpoint: what it sent, a string or
        /// not).</summary>
        public void Unsubscribe(db.DB ctx, string deviceID, object? endpoint)
        {
            if (endpoint is string e)
            {
                deleteSubscriptionOf(ctx, e, deviceID);
            }
        }

        /// <summary>Sends a notification to every subscription that asked for its kind, but not to the browsers in
        /// onScreen (one of their pages is on screen), and returns when all are sent. A subscription the push service no
        /// longer knows (404, 410) is forgotten. ctx is the application's database.</summary>
        public async Task Notify(db.DB ctx, Dictionary<string, object?> n, string label, int badge, List<string> onScreen, CancellationToken ct)
        {
            string kind = n.GetValueOrDefault("kind") as string ?? "";
            List<Subscription> all;
            try
            {
                all = Subscriptions(ctx);
            }
            catch (GoError e)
            {
                hublog.Log($"web push: cannot read the subscriptions: {fmt.V(e)}");
                return;
            }
            var subs = all.Where(s => s.Kinds.Contains(kind) && !onScreen.Contains(s.DeviceID)).ToList();
            if (subs.Count == 0)
            {
                return;
            }
            byte[] payload = marshal(PayloadOf(n, label, badge));
            await Task.WhenAll(subs.Select(s => Task.Run(() => sendTo(ctx, s, payload, ct), CancellationToken.None)));
        }

        async Task sendTo(db.DB ctx, Subscription s, byte[] payload, CancellationToken ct)
        {
            string host = url.TryParse(s.Endpoint) is { } u ? u.Host : s.Endpoint;
            string authorization;
            byte[] body;
            try
            {
                authorization = VAPIDAuthorization(s.Endpoint, keys, Subject, auth.NowMs());
                body = EncryptFor(payload, s.P256dh, s.Auth);
            }
            catch (Exception e) when (e is GoError or CryptographicException)
            {
                hublog.Log($"web push: could not send to {host}: {e.Message}");
                return;
            }
            int status;
            string text;
            using var timeout = CancellationTokenSource.CreateLinkedTokenSource(ct);
            timeout.CancelAfter(sendTimeout);
            try
            {
                using var req = new HttpRequestMessage(HttpMethod.Post, s.Endpoint);
                req.Headers.TryAddWithoutValidation("User-Agent", userAgent);
                req.Headers.TryAddWithoutValidation("Authorization", authorization);
                req.Headers.TryAddWithoutValidation("Ttl", strconv.Itoa(ttlS));
                req.Headers.TryAddWithoutValidation("Urgency", "high");
                req.Content = new ByteArrayContent(body);
                req.Content.Headers.ContentType = new MediaTypeHeaderValue("application/octet-stream");
                req.Content.Headers.ContentEncoding.Add("aes128gcm");
                using var res = await client.SendAsync(req, timeout.Token);
                status = (int)res.StatusCode;
                text = await res.Content.ReadAsStringAsync(timeout.Token);
            }
            catch (Exception e) when (e is HttpRequestException or OperationCanceledException or IOException or UriFormatException or InvalidOperationException)
            {
                string reason = e is OperationCanceledException && !ct.IsCancellationRequested ? "it timed out" : e.Message;
                hublog.Log($"web push: could not send to {host}: httpclient: the request to {redact(s.Endpoint)} failed: {reason}");
                return;
            }
            if (status is 404 or 410)
            {
                try
                {
                    deleteSubscription(ctx, s.Endpoint);
                }
                catch (GoError e)
                {
                    hublog.Log($"web push: cannot forget a subscription: {fmt.V(e)}");
                }
                hublog.Log($"web push: {host} no longer knows a subscription ({status}); forgot it");
            }
            else if (status is < 200 or >= 300)
            {
                hublog.Log($"web push: {host} answered {status} {jsSlice(text, 200)}");
            }
        }
    }

    /// <summary>A URL without its query, fragment and user (Laravel Go's httpclient redact), for a log line.</summary>
    static string redact(string rawURL)
    {
        int end = rawURL.AsSpan().IndexOfAny('?', '#');
        if (end >= 0)
        {
            rawURL = rawURL[..end];
        }
        var (scheme, rest, ok) = strings.Cut(rawURL, "://");
        if (!ok)
        {
            return rawURL;
        }
        string authority = strings.Cut(rest, "/").Before;
        int at = authority.LastIndexOf('@');
        return at >= 0 ? scheme + "://" + rest[(at + 1)..] : rawURL;
    }

    /// <summary>The types Send.cs writes, as json.Marshal writes them.</summary>
    static readonly sendJson sendTypes = new(json.Options.Html());
}

[JsonSerializable(typeof(push.claims))]
[JsonSerializable(typeof(push.Payload))]
[JsonSerializable(typeof(List<string>), TypeInfoPropertyName = "ListString")]
internal sealed partial class sendJson : JsonSerializerContext;
