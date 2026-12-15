// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// JSON objects that keep the order of their keys (Object), and Decode: go/internal/plugins/json.go.

namespace Gasho.Hub.Plugins;

using System.Globalization;
using System.Text;
using Gasho.Hub.Json;

public static partial class plugins
{
    /// <summary>A JSON object that keeps the order of its keys, as serde_json does in the Rust gasho-hub (its
    /// preserve_order): a manifest is checked key by key in the order it was written, and given to browsers in that
    /// order. A key written twice keeps its first place and its last value.</summary>
    public sealed class Object : json.Marshaler
    {
        internal List<string> keys = [];
        internal Dictionary<string, object?> values = new(StringComparer.Ordinal);

        /// <summary>The value of key, and whether it is there (a JSON null is there, as null).</summary>
        public (object? Value, bool Ok) Get(string key) => values.TryGetValue(key, out object? v) ? (v, true) : (null, false);

        /// <summary>Says whether key is there.</summary>
        public bool Has(string key) => values.ContainsKey(key);

        /// <summary>Puts value at key: at its place when it is there, last when it is not.</summary>
        public void Set(string key, object? value)
        {
            if (!values.ContainsKey(key))
            {
                keys.Add(key);
            }
            values[key] = value;
        }

        /// <summary>The keys, in their order.</summary>
        public List<string> Keys() => [.. keys];

        /// <summary>How many keys there are.</summary>
        public int Len() => keys.Count;

        /// <summary>Writes the object with its keys in their order: each key and value as json.Marshal writes it (&lt;,
        /// &gt; and &amp; escaped), the objects and arrays in it as one does too. It keeps its own stack, so that an
        /// object nested as deep as Decode reads one is written on any thread.</summary>
        public byte[] MarshalJSON()
        {
            var w = new ByteWriter(256);
            write(w, this);
            return w.ToArray();
        }

        /// <summary>Reads an object, keeping the order of its keys.</summary>
        public void UnmarshalJSON(byte[] data)
        {
            if (Decode(data) is not Object o)
            {
                throw errors.New("not a JSON object");
            }
            keys = o.keys;
            values = o.values;
        }

        static void write(ByteWriter w, object? v)
        {
            var stack = new List<(object Container, int Next)>();
            while (true)
            {
                switch (v)
                {
                    case Object { keys.Count: > 0 } o:
                        w.Write((byte)'{');
                        stack.Add((o, 0));
                        break;
                    case Object:
                        w.Write("{}"u8);
                        break;
                    case List<object?> { Count: > 0 } l:
                        w.Write((byte)'[');
                        stack.Add((l, 0));
                        break;
                    case List<object?>:
                        w.Write("[]"u8);
                        break;
                    default:
                        w.Write(json.Marshal(v));
                        break;
                }
                // The next value to write, after the ends of the objects and arrays it closes.
                while (true)
                {
                    if (stack.Count == 0)
                    {
                        return;
                    }
                    var (container, next) = stack[^1];
                    if (container is Object o)
                    {
                        if (next == o.keys.Count)
                        {
                            w.Write((byte)'}');
                            stack.RemoveAt(stack.Count - 1);
                            continue;
                        }
                        if (next > 0)
                        {
                            w.Write((byte)',');
                        }
                        string key = o.keys[next];
                        w.Write(json.Marshal(key));
                        w.Write((byte)':');
                        stack[^1] = (container, next + 1);
                        v = o.values[key];
                        break;
                    }
                    var list = (List<object?>)container;
                    if (next == list.Count)
                    {
                        w.Write((byte)']');
                        stack.RemoveAt(stack.Count - 1);
                        continue;
                    }
                    if (next > 0)
                    {
                        w.Write((byte)',');
                    }
                    stack[^1] = (container, next + 1);
                    v = list[next];
                    break;
                }
            }
        }
    }

    /// <summary>An empty object.</summary>
    public static Object NewObject() => new();

    /// <summary>An object of keys and values in the order they were read: a key written twice keeps its first place and
    /// its last value.</summary>
    static object objectOf(List<KeyValuePair<string, object?>> pairs)
    {
        var o = NewObject();
        foreach (var (k, v) in pairs)
        {
            o.Set(k, v);
        }
        return o;
    }

    /// <summary>Reads one JSON value: objects as Object, arrays as List&lt;object?&gt;, numbers as json.Number (written
    /// as they were read), strings, booleans and null. Throws json.Error for what is not one JSON value.</summary>
    public static object? Decode(byte[] data)
    {
        object? v = json.DecodeAll(data, objectOf, out bool more);
        if (more)
        {
            throw new json.Error("trailing data after the JSON value");
        }
        return v;
    }

    // ---- values as JavaScript sees them ----

    static Object? asObject(object? v) => v as Object;

    static string? asString(object? v) => v as string;

    /// <summary>A JSON number's value (serde_json's as_f64).</summary>
    static double? asNumber(object? v) => v is json.Number n ? n.Float64() : null;

    /// <summary>The value of key of an object (nothing for any other value, as serde_json's get).</summary>
    internal static (object? Value, bool Ok) get(object? v, string key) => v is Object o ? o.Get(key) : (null, false);

    /// <summary>A string's length in JavaScript: its UTF-16 units.</summary>
    internal static int jsLen(string s) => s.Length;

