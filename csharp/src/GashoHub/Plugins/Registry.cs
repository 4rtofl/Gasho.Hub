// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The plugins installed (the plugins folder) and their checked versions (the cache): go/internal/plugins/registry.go.
// The folders are watched with FileSystemWatcher, in place of fsnotify: one for each folder Go's watches with what is
// under it, and one for the plugins folder itself.

namespace Gasho.Hub.Plugins;

using System.Collections.Concurrent;
using System.Security.Cryptography;
using System.Threading.Channels;
using Gasho.Hub.Auth;
using Gasho.Hub.HubLog;
using Gasho.Hub.Json;

public static partial class plugins
{
    /// <summary>A plugin's files, at most.</summary>
    public const int MaxFiles = 500;

    /// <summary>A plugin's files together, at most.</summary>
    public const long MaxBytes = 20 * 1024 * 1024;

    /// <summary>The versions kept per plugin in the cache.</summary>
    internal const int keepVersions = 5;

    /// <summary>A build writes several files in a row: the folders are read again this long after the last change.
    /// </summary>
    static readonly TimeSpan settle = TimeSpan.FromMilliseconds(300);

    /// <summary>How often the links in the plugins folder are read, for a link pointed elsewhere (what fsnotify does not
    /// say on macOS: kqueue watches what a link points at, not the link).</summary>
    static readonly TimeSpan linkPoll = TimeSpan.FromSeconds(2);

    /// <summary>A version of a plugin that passed the checks.</summary>
    public sealed class Revision
    {
        /// <summary>The first 16 hex digits of the SHA-256 of its files.</summary>
        public string Hash { get; set; } = "";

        /// <summary>Its manifest.</summary>
        public Object? Manifest { get; set; }

        /// <summary>Its copy in the cache.</summary>
        public string Dir { get; set; } = "";
    }

    /// <summary>A plugin folder, as the registry last read it.</summary>
    public record struct Entry
    {
        public Entry()
        {
        }

        /// <summary>The plugin's id.</summary>
        public string ID { get; set; } = "";

        /// <summary>A link to a folder being developed.</summary>
        public bool Dev { get; set; }

        /// <summary>The version in use: null when no version of it passed the checks.</summary>
        public Revision? Revision { get; set; }

        /// <summary>Why the folder (or its newest files) cannot be used.</summary>
        public string Error { get; set; } = "";

        /// <summary>The name of the plugin e: its manifest's, or its id when no version of it passed the checks
        /// (write.go).</summary>
        public readonly string Name()
        {
            if (Revision is null)
            {
                return ID;
            }
            if (Revision.Manifest?.Get("name") is (string s, true))
            {
                return s;
            }
            return ID;
        }

        internal readonly bool same(Entry o)
        {
            if (ID != o.ID || Dev != o.Dev || (Error ?? "") != (o.Error ?? "") || (Revision is null) != (o.Revision is null))
            {
                return false;
            }
            // A manifest is made from the files (whose hash it is) and the folder's name (the id).
            return Revision is null || (Revision.Hash == o.Revision!.Hash && Revision.Dir == o.Revision.Dir);
        }
    }

    // ---- the file system, as Go's os says it ----

    // The errnos Node.js's words are written for (nodeError).
    const int EPERM = 1, ENOENT = 2, EIO = 5, EACCES = 13, ENOTDIR = 20, EISDIR = 21, EMFILE = 24;

    static int ELOOP => OperatingSystem.IsMacOS() ? 62 : 40;

    /// <summary>Says whether e is an error of the file system, as .NET throws one.</summary>
    internal static bool isFsError(Exception e) => e is IOException or UnauthorizedAccessException;

    /// <summary>The errno of an error of the file system, as .NET says it on Unix (as syscall.ErrorText reads it);
    /// null when it says none.</summary>
    static int? errnoOf(Exception e) => e switch
    {
        syscall.Errno x => x.Code,
        FileNotFoundException or DirectoryNotFoundException => ENOENT,
        UnauthorizedAccessException { InnerException: IOException { HResult: > 0 and < 4096 } inner } => inner.HResult,
        UnauthorizedAccessException => EACCES,
        IOException { HResult: > 0 and < 4096 } io => io.HResult,
        _ => null,
    };

