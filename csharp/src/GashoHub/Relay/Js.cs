// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the TypeScript gasho-hub's checks mean, for JSON values decoded into object? (Dictionary<string, object?>,
// List<object?>, double, string, bool, null): JavaScript's typeof, truthiness, Number.isSafeInteger, string lengths in
// UTF-16 units, \p{Cc}, String(v). The relay keeps to them so that it takes and refuses what it took and refused
// (src/js.rs of the Rust gasho-hub).
//
// go/internal/relay/js.go. A C# string is UTF-16 already: its length is JavaScript's, and an unpaired surrogate (what
// Go holds as U+FFFD) counts as one unit, as U+FFFD does.

namespace Gasho.Hub.Relay;

using Gasho.Hub.Json;

public static partial class relay
{
    /// <summary>JavaScript's undefined: a property that is not there. It writes itself as JSON.stringify writes undefined
    /// in an array; an object made with obj or set never holds it.</summary>
    internal sealed class undefinedValue : json.Marshaler
    {
        public byte[] MarshalJSON() => "null"u8.ToArray();

        public override string ToString() => "undefined";
    }

    /// <summary>What get gives for a property that is not there.</summary>
    internal static readonly object undefined = new undefinedValue();

    /// <summary>A property of a value as JavaScript reads it: undefined for what is not an object, or has no such key.
    /// </summary>
    internal static object? get(object? v, string key) =>
        v is Dictionary<string, object?> m && m.TryGetValue(key, out var x) ? x : undefined;

    /// <summary>v !== undefined.</summary>
    internal static bool defined(object? v) => v is not undefinedValue;

    /// <summary>typeof v === "string": the string, or null for what is not one.</summary>
    internal static string? str(object? v) => v as string;

    /// <summary>The string, or "" for what is not one.</summary>
    internal static string strOr(object? v) => v as string ?? "";

    /// <summary>typeof v === "number" (the numbers the relay makes itself too): the number, or null.</summary>
    internal static double? number(object? v) => v switch
    {
        double n => n,
        long n => n,
        int n => n,
        _ => null,
    };

    /// <summary>typeof v === "number" &amp;&amp; Number.isFinite(v): the number, or null.</summary>
    internal static double? finite(object? v) => number(v) is double f && double.IsFinite(f) ? f : null;

    /// <summary>Number.isSafeInteger(v): the integer, or null.</summary>
    internal static long? safeInteger(object? v) =>
        finite(v) is double f && f == Math.Truncate(f) && Math.Abs(f) <= 9007199254740991 ? (long)f : null;

    /// <summary>typeof v === "boolean".</summary>
    internal static bool isBool(object? v) => v is bool;

    /// <summary>v === true.</summary>
    internal static bool isTrue(object? v) => v is true;

    /// <summary>A JSON object (not an array, not null).</summary>
    internal static bool isObject(object? v) => v is Dictionary<string, object?>;

    /// <summary>Array.isArray(v): its items, or null for what is not one.</summary>
    internal static List<object?>? array(object? v) => v as List<object?>;

    /// <summary>JavaScript's truthiness.</summary>
    internal static bool truthy(object? v) => v switch
    {
        null or undefinedValue => false,
        bool b => b,
        double x => x != 0 && !double.IsNaN(x),
        long x => x != 0,
        int x => x != 0,
        string s => s != "",
        _ => true,
    };

    /// <summary>a === b for what JSON holds: objects and arrays are never the same one.</summary>
    internal static bool jsEq(object? a, object? b)
    {
        switch (a)
        {
            case null:
                return b is null;
            case undefinedValue:
                return !defined(b);
            case bool x:
                return b is bool y && x == y;
            case string s:
                return b is string t && s == t;
        }
        return number(a) is double f && number(b) is double g && f == g;
    }

    /// <summary>A string's length as JavaScript counts it (UTF-16 units).</summary>
    internal static int jsLen(string s) => s.Length;

    /// <summary>s.slice(0, n): the first n UTF-16 units (a pair cut in two is dropped).</summary>
    internal static string jsSlice(string s, int n)
    {
        if (n >= s.Length)
        {
            return s;
        }
        if (n <= 0)
        {
            return "";
        }
        if (char.IsHighSurrogate(s[n - 1]) && char.IsLowSurrogate(s[n]))
        {
            n--;
        }
        return s[..n];
    }

