// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the Go gasho-hub uses of Go's own packages, where .NET's differs or is named otherwise: errors, strings,
// strconv, path/filepath, os, unicode/utf8, log/slog. Each is a class named as the Go package, so that Go code is
// written in C# as it reads (strings.Cut, strconv.ParseUint, filepath.Join, os.LookupEnv). The namespace is imported
// in every file (Directory.Build.props).

namespace Gasho.Hub.Go;

using System.Globalization;
using System.Text;

/// <summary>A Go error: Message is err.Error(). What Go code returns as an error is thrown as one; an error it tells
/// apart (errors.Is, errors.As) is a class of its own, nested in its package's class and named as Go names it
/// (port.ErrInUse).</summary>
public class GoError : Exception
{
    public GoError(string message)
        : base(message)
    {
    }

    /// <summary>fmt.Errorf("...: %w", inner): message is the whole text, inner what errors.Is and errors.As reach.</summary>
    public GoError(string message, Exception inner)
        : base(message, inner)
    {
    }
}

/// <summary>Go's errors.</summary>
public static class errors
{
    /// <summary>errors.New.</summary>
    public static GoError New(string text) => new(text);

    /// <summary>errors.Is / errors.As: whether e, or an error it wraps (InnerException), is a T.</summary>
    public static bool Is<T>(Exception? e)
        where T : Exception => As<T>(e) is not null;

    /// <summary>errors.As: e, or the first error it wraps, that is a T; null for none.</summary>
    public static T? As<T>(Exception? e)
        where T : Exception
    {
        for (; e is not null; e = e.InnerException)
        {
            if (e is T t)
            {
                return t;
            }
        }
        return null;
    }
}

/// <summary>Go's strings, where .NET's differs.</summary>
public static class strings
{
    /// <summary>strings.Cut: the text before and after the first sep, and whether sep is in s.</summary>
    public static (string Before, string After, bool Found) Cut(string s, string sep)
    {
        int i = s.IndexOf(sep, StringComparison.Ordinal);
        return i < 0 ? (s, "", false) : (s[..i], s[(i + sep.Length)..], true);
    }

    /// <summary>strings.TrimSpace: Unicode's white space (unicode.IsSpace, the same set as char.IsWhiteSpace) at either
    /// end.</summary>
    public static string TrimSpace(string s) => s.Trim();

    /// <summary>strings.TrimPrefix.</summary>
    public static string TrimPrefix(string s, string prefix) => s.StartsWith(prefix, StringComparison.Ordinal) ? s[prefix.Length..] : s;

    /// <summary>strings.TrimSuffix.</summary>
    public static string TrimSuffix(string s, string suffix) => s.EndsWith(suffix, StringComparison.Ordinal) ? s[..^suffix.Length] : s;

    /// <summary>strings.HasPrefix.</summary>
    public static bool HasPrefix(string s, string prefix) => s.StartsWith(prefix, StringComparison.Ordinal);

    /// <summary>strings.HasSuffix.</summary>
    public static bool HasSuffix(string s, string suffix) => s.EndsWith(suffix, StringComparison.Ordinal);

    /// <summary>strings.Contains.</summary>
    public static bool Contains(string s, string sub) => s.Contains(sub, StringComparison.Ordinal);

    /// <summary>strings.ContainsAny.</summary>
    public static bool ContainsAny(string s, string chars) => s.AsSpan().IndexOfAny(chars) >= 0;

    /// <summary>strings.Split.</summary>
    public static string[] Split(string s, string sep) => s.Split(sep);

    /// <summary>strings.ToLower of what gasho-hub lowers (ASCII names, host names): .NET's invariant lowering.</summary>
    public static string ToLower(string s) => s.ToLowerInvariant();

    /// <summary>strings.ToUpper, as .NET's invariant upper casing.</summary>
    public static string ToUpper(string s) => s.ToUpperInvariant();
}

/// <summary>Go's unicode.</summary>
public static class unicode
{
    /// <summary>unicode.IsSpace: Unicode's White_Space (the set of char.IsWhiteSpace).</summary>
    public static bool IsSpace(char c) => char.IsWhiteSpace(c);
}

/// <summary>Go's strconv, where .NET's differs.</summary>
public static class strconv
{
    /// <summary>strconv.Itoa.</summary>
    public static string Itoa(long n) => n.ToString(CultureInfo.InvariantCulture);

    /// <summary>strconv.ParseUint(s, 10, bits): digits only (no sign, no space); null for what is not one or does not
    /// fit.</summary>
    public static ulong? ParseUint(string s, int bits)
    {
        if (s.Length == 0)
        {
            return null;
        }
        foreach (char c in s)
        {
            if (c is < '0' or > '9')
            {
                return null;
            }
        }
        if (!ulong.TryParse(s, NumberStyles.None, CultureInfo.InvariantCulture, out ulong n))
        {
            return null;
        }
        return bits < 64 && n >= 1UL << bits ? null : n;
    }