    /// <summary>An error of the file system as Go's *os.PathError says it ("open /x: permission denied").</summary>
    internal static GoError pathError(string op, string path, Exception e) =>
        new($"{op} {path}: {syscall.ErrorText(e)}", e);

    /// <summary>An error of the file system as Node.js says it ("ENOENT: no such file or directory, scandir '...'"); Go's
    /// words (op) for an errno Node's are not written for.</summary>
    static string nodeError(Exception e, string syscallName, string op, string path)
    {
        string? code = errnoOf(e) switch
        {
            EPERM => "EPERM",
            ENOENT => "ENOENT",
            EIO => "EIO",
            EACCES => "EACCES",
            ENOTDIR => "ENOTDIR",
            EISDIR => "EISDIR",
            EMFILE => "EMFILE",
            { } n when n == ELOOP => "ELOOP",
            _ => null,
        };
        string? text = code switch
        {
            "EPERM" => "operation not permitted",
            "ENOENT" => "no such file or directory",
            "EIO" => "i/o error",
            "EACCES" => "permission denied",
            "ENOTDIR" => "not a directory",
            "EISDIR" => "illegal operation on a directory",
            "EMFILE" => "too many open files",
            "ELOOP" => "too many symbolic links encountered",
            _ => null,
        };
        if (code is null)
        {
            return pathError(op, path, e).Message;
        }
        return $"{code}: {text}, {syscallName} '{path}'";
    }

    enum kind
    {
        file,
        dir,
        link,
    }

    /// <summary>An entry of a folder, as os.ReadDir gives it: a link is a link, whatever it points at. What is neither a
    /// folder nor a link is a file (.NET does not tell a FIFO, a socket or a device from one).</summary>
    readonly record struct dirEntry(string Name, kind Kind);

    static readonly EnumerationOptions allEntries = new()
    {
        AttributesToSkip = 0,
        IgnoreInaccessible = false,
        RecurseSubdirectories = false,
        ReturnSpecialDirectories = false,
        MatchType = MatchType.Simple,
    };

    /// <summary>os.ReadDir: the entries of dir, sorted by name. Throws what .NET throws.</summary>
    static List<dirEntry> readDir(string dir)
    {
        var list = new List<dirEntry>();
        foreach (var info in new DirectoryInfo(dir).EnumerateFileSystemInfos("*", allEntries))
        {
            var k = (info.Attributes & FileAttributes.ReparsePoint) != 0 ? kind.link : info is DirectoryInfo ? kind.dir : kind.file;
            list.Add(new(info.Name, k));
        }
        list.Sort((a, b) => utf8.Compare(a.Name, b.Name));
        return list;
    }

    /// <summary>os.Lstat: whether there is something at path, without following a link at its end, and whether it is a
    /// link or a folder; null when there is nothing (or it cannot be seen).</summary>
    static (bool Link, bool Dir)? lstat(string path)
    {
        try
        {
            var a = System.IO.File.GetAttributes(path);
            bool link = (a & FileAttributes.ReparsePoint) != 0;
            return (link, !link && (a & FileAttributes.Directory) != 0);
        }
        catch (Exception e) when (isFsError(e))
        {
            return null;
        }
    }

    /// <summary>A file's time of change, in Unix ms (as Node's mtimeMs).</summary>
    static double mtimeMs(string path) => (System.IO.File.GetLastWriteTimeUtc(path) - DateTime.UnixEpoch).Ticks / 1e4;

    /// <summary>os.MkdirAll(path, 0o755).</summary>
    internal static void mkdirAll(string path)
    {
        try
        {
            if (OperatingSystem.IsWindows())
            {
                Directory.CreateDirectory(path);
            }
            else
            {
                Directory.CreateDirectory(path, mode755);
            }
        }
        catch (Exception e) when (isFsError(e))
        {
            throw pathError("mkdir", path, e);
        }
    }

    const UnixFileMode mode755 = UnixFileMode.UserRead | UnixFileMode.UserWrite | UnixFileMode.UserExecute |
        UnixFileMode.GroupRead | UnixFileMode.GroupExecute | UnixFileMode.OtherRead | UnixFileMode.OtherExecute;

