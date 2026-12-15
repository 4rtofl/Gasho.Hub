// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/webrelease/service_test.go: gasho-web's service stopped and started again, and asked where the Gasho
// server is. The layout and the home are package install's (4rtofl/Gasho.Hub#212): the tests of them wait for it.

namespace Gasho.Hub.Tests.WebRelease;

using System.Runtime.Versioning;
using Gasho.Hub.Go;
using Gasho.Hub.HubSelf;
using Gasho.Hub.Install;
using Gasho.Hub.Json;
using Gasho.Hub.WebRelease;
using Microsoft.AspNetCore.Http;
using static Gasho.Hub.Tests.WebRelease.WebReleaseTests;

[Collection(EnvCollection.Name)]
[UnsupportedOSPlatform("windows")]
public sealed class ServiceTests : IAsyncDisposable
{
    readonly T t = new();
    readonly List<TestServer> servers = [];
    readonly string goos = webrelease.goos;
    readonly TimeSpan selfWait = webrelease.SelfWait;
    readonly TimeSpan answerTimeout = webrelease.AnswerTimeout;
    string pids = "";

    public async ValueTask DisposeAsync()
    {
        // The processes the fake gasho-web started end with the test.
        if (pids != "" && File.Exists(pids))
        {
            foreach (string line in File.ReadAllText(pids).Split((char[])['\n', ' '], StringSplitOptions.RemoveEmptyEntries))
            {
                if (int.TryParse(line, out int n))
                {
                    webrelease.Signal(n, webrelease.SIGTERM);
                }
            }
        }
        foreach (var s in servers)
        {
            await s.DisposeAsync();
        }
        webrelease.goos = goos;
        webrelease.SelfWait = selfWait;
        webrelease.AnswerTimeout = answerTimeout;
        t.Dispose();
    }

    static CancellationToken ct => TestContext.Current.CancellationToken;

    /// <summary>Makes gasho-web's layout and service be looked for in a temporary home, and systemctl say what it is
    /// asked.</summary>
    string home()
    {
        string root = t.TempDir();
        t.Setenv("HOME", root);
        t.Setenv("XDG_CONFIG_HOME", Path.Combine(root, ".config"));
        t.Setenv("XDG_DATA_HOME", Path.Combine(root, ".local", "share"));
        t.Setenv("GASHO_WEB_HOME", "");
        t.Setenv("GASHO_WEB_ENV", "off");
        webrelease.goos = "linux";
        string bin = t.TempDir();
        string asked = Path.Combine(bin, "asked");
        string systemctl = Path.Combine(bin, "systemctl");
        File.WriteAllText(systemctl, "#!/bin/sh\necho \"$*\" >>" + asked + "\n");
        File.SetUnixFileMode(systemctl, (UnixFileMode)0b111_101_101);
        t.Setenv("PATH", bin + ":" + os.Getenv("PATH"));
        return asked;
    }

    static string said(string file) => File.Exists(file) ? File.ReadAllText(file) : "";

    /// <summary>Where the fake gasho-web says the process it started is; it is ended with the test.</summary>
    void started()
    {
        pids = Path.Combine(t.TempDir(), "pid");
        t.Setenv("FAKE_GASHO_WEB_PID", pids);
    }

    async Task<string> serve(RequestDelegate handler)
    {
        var s = await TestServer.Start(handler);
        servers.Add(s);
        return s.URL;
    }

    /// <summary>A Gasho server: this one (it answers its mark as serve.Allow does) or another (it answers /api/health
    /// without "self"). Its URL is given.</summary>
    Task<string> hub(bool @this) => serve(async c =>
    {
        if (c.Request.Path != hubself.HealthPath)
        {
            c.Response.StatusCode = StatusCodes.Status404NotFound;
            return;
        }
        await c.Response.WriteAsync(json.StringifyString(new Dictionary<string, object?> { ["ok"] = true, ["self"] = @this && hubself.Asks(c.Request) }) + "\n");
    });

    static readonly HttpClient proxyClient = new(new SocketsHttpHandler { AllowAutoRedirect = false, UseCookies = false });

