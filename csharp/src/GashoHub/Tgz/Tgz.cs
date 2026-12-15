// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package tgz reads a plugin's release file (<id>-<version>.tgz: the files of its dist/, as a gzip'd tar) without
// unpacking anything that must not be: tar.ts of the TypeScript gasho-hub (4rtofl/Gasho.Legacy 3cbef57;
// docs/plugins.md, 安全) and src/tar.rs of the Rust one. An archive with an absolute path, "..", a link, or anything but
// files and folders is refused as a whole, and so is one bigger than the limits. Nothing is written here; the caller
// writes the files it gets back.
//
// go/internal/tgz/tgz.go. The gzip member is read as Go's compress/gzip reads it (gunzip): its header and its trailer
// here, its deflate data by .NET's DeflateDecoder.

namespace Gasho.Hub.Tgz;

using System.Buffers;
using System.Buffers.Binary;
using System.IO.Compression;
using System.Text;

public static partial class tgz
{
    const int block = 512;

    /// <summary>What a .tgz may hold.</summary>
    public record struct Limits
    {
        /// <summary>The files' bytes, in all.</summary>
        public long MaxBytes { get; set; }

        /// <summary>The files, at most.</summary>
        public int MaxFiles { get; set; }
    }

    /// <summary>A file of an archive: its path, relative and "/"-separated, and its bytes.</summary>
    public record struct File
    {
        /// <summary>Relative and "/"-separated.</summary>
        public string Path { get; set; }

        /// <summary>Its bytes.</summary>
        public byte[] Data { get; set; }
    }

    /// <summary>The files and folders of an archive, in its order.</summary>
    public record struct Archive
    {
        public Archive()
        {
        }

        /// <summary>The files.</summary>
        public List<File> Files { get; set; } = [];

        /// <summary>The folders.</summary>
        public List<string> Dirs { get; set; } = [];
    }

    /// <summary>String::from_utf8_lossy, as Go's strings.ToValidUTF8 writes it: each run of bytes that are not UTF-8
    /// becomes one U+FFFD.</summary>
    static string lossy(ReadOnlySpan<byte> b)
    {
        if (System.Text.Unicode.Utf8.IsValid(b))
        {
            return Encoding.UTF8.GetString(b);
        }
        var s = new StringBuilder(b.Length);
        bool invalid = false;
        for (int i = 0; i < b.Length;)
        {
            int r = utf8.DecodeRune(b[i..], out int size);
            if (r < 0)
            {
                i++;
                if (!invalid)
                {
                    invalid = true;
                    s.Append('�');
                }
                continue;
            }
            invalid = false;
            s.Append(Encoding.UTF8.GetString(b.Slice(i, size)));
            i += size;
        }
        return s.ToString();
    }

    /// <summary>A NUL-terminated string field of a header.</summary>
    static string field(ReadOnlySpan<byte> h, int start, int length)
    {
        var raw = h.Slice(start, length);
        int i = raw.IndexOf((byte)0);
        if (i >= 0)
        {
            raw = raw[..i];
        }
        return lossy(raw);
    }

    /// <summary>An octal number field of a header: null when it is not one, the largest number for base 256 (refused as
    /// too big anyway).</summary>
    static ulong? octal(ReadOnlySpan<byte> h, int start, int length)
    {
        if ((h[start] & 0x80) != 0)
        {
            return ulong.MaxValue;
        }
        string text = strings.TrimSpace(field(h, start, length));
        ulong n = 0;
        foreach (char c in text)
        {
            if (c is < '0' or > '7')
            {
                return null;
            }
            if (n > ulong.MaxValue >> 3)
            {
                return null;
            }
            n = n << 3 | (uint)(c - '0');
        }
        return n;
    }

    static bool checksumOK(ReadOnlySpan<byte> h)
    {
        ulong? want = octal(h, 148, 8);
        ulong sum = 0;
        for (int i = 0; i < h.Length; i++)
        {
            sum += i is >= 148 and < 156 ? 0x20u : h[i];
        }
        return want == sum;
    }

    const string broken = "アーカイブが壊れています。";