    const UnixFileMode mode644 = UnixFileMode.UserRead | UnixFileMode.UserWrite | UnixFileMode.GroupRead | UnixFileMode.OtherRead;

    /// <summary>os.WriteFile(path, data, 0o644).</summary>
    internal static void writeFile(string path, byte[] data)
    {
        try
        {
            var options = new FileStreamOptions { Mode = FileMode.Create, Access = FileAccess.Write, Share = FileShare.ReadWrite | FileShare.Delete };
            if (!OperatingSystem.IsWindows())
            {
                options.UnixCreateMode = mode644;
            }
            using var f = new FileStream(path, options);
            f.Write(data);
        }
        catch (Exception e) when (isFsError(e))
        {
            throw pathError("open", path, e);
        }
    }

    /// <summary>os.Rename: what is at from (a folder, a file or a link, which is moved, not what it points at) is moved
    /// to to.</summary>
    internal static void rename(string from, string to)
    {
        try
        {
            // Both are rename(2): Directory.Move for a folder or a link to one (the link is moved), File.Move for the rest
            // (a file, a link to one, or a link that leads nowhere).
            if (Directory.Exists(from))
            {
                Directory.Move(from, to);
            }
            else
            {
                System.IO.File.Move(from, to);
            }
        }
        catch (Exception e) when (isFsError(e))
        {
            throw new GoError($"rename {from} {to}: {syscall.ErrorText(e)}", e);
        }
    }

    /// <summary>os.RemoveAll: path and what is under it (a link is removed, not what it points at); nothing there is no
    /// error.</summary>
    internal static void removeAll(string path)
    {
        try
        {
            switch (lstat(path))
            {
                case null:
                    return;
                case { Dir: true }:
                    Directory.Delete(path, recursive: true);
                    return;
                default:
                    System.IO.File.Delete(path);
                    return;
            }
        }
        catch (Exception e) when (isFsError(e))
        {
            throw pathError("unlinkat", path, e);
        }
    }

    /// <summary>filepath.EvalSymlinks, then filepath.Abs: the folder a path is, with no link in it; null when that
    /// cannot be told (a link that leads nowhere).</summary>
    static string? realPath(string path)
    {
        try
        {
            return filepath.Abs(filepath.EvalSymlinks(path));
        }
        catch (Exception e) when (e is GoError || isFsError(e))
        {
            return null;
        }
    }

    // ---- reading a plugin folder ----

    /// <summary>The files of a folder, relative to it, sorted, with their sizes; links inside it are left out.</summary>
    static List<(string Rel, long Size)> filesOf(string root)
    {
        var output = new List<(string Rel, long Size)>();
        long total = 0;
        void walk(string dir, string prefix)
        {
            List<dirEntry> list;
            try
            {
                list = readDir(dir);
            }
            catch (Exception e) when (isFsError(e))
            {
                throw errors.New(nodeError(e, "scandir", "open", dir));
            }
            foreach (var d in list)
            {
                string rel = prefix == "" ? d.Name : prefix + "/" + d.Name;
                string path = filepath.Join(dir, d.Name);
                if (d.Kind == kind.dir)
                {
                    walk(path, rel);
                }
                else if (d.Kind == kind.file)
                {
                    long size;
                    try
                    {
                        size = new FileInfo(path).Length;
                    }
                    catch (Exception e) when (isFsError(e))
                    {
                        throw errors.New(nodeError(e, "stat", "stat", path));
                    }
                    total += size;
                    output.Add((rel, size));
                    if (output.Count > MaxFiles)
                    {
                        throw errors.New($"ファイルが多すぎます（{MaxFiles}個まで）。");
                    }
                    if (total > MaxBytes)
                    {
                        throw errors.New($"ファイルが大きすぎます（合わせて {MaxBytes / 1024 / 1024}MB まで）。");
                    }
                }
            }
        }
        walk(root, "");
        output.Sort((a, b) => utf8.Compare(a.Rel, b.Rel));
        return output;
    }

