// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

namespace Gasho.Hub.Json;

using System.Globalization;
using System.Text;

/// <summary>Whether bytes are one JSON value, and why not with Go's message (encoding/json of Go 1.27: the messages of
/// json v1's scanner, those of v2 for an escape, and a character read as a rune of UTF-8).</summary>
static class Scanner
{
    /// <summary>The deepest nesting Go reads and writes.</summary>
    public const int MaxDepth = 10000;

    public const string UnexpectedEnd = "unexpected end of JSON input";

    /// <summary>Throws json.Error unless data is one JSON value.</summary>
    public static void Check(ReadOnlySpan<byte> data)
    {
        string? error = Error(data);
        if (error is not null)
        {
            throw new json.Error(error);
        }
    }

    /// <summary>Why data is not one JSON value; null when it is.</summary>
    public static string? Error(ReadOnlySpan<byte> data)
    {
        var s = new State(data);
        return s.Document();
    }

    ref struct State(ReadOnlySpan<byte> data)
    {
        readonly ReadOnlySpan<byte> data = data;
        int i;
        int depth;

        public string? Document()
        {
            SkipSpace();
            if (i >= data.Length)
            {
                return UnexpectedEnd;
            }
            string? error = Value("looking for beginning of value");
            if (error is not null)
            {
                return error;
            }
            SkipSpace();
            return i < data.Length ? Invalid("after top-level value") : null;
        }

        void SkipSpace()
        {
            while (i < data.Length && data[i] is (byte)' ' or (byte)'\t' or (byte)'\n' or (byte)'\r')
            {
                i++;
            }
        }

        readonly string Invalid(string context) => $"invalid character {Quote(data[i..])} {context}";

        string? Value(string context)
        {
            if (i >= data.Length)
            {
                return UnexpectedEnd;
            }
            switch (data[i])
            {
                case (byte)'{':
                    return Object();
                case (byte)'[':
                    return Array();
                case (byte)'"':
                    return String();
                case (byte)'t':
                    return Literal("true");
                case (byte)'f':
                    return Literal("false");
                case (byte)'n':
                    return Literal("null");
                case (byte)'-':
                case >= (byte)'0' and <= (byte)'9':
                    return Number();
            }
            return Invalid(context);
        }

        string? Enter()
        {
            if (++depth > MaxDepth)
            {
                return "exceeded max depth";
            }
            return null;
        }

        string? Object()
        {
            string? error = Enter();
            if (error is not null)
            {
                return error;
            }
            i++;
            SkipSpace();
            if (i >= data.Length)
            {
                return UnexpectedEnd;
            }
            if (data[i] == '}')
            {
                i++;
                depth--;
                return null;
            }
            while (true)
            {
                if (i >= data.Length)
                {
                    return UnexpectedEnd;
                }
                if (data[i] != '"')
                {
                    return Invalid("looking for beginning of object key string");
                }
                if ((error = String()) is not null)
                {
                    return error;
                }
                SkipSpace();
                if (i >= data.Length)
                {
                    return UnexpectedEnd;
                }
                if (data[i] != ':')
                {
                    return Invalid("after object key");
                }
                i++;
                SkipSpace();
                if ((error = Value("looking for beginning of value")) is not null)
                {
                    return error;
                }
                SkipSpace();
                if (i >= data.Length)
                {
                    return UnexpectedEnd;
                }
                if (data[i] == '}')
                {
                    i++;
                    depth--;
                    return null;
                }
                if (data[i] != ',')
                {
                    return Invalid("after object key:value pair");
                }
                i++;
                SkipSpace();
            }
        }

        string? Array()
        {
            string? error = Enter();
            if (error is not null)
            {
                return error;
            }
            i++;
            SkipSpace();
            if (i >= data.Length)
            {
                return UnexpectedEnd;
            }
            if (data[i] == ']')
            {
                i++;
                depth--;
                return null;
            }
            while (true)
            {
                if ((error = Value("looking for beginning of value")) is not null)
                {
                    return error;
                }
                SkipSpace();
                if (i >= data.Length)
                {
                    return UnexpectedEnd;
                }
                if (data[i] == ']')
                {
                    i++;
                    depth--;
                    return null;
                }
                if (data[i] != ',')
                {
                    return Invalid("after array element");
                }
                i++;
                SkipSpace();
            }
        }

        string? String()
        {
            i++;
            while (true)
            {
                if (i >= data.Length)
                {
                    return UnexpectedEnd;
                }
                byte c = data[i];
                if (c == '"')
                {
                    i++;
                    return null;
                }
                if (c < 0x20)
                {
                    return Invalid("in string");
                }
                if (c != '\\')
                {
                    i++;
                    continue;
                }
                if (i + 1 >= data.Length)
                {
                    return UnexpectedEnd;
                }
                switch (data[i + 1])
                {
                    case (byte)'"' or (byte)'\\' or (byte)'/' or (byte)'b' or (byte)'f' or (byte)'n' or (byte)'r' or (byte)'t':
                        i += 2;
                        continue;
                    case (byte)'u':
                        for (int k = 2; k < 6; k++)
                        {
                            if (i + k >= data.Length)
                            {
                                return UnexpectedEnd;
                            }
                            if (!IsHex(data[i + k]))
                            {
                                return InvalidEscape(Math.Min(6, data.Length - i));
                            }
                        }
                        i += 6;
                        continue;
                }
                return InvalidEscape(2);
            }
        }

        readonly string InvalidEscape(int n) =>
            "invalid escape sequence `" + Encoding.UTF8.GetString(data.Slice(i, n)) + "` in string";

        string? Literal(string word)
        {
            for (int k = 0; k < word.Length; k++)
            {
                if (i >= data.Length)
                {
                    return UnexpectedEnd;
                }
                if (data[i] != word[k])
                {
                    return Invalid($"in literal {word} (expecting {Quote([(byte)word[k]])})");
                }
                i++;
            }
            return null;
        }

        string? Number()
        {
            if (data[i] == '-')
            {
                i++;
                if (i >= data.Length)
                {
                    return UnexpectedEnd;
                }
                if (!IsDigit(data[i]))
                {
                    return Invalid("in numeric literal");
                }
            }
            if (data[i] == '0')
            {
                i++;
            }
            else
            {
                while (i < data.Length && IsDigit(data[i]))
                {
                    i++;
                }
            }
            if (i < data.Length && data[i] == '.')
            {
                i++;
                if (i >= data.Length)
                {
                    return UnexpectedEnd;
                }
                if (!IsDigit(data[i]))
                {
                    return Invalid("in numeric literal");
                }
                while (i < data.Length && IsDigit(data[i]))
                {
                    i++;
                }
            }
            if (i < data.Length && data[i] is (byte)'e' or (byte)'E')
            {
                i++;
                if (i < data.Length && data[i] is (byte)'+' or (byte)'-')
                {
                    i++;
                }
                if (i >= data.Length)
                {
                    return UnexpectedEnd;
                }
                if (!IsDigit(data[i]))
                {
                    return Invalid("in numeric literal");
                }
                while (i < data.Length && IsDigit(data[i]))
                {
                    i++;
                }
            }
            return null;
        }
    }