    /// <summary>strconv.ParseInt(s, 10, bits): an optional sign, then digits; null for what is not one or does not fit.
    /// </summary>
    public static long? ParseInt(string s, int bits = 64)
    {
        if (s.Length == 0)
        {
            return null;
        }
        int start = s[0] is '+' or '-' ? 1 : 0;
        if (start == s.Length)
        {
            return null;
        }
        for (int i = start; i < s.Length; i++)
        {
            if (s[i] is < '0' or > '9')
            {
                return null;
            }
        }
        if (!long.TryParse(s, NumberStyles.AllowLeadingSign, CultureInfo.InvariantCulture, out long n))
        {
            return null;
        }
        if (bits < 64)
        {
            long max = (1L << (bits - 1)) - 1;
            if (n > max || n < -max - 1)
            {
                return null;
            }
        }
        return n;
    }

    /// <summary>strconv.QuoteRune.</summary>
    public static string QuoteRune(int r) => Gasho.Hub.Json.Scanner.QuoteRune(r);

    /// <summary>strconv.FormatFloat(f, 'g', -1, 64), which %v writes a float64 with: the shortest digits, with an
    /// exponent below 1e-4 and from 1e+06 on (1e+06, 1.5e-05); NaN, +Inf, -Inf.</summary>
    public static string FormatFloatG(double f) => Gasho.Hub.Json.GoFloat.FormatG(f);
}

/// <summary>Go's path/filepath (on Unix).</summary>
public static class filepath
{
    /// <summary>filepath.Join: the parts joined by /, empty ones left out, then cleaned.</summary>
    public static string Join(params string[] parts)
    {
        var kept = parts.Where(p => p != "").ToArray();
        return kept.Length == 0 ? "" : Clean(string.Join('/', kept));
    }

    /// <summary>filepath.Clean: one / between names, no . names, a .. with the name before it taken away, no / at the
    /// end; "." for nothing.</summary>
    public static string Clean(string path)
    {
        if (path == "")
        {
            return ".";
        }
        bool rooted = path[0] == '/';
        var output = new List<string>();
        foreach (var name in path.Split('/'))
        {
            if (name is "" or ".")
            {
                continue;
            }
            if (name == "..")
            {
                if (output.Count > 0 && output[^1] != "..")
                {
                    output.RemoveAt(output.Count - 1);
                }
                else if (!rooted)
                {
                    output.Add("..");
                }
                continue;
            }
            output.Add(name);
        }
        string joined = string.Join('/', output);
        if (rooted)
        {
            return "/" + joined;
        }
        return joined == "" ? "." : joined;
    }

    /// <summary>filepath.Dir.</summary>
    public static string Dir(string path)
    {
        int i = path.LastIndexOf('/');
        return Clean(i < 0 ? "." : path[..(i + 1)]);
    }

    /// <summary>filepath.Base.</summary>
    public static string Base(string path)
    {
        if (path == "")
        {
            return ".";
        }
        path = path.TrimEnd('/');
        if (path == "")
        {
            return "/";
        }
        int i = path.LastIndexOf('/');
        return i < 0 ? path : path[(i + 1)..];
    }

    /// <summary>filepath.Ext: the suffix from the last dot of the last name ("" for none).</summary>
    public static string Ext(string path)
    {
        for (int i = path.Length - 1; i >= 0 && path[i] != '/'; i--)
        {
            if (path[i] == '.')
            {
                return path[i..];
            }
        }
        return "";
    }

    /// <summary>filepath.Abs: path joined to the working directory unless it is absolute, cleaned.</summary>
    public static string Abs(string path) => Clean(path.StartsWith('/') ? path : Join(Directory.GetCurrentDirectory(), path));

