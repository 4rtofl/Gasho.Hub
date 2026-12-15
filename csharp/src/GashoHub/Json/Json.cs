// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package json is what Go's encoding/json (Go 1.27, on json v2 with the v1 options) does with the values the Go
// gasho-hub decodes into any: map[string]any, []any, float64, string, bool and nil. The C# gasho-hub keeps them as
// Dictionary<string, object?>, List<object?>, double, string, bool and null (the relay makes long and int too), and
// writes and reads them byte for byte as the Go one does: keys in the order of their UTF-8 bytes, numbers as
// JavaScript writes them, invalid UTF-8 as U+FFFD, the same escapes, the same errors. Typed values are written by
// System.Text.Json's source generators with the same escapes (json.Escapes) and numbers (json.FloatConverter).

namespace Gasho.Hub.Json;

using System.Collections;
using System.Text;

/// <summary>Go's encoding/json for values decoded into any.</summary>
public static partial class json
{
    /// <summary>A value that writes itself as JSON: json.Marshaler (MarshalJSON). What it writes is checked and
    /// compacted, as Go does.</summary>
    public interface Marshaler
    {
        byte[] MarshalJSON();
    }

    /// <summary>JSON kept as it was read, written as it is (compacted): json.RawMessage.</summary>
    public readonly record struct RawMessage(byte[] Bytes) : Marshaler
    {
        public byte[] MarshalJSON() => Bytes;

        public static RawMessage Of(string text) => new(Encoding.UTF8.GetBytes(text));

        public override string ToString() => Encoding.UTF8.GetString(Bytes);
    }

    /// <summary>An error of encoding/json (*json.SyntaxError, *json.UnmarshalTypeError, *json.UnsupportedValueError,
    /// *json.MarshalerError): Message is Go's err.Error().</summary>
    public class Error(string message) : GoError(message);

    /// <summary>json.Marshal(v): &lt;, &gt; and &amp; escaped.</summary>
    public static byte[] Marshal(object? v) => Encode(v, escapeHtml: true);

    /// <summary>JSON.stringify(v), as the Go gasho-hub writes it: an Encoder with SetEscapeHTML(false), without the line
    /// end it adds.</summary>
    public static byte[] Stringify(object? v) => Encode(v, escapeHtml: false);

    /// <summary>Stringify as a string.</summary>
    public static string StringifyString(object? v) => Encoding.UTF8.GetString(Stringify(v));

    /// <summary>v as JSON. Throws Error for what Go cannot write (NaN, an infinity, a key that is not a
    /// string), with Go's message.</summary>
    public static byte[] Encode(object? v, bool escapeHtml)
    {
        var w = new ByteWriter(256);
        new Encoder(w, escapeHtml).Value(v);
        return w.ToArray();
    }

    /// <summary>json.Unmarshal(data, &amp;v) into any. Throws Error with Go's message for what is not JSON.</summary>
    public static object? Unmarshal(ReadOnlySpan<byte> data)
    {
        Scanner.Check(data);
        return new Decoder(data).Document();
    }

    /// <summary>json.Unmarshal of a string's UTF-8.</summary>
    public static object? Unmarshal(string text) => Unmarshal(Encoding.UTF8.GetBytes(text));

    /// <summary>Unmarshal, false (and null) for what is not JSON.</summary>
    public static bool TryUnmarshal(ReadOnlySpan<byte> data, out object? value)
    {
        try
        {
            value = Unmarshal(data);
            return true;
        }
        catch (Error)
        {
            value = null;
            return false;
        }
    }

    /// <summary>json.Valid.</summary>
    public static bool Valid(ReadOnlySpan<byte> data) => Scanner.Error(data) is null;

    /// <summary>json.Compact: data without the white space between its tokens (and, with escapeHtml, &lt;, &gt;, &amp;,
    /// U+2028 and U+2029 escaped in its strings). Throws Error for what is not JSON.</summary>
    public static byte[] Compact(ReadOnlySpan<byte> data, bool escapeHtml)
    {
        Scanner.Check(data);
        var w = new ByteWriter(data.Length);
        Encoder.AppendCompact(w, data, escapeHtml);
        return w.ToArray();
    }

    /// <summary>A float64 as encoding/json writes it (as JavaScript's Number to String does).</summary>
    public static string FormatFloat(double f) => GoFloat.Format(f, bits: 64);

    /// <summary>The order Go writes a map's keys in: by their UTF-8 bytes (by code point).</summary>
    public static IComparer<string> KeyOrder => utf8.Order;

    /// <summary>The encoder of values decoded into any, and of RawMessage and Marshaler.</summary>
    sealed class Encoder(ByteWriter w, bool escapeHtml)
    {
        int depth;