    /// <summary>What JavaScript's \s and trim() take as white space or a line end.</summary>
    internal static bool isJSSpace(char r) => r switch
    {
        '\t' or '\n' or '\v' or '\f' or '\r' or ' ' or '\u00a0' or '\u1680' or '\u2028' or '\u2029' or '\u202f' or '\u205f' or '\u3000' or '\ufeff' => true,
        _ => r is >= '\u2000' and <= '\u200a',
    };

    /// <summary>s.trim().</summary>
    internal static string jsTrim(string s)
    {
        int start = 0, end = s.Length;
        while (start < end && isJSSpace(s[start]))
        {
            start++;
        }
        while (end > start && isJSSpace(s[end - 1]))
        {
            end--;
        }
        return s[start..end];
    }

    /// <summary>s.trimStart().</summary>
    internal static string jsTrimStart(string s)
    {
        int start = 0;
        while (start < s.Length && isJSSpace(s[start]))
        {
            start++;
        }
        return s[start..];
    }

    /// <summary>/\p{Cc}/u.test(s).</summary>
    internal static bool hasControl(string s)
    {
        foreach (char r in s)
        {
            if (r < 0x20 || r is >= '\u007f' and <= '\u009f')
            {
                return true;
            }
        }
        return false;
    }

    /// <summary>/\s/.test(s).</summary>
    internal static bool hasSpace(string s)
    {
        foreach (char r in s)
        {
            if (isJSSpace(r))
            {
                return true;
            }
        }
        return false;
    }

    /// <summary>String(v), for what can be shown in a message.</summary>
    internal static string jsString(object? v)
    {
        switch (v)
        {
            case undefinedValue:
                return "undefined";
            case null:
                return "null";
            case string s:
                return s;
            case bool b:
                return b ? "true" : "false";
            case Dictionary<string, object?>:
                return "[object Object]";
            case List<object?> list:
                var parts = new string[list.Count];
                for (int i = 0; i < list.Count; i++)
                {
                    parts[i] = list[i] is { } item && defined(item) ? jsString(item) : "";
                }
                return string.Join(",", parts);
        }
        return number(v) is double f ? jsNumber(f) : "";
    }

    /// <summary>String(n). encoding/json writes a float64 as JavaScript does (ES6's number to string).</summary>
    internal static string jsNumber(double f) => f switch
    {
        double.NaN => "NaN",
        double.PositiveInfinity => "Infinity",
        double.NegativeInfinity => "-Infinity",
        _ => json.FormatFloat(f),
    };

    /// <summary>A JSON object from its keys and values, leaving out the values that are undefined (as JSON.stringify
    /// does). It is written with its keys in order, as Go writes a map.</summary>
    internal static Dictionary<string, object?> obj(params (string Key, object? Value)[] pairs)
    {
        var m = new Dictionary<string, object?>(pairs.Length, StringComparer.Ordinal);
        foreach (var (key, value) in pairs)
        {
            if (defined(value))
            {
                m[key] = value;
            }
        }
        return m;
    }

    /// <summary>Sets a key, or takes it away for undefined (assigning undefined).</summary>
    internal static void set(Dictionary<string, object?> m, string key, object? v)
    {
        if (defined(v))
        {
            m[key] = v;
        }
        else
        {
            m.Remove(key);
        }
    }

    /// <summary>The value, or null for undefined.</summary>
    internal static object? orNull(object? v) => defined(v) ? v : null;

    /// <summary>A copy of an object, one level deep: what is kept of it can change without changing the copy.</summary>
    internal static Dictionary<string, object?> clone(Dictionary<string, object?> m) => new(m, StringComparer.Ordinal);

    /// <summary>JSON.stringify(v): no escaping of &lt;, &gt; and &amp; (encoding/json escapes them by default); "null" for
    /// what cannot be written.</summary>
    internal static byte[] encode(object? v)
    {
        try
        {
            return json.Stringify(v);
        }
        catch (GoError)
        {
            return "null"u8.ToArray();
        }
    }

    /// <summary>JSON.parse of a value: what is not JSON is undefined.</summary>
    internal static object? decode(ReadOnlySpan<byte> raw) => json.TryUnmarshal(raw, out var v) ? v : undefined;
}
