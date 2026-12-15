// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package webrelease gets gasho-web (4rtofl/Gasho.Web), the screen of Gasho, ready for the update that moves the Gasho
// server off port 7740 (4rtofl/Gasho.Epic#4, Gasho.Hub#29). The version that serves the screen still (1.1.x) takes
// the latest release of gasho-web from where its install.sh takes it, checks its size and SHA-256, unpacks it in
// web-release/<version>/ of its layout, and runs it once on a free port of the loopback to see that it starts and
// serves. It installs nothing: gasho-web's own folders, its service and ~/.local/bin are left as they are, so that
// nothing of gasho-web runs (or starts with the machine, racing for 7740) while this version serves the screen. The
// version the update switches to runs that gasho-web's `install` once it has moved off 7740, as install.sh would.
//
// web-release/ holds one version at most. Whatever fails, it is removed: nothing is left half done.
//
// This file is go/internal/webrelease/webrelease.go; Service.cs is service.go.

namespace Gasho.Hub.WebRelease;

using System.Collections;
using System.Diagnostics;
using System.Net;
using System.Text;
using Gasho.Hub.Install;
using Gasho.Hub.Json;
using Gasho.Hub.Port;
using Gasho.Hub.Release;

public static partial class webrelease
{
    /// <summary>Where gasho-web's releases are (the name and default of gasho-web's install.sh).</summary>
    public const string ReleasesEnv = "GASHO_WEB_RELEASES";

    /// <summary>gasho.4rtofl.org/web.</summary>
    public const string DefaultReleases = "https://gasho.4rtofl.org/web";

    /// <summary>gasho-web's program in a release.</summary>
    public const string Program = "gasho-web";

    /// <summary>gasho-web's screen, beside its program.</summary>
    public const string Web = "web";

    /// <summary>What gasho-web answers with its version (and where the screen connects).</summary>
    public const string ConfigPath = "/web/config.json";

    static readonly TimeSpan versionTimeout = TimeSpan.FromSeconds(30);
    static readonly TimeSpan stopTimeout = TimeSpan.FromSeconds(5);

    /// <summary>How long gasho-web may take to answer when it is tried.</summary>
    public static TimeSpan StartTimeout { get; set; } = TimeSpan.FromSeconds(30);

    /// <summary>GASHO_WEB_RELEASES, else gasho.4rtofl.org/web, without a trailing slash.</summary>
    public static string ReleasesBase() => os.Getenv(ReleasesEnv) is { Length: > 0 } b ? b.TrimEnd('/') : DefaultReleases;

    /// <summary>How to install gasho-web by hand.</summary>
    public static string InstallCommand() => "curl -fsSL " + ReleasesBase() + "/install.sh | sh";

    /// <summary>web-release/ of the layout.</summary>
    public static string Dir(install.Layout l) => filepath.Join(l.Root, "web-release");

    /// <summary>The gasho-web in web-release/.</summary>
    public record struct Prepared
    {
        public Prepared()
        {
        }

        /// <summary>Its version.</summary>
        public string Version { get; set; } = "";

        /// <summary>Its folder (web-release/&lt;version&gt;), with gasho-web and web/ side by side.</summary>
        public string Dir { get; set; } = "";

        /// <summary>Its gasho-web.</summary>
        public readonly string Program() => filepath.Join(Dir, webrelease.Program);
    }

    /// <summary>Whether dir holds a whole release of gasho-web: gasho-web that may be run, and its screen.</summary>
    public static bool Whole(string dir) =>
        install.Executable(filepath.Join(dir, Program)) && install.IsFile(filepath.Join(dir, Web, "index.html"));

    /// <summary>The gasho-web in web-release/; null when there is none, or it is not whole. A hidden folder (one being
    /// put together) is not one.</summary>
    public static Prepared? Find(install.Layout l)
    {
        foreach (string name in readDir(Dir(l)))
        {
            if (!install.IsVersion(name))
            {
                continue;
            }
            string dir = filepath.Join(Dir(l), name);
            if (Whole(dir))
            {
                return new Prepared { Version = name, Dir = dir };
            }
        }
        return null;
    }

    // os.ReadDir: the names in dir, sorted; none when it cannot be read.
    static List<string> readDir(string dir)
    {
        List<string> names;
        try
        {
            names = [.. Directory.EnumerateFileSystemEntries(dir).Select(Path.GetFileName).OfType<string>()];
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            return [];
        }
        names.Sort(StringComparer.Ordinal);
        return names;
    }

