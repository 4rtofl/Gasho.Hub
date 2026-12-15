// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package catalog is the catalog of plugins: catalog.ts of the TypeScript gasho-hub (4rtofl/Gasho.Legacy 3cbef57) and
// src/catalog.rs of the Rust one. It is catalog.json of the release "catalog" of GashoPlugins (GASHO_PLUGIN_REPO),
// read with gh (GASHO_GH_BIN), logged in on the Gasho server's machine.
//
// The relay shows the catalog (snapshot.catalog, plugin.catalog) and reads it again (at the start, every 6 hours, and
// when a browser asks). A plugin is added or updated from it with Find (its entry) and Fetch (its release file,
// checked against the entry); package plugins installs what Fetch gives (install_release of the Rust gasho-hub, which
// needs the plugins' checks).
//
// go/internal/catalog/catalog.go is this file.

namespace Gasho.Hub.Catalog;

using System.ComponentModel;
using System.Diagnostics;
using System.Security.Cryptography;
using System.Text;
using System.Threading.Channels;
using Gasho.Hub.Auth;
using Gasho.Hub.HubLog;
using Gasho.Hub.Json;

public static partial class catalog
{
    /// <summary>The repository of the catalog when GASHO_PLUGIN_REPO is not set.</summary>
    public const string DefaultPluginRepo = "4rtofl/GashoPlugins";

    const string catalogRelease = "catalog";

    /// <summary>CATALOG_MAX_AGE_MS: a browser's plugin.catalog.get reads the catalog again when it was read longer ago
    /// than this; it is read every ReadEvery anyway.</summary>
    public const long MaxAgeMs = 10 * 60_000;

    /// <summary>How often the timer reads the catalog again (timers.rs's catalog timer).</summary>
    public static readonly TimeSpan ReadEvery = TimeSpan.FromHours(6);

    const long retryAfterMs = 60_000;

    static readonly TimeSpan catalogTimeout = TimeSpan.FromSeconds(30);

    const long catalogMaxBytes = 1024 * 1024;

    /// <summary>A plugin's file, at most (unpacked, it may hold 20 MB).</summary>
    public const long MaxDownloadBytes = 20 * 1024 * 1024 + 1024 * 1024;

    const int maxPlugins = 500;

    /// <summary>How long a plugin's file may take to download.</summary>
    public static readonly TimeSpan DownloadTimeout = TimeSpan.FromSeconds(120);

    const int maxGenres = 50;

    /// <summary>What GhProblem says of a release that is not there.</summary>
    public const string ReleaseNotFound = "リリースが見つかりません。";

    /// <summary>GASHO_PLUGIN_REPO, or DefaultPluginRepo when it is unset or empty (src/serve.rs).</summary>
    public static string RepoFromEnv() => os.Getenv("GASHO_PLUGIN_REPO") is { Length: > 0 } r ? r : DefaultPluginRepo;

    /// <summary>GASHO_GH_BIN, or "gh" when it is unset or empty (src/serve.rs).</summary>
    public static string GhFromEnv() => os.Getenv("GASHO_GH_BIN") is { Length: > 0 } g ? g : "gh";

    internal static bool isRepo(string s)
    {
        static bool ok(string p)
        {
            if (p == "")
            {
                return false;
            }
            foreach (char c in p)
            {
                if (!isAlnum(c) && c != '_' && c != '.' && c != '-')
                {
                    return false;
                }
            }
            return true;
        }
        var (a, b, found) = strings.Cut(s, "/");
        return found && ok(a) && ok(b);
    }

    static bool isAlnum(char c) => c is >= '0' and <= '9' or >= 'a' and <= 'z' or >= 'A' and <= 'Z';