        public void Value(object? v)
        {
            switch (v)
            {
                case null:
                    w.Write("null"u8);
                    return;
                case string s:
                    AppendString(w, s, escapeHtml);
                    return;
                case bool b:
                    w.Write(b ? "true"u8 : "false"u8);
                    return;
                case double d:
                    Float(d, 64);
                    return;
                case float f:
                    Float(f, 32);
                    return;
                case long n:
                    w.WriteAscii(n.ToString(System.Globalization.CultureInfo.InvariantCulture));
                    return;
                case int n:
                    w.WriteAscii(n.ToString(System.Globalization.CultureInfo.InvariantCulture));
                    return;
                case ulong n:
                    w.WriteAscii(n.ToString(System.Globalization.CultureInfo.InvariantCulture));
                    return;
                case uint n:
                    w.WriteAscii(n.ToString(System.Globalization.CultureInfo.InvariantCulture));
                    return;
                case short n:
                    w.WriteAscii(n.ToString(System.Globalization.CultureInfo.InvariantCulture));
                    return;
                case ushort n:
                    w.WriteAscii(n.ToString(System.Globalization.CultureInfo.InvariantCulture));
                    return;
                case byte n:
                    w.WriteAscii(n.ToString(System.Globalization.CultureInfo.InvariantCulture));
                    return;
                case sbyte n:
                    w.WriteAscii(n.ToString(System.Globalization.CultureInfo.InvariantCulture));
                    return;
                case byte[] bytes:
                    // A []byte is written in base64, as Go writes it.
                    w.Write((byte)'"');
                    w.WriteAscii(Convert.ToBase64String(bytes));
                    w.Write((byte)'"');
                    return;
                case Marshaler m:
                    MarshalerValue(m);
                    return;
                case IDictionary map:
                    Map(map);
                    return;
                case IEnumerable list:
                    List(list);
                    return;
            }
            throw new Error($"json: unsupported type: {v.GetType()}");
        }

        void Float(double f, int bits)
        {
            if (double.IsNaN(f) || double.IsInfinity(f))
            {
                throw new Error("json: unsupported value: " + GoFloat.FormatG(f));
            }
            w.WriteAscii(GoFloat.Format(f, bits));
        }

        void MarshalerValue(Marshaler m)
        {
            byte[] raw = m.MarshalJSON();
            string? error = Scanner.Error(raw);
            if (error is not null)
            {
                throw new Error($"json: error calling MarshalJSON for type {Names.Of(m)}: {error}");
            }
            AppendCompact(w, raw, escapeHtml);
        }

        void Map(IDictionary map)
        {
            Enter();
            var keys = new string[map.Count];
            var values = new object?[map.Count];
            int n = 0;
            foreach (DictionaryEntry e in map)
            {
                if (e.Key is not string k)
                {
                    throw new Error($"json: unsupported type: {map.GetType()}");
                }
                keys[n] = k;
                values[n] = e.Value;
                n++;
            }
            Array.Sort(keys, values, KeyOrder);
            w.Write((byte)'{');
            for (int i = 0; i < n; i++)
            {
                if (i > 0)
                {
                    w.Write((byte)',');
                }
                AppendString(w, keys[i], escapeHtml);
                w.Write((byte)':');
                Value(values[i]);
            }
            w.Write((byte)'}');
            depth--;
        }

        void List(IEnumerable list)
        {
            Enter();
            w.Write((byte)'[');
            bool first = true;
            foreach (object? item in list)
            {
                if (!first)
                {
                    w.Write((byte)',');
                }
                first = false;
                Value(item);
            }
            w.Write((byte)']');
            depth--;
        }

        void Enter()
        {
            // Go's json v2 stops at a nesting of 10000 too.
            if (++depth > Scanner.MaxDepth)
            {
                throw new Error($"json: exceeded max depth of {Scanner.MaxDepth}");
            }
        }

        /// <summary>A string as Go writes one: ", \ and the control characters escaped (\b \f \n \r \t short, the others
        /// as \u00xx), U+2028 and U+2029 escaped, &lt; &gt; &amp; too with escapeHtml, and an unpaired surrogate as
        /// U+FFFD.</summary>
        public static void AppendString(ByteWriter w, string s, bool escapeHtml)
        {
            w.Write((byte)'"');
            int start = 0;
            for (int i = 0; i < s.Length; i++)
            {
                char c = s[i];
                if (c < 0x80)
                {
                    if (c >= 0x20 && c != '"' && c != '\\' && (!escapeHtml || (c != '<' && c != '>' && c != '&')))
                    {
                        continue;
                    }
                    w.WriteUtf16(s.AsSpan(start, i - start));
                    w.WriteEscape(c);
                    start = i + 1;
                    continue;
                }
                if (c == '\u2028' || c == '\u2029')
                {
                    w.WriteUtf16(s.AsSpan(start, i - start));
                    w.WriteEscape(c);
                    start = i + 1;
                    continue;
                }
            }
            w.WriteUtf16(s.AsSpan(start));
            w.Write((byte)'"');
        }