    /// <summary>Removes web-release/ and all in it.</summary>
    public static void Remove(install.Layout l) => removeAll(Dir(l));

    // os.RemoveAll: path and all in it (a link itself, not what it leads to); nothing when it is not there.
    static void removeAll(string path)
    {
        var info = new FileInfo(path);
        if (info.LinkTarget is not null || info.Exists)
        {
            File.Delete(path);
        }
        else if (Directory.Exists(path))
        {
            Directory.Delete(path, recursive: true);
        }
    }

    static void removeQuietly(string path, bool all)
    {
        try
        {
            if (all)
            {
                removeAll(path);
            }
            else if (File.Exists(path))
            {
                File.Delete(path);
            }
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
        }
    }

    /// <summary>The environment gasho-web is run with: this process's, without the Gasho server's settings (hub.env is
    /// read into it, and gasho-web would take a value set in the environment over its own web.env) nor the marks of the
    /// service (gasho-web would take itself for its own service). gasho-web's own GASHO_WEB_HOME, GASHO_WEB_ENV and
    /// GASHO_WEB_RELEASES are kept; extra (NAME=value) is added.</summary>
    public static List<string> Env(params string[] extra)
    {
        string[] keep = ["GASHO_WEB_HOME", "GASHO_WEB_ENV", ReleasesEnv];
        string[] drop = ["INVOCATION_ID", "XPC_SERVICE_NAME", "LISTEN_FDS", "LISTEN_PID", "NOTIFY_SOCKET"];
        var output = new List<string>();
        foreach (DictionaryEntry kv in Environment.GetEnvironmentVariables())
        {
            string name = (string)kv.Key;
            if (drop.Contains(name) || (name.StartsWith("GASHO_", StringComparison.Ordinal) && !keep.Contains(name)))
            {
                continue;
            }
            output.Add(name + "=" + (string?)kv.Value);
        }
        output.AddRange(extra);
        return output;
    }

    /// <summary>Puts the latest release of gasho-web (from base, as ReleasesBase) in web-release/, in place of what is
    /// there, and checks that it starts (Check). The error says why not, in words for the screen; web-release/ is
    /// removed then.</summary>
    public static async Task<Prepared> Prepare(install.Layout l, string @base, CancellationToken ct)
    {
        try
        {
            return await prepare(l, @base, ct).ConfigureAwait(false);
        }
        catch (Exception)
        {
            removeQuietly(Dir(l), all: true);
            throw;
        }
    }

    static async Task<Prepared> prepare(install.Layout l, string @base, CancellationToken ct)
    {
        release.Manifest? found;
        try
        {
            found = await release.FetchLatest(@base, ct).ConfigureAwait(false);
        }
        catch (GoError e)
        {
            throw new GoError($"gasho-web のリリースを調べられませんでした：{e.Message}", e);
        }
        if (found is not { } manifest)
        {
            throw new GoError($"gasho-web のリリースがまだありません（{@base}/latest.json が 404）。");
        }
        string v = manifest.Version;
        string machine = install.Machine();
        if (!manifest.Platforms.TryGetValue(machine, out release.Asset asset))
        {
            throw new GoError($"gasho-web {v} には、このマシン（{machine}）のものがありません。");
        }
        try
        {
            Remove(l);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw new GoError($"{Dir(l)}: {syscall.ErrorText(e)}", e);
        }
        string root = Dir(l);
        string staged = filepath.Join(root, $".{v}-{Environment.ProcessId}-{base36(DateTimeOffset.UtcNow.ToUnixTimeMilliseconds())}");
        string tarball = staged + ".tar.gz";
        try
        {
            mkdir(root, all: true);
            try
            {
                await release.Download(release.AssetURL(@base, v, asset), asset, tarball, ct).ConfigureAwait(false);
            }
            catch (GoError e)
            {
                throw new GoError($"gasho-web {v} を取ってこられませんでした：{e.Message}", e);
            }
            mkdir(staged, all: false);
            try
            {
                release.Unpack(tarball, staged);
            }
            catch (GoError e)
            {
                throw new GoError($"gasho-web {v} を展開できませんでした：{e.Message}", e);
            }
            if (!Whole(staged))
            {
                throw new GoError($"gasho-web {v} の tarball に、gasho-web と web/index.html がそろっていません。");
            }
            await Check(staged, v, ct).ConfigureAwait(false);
            string dir = filepath.Join(root, v);
            try
            {
                Rename(staged, dir);
            }
            catch (syscall.Errno e)
            {
                throw new GoError($"{dir}: {e.Message}", e);
            }
            return new Prepared { Version = v, Dir = dir };
        }
        finally
        {
            removeQuietly(tarball, all: false);
            removeQuietly(staged, all: true);
        }
    }