    static bool isDigits(string s)
    {
        foreach (char c in s)
        {
            if (c is < '0' or > '9')
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>`^[a-z][a-z0-9-]{1,31}$`: a plugin's id, and a genre's.</summary>
    public static bool IsID(string s)
    {
        if (s.Length < 2 || s.Length > 32 || s[0] is < 'a' or > 'z')
        {
            return false;
        }
        for (int i = 1; i < s.Length; i++)
        {
            if (s[i] is not (>= 'a' and <= 'z' or >= '0' and <= '9' or '-'))
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>`^\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?$`.</summary>
    public static bool IsVersion(string s)
    {
        string core = s, rest = "";
        bool hasRest = false;
        int i = s.AsSpan().IndexOfAny('-', '+');
        if (i >= 0)
        {
            (core, rest, hasRest) = (s[..i], s[(i + 1)..], true);
        }
        string[] parts = core.Split('.');
        if (parts.Length != 3)
        {
            return false;
        }
        foreach (string p in parts)
        {
            if (p == "" || !isDigits(p))
            {
                return false;
            }
        }
        if (!hasRest)
        {
            return true;
        }
        if (rest == "")
        {
            return false;
        }
        foreach (char c in rest)
        {
            if (!isAlnum(c) && c != '.' && c != '-')
            {
                return false;
            }
        }
        return true;
    }

    // ---- gh ----

    /// <summary>How gh failed: what Node's execFile would have said. Message is GhProblem's.</summary>
    public class GhError() : GoError("")
    {
        /// <summary>gh is not there.</summary>
        public bool NotFound { get; set; }

        /// <summary>It did not end in time.</summary>
        public bool TimedOut { get; set; }

        /// <summary>How it failed, with Stderr, when neither (Go's field Message).</summary>
        public string ExecMessage { get; set; } = "";

        /// <summary>What it wrote to standard error.</summary>
        public string Stderr { get; set; } = "";

        /// <summary>GhProblem(this).</summary>
        public override string Message => GhProblem(this);
    }

    /// <summary>exec.LookPath: the program file is, found in PATH when it names no folder; null when it is not there
    /// (exec.ErrNotFound).</summary>
    static string? lookPath(string file, out string? dot)
    {
        dot = null;
        if (file.Contains('/', StringComparison.Ordinal))
        {
            return file;
        }
        foreach (string entry in os.Getenv("PATH").Split(':'))
        {
            string dir = entry == "" ? "." : entry;
            string path = filepath.Join(dir, file);
            if (Directory.Exists(path) || !Path.Exists(path))
            {
                continue;
            }
            try
            {
                syscall.Access(path, 1);
            }
            catch (syscall.Errno)
            {
                continue;
            }
            if (!path.StartsWith('/'))
            {
                // Go does not run a program found relative to the working directory (exec.ErrDot).
                dot = $"exec: \"{file}\": cannot run executable found relative to current directory";
            }
            return path;
        }
        return null;
    }

    /// <summary>Runs bin with args, never asking anything; null when it succeeds.</summary>
    static async Task<GhError?> gh(string bin, string[] args, TimeSpan timeout, CancellationToken ct)
    {
        using var deadline = CancellationTokenSource.CreateLinkedTokenSource(ct);
        deadline.CancelAfter(timeout);
        if (lookPath(bin, out string? dot) is not { } path)
        {
            return new GhError { NotFound = true };
        }
        if (dot is not null)
        {
            return new GhError { ExecMessage = dot };
        }
        var start = new ProcessStartInfo(path)
        {
            UseShellExecute = false,
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            RedirectStandardError = true,
        };
        foreach (string a in args)
        {
            start.ArgumentList.Add(a);
        }
        start.Environment["GH_PROMPT_DISABLED"] = "1";
        start.Environment["GH_NO_UPDATE_NOTIFIER"] = "1";
        start.Environment["NO_COLOR"] = "1";
        Process p;
        try
        {
            p = Process.Start(start)!;
        }
        catch (Win32Exception e)
        {
            if (e.NativeErrorCode == syscall.ENOENT)
            {
                return new GhError { NotFound = true };
            }
            return new GhError { ExecMessage = $"fork/exec {bin}: {syscall.Text(e.NativeErrorCode)}" };
        }
        using (p)
        {
            // Nothing to read (os.DevNull), and what it writes to standard output is not kept.
            p.StandardInput.Close();
            var stderr = new MemoryStream();
            var reading = Task.WhenAll(
                p.StandardError.BaseStream.CopyToAsync(stderr, CancellationToken.None),
                p.StandardOutput.BaseStream.CopyToAsync(Stream.Null, CancellationToken.None));
            try
            {
                await p.WaitForExitAsync(deadline.Token);
                await reading.WaitAsync(deadline.Token);
            }
            catch (OperationCanceledException)
            {
                try
                {
                    p.Kill();
                }
                catch (InvalidOperationException)
                {
                }
                await p.WaitForExitAsync(CancellationToken.None);
                return new GhError { TimedOut = true };
            }
            if (p.ExitCode == 0)
            {
                return null;
            }
            string said = toValidUTF8(stderr.ToArray());
            string command = string.Join(' ', [bin, .. args]);
            return new GhError { ExecMessage = $"Command failed: {command}\n{said}", Stderr = said };
        }
    }

    /// <summary>strings.ToValidUTF8(s, "�"): each run of bytes that are not UTF-8 as one U+FFFD.</summary>
    static string toValidUTF8(ReadOnlySpan<byte> s)
    {
        var b = new StringBuilder(s.Length);
        bool invalid = false;
        for (int i = 0; i < s.Length;)
        {
            int r = utf8.DecodeRune(s[i..], out int size);
            if (r < 0)
            {
                if (!invalid)
                {
                    b.Append('�');
                }
                invalid = true;
                i++;
                continue;
            }
            invalid = false;
            b.Append(char.ConvertFromUtf32(r));
            i += size;
        }
        return b.ToString();
    }

    /// <summary>What went wrong with gh, in words for the plugins screen.</summary>
    public static string GhProblem(GhError e)
    {
        if (e.NotFound)
        {
            return "gh が見つかりません。Gasho サーバーのマシンに GitHub CLI を入れて、ログインしてください（GASHO_GH_BIN）。";
        }
        if (e.TimedOut)
        {
            return "gh が時間内に終わりませんでした。";
        }
        string said = strings.TrimSpace(e.Stderr);
        if (said == "")
        {
            said = e.ExecMessage;
        }
        string lower = strings.ToLower(said);
        if (lower.Contains("release not found", StringComparison.Ordinal))
        {
            return ReleaseNotFound;
        }
        foreach (string s in (string[])["no asset to download", "no assets to download", "no asset match", "no assets match"])
        {
            if (lower.Contains(s, StringComparison.Ordinal))
            {
                return "リリースにファイルがありません。";
            }
        }
        if (lower.Contains("gh auth login", StringComparison.Ordinal) || lower.Contains("not logged in", StringComparison.Ordinal) ||
            lower.Contains("authentication", StringComparison.Ordinal))
        {
            return "Gasho サーバーのマシンの gh が GitHub にログインしていません（gh auth login）。";
        }
        string[] lines = said.Split('\n');
        for (int i = lines.Length - 1; i >= 0; i--)
        {
            if (lines[i] != "")
            {
                return takeChars(lines[i], 300);
            }
        }
        return "gh が失敗しました。";
    }

    /// <summary>Makes a folder of its own under the temporary folder, as mkdtemp makes it ("&lt;prefix&gt;XXXXXX").
    /// </summary>
    static string mkdtemp(string prefix)
    {
        try
        {
            return Directory.CreateTempSubdirectory(prefix).FullName;
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw new GoError($"mkdir {filepath.Join(Path.GetTempPath(), prefix)}: {syscall.ErrorText(e)}", e);
        }
    }

    /// <summary>Fetches one file of a release of repo, to memory, with gh (bin). The error is said for the plugins
    /// screen.</summary>
    public static async Task<byte[]> Download(string bin, string repo, string release, string file, TimeSpan timeout, long maxBytes, CancellationToken ct)
    {
        string dir = mkdtemp("gasho-catalog-");
        try
        {
            string output = filepath.Join(dir, "download");
            string[] args = ["release", "download", release, "--repo", repo, "--pattern", file, "--output", output];
            if (await gh(bin, args, timeout, ct) is { } e)
            {
                throw errors.New(GhProblem(e));
            }
            if (!System.IO.File.Exists(output))
            {
                throw errors.New($"リリース {release} に {file} がありません。");
            }
            if (new FileInfo(output).Length > maxBytes)
            {
                throw errors.New($"{file} が大きすぎます。");
            }
            try
            {
                return System.IO.File.ReadAllBytes(output);
            }
            catch (Exception x) when (x is IOException or UnauthorizedAccessException)
            {
                throw new GoError($"open {output}: {syscall.ErrorText(x)}", x);
            }
        }
        finally
        {
            try
            {
                Directory.Delete(dir, recursive: true);
            }
            catch (Exception x) when (x is IOException or UnauthorizedAccessException)
            {
            }
        }
    }

    // ---- catalog.json ----

    /// <summary>One plugin of the catalog, checked.</summary>
    public record struct Entry : json.Marshaler
    {
        public Entry()
        {
        }

        /// <summary>json: id.</summary>
        public string ID { get; set; } = "";

        /// <summary>json: name.</summary>
        public string Name { get; set; } = "";

        /// <summary>json: version.</summary>
        public string Version { get; set; } = "";

        /// <summary>The plugin API it is written for (json: api).</summary>
        public string API { get; set; } = "";

        /// <summary>Whether it has a daemon part (json: daemon).</summary>
        public bool Daemon { get; set; }

        /// <summary>The release of the repository its file is in (json: release).</summary>
        public string Release { get; set; } = "";

        /// <summary>Its release file (json: file).</summary>
        public string File { get; set; } = "";

        /// <summary>The SHA-256 of its file, in hex (json: sha256).</summary>
        public string SHA256 { get; set; } = "";

        /// <summary>The size of its file (json: size).</summary>
        public long Size { get; set; }

        /// <summary>json: description, left out when "".</summary>
        public string Description { get; set; } = "";

        /// <summary>The id of its genre (json: genre, left out when "").</summary>
        public string Genre { get; set; } = "";

        /// <summary>The permissions it asks for (json: permissions, left out when empty).</summary>
        public List<string>? Permissions { get; set; }

        /// <summary>Its fields in Go's order, as json.Marshal writes them.</summary>
        public readonly byte[] MarshalJSON()
        {
            var o = new jsonObject();
            o.Field("id", ID);
            o.Field("name", Name);
            o.Field("version", Version);
            o.Field("api", API);
            o.Field("daemon", Daemon);
            o.Field("release", Release);
            o.Field("file", File);
            o.Field("sha256", SHA256);
            o.Field("size", Size);
            if (!string.IsNullOrEmpty(Description))
            {
                o.Field("description", Description);
            }
            if (!string.IsNullOrEmpty(Genre))
            {
                o.Field("genre", Genre);
            }
            if (Permissions is { Count: > 0 })
            {
                o.Field("permissions", Permissions);
            }
            return o.Done();
        }
    }

    /// <summary>A genre of the catalog.</summary>
    public record struct Genre : json.Marshaler
    {
        public Genre()
        {
        }

        /// <summary>json: id.</summary>
        public string ID { get; set; } = "";

        /// <summary>json: name.</summary>
        public string Name { get; set; } = "";

        public readonly byte[] MarshalJSON()
        {
            var o = new jsonObject();
            o.Field("id", ID);
            o.Field("name", Name);
            return o.Done();
        }
    }

    /// <summary>A JSON object written field by field, each value as json.Marshal writes it.</summary>
    sealed class jsonObject
    {
        readonly ByteWriter w = new(256);

        public void Field(string key, object? value)
        {
            w.Write(w.Length == 0 ? (byte)'{' : (byte)',');
            w.Write(json.Marshal(key));
            w.Write((byte)':');
            w.Write(json.Marshal(value));
        }

        public byte[] Done()
        {
            if (w.Length == 0)
            {
                w.Write((byte)'{');
            }
            w.Write((byte)'}');
            return w.ToArray();
        }
    }

    /// <summary>What a catalog.json gives: its plugins (sorted by id), its genres (in its order), the time it says it
    /// was made, and what was left out of it.</summary>
    public record struct Parsed
    {
        public Parsed()
        {
        }

        /// <summary>Its plugins, sorted by id.</summary>
        public List<Entry> Plugins { get; set; } = [];

        /// <summary>Its genres, in its order.</summary>
        public List<Genre> Genres { get; set; } = [];

        /// <summary>The time it says it was made.</summary>
        public string UpdatedAt { get; set; } = "";

        /// <summary>What was left out of it.</summary>
        public List<string> Skipped { get; set; } = [];
    }

    /// <summary>The first n code points of s.</summary>
    static string takeChars(string s, int n)
    {
        int i = 0;
        for (int k = 0; k < n; k++)
        {
            if (i >= s.Length)
            {
                return s;
            }
            utf8.CodePoint(s, ref i);
        }
        return s[..i];
    }

    /// <summary>A value as String(v) of JavaScript says it in a message, as the Rust gasho-hub writes it.</summary>
    static string shown(object? v, bool present)
    {
        if (!present)
        {
            return "undefined";
        }
        return v switch
        {
            string x => x,
            null => "null",
            List<object?> => "",
            Dictionary<string, object?> => "[object Object]",
            json.Number x => x.ToString(),
            bool x => x ? "true" : "false",
            _ => fmt.V(v),
        };
    }

    /// <summary>A value as serde_json's to_string writes it, for a value that is not a string.</summary>
    static string jsonText(object? v) => Encoding.UTF8.GetString(json.Marshal(v));

    static string? text(Dictionary<string, object?> p, string key) => p.GetValueOrDefault(key) as string;

    /// <summary>A plugin of catalog.json, checked; throws why it is left out.</summary>
    static Entry entryOf(object? v)
    {
        if (v is not Dictionary<string, object?> p)
        {
            throw errors.New("an entry that is not an object");
        }
        if (text(p, "id") is not { } id || !IsID(id))
        {
            bool present = p.TryGetValue("id", out object? raw);
            throw errors.New($"a bad id ({takeChars(shown(raw, present), 40)})");
        }
        if (text(p, "name") is not { } name || strings.TrimSpace(name) == "" || name.Length > 40)
        {
            throw errors.New($"{id}: a bad name");
        }
        if (text(p, "version") is not { } version || !IsVersion(version))
        {
            throw errors.New($"{id}: a bad version");
        }
        string api = text(p, "api") ?? "";
        var (x, y, found) = strings.Cut(api, ".");
        if (!found || x == "" || y == "" || !isDigits(x + y))
        {
            throw errors.New($"{id}: a bad api");
        }
        string release = $"{id}-v{version}";
        string file = $"{id}-{version}.tgz";
        if ((text(p, "release") ?? "") != release || (text(p, "file") ?? "") != file)
        {
            throw errors.New($"{id}: a release or file not named after its version");
        }
        string sha = text(p, "sha256") ?? "";
        if (sha.Length != 64 || sha.Trim("0123456789abcdef".ToCharArray()) != "")
        {
            throw errors.New($"{id}: a bad sha256");
        }
        if (p.GetValueOrDefault("size") is not json.Number n || n.Float64() is not { } size || size != Math.Truncate(size) || size <= 0 || size > MaxDownloadBytes)
        {
            throw errors.New($"{id}: a bad size");
        }
        var e = new Entry
        {
            ID = id,
            Name = strings.TrimSpace(name),
            Version = version,
            API = api,
            Daemon = p.GetValueOrDefault("daemon") is true,
            Release = release,
            File = file,
            SHA256 = sha,
            Size = (long)size,
        };
        if (text(p, "description") is { } d)
        {
            e.Description = takeChars(strings.TrimSpace(d), 300);
        }
        if (text(p, "genre") is { } g && IsID(g))
        {
            e.Genre = g;
        }
        if (p.GetValueOrDefault("permissions") is List<object?> perms)
        {
            foreach (object? item in perms)
            {
                if (item is string s && s != "" && s.Length <= 40 && e.Permissions?.Contains(s) != true)
                {
                    (e.Permissions ??= []).Add(s);
                }
            }
        }
        return e;
    }

    /// <summary>An object of keys and values read: a key written twice has its last value (map[string]any).</summary>
    static object mapOf(List<KeyValuePair<string, object?>> pairs)
    {
        var m = new Dictionary<string, object?>(pairs.Count, StringComparer.Ordinal);
        foreach (var (k, v) in pairs)
        {
            m[k] = v;
        }
        return m;
    }

    /// <summary>Reads catalog.json: its plugins, its genres, and what was left out (Parsed). It fails when it is not
    /// JSON, or not of the form of a catalog.</summary>
    public static Parsed Parse(byte[] data)
    {
        object? raw;
        try
        {
            raw = json.DecodeFirst(data, mapOf, out bool more);
            if (more)
            {
                throw new json.Error("more");
            }
        }
        catch (json.Error)
        {
            throw errors.New("catalog.json を JSON として読めません。");
        }
        return ParseValue(raw);
    }

    /// <summary>Parse of a catalog.json already read (with numbers as json.Number, objects as Dictionary&lt;string,
    /// object?&gt;).</summary>
    public static Parsed ParseValue(object? raw)
    {
        var obj = raw as Dictionary<string, object?>;
        if (obj?.GetValueOrDefault("plugins") is not List<object?> list)
        {
            throw errors.New("catalog.json の形が正しくありません。");
        }
        var output = new Parsed();
        var plugins = new List<Entry>();
        for (int i = 0; i < list.Count && i < maxPlugins; i++)
        {
            Entry e;
            try
            {
                e = entryOf(list[i]);
            }
            catch (GoError err)
            {
                output.Skipped.Add(err.Message);
                continue;
            }
            if (!plugins.Exists(x => x.ID == e.ID))
            {
                plugins.Add(e);
            }
        }
        output.Plugins = [.. plugins.OrderBy(e => e.ID, utf8.Order)];
        if (obj.GetValueOrDefault("genres") is List<object?> gs)
        {
            for (int i = 0; i < gs.Count && i < maxGenres; i++)
            {
                object? g = gs[i];
                var gm = g as Dictionary<string, object?>;
                if (gm?.GetValueOrDefault("id") is not string id || !IsID(id))
                {
                    string s;
                    if (gm is not null)
                    {
                        bool present = gm.TryGetValue("id", out object? rawID);
                        s = rawID is string x ? x : present ? jsonText(rawID) : "undefined";
                    }
                    else
                    {
                        s = g is string x ? x : jsonText(g);
                    }
                    output.Skipped.Add($"a bad genre ({takeChars(s, 40)})");
                    continue;
                }
                if (gm.GetValueOrDefault("name") is not string name || strings.TrimSpace(name) == "" || name.Length > 40)
                {
                    output.Skipped.Add($"genre {id}: a bad name");
                    continue;
                }
                if (!output.Genres.Exists(x => x.ID == id))
                {
                    output.Genres.Add(new Genre { ID = id, Name = strings.TrimSpace(name) });
                }
            }
        }
        if (obj.GetValueOrDefault("updatedAt") is string { Length: > 0 } u)
        {
            output.UpdatedAt = takeChars(u, 40);
        }
        return output;
    }

    // ---- the source ----

    /// <summary>The catalog as browsers get it (snapshot.catalog, plugin.catalog).</summary>
    public record struct State : json.Marshaler
    {
        public State()
        {
        }

        /// <summary>json: repo.</summary>
        public string Repo { get; set; } = "";

        /// <summary>When it was last read (Unix ms; json: checkedAt, left out when 0).</summary>
        public long CheckedAt { get; set; }

        /// <summary>The time the catalog says it was made (json: updatedAt, left out when "").</summary>
        public string UpdatedAt { get; set; } = "";

        /// <summary>json: plugins.</summary>
        public List<Entry> Plugins { get; set; } = [];

        /// <summary>json: genres, left out when empty.</summary>
        public List<Genre>? Genres { get; set; }

        /// <summary>Whether it is being read (json: loading, left out when false).</summary>
        public bool Loading { get; set; }

        /// <summary>Why it could not be read (json: error, left out when "").</summary>
        public string Error { get; set; } = "";

        /// <summary>Its fields in Go's order, as json.Marshal writes them.</summary>
        public readonly byte[] MarshalJSON()
        {
            var o = new jsonObject();
            o.Field("repo", Repo);
            if (CheckedAt != 0)
            {
                o.Field("checkedAt", CheckedAt);
            }
            if (!string.IsNullOrEmpty(UpdatedAt))
            {
                o.Field("updatedAt", UpdatedAt);
            }
            o.Field("plugins", Plugins);
            if (Genres is { Count: > 0 })
            {
                o.Field("genres", Genres);
            }
            if (Loading)
            {
                o.Field("loading", true);
            }
            if (!string.IsNullOrEmpty(Error))
            {
                o.Field("error", Error);
            }
            return o.Done();
        }
    }

    /// <summary>The catalog as last read. Subscribe hears whenever it is read again, starts being read, or fails to be.
    /// </summary>
    public sealed class Source
    {
        readonly string repo;
        readonly string gh;
        readonly Lock mu = new();
        State state;
        long triedAt;
        readonly HashSet<Channel<bool>> watchers = [];

        /// <summary>Held while the catalog is read; a reading asked for meanwhile waits for it instead.</summary>
        readonly SemaphoreSlim reading = new(1, 1);

        internal Source(string repo, string bin)
        {
            this.repo = repo;
            gh = bin;
            state = new State { Repo = repo, Plugins = [] };
            if (!isRepo(repo))
            {
                state.Error = $"GASHO_PLUGIN_REPO（{repo}）は owner/name の形で書いてください。";
            }
        }

        /// <summary>The repository the catalog is read from.</summary>
        public string Repo() => repo;

        /// <summary>The gh the catalog is read with.</summary>
        public string Gh() => gh;

        /// <summary>The catalog as last read.</summary>
        public State State()
        {
            lock (mu)
            {
                var st = state;
                st.Plugins = [.. st.Plugins];
                st.Genres = st.Genres is null ? null : [.. st.Genres];
                return st;
            }
        }

        /// <summary>The catalog as last read, in JSON: snapshot.catalog.</summary>
        public json.RawMessage Get() => new(json.Marshal(State()));

        /// <summary>A plugin of the catalog as last read; null for none.</summary>
        public Entry? Find(string id)
        {
            lock (mu)
            {
                int i = state.Plugins.FindIndex(e => e.ID == id);
                return i < 0 ? null : state.Plugins[i];
            }
        }

        /// <summary>A plugin's release file, checked against its entry in the catalog: its size and SHA-256. The error is
        /// said for the plugins screen.</summary>
        public async Task<byte[]> Fetch(Entry e, CancellationToken ct)
        {
            byte[] data;
            try
            {
                data = await Download(gh, repo, e.Release, e.File, DownloadTimeout, MaxDownloadBytes, ct);
            }
            catch (GoError err) when (err.Message == ReleaseNotFound)
            {
                throw errors.New($"リリース {e.Release} が見つかりません。カタログを読み直してください。");
            }
            if (data.Length != e.Size || Convert.ToHexStringLower(SHA256.HashData(data)) != e.SHA256)
            {
                throw errors.New($"{e.File} がカタログと合いません（大きさか SHA-256 が違います）。");
            }
            return data;
        }

        /// <summary>Gives a channel that gets a value whenever the catalog changes (changes close together are one), and
        /// the function that stops it.</summary>
        public (ChannelReader<bool> Changed, Action Stop) Subscribe()
        {
            var ch = Channel.CreateBounded<bool>(new BoundedChannelOptions(1) { FullMode = BoundedChannelFullMode.DropWrite });
            lock (mu)
            {
                watchers.Add(ch);
            }
            return (ch.Reader, () =>
            {
                lock (mu)
                {
                    watchers.Remove(ch);
                }
            });
        }

        void set(State next)
        {
            lock (mu)
            {
                state = next;
                foreach (var ch in watchers)
                {
                    ch.Writer.TryWrite(true);
                }
            }
        }

        /// <summary>Reads the catalog now, in its own task; the timer reads it again every ReadEvery.</summary>
        public void Start(CancellationToken ct) => _ = Task.Run(() => Read(0, ct), CancellationToken.None);

        /// <summary>Reads the catalog again, unless it was read less than maxAgeMs ago (or, after a failure, tried less
        /// than a minute ago); a reading under way is waited for instead.</summary>
        public async Task Read(long maxAgeMs, CancellationToken ct)
        {
            if (!reading.Wait(0))
            {
                // Joins the reading under way.
                try
                {
                    await reading.WaitAsync(ct);
                    reading.Release();
                }
                catch (OperationCanceledException)
                {
                }
                return;
            }
            try
            {
                if (!isRepo(repo))
                {
                    return;
                }
                long now = auth.NowMs();
                lock (mu)
                {
                    long wait = maxAgeMs;
                    if (state.Error != "")
                    {
                        wait = Math.Min(maxAgeMs, retryAfterMs);
                    }
                    if (wait > 0 && now - triedAt < wait)
                    {
                        return;
                    }
                    triedAt = now;
                }
                var loading = State();
                loading.Loading = true;
                set(loading);
                State next;
                try
                {
                    next = await fetchCatalog(ct);
                }
                catch (GoError err)
                {
                    string said = err.Message;
                    if (said == ReleaseNotFound)
                    {
                        said = $"{repo} にカタログ（リリース catalog）がまだありません。";
                    }
                    hublog.Log($"cannot read the plugin catalog of {repo}: {said}");
                    next = State();
                    next.Loading = false;
                    next.Error = said;
                }
                set(next);
            }
            finally
            {
                reading.Release();
            }
        }

        async Task<State> fetchCatalog(CancellationToken ct)
        {
            byte[] data = await Download(gh, repo, catalogRelease, "catalog.json", catalogTimeout, catalogMaxBytes, ct);
            var parsed = Parse(data);
            if (parsed.Skipped.Count > 0)
            {
                hublog.Log($"plugin catalog of {repo}: left out {string.Join("; ", parsed.Skipped)}");
            }
            return new State { Repo = repo, CheckedAt = auth.NowMs(), UpdatedAt = parsed.UpdatedAt, Plugins = parsed.Plugins, Genres = parsed.Genres };
        }
    }

    /// <summary>The catalog of repo (owner/name), read with gh (the program bin).</summary>
    public static Source New(string repo, string bin) => new(repo, bin);

    /// <summary>New with GASHO_PLUGIN_REPO and GASHO_GH_BIN.</summary>
    public static Source FromEnv() => New(RepoFromEnv(), GhFromEnv());
}