    /// <summary>Says whether a plugin folder being developed is in the middle of a build: the SDK's build takes its
    /// gasho-plugin.json away first and writes it again last, so while it is missing or older than another file, the
    /// build is not done.</summary>
    public static bool Building(string folder)
    {
        string manifestFile = filepath.Join(folder, "gasho-plugin.json");
        if (!Path.Exists(manifestFile))
        {
            return true;
        }
        double manifest = mtimeMs(manifestFile);
        bool walk(string dir)
        {
            List<dirEntry> list;
            try
            {
                list = readDir(dir);
            }
            catch (Exception e) when (isFsError(e))
            {
                return false;
            }
            foreach (var d in list)
            {
                string path = filepath.Join(dir, d.Name);
                if (d.Kind == kind.dir)
                {
                    if (walk(path))
                    {
                        return true;
                    }
                }
                else if (d.Kind == kind.file && Path.Exists(path) && mtimeMs(path) > manifest + 1)
                {
                    return true;
                }
            }
            return false;
        }
        return walk(folder);
    }

    /// <summary>A file of a plugin, read.</summary>
    public record struct File
    {
        public File()
        {
        }

        /// <summary>Its path, relative to the plugin's folder.</summary>
        public string Rel { get; set; } = "";

        /// <summary>Its bytes.</summary>
        public byte[] Data { get; set; } = [];
    }

    /// <summary>What a plugin folder holds when it passed the checks.</summary>
    public record struct Read
    {
        public Read()
        {
        }

        /// <summary>Its manifest.</summary>
        public Object? Manifest { get; set; }

        /// <summary>The hash of its files.</summary>
        public string Hash { get; set; } = "";

        /// <summary>Its files.</summary>
        public List<File> Files { get; set; } = [];
    }

    /// <summary>Reads and checks a plugin folder: its manifest, and its files with their hash. name is the name of its
    /// folder, which must be its id ("" to not check it). Throws what is wrong with it.</summary>
    public static Read ReadPluginFolder(string folder, string name)
    {
        var list = filesOf(folder);
        // A file listed may be gone when it is read (the folder is replaced meanwhile); the change is read again.
        var files = new List<File>(list.Count);
        var rels = new Dictionary<string, bool>(StringComparer.Ordinal);
        byte[]? manifest = null;
        foreach (var (rel, size) in list)
        {
            string path = filepath.Join(folder, rel);
            byte[] data = [];
            // A file of nothing is not opened: .NET does not tell a FIFO (whose open waits for a writer) from a file,
            // and a FIFO says it has nothing.
            if (size > 0)
            {
                try
                {
                    data = System.IO.File.ReadAllBytes(path);
                }
                catch (Exception e) when (isFsError(e))
                {
                    throw errors.New(nodeError(e, "open", "open", path));
                }
            }
            files.Add(new File { Rel = rel, Data = data });
            rels[rel] = true;
            if (rel == "gasho-plugin.json")
            {
                manifest = data;
            }
        }
        if (manifest is null)
        {
            throw errors.New("gasho-plugin.json がありません。");
        }
        object? raw;
        try
        {
            raw = Decode(manifest);
        }
        catch (json.Error)
        {
            throw errors.New("gasho-plugin.json を JSON として読めません。");
        }
        var m = CheckManifest(raw, name, rels);
        using var h = IncrementalHash.CreateHash(HashAlgorithmName.SHA256);
        foreach (var f in files)
        {
            h.AppendData(utf8.Encode(f.Rel));
            h.AppendData([0]);
            h.AppendData(utf8.Encode(strconv.Itoa(f.Data.Length)));
            h.AppendData([0]);
            h.AppendData(f.Data);
        }
        return new Read { Manifest = m, Hash = Convert.ToHexStringLower(h.GetHashAndReset())[..16], Files = files };
    }

