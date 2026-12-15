// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package service keeps the Gasho server running: a systemd user service on Linux
// (~/.config/systemd/user/gasho-hub.service), a launchd agent on macOS (~/Library/LaunchAgents/local.gasho.hub.plist),
// the same files as the TypeScript gasho-hub's (service.ts of 4rtofl/Gasho.Legacy 3cbef57) and the Rust one's
// (src/service.rs). They run install.ServiceScript, which starts the version `current` links to; systemd starts it
// again when it ends with a failure (an update ends with 75), without giving up. Settings go in hub.env, never in the
// service's file.
//
// This file is go/internal/service/service.go.

namespace Gasho.Hub.Service;

using System.ComponentModel;
using System.Diagnostics;
using System.Text;
using Gasho.Hub.Install;
using Gasho.Hub.Port;

public static partial class service
{
    /// <summary>The systemd user service.</summary>
    public const string SystemdUnit = "gasho-hub.service";

    /// <summary>The launchd agent's label.</summary>
    public const string LaunchdLabel = "local.gasho.hub";

    /// <summary>How long launchd's agent may take to go after `launchctl bootout`, in steps of 0.2 s (10 s).</summary>
    public const int LaunchdGonePolls = 50;

    /// <summary>How many quiet tries of `launchctl bootstrap`, a second apart, come before its last one (whose error is
    /// shown).</summary>
    public const int LaunchdBootstrapRetries = 5;

    /// <summary>The system the files are written for (settable, for the tests of both).</summary>
    internal static string goos = runtime.GOOS;

    /// <summary>What a service's file says.</summary>
    public record struct Input
    {
        /// <summary>What runs the Gasho server, before "start".</summary>
        public List<string> Argv { get; set; }

        /// <summary>The folder it runs in.</summary>
        public string Cwd { get; set; }

        /// <summary>PATH for the Gasho server: gh (the plugin catalog) and node (a TypeScript version to go back to) are
        /// found in it.</summary>
        public string Path { get; set; }

        /// <summary>HOME.</summary>
        public string Home { get; set; }
    }

    /// <summary>A command run to (re)load the service; one that MayFail is run quietly and its failure ignored.
    /// </summary>
    public record struct Step
    {
        /// <summary>The command.</summary>
        public List<string> Argv { get; set; }

        /// <summary>Whether its failure is ignored.</summary>
        public bool MayFail { get; set; }
    }

    /// <summary>Whether dir is a folder npm puts first on PATH while it runs a command (npx, npm exec, npm run): they
    /// mean nothing to a service.</summary>
    static bool addedByNpm(string dir)
    {
        string d = dir.TrimEnd('/');
        return strings.HasSuffix(d, "node_modules/.bin") || strings.Contains(dir, "/_npx/") || strings.HasSuffix(d, "/node-gyp-bin");
    }

    /// <summary>The PATH the service gets: Node.js's folder first (when there is one), then this shell's PATH.</summary>
    public static string Path(string node, string envPath)
    {
        string nodeDir = "";
        int i = node.LastIndexOf('/');
        if (i >= 0)
        {
            nodeDir = node[..i];
            if (nodeDir == "")
            {
                nodeDir = "/";
            }
        }
        var output = new List<string>();
        foreach (var d in (string[])[nodeDir, .. strings.Split(envPath, ":")])
        {
            if (d == "" || addedByNpm(d) || output.Contains(d))
            {
                continue;
            }
            output.Add(d);
        }
        return string.Join(':', output);
    }

    /// <summary>A word of ExecStart: quoted, with \, " and % escaped, and $ written $$ (systemd expands $NAME there).
    /// </summary>
    static string systemdQuote(string s)
    {
        var b = new StringBuilder("\"");
        foreach (char c in s)
        {
            b.Append(c switch
            {
                '\\' => "\\\\",
                '"' => "\\\"",
                '%' => "%%",
                '$' => "$$",
                _ => c.ToString(),
            });
        }
        return b.Append('"').ToString();
    }

