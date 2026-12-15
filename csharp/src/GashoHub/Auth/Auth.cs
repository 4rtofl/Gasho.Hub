// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package auth is the secrets for registering devices: pairing codes, device tokens and the browser's cookie, as
// go/internal/auth.

namespace Gasho.Hub.Auth;

using System.Security.Cryptography;
using System.Text;

public static class auth
{
    /// <summary>No I, L, O, 0 or 1, which are easy to misread.</summary>
    const string codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789";

    /// <summary>How long a pairing code may be used: 10 minutes.</summary>
    public static readonly TimeSpan PairingCodeTTL = TimeSpan.FromMinutes(10);

    /// <summary>The browser's cookie: "&lt;device id&gt;.&lt;token&gt;".</summary>
    public const string DeviceCookie = "gasho_device";

    /// <summary>The longest lifetime browsers keep, in seconds.</summary>
    const int cookieMaxAge = 400 * 24 * 3600;

    /// <summary>32 random bytes, base64url without padding.</summary>
    public static string NewToken() => Base64Url(RandomNumberGenerator.GetBytes(32));

    static string Base64Url(byte[] b) => Convert.ToBase64String(b).TrimEnd('=').Replace('+', '-').Replace('/', '_');

    /// <summary>The SHA-256 of a secret, in hex: what hub.db keeps of tokens and codes.</summary>
    public static string HashSecret(string secret) => Convert.ToHexStringLower(SHA256.HashData(utf8.Encode(secret)));

    /// <summary>Compares two hashes in hex in constant time; empty or malformed ones never match.</summary>
    public static bool SameHash(string a, string b)
    {
        byte[]? x = DecodeHex(a), y = DecodeHex(b);
        return x is not null && y is not null && x.Length > 0 && x.Length == y.Length && CryptographicOperations.FixedTimeEquals(x, y);
    }

    /// <summary>hex.DecodeString: null for an odd length or what is not hex.</summary>
    static byte[]? DecodeHex(string s)
    {
        if (s.Length % 2 != 0)
        {
            return null;
        }
        foreach (char c in s)
        {
            if (!char.IsAsciiHexDigit(c))
            {
                return null;
            }
        }
        return Convert.FromHexString(s);
    }

    /// <summary>"ABCD-EF23": 8 characters from a 31-letter alphabet.</summary>
    public static string NewPairingCode()
    {
        var s = new StringBuilder(9);
        for (int i = 0; i < 8; i++)
        {
            s.Append(codeAlphabet[RandomNumberGenerator.GetInt32(codeAlphabet.Length)]);
        }
        string c = s.ToString();
        return c[..4] + "-" + c[4..];
    }

    /// <summary>Takes lower case, spaces and missing hyphens.</summary>
    public static string NormalizeCode(string input)
    {
        var s = new StringBuilder();
        // strings.ToUpper, then only A-Z and 0-9: a letter that upper-cases to one of them (as ß does not) is kept.
        foreach (char c in input.ToUpperInvariant())
        {
            if (c is >= 'A' and <= 'Z' or >= '0' and <= '9')
            {
                s.Append(c);
            }
        }
        string output = s.ToString();
        return output.Length == 8 ? output[..4] + "-" + output[4..] : output;
    }

    /// <summary>The Set-Cookie of a registered browser.</summary>
    public static string Cookie(string deviceID, string token, bool secure)
    {
        string c = $"{DeviceCookie}={deviceID}.{token}; Path=/; HttpOnly; SameSite=Strict; Max-Age={cookieMaxAge}";
        return secure ? c + "; Secure" : c;
    }

    /// <summary>Reads a Cookie header. A value that is not URI-encoded (set by another app on the same host name) is
    /// kept as it is.</summary>
    public static Dictionary<string, string> ParseCookies(string header)
    {
        var output = new Dictionary<string, string>(StringComparer.Ordinal);
        foreach (var part in header.Split(';'))
        {
            var (key, value, ok) = strings.Cut(part, "=");
            if (!ok)
            {
                continue;
            }
            key = key.Trim();
            if (key == "")
            {
                continue;
            }
            value = value.Trim();
            if (DecodeURIComponent(value) is { } decoded)
            {
                value = decoded;
            }
            output[key] = value;
        }
        return output;
    }

    /// <summary>The device id and token of the browser's cookie; null when it has none that can be read.</summary>
    public static (string ID, string Token)? ParseDeviceCookie(string header)
    {
        if (!ParseCookies(header).TryGetValue(DeviceCookie, out var value))
        {
            return null;
        }
        int i = value.IndexOf('.', StringComparison.Ordinal);
        if (i <= 0 || i == value.Length - 1)
        {
            return null;
        }
        return (value[..i], value[(i + 1)..]);
    }

    /// <summary>Counts failures per key in a fixed window; it slows down guessing pairing codes.</summary>
    public sealed class RateLimiter
    {
        readonly int limit;
        readonly long window;
        readonly Lock mu = new();
        readonly Dictionary<string, (long Count, long ResetAt)> hits = new(StringComparer.Ordinal);

        /// <summary>auth.NewRateLimiter: blocks a key after limit failures within windowMs.</summary>
        public RateLimiter(int limit, long windowMs)
        {
            this.limit = limit;
            window = windowMs;
        }

        /// <summary>Whether key has failed too often.</summary>
        public bool Blocked(string key, long now)
        {
            lock (mu)
            {
                return hits.TryGetValue(key, out var h) && h.ResetAt > now && h.Count >= limit;
            }
        }

        /// <summary>Counts a failure of key.</summary>
        public void Fail(string key, long now)
        {
            lock (mu)
            {
                if (hits.TryGetValue(key, out var h) && h.ResetAt > now)
                {
                    hits[key] = (h.Count + 1, h.ResetAt);
                    return;
                }
                hits[key] = (1, now + window);
            }
        }
    }

    /// <summary>auth.NewRateLimiter.</summary>
    public static RateLimiter NewRateLimiter(int limit, long windowMs) => new(limit, windowMs);

    /// <summary>Milliseconds since 1970, as Date.now().</summary>
    public static long NowMs() => DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();

    /// <summary>Decodes %XX as JavaScript's decodeURIComponent does; null where it would throw.</summary>
    public static string? DecodeURIComponent(string s)
    {
        if (!s.Contains('%', StringComparison.Ordinal))
        {
            return s;
        }
        byte[] input = utf8.Encode(s);
        var output = new List<byte>(input.Length);
        for (int i = 0; i < input.Length; i++)
        {
            if (input[i] != '%')
            {
                output.Add(input[i]);
                continue;
            }
            if (i + 2 >= input.Length || !char.IsAsciiHexDigit((char)input[i + 1]) || !char.IsAsciiHexDigit((char)input[i + 2]))
            {
                return null;
            }
            output.Add(Convert.FromHexString(Encoding.ASCII.GetString(input, i + 1, 2))[0]);
            i += 2;
        }
        byte[] bytes = [.. output];
        return System.Text.Unicode.Utf8.IsValid(bytes) ? Encoding.UTF8.GetString(bytes) : null;
    }

    /// <summary>The Set-Cookie that takes the browser's cookie away.</summary>
    public static string ClearCookie() => DeviceCookie + "=; Path=/; HttpOnly; SameSite=Strict; Max-Age=0";
}