    /// <summary>strconv.ParseUint(s, 10, 64): null for what is not a number of digits that fits.</summary>
    static ulong? parseUint(ReadOnlySpan<char> s)
    {
        if (s.IsEmpty)
        {
            return null;
        }
        ulong n = 0;
        foreach (char c in s)
        {
            if (c is < '0' or > '9')
            {
                return null;
            }
            ulong d = (ulong)(c - '0');
            if (n > (ulong.MaxValue - d) / 10)
            {
                return null;
            }
            n = n * 10 + d;
        }
        return n;
    }

    /// <summary>The records of a pax extended header ("&lt;length&gt; &lt;key&gt;=&lt;value&gt;\n").</summary>
    static List<(string Key, string Value)> paxRecords(ReadOnlySpan<byte> data)
    {
        var output = new List<(string, string)>();
        int i = 0;
        while (i < data.Length)
        {
            int sp = data[i..].IndexOf((byte)' ');
            if (sp < 0)
            {
                break;
            }
            int space = i + sp;
            ulong? length = parseUint(Encoding.Latin1.GetString(data[i..space]));
            if (length is not { } n || n == 0 || n > (ulong)data.Length)
            {
                throw new GoError(broken);
            }
            int end = i + (int)n;
            if (end > data.Length || space + 1 > end - 1)
            {
                throw new GoError(broken);
            }
            string r = lossy(data[(space + 1)..(end - 1)]);
            int eq = r.IndexOf('=');
            if (eq > 0)
            {
                output.Add((r[..eq], r[(eq + 1)..]));
            }
            i = end;
        }
        return output;
    }

    /// <summary>A string's length in UTF-16 units, as JavaScript counts it.</summary>
    static int jsLen(string s) => s.Length;

    /// <summary>JavaScript's slice(0, n): the first n UTF-16 units (a pair cut in two is dropped).</summary>
    static string jsSlice(string s, int n)
    {
        if (n >= s.Length)
        {
            return s;
        }
        if (n > 0 && char.IsHighSurrogate(s[n - 1]) && char.IsLowSurrogate(s[n]))
        {
            n--;
        }
        return s[..Math.Max(n, 0)];
    }

    /// <summary>A path of the archive as a relative path ("./web.js" is "web.js"); "" for the archive's top folder
    /// itself; null for one that must not be unpacked (absolute, with "..", or otherwise odd).</summary>
    public static string? EntryPath(string raw)
    {
        string p = raw;
        while (p.StartsWith("./", StringComparison.Ordinal))
        {
            p = p[2..];
        }
        p = strings.TrimSuffix(p, "/");
        if (p is "" or ".")
        {
            return "";
        }
        if (p.StartsWith('/') || strings.ContainsAny(p, "\\\0") || jsLen(p) > 300)
        {
            return null;
        }
        foreach (var s in p.Split('/'))
        {
            if (s is "" or "." or "..")
            {
                return null;
            }
        }
        return p;
    }

