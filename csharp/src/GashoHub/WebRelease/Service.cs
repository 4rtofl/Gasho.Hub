// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// gasho-web's service (4rtofl/Gasho.Web go/internal/service): installed, stopped and started again, and asked whether
// it answers and where it says the Gasho server is (go/internal/webrelease/service.go).
//
// gasho-web as installed (its own layout and service, which `gasho-web install` and `service install` set up): the
// version that serves no screen starts it once it has moved off gasho-web's port (Ensure), and stops it (Stop) when
// it goes back to a version that serves the screen there itself. Its files are never removed nor written here.

namespace Gasho.Hub.WebRelease;

using System.Net;
using System.Text;
using Gasho.Hub.HubSelf;
using Gasho.Hub.Install;
using Gasho.Hub.Port;
using Gasho.Hub.Release;

public static partial class webrelease
{
    /// <summary>gasho-web's systemd service (4rtofl/Gasho.Web go/internal/service).</summary>
    public const string SystemdUnit = "gasho-web";

    /// <summary>gasho-web's launchd agent's label.</summary>
    public const string LaunchdLabel = "local.gasho.web";

    /// <summary>Where gasho-web says where the Gasho server is.</summary>
    public const string WellKnownPath = "/.well-known/gasho-hub";

    /// <summary>How long `gasho-web install` may take: it waits for the trial of a version it takes over from (its own
    /// GASHO_WEB_PROBATION_MS, 60 s, and two minutes more).</summary>
    public static readonly TimeSpan InstallTimeout = TimeSpan.FromMinutes(5);

    static readonly TimeSpan serviceTimeout = TimeSpan.FromMinutes(2);

    /// <summary>How long gasho-web may take to answer once its service is started.</summary>
    public static TimeSpan AnswerTimeout { get; set; } = TimeSpan.FromSeconds(60);

    /// <summary>How long this Gasho server keeps asking itself through the URL gasho-web tells of (IsThisHub): a relay
    /// may answer 502 until this Gasho server serves (it has its port, and serves once its database is open).</summary>
    public static TimeSpan SelfWait { get; set; } = TimeSpan.FromSeconds(30);

    /// <summary>The system gasho-web's service is for, as Go's runtime.GOOS names it (set by the tests of both).
    /// </summary>
    internal static string goos = runtime.GOOS;

    /// <summary>gasho-web's layout: GASHO_WEB_HOME, else $XDG_DATA_HOME/gasho/web (~/.local/share/gasho/web).</summary>
    public static string WebRoot()
    {
        if (os.Getenv("GASHO_WEB_HOME") is { Length: > 0 } root)
        {
            return root;
        }
        string data = os.Getenv("XDG_DATA_HOME");
        if (data == "")
        {
            data = filepath.Join(install.HomeDir(), ".local", "share");
        }
        return filepath.Join(data, "gasho", "web");
    }

    /// <summary>The gasho-web installed (`current`'s); null when there is none.</summary>
    public static string? Installed()
    {
        string program = filepath.Join(WebRoot(), "current", Program);
        return install.Executable(program) ? program : null;
    }

    /// <summary>gasho-web's service's file; null on a system without systemd or launchd.</summary>
    public static string? ServiceFile()
    {
        string home = install.HomeDir();
        switch (goos)
        {
            case "linux":
                string config = os.Getenv("XDG_CONFIG_HOME");
                if (config == "")
                {
                    config = filepath.Join(home, ".config");
                }
                return filepath.Join(config, "systemd", "user", SystemdUnit + ".service");
            case "darwin":
                return filepath.Join(home, "Library", "LaunchAgents", LaunchdLabel + ".plist");
        }
        return null;
    }

    static string launchdTarget() => $"gui/{syscall.Getuid()}/{LaunchdLabel}";

    /// <summary>Stop gasho-web's service and keep it from starting with the machine (or the login), its file left as it
    /// is: systemd's stop and disable; launchd's bootout (it may fail: the agent was not loaded) and disable.</summary>
    public static List<List<string>> StopCommands()
    {
        if (goos == "darwin")
        {
            return [["launchctl", "bootout", launchdTarget()], ["launchctl", "disable", launchdTarget()]];
        }
        return [["systemctl", "--user", "stop", SystemdUnit], ["systemctl", "--user", "disable", SystemdUnit]];
    }

