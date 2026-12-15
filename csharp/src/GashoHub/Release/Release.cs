// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package release is the releases of gasho-hub as gasho.4rtofl.org/hub/ gives them (infra/install), for the update
// (package selfupdate): src/release.rs of the Rust gasho-hub, as gasho-daemon reads its own.
//
//	<base>/latest.json                       the latest release's manifest.json (404 while there are pre-releases only)
//	<base>/<version>/manifest.json           { version, gashoWeb?, platforms: { <machine>: { file, sha256, size } } }
//	<base>/<version>/<file>                  the tarball of a machine: a redirect to GitHub, which redirects again
//
// <base> is GASHO_HUB_RELEASES (install.ReleasesBase). A tarball is downloaded beside the versions, checked against its
// size and SHA-256 in the manifest, and unpacked; nothing is put in place before all of it is checked. They are read
// with net/http, as the Rust gasho-hub reads them with ureq rather than Laravel's client: a tarball is streamed to its
// file, not held in memory.
//
// go/internal/release/release.go.

namespace Gasho.Hub.Release;

using System.Formats.Tar;
using System.IO.Compression;
using System.Security.Cryptography;
using System.Text;
using Gasho.Hub.Json;
using Gasho.Hub.Latest;
using Gasho.Hub.Version;

public static partial class release
{
    /// <summary>How long downloading a tarball may take, redirects included.</summary>
    public static readonly TimeSpan DownloadTimeout = TimeSpan.FromMinutes(10);

    // jsonTimeout is how long reading a manifest may take.
    static readonly TimeSpan jsonTimeout = TimeSpan.FromSeconds(60);

    // jsonLimit: a manifest is a few hundred bytes; past this it is no manifest.
    const int jsonLimit = 1024 * 1024;

    // tarballLimit: a tarball is some tens of MB; a manifest that says more is not believed.
    const long tarballLimit = 1024 * 1024 * 1024;

    /// <summary>Go's http.DefaultClient: redirects followed (10 at most), no timeout of its own (each request has its
    /// own), the proxy of the environment.</summary>
    static readonly HttpClient client = new(new SocketsHttpHandler { AllowAutoRedirect = true, MaxAutomaticRedirections = 10, UseCookies = false })
    {
        Timeout = Timeout.InfiniteTimeSpan,
    };

    /// <summary>The tarball of a machine, as the manifest gives it.</summary>
    public record struct Asset
    {
        /// <summary>Its file name.</summary>
        public string File { get; set; }

        /// <summary>Its SHA-256, in hex.</summary>
        public string SHA256 { get; set; }

        /// <summary>Its size.</summary>
        public long Size { get; set; }
    }

    /// <summary>A release's manifest.json.</summary>
    public record struct Manifest
    {
        /// <summary>The release's version.</summary>
        public string Version { get; set; }

        /// <summary>The release serves no screen and moves to its own port, gasho-web taking 7740 (4rtofl/Gasho.Epic#4);
        /// an update to it from a version that serves the screen first gets gasho-web ready (package webrelease).
        /// </summary>
        public bool GashoWeb { get; set; }

        /// <summary>The tarball of each machine.</summary>
        public Dictionary<string, Asset> Platforms { get; set; }
    }

    static HttpRequestMessage request(string url)
    {
        var req = new HttpRequestMessage(HttpMethod.Get, url);
        req.Headers.TryAddWithoutValidation("User-Agent", "gasho-hub/" + version.Version);
        return req;
    }