    static bool IsDigit(byte c) => c is >= (byte)'0' and <= (byte)'9';

    static bool IsHex(byte c) => c is >= (byte)'0' and <= (byte)'9' or >= (byte)'a' and <= (byte)'f' or >= (byte)'A' and <= (byte)'F';

    /// <summary>The character at the start of rest as Go's messages quote it: the rune it starts as strconv.QuoteRune
    /// writes it, or \xNN for a byte that starts no rune.</summary>
    public static string Quote(ReadOnlySpan<byte> rest)
    {
        int r = utf8.DecodeRune(rest, out _);
        if (r < 0)
        {
            return $"'\\x{rest[0]:x2}'";
        }
        return QuoteRune(r);
    }

    /// <summary>strconv.QuoteRune.</summary>
    public static string QuoteRune(int r)
    {
        switch (r)
        {
            case '\a':
                return "'\\a'";
            case '\b':
                return "'\\b'";
            case '\f':
                return "'\\f'";
            case '\n':
                return "'\\n'";
            case '\r':
                return "'\\r'";
            case '\t':
                return "'\\t'";
            case '\v':
                return "'\\v'";
            case '\\':
                return "'\\\\'";
            case '\'':
                return "'\\''";
        }
        if (IsPrint(r))
        {
            return "'" + char.ConvertFromUtf32(r) + "'";
        }
        if (r < ' ' || r == 0x7f)
        {
            return $"'\\x{r:x2}'";
        }
        return r < 0x10000 ? $"'\\u{r:x4}'" : $"'\\U{r:x8}'";
    }