    /// <summary>Undo StopCommands' disable, before gasho-web's `service install` starts it again (launchd refuses to
    /// bootstrap an agent disabled; systemd's is enabled by `service install` itself).</summary>
    public static List<List<string>> EnableCommands()
    {
        if (goos == "darwin")
        {
            return [["launchctl", "enable", launchdTarget()]];
        }
        return [];
    }

    static async Task runQuiet(List<string> argv, TimeSpan timeout, CancellationToken ct)
    {
        Ran ran;
        try
        {
            ran = await Run(argv, "", null, timeout, ct).ConfigureAwait(false);
        }
        catch (GoError e)
        {
            throw new GoError($"{string.Join(' ', argv)}: {e.Message}", e);
        }
        // exec.CommandContext kills it once its time is past: Go's error says so.
        string? err = ran.TimedOut ? "signal: killed" : ran.Err;
        if (err is not null)
        {
            throw new GoError($"{string.Join(' ', argv)}: {err}{tail(Text(ran.Combined))}");
        }
    }

    /// <summary>Stops gasho-web's service, if it is set up, so that its port is free for a version that serves the
    /// screen itself: it does not start again with the machine. What failed is said; the steps after it are run anyway.
    /// </summary>
    public static async Task Stop(CancellationToken ct)
    {
        if (ServiceFile() is not { } file || !install.IsFile(file))
        {
            return;
        }
        var errs = new List<string>();
        var commands = StopCommands();
        for (int i = 0; i < commands.Count; i++)
        {
            try
            {
                await runQuiet(commands[i], serviceTimeout, ct).ConfigureAwait(false);
            }
            // launchd's bootout fails when the agent is not loaded.
            catch (GoError e) when (!(goos == "darwin" && i == 0))
            {
                errs.Add(e.Message);
            }
            catch (GoError)
            {
            }
        }
        if (errs.Count > 0)
        {
            // errors.Join.
            throw new GoError(string.Join('\n', errs));
        }
    }

    /// <summary>Whether gasho-web answers ConfigPath on port of the loopback (as any version, or 403: its
    /// GASHO_ALLOW_NETS leaves the loopback out), waiting up to wait.</summary>
    public static async Task<bool> Answers(int port, TimeSpan wait, CancellationToken ct)
    {
        string u = "http://" + Port.port.JoinHostPort("127.0.0.1", port) + ConfigPath;
        DateTime until = DateTime.UtcNow + wait;
        while (true)
        {
            try
            {
                if ((await answers(u, "", ct).ConfigureAwait(false)).Answered)
                {
                    return true;
                }
            }
            catch (OperationCanceledException)
            {
                return false;
            }
            if (DateTime.UtcNow >= until || ct.IsCancellationRequested)
            {
                return false;
            }
            try
            {
                await Task.Delay(500, ct).ConfigureAwait(false);
            }
            catch (OperationCanceledException)
            {
                return false;
            }
        }
    }