    static bool isHash(string s)
    {
        if (s.Length != 16)
        {
            return false;
        }
        foreach (char c in s)
        {
            if (c is not (>= '0' and <= '9' or >= 'a' and <= 'f'))
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>The plugins installed (the plugins folder, GASHO_PLUGINS_DIR) and their checked versions (the cache,
    /// GASHO_PLUGIN_CACHE). Subscribe hears whenever one is added, removed, gets a new version, or gets or loses an
    /// error.
    ///
    /// Adding, updating and removing plugins (swap_plugin_folder and remove_plugin_folder of the Rust gasho-hub) come
    /// with the write side; Scan takes in what they change.</summary>
    public sealed class Registry
    {
        /// <summary>The plugins folder.</summary>
        public string Dir { get; set; } = "";

        /// <summary>The cache of the checked versions.</summary>
        public string CacheDir { get; set; } = "";

        /// <summary>Nothing is logged (for the command line).</summary>
        public bool Quiet { get; set; }

        readonly Lock mu = new();
        Dictionary<string, Entry> plugins = new(StringComparer.Ordinal);
        ulong generation;
        readonly HashSet<Channel<bool>> watchers = [];

        /// <summary>The folders to look at for changes: the plugins folder, and the folders of the plugins (those the
        /// links point at, with their parents).</summary>
        List<string> watched = [];

        /// <summary>Start makes no FileSystemWatcher (for a test of what is seen without one).</summary>
        internal bool noFsnotify;

        /// <summary>Whether the folders are watched (Start).</summary>
        bool watching;

        /// <summary>A FileSystemWatcher for each folder watched, by its path. Only the watch loop (and Start before it)
        /// changes it; the watchers read it.</summary>
        readonly ConcurrentDictionary<string, rootWatch> dirs = new(StringComparer.Ordinal);

        readonly Lock scanning = new();

        /// <summary>When to read the folders again: the wait after the last request (a change, or a scan that awaits a
        /// build).</summary>
        readonly Channel<TimeSpan> wake = Channel.CreateBounded<TimeSpan>(new BoundedChannelOptions(64) { FullMode = BoundedChannelFullMode.DropOldest });

        /// <summary>How many times what it read changed.</summary>
        public ulong Generation()
        {
            lock (mu)
            {
                return generation;
            }
        }

        /// <summary>The plugins, by id.</summary>
        public List<Entry> Entries()
        {
            List<Entry> output;
            lock (mu)
            {
                output = [.. plugins.Values];
            }
            output.Sort((a, b) => utf8.Compare(a.ID, b.ID));
            return output;
        }

        /// <summary>A plugin, by id; null for none.</summary>
        public Entry? Get(string id)
        {
            lock (mu)
            {
                return plugins.TryGetValue(id, out var e) ? e : null;
            }
        }

        /// <summary>Gives a channel that gets a value whenever the plugins change (changes close together are one), and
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

        /// <summary>Reads every plugin folder again (once at a time; a call meanwhile waits for it and reads again).
        /// </summary>
        public void Scan()
        {
            lock (scanning)
            {
                Dictionary<string, Entry> before;
                lock (mu)
                {
                    before = plugins;
                }
                var (next, folders, again) = scanOnce(Dir, CacheDir, before);
                if (again)
                {
                    later(TimeSpan.FromSeconds(2));
                }
                bool changed;
                lock (mu)
                {
                    watched = [Dir, .. folders];
                    // A plugin that is gone (removed) leaves no copies behind.
                    foreach (string id in plugins.Keys)
                    {
                        if (!next.ContainsKey(id) && IsID(id))
                        {
                            try
                            {
                                removeAll(filepath.Join(CacheDir, id));
                            }
                            catch (GoError)
                            {
                            }
                        }
                    }
                    changed = next.Count != plugins.Count;
                    foreach (var (id, e) in next)
                    {
                        if (!plugins.TryGetValue(id, out var b) || !b.same(e))
                        {
                            changed = true;
                        }
                    }
                    plugins = next;
                    if (changed)
                    {
                        generation++;
                        foreach (var ch in watchers)
                        {
                            ch.Writer.TryWrite(true);
                        }
                    }
                }
                if (changed && !Quiet)
                {
                    foreach (var e in Entries())
                    {
                        if (e.Error != "")
                        {
                            hublog.Log($"plugin {e.ID}: {e.Error}");
                        }
                        else if (e.Revision is not null)
                        {
                            object? version = e.Revision.Manifest?.Get("version").Value;
                            hublog.Log($"plugin {e.ID} {fmt.V(version)} ({e.Revision.Hash}){(e.Dev ? " [dev]" : "")}");
                        }
                    }
                }
            }
        }

        void later(TimeSpan wait) => wake.Writer.TryWrite(wait);

        /// <summary>Reads the folders now, and again whenever they change, until ct ends.</summary>
        public void Start(CancellationToken ct)
        {
            try
            {
                mkdirAll(Dir);
            }
            catch (GoError)
            {
            }
            watching = !noFsnotify;
            // Before the first read: a link pointed elsewhere after it is a change.
            var links = this.links();
            Scan();
            rewatch();
            _ = Task.Run(() => watch(links, ct), CancellationToken.None);
        }

        /// <summary>A FileSystemWatcher of one folder. Stale: the folder it watches was taken away (or moved, or made
        /// anew), or it failed; it is made again.</summary>
        sealed class rootWatch(FileSystemWatcher w, bool recursive) : IDisposable
        {
            public readonly FileSystemWatcher W = w;
            public readonly bool Recursive = recursive;
            public volatile bool Stale;

            public void Dispose() => W.Dispose();
        }

        /// <summary>Watches the plugins folder (what is in it, not under it), and the folders of the plugins (those the
        /// links point at, with their parents: a build may make the folder anew), with everything under them, as the
        /// Rust gasho-hub's notify does (RecursiveMode). A folder no longer among them is not watched any more.
        /// </summary>
        void rewatch()
        {
            if (!watching)
            {
                return;
            }
            List<string> roots;
            lock (mu)
            {
                roots = [.. watched];
            }
            var want = new Dictionary<string, bool>(StringComparer.Ordinal);
            for (int i = 0; i < roots.Count; i++)
            {
                want[roots[i]] = want.GetValueOrDefault(roots[i]) || i > 0;
            }
            // What is under a folder watched with what is under it needs no watcher of its own.
            foreach (string dir in want.Keys.ToList())
            {
                if (want.Any(w => w.Value && w.Key != dir && dir.StartsWith(w.Key == "/" ? "/" : w.Key + "/", StringComparison.Ordinal)))
                {
                    want.Remove(dir);
                }
            }
            foreach (var (dir, w) in dirs)
            {
                if (!want.TryGetValue(dir, out bool recursive) || w.Stale || w.Recursive != recursive)
                {
                    dirs.TryRemove(dir, out _);
                    w.Dispose();
                }
            }
            foreach (var (dir, recursive) in want)
            {
                if (dirs.ContainsKey(dir))
                {
                    continue;
                }
                try
                {
                    dirs[dir] = watchDir(dir, recursive);
                }
                catch (Exception e) when (e is ArgumentException || isFsError(e))
                {
                    if (!Quiet)
                    {
                        hublog.Log($"cannot watch {dir}: {(Directory.Exists(dir) ? syscall.ErrorText(e) : syscall.Text(ENOENT))}");
                    }
                }
            }
        }

        rootWatch watchDir(string dir, bool recursive)
        {
            var fsw = new FileSystemWatcher(dir)
            {
                IncludeSubdirectories = recursive,
                NotifyFilter = NotifyFilters.FileName | NotifyFilters.DirectoryName | NotifyFilters.Attributes |
                    NotifyFilters.Size | NotifyFilters.LastWrite | NotifyFilters.CreationTime | NotifyFilters.Security,
                InternalBufferSize = 64 * 1024,
            };
            var w = new rootWatch(fsw, recursive);
            void changed(string path)
            {
                // A folder watched that is taken away, moved or made anew is watched anew.
                if (dirs.TryGetValue(filepath.Clean(path), out var other))
                {
                    other.Stale = true;
                }
                later(settle);
            }
            fsw.Changed += (_, e) => changed(e.FullPath);
            fsw.Created += (_, e) => changed(e.FullPath);
            fsw.Deleted += (_, e) => changed(e.FullPath);
            fsw.Renamed += (_, e) =>
            {
                changed(e.OldFullPath);
                changed(e.FullPath);
            };
            fsw.Error += (_, e) =>
            {
                if (!Quiet)
                {
                    hublog.Log($"watching plugins: {e.GetException().Message}");
                }
                w.Stale = true;
                later(settle);
            };
            fsw.EnableRaisingEvents = true;
            return w;
        }

        /// <summary>Where each link in the plugins folder points.</summary>
        Dictionary<string, string> links()
        {
            var output = new Dictionary<string, string>(StringComparer.Ordinal);
            try
            {
                foreach (var e in readDir(Dir))
                {
                    if (e.Kind == kind.link && new FileInfo(filepath.Join(Dir, e.Name)).LinkTarget is { } to)
                    {
                        output[e.Name] = to;
                    }
                }
            }
            catch (Exception e) when (isFsError(e))
            {
            }
            return output;
        }

        /// <summary>Reads the folders again once their changes stop for a while (settle), when a scan asked for it, or
        /// when a link in the plugins folder points elsewhere than in links (linkPoll).</summary>
        async Task watch(Dictionary<string, string> links, CancellationToken ct)
        {
            try
            {
                long nextPoll = Environment.TickCount64 + (long)linkPoll.TotalMilliseconds;
                long? fireAt = null;
                while (!ct.IsCancellationRequested)
                {
                    long until = Math.Min(fireAt ?? long.MaxValue, nextPoll);
                    using (var timeout = CancellationTokenSource.CreateLinkedTokenSource(ct))
                    {
                        timeout.CancelAfter(TimeSpan.FromMilliseconds(Math.Max(0, until - Environment.TickCount64)));
                        try
                        {
                            var wait = await wake.Reader.ReadAsync(timeout.Token);
                            fireAt = Environment.TickCount64 + (long)wait.TotalMilliseconds;
                            continue;
                        }
                        catch (OperationCanceledException) when (!ct.IsCancellationRequested)
                        {
                        }
                    }
                    long now = Environment.TickCount64;
                    if (now >= nextPoll)
                    {
                        nextPoll = now + (long)linkPoll.TotalMilliseconds;
                        var seen = this.links();
                        if (seen.Count != links.Count || seen.Any(l => !links.TryGetValue(l.Key, out string? to) || to != l.Value))
                        {
                            links = seen;
                            fireAt = now + (long)settle.TotalMilliseconds;
                        }
                    }
                    if (fireAt is { } at && now >= at)
                    {
                        fireAt = null;
                        Scan();
                        rewatch();
                    }
                }
            }
            catch (OperationCanceledException)
            {
            }
            finally
            {
                foreach (var (dir, w) in dirs)
                {
                    dirs.TryRemove(dir, out _);
                    w.Dispose();
                }
            }
        }

        /// <summary>A file of a version of a plugin, to serve: null when there is no such file.</summary>
        public string? FilePath(string id, string hash, string rel)
        {
            if (!IsID(id) || !isHash(hash) || SafeRelative(rel) is not { } safe)
            {
                return null;
            }
            string file = filepath.Join(CacheDir, id, hash, safe);
            return System.IO.File.Exists(file) ? file : null;
        }

        /// <summary>The daemon part of a version of a plugin (still in the cache), for gasho-daemon; null for none.
        /// </summary>
        public string? DaemonCode(string id, string hash)
        {
            object? manifest;
            if (Get(id) is { Revision: { } revision } && revision.Hash == hash)
            {
                manifest = revision.Manifest;
            }
            else
            {
                if (FilePath(id, hash, "gasho-plugin.json") is not { } file)
                {
                    return null;
                }
                try
                {
                    manifest = Decode(System.IO.File.ReadAllBytes(file));
                }
                catch (Exception e) when (e is json.Error || isFsError(e))
                {
                    return null;
                }
            }
            if (asString(get(get(manifest, "daemon").Value, "js").Value) is not { } rel || FilePath(id, hash, rel) is not { } code)
            {
                return null;
            }
            try
            {
                return utf8.Decode(System.IO.File.ReadAllBytes(code));
            }
            catch (Exception e) when (isFsError(e))
            {
                return null;
            }
        }
    }

    /// <summary>The registry of the plugins folder dir, with its cache in cacheDir. Nothing is read until Scan or Start.
    /// </summary>
    public static Registry NewRegistry(string dir, string cacheDir) => new() { Dir = dir, CacheDir = cacheDir };

    /// <summary>Reads the folders: the plugins, the folders to watch, and whether a build is to be waited for.</summary>
    static (Dictionary<string, Entry> Next, List<string> Folders, bool Again) scanOnce(string dir, string cacheDir, Dictionary<string, Entry> before)
    {
        var names = new List<string>();
        try
        {
            foreach (var d in readDir(dir))
            {
                if (!d.Name.StartsWith('.'))
                {
                    names.Add(d.Name);
                }
            }
        }
        catch (Exception e) when (isFsError(e))
        {
        }
        var next = new Dictionary<string, Entry>(StringComparer.Ordinal);
        var folders = new List<string>();
        bool again = false;
        foreach (string name in names)
        {
            string folder = filepath.Join(dir, name);
            bool dev = lstat(folder) is { Link: true };
            if (realPath(folder) is not { } real)
            {
                // A broken link: shown, so that it can be removed.
                next[name] = new Entry { ID = name, Dev = true, Error = "リンク先のフォルダーがありません。" };
                continue;
            }
            if (!Directory.Exists(real))
            {
                continue;
            }
            if (dev)
            {
                folders.Add(real);
                folders.Add(filepath.Dir(real));
            }
            else
            {
                folders.Add(folder);
            }
            bool hadPrior = before.TryGetValue(name, out var prior);
            // A plugin being developed, in the middle of a build: the version in use stays, and the end of the build is
            // awaited.
            if (dev && hadPrior && Building(real))
            {
                next[name] = prior;
                again = true;
                continue;
            }
            Read read;
            try
            {
                read = ReadPluginFolder(real, name);
            }
            catch (GoError e)
            {
                // The version in use stays, with the error of the newer files.
                next[name] = hadPrior && prior.Revision is not null
                    ? new Entry { ID = name, Dev = dev, Revision = prior.Revision, Error = "新しい版に問題があります：" + e.Message }
                    : new Entry { ID = name, Dev = dev, Error = e.Message };
                continue;
            }
            if (!IsID(name))
            {
                continue;
            }
            string kept;
            try
            {
                kept = keep(cacheDir, name, read.Hash, read.Files);
            }
            catch (GoError e)
            {
                next[name] = new Entry { ID = name, Dev = dev, Revision = hadPrior ? prior.Revision : null, Error = "プラグインを用意できません：" + e.Message };
                continue;
            }
            next[name] = new Entry { ID = name, Dev = dev, Revision = new Revision { Hash = read.Hash, Manifest = read.Manifest, Dir = kept } };
        }
        return (next, folders, again);
    }

    /// <summary>Copies a version into the cache (once), and drops the oldest ones beyond keepVersions.</summary>
    internal static string keep(string cacheDir, string id, string hash, List<File> files)
    {
        string @base = filepath.Join(cacheDir, id);
        string dir = filepath.Join(@base, hash);
        if (!Path.Exists(dir))
        {
            string tmp = filepath.Join(@base, $".{hash}-{Environment.ProcessId}-{auth.NowMs()}");
            try
            {
                foreach (var f in files)
                {
                    string file = filepath.Join(tmp, f.Rel);
                    mkdirAll(filepath.Dir(file));
                    writeFile(file, f.Data);
                }
                if (files.Count == 0)
                {
                    mkdirAll(tmp);
                }
                rename(tmp, dir);
            }
            catch (GoError)
            {
                try
                {
                    removeAll(tmp);
                }
                catch (GoError)
                {
                }
                if (!Path.Exists(dir))
                {
                    throw;
                }
            }
        }
        var now = DateTime.UtcNow;
        try
        {
            Directory.SetLastAccessTimeUtc(dir, now);
            Directory.SetLastWriteTimeUtc(dir, now);
        }
        catch (Exception e) when (isFsError(e))
        {
        }
        List<dirEntry> list;
        try
        {
            list = readDir(@base);
        }
        catch (Exception e) when (isFsError(e))
        {
            throw pathError("open", @base, e);
        }
        // The newest first; those of the same time in the order of their names.
        var versions = list
            .Where(d => isHash(d.Name))
            .Select(d =>
            {
                string path = filepath.Join(@base, d.Name);
                return (d.Name, At: Path.Exists(path) ? mtimeMs(path) : 0.0);
            })
            .OrderByDescending(v => v.At)
            .ToList();
        for (int i = 0; i < versions.Count; i++)
        {
            if (i >= keepVersions && versions[i].Name != hash)
            {
                try
                {
                    removeAll(filepath.Join(@base, versions[i].Name));
                }
                catch (GoError)
                {
                }
            }
        }
        return dir;
    }
}