    /// <summary>The systemd user service. StartLimitIntervalSec=0: systemd never gives up starting it; a known good
    /// version that cannot bind its port yet keeps being tried instead of leaving Gasho down.</summary>
    public static string SystemdUnitText(Input o) =>
        "[Unit]\n" +
        "Description=Gasho サーバー（gasho-hub）\n" +
        "After=network-online.target\n" +
        "Wants=network-online.target\n" +
        "StartLimitIntervalSec=0\n" +
        "\n" +
        "[Service]\n" +
        "Type=simple\n" +
        "WorkingDirectory=" + o.Cwd.Replace("%", "%%", StringComparison.Ordinal) + "\n" +
        "ExecStart=" + string.Join(' ', o.Argv.Select(systemdQuote)) + " start\n" +
        "Environment=" + systemdQuote("PATH=" + o.Path) + "\n" +
        "# GASHO_HUB_PORT などは、ここではなく ~/.config/gasho/hub.env に書く（Gasho サーバーが起動するときに読む）\n" +
        "Restart=on-failure\n" +
        "RestartSec=2\n" +
        "\n" +
        "[Install]\n" +
        "WantedBy=default.target\n";

    static string xml(string s)
    {
        var b = new StringBuilder(s.Length);
        foreach (char c in s)
        {
            b.Append(c switch
            {
                '&' => "&amp;",
                '<' => "&lt;",
                '>' => "&gt;",
                '"' => "&quot;",
                _ => c.ToString(),
            });
        }
        return b.ToString();
    }

    // What each replaces is never made by another: Go's strings.Replacer, which replaces in one pass, gives the same.
    static string unxml(string s) => s
        .Replace("&lt;", "<", StringComparison.Ordinal)
        .Replace("&gt;", ">", StringComparison.Ordinal)
        .Replace("&quot;", "\"", StringComparison.Ordinal)
        .Replace("&apos;", "'", StringComparison.Ordinal)
        .Replace("&amp;", "&", StringComparison.Ordinal);

    /// <summary>The launchd agent: KeepAlive starts it again whenever it ends.</summary>
    public static string LaunchdPlist(Input o)
    {
        string log = xml(filepath.Join(o.Home, "Library/Logs/gasho-hub.log"));
        var args = new List<string>();
        foreach (var a in (string[])[.. o.Argv, "start"])
        {
            args.Add("    <string>" + xml(a) + "</string>");
        }
        return "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n" +
            "<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n" +
            "<plist version=\"1.0\">\n" +
            "<dict>\n" +
            "  <key>Label</key>\n" +
            "  <string>" + LaunchdLabel + "</string>\n" +
            "  <key>ProgramArguments</key>\n" +
            "  <array>\n" +
            string.Join('\n', args) + "\n" +
            "  </array>\n" +
            "  <key>WorkingDirectory</key>\n" +
            "  <string>" + xml(o.Cwd) + "</string>\n" +
            "  <key>EnvironmentVariables</key>\n" +
            "  <dict>\n" +
            "    <key>PATH</key>\n" +
            "    <string>" + xml(o.Path) + "</string>\n" +
            "  </dict>\n" +
            "  <key>RunAtLoad</key>\n" +
            "  <true/>\n" +
            "  <key>KeepAlive</key>\n" +
            "  <true/>\n" +
            "  <key>ThrottleInterval</key>\n" +
            "  <integer>5</integer>\n" +
            "  <key>StandardOutPath</key>\n" +
            "  <string>" + log + "</string>\n" +
            "  <key>StandardErrorPath</key>\n" +
            "  <string>" + log + "</string>\n" +
            "</dict>\n" +
            "</plist>\n";
    }

    /// <summary>The service's file for this system; null on a system without systemd or launchd.</summary>
    public static string? Text(Input o) => goos switch
    {
        "linux" => SystemdUnitText(o),
        "darwin" => LaunchdPlist(o),
        _ => null,
    };