    // os.MkdirAll(dir, 0o755) (all), or os.Mkdir, which refuses a folder that is there.
    static void mkdir(string dir, bool all)
    {
        if (!all && (Directory.Exists(dir) || File.Exists(dir)))
        {
            throw new GoError($"{dir}: file exists");
        }
        try
        {
            release.MkdirAll(dir);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw new GoError($"{dir}: {syscall.ErrorText(e)}", e);
        }
    }

    // strconv.FormatInt(n, 36).
    static string base36(long n)
    {
        if (n <= 0)
        {
            return "0";
        }
        var b = new StringBuilder();
        for (; n > 0; n /= 36)
        {
            b.Insert(0, "0123456789abcdefghijklmnopqrstuvwxyz"[(int)(n % 36)]);
        }
        return b.ToString();
    }

    /// <summary>Runs the gasho-web in dir: it says version v to `version`, and `start` on a free port of the loopback
    /// answers ConfigPath as that version (or 403: its GASHO_ALLOW_NETS leaves the loopback out) before StartTimeout;
    /// then it is stopped. It reads its own web.env as the service will, so that a mistake there is found now.</summary>
    public static async Task Check(string dir, string v, CancellationToken ct)
    {
        string program = filepath.Join(dir, Program);
        string said;
        try
        {
            said = await runVersion(program, dir, ct).ConfigureAwait(false);
        }
        catch (GoError e)
        {
            throw new GoError($"gasho-web {v} が起動しませんでした：{e.Message}", e);
        }
        if (said != v)
        {
            if (said == "")
            {
                said = "不明な版";
            }
            throw new GoError($"取ってきた gasho-web が {v} ではなく {said} でした。");
        }
        int p;
        try
        {
            p = freePort();
        }
        catch (Exception e) when (e is System.Net.Sockets.SocketException or GoError)
        {
            throw new GoError($"gasho-web {v} を試すポートを用意できませんでした：{e.Message}", e);
        }
        await tryStart(program, dir, v, p, ct).ConfigureAwait(false);
    }

    static async Task<string> runVersion(string program, string dir, CancellationToken ct)
    {
        var ran = await Run([program, "version"], dir, Env(), versionTimeout, ct).ConfigureAwait(false);
        if (ran.TimedOut)
        {
            throw errors.New("時間がかかりすぎたので止めました");
        }
        if (ran.Err is { } err)
        {
            throw new GoError(err + tail(Text(ran.Stderr)));
        }
        string[] lines = strings.TrimSpace(Text(ran.Stdout)).Split('\n');
        return strings.TrimSpace(lines[^1]);
    }

    /// <summary>The end of what a program said, for a message: "" when it said nothing.</summary>
    internal static string tail(string said)
    {
        string[] lines = strings.TrimSpace(said).Split('\n');
        string text = strings.TrimSpace(string.Join('\n', lines[Math.Max(0, lines.Length - 5)..]));
        return text == "" ? "" : "：" + text;
    }

    static int freePort()
    {
        using var ln = port.Listen("127.0.0.1", 0);
        return ((IPEndPoint)ln.LocalEndPoint!).Port;
    }

    // The HTTP client of the checks: redirects followed, 5 seconds for each request.
    static readonly HttpClient client = new(new SocketsHttpHandler { AllowAutoRedirect = true, MaxAutomaticRedirections = 10, UseCookies = false })
    {
        Timeout = TimeSpan.FromSeconds(5),
    };