    /// <summary>httputil.NewSingleHostReverseProxy(target): the request sent on to target, 502 when nothing answers
    /// there.</summary>
    static RequestDelegate to(string target) => async c =>
    {
        using var req = new HttpRequestMessage(new HttpMethod(c.Request.Method), target.TrimEnd('/') + c.Request.Path + c.Request.QueryString);
        foreach (var (name, values) in c.Request.Headers)
        {
            if (!string.Equals(name, "Host", StringComparison.OrdinalIgnoreCase))
            {
                req.Headers.TryAddWithoutValidation(name, (IEnumerable<string?>)values);
            }
        }
        HttpResponseMessage res;
        try
        {
            res = await proxyClient.SendAsync(req, c.RequestAborted);
        }
        catch (HttpRequestException)
        {
            c.Response.StatusCode = StatusCodes.Status502BadGateway;
            return;
        }
        using (res)
        {
            c.Response.StatusCode = (int)res.StatusCode;
            foreach (var (name, values) in res.Content.Headers)
            {
                c.Response.Headers[name] = values.ToArray();
            }
            foreach (var (name, values) in res.Headers)
            {
                if (!string.Equals(name, "Transfer-Encoding", StringComparison.OrdinalIgnoreCase))
                {
                    c.Response.Headers[name] = values.ToArray();
                }
            }
            await res.Content.CopyToAsync(c.Response.Body);
        }
    };

    /// <summary>A relay before target on another port (as Tailscale Serve is), its URL given.</summary>
    Task<string> relay(string target) => serve(to(target));

    /// <summary>The fake gasho-web installed (`current`).</summary>
    static void installed()
    {
        string current = Path.Combine(webrelease.WebRoot(), "current");
        Directory.CreateDirectory(current);
        string program = Path.Combine(current, webrelease.Program);
        File.WriteAllText(program, FakeGashoWeb.Script());
        File.SetUnixFileMode(program, (UnixFileMode)0b111_101_101);
    }