    /// <summary>Where the service's file goes; null on a system without systemd or launchd.</summary>
    public static string? File(string home)
    {
        switch (goos)
        {
            case "linux":
                string config = os.Getenv("XDG_CONFIG_HOME");
                if (config == "")
                {
                    config = filepath.Join(home, ".config");
                }
                return filepath.Join(config, "systemd", "user", SystemdUnit);
            case "darwin":
                return filepath.Join(home, "Library", "LaunchAgents", LaunchdLabel + ".plist");
        }
        return null;
    }

    /// <summary>What a service's file runs: the words of ExecStart (systemd) or of ProgramArguments (launchd); null when
    /// it has neither.</summary>
    public static List<string>? Argv(string text)
    {
        foreach (var l in strings.Split(text, "\n"))
        {
            string line = strings.TrimSuffix(l, "\r");
            if (!strings.HasPrefix(line, "ExecStart="))
            {
                continue;
            }
            line = line["ExecStart=".Length..];
            var words = new List<string>();
            for (int i = 0; i < line.Length;)
            {
                if (line[i] == ' ')
                {
                    i++;
                    continue;
                }
                var word = new StringBuilder();
                if (line[i] == '"')
                {
                    i++;
                    while (i < line.Length)
                    {
                        char c = line[i++];
                        if (c == '\\')
                        {
                            if (i < line.Length)
                            {
                                word.Append(line[i++]);
                            }
                            continue;
                        }
                        if (c == '"')
                        {
                            break;
                        }
                        word.Append(c);
                    }
                    words.Add(word.ToString().Replace("%%", "%", StringComparison.Ordinal).Replace("$$", "$", StringComparison.Ordinal));
                    continue;
                }
                while (i < line.Length && line[i] != ' ')
                {
                    word.Append(line[i++]);
                }
                words.Add(word.ToString());
            }
            return words;
        }
        var (_, array, ok) = strings.Cut(text, "<key>ProgramArguments</key>");
        if (!ok)
        {
            return null;
        }
        array = strings.Cut(array, "</array>").Before;
        var parts = strings.Split(array, "<string>");
        var result = new List<string>();
        foreach (var p in parts[1..])
        {
            var (s, _, found) = strings.Cut(p, "</string>");
            result.Add(unxml(found ? s : p));
        }
        return result;
    }

    /// <summary>Whether the service's file runs install.ServiceScript on l: the form that starts either a Go (or Rust)
    /// or a TypeScript version. The TypeScript gasho-hub's own file (`node launcher.mjs start`) cannot start a Go
    /// version.</summary>
    public static bool RunsScript(string text, install.Layout l) =>
        Argv(text) is { Count: >= 6 } argv && argv[0] == "/bin/sh" && argv[1] == "-c" && argv[2] == install.ServiceScript && argv[5] == l.Root;

    /// <summary>launchd's commands that replace a loaded agent with the one in file: bootout (it may fail: the agent was
    /// not loaded yet), then wait until launchd has let the agent go, then bootstrap, tried again a second later when it
    /// fails anyway, quietly but for the last try (#87 of 4rtofl/Gasho.Legacy).</summary>
    public static List<Step> LaunchdReplaceCommands(string label, string file, int uid)
    {
        string domain = "gui/" + strconv.Itoa(uid);
        string target = domain + "/" + label;
        string wait = "i=0; while launchctl print \"$1\" >/dev/null 2>&1; do i=$((i+1)); [ \"$i\" -ge " + strconv.Itoa(LaunchdGonePolls) + " ] && exit 0; sleep 0.2; done";
        string bootstrap = "n=0; until launchctl bootstrap \"$1\" \"$2\" 2>/dev/null; do n=$((n+1)); sleep 1; if [ \"$n\" -ge " + strconv.Itoa(LaunchdBootstrapRetries) + " ]; then exec launchctl bootstrap \"$1\" \"$2\"; fi; done";
        return
        [
            new Step { Argv = ["launchctl", "bootout", target], MayFail = true },
            new Step { Argv = ["/bin/sh", "-c", wait, "sh", target], MayFail = true },
            new Step { Argv = ["/bin/sh", "-c", bootstrap, "sh", domain, file] },
        ];
    }

    static string unitName() => strings.TrimSuffix(SystemdUnit, ".service");