    /// <summary>JavaScript's trim(): white space and line ends at both ends.</summary>
    internal static string jsTrim(string s)
    {
        int start = 0, end = s.Length;
        while (start < end && (unicode.IsSpace(s[start]) || s[start] == '\uFEFF'))
        {
            start++;
        }
        while (end > start && (unicode.IsSpace(s[end - 1]) || s[end - 1] == '\uFEFF'))
        {
            end--;
        }
        return s[start..end];
    }

    /// <summary>JavaScript's slice(0, n): the first n UTF-16 units (a pair cut in two is dropped).</summary>
    internal static string jsSlice(string s, int n)
    {
        int units = 0;
        for (int i = 0; i < s.Length; i++)
        {
            int size = char.IsHighSurrogate(s[i]) && i + 1 < s.Length && char.IsLowSurrogate(s[i + 1]) ? 2 : 1;
            units += size;
            if (units > n)
            {
                return s[..i];
            }
            i += size - 1;
        }
        return s;
    }

    /// <summary>A number as the Rust gasho-hub writes it in a message (js::number).</summary>
    internal static string jsNumber(double n)
    {
        // float64(int64(n)) == n: an integer that an int64 holds.
        if (n >= -9.2233720368547758e18 && n < 9.2233720368547758e18 && n == Math.Truncate(n))
        {
            // strconv writes the sign of a negative zero.
            return n == 0 && double.IsNegative(n) ? "-0" : ((long)n).ToString(CultureInfo.InvariantCulture);
        }
        return formatF(n);
    }

    /// <summary>strconv.FormatFloat(n, 'f', -1, 64): the shortest digits that read back as n, with no exponent.
    /// </summary>
    static string formatF(double n)
    {
        if (double.IsNaN(n))
        {
            return "NaN";
        }
        if (double.IsInfinity(n))
        {
            return n > 0 ? "+Inf" : "-Inf";
        }
        string r = Math.Abs(n).ToString("R", CultureInfo.InvariantCulture);
        int e = r.IndexOf('E', StringComparison.Ordinal);
        int exp = e >= 0 ? int.Parse(r.AsSpan(e + 1), NumberStyles.AllowLeadingSign, CultureInfo.InvariantCulture) : 0;
        string mantissa = e >= 0 ? r[..e] : r;
        int dot = mantissa.IndexOf('.', StringComparison.Ordinal);
        string whole = dot >= 0 ? mantissa[..dot] : mantissa;
        string digits = whole + (dot >= 0 ? mantissa[(dot + 1)..] : "");
        int point = whole.Length + exp;
        int lead = 0;
        while (lead < digits.Length - 1 && digits[lead] == '0')
        {
            lead++;
        }
        digits = digits[lead..].TrimEnd('0');
        point -= lead;
        var b = new StringBuilder(32);
        if (double.IsNegative(n))
        {
            b.Append('-');
        }
        if (digits.Length == 0)
        {
            return b.Append('0').ToString();
        }
        if (point <= 0)
        {
            b.Append("0.").Append('0', -point).Append(digits);
        }
        else if (point >= digits.Length)
        {
            b.Append(digits).Append('0', point - digits.Length);
        }
        else
        {
            b.Append(digits, 0, point).Append('.').Append(digits, point, digits.Length - point);
        }
        return b.ToString();
    }

    /// <summary>Says whether two JSON values are the same (an object's keys in any order).</summary>
    internal static bool equal(object? a, object? b)
    {
        switch (a)
        {
            case Object x:
                {
                    if (b is not Object y || x.Len() != y.Len())
                    {
                        return false;
                    }
                    foreach (string k in x.keys)
                    {
                        var (yv, ok) = y.Get(k);
                        if (!ok || !equal(x.values[k], yv))
                        {
                            return false;
                        }
                    }
                    return true;
                }
            case List<object?> x:
                {
                    if (b is not List<object?> y || x.Count != y.Count)
                    {
                        return false;
                    }
                    for (int i = 0; i < x.Count; i++)
                    {
                        if (!equal(x[i], y[i]))
                        {
                            return false;
                        }
                    }
                    return true;
                }
            case json.Number x:
                {
                    if (b is not json.Number y)
                    {
                        return false;
                    }
                    // serde_json's numbers: integers equal as integers, others as floats; an integer is never a float.
                    long? xi = x.Int64(), yi = y.Int64();
                    if (xi is not null || yi is not null)
                    {
                        return xi is not null && yi is not null && xi == yi;
                    }
                    return asNumber(x) == asNumber(y);
                }
            default:
                return Equals(a, b);
        }
    }

    /// <summary>JavaScript's encodeURIComponent.</summary>
    internal static string encodeURIComponent(string s)
    {
        const string keep = "-_.!~*'()";
        var b = new StringBuilder(s.Length);
        foreach (byte c in Encoding.UTF8.GetBytes(s))
        {
            if (c is >= (byte)'a' and <= (byte)'z' or >= (byte)'A' and <= (byte)'Z' or >= (byte)'0' and <= (byte)'9' || keep.Contains((char)c, StringComparison.Ordinal))
            {
                b.Append((char)c);
                continue;
            }
            b.Append('%').Append("0123456789ABCDEF"[c >> 4]).Append("0123456789ABCDEF"[c & 15]);
        }
        return b.ToString();
    }
}
