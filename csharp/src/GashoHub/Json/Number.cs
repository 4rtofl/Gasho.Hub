// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// json.Number, and what a json.Decoder with UseNumber reads: the Go gasho-hub reads the plugins' manifests
// (go/internal/plugins/json.go) and the plugin catalog (go/internal/catalog/catalog.go) so, keeping each number as it was
// written.

namespace Gasho.Hub.Json;

using System.Globalization;
using System.Text;

public static partial class json
{
    /// <summary>json.Number: a JSON number kept as the text it was read as, and written as it is.</summary>
    public readonly record struct Number(string Value) : Marshaler
    {
        /// <summary>The number as it was read ("0" for an empty one, as Go writes it).</summary>
        public byte[] MarshalJSON() => Encoding.ASCII.GetBytes(Value == "" ? "0" : Value);

        /// <summary>n.String().</summary>
        public override string ToString() => Value;

        /// <summary>n.Float64() (strconv.ParseFloat): null for a number beyond a float64 (ErrRange), or no number.
        /// </summary>
        public double? Float64()
        {
            if (!double.TryParse(Value, NumberStyles.Float, CultureInfo.InvariantCulture, out double f) || double.IsInfinity(f))
            {
                return null;
            }
            return f;
        }

        /// <summary>n.Int64() (strconv.ParseInt): null for what is not an integer that fits an int64.</summary>
        public long? Int64() => strconv.ParseInt(Value);
    }

    /// <summary>What a json.Decoder with UseNumber reads of data: its first value (dec.Decode), with numbers as
    /// json.Number, arrays as List&lt;object?&gt;, and objects made by obj of their keys and values in the order they
    /// were written (a key written twice is there twice). more says whether another value follows it (dec.More(): what
    /// follows is not ']' or '}'). Throws json.Error, with Go's message, when the first value is not JSON.</summary>
    internal static object? DecodeFirst(ReadOnlySpan<byte> data, Func<List<KeyValuePair<string, object?>>, object> obj, out bool more)
    {
        string? error = Scanner.Error(data);
        // Only a value that is whole is followed by what Scanner says is after it.
        if (error is not null && !error.EndsWith(" " + AfterTopLevelValue, StringComparison.Ordinal))
        {
            throw new Error(error);
        }
        var d = new NumberDecoder(data, obj);
        object? v = d.Value();
        more = error is not null && d.Next() is not ((byte)']' or (byte)'}');
        return v;
    }

    /// <summary>What Scanner says of something after one whole value.</summary>
    internal const string AfterTopLevelValue = "after top-level value";

    /// <summary>All of data as one JSON value, read as DecodeFirst reads it; more says whether anything but white space
    /// follows the first value (data is then not one value).</summary>
    internal static object? DecodeAll(ReadOnlySpan<byte> data, Func<List<KeyValuePair<string, object?>>, object> obj, out bool more)
    {
        string? error = Scanner.Error(data);
        if (error is not null && !error.EndsWith(" " + AfterTopLevelValue, StringComparison.Ordinal))
        {
            throw new Error(error);
        }
        more = error is not null;
        return new NumberDecoder(data, obj).Value();
    }
}

