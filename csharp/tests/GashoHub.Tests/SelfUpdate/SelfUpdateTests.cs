// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/selfupdate/selfupdate_test.go: the update and the trial. The layout, the install.sh install and the
// service's file are package install's and service's (4rtofl/Gasho.Hub#212): the tests that make them wait for it.

namespace Gasho.Hub.Tests.SelfUpdate;

using System.Runtime.Versioning;
using Gasho.Hub.Go;
using Gasho.Hub.Install;
using Gasho.Hub.SelfUpdate;
using static Gasho.Hub.Tests.SelfUpdate.su;

[Collection(EnvCollection.Name)]
[UnsupportedOSPlatform("windows")]
public sealed class SelfUpdateTests : IAsyncDisposable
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

    [Fact]
    public void TestTheTrialLastsAMinuteUnlessToldOtherwise()
    {
        Assert.Equal(60_000, selfupdate.TrialMsOf("", false));
        Assert.Equal(5000, selfupdate.TrialMsOf("5000", true));
        Assert.Equal(60_000, selfupdate.TrialMsOf("0", true));
        Assert.Equal(60_000, selfupdate.TrialMsOf("x", true));
        Assert.Equal(60_000, selfupdate.TrialMsOf("99999999", true));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestOnlyAGashoHubInstalledByInstallShAndRunAsItsServiceCanBeUpdated()
    {
        var s = newSetup(t);
        var o = new opts { install = install.Repo("/src/go/bin/gasho-hub") };
        var r = newRun(s, o);
        var info = r.u.Info();
        Assert.Equal(false, info["canUpdate"]);
        Assert.Contains("git pull", (string)info["reason"]!, StringComparison.Ordinal);
        Assert.False(info.ContainsKey("command"), "a command for a clone");
        Assert.Equal(false, r.u.Start("1.0.1")["ok"]);

        o = new opts { service = false };
        info = newRun(s, o).u.Info();
        Assert.Equal(false, info["canUpdate"]);
        Assert.Contains("常駐させずに", (string)info["reason"]!, StringComparison.Ordinal);
        Assert.Equal(install.InstallCommand(), info["command"]);

        r = newRun(s, new opts());
        r.u.Load();
        Assert.Equal(literal(@"{""canUpdate"": true}"), asJSON(r.u.Info()));
        Assert.Equal(literal(@"{""ok"": false, ""error"": ""版の指定が正しくありません。""}"), asJSON(r.u.Start("latest")));
        Assert.Equal(literal(@"{""ok"": false, ""error"": ""すでに 1.0.0 で動いています。""}"), asJSON(r.u.Start("1.0.0")));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestAnUpdateDownloadsTheVersionChecksItHoldsNewCommandsAndSwitchesOnTrial()
    {
        var s = newSetup(t);
        releaseIn(install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true);
        selfupdate.SwitchTo(s.layout, "1.0.0");
        var (releases, asked) = await serveRelease(servers, "1.0.1", tarball(t, "1.0.1"), "", false);
        // Commands under way end one by one; the update waits for them.
        long busy = 3;
        var o = new opts
        {
            releases = releases,
            inFlight = () =>
            {
                long n = Interlocked.Read(ref busy);
                if (n > 0)
                {
                    Interlocked.Exchange(ref busy, n - 1);
                }
                return (int)n;
            },
        };
        var r = newRun(s, o);
        r.u.Load();
        Assert.Equal(literal(@"{""ok"": true}"), asJSON(r.u.Start("1.0.1")));
        Assert.Equal(literal(@"{""ok"": false, ""error"": ""1.0.1 に更新している途中です。""}"), asJSON(r.u.Start("1.0.2")));
        Assert.Equal(selfupdate.UpdateExitCode, r.settled());
        Assert.Equal(["install", "check", "drain", "restart"], r.steps());
        Assert.Equal(0, Interlocked.Read(ref busy));
        // New commands stay refused until the process ends.
        Assert.Equal([selfupdate.Holding], r.held());
        Assert.Equal(1, Interlocked.Read(ref asked.Value));

        Assert.Equal("1.0.1", selfupdate.CurrentVersion(s.layout));
        Assert.Equal("versions/1.0.1", new FileInfo(s.layout.Current).LinkTarget);
        var trial = selfupdate.ReadTrial(s.layout.TrialFile);
        Assert.NotNull(trial);
        Assert.Equal(("1.0.0", "1.0.1", 0L), (trial.Value.From, trial.Value.To, trial.Value.Starts));
        // As the TypeScript gasho-hub writes it.
        string text = File.ReadAllText(s.layout.TrialFile);
        Assert.StartsWith("{\n  \"from\": \"1.0.0\",\n  \"to\": \"1.0.1\",\n  \"at\": ", text, StringComparison.Ordinal);
        // The database as it was, kept aside; the copy it was checked on is gone; nothing half-done in versions.
        Assert.True(File.Exists(selfupdate.DBCopyBefore(s.db, "1.0.1")));
        Assert.DoesNotContain(names(s.layout.Root), n => n.StartsWith(".check-db", StringComparison.Ordinal));
        Assert.Equal(["1.0.0", "1.0.1"], names(s.layout.Versions));
        Assert.True(selfupdate.WholeRelease(install.VersionDir(s.layout, "1.0.1")));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestAVersionOnTrialSaysSoIsConfirmedAndThenRemovesWhatIsNoLongerNeeded()
    {
        var s = newSetup(t);
        foreach (string v in new[] { "1.0.0", "1.0.1", "1.0.2" })
        {
            releaseIn(install.VersionDir(s.layout, v), v, false, true);
        }
        selfupdate.SwitchTo(s.layout, "1.0.2");
        write(s.layout.TrialFile, @"{""from"":""1.0.1"",""to"":""1.0.2"",""at"":1000,""starts"":1}");
        foreach (string v in new[] { "1.0.1", "1.0.2" })
        {
            write(selfupdate.DBCopyBefore(s.db, v), "");
        }
        mkdir(Path.Combine(s.layout.Versions, ".1.0.3-1-x"));
        var r = newRun(s, new opts { version = "1.0.2" });
        r.u.Load();
        Assert.True(r.u.OnTrial());
        var info = r.u.Info();
        Assert.Equal(literal(@"{""version"": ""1.0.2"", ""step"": ""trial"", ""at"": 1000}"), asJSON(info["progress"]));
        Assert.Equal("1.0.1", info["previous"]);
        Assert.Equal(literal(@"[""1.0.0"", ""1.0.1""]"), asJSON(info["installed"]));

        // Why it ends, for its next start; a stop is not a failure: the next start tries it again.
        r.u.RecordFailure("listen EACCES");
        var last = selfupdate.readJSON(s.layout.LastErrorFile);
        Assert.Equal("listen EACCES", last?["message"]);
        r.u.StoppedOnTrial();
        Assert.Equal(0, selfupdate.ReadTrial(s.layout.TrialFile)?.Starts);

        r.u.Confirm();
        Assert.False(r.u.OnTrial());
        Assert.False(exists(s.layout.TrialFile));
        var record = selfupdate.ReadRecord(s.layout.UpdateFile);
        Assert.Equal(("1.0.1", "1.0.2"), (record?.From, record?.To));
        var after = r.u.Info();
        Assert.Null(after.GetValueOrDefault("progress"));
        Assert.Equal("1.0.1", after["previous"]);
        // The version to go back to stays; an older one goes, with what was left half done and the copies of the database
        // but the last.
        Assert.Equal(["1.0.1", "1.0.2"], names(s.layout.Versions));
        Assert.False(exists(selfupdate.DBCopyBefore(s.db, "1.0.1")));
        Assert.True(exists(selfupdate.DBCopyBefore(s.db, "1.0.2")));

        // Not on trial: nothing is written.
        Assert.False(exists(s.layout.LastErrorFile));
        r.u.RecordFailure("boom");
        Assert.False(exists(s.layout.LastErrorFile));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestGoingBackToTheTypeScriptVersionBeforeDownloadsNothingAndGoesThroughTheSameTrial()
    {
        var s = newSetup(t);
        string ts = install.VersionDir(s.layout, "0.28.1");
        tsVersionIn(ts);
        // Its cli.js says its version through Node.js: a stand-in for node here.
        string node = Path.Combine(s.root, "node");
        write(node, "#!/bin/sh\ncase \"$2\" in version) echo 0.28.1 ;; check-db) echo ok ;; --check) echo ok ;; esac\n", m755);
        write(Path.Combine(install.TSPackageIn(ts), "web/build.json"), "{}");
        releaseIn(install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true);
        selfupdate.SwitchTo(s.layout, "1.0.0");
        write(s.layout.UpdateFile, @"{""from"":""0.28.1"",""to"":""1.0.0"",""at"":1}");
        // The updater runs TypeScript versions with `node`: a stand-in.
        var r = newRun(s, new opts { node = node });
        r.u.Load();
        Assert.Equal("0.28.1", r.u.Info()["previous"]);
        Assert.Equal(literal(@"[""0.28.1""]"), asJSON(r.u.Info()["installed"]));
        Assert.Equal(literal(@"{""ok"": true}"), asJSON(r.u.Start("0.28.1")));
        Assert.Equal(selfupdate.UpdateExitCode, r.settled());
        Assert.Equal("0.28.1", selfupdate.CurrentVersion(s.layout));
        var trial = selfupdate.ReadTrial(s.layout.TrialFile);
        Assert.Equal(("1.0.0", "0.28.1"), (trial?.From, trial?.To));
        // The TypeScript launcher is put beside `current`, for the service's script.
        Assert.Equal("// the launcher\n", File.ReadAllText(s.layout.Launcher));
    }

    [Theory(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    [InlineData("the download does not match", "1.0.1", false, true, false, true, "の SHA-256 が manifest.json と合いません", false, false)]
    [InlineData("it is another version", "9.9.9", false, true, false, false, "入れた Gasho サーバーが 1.0.1 ではなく 9.9.9 でした。", false, false)]
    [InlineData("its screen is missing", "1.0.1", false, false, false, false, "gasho-hub と web/index.html がそろっていません", false, false)]
    [InlineData("it cannot open the database", "1.0.1", true, true, false, false, "1.0.1 では、データベース（の写し）を開けませんでした：no such column: x", false, false)]
    [InlineData("commands under way do not end", "1.0.1", false, true, true, false, "が 1 件、終わらなかったので、更新をやめました", true, true)]
    public async Task TestAnUpdateThatFailsBeforeTheSwitchChangesNothingAndTakesNewCommandsAgain(
        string name, string says, bool dbFails, bool web, bool busy, bool badSHA, string error, bool held, bool kept)
    {
        _ = name;
        var s = newSetup(t);
        releaseIn(install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true);
        selfupdate.SwitchTo(s.layout, "1.0.0");
        string dir = t.TempDir();
        releaseIn(dir, says, dbFails, web);
        if (!web)
        {
            mkdir(Path.Combine(dir, "web"));
        }
        var (releases, _) = await serveRelease(servers, "1.0.1", tarOf(t, dir, "gasho-hub", "web"), badSHA ? new string('0', 64) : "", false);
        var r = newRun(s, new opts { releases = releases, inFlight = () => busy ? 1 : 0 });
        r.u.Load();
        Assert.Equal(true, r.u.Start("1.0.1")["ok"]);
        Assert.Equal(-1, r.settled());
        var info = r.u.Info();
        var failed = (Dictionary<string, object?>)info["failed"]!;
        Assert.Equal("1.0.1", failed["version"]);
        Assert.Contains(error, (string)failed["error"]!, StringComparison.Ordinal);
        Assert.Null(info.GetValueOrDefault("progress"));
        Assert.Equal(held ? [selfupdate.Holding, ""] : [], r.held());
        Assert.Equal("1.0.0", selfupdate.CurrentVersion(s.layout));
        Assert.False(exists(s.layout.TrialFile));
        Assert.False(exists(selfupdate.DBCopyBefore(s.db, "1.0.1")));
        // A version that did not pass its checks is gone; one that waited in vain is kept for the next try.
        Assert.Equal(kept ? ["1.0.0", "1.0.1"] : ["1.0.0"], names(s.layout.Versions));
        Assert.DoesNotContain(names(s.layout.Root), n => n.StartsWith(".check-db", StringComparison.Ordinal));
        // It can be tried again.
        Assert.Equal(true, r.u.Start("1.0.1")["ok"]);
        r.settled();
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestAnUpdateToAGoVersionNeedsTheServicesFileThatStartsOne()
    {
        var s = newSetup(t);
        releaseIn(install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true);
        releaseIn(install.VersionDir(s.layout, "1.0.1"), "1.0.1", false, true);
        selfupdate.SwitchTo(s.layout, "1.0.0");
        // The TypeScript gasho-hub's own file: node launcher.mjs start.
        write(s.serviceFile, $"[Service]\nExecStart=\"/usr/bin/node\" \"{s.layout.Launcher}\" start\n");
        var r = newRun(s, new opts());
        r.u.Load();
        r.u.Start("1.0.1");
        Assert.Equal(-1, r.settled());
        string e = (string)((Dictionary<string, object?>)r.u.Info()["failed"]!)["error"]!;
        Assert.Contains("TS 版の launcher では起動できない", e, StringComparison.Ordinal);
        Assert.Contains(install.InstallCommand(), e, StringComparison.Ordinal);
        // Installed before: kept.
        Assert.True(selfupdate.WholeRelease(install.VersionDir(s.layout, "1.0.1")));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestATypeScriptVersionThatIsNotThereIsNotDownloaded()
    {
        var s = newSetup(t);
        var err = await Assert.ThrowsAsync<GoError>(() => selfupdate.InstallVersion(s.layout, "0.29.0", "node", "http://127.0.0.1:9/hub", ct));
        Assert.Contains("TS 版（npm の 0.x）", err.Message, StringComparison.Ordinal);
        err = await Assert.ThrowsAsync<GoError>(() => selfupdate.InstallVersion(s.layout, "2.0.0", "node", "http://127.0.0.1:9/hub", ct));
        Assert.Contains("1.x ではない", err.Message, StringComparison.Ordinal);
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestAVersionThatWentBackByItselfSaysWhyForAWeek()
    {
        var s = newSetup(t);
        releaseIn(install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true);
        selfupdate.SwitchTo(s.layout, "1.0.0");
        long now = 10_000_000_000;
        write(s.layout.RollbackFile, $@"{{""from"":""1.0.1"",""to"":""1.0.0"",""error"":""listen EACCES"",""at"":{now - 1000}}}");
        var o = new opts { now = () => now };
        var r = newRun(s, o);
        r.u.Load();
        Assert.Equal(literal($@"{{""from"": ""1.0.1"", ""to"": ""1.0.0"", ""at"": {now - 1000}, ""error"": ""listen EACCES""}}"), asJSON(r.u.Info()["rolledBack"]));
        o.now = () => now + 8L * 24 * 3_600_000;
        var later = newRun(s, o);
        later.u.Load();
        Assert.Null(later.u.Info().GetValueOrDefault("rolledBack"));
    }

    // ---- the start on trial (the TypeScript launcher's) ----

    [Fact]
    public void TestAStartCountsOnceOnTrialAndGoesBackAfterThat()
    {
        var trial = new selfupdate.Trial { From = "0.28.1", To = "1.0.0", At = 1 };
        Assert.Equal(selfupdate.PlanStart, selfupdate.PlanStartOf(new selfupdate.Trial(), false, "1.0.0", "1.0.0"));
        Assert.Equal(selfupdate.PlanDropTrial, selfupdate.PlanStartOf(trial, true, "0.28.1", "1.0.0"));
        Assert.Equal(selfupdate.PlanStart, selfupdate.PlanStartOf(trial, true, "1.0.0", "1.0.1"));
        Assert.Equal(selfupdate.PlanTry, selfupdate.PlanStartOf(trial, true, "1.0.0", "1.0.0"));
        trial.Starts = 1;
        Assert.Equal(selfupdate.PlanRollback, selfupdate.PlanStartOf(trial, true, "1.0.0", "1.0.0"));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestAVersionOnTrialThatEndedGoesBackToTheTypeScriptOneWithWhy()
    {
        var s = newSetup(t);
        tsVersionIn(install.VersionDir(s.layout, "0.28.1"));
        releaseIn(install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true);
        selfupdate.BeginTrial(s.layout, "0.28.1", "1.0.0", 5);
        var logged = new List<string>();
        void log(string l) => logged.Add(l);
        // The first start is counted.
        Assert.Equal("", selfupdate.StartOnTrial(s.layout, "1.0.0", log, 10));
        Assert.Equal(1, selfupdate.ReadTrial(s.layout.TrialFile)?.Starts);
        selfupdate.RecordFailure(s.layout, "1.0.0", "/api/health に答えませんでした", 11);
        // The next: back to the version before.
        Assert.Equal("0.28.1", selfupdate.StartOnTrial(s.layout, "1.0.0", log, 20));
        Assert.Equal("0.28.1", selfupdate.CurrentVersion(s.layout));
        var back = selfupdate.ReadRecord(s.layout.RollbackFile);
        Assert.Equal(new selfupdate.Record { From = "1.0.0", To = "0.28.1", At = 20, Error = "/api/health に答えませんでした" }, back);
        Assert.False(exists(s.layout.TrialFile) || exists(s.layout.LastErrorFile));
        Assert.Contains("went back to 0.28.1", logged[0], StringComparison.Ordinal);

        // Killed without a word: why says so.
        selfupdate.BeginTrial(s.layout, "0.28.1", "1.0.0", 30);
        selfupdate.StartOnTrial(s.layout, "1.0.0", log, 31);
        selfupdate.StartOnTrial(s.layout, "1.0.0", log, 32);
        Assert.Equal(selfupdate.EndedUnconfirmed, selfupdate.ReadRecord(s.layout.RollbackFile)?.Error);

        // A stop on trial is not a failure; nor is a version not there to go back to.
        selfupdate.BeginTrial(s.layout, "0.28.1", "1.0.0", 40);
        selfupdate.StartOnTrial(s.layout, "1.0.0", log, 41);
        selfupdate.StoppedOnTrial(s.layout, "1.0.0");
        Assert.Equal("", selfupdate.StartOnTrial(s.layout, "1.0.0", log, 42));
        Directory.Delete(install.VersionDir(s.layout, "0.28.1"), recursive: true);
        Assert.Equal("", selfupdate.StartOnTrial(s.layout, "1.0.0", log, 43));
        Assert.Equal("1.0.0", selfupdate.CurrentVersion(s.layout));
        Assert.False(exists(s.layout.TrialFile));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestTheTypeScriptGashoHubsFilesAreReadAsItWritesThem()
    {
        var s = newSetup(t);
        mkdir(s.layout.Root);
        // JSON.stringify(v, null, 2) of the TypeScript launcher, a number that is not whole, and a broken file.
        write(s.layout.TrialFile, "{\n  \"from\": \"0.28.0\",\n  \"to\": \"0.28.1\",\n  \"at\": 1764000000000,\n  \"starts\": 1\n}\n");
        Assert.Equal(new selfupdate.Trial { From = "0.28.0", To = "0.28.1", At = 1_764_000_000_000, Starts = 1 }, selfupdate.ReadTrial(s.layout.TrialFile));
        write(s.layout.UpdateFile, @"{""from"":""0.28.0"",""to"":""0.28.1"",""at"":1.5}");
        Assert.Equal(1, selfupdate.ReadRecord(s.layout.UpdateFile)?.At);
        write(s.layout.TrialFile, "{");
        Assert.Null(selfupdate.ReadTrial(s.layout.TrialFile));
        write(s.layout.TrialFile, @"{""from"":""latest"",""to"":""0.28.1""}");
        Assert.Null(selfupdate.ReadTrial(s.layout.TrialFile));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestAfterGoingBackTheStartOfTheVersionBeforeKeepsTheCopyOfTheDatabaseFromBeforeTheUpdate()
    {
        var s = newSetup(t);
        releaseIn(install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true);
        releaseIn(install.VersionDir(s.layout, "1.1.0"), "1.1.0", false, true);
        // 1.0.0 → 1.1.0: the copy taken before the switch; 1.1.0 migrated hub.db, failed on trial and went back.
        write(selfupdate.DBCopyBefore(s.db, "1.1.0"), "before 1.1.0");
        selfupdate.BeginTrial(s.layout, "1.0.0", "1.1.0", 1);
        Assert.Equal("", selfupdate.StartOnTrial(s.layout, "1.1.0", _ => { }, 2));
        Assert.Equal("1.0.0", selfupdate.StartOnTrial(s.layout, "1.1.0", _ => { }, 3));
        // 1.0.0 starts, not on trial: what serve does then.
        var r = newRun(s, new opts());
        r.u.Load();
        Assert.False(r.u.OnTrial());
        r.u.Prune();
        Assert.Equal("before 1.1.0", File.ReadAllText(selfupdate.DBCopyBefore(s.db, "1.1.0")));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestAConfirmKeepsTheCopyOfTheVersionThatWentBackLast()
    {
        var s = newSetup(t);
        foreach (string v in new[] { "1.0.0", "1.1.0", "1.2.0" })
        {
            releaseIn(install.VersionDir(s.layout, v), v, false, true);
            write(selfupdate.DBCopyBefore(s.db, v), v);
        }
        write(s.layout.RollbackFile, @"{""from"":""1.1.0"",""to"":""1.0.0"",""error"":""x"",""at"":1}");
        selfupdate.BeginTrial(s.layout, "1.0.0", "1.2.0", 2);
        var r = newRun(s, new opts { version = "1.2.0" });
        r.u.Load();
        r.u.Confirm();
        Assert.True(exists(selfupdate.DBCopyBefore(s.db, "1.2.0")));
        Assert.True(exists(selfupdate.DBCopyBefore(s.db, "1.1.0")));
        Assert.False(exists(selfupdate.DBCopyBefore(s.db, "1.0.0")));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public void TestCurrentIsNeverSwitchedToAVersionThatIsNotWhole()
    {
        var s = newSetup(t);
        releaseIn(install.VersionDir(s.layout, "1.0.0"), "1.0.0", false, true);
        selfupdate.SwitchTo(s.layout, "1.0.0");
        // Not there, and half put in place (gasho-hub that may not be run yet).
        Assert.Throws<GoError>(() => selfupdate.SwitchTo(s.layout, "1.0.1"));
        string half = install.VersionDir(s.layout, "1.0.2");
        mkdir(half);
        write(Path.Combine(half, "gasho-hub"), "");
        Assert.Throws<GoError>(() => selfupdate.SwitchTo(s.layout, "1.0.2"));
        Assert.Throws<GoError>(() => selfupdate.BeginTrial(s.layout, "1.0.0", "1.0.2", 1));
        Assert.False(exists(s.layout.TrialFile));
        Assert.Equal("1.0.0", selfupdate.CurrentVersion(s.layout));
        // The TypeScript one, by its cli.js.
        tsVersionIn(install.VersionDir(s.layout, "0.28.1"));
        selfupdate.SwitchTo(s.layout, "0.28.1");
        Assert.Equal("0.28.1", selfupdate.CurrentVersion(s.layout));
    }
}