    /// <summary>The commands that make the service manager read the service's file again, enable it, and (with start)
    /// start the Gasho server with it, stopping the one it runs now. Without start, launchd's bootstrap is left for
    /// later: it starts the agent at once.</summary>
    public static List<Step> ActivateCommands(string file, int uid, bool start)
    {
        if (goos == "darwin")
        {
            return start ? LaunchdReplaceCommands(LaunchdLabel, file, uid) : [];
        }
        List<Step> steps =
        [
            new Step { Argv = ["systemctl", "--user", "daemon-reload"] },
            new Step { Argv = ["systemctl", "--user", "enable", unitName()] },
        ];
        if (start)
        {
            steps.Add(new Step { Argv = ["systemctl", "--user", "restart", unitName()] });
        }
        return steps;
    }

    /// <summary>The command that starts the service later, for a message.</summary>
    public static string StartLater(string file, int uid)
    {
        if (goos == "darwin")
        {
            return "launchctl bootstrap gui/" + strconv.Itoa(uid) + " " + file;
        }
        return "systemctl --user start " + unitName();
    }

    /// <summary>The command that restarts the running service (`service use`).</summary>
    public static List<string> RestartCommand(int uid)
    {
        if (goos == "darwin")
        {
            return ["launchctl", "kickstart", "-k", "gui/" + strconv.Itoa(uid) + "/" + LaunchdLabel];
        }
        return ["systemctl", "--user", "restart", unitName()];
    }

    /// <summary>This user's id.</summary>
    public static int UID() => syscall.Getuid();

    /// <summary>Runs the steps; the first that fails (and may not) ends them with why.</summary>
    public static void RunSteps(List<Step> steps)
    {
        foreach (var s in steps)
        {
            string? why = Run(s.Argv, show: !s.MayFail, null);
            if (why is not null && !s.MayFail)
            {
                throw new GoError(string.Join(' ', s.Argv) + " failed: " + why);
            }
        }
    }

    /// <summary>Runs argv as Go's exec.Command runs it: found on PATH when it has no /, its input empty, its output this
    /// process's (show) or none, or kept in output. It returns how it failed, as Go's error of it says it (the name not
    /// on PATH, the program that cannot be started) or as Rust's ExitStatus says how it ended ("exit status: 1"); null
    /// when it ended with 0. .NET tells no end by a signal from an exit status (128 + its number), so that is an exit
    /// status here.</summary>
    internal static string? Run(List<string> argv, bool show, StringBuilder? output)
    {
        string path = argv[0];
        if (!path.Contains('/', StringComparison.Ordinal))
        {
            string found = lookPath(path);
            if (found == "")
            {
                return "exec: \"" + path + "\": executable file not found in $PATH";
            }
            path = found;
        }
        var start = new ProcessStartInfo(path)
        {
            UseShellExecute = false,
            RedirectStandardInput = true,
            RedirectStandardOutput = !show || output is not null,
            RedirectStandardError = !show,
        };
        foreach (var a in argv.Skip(1))
        {
            start.ArgumentList.Add(a);
        }
        Process p;
        try
        {
            p = Process.Start(start)!;
        }
        catch (Win32Exception e)
        {
            return "fork/exec " + path + ": " + syscall.Text(e.NativeErrorCode);
        }
        using (p)
        {
            p.StandardInput.Close();
            var stdout = start.RedirectStandardOutput ? p.StandardOutput.ReadToEndAsync() : null;
            var stderr = start.RedirectStandardError ? p.StandardError.ReadToEndAsync() : null;
            p.WaitForExit();
            if (stdout is not null)
            {
                output?.Append(stdout.GetAwaiter().GetResult());
            }
            stderr?.GetAwaiter().GetResult();
            return p.ExitCode == 0 ? null : "exit status: " + strconv.Itoa(p.ExitCode);
        }
    }

    /// <summary>exec.LookPath: the first name on PATH that may be run ("" for an empty folder of PATH); "" when there is
    /// none.</summary>
    static string lookPath(string name)
    {
        foreach (var dir in splitList(os.Getenv("PATH")))
        {
            string f = filepath.Join(dir == "" ? "." : dir, name);
            if (install.Executable(f))
            {
                return f;
            }
        }
        return "";
    }