    /// <summary>The URL of the Gasho server gasho-web on port says it is (WellKnownPath, asked on the loopback); null
    /// with no error when it does not tell the loopback (403).</summary>
    public static async Task<Uri?> HubSaid(int port, CancellationToken ct)
    {
        string u = "http://" + Port.port.JoinHostPort("127.0.0.1", port) + WellKnownPath;
        int status;
        byte[] body;
        try
        {
            using var req = new HttpRequestMessage(HttpMethod.Get, u);
            using var res = await client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct).ConfigureAwait(false);
            status = (int)res.StatusCode;
            body = await release.ReadLimited(res, 64 * 1024, ct).ConfigureAwait(false);
        }
        catch (Exception e) when (e is HttpRequestException or IOException || (e is OperationCanceledException && !ct.IsCancellationRequested))
        {
            throw new GoError(release.NetError(e), e);
        }
        if (status == (int)HttpStatusCode.Forbidden)
        {
            return null;
        }
        if (status != (int)HttpStatusCode.OK || !field(body, "hub", out object? said) || said is not (null or string))
        {
            throw new GoError($"{WellKnownPath} が HTTP {status} で答えました");
        }
        string hub = said as string ?? "";
        if (!Uri.TryCreate(hub, UriKind.Absolute, out Uri? url) || url.Authority == "" || url.Scheme is not ("http" or "https"))
        {
            throw new GoError($"{WellKnownPath} が Gasho サーバーの所を言いませんでした（{quote(hub)}）");
        }
        return url;
    }

    /// <summary>%q of a string: in double quotes, with Go's escapes.</summary>
    static string quote(string s)
    {
        var b = new StringBuilder("\"");
        foreach (Rune r in s.EnumerateRunes())
        {
            switch (r.Value)
            {
                case '"':
                    b.Append("\\\"");
                    break;
                case '\\':
                    b.Append("\\\\");
                    break;
                case '\n':
                    b.Append("\\n");
                    break;
                case '\t':
                    b.Append("\\t");
                    break;
                case '\r':
                    b.Append("\\r");
                    break;
                case < 0x20 or 0x7f:
                    b.Append($"\\x{r.Value:x2}");
                    break;
                default:
                    b.Append(r.ToString());
                    break;
            }
        }
        return b.Append('"').ToString();
    }

    /// <summary>A URL as Go's url.URL.String writes it: as it was given.</summary>
    static string shown(Uri u) => u.OriginalString;

    /// <summary>url.URL.JoinPath(elem): the path of u and elem, cleaned (a trailing slash of elem kept).</summary>
    static Uri joinPath(Uri u, string elem)
    {
        string path = u.AbsolutePath;
        string joined = filepath.Clean("/" + path + "/" + elem);
        if (elem.EndsWith('/') && !joined.EndsWith('/'))
        {
            joined += "/";
        }
        return new Uri(u.GetLeftPart(UriPartial.Authority) + joined + u.Query);
    }

    // The HTTP client of IsThisHub: no redirect followed (a relay's sign-in, say), 5 seconds for each request.
    static readonly HttpClient selfClient = new(new SocketsHttpHandler { AllowAutoRedirect = false, UseCookies = false })
    {
        Timeout = TimeSpan.FromSeconds(5),
    };

    /// <summary>Checks that hub, the URL gasho-web tells of, reaches this Gasho server, directly or through a relay
    /// (Tailscale Serve and the like): asked there with this start's mark (package hubself), it answers "self": true.
    /// Another Gasho server, or anything else, does not. Not followed: a redirect (a relay's sign-in, say).</summary>
    public static async Task IsThisHub(Uri hub, CancellationToken ct)
    {
        Uri health = joinPath(hub, hubself.HealthPath);
        async Task<(bool Retry, GoError? Err)> ask()
        {
            int status;
            byte[] body;
            try
            {
                using var req = new HttpRequestMessage(HttpMethod.Get, health);
                req.Headers.TryAddWithoutValidation(hubself.Header, hubself.Mark());
                using var res = await selfClient.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct).ConfigureAwait(false);
                status = (int)res.StatusCode;
                body = await release.ReadLimited(res, 64 * 1024, ct).ConfigureAwait(false);
            }
            catch (Exception e) when (e is HttpRequestException or IOException || (e is OperationCanceledException && !ct.IsCancellationRequested))
            {
                return (true, new GoError(release.NetError(e), e));
            }
            if (status >= 500)
            {
                return (true, new GoError($"HTTP {status} で答えました"));
            }
            if (status != (int)HttpStatusCode.OK || !field(body, "self", out object? self) || self is not (null or bool) || self is not true)
            {
                return (false, new errNotThisHub(status));
            }
            return (false, null);
        }
        DateTime until = DateTime.UtcNow + SelfWait;
        while (true)
        {
            var (retry, err) = await ask().ConfigureAwait(false);
            if (err is null)
            {
                return;
            }
            if (!retry || DateTime.UtcNow >= until || ct.IsCancellationRequested)
            {
                throw err;
            }
            try
            {
                await Task.Delay(500, ct).ConfigureAwait(false);
            }
            catch (OperationCanceledException)
            {
                throw err;
            }
        }
    }

    /// <summary>What answered at the URL is not this Gasho server.</summary>
    internal sealed class errNotThisHub(int status) : GoError($"HTTP {status} で答えましたが、この Gasho サーバーではありません");

    /// <summary>Has gasho-web serve the screen on webPort, telling of the Gasho server on hubPort: the gasho-web in
    /// web-release/ is installed (its `install`, as install.sh runs it) and taken away from there; then, unless gasho-web
    /// answers already, its service is enabled again and started (`service install`). It ends once gasho-web answers and
    /// tells of a URL that reaches this Gasho server (IsThisHub; hubPort is said when it does not). log takes what it
    /// says.</summary>
    public static async Task Ensure(install.Layout l, int webPort, int hubPort, Action<string> log, CancellationToken ct)
    {
        Prepared? prepared = Find(l);
        if (prepared is { } p)
        {
            log($"installing gasho-web {p.Version} from {p.Dir}");
            try
            {
                await runLogged([p.Program(), "install"], p.Dir, InstallTimeout, log, ct).ConfigureAwait(false);
            }
            catch (GoError e)
            {
                // gasho-web's install ends with 1 when the version it took over from came back: it runs still.
                if (!await Answers(webPort, TimeSpan.Zero, ct).ConfigureAwait(false))
                {
                    throw new GoError($"gasho-web {p.Version} を入れられませんでした：{e.Message}", e);
                }
                log($"gasho-web {p.Version} did not take over, the version before runs: {e.Message}");
            }
        }
        // Not answering (yet): its service, stopped and disabled as this Gasho server went back to a version that served the
        // screen, is not started again by an install of the version installed already. `service install` starts it, or
        // restarts it when it runs already.
        if (!await Answers(webPort, TimeSpan.Zero, ct).ConfigureAwait(false))
        {
            string program = Installed() ?? throw new GoError($"gasho-web が入っていません（{filepath.Join(WebRoot(), "current")}）。{InstallCommand()} で入れてください。");
            foreach (var argv in EnableCommands())
            {
                try
                {
                    await runQuiet(argv, serviceTimeout, ct).ConfigureAwait(false);
                }
                catch (GoError e)
                {
                    throw new GoError($"gasho-web の常駐を有効にできませんでした：{e.Message}", e);
                }
            }
            log("starting gasho-web's service");
            try
            {
                await runLogged([program, "service", "install"], filepath.Dir(program), serviceTimeout, log, ct).ConfigureAwait(false);
            }
            catch (GoError e)
            {
                throw new GoError($"gasho-web の常駐を始められませんでした：{e.Message}", e);
            }
            if (!await Answers(webPort, AnswerTimeout, ct).ConfigureAwait(false))
            {
                throw new GoError($"gasho-web が {(int)AnswerTimeout.TotalSeconds} 秒のうちに {webPort} で答えませんでした。");
            }
        }
        Uri? hub;
        try
        {
            hub = await HubSaid(webPort, ct).ConfigureAwait(false);
        }
        catch (GoError e)
        {
            throw new GoError($"gasho-web に Gasho サーバーの所を尋ねられませんでした：{e.Message}", e);
        }
        // Not the port compared: a relay between gasho-web's GASHO_HUB_URL and this port gives another (Gasho.Hub#36).
        if (hub is not null)
        {
            try
            {
                await IsThisHub(hub, ct).ConfigureAwait(false);
            }
            catch (errNotThisHub e)
            {
                throw new GoError($"gasho-web が教える Gasho サーバー（{shown(hub)}）が、この Gasho サーバー（ポート {hubPort}）ではありません（{e.Message}）。gasho-web の web.env の GASHO_HUB_URL を直してください。", e);
            }
            catch (GoError e)
            {
                throw new GoError($"gasho-web が教える Gasho サーバー（{shown(hub)}）につながりませんでした：{e.Message}。gasho-web の web.env の GASHO_HUB_URL と、その先の中継を確かめてください。", e);
            }
            log($"gasho-web tells of {shown(hub)}, which reaches this Gasho server");
        }
        if (prepared is not null)
        {
            try
            {
                Remove(l);
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException)
            {
                log($"could not remove {Dir(l)}: {e.Message}");
            }
        }
        log($"gasho-web serves the screen on port {webPort}");
    }

    // runLogged runs a gasho-web command (with Env), giving what it says to log line by line.
    static async Task runLogged(List<string> argv, string dir, TimeSpan timeout, Action<string> log, CancellationToken ct)
    {
        var ran = await Run(argv, dir, Env(), timeout, ct).ConfigureAwait(false);
        string output = Text(ran.Combined);
        foreach (string line in strings.TrimSpace(output).Split('\n'))
        {
            if (line != "")
            {
                log("gasho-web: " + line);
            }
        }
        if (ran.TimedOut)
        {
            throw errors.New("時間がかかりすぎたので止めました");
        }
        if (ran.Err is { } err)
        {
            throw new GoError(err + tail(output));
        }
    }
}
