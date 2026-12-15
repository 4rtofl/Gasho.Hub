// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/selfupdate/web_test.go: the update that moves the Gasho server off port 7740, gasho-web taking the screen
// over. The layout is package install's (4rtofl/Gasho.Hub#212): the tests that make one wait for it.

namespace Gasho.Hub.Tests.SelfUpdate;

using System.Runtime.CompilerServices;
using System.Runtime.Versioning;
using Gasho.Hub.Go;
using Gasho.Hub.Install;
using Gasho.Hub.Relay;
using Gasho.Hub.SelfUpdate;
using Gasho.Hub.WebRelease;
using static Gasho.Hub.Tests.SelfUpdate.su;

[Collection(EnvCollection.Name)]
[UnsupportedOSPlatform("windows")]
public sealed class WebTests : IAsyncDisposable
{
    readonly T t = new();
    readonly List<TestServer> servers = [];

    public async ValueTask DisposeAsync()
    {
        foreach (var s in servers)
        {
            await s.DisposeAsync();
        }
        t.Dispose();
    }

    static CancellationToken ct => TestContext.Current.CancellationToken;

    // serveWebRelease serves version as a release that moves to gasho-web: its manifest says gashoWeb, and its tarball
    // has gasho-hub alone.
    async Task<(string Releases, StrongBox<long> Asked)> serveWebRelease(string version)
    {
        string dir = t.TempDir();
        releaseIn(dir, version, false, false);
        return await serveRelease(servers, version, tarOf(t, dir, "gasho-hub"), "", true);
    }

    // webRun is an update from 1.1.0, which serves the screen, with the gasho-daemons and the port setting given;
    // gasho-web is got ready by prepare (one that puts a folder in web-release/ by default).
    sealed class webRun
    {
        internal required updating r;
        internal long prepared;
        internal long asked;

        internal selfupdate.Updater u => r.u;
    }

    static webRun newWebRun(setup s, string releases, selfupdate.PortSetting setting, Func<List<relay.NotFollowing>> notFollowing, Func<Exception?>? prepare)
    {
        var w = new webRun { r = newRun(s, new opts { version = "1.1.0", releases = releases }) };
        w.u.o.PortSetting = () => setting;
        w.u.o.WebReleases = "http://127.0.0.1:9/web";
        w.u.o.NotFollowing = _ =>
        {
            Interlocked.Increment(ref w.asked);
            return Task.FromResult(notFollowing());
        };
        w.u.o.PrepareWeb = (l, @base, _) =>
        {
            Assert.Equal("http://127.0.0.1:9/web", @base);
            Interlocked.Increment(ref w.prepared);
            if (prepare?.Invoke() is { } err)
            {
                return Task.FromException<webrelease.Prepared>(err);
            }
            string dir = Path.Combine(webrelease.Dir(l), "1.0.0");
            mkdir(dir);
            return Task.FromResult(new webrelease.Prepared { Version = "1.0.0", Dir = dir });
        };
        return w;
    }

    setup webSetup()
    {
        var s = newSetup(t);
        releaseIn(install.VersionDir(s.layout, "1.1.0"), "1.1.0", false, true);
        selfupdate.SwitchTo(s.layout, "1.1.0");
        return s;
    }

    static List<relay.NotFollowing> none() => [];