    static async Task tryStart(string program, string dir, string v, int p, CancellationToken ct)
    {
        Process c;
        try
        {
            c = Start(Command([program, "start"], dir, Env("GASHO_WEB_HOST=127.0.0.1", "GASHO_WEB_PORT=" + p)));
        }
        catch (GoError e)
        {
            throw new GoError($"gasho-web {v} が起動しませんでした：{e.Message}", e);
        }
        using (c)
        {
            // What it says, read while it runs.
            var said = new MemoryStream();
            var gate = new Lock();
            async Task copy(Stream from)
            {
                byte[] buf = new byte[16 * 1024];
                int n;
                while ((n = await from.ReadAsync(buf).ConfigureAwait(false)) > 0)
                {
                    lock (gate)
                    {
                        said.Write(buf, 0, n);
                    }
                }
            }
            string saidText()
            {
                lock (gate)
                {
                    return Encoding.UTF8.GetString(said.GetBuffer(), 0, (int)said.Length);
                }
            }
            var reading = Task.WhenAll(copy(c.StandardOutput.BaseStream), copy(c.StandardError.BaseStream));
            // c.Wait: it ended, and what it said is read whole.
            async Task wait()
            {
                await c.WaitForExitAsync(CancellationToken.None).ConfigureAwait(false);
                await reading.ConfigureAwait(false);
            }
            var ended = wait();
            bool stopped = false;
            try
            {
                string url = "http://" + port.JoinHostPort("127.0.0.1", p) + ConfigPath;
                DateTime until = DateTime.UtcNow + StartTimeout;
                string last = "";
                while (true)
                {
                    var (answered, why) = await answers(url, v, ct).ConfigureAwait(false);
                    if (answered)
                    {
                        return;
                    }
                    if (why != "")
                    {
                        last = why;
                    }
                    var tick = Task.Delay(200, ct);
                    if (await Task.WhenAny(ended, tick).ConfigureAwait(false) == ended)
                    {
                        stopped = true;
                        throw new GoError($"gasho-web {v} が起動してすぐ止まりました（{fmt.V(c.ExitCode == 0 ? null : "exit status " + c.ExitCode)}）{tail(saidText())}");
                    }
                    await tick.ConfigureAwait(false);
                    if (DateTime.UtcNow >= until)
                    {
                        if (last == "")
                        {
                            last = "答えがありません";
                        }
                        throw new GoError($"gasho-web {v} が {(int)StartTimeout.TotalSeconds} 秒のうちに {ConfigPath} に答えませんでした（{last}）{tail(saidText())}");
                    }
                }
            }
            finally
            {
                if (!stopped)
                {
                    Signal(c.Id, SIGTERM);
                    if (await Task.WhenAny(ended, Task.Delay(stopTimeout, CancellationToken.None)).ConfigureAwait(false) != ended)
                    {
                        try
                        {
                            c.Kill();
                        }
                        catch (InvalidOperationException)
                        {
                        }
                        await ended.ConfigureAwait(false);
                    }
                }
            }
        }
    }

    /// <summary>Whether url is gasho-web v's ConfigPath (any version's when v is ""), or why not ("" while nothing
    /// listens yet).</summary>
    static async Task<(bool Answered, string Why)> answers(string url, string v, CancellationToken ct)
    {
        int status;
        byte[] body;
        try
        {
            using var req = new HttpRequestMessage(HttpMethod.Get, url);
            using var res = await client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct).ConfigureAwait(false);
            status = (int)res.StatusCode;
            body = await release.ReadLimited(res, 64 * 1024, ct).ConfigureAwait(false);
        }
        catch (Exception e) when (e is HttpRequestException or IOException || (e is OperationCanceledException && !ct.IsCancellationRequested))
        {
            return (false, "");
        }
        if (status == (int)HttpStatusCode.Forbidden)
        {
            return (true, "");
        }
        if (status != (int)HttpStatusCode.OK || !field(body, "version", out object? version) || version is not (null or string))
        {
            return (false, $"HTTP {status}");
        }
        string said = version as string ?? "";
        if (v != "" && said != v)
        {
            return (false, $"版が {said} でした");
        }
        return (true, "");
    }

    /// <summary>json.Unmarshal(body, &amp;struct{ X T `json:"name"` }) of one field: false when body is not JSON, or
    /// not an object (null is one, with the field left out); value is the field's (the key matched exactly, or else
    /// without regard to case, as Go matches it), null when it is not there.</summary>
    internal static bool field(byte[] body, string name, out object? value)
    {
        value = null;
        if (!json.TryUnmarshal(body, out object? v))
        {
            return false;
        }
        if (v is null)
        {
            return true;
        }
        if (v is not Dictionary<string, object?> m)
        {
            return false;
        }
        if (m.TryGetValue(name, out value))
        {
            return true;
        }
        foreach (var (k, x) in m)
        {
            if (string.Equals(k, name, StringComparison.OrdinalIgnoreCase))
            {
                value = x;
                return true;
            }
        }
        return true;
    }
}