    /// <summary>The files and folders of a .tgz; the error (in words for the plugins screen) says why it is refused.
    /// </summary>
    public static Archive Read(byte[] gz, Limits limits)
    {
        GoError tooBig() => new($"展開すると大きすぎます（{limits.MaxBytes / 1024 / 1024}MB まで）。");
        // Headers and padding take at most 1 KB per entry on top of the files.
        long maxOut = limits.MaxBytes + ((long)limits.MaxFiles + 16) * 2 * block + 64 * 1024;
        byte[] tar = gunzip(gz, maxOut + 1) ?? throw new GoError("gzip のファイルとして読めません。");
        if (tar.Length > maxOut)
        {
            throw tooBig();
        }
        var output = new Archive();
        var seen = new HashSet<string>(StringComparer.Ordinal);
        ulong total = 0;
        // A pax header ("x") or a GNU long name ("L") names the entry after it.
        string nextPath = "";
        bool hasNextPath = false;
        ulong nextSize = 0;
        bool nextSizeBad = false, hasNextSize = false;
        bool ended = false;
        int offset = 0;
        while (offset + block <= tar.Length)
        {
            var h = tar.AsSpan(offset, block);
            if (!h.ContainsAnyExcept((byte)0))
            {
                ended = true;
                break;
            }
            if (!checksumOK(h))
            {
                throw new GoError("アーカイブが壊れています（ヘッダーの検査に合いません）。");
            }
            byte kind = h[156];
            ulong? size = octal(h, 124, 12);
            if (hasNextSize && kind is (byte)'0' or 0)
            {
                size = nextSizeBad ? null : nextSize;
            }
            if (size is not { } n)
            {
                throw new GoError("アーカイブが壊れています（大きさが読めません）。");
            }
            if (n > (ulong)limits.MaxBytes)
            {
                throw tooBig();
            }
            int start = offset + block;
            long end = start + (long)n;
            if (end > tar.Length)
            {
                throw new GoError("アーカイブが途中で切れています。");
            }
            var data = tar.AsSpan(start, (int)n);
            offset = start + ((int)n + block - 1) / block * block;

            switch (kind)
            {
                case (byte)'x':
                    foreach (var (key, value) in paxRecords(data))
                    {
                        switch (key)
                        {
                            case "path":
                                (nextPath, hasNextPath) = (value, true);
                                break;
                            case "size":
                                ulong? v = parseUint(value);
                                (nextSize, nextSizeBad, hasNextSize) = (v ?? 0, v is null, true);
                                break;
                        }
                    }
                    continue;
                case (byte)'g':
                    // A pax global header: comments and the like.
                    continue;
                case (byte)'L':
                    (nextPath, hasNextPath) = (lossy(data).TrimEnd('\0'), true);
                    continue;
            }
            string name = nextPath;
            if (!hasNextPath)
            {
                string prefix = "";
                if (field(h, 257, 6).StartsWith("ustar", StringComparison.Ordinal))
                {
                    prefix = field(h, 345, 155);
                }
                name = field(h, 0, 100);
                if (prefix != "")
                {
                    name = prefix + "/" + name;
                }
            }
            (nextPath, hasNextPath) = ("", false);
            (nextSize, nextSizeBad, hasNextSize) = (0, false, false);
            string rel = EntryPath(name) ?? throw new GoError($"展開できないパスがあります（{jsSlice(name, 100)}）。");
            if (kind == '5')
            {
                if (rel != "" && seen.Add(rel))
                {
                    output.Dirs.Add(rel);
                }
                continue;
            }
            if (kind is not ((byte)'0' or 0))
            {
                string what = kind is (byte)'1' or (byte)'2' ? "リンク" : "ふつうのファイルとフォルダーでないもの";
                throw new GoError($"アーカイブに{what}があります（{jsSlice(name, 100)}）。");
            }
            if (rel == "")
            {
                throw new GoError("アーカイブのファイルの名前が空です。");
            }
            if (!seen.Add(rel))
            {
                throw new GoError($"同じパスが2回あります（{rel}）。");
            }
            total += n;
            if (total > (ulong)limits.MaxBytes)
            {
                throw tooBig();
            }
            if (output.Files.Count >= limits.MaxFiles)
            {
                throw new GoError($"ファイルが多すぎます（{limits.MaxFiles}個まで）。");
            }
            output.Files.Add(new File { Path = rel, Data = data.ToArray() });
        }
        if (!ended && output.Files.Count == 0 && output.Dirs.Count == 0)
        {
            throw new GoError("tar のファイルとして読めません。");
        }
        // A file cannot also be a folder ("a" and "a/b").
        var files = new HashSet<string>(StringComparer.Ordinal);
        foreach (var f in output.Files)
        {
            files.Add(f.Path);
        }
        foreach (var p in output.Files.Select(f => f.Path).Concat(output.Dirs))
        {
            for (int i = p.IndexOf('/'); i >= 0; i = p.IndexOf('/', i + 1))
            {
                string parent = p[..i];
                if (files.Contains(parent))
                {
                    throw new GoError($"ファイルとフォルダーが同じ名前です（{parent}）。");
                }
            }
        }
        foreach (var d in output.Dirs)
        {
            if (files.Contains(d))
            {
                throw new GoError($"ファイルとフォルダーが同じ名前です（{d}）。");
            }
        }
        return output;
    }