    static string failedError(selfupdate.Updater u) => (string)((Dictionary<string, object?>)u.Info()["failed"]!)["error"]!;

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestAnUpdateThatMovesToGashoWebGetsItReadyBeforeTheSwitch()
    {
        var s = webSetup();
        var (releases, asked) = await serveWebRelease("1.2.0");
        var r = newWebRun(s, releases, new(), none, null);
        r.u.Load();
        Assert.Equal(true, r.u.Start("1.2.0")["ok"]);
        Assert.Equal(selfupdate.UpdateExitCode, r.r.settled());
        Assert.Equal(["install", "check", "drain", "restart"], r.r.steps());
        Assert.Equal(1, Interlocked.Read(ref asked.Value));
        Assert.Equal(1, Interlocked.Read(ref r.prepared));
        // Asked before anything was downloaded, and again once the commands under way were done.
        Assert.Equal(2, Interlocked.Read(ref r.asked));
        // gasho-hub alone: no screen beside it.
        Assert.Equal("1.2.0", selfupdate.CurrentVersion(s.layout));
        Assert.Equal(["gasho-hub"], names(install.VersionDir(s.layout, "1.2.0")));
        Assert.Equal(["1.0.0"], names(webrelease.Dir(s.layout)));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestAnUpdateThatMovesToGashoWebWaitsForTheGashoDaemonsThatCannotFollow()
    {
        var s = webSetup();
        var (releases, asked) = await serveWebRelease("1.2.0");
        var r = newWebRun(s, releases, new(), () => [new() { Name = "mac" }, new() { Name = "ubuntu", Said = true }], null);
        r.u.Load();
        r.u.Start("1.2.0");
        Assert.Equal(-1, r.r.settled());
        string e = failedError(r.u);
        foreach (string want in new[] { "Gasho サーバーはこのまま動いています", "先に gasho-daemon を上げてください（mac）", "GASHO_HUB_URL でつないでいる gasho-daemon（ubuntu）", "ポートを 7742 にしてください" })
        {
            Assert.Contains(want, e, StringComparison.Ordinal);
        }
        // Nothing downloaded, nothing changed.
        Assert.Equal(0, Interlocked.Read(ref asked.Value));
        Assert.Equal(0, Interlocked.Read(ref r.prepared));
        Assert.Equal("1.1.0", selfupdate.CurrentVersion(s.layout));
        Assert.Equal(["1.1.0"], names(s.layout.Versions));
        Assert.False(exists(webrelease.Dir(s.layout)));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestAGashoDaemonThatConnectsDuringTheUpdateIsAskedAboutToo()
    {
        var s = webSetup();
        var (releases, _) = await serveWebRelease("1.2.0");
        long calls = 0;
        var r = newWebRun(s, releases, new(), () => Interlocked.Increment(ref calls) == 1 ? none() : [new() { Name = "mac" }], null);
        r.u.Load();
        r.u.Start("1.2.0");
        Assert.Equal(-1, r.r.settled());
        Assert.Contains("（mac）", failedError(r.u), StringComparison.Ordinal);
        // New commands are taken again; the gasho-web got ready is not kept.
        Assert.Equal([selfupdate.Holding, ""], r.r.held());
        Assert.Equal("1.1.0", selfupdate.CurrentVersion(s.layout));
        Assert.False(exists(webrelease.Dir(s.layout)));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestAnUpdateThatMovesToGashoWebStopsWhenGashoWebIsNotReady()
    {
        var s = webSetup();
        var (releases, _) = await serveWebRelease("1.2.0");
        var r = newWebRun(s, releases, new(), none, () => errors.New("gasho-web のリリースがまだありません（http://127.0.0.1:9/web/latest.json が 404）。"));
        r.u.Load();
        r.u.Start("1.2.0");
        Assert.Equal(-1, r.r.settled());
        Assert.Equal("画面を受け持つ gasho-web を用意できなかったので、更新をやめました（Gasho サーバーは 1.1.0 のまま、画面もこれまでどおり動いています）：gasho-web のリリースがまだありません（http://127.0.0.1:9/web/latest.json が 404）。", failedError(r.u));
        // The version downloaded for it is not kept either; new commands were never held.
        Assert.Equal("1.1.0", selfupdate.CurrentVersion(s.layout));
        Assert.Equal(["1.1.0"], names(s.layout.Versions));
        Assert.Empty(r.r.held());
        Assert.False(exists(webrelease.Dir(s.layout)));
        // It can be tried again.
        Assert.Equal(true, r.u.Start("1.2.0")["ok"]);
        Assert.Equal(-1, r.r.settled());
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestAnUpdateThatMovesToGashoWebStopsForAPortHubEnvSaysThatGashoWebWants()
    {
        var s = webSetup();
        var (releases, asked) = await serveWebRelease("1.2.0");
        var r = newWebRun(s, releases, new() { HubPort = "7740", HubEnv = "/home/u/.config/gasho/hub.env" }, none, null);
        r.u.Load();
        r.u.Start("1.2.0");
        Assert.Equal(-1, r.r.settled());
        Assert.Equal("hub.env（/home/u/.config/gasho/hub.env）に GASHO_HUB_PORT=7740 があるので、画面を gasho-web に分ける更新をやめました（Gasho サーバーはこのまま動いています）。gasho-web が 7740 を使うので、その行を消してから、もう一度更新してください（Gasho サーバーは 7742 に移ります）。", failedError(r.u));
        Assert.Equal(0, Interlocked.Read(ref asked.Value));
        Assert.Equal(0, Interlocked.Read(ref r.asked));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestAGashoServerThatKeepsItsPortNeedsNoGashoDaemonToFollow()
    {
        var s = webSetup();
        var (releases, _) = await serveWebRelease("1.2.0");
        var setting = new selfupdate.PortSetting { HubPort = "8000", WebHubURL = "http://box:8000" };
        var r = newWebRun(s, releases, setting, () => [new() { Name = "mac" }], null);
        r.u.Load();
        r.u.Start("1.2.0");
        Assert.Equal(selfupdate.UpdateExitCode, r.r.settled());
        Assert.Equal(0, Interlocked.Read(ref r.asked));
        Assert.Equal(1, Interlocked.Read(ref r.prepared));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestGoingBackOrToAVersionThatServesTheScreenAsksNothingOfGashoWeb()
    {
        var s = webSetup();
        releaseIn(install.VersionDir(s.layout, "1.0.4"), "1.0.4", false, true);
        var r = newWebRun(s, "http://127.0.0.1:9/hub", new(), () => [new() { Name = "mac" }], null);
        r.u.Load();
        r.u.Start("1.0.4");
        Assert.Equal(selfupdate.UpdateExitCode, r.r.settled());
        Assert.Equal(0, Interlocked.Read(ref r.asked));
        Assert.Equal(0, Interlocked.Read(ref r.prepared));
        // 1.0.4 serves the screen on gasho-web's port: gasho-web gives it up first.
        Assert.Equal(["stop"], r.r.web.calls());
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestAVersionInstalledAlreadyMovesToGashoWebWhenItHasNoScreen()
    {
        var s = webSetup();
        releaseIn(install.VersionDir(s.layout, "1.2.0"), "1.2.0", false, false);
        // Nothing is downloaded: the releases are not there.
        var r = newWebRun(s, "http://127.0.0.1:9/hub", new(), none, null);
        r.u.Load();
        r.u.Start("1.2.0");
        Assert.Equal(selfupdate.UpdateExitCode, r.r.settled());
        Assert.Equal(1, Interlocked.Read(ref r.prepared));
        Assert.Equal("1.2.0", selfupdate.CurrentVersion(s.layout));
    }

    [Fact]
    public void TestThePortSettingSaysHowToKeepAPort()
    {
        foreach (var (s, want) in new (selfupdate.PortSetting, string)[]
        {
            (new(), ""),
            (new() { HubPort = "7742" }, ""),
            (new() { HubPort = "8000", WebHubURL = "http://box:8000" }, ""),
            (new() { HubPort = "7740", WebPort = "8080", WebHubURL = "" }, "に GASHO_HUB_URL=http://<このマシンのホスト名>:7740 と書いてから"),
            (new() { HubPort = "8080", WebPort = "8080", WebHubURL = "http://box:8080" }, "gasho-web が 8080 を使うので、その行を消してから"),
            (new() { HubPort = "8000", WebEnv = "/w/web.env" }, "その行を消して Gasho サーバーを 7742 に移すか、gasho-web の web.env（/w/web.env）に GASHO_HUB_URL=http://<このマシンのホスト名>:8000 と書いてから、もう一度更新してください。"),
        })
        {
            if (want == "")
            {
                s.Check();
                continue;
            }
            var err = Assert.Throws<GoError>(s.Check);
            Assert.Contains(want, err.Message, StringComparison.Ordinal);
        }
    }

    [Fact]
    public void TestThePortSettingIsReadFromTheEnvironmentAndWebEnv()
    {
        string dir = t.TempDir();
        mkdir(Path.Combine(dir, "gasho"));
        write(Path.Combine(dir, "gasho", "web.env"), "GASHO_WEB_PORT=8080\nGASHO_HUB_URL=http://box:8000 # the server\n");
        var env = new Dictionary<string, string> { ["HOME"] = "/home/u", ["XDG_CONFIG_HOME"] = dir, ["GASHO_HUB_PORT"] = "8000" };
        string getenv(string k) => env.GetValueOrDefault(k, "");
        string? lookup(string k) => env.TryGetValue(k, out string? v) ? v : null;
        var got = selfupdate.PortSettingOf(getenv, lookup);
        Assert.Equal(new selfupdate.PortSetting
        {
            HubPort = "8000",
            HubEnv = Path.Combine(dir, "gasho", "hub.env"),
            WebEnv = Path.Combine(dir, "gasho", "web.env"),
            WebPort = "8080",
            WebHubURL = "http://box:8000",
        }, got);
        env["GASHO_WEB_ENV"] = "off";
        env.Remove("GASHO_HUB_PORT");
        got = selfupdate.PortSettingOf(getenv, lookup);
        Assert.Equal("", got.WebEnv + got.WebPort + got.HubPort);
        Assert.True(got.Moves());
    }

    // ---- 1.2.0: the version that serves no screen ----

    // screenless makes the setup of a version that serves no screen, 1.2.0, running: the one before, 1.1.0, served it.
    (setup, updating) screenless()
    {
        var s = newSetup(t);
        releaseIn(install.VersionDir(s.layout, "1.1.0"), "1.1.0", false, true);
        releaseIn(install.VersionDir(s.layout, "1.2.0"), "1.2.0", false, false);
        selfupdate.SwitchTo(s.layout, "1.2.0");
        return (s, newRun(s, new opts { version = "1.2.0" }));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestGoingBackToAVersionThatServesTheScreenStopsGashoWebFirst()
    {
        var (s, r) = screenless();
        r.u.Load();
        r.u.Start("1.1.0");
        Assert.Equal(selfupdate.UpdateExitCode, r.settled());
        Assert.Equal(["stop"], r.web.calls());
        Assert.Equal("1.1.0", selfupdate.CurrentVersion(s.layout));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestGoingBackStopsWhenGashoWebDoesNotStop()
    {
        var (s, r) = screenless();
        r.web.failing["stop"] = errors.New("launchctl disable: failed");
        r.u.Load();
        r.u.Start("1.1.0");
        Assert.Equal(-1, r.settled());
        Assert.Equal("gasho-web を止められなかったので、1.1.0 に戻るのをやめました：launchctl disable: failed", failedError(r.u));
        // Started again; this version stays, taking new commands again.
        Assert.Equal(["stop", "ensure"], r.web.calls());
        Assert.Equal("1.2.0", selfupdate.CurrentVersion(s.layout));
        Assert.Equal([selfupdate.Holding, ""], r.held());
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestAnUpdateToANewerVersionLeavesGashoWebAsItIs()
    {
        var (s, r) = screenless();
        releaseIn(install.VersionDir(s.layout, "1.2.1"), "1.2.1", false, false);
        r.u.o.NotFollowing = _ => Task.FromResult(none());
        r.u.o.PortSetting = () => new selfupdate.PortSetting();
        r.u.o.PrepareWeb = (_, _, _) => Task.FromResult(new webrelease.Prepared());
        r.u.Load();
        r.u.Start("1.2.1");
        Assert.Equal(selfupdate.UpdateExitCode, r.settled());
        Assert.Empty(r.web.calls());
    }

    // onTrial is 1.2.0 on trial after from, as the service started it.
    static void onTrial(setup s, updating r, string from)
    {
        selfupdate.WriteJSON(s.layout.TrialFile, selfupdate.trialJSON(new selfupdate.Trial { From = from, To = "1.2.0", At = 1, Starts = 1 }));
        r.u.Load();
        Assert.True(r.u.OnTrial());
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestAVersionThatServesNoScreenDoesNotTakeOverWithoutGashoWeb()
    {
        var (s, r) = screenless();
        // Not on trial (installed by install.sh, started again): nothing to check.
        r.u.Load();
        r.u.NotReadyForWeb();
        onTrial(s, r, "1.1.0");
        var err = Assert.Throws<GoError>(r.u.NotReadyForWeb);
        Assert.StartsWith("画面を受け持つ gasho-web が用意されていないので、Gasho サーバー 1.2.0 は 1.1.0 に戻ります（ポートも画面もそのまま）。", err.Message, StringComparison.Ordinal);
        Assert.Contains("GASHO_HUB_VERSION=1.1.0 sh", err.Message, StringComparison.Ordinal);
        // gasho-web got ready by 1.1.0.
        string dir = Path.Combine(webrelease.Dir(s.layout), "1.0.0");
        mkdir(Path.Combine(dir, "web"));
        write(Path.Combine(dir, "web", "index.html"), "");
        write(Path.Combine(dir, "gasho-web"), "#!/bin/sh\n", m755);
        r.u.NotReadyForWeb();
        webrelease.Remove(s.layout);
        // gasho-web installed (and stopped as this version went back to 1.1.0 before).
        string current = Path.Combine(webrelease.WebRoot(), "current");
        mkdir(current);
        write(Path.Combine(current, "gasho-web"), "#!/bin/sh\n", m755);
        r.u.NotReadyForWeb();
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestAVersionThatServesNoScreenOnTrialAfterAnotherSuchNeedsNothingReady()
    {
        var (s, r) = screenless();
        releaseIn(install.VersionDir(s.layout, "1.1.9"), "1.1.9", false, false);
        onTrial(s, r, "1.1.9");
        r.u.NotReadyForWeb();
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestGashoWebThatDoesNotStartOnTrialIsRecordedAndStopped()
    {
        var (s, r) = screenless();
        r.web.failing["ensure"] = errors.New("gasho-web が 60 秒のうちに 7740 で答えませんでした。");
        r.u.Load();
        // Not on trial: said, nothing recorded.
        await Assert.ThrowsAsync<GoError>(() => r.u.EnsureWeb(ct));
        Assert.False(exists(s.layout.LastErrorFile));
        Assert.Equal(["ensure"], r.web.calls());
        onTrial(s, r, "1.1.0");
        var err = await Assert.ThrowsAsync<GoError>(() => r.u.EnsureWeb(ct));
        const string want = "画面を受け持つ gasho-web を起動できなかったので、前の版に戻ります：gasho-web が 60 秒のうちに 7740 で答えませんでした。";
        Assert.Equal(want, err.Message);
        Assert.Equal(["ensure", "ensure", "stop"], r.web.calls());
        var last = selfupdate.readJSON(s.layout.LastErrorFile);
        Assert.NotNull(last);
        Assert.Equal(want, last["message"]);
        // Its next start goes back to 1.1.0 with why.
        Assert.Equal("1.1.0", selfupdate.StartOnTrial(s.layout, "1.2.0", _ => { }, 2));
        var back = selfupdate.ReadRecord(s.layout.RollbackFile);
        Assert.NotNull(back);
        Assert.Equal(want, back.Value.Error);
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestGoingBackByItselfToAVersionThatServesTheScreenStopsGashoWeb()
    {
        Assert.SkipUnless(runtime.GOOS == "linux", "systemctl stands in for the service manager");
        var (s, _) = screenless();
        // gasho-web's service, and a systemctl that says what it was asked.
        string unit = Path.Combine(os.Getenv("XDG_CONFIG_HOME"), "systemd", "user", "gasho-web.service");
        mkdir(Path.GetDirectoryName(unit)!);
        write(unit, "[Service]\n");
        string bin = t.TempDir();
        string asked = Path.Combine(bin, "asked");
        write(Path.Combine(bin, "systemctl"), "#!/bin/sh\necho \"$*\" >>" + asked + "\n", m755);
        t.Setenv("PATH", bin + ":" + os.Getenv("PATH"));
        selfupdate.WriteJSON(s.layout.TrialFile, selfupdate.trialJSON(new selfupdate.Trial { From = "1.1.0", To = "1.2.0", At = 1, Starts = 1 }));
        Assert.Equal("1.1.0", selfupdate.StartOnTrial(s.layout, "1.2.0", _ => { }, 2));
        Assert.Equal("--user stop gasho-web\n--user disable gasho-web\n", File.ReadAllText(asked));
        // Back from one that serves no screen either: gasho-web stays.
        File.Delete(asked);
        releaseIn(install.VersionDir(s.layout, "1.1.9"), "1.1.9", false, false);
        selfupdate.SwitchTo(s.layout, "1.2.0");
        selfupdate.WriteJSON(s.layout.TrialFile, selfupdate.trialJSON(new selfupdate.Trial { From = "1.1.9", To = "1.2.0", At = 1, Starts = 1 }));
        Assert.Equal("1.1.9", selfupdate.StartOnTrial(s.layout, "1.2.0", _ => { }, 3));
        Assert.False(exists(asked));
    }

    // gasho-web is started by the Gasho server on trial, and once after a version that serves the screen went back to
    // it; otherwise it starts by itself as a service, and one its user stopped is left stopped.
    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestGashoWebIsStartedOnTrialAndOnceAfterGoingBackOnly()
    {
        var (s, r) = screenless();
        r.u.Load();
        Assert.False(r.u.StartsWeb());
        // 1.1.0 failed as it started, and went back to 1.2.0 by itself.
        selfupdate.WriteJSON(s.layout.RollbackFile, new selfupdate.obj(("from", "1.1.0"), ("to", "1.2.0"), ("error", "x"), ("at", 5L)));
        Assert.True(r.u.StartsWeb());
        r.web.failing["ensure"] = errors.New("did not answer");
        await Assert.ThrowsAsync<GoError>(() => r.u.EnsureWeb(ct));
        // Once, whether it started or not.
        Assert.False(r.u.StartsWeb());
        // A later rollback is another.
        selfupdate.WriteJSON(s.layout.RollbackFile, new selfupdate.obj(("from", "1.1.0"), ("to", "1.2.0"), ("error", "x"), ("at", 9L)));
        Assert.True(r.u.StartsWeb());
        // Back from a version that serves no screen either: gasho-web was not stopped for it.
        releaseIn(install.VersionDir(s.layout, "1.1.9"), "1.1.9", false, false);
        selfupdate.WriteJSON(s.layout.RollbackFile, new selfupdate.obj(("from", "1.1.9"), ("to", "1.2.0"), ("error", "x"), ("at", 12L)));
        Assert.False(r.u.StartsWeb());
        // On trial: always.
        onTrial(s, r, "1.1.0");
        Assert.True(r.u.StartsWeb());
    }
}