    /// <summary>filepath.EvalSymlinks: path with every link in it followed, cleaned (Go's walkSymlinks on Unix). A
    /// relative path stays relative (to the working directory). It fails when a name of path is not there (lstat
    /// &lt;path&gt;: no such file or directory), a name before the last is not a folder (not a directory), or more than
    /// 255 links are followed.</summary>
    public static string EvalSymlinks(string path)
    {
        int volLen = path.StartsWith('/') ? 1 : 0;
        string vol = path[..volLen];
        string dest = vol;
        int linksWalked = 0;
        for (int start = volLen, end = volLen; start < path.Length; start = end)
        {
            while (start < path.Length && path[start] == '/')
            {
                start++;
            }
            end = start;
            while (end < path.Length && path[end] != '/')
            {
                end++;
            }
            if (end == start)
            {
                break;
            }
            string name = path[start..end];
            if (name == ".")
            {
                continue;
            }
            int r;
            if (name == "..")
            {
                // Back to the name before, unless there is none or it is a ".." kept.
                for (r = dest.Length - 1; r >= volLen; r--)
                {
                    if (dest[r] == '/')
                    {
                        break;
                    }
                }
                if (r < volLen || dest[(r + 1)..] == "..")
                {
                    if (dest.Length > volLen)
                    {
                        dest += "/";
                    }
                    dest += "..";
                }
                else
                {
                    dest = dest[..r];
                }
                continue;
            }
            if (dest.Length > 0 && dest[^1] != '/')
            {
                dest += "/";
            }
            dest += name;
            string? link;
            try
            {
                link = new FileInfo(dest).LinkTarget;
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException)
            {
                throw new GoError("lstat " + dest + ": " + syscall.ErrorText(e), e);
            }
            if (link is null)
            {
                bool dir = Directory.Exists(dest);
                if (!dir && !File.Exists(dest))
                {
                    throw new GoError("lstat " + dest + ": " + syscall.Text(syscall.ENOENT));
                }
                if (!dir && end < path.Length)
                {
                    throw new syscall.Errno(syscall.ENOTDIR);
                }
                continue;
            }
            if (++linksWalked > 255)
            {
                throw new GoError("EvalSymlinks: too many links");
            }
            path = link + path[end..];
            if (link.StartsWith('/'))
            {
                // A link to an absolute path: from the root again.
                dest = "/";
                end = 1;
                vol = "/";
                volLen = 1;
            }
            else
            {
                // A link to a relative path: in place of the last name of dest.
                for (r = dest.Length - 1; r >= volLen; r--)
                {
                    if (dest[r] == '/')
                    {
                        break;
                    }
                }
                dest = r < volLen ? vol : dest[..r];
                end = 0;
            }
        }
        return Clean(dest);
    }
}

/// <summary>Go's os: the environment.</summary>
public static class os
{
    /// <summary>os.LookupEnv: null when it is not set.</summary>
    public static string? LookupEnv(string name) => Environment.GetEnvironmentVariable(name);

    /// <summary>os.Getenv: "" when it is not set.</summary>
    public static string Getenv(string name) => Environment.GetEnvironmentVariable(name) ?? "";

    /// <summary>os.Setenv.</summary>
    public static void Setenv(string name, string value) => Environment.SetEnvironmentVariable(name, value);

    /// <summary>os.Unsetenv.</summary>
    public static void Unsetenv(string name) => Environment.SetEnvironmentVariable(name, null);
}

/// <summary>Go's unicode/utf8, and Go's reading of bytes as a string.</summary>
public static class utf8
{
    /// <summary>utf8.DecodeRune: the rune at the start of s, and its size; -1 (size 1) for a byte that starts none (Go's
    /// RuneError, 1): an invalid or cut sequence, an overlong one, a surrogate, or one above U+10FFFF.</summary>
    public static int DecodeRune(ReadOnlySpan<byte> s, out int size)
    {
        size = 1;
        if (s.IsEmpty)
        {
            return -1;
        }
        byte b0 = s[0];
        if (b0 < 0x80)
        {
            return b0;
        }
        int need, r, min;
        if (b0 is >= 0xC2 and <= 0xDF)
        {
            need = 1;
            r = b0 & 0x1F;
            min = 0x80;
        }
        else if (b0 is >= 0xE0 and <= 0xEF)
        {
            need = 2;
            r = b0 & 0x0F;
            min = 0x800;
        }
        else if (b0 is >= 0xF0 and <= 0xF4)
        {
            need = 3;
            r = b0 & 0x07;
            min = 0x10000;
        }
        else
        {
            return -1;
        }
        if (s.Length <= need)
        {
            return -1;
        }
        for (int k = 1; k <= need; k++)
        {
            byte b = s[k];
            if ((b & 0xC0) != 0x80)
            {
                return -1;
            }
            r = (r << 6) | (b & 0x3F);
        }
        if (r < min || r > 0x10FFFF || r is >= 0xD800 and <= 0xDFFF)
        {
            return -1;
        }
        size = need + 1;
        return r;
    }

    /// <summary>Bytes as a C# string, as Go reads a string as text (range, strings.ToValidUTF8 without merging): each
    /// byte that starts no rune is U+FFFD.</summary>
    public static string Decode(ReadOnlySpan<byte> s)
    {
        if (System.Text.Unicode.Utf8.IsValid(s))
        {
            return Encoding.UTF8.GetString(s);
        }
        var b = new StringBuilder(s.Length);
        for (int i = 0; i < s.Length;)
        {
            int r = DecodeRune(s[i..], out int size);
            if (r < 0)
            {
                b.Append('\uFFFD');
                i++;
                continue;
            }
            if (r < 0x10000)
            {
                b.Append((char)r);
            }
            else
            {
                b.Append(char.ConvertFromUtf32(r));
            }
            i += size;
        }
        return b.ToString();
    }