    /// <summary>What io.ReadAll(io.LimitReader(r, limit)) reads of a gzip reader of Go (gzip.NewReader, Multistream
    /// false): the first member only, up to limit bytes; null where Go's gives an error (a header that is not gzip's, a
    /// member cut short or broken, a checksum or size that does not match).</summary>
    static byte[]? gunzip(byte[] gz, long limit)
    {
        int pos = gzipHeader(gz);
        if (pos < 0)
        {
            return null;
        }
        int max = (int)Math.Min(limit, Array.MaxLength);
        var output = new byte[Math.Min(max, Math.Max(64 * 1024, (gz.Length - pos) * 4L))];
        int written = 0;
#if NET11_0_OR_GREATER
        using var d = new DeflateDecoder();
        while (true)
        {
            var status = d.Decompress(gz.AsSpan(pos), output.AsSpan(written), out int consumed, out int wrote);
            pos += consumed;
            written += wrote;
            if (status == OperationStatus.Done)
            {
                break;
            }
            if (status != OperationStatus.DestinationTooSmall)
            {
                // NeedMoreData: the member is cut short (io.ErrUnexpectedEOF); InvalidData: it is broken.
                return null;
            }
            if (written == max)
            {
                // As much as is read: what follows is not looked at.
                return output;
            }
            Array.Resize(ref output, (int)Math.Min(max, output.Length * 2L));
        }
        // The trailer: the CRC-32 and the size (mod 2^32) of what the member holds.
        if (gz.Length - pos < 8)
        {
            return null;
        }
        if (BinaryPrimitives.ReadUInt32LittleEndian(gz.AsSpan(pos)) != crc32(output.AsSpan(0, written)) ||
            BinaryPrimitives.ReadUInt32LittleEndian(gz.AsSpan(pos + 4)) != (uint)written)
        {
            return null;
        }
#else
        // .NET 10 (a build to compare with, Gasho.Hub#205) has no DeflateDecoder: DeflateStream does not tell where the
        // deflate data ends, so the trailer is not checked.
        try
        {
            using var z = new DeflateStream(new MemoryStream(gz, pos, gz.Length - pos), CompressionMode.Decompress);
            while (true)
            {
                if (written == output.Length)
                {
                    if (written == max)
                    {
                        return output;
                    }
                    Array.Resize(ref output, (int)Math.Min(max, output.Length * 2L));
                }
                int n = z.Read(output, written, output.Length - written);
                if (n == 0)
                {
                    break;
                }
                written += n;
            }
        }
        catch (InvalidDataException)
        {
            return null;
        }
#endif
        return output.AsSpan(0, written).ToArray();
    }

    /// <summary>Reads a gzip member's header as Go's gzip.Reader does (readHeader): where its deflate data starts, or -1
    /// for an error (io.EOF for nothing at all, gzip.ErrHeader, or one cut short).</summary>
    static int gzipHeader(ReadOnlySpan<byte> gz)
    {
        const byte flagHdrCrc = 1 << 1, flagExtra = 1 << 2, flagName = 1 << 3, flagComment = 1 << 4;
        if (gz.Length < 10 || gz[0] != 0x1f || gz[1] != 0x8b || gz[2] != 8)
        {
            return -1;
        }
        byte flg = gz[3];
        int i = 10;
        if ((flg & flagExtra) != 0)
        {
            if (gz.Length - i < 2)
            {
                return -1;
            }
            i += 2 + BinaryPrimitives.ReadUInt16LittleEndian(gz[i..]);
            if (i > gz.Length)
            {
                return -1;
            }
        }
        foreach (byte flag in (ReadOnlySpan<byte>)[flagName, flagComment])
        {
            if ((flg & flag) == 0)
            {
                continue;
            }
            // A string of at most 511 bytes and its NUL (Go reads it into a buffer of 512).
            int nul = gz[i..].IndexOf((byte)0);
            if (nul < 0 || nul >= 512)
            {
                return -1;
            }
            i += nul + 1;
        }
        if ((flg & flagHdrCrc) != 0)
        {
            if (gz.Length - i < 2 || BinaryPrimitives.ReadUInt16LittleEndian(gz[i..]) != (ushort)crc32(gz[..i]))
            {
                return -1;
            }
            i += 2;
        }
        return i;
    }

    static readonly uint[] crcTable = makeCrcTable();

    static uint[] makeCrcTable()
    {
        var t = new uint[256];
        for (uint n = 0; n < 256; n++)
        {
            uint c = n;
            for (int k = 0; k < 8; k++)
            {
                c = (c & 1) != 0 ? 0xEDB88320 ^ (c >> 1) : c >> 1;
            }
            t[n] = c;
        }
        return t;
    }

    /// <summary>crc32.ChecksumIEEE.</summary>
    static uint crc32(ReadOnlySpan<byte> data)
    {
        uint c = 0xFFFFFFFF;
        foreach (byte b in data)
        {
            c = crcTable[(c ^ b) & 0xFF] ^ (c >> 8);
        }
        return ~c;
    }
}
