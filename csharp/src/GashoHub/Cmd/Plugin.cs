// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// `gasho-hub plugin add|list|remove` (go/cmd/gasho-hub/plugin.go).

namespace Gasho.Hub.Cmd;

using Gasho.Hub.App;
using Gasho.Hub.Config;
using Gasho.Hub.Plugins;

public static partial class main
{
    /// <summary>plugin add|list|remove (plugin in src/main.rs of the Rust gasho-hub): it changes the plugins folder; a
    /// running Gasho server notices at once.</summary>
    static int plugin(string[] args)
    {
        string dir = config.PluginsDir();
        static int fail(string message)
        {
            Console.Error.Write(message + "\n");
            return 1;
        }
        static string value(plugins.Object? m, string k) => m?.Get(k).Value as string ?? "";
        string what = args.Length > 0 ? args[0] : "";
        switch (what)
        {
            case "add":
            {
                var rest = args[1..];
                bool link = rest.Contains("--link");
                int i = Array.FindIndex(rest, a => !a.StartsWith("--", StringComparison.Ordinal));
                if (i < 0)
                {
                    return fail(usage);
                }
                // path.resolve: absolute, with "." and ".." taken out as written (links are not followed).
                string from = filepath.Abs(rest[i]);
                plugins.Read read;
                try
                {
                    read = plugins.ReadPluginFolder(from, "");
                }
                catch (GoError e)
                {
                    return fail(from + ": " + e.Message);
                }
                string id = value(read.Manifest, "id"), name = value(read.Manifest, "name"), version = value(read.Manifest, "version");
                string target = filepath.Join(dir, id);
                string real;
                try
                {
                    mkdirAll(dir);
                    // Built aside and then swapped in, so that the Gasho server never reads a half-copied plugin.
                    string tmp = filepath.Join(dir, $".{id}-{Environment.ProcessId}");
                    removeAll(tmp);
                    real = filepath.EvalSymlinks(from);
                    if (link)
                    {
                        symlink(real, tmp);
                    }
                    else
                    {
                        copyFolder(from, tmp);
                    }
                    plugins.SwapPluginFolder(dir, id, tmp);
                }
                catch (GoError e)
                {
                    return fail(e.Message);
                }
                if (link)
                {
                    Console.Out.Write($"linked {name} {version} ({id}) in {target} -> {real}\n");
                }
                else
                {
                    Console.Out.Write($"installed {name} {version} ({id}) in {target}\n");
                }
                return 0;
            }
            case "list":
            {
                var names = new List<string>();
                foreach (string n in readDirNames(dir))
                {
                    if (!n.StartsWith('.'))
                    {
                        names.Add(n);
                    }
                }
                names.Sort(StringComparer.Ordinal);
                if (names.Count == 0)
                {
                    Console.Out.Write($"no plugins in {dir}\n");
                }
                foreach (string n in names)
                {
                    string folder = filepath.Join(dir, n);
                    bool linked = new FileInfo(folder).LinkTarget is not null;
                    string shown, to = "?";
                    string real;
                    try
                    {
                        real = filepath.EvalSymlinks(folder);
                    }
                    catch (GoError)
                    {
                        real = "";
                    }
                    if (real == "")
                    {
                        shown = "error: the link points nowhere";
                    }
                    else
                    {
                        to = real;
                        try
                        {
                            var read = plugins.ReadPluginFolder(real, n);
                            shown = $"{value(read.Manifest, "name")} {value(read.Manifest, "version")} ({read.Hash})";
                        }
                        catch (GoError e)
                        {
                            shown = "error: " + e.Message;
                        }
                    }
                    string tail = linked ? "  [link -> " + to + "]" : "";
                    Console.Out.Write($"{n,-20} {shown}{tail}\n");
                }
                return 0;
            }
            case "remove":
            {
                if (args.Length < 2 || args[1] == "" || args[1].Contains('/') || args[1].StartsWith('.'))
                {
                    return fail(usage);
                }
                string id = args[1];
                try
                {
                    if (!plugins.RemovePluginFolder(dir, id))
                    {
                        return fail($"no plugin {id} in {dir}");
                    }
                    forgetPlugin(config.DBFile(), id);
                }
                catch (GoError e)
                {
                    return fail(e.Message);
                }
                Console.Out.Write($"removed {id}\n");
                return 0;
            }
            default:
                return fail(usage);
        }
    }

    /// <summary>Forgets what hub.db (dbFile, opened and migrated as the Gasho server opens it) keeps of a removed
    /// plugin.</summary>
    static void forgetPlugin(string dbFile, string id)
    {
        using var application = app.New(dbFile);
        app.Migrate(application);
        plugins.Forget(application.DB, id);
    }

    /// <summary>Copies a folder, the files links point at included (fs.cp with dereference).</summary>
    static void copyFolder(string from, string to)
    {
        mkdirAll(to);
        foreach (string n in readDirNames(from, failing: true))
        {
            string src = filepath.Join(from, n), dst = filepath.Join(to, n);
            // os.Stat: the links followed.
            if (Directory.Exists(src))
            {
                copyFolder(src, dst);
            }
            else if (File.Exists(src))
            {
                copyFile(src, dst);
            }
            else
            {
                throw new GoError($"stat {src}: {syscall.Text(syscall.ENOENT)}");
            }
        }
    }

    static void copyFile(string from, string to)
    {
        try
        {
            var options = new FileStreamOptions { Mode = FileMode.Create, Access = FileAccess.Write };
            if (!OperatingSystem.IsWindows())
            {
                // The mode of the file copied (st.Mode().Perm()), before the umask.
                options.UnixCreateMode = File.GetUnixFileMode(from) & (UnixFileMode)0x1ff;
            }
            using var input = new FileStream(from, FileMode.Open, FileAccess.Read);
            using var output = new FileStream(to, options);
            input.CopyTo(output);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw new GoError($"open {from}: {syscall.ErrorText(e)}", e);
        }
    }

    /// <summary>The names in a folder, as os.ReadDir sorts them; none when it cannot be read, unless failing.</summary>
    static List<string> readDirNames(string dir, bool failing = false)
    {
        try
        {
            var names = Directory.EnumerateFileSystemEntries(dir).Select(Path.GetFileName).Select(n => n!).ToList();
            names.Sort(StringComparer.Ordinal);
            return names;
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            if (failing)
            {
                throw new GoError($"open {dir}: {syscall.ErrorText(e)}", e);
            }
            return [];
        }
    }

    /// <summary>os.MkdirAll(dir, 0o755).</summary>
    static void mkdirAll(string dir)
    {
        try
        {
            if (OperatingSystem.IsWindows())
            {
                Directory.CreateDirectory(dir);
            }
            else
            {
                Directory.CreateDirectory(dir, (UnixFileMode)0x1ed);
            }
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw new GoError($"mkdir {dir}: {syscall.ErrorText(e)}", e);
        }
    }

    /// <summary>os.RemoveAll, its error left out (as plugin.go does).</summary>
    static void removeAll(string path)
    {
        try
        {
            var info = new FileInfo(path);
            if (info.LinkTarget is not null || File.Exists(path))
            {
                info.Delete();
            }
            else if (Directory.Exists(path))
            {
                Directory.Delete(path, recursive: true);
            }
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
        }
    }

    /// <summary>os.Symlink(target, link).</summary>
    static void symlink(string target, string link)
    {
        try
        {
            File.CreateSymbolicLink(link, target);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw new GoError($"symlink {target} {link}: {syscall.ErrorText(e)}", e);
        }
    }
}