    /// <summary>A C# string's UTF-8, as Go holds it: an unpaired surrogate is U+FFFD (as Encoding.UTF8 writes it).</summary>
    public static byte[] Encode(string s) => Encoding.UTF8.GetBytes(s);

    /// <summary>The code point at s[i], moving i past it; an unpaired surrogate is U+FFFD.</summary>
    public static int CodePoint(string s, ref int i)
    {
        char c = s[i++];
        if (char.IsHighSurrogate(c) && i < s.Length && char.IsLowSurrogate(s[i]))
        {
            return char.ConvertToUtf32(c, s[i++]);
        }
        return char.IsSurrogate(c) ? 0xFFFD : c;
    }

    /// <summary>utf8.RuneCountInString of the string Go would hold: its code points.</summary>
    public static int RuneCountInString(string s)
    {
        int n = 0;
        for (int i = 0; i < s.Length;)
        {
            CodePoint(s, ref i);
            n++;
        }
        return n;
    }

    /// <summary>Go's comparison of strings (bytewise, as UTF-8), which orders by code point.</summary>
    public static readonly IComparer<string> Order = new ByteOrder();

    /// <summary>Go's a &lt; b, a == b, a &gt; b of two strings: -1, 0, 1.</summary>
    public static int Compare(string a, string b) => Order.Compare(a, b);

    sealed class ByteOrder : IComparer<string>
    {
        public int Compare(string? a, string? b)
        {
            if (ReferenceEquals(a, b))
            {
                return 0;
            }
            if (a is null)
            {
                return -1;
            }
            if (b is null)
            {
                return 1;
            }
            int i = 0, j = 0;
            while (i < a.Length && j < b.Length)
            {
                int x = CodePoint(a, ref i), y = CodePoint(b, ref j);
                if (x != y)
                {
                    return x < y ? -1 : 1;
                }
            }
            return (i < a.Length ? 1 : 0) - (j < b.Length ? 1 : 0);
        }
    }
}

/// <summary>Go's log/slog, as gasho-hub uses it.</summary>
public static class slog
{
    /// <summary>The levels of Go's log/slog.</summary>
    public enum Level
    {
        Debug = -4,
        Info = 0,
        Warn = 4,
        Error = 8,
    }

    /// <summary>What writes a logger's records: slog.Handler.</summary>
    public interface Handler
    {
        bool Enabled(Level level);

        void Handle(Level level, string message, IReadOnlyList<KeyValuePair<string, object?>> attrs);
    }

    /// <summary>slog.New.</summary>
    public static Logger New(Handler h) => new(h, []);

    /// <summary>*slog.Logger: With, and a message at a level with its attributes (key, value, key, value, ...).</summary>
    public sealed class Logger
    {
        readonly Handler h;
        readonly KeyValuePair<string, object?>[] attrs;

        internal Logger(Handler h, KeyValuePair<string, object?>[] attrs)
        {
            this.h = h;
            this.attrs = attrs;
        }

        public Logger With(params object?[] keyValues) => new(h, [.. attrs, .. Pairs(keyValues)]);

        public void Debug(string message, params object?[] keyValues) => Log(Level.Debug, message, keyValues);

        public void Info(string message, params object?[] keyValues) => Log(Level.Info, message, keyValues);

        public void Warn(string message, params object?[] keyValues) => Log(Level.Warn, message, keyValues);

        public void Error(string message, params object?[] keyValues) => Log(Level.Error, message, keyValues);

        public void Log(Level level, string message, params object?[] keyValues)
        {
            if (h.Enabled(level))
            {
                h.Handle(level, message, [.. attrs, .. Pairs(keyValues)]);
            }
        }

        /// <summary>The attributes of slog's key, value, ... arguments: a value without a key is !BADKEY's.</summary>
        static IEnumerable<KeyValuePair<string, object?>> Pairs(object?[] keyValues)
        {
            for (int i = 0; i < keyValues.Length; i++)
            {
                if (keyValues[i] is string k && i + 1 < keyValues.Length)
                {
                    yield return new(k, keyValues[++i]);
                }
                else
                {
                    yield return new("!BADKEY", keyValues[i]);
                }
            }
        }
    }
}

/// <summary>Go's fmt: %v of a value, as the Go gasho-hub's messages write one.</summary>
public static class fmt
{
    /// <summary>%v: an error's Message, true/false, numbers as strconv writes them, nil as &lt;nil&gt;.</summary>
    public static string V(object? v) => v switch
    {
        null => "<nil>",
        Exception e => e.Message,
        bool b => b ? "true" : "false",
        string s => s,
        double d => strconv.FormatFloatG(d),
        IFormattable f => f.ToString(null, CultureInfo.InvariantCulture),
        _ => v.ToString() ?? "",
    };
}