    /// <summary>unicode.IsPrint: letters, marks, numbers, punctuation, symbols, and the ASCII space.</summary>
    public static bool IsPrint(int r)
    {
        if (r == ' ')
        {
            return true;
        }
        if (r is >= 0xD800 and <= 0xDFFF)
        {
            return false;
        }
        switch (CharUnicodeInfo.GetUnicodeCategory(r))
        {
            case UnicodeCategory.UppercaseLetter:
            case UnicodeCategory.LowercaseLetter:
            case UnicodeCategory.TitlecaseLetter:
            case UnicodeCategory.ModifierLetter:
            case UnicodeCategory.OtherLetter:
            case UnicodeCategory.NonSpacingMark:
            case UnicodeCategory.SpacingCombiningMark:
            case UnicodeCategory.EnclosingMark:
            case UnicodeCategory.DecimalDigitNumber:
            case UnicodeCategory.LetterNumber:
            case UnicodeCategory.OtherNumber:
            case UnicodeCategory.ConnectorPunctuation:
            case UnicodeCategory.DashPunctuation:
            case UnicodeCategory.OpenPunctuation:
            case UnicodeCategory.ClosePunctuation:
            case UnicodeCategory.InitialQuotePunctuation:
            case UnicodeCategory.FinalQuotePunctuation:
            case UnicodeCategory.OtherPunctuation:
            case UnicodeCategory.MathSymbol:
            case UnicodeCategory.CurrencySymbol:
            case UnicodeCategory.ModifierSymbol:
            case UnicodeCategory.OtherSymbol:
                return true;
        }
        return false;
    }
}

/// <summary>Reads one JSON value, already checked (Scanner), into the values Go decodes into any.</summary>
ref struct Decoder(ReadOnlySpan<byte> data)
{
    readonly ReadOnlySpan<byte> data = data;
    int i;
    string? error;

    public object? Document()
    {
        object? v = Value();
        if (error is not null)
        {
            throw new json.Error(error);
        }
        return v;
    }

    void SkipSpace()
    {
        while (i < data.Length && data[i] is (byte)' ' or (byte)'\t' or (byte)'\n' or (byte)'\r')
        {
            i++;
        }
    }

    object? Value()
    {
        SkipSpace();
        switch (data[i])
        {
            case (byte)'{':
                {
                    i++;
                    var map = new Dictionary<string, object?>();
                    SkipSpace();
                    if (data[i] == '}')
                    {
                        i++;
                        return map;
                    }
                    while (true)
                    {
                        SkipSpace();
                        string key = String();
                        SkipSpace();
                        i++; // :
                        map[key] = Value();
                        SkipSpace();
                        if (data[i++] == '}')
                        {
                            return map;
                        }
                    }
                }
            case (byte)'[':
                {
                    i++;
                    var list = new List<object?>();
                    SkipSpace();
                    if (data[i] == ']')
                    {
                        i++;
                        return list;
                    }
                    while (true)
                    {
                        list.Add(Value());
                        SkipSpace();
                        if (data[i++] == ']')
                        {
                            return list;
                        }
                    }
                }
            case (byte)'"':
                return String();
            case (byte)'t':
                i += 4;
                return true;
            case (byte)'f':
                i += 5;
                return false;
            case (byte)'n':
                i += 4;
                return null;
        }
        return Number();
    }

    object? Number()
    {
        int start = i;
        while (i < data.Length && data[i] is (byte)'-' or (byte)'+' or (byte)'.' or (byte)'e' or (byte)'E' or >= (byte)'0' and <= (byte)'9')
        {
            i++;
        }
        var text = data[start..i];
        double f = double.Parse(text, NumberStyles.Float, CultureInfo.InvariantCulture);
        if (double.IsInfinity(f))
        {
            error ??= $"json: cannot unmarshal number {Encoding.ASCII.GetString(text)} into Go value of type float64";
            return null;
        }
        return f;
    }

    /// <summary>A string as Go unquotes it: an escaped unpaired surrogate is U+FFFD (a pair is one rune), and each byte
    /// that starts no rune of UTF-8 is U+FFFD.</summary>
    string String()
    {
        i++;
        int start = i;
        bool plain = true;
        while (data[i] != '"')
        {
            if (data[i] == '\\' || data[i] >= 0x80)
            {
                plain = false;
                break;
            }
            i++;
        }
        if (plain)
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
                    b.Append('\uFFFD');
                    continue;
                }
                b.Append(r is >= 0xDC00 and <= 0xDFFF ? '\uFFFD' : (char)r);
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
                b.Append('\uFFFD');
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