    /// <summary>filepath.SplitList.</summary>
    static string[] splitList(string path) => path == "" ? [] : strings.Split(path, ":");

    /// <summary>Whether the Gasho server runs as a service that starts it again when it ends: started by the service's
    /// script (which marks the environment, as the TypeScript launcher does) under systemd (INVOCATION_ID) or launchd
    /// (XPC_SERVICE_NAME), as the TypeScript gasho-hub's runAsService.</summary>
    public static bool RunAsService() => RunAsServiceIn(os.LookupEnv);

    /// <summary>RunAsService with the environment given (env: a variable's value, null when it is not set).</summary>
    public static bool RunAsServiceIn(Func<string, string?> env)
    {
        if (env(install.LauncherEnv) != "1")
        {
            return false;
        }
        bool set(string k) => env(k) is { Length: > 0 };
        return goos switch
        {
            "linux" => set("INVOCATION_ID"),
            "darwin" => set("XPC_SERVICE_NAME"),
            _ => false,
        };
    }

    /// <summary>Where the service's log is, for a message.</summary>
    public static string LogHint(string home)
    {
        if (goos == "darwin")
        {
            return "tail -n 100 " + filepath.Join(home, "Library/Logs/gasho-hub.log");
        }
        return "journalctl --user -u gasho-hub -n 100";
    }

    /// <summary>The first name on PATH that may be run; "" when there is none.</summary>
    public static string Which(string name)
    {
        foreach (var d in splitList(os.Getenv("PATH")))
        {
            if (d == "")
            {
                continue;
            }
            if (filepath.Join(d, name) is var f && install.Executable(f))
            {
                return f;
            }
        }
        return "";
    }

    /// <summary>Homebrew's folder for one version of Node.js (&lt;prefix&gt;/Cellar/node[@x]/&lt;version&gt;/bin/node):
    /// its prefix and formula; null for any other node.</summary>
    public static (string Prefix, string Formula)? CellarNode(string node)
    {
        if (!strings.HasSuffix(node, "/bin/node"))
        {
            return null;
        }
        string rest = node[..^"/bin/node".Length];
        int i = rest.LastIndexOf("/Cellar/", StringComparison.Ordinal);
        if (i < 0)
        {
            return null;
        }
        string prefix = rest[..i], after = rest[(i + "/Cellar/".Length)..];
        var (formula, version, ok) = strings.Cut(after, "/");
        if (!ok || version == "" || strings.Contains(version, "/") || !(formula == "node" || strings.HasPrefix(formula, "node@")))
        {
            return null;
        }
        if (prefix == "")
        {
            prefix = "/";
        }
        return (prefix, formula);
    }

    /// <summary>Not Homebrew's folder for this version of Node.js, which an upgrade removes: a link Homebrew keeps
    /// across its versions that leads to the same Node.js (node-path.ts of the TypeScript gasho-hub). realpath gives a
    /// path's real path, null when it cannot.</summary>
    public static string StableNode(string node, Func<string, string?> realpath)
    {
        if (CellarNode(node) is not var (prefix, formula))
        {
            return node;
        }
        if (realpath(node) is not { } target)
        {
            return node;
        }
        string @base = prefix == "/" ? "" : prefix;
        foreach (var link in (string[])[@base + "/opt/" + formula + "/bin/node", @base + "/bin/node"])
        {
            if (realpath(link) is { } r && r == target)
            {
                return link;
            }
        }
        return node;
    }

    static string? realpath(string f)
    {
        try
        {
            return filepath.Abs(filepath.EvalSymlinks(f));
        }
        catch (GoError)
        {
            return null;
        }
    }

    /// <summary>The Node.js the service runs a TypeScript version with (when `current` goes back to one): the first
    /// node on PATH, as a path Homebrew keeps; "node" when there is none.</summary>
    public static string Node()
    {
        string node = Which("node");
        if (node == "")
        {
            return "node";
        }
        return StableNode(realpath(node) ?? node, realpath);
    }