    /// <summary>What GET url gave: the body, or null for 404.</summary>
    static async Task<string?> getText(string url, CancellationToken ct)
    {
        using var timeout = CancellationTokenSource.CreateLinkedTokenSource(ct);
        timeout.CancelAfter(jsonTimeout);
        try
        {
            using var req = request(url);
            using var res = await client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, timeout.Token).ConfigureAwait(false);
            switch ((int)res.StatusCode)
            {
                case 200:
                    break;
                case 404:
                    return null;
                default:
                    throw new GoError($"{url} を読めませんでした：HTTP {(int)res.StatusCode}");
            }
            byte[] body = await ReadLimited(res, jsonLimit + 1, timeout.Token).ConfigureAwait(false);
            if (body.Length > jsonLimit)
            {
                throw new GoError($"{url} を読めませんでした：大きすぎます");
            }
            return Encoding.UTF8.GetString(body);
        }
        catch (Exception e) when (e is not GoError && !ct.IsCancellationRequested)
        {
            throw new GoError($"{url} を読めませんでした：{NetError(e)}", e);
        }
    }

    /// <summary>The body of res, limit bytes at most (io.LimitReader).</summary>
    internal static async Task<byte[]> ReadLimited(HttpResponseMessage res, int limit, CancellationToken ct)
    {
        using var body = await res.Content.ReadAsStreamAsync(ct).ConfigureAwait(false);
        using var buffer = new MemoryStream();
        byte[] chunk = new byte[16 * 1024];
        while (buffer.Length < limit)
        {
            int n = await body.ReadAsync(chunk.AsMemory(0, (int)Math.Min(chunk.Length, limit - buffer.Length)), ct).ConfigureAwait(false);
            if (n == 0)
            {
                break;
            }
            buffer.Write(chunk, 0, n);
        }
        return buffer.ToArray();
    }

    /// <summary>What a request that failed says (%v of Go's error): a deadline of its own is Go's "context deadline
    /// exceeded"; a connection that could not be made says what its system said, as the end of Go's does ("connection
    /// refused"); anything else is .NET's message.</summary>
    internal static string NetError(Exception e)
    {
        if (e is OperationCanceledException)
        {
            return "context deadline exceeded";
        }
        for (Exception? x = e; x is not null; x = x.InnerException)
        {
            if (x is System.Net.Sockets.SocketException { Message.Length: > 0 } s)
            {
                return char.ToLowerInvariant(s.Message[0]) + s.Message[1..];
            }
        }
        return e.Message;
    }

    /// <summary>json.Unmarshal into a map[string]any: null for JSON's null; an error for what is no object.</summary>
    internal static Dictionary<string, object?>? UnmarshalObject(string text)
    {
        object? v = json.Unmarshal(text);
        return v switch
        {
            null => null,
            Dictionary<string, object?> m => m,
            _ => throw new json.Error($"json: cannot unmarshal {kindOf(v)} into Go value of type map[string]interface {{}}"),
        };
    }

    static string kindOf(object v) => v switch
    {
        string => "string",
        bool => "bool",
        List<object?> => "array",
        _ => "number",
    };

    /// <summary>Reads a manifest.json. want, when not "", is the version it must say.</summary>
    public static Manifest ParseManifest(string text, string want)
    {
        Dictionary<string, object?>? v;
        try
        {
            v = UnmarshalObject(text);
        }
        catch (json.Error e)
        {
            throw new GoError($"manifest.json が JSON ではありません：{e.Message}", e);
        }
        string said = v?.GetValueOrDefault("version") as string ?? "";
        if (!latest.IsVersion(said))
        {
            throw errors.New("manifest.json に版がありません。");
        }
        if (want != "" && said != want)
        {
            throw new GoError($"manifest.json の版が {want} ではなく {said} でした。");
        }
        var m = new Manifest { Version = said, Platforms = [] };
        if (v!.TryGetValue("gashoWeb", out object? g) && g is not null)
        {
            if (g is not bool b)
            {
                throw errors.New("manifest.json の gashoWeb の書き方が正しくありません。");
            }
            m.GashoWeb = b;
        }
        var platforms = v.GetValueOrDefault("platforms") as Dictionary<string, object?>;
        var names = platforms?.Keys.ToList() ?? [];
        names.Sort(json.KeyOrder);
        foreach (string name in names)
        {
            var p = platforms![name] as Dictionary<string, object?>;
            string file = p?.GetValueOrDefault("file") as string ?? "";
            string sha = p?.GetValueOrDefault("sha256") as string ?? "";
            object? sizeValue = p?.GetValueOrDefault("size");
            // The file is a name in the release's folder: part of a URL and of a path.
            bool plain = file != "" && !file.StartsWith('.');
            for (int i = 0; plain && i < file.Length; i++)
            {
                char c = file[i];
                plain = c is >= 'a' and <= 'z' or >= 'A' and <= 'Z' or >= '0' and <= '9' or '.' or '-' or '_';
            }
            bool hexOK = sha.Length == 64;
            for (int i = 0; hexOK && i < sha.Length; i++)
            {
                char c = sha[i];
                hexOK = c is >= '0' and <= '9' or >= 'a' and <= 'f';
            }
            bool whole = sizeValue is double size && size == Math.Truncate(size) && size > 0 && size <= tarballLimit;
            if (!plain || !hexOK || !whole)
            {
                throw new GoError($"manifest.json の {name} の書き方が正しくありません。");
            }
            m.Platforms[name] = new Asset { File = file, SHA256 = sha, Size = (long)(double)sizeValue! };
        }
        return m;
    }

    /// <summary>The latest release's version (&lt;base&gt;/latest.json), or "" when no release is the latest yet
    /// (pre-releases only).</summary>
    public static async Task<string> LatestVersion(string @base, CancellationToken ct)
    {
        string url = @base + "/latest.json";
        string? text = await getText(url, ct).ConfigureAwait(false);
        if (text is null)
        {
            return "";
        }
        return manifestAt(url, text, "").Version;
    }

    /// <summary>The latest release's manifest (&lt;base&gt;/latest.json); null when no release is the latest yet (404:
    /// pre-releases only, or none).</summary>
    public static async Task<Manifest?> FetchLatest(string @base, CancellationToken ct)
    {
        string url = @base + "/latest.json";
        string? text = await getText(url, ct).ConfigureAwait(false);
        if (text is null)
        {
            return null;
        }
        return manifestAt(url, text, "");
    }

    /// <summary>The manifest of version (&lt;base&gt;/&lt;version&gt;/manifest.json).</summary>
    public static async Task<Manifest> FetchManifest(string @base, string version, CancellationToken ct)
    {
        string url = @base + "/" + version + "/manifest.json";
        string text = await getText(url, ct).ConfigureAwait(false)
            ?? throw new GoError($"Gasho サーバー {version} のリリースがありません（{url} が 404）。");
        return manifestAt(url, text, version);
    }

    static Manifest manifestAt(string url, string text, string want)
    {
        try
        {
            return ParseManifest(text, want);
        }
        catch (GoError e)
        {
            throw new GoError($"{url}: {e.Message}", e);
        }
    }

    /// <summary>The URL of a release's tarball.</summary>
    public static string AssetURL(string @base, string version, Asset a) => @base + "/" + version + "/" + a.File;

    /// <summary>Downloads url into to (a new file), following redirects, and checks it against the asset's size and
    /// SHA-256. A download that is cut off, longer or shorter, or whose SHA-256 differs fails; the caller removes to.
    /// </summary>
    public static async Task Download(string url, Asset a, string to, CancellationToken ct)
    {
        GoError failed(object e, Exception? inner = null) =>
            inner is null ? new GoError($"{url} を取れませんでした：{fmt.V(e)}") : new GoError($"{url} を取れませんでした：{fmt.V(e)}", inner);
        using var timeout = CancellationTokenSource.CreateLinkedTokenSource(ct);
        timeout.CancelAfter(DownloadTimeout);
        HttpResponseMessage res;
        try
        {
            using var req = request(url);
            // The bytes as the release has them: the SHA-256 is theirs.
            req.Headers.TryAddWithoutValidation("Accept-Encoding", "identity");
            res = await client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, timeout.Token).ConfigureAwait(false);
        }
        catch (Exception e) when (!ct.IsCancellationRequested)
        {
            throw failed(NetError(e), e);
        }
        using (res)
        {
            if ((int)res.StatusCode == 404)
            {
                throw new GoError($"{url} がありません（404）。");
            }
            if ((int)res.StatusCode != 200)
            {
                throw failed($"HTTP {(int)res.StatusCode}");
            }
            FileStream file;
            try
            {
                file = CreateFile(to, FileMode.CreateNew, FileMode644);
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException)
            {
                throw new GoError($"{to}: {PathError(e)}", e);
            }
            using var hash = IncrementalHash.CreateHash(HashAlgorithmName.SHA256);
            long got = 0;
            using (file)
            {
                Stream body;
                try
                {
                    body = await res.Content.ReadAsStreamAsync(timeout.Token).ConfigureAwait(false);
                }
                catch (Exception e) when (!ct.IsCancellationRequested)
                {
                    throw failed($"途中で切れました（{got} バイト）：{NetError(e)}", e);
                }
                using (body)
                {
                    byte[] buf = new byte[64 * 1024];
                    while (true)
                    {
                        int n;
                        try
                        {
                            n = await body.ReadAsync(buf.AsMemory(0, (int)Math.Min(buf.Length, a.Size + 1 - got)), timeout.Token).ConfigureAwait(false);
                        }
                        catch (Exception e) when (!ct.IsCancellationRequested)
                        {
                            throw failed($"途中で切れました（{got} バイト）：{NetError(e)}", e);
                        }
                        if (n == 0)
                        {
                            break;
                        }
                        got += n;
                        if (got > a.Size)
                        {
                            throw new GoError($"{url} が manifest.json の大きさ（{a.Size} バイト）より大きいので、やめました。");
                        }
                        hash.AppendData(buf, 0, n);
                        try
                        {
                            await file.WriteAsync(buf.AsMemory(0, n), timeout.Token).ConfigureAwait(false);
                        }
                        catch (IOException e)
                        {
                            throw new GoError($"{to}: {PathError(e)}", e);
                        }
                    }
                }
                try
                {
                    await file.FlushAsync(timeout.Token).ConfigureAwait(false);
                }
                catch (IOException e)
                {
                    throw new GoError($"{to}: {PathError(e)}", e);
                }
            }
            if (got != a.Size)
            {
                throw new GoError($"{url} の大きさが {got} バイトで、manifest.json の {a.Size} バイトと合いません。");
            }
            string sum = Convert.ToHexStringLower(hash.GetHashAndReset());
            if (sum != a.SHA256)
            {
                throw new GoError($"{url} の SHA-256 が manifest.json と合いません（{sum}、manifest.json は {a.SHA256}）。");
            }
        }
    }

    /// <summary>What a file's error says without its path (Go's *os.PathError's Err).</summary>
    internal static string PathError(Exception e) => syscall.ErrorText(e);

    /// <summary>Unpacks a release's tarball (gzipped) into into, an empty folder: its folders, files (with their mode)
    /// and links. An entry that would land outside it (an absolute path, "..", a link that leads out), one already
    /// there, and any other kind of entry are refused.</summary>
    public static void Unpack(string tarball, string into)
    {
        GoError failed(object e, Exception? inner = null) =>
            inner is null ? new GoError($"{tarball} を展開できませんでした：{fmt.V(e)}") : new GoError($"{tarball} を展開できませんでした：{fmt.V(e)}", inner);
        FileStream f;
        try
        {
            f = File.OpenRead(tarball);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw new GoError($"{tarball}: {PathError(e)}", e);
        }
        using (f)
        {
            using var gz = new GZipStream(new BufferedStream(f), CompressionMode.Decompress);
            using var r = new TarReader(gz);
            while (true)
            {
                TarEntry? h;
                try
                {
                    h = r.GetNextEntry();
                }
                catch (Exception e) when (e is InvalidDataException or IOException or FormatException)
                {
                    throw failed(e, e);
                }
                if (h is null)
                {
                    return;
                }
                string name = filepath.Clean(h.Name);
                if (name == ".")
                {
                    continue;
                }
                if (name.StartsWith('/') || name == ".." || name.StartsWith("../", StringComparison.Ordinal))
                {
                    throw failed($"{h.Name} は展開先の外を指しています");
                }
                string target = filepath.Join(into, name);
                try
                {
                    // Through no link the archive made: each folder above it is a real folder inside.
                    insideFolders(into, name);
                }
                catch (Exception e) when (e is GoError or IOException or UnauthorizedAccessException)
                {
                    throw failed(e, e);
                }
                try
                {
                    switch (h.EntryType)
                    {
                        case TarEntryType.Directory:
                            MkdirAll(target);
                            break;
                        case TarEntryType.RegularFile or TarEntryType.V7RegularFile:
                            MkdirAll(filepath.Dir(target));
                            using (var output = CreateFile(target, FileMode.CreateNew, h.Mode & (UnixFileMode)0b111_111_111))
                            {
                                h.DataStream?.CopyTo(output);
                            }
                            break;
                        case TarEntryType.SymbolicLink:
                            string link = filepath.Clean(filepath.Join(filepath.Dir(name), h.LinkName));
                            if (h.LinkName.StartsWith('/') || link == ".." || link.StartsWith("../", StringComparison.Ordinal))
                            {
                                throw failed($"{h.Name} のリンクの先が展開先の外です");
                            }
                            MkdirAll(filepath.Dir(target));
                            File.CreateSymbolicLink(target, h.LinkName);
                            break;
                        default:
                            throw failed($"{h.Name} はファイルでもフォルダーでもありません");
                    }
                }
                catch (Exception e) when (e is IOException or UnauthorizedAccessException or InvalidDataException)
                {
                    throw failed(e, e);
                }
            }
        }
    }

    // os.MkdirAll's 0o755.
    const UnixFileMode dirMode = UnixFileMode.UserRead | UnixFileMode.UserWrite | UnixFileMode.UserExecute |
        UnixFileMode.GroupRead | UnixFileMode.GroupExecute | UnixFileMode.OtherRead | UnixFileMode.OtherExecute;

    /// <summary>0o644: a file as os.WriteFile and os.Create make it.</summary>
    internal const UnixFileMode FileMode644 = UnixFileMode.UserRead | UnixFileMode.UserWrite | UnixFileMode.GroupRead | UnixFileMode.OtherRead;

    /// <summary>os.MkdirAll(dir, 0o755) (the mode before the umask, on Unix).</summary>
    internal static void MkdirAll(string dir)
    {
        if (OperatingSystem.IsWindows())
        {
            Directory.CreateDirectory(dir);
            return;
        }
        Directory.CreateDirectory(dir, dirMode);
    }

    /// <summary>os.OpenFile(file, O_WRONLY|O_CREATE and O_EXCL (FileMode.CreateNew) or O_TRUNC (FileMode.Create),
    /// perm).</summary>
    internal static FileStream CreateFile(string file, FileMode mode, UnixFileMode perm)
    {
        var options = new FileStreamOptions { Mode = mode, Access = FileAccess.Write };
        if (!OperatingSystem.IsWindows())
        {
            options.UnixCreateMode = perm;
        }
        return new FileStream(file, options);
    }

    /// <summary>Checks that the folders above name in into are no links.</summary>
    static void insideFolders(string into, string name)
    {
        string dir = into;
        foreach (string p in filepath.Dir(name).Split('/'))
        {
            if (p == ".")
            {
                continue;
            }
            dir = filepath.Join(dir, p);
            var info = new FileInfo(dir);
            if (info.LinkTarget is not null)
            {
                throw new GoError($"{name} はリンクの中を指しています");
            }
            if (!info.Exists && !Directory.Exists(dir))
            {
                return;
            }
        }
    }
}