        /// <summary>Valid JSON without the white space between its tokens, as Go writes what a Marshaler wrote: its
        /// strings kept as they are, but for &lt;, &gt;, &amp;, U+2028 and U+2029 escaped with escapeHtml.</summary>
        public static void AppendCompact(ByteWriter w, ReadOnlySpan<byte> data, bool escapeHtml)
        {
            bool inString = false;
            int start = 0;
            for (int i = 0; i < data.Length; i++)
            {
                byte c = data[i];
                if (inString)
                {
                    if (c == '\\')
                    {
                        i++;
                        continue;
                    }
                    if (c == '"')
                    {
                        inString = false;
                        continue;
                    }
                    if (escapeHtml && (c == '<' || c == '>' || c == '&'))
                    {
                        w.Write(data[start..i]);
                        w.WriteEscape((char)c);
                        start = i + 1;
                    }
                    else if (escapeHtml && c == 0xE2 && i + 2 < data.Length && data[i + 1] == 0x80 && (data[i + 2] & ~1) == 0xA8)
                    {
                        w.Write(data[start..i]);
                        w.WriteEscape(data[i + 2] == 0xA8 ? '\u2028' : '\u2029');
                        i += 2;
                        start = i + 1;
                    }
                    continue;
                }
                if (c == '"')
                {
                    inString = true;
                }
                else if (c is (byte)' ' or (byte)'\t' or (byte)'\n' or (byte)'\r')
                {
                    w.Write(data[start..i]);
                    start = i + 1;
                }
            }
            w.Write(data[start..]);
        }
    }

    /// <summary>Go's names of the types a message names.</summary>
    static class Names
    {
        public static string Of(object v) => v is RawMessage ? "*jsontext.Value" : v.GetType().Name;
    }
}

/// <summary>A growing buffer of bytes, for writing JSON.</summary>
public sealed class ByteWriter(int capacity)
{
    byte[] buffer = new byte[Math.Max(capacity, 16)];
    int length;

    public int Length => length;

    public ReadOnlySpan<byte> Written => buffer.AsSpan(0, length);

    public byte[] ToArray() => buffer.AsSpan(0, length).ToArray();

    public void Write(byte b)
    {
        Grow(1);
        buffer[length++] = b;
    }

    public void Write(ReadOnlySpan<byte> bytes)
    {
        Grow(bytes.Length);
        bytes.CopyTo(buffer.AsSpan(length));
        length += bytes.Length;
    }

    public void WriteAscii(string s)
    {
        Grow(s.Length);
        for (int i = 0; i < s.Length; i++)
        {
            buffer[length++] = (byte)s[i];
        }
    }

    /// <summary>Text with no unpaired surrogate, as UTF-8.</summary>
    public void WriteUtf16(ReadOnlySpan<char> text)
    {
        if (text.IsEmpty)
        {
            return;
        }
        Grow(Encoding.UTF8.GetMaxByteCount(text.Length));
        length += Encoding.UTF8.GetBytes(text, buffer.AsSpan(length));
    }

    /// <summary>The escape Go writes for a character of a string.</summary>
    public void WriteEscape(char c)
    {
        switch (c)
        {
            case '"':
                Write("\\\""u8);
                return;
            case '\\':
                Write("\\\\"u8);
                return;
            case '\b':
                Write("\\b"u8);
                return;
            case '\f':
                Write("\\f"u8);
                return;
            case '\n':
                Write("\\n"u8);
                return;
            case '\r':
                Write("\\r"u8);
                return;
            case '\t':
                Write("\\t"u8);
                return;
        }
        const string hex = "0123456789abcdef";
        Grow(6);
        buffer[length++] = (byte)'\\';
        buffer[length++] = (byte)'u';
        buffer[length++] = (byte)hex[(c >> 12) & 0xF];
        buffer[length++] = (byte)hex[(c >> 8) & 0xF];
        buffer[length++] = (byte)hex[(c >> 4) & 0xF];
        buffer[length++] = (byte)hex[c & 0xF];
    }

    void Grow(int n)
    {
        if (length + n <= buffer.Length)
        {
            return;
        }
        Array.Resize(ref buffer, Math.Max(buffer.Length * 2, length + n));
    }
}