    /// <summary>The name of the user running this (os.userInfo().username).</summary>
    public static string UserName()
    {
        string u = Environment.UserName;
        return u != "" ? u : os.Getenv("USER");
    }

    /// <summary>Says how to keep a user service running while its user is logged out (Linux, when lingering is off).
    /// </summary>
    public static void LingerHint()
    {
        if (goos != "linux")
        {
            return;
        }
        string u = UserName();
        var output = new StringBuilder();
        if (Run(["loginctl", "show-user", u, "-p", "Linger", "--value"], show: false, output) is null && strings.TrimSpace(output.ToString()) == "no")
        {
            Console.Out.Write("to keep it running while you are logged out: loginctl enable-linger " + u + "\n");
        }
    }

    /// <summary>Writes the service's file, keeping a different one before it as &lt;file&gt;.bak. It says whether it
    /// changed.</summary>
    public static bool WriteFile(string file, string text)
    {
        byte[] data = utf8.Encode(text);
        byte[]? old = null;
        try
        {
            old = System.IO.File.ReadAllBytes(file);
        }
        catch (Exception e) when (fileError(e))
        {
        }
        if (old is not null && old.AsSpan().SequenceEqual(data))
        {
            return false;
        }
        string dir = filepath.Dir(file);
        try
        {
            MkdirAll(dir);
        }
        catch (Exception e) when (fileError(e))
        {
            throw new GoError(dir + ": " + syscall.ErrorText(e), e);
        }
        if (old is not null)
        {
            try
            {
                WriteFileMode(file + ".bak", old);
            }
            catch (Exception e) when (fileError(e))
            {
                throw new GoError(file + ".bak: " + syscall.ErrorText(e), e);
            }
            Console.Out.Write("kept the old file as " + file + ".bak\n");
        }
        try
        {
            WriteFileMode(file, data);
        }
        catch (Exception e) when (fileError(e))
        {
            throw new GoError(file + ": " + syscall.ErrorText(e), e);
        }
        Console.Out.Write("wrote " + file + "\n");
        return true;
    }

    /// <summary>Whether e is an error of the file system (or of a call of the system).</summary>
    internal static bool fileError(Exception e) => e is IOException or UnauthorizedAccessException or syscall.Errno;

    /// <summary>os.MkdirAll(dir, 0o755): the folders above made first; a name of dir that is there but no folder is
    /// syscall.ENOTDIR.</summary>
    internal static void MkdirAll(string dir)
    {
        if (Directory.Exists(dir))
        {
            return;
        }
        if (System.IO.File.Exists(dir))
        {
            throw new syscall.Errno(syscall.ENOTDIR);
        }
        int i = dir.Length;
        while (i > 0 && dir[i - 1] == '/')
        {
            i--;
        }
        int j = i;
        while (j > 0 && dir[j - 1] != '/')
        {
            j--;
        }
        if (j > 1)
        {
            MkdirAll(dir[..(j - 1)]);
        }
        if (OperatingSystem.IsWindows())
        {
            Directory.CreateDirectory(dir);
            return;
        }
        Directory.CreateDirectory(dir, Mode755);
    }

    /// <summary>os.WriteFile(file, data, mode): a file made with mode (less the umask), or one there emptied first, which
    /// keeps its own.</summary>
    internal static void WriteFileMode(string file, byte[] data, UnixFileMode mode = Mode644)
    {
        var options = new FileStreamOptions { Mode = FileMode.Create, Access = FileAccess.Write };
        if (!OperatingSystem.IsWindows())
        {
            options.UnixCreateMode = mode;
        }
        using var f = new FileStream(file, options);
        f.Write(data);
    }

    /// <summary>0o755 and 0o644.</summary>
    internal const UnixFileMode Mode755 = (UnixFileMode)0b111_101_101, Mode644 = (UnixFileMode)0b110_100_100;

    /// <summary>Whether another program has host:port already (another Gasho server, or gasho-web): it answers there,
    /// or the port cannot be listened on (package port).</summary>
    public static bool PortInUse(string host, int p) => port.InUse(host, p);
}