    /// <summary>The fake gasho-web got ready in web-release/.</summary>
    static void ready(install.Layout l)
    {
        string dir = Path.Combine(webrelease.Dir(l), "1.0.0");
        Directory.CreateDirectory(Path.Combine(dir, "web"));
        File.WriteAllText(Path.Combine(dir, "web", "index.html"), "");
        string program = Path.Combine(dir, webrelease.Program);
        File.WriteAllText(program, FakeGashoWeb.Script());
        File.SetUnixFileMode(program, (UnixFileMode)0b111_101_101);
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestStoppingGashoWebStopsAndDisablesItsServiceWhenThereIsOne()
    {
        string asked = home();
        await webrelease.Stop(ct);
        Assert.Equal("", said(asked));
        string unit = webrelease.ServiceFile()!;
        Directory.CreateDirectory(Path.GetDirectoryName(unit)!);
        File.WriteAllText(unit, "");
        await webrelease.Stop(ct);
        Assert.Equal("--user stop gasho-web\n--user disable gasho-web\n", said(asked));
        // The unit is left as it is.
        Assert.True(install.IsFile(unit), "the unit is gone");
    }

    [Fact]
    public void TestLaunchdIsAskedToBootOutAndDisableGashoWeb()
    {
        webrelease.goos = "darwin";
        string target = "gui/" + syscall.Getuid() + "/local.gasho.web";
        var got = webrelease.StopCommands();
        Assert.Equal(2, got.Count);
        Assert.Equal("launchctl bootout " + target, string.Join(' ', got[0]));
        Assert.Equal("launchctl disable " + target, string.Join(' ', got[1]));
        var e = webrelease.EnableCommands();
        Assert.Single(e);
        Assert.Equal("launchctl enable " + target, string.Join(' ', e[0]));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestTheGashoWebGotReadyIsInstalledAndTakenAwayFromWebRelease()
    {
        home();
        started();
        fake(t, "ok", "1.0.0");
        var l = install.LayoutIn(t.TempDir());
        int port = TestServer.FreePort();
        t.Setenv("FAKE_GASHO_WEB_PORT", port.ToString(System.Globalization.CultureInfo.InvariantCulture));
        t.Setenv("FAKE_GASHO_HUB", await hub(true));
        ready(l);
        var logged = new List<string>();
        await webrelease.Ensure(l, port, 7742, logged.Add, ct);
        Assert.False(Directory.Exists(webrelease.Dir(l)), "web-release/ is left: " + string.Join('\n', logged));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestGashoWebMayTellOfThisGashoServerThroughARelayOnAnotherPort()
    {
        home();
        started();
        fake(t, "ok", "1.0.0");
        var l = install.LayoutIn(t.TempDir());
        int port = TestServer.FreePort();
        t.Setenv("FAKE_GASHO_WEB_PORT", port.ToString(System.Globalization.CultureInfo.InvariantCulture));
        installed();
        // Through a relay (another port, with a path as GASHO_HUB_URL may have): this Gasho server, whatever its port.
        t.Setenv("FAKE_GASHO_HUB", await relay(await hub(true)) + "/");
        var logged = new List<string>();
        await webrelease.Ensure(l, port, 7742, logged.Add, ct);
        Assert.Contains("which reaches this Gasho server", string.Join('\n', logged), StringComparison.Ordinal);
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestGashoWebTellingOfAnotherGashoServerOrOfNoneIsRefused()
    {
        home();
        started();
        fake(t, "ok", "1.0.0");
        webrelease.SelfWait = TimeSpan.FromSeconds(1);
        var l = install.LayoutIn(t.TempDir());
        int port = TestServer.FreePort();
        t.Setenv("FAKE_GASHO_WEB_PORT", port.ToString(System.Globalization.CultureInfo.InvariantCulture));
        installed();
        // gasho-web, started once, tells of one URL: what answers there changes.
        RequestDelegate there = _ => Task.CompletedTask;
        string told = await serve(c => Volatile.Read(ref there)(c));
        t.Setenv("FAKE_GASHO_HUB", told);
        Volatile.Write(ref there, to(await hub(false)));
        var err = await Assert.ThrowsAsync<GoError>(() => webrelease.Ensure(l, port, 7742, _ => { }, ct));
        Assert.Contains("gasho-web が教える Gasho サーバー（" + told + "）が、この Gasho サーバー（ポート 7742）ではありません", err.Message, StringComparison.Ordinal);
        // Nothing answers there (a relay says 502).
        int closed = TestServer.FreePort();
        Volatile.Write(ref there, to("http://127.0.0.1:" + closed));
        err = await Assert.ThrowsAsync<GoError>(() => webrelease.Ensure(l, port, 7742, _ => { }, ct));
        Assert.Contains("gasho-web が教える Gasho サーバー（" + told + "）につながりませんでした：HTTP 502", err.Message, StringComparison.Ordinal);
        // A relay that sends elsewhere (a sign-in) is not followed.
        string elsewhere = await hub(true) + "/api/health";
        Volatile.Write(ref there, c =>
        {
            c.Response.StatusCode = StatusCodes.Status302Found;
            c.Response.Headers.Location = elsewhere;
            return Task.CompletedTask;
        });
        err = await Assert.ThrowsAsync<GoError>(() => webrelease.Ensure(l, port, 7742, _ => { }, ct));
        Assert.Contains("HTTP 302 で答えましたが、この Gasho サーバーではありません", err.Message, StringComparison.Ordinal);
        // Then this Gasho server, through the relay.
        Volatile.Write(ref there, to(await hub(true)));
        await webrelease.Ensure(l, port, 7742, _ => { }, ct);
    }

    [Fact]
    public async Task TestNothingAtTheURLToldIsSaid()
    {
        int closed = TestServer.FreePort();
        webrelease.SelfWait = TimeSpan.FromSeconds(1);
        var err = await Assert.ThrowsAsync<GoError>(() => webrelease.IsThisHub(new Uri("http://127.0.0.1:" + closed), ct));
        Assert.IsNotType<webrelease.errNotThisHub>(err);
        Assert.Contains("connection refused", err.Message, StringComparison.Ordinal);
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestAStoppedGashoWebIsStartedAgainByItsService()
    {
        string asked = home();
        started();
        fake(t, "ok", "1.0.0");
        var l = install.LayoutIn(t.TempDir());
        int port = TestServer.FreePort();
        t.Setenv("FAKE_GASHO_WEB_PORT", port.ToString(System.Globalization.CultureInfo.InvariantCulture));
        t.Setenv("FAKE_GASHO_HUB", await hub(true));
        // Nothing ready nor installed.
        var err = await Assert.ThrowsAsync<GoError>(() => webrelease.Ensure(l, port, 7742, _ => { }, ct));
        Assert.StartsWith("gasho-web が入っていません", err.Message, StringComparison.Ordinal);
        installed();
        await webrelease.Ensure(l, port, 7742, _ => { }, ct);
        // systemd's unit is enabled by `service install` itself.
        Assert.Equal("", said(asked));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestAGashoWebThatDoesNotInstallNorAnswerIsSaid()
    {
        home();
        fake(t, "noinstall", "1.0.0");
        webrelease.AnswerTimeout = TimeSpan.FromSeconds(1);
        var l = install.LayoutIn(t.TempDir());
        ready(l);
        var err = await Assert.ThrowsAsync<GoError>(() => webrelease.Ensure(l, TestServer.FreePort(), 7742, _ => { }, ct));
        Assert.StartsWith("gasho-web 1.0.0 を入れられませんでした", err.Message, StringComparison.Ordinal);
        Assert.Contains("cannot install", err.Message, StringComparison.Ordinal);
        // Left for the next start to try again.
        Assert.NotNull(webrelease.Find(l));
    }
}