/// <summary>Reads the first JSON value of data, whole and checked (Scanner), with its numbers as json.Number. It keeps
/// its own stack, so that a value nested as deep as Go reads one (10000) is read on any thread.</summary>
ref struct NumberDecoder(ReadOnlySpan<byte> data, Func<List<KeyValuePair<string, object?>>, object> obj)
{
    readonly ReadOnlySpan<byte> data = data;
    readonly Func<List<KeyValuePair<string, object?>>, object> obj = obj;
    int i;

    /// <summary>An array or an object being read.</summary>
    sealed class Open
    {
        public List<object?>? List;
        public List<KeyValuePair<string, object?>>? Pairs;
        public string Key = "";
    }

    /// <summary>The byte after the value and the white space after it (0 at the end).</summary>
    public byte Next()
    {
        SkipSpace();
        return i < data.Length ? data[i] : (byte)0;
    }

    void SkipSpace()
    {
        while (i < data.Length && data[i] is (byte)' ' or (byte)'\t' or (byte)'\n' or (byte)'\r')
        {
            i++;
        }
    }

    public object? Value()
    {
        var stack = new List<Open>();
        while (true)
        {
            SkipSpace();
            object? v;
            switch (data[i])
            {
                case (byte)'{':
                    i++;
                    SkipSpace();
                    if (data[i] == '}')
                    {
                        i++;
                        v = obj([]);
                        break;
                    }
                    var o = new Open { Pairs = [] };
                    o.Key = Key();
                    stack.Add(o);
                    continue;
                case (byte)'[':
                    i++;
                    SkipSpace();
                    if (data[i] == ']')
                    {
                        i++;
                        v = new List<object?>();
                        break;
                    }
                    stack.Add(new Open { List = [] });
                    continue;
                case (byte)'"':
                    v = String();
                    break;
                case (byte)'t':
                    i += 4;
                    v = true;
                    break;
                case (byte)'f':
                    i += 5;
                    v = false;
                    break;
                case (byte)'n':
                    i += 4;
                    v = null;
                    break;
                default:
                    v = Number();
                    break;
            }
            // v is whole: it goes into the array or object it is in, which may end with it.
            while (true)
            {
                if (stack.Count == 0)
                {
                    return v;
                }
                var top = stack[^1];
                SkipSpace();
                if (top.List is { } list)
                {
                    list.Add(v);
                    if (data[i++] == ']')
                    {
                        stack.RemoveAt(stack.Count - 1);
                        v = list;
                        continue;
                    }
                    break;
                }
                top.Pairs!.Add(new(top.Key, v));
                if (data[i++] == '}')
                {
                    stack.RemoveAt(stack.Count - 1);
                    v = obj(top.Pairs);
                    continue;
                }
                top.Key = Key();
                break;
            }
        }
    }

    /// <summary>A key of an object and the ':' after it.</summary>
    string Key()
    {
        SkipSpace();
        string key = String();
        SkipSpace();
        i++;
        return key;
    }

    json.Number Number()
    {
        int start = i;
        while (i < data.Length && data[i] is (byte)'-' or (byte)'+' or (byte)'.' or (byte)'e' or (byte)'E' or >= (byte)'0' and <= (byte)'9')
        {
            i++;
        }
        return new json.Number(Encoding.ASCII.GetString(data[start..i]));
    }

    /// <summary>A string as Go unquotes it: an escaped unpaired surrogate is U+FFFD (a pair is one rune), and each byte
    /// that starts no rune of UTF-8 is U+FFFD.</summary>
    string String()
    {
        i++;
        int start = i;
        while (data[i] != '"' && data[i] != '\\' && data[i] < 0x80)
        {
            i++;
        }
        if (data[i] == '"')
        {
            string s = Encoding.ASCII.GetString(data[start..i]);
            i++;
            return s;
        }
        var b = new StringBuilder(i - start + 16);
        b.Append(Encoding.ASCII.GetString(data[start..i]));
        while (true)
        {
            byte c = data[i];
            if (c == '"')
            {
                i++;
                return b.ToString();
            }
            if (c == '\\')
            {
                byte e = data[i + 1];
                i += 2;
                switch (e)
                {
                    case (byte)'"':
                        b.Append('"');
                        continue;
                    case (byte)'\\':
                        b.Append('\\');
                        continue;
                    case (byte)'/':
                        b.Append('/');
                        continue;
                    case (byte)'b':
                        b.Append('\b');
                        continue;
                    case (byte)'f':
                        b.Append('\f');
                        continue;
                    case (byte)'n':
                        b.Append('\n');
                        continue;
                    case (byte)'r':
                        b.Append('\r');
                        continue;
                    case (byte)'t':
                        b.Append('\t');
                        continue;
                }
                // \uXXXX
                int r = Hex4(i);
                i += 4;
                if (r is >= 0xD800 and <= 0xDBFF)
                {
                    if (i + 6 <= data.Length && data[i] == '\\' && data[i + 1] == 'u')
                    {
                        int r2 = Hex4(i + 2);
                        if (r2 is >= 0xDC00 and <= 0xDFFF)
                        {
                            i += 6;
                            b.Append((char)r).Append((char)r2);
                            continue;
                        }
                    }
                    b.Append('�');
                    continue;
                }
                b.Append(r is >= 0xDC00 and <= 0xDFFF ? '�' : (char)r);
                continue;
            }
            if (c < 0x80)
            {
                b.Append((char)c);
                i++;
                continue;
            }
            int rune = utf8.DecodeRune(data[i..], out int size);
            if (rune < 0)
            {
                b.Append('�');
                i++;
                continue;
            }
            b.Append(char.ConvertFromUtf32(rune));
            i += size;
        }
    }

    readonly int Hex4(int at)
    {
        int r = 0;
        for (int k = 0; k < 4; k++)
        {
            byte c = data[at + k];
            int d = c <= '9' ? c - '0' : (c | 0x20) - 'a' + 10;
            if (d is < 0 or > 15)
            {
                return -1;
            }
            r = (r << 4) | d;
        }
        return r;
    }
}
