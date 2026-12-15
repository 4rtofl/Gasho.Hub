// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/beta_test.go: the Beta features, through the relay.

namespace Gasho.Hub.Tests.Relay;

using System.Text;
using Gasho.Hub.Beta;
using Gasho.Hub.Relay;

public sealed class BetaTests
{
    static Dictionary<string, object?> m(params (string Key, object? Value)[] pairs) => peer.m(pairs);

    static List<object?> l(params object?[] items) => [.. items];

    static Dictionary<string, object?> o(object? v) => (Dictionary<string, object?>)v!;

    static string asJSON(object? v) => peer.asJSON(v);

    static Task<Dictionary<string, object?>> resultOf(peer p, string requestID) => HeadingsTests.resultOf(p, requestID);

    /// <summary>The relay started with the list of Beta features of the tests.</summary>
    static Task<hubT> startBeta() => hubT.start(new relay.Sources { Beta = beta.Parse(Encoding.UTF8.GetBytes(testList)) });

    const string testList = """
        {
          "features": [
            {"id": "web-only", "name": "画面だけ", "description": "d", "epic": "4rtofl/Gasho.Epic#262", "status": "trial", "default": true,
             "requires": {"web": "1.43.0"}},
            {"id": "both", "name": "両方", "description": "d", "epic": "4rtofl/Gasho.Epic#262", "judge": "4rtofl/Gasho.Epic#300",
             "status": "iterate", "default": false, "requires": {"web": "1.43.0", "daemon": "1.30.0"}}
          ],
          "concluded": [
            {"id": "done", "name": "済み", "description": "d", "epic": "4rtofl/Gasho.Epic#200", "judge": "4rtofl/Gasho.Epic#201",
             "result": "plugin", "reason": "使う人が限られるため", "plugin": "done-plugin"}
          ]
        }
        """;

    /// <summary>The state of the Beta feature id in what a browser was told (beta of a snapshot or of a beta message).
    /// </summary>
    static Dictionary<string, object?> featureIn(Dictionary<string, object?> msg, string id)
    {
        foreach (var f in (List<object?>)o(msg["beta"])["features"]!)
        {
            if ((string?)o(f)["id"] == id)
            {
                return o(f);
            }
        }
        Assert.Fail($"no {id}: {asJSON(msg["beta"])}");
        return null!;
    }

    /// <summary>enabled of what a gasho-daemon was told.</summary>
    static List<object?> enabledOf(Dictionary<string, object?> msg) => (List<object?>)msg["enabled"]!;

    static List<object?> reasonsOf(Dictionary<string, object?> f)
    {
        var output = new List<object?>();
        foreach (var x in (List<object?>)f["missing"]!)
        {
            output.Add((string)o(x)["part"]! + ":" + (string)o(x)["reason"]!);
        }
        return output;
    }

    static async Task<(peer Page, Dictionary<string, object?> Snapshot)> page(hubT h, string cookie, string web)
    {
        var p = await h.dial("/ws/client", cookie);
        var snapshot = await p.next("snapshot");
        await p.send(m(("type", "features"), ("features", l("machine.sessions")), ("web", web), ("beta", l("web-only", "both"))));
        return (p, snapshot);
    }

    // The On/Off of a Beta feature is kept in hub.db and told to every page and gasho-daemon; one not chosen follows the
    // list; on Stable none is enabled, and back on Beta each follows its choice again (4rtofl/Gasho.Hub#118).
    [Fact]
    public async Task TestTheBetaFeaturesAreChosenKeptAndToldToEveryPartThatSaysWhatItIs()
    {
        await using var h = await startBeta();
        var (machine, daemon, pc, cookie) = await h.registered("1.30.0");

        // A page that says what it is is told the Beta features; one not chosen follows its default.
        await pc.send(m(("type", "features"), ("features", l("machine.sessions")), ("web", "1.43.0"), ("beta", l("web-only", "both"))));
        var told = await pc.next("beta");
        var f = featureIn(told, "web-only");
        Assert.True(Equals(f["enabled"], true) && Equals(f["on"], true) && Equals(f["chosen"], false), $"web-only: {asJSON(f)}");
        var both = featureIn(told, "both");
        Assert.True(Equals(both["enabled"], false) && Equals(both["on"], false) && (string?)both["judge"] == "4rtofl/Gasho.Epic#300" &&
            (string?)both["status"] == "iterate", $"both: {asJSON(both)}");
        // The gasho-daemon has not said it knows it.
        var want = l(m(("part", "daemon"), ("need", "1.30.0"), ("have", "1.30.0"), ("reason", "undeclared"), ("machine", machine), ("name", "ubuntu")));
        Assert.True(asJSON(both["missing"]) == asJSON(want), $"missing: {asJSON(both["missing"])}");
        Assert.True((string?)o(told["beta"])["channel"] == "beta", $"channel: {asJSON(told["beta"])}");

        // Once it says it does, the page is told again, and the gasho-daemon is told what is enabled (the screen left
        // out).
        await daemon.send(m(("type", "capabilities"), ("betaFeatures", l("both", "Not an id"))));
        var got = enabledOf(await daemon.next("beta"));
        Assert.True(asJSON(got) == asJSON(l("web-only")), $"daemon: {asJSON(got)}");
        f = featureIn(await pc.next("beta"), "both");
        Assert.True(((List<object?>)f["missing"]!).Count == 0 && Equals(f["enabled"], false), $"both, said: {asJSON(f)}");

        // Turned On from one page, every page and the gasho-daemon are told, then the page is answered.
        var (phone, _) = await page(h, cookie, "1.43.0");
        await phone.next("beta");
        await pc.send(m(("type", "beta.set"), ("requestId", "a"), ("id", "both"), ("on", true)));
        foreach (var p in new[] { pc, phone })
        {
            f = featureIn(await p.next("beta"), "both");
            Assert.True(Equals(f["enabled"], true) && Equals(f["on"], true) && Equals(f["chosen"], true), $"on: {asJSON(f)}");
        }
        got = enabledOf(await daemon.next("beta"));
        Assert.True(asJSON(got) == asJSON(l("web-only", "both")), $"daemon, on: {asJSON(got)}");
        var r = await resultOf(pc, "a");
        Assert.True(Equals(r["ok"], true), $"set: {asJSON(r)}");
        await pc.send(m(("type", "beta.set"), ("requestId", "b"), ("id", "web-only"), ("on", false)));
        f = featureIn(await phone.next("beta"), "web-only");
        Assert.True(Equals(f["enabled"], false) && Equals(f["on"], false), $"off: {asJSON(f)}");
        await daemon.next("beta");
        await resultOf(pc, "b");

        // On Stable, no Beta feature is enabled, and each keeps its choice; back on Beta, each follows it again.
        await pc.send(m(("type", "server.channel.set"), ("requestId", "s"), ("channel", "stable")));
        var stable = await phone.next("beta");
        Assert.True((string?)o(stable["beta"])["channel"] == "stable", $"stable: {asJSON(stable)}");
        f = featureIn(stable, "both");
        Assert.True(Equals(f["enabled"], false) && Equals(f["on"], true), $"both, stable: {asJSON(f)}");
        got = enabledOf(await daemon.next("beta"));
        Assert.True(got.Count == 0, $"daemon, stable: {asJSON(got)}");
        r = await resultOf(pc, "s");
        Assert.True(Equals(r["ok"], true), $"stable: {asJSON(r)}");
        await pc.send(m(("type", "server.channel.set"), ("requestId", "t"), ("channel", "beta")));
        var back = await phone.next("beta");
        Assert.True(Equals(featureIn(back, "both")["enabled"], true) && Equals(featureIn(back, "web-only")["enabled"], false), $"back on beta: {asJSON(back)}");
        got = enabledOf(await daemon.next("beta"));
        Assert.True(asJSON(got) == asJSON(l("both")), $"daemon, back on beta: {asJSON(got)}");
        r = await resultOf(pc, "t");
        Assert.True(Equals(r["ok"], true), $"beta: {asJSON(r)}");

        // What cannot be chosen is refused, and changes nothing.
        foreach (var (rid, msg) in new (string, Dictionary<string, object?>)[]
        {
            ("c", m(("type", "beta.set"), ("id", "gone"), ("on", true))),
            ("d", m(("type", "beta.set"), ("id", "both"), ("on", "yes"))),
            ("e", m(("type", "beta.set"), ("id", "both"))),
        })
        {
            msg["requestId"] = rid;
            await pc.send(msg);
            r = await resultOf(pc, rid);
            Assert.True(Equals(r["ok"], false) && r.GetValueOrDefault("error") is string { Length: > 0 }, $"{rid}: {asJSON(r)}");
        }
        await phone.notSent("beta");

        // A page too old for a feature, or that does not say it knows it, does not have it enabled; told why.
        var (old, _) = await page(h, cookie, "1.42.0");
        f = featureIn(await old.next("beta"), "both");
        Assert.True(Equals(f["enabled"], false) && asJSON(reasonsOf(f)) == asJSON(l("web:version")), $"old page: {asJSON(f)}");

        // The gasho-daemon gone, the feature that needs one is not enabled.
        daemon.c.Abort();
        f = featureIn(await phone.next("beta"), "both");
        Assert.True(Equals(f["enabled"], false) && asJSON(reasonsOf(f)) == asJSON(l("daemon:offline")), $"offline: {asJSON(f)}");

        // Kept over a restart, the choices of ids the list does not have too.
        beta.Choose(h.App.DB, "gone", true);
        await h.restart();
        var (_, snapshot) = await page(h, cookie, "1.43.0");
        f = featureIn(snapshot, "both");
        Assert.True(Equals(f["on"], true) && Equals(f["chosen"], true), $"both, restarted: {asJSON(f)}");
        f = featureIn(snapshot, "web-only");
        Assert.True(Equals(f["on"], false) && Equals(f["chosen"], true), $"web-only, restarted: {asJSON(f)}");
        var choices = beta.Choices(h.App.DB);
        Assert.True(asJSON(choices) == asJSON(new Dictionary<string, bool> { ["both"] = true, ["web-only"] = false, ["gone"] = true }), $"choices: {asJSON(choices)}");
    }

    // Going back to the default forgets the choice; another page is told, and the list's default stands.
    [Fact]
    public async Task TestABetaFeatureGoesBackToItsDefault()
    {
        await using var h = await startBeta();
        var (_, _, pc, cookie) = await h.registered("1.30.0");
        var (phone, _) = await page(h, cookie, "1.43.0");
        await phone.next("beta");
        await pc.send(m(("type", "beta.set"), ("requestId", "a"), ("id", "web-only"), ("on", false)));
        var f = featureIn(await phone.next("beta"), "web-only");
        Assert.True(Equals(f["on"], false) && Equals(f["chosen"], true), $"off: {asJSON(f)}");
        await pc.send(m(("type", "beta.set"), ("requestId", "b"), ("id", "web-only"), ("on", null)));
        f = featureIn(await phone.next("beta"), "web-only");
        Assert.True(Equals(f["on"], true) && Equals(f["chosen"], false) && Equals(f["enabled"], true), $"default: {asJSON(f)}");
        var choices = beta.Choices(h.App.DB);
        Assert.True(choices.Count == 0, $"choices: {asJSON(choices)}");
    }

    // The features whose trial is over are told with what became of them, and why.
    [Fact]
    public async Task TestTheConcludedBetaFeaturesAreToldWithTheirResultAndReason()
    {
        await using var h = await startBeta();
        var (_, _, _, cookie) = await h.registered("1.30.0");
        var (_, snapshot) = await page(h, cookie, "1.43.0");
        var want = l(m(
            ("id", "done"), ("name", "済み"), ("description", "d"), ("epic", "4rtofl/Gasho.Epic#200"), ("judge", "4rtofl/Gasho.Epic#201"),
            ("result", "plugin"), ("reason", "使う人が限られるため"), ("plugin", "done-plugin")));
        object? got = o(snapshot["beta"])["concluded"];
        Assert.True(asJSON(got) == asJSON(want), $"concluded: {asJSON(got)}");
    }

    // A page or a gasho-daemon that does not say what it is is sent no beta message (an older one may not know it); the
    // snapshot has it all the same.
    [Fact]
    public async Task TestPartsThatDoNotSayWhatTheyAreAreSentNoBeta()
    {
        await using var h = await startBeta();
        var (_, daemon, pc, _) = await h.registered("1.30.0");
        await pc.send(m(("type", "features"), ("features", l("machine.sessions"))));
        await daemon.send(m(("type", "capabilities")));
        await pc.next("machine");
        await pc.send(m(("type", "beta.set"), ("requestId", "a"), ("id", "both"), ("on", true)));
        await resultOf(pc, "a");
        await pc.notSent("beta");
        // What the gasho-daemon was sent before the answer to a message of its own holds no beta.
        await daemon.send(m(("type", "worktree.name"), ("requestId", "z"), ("path", "/w/a"), ("name", "a")));
        for (var got = await daemon.next(""); (string?)got["type"] != "worktree.name.result"; got = await daemon.next(""))
        {
            Assert.False((string?)got["type"] == "beta", $"sent: {asJSON(got)}");
        }
    }

    // With the list this Gasho server is built with, which does not have hello, and the On/Off of hello (taken out of
    // the list) left in hub.db, gasho-hub starts, tells the screens and the gasho-daemons the list without it, and
    // refuses to choose it; the row is left as it is (4rtofl/Gasho.Hub#126).
    [Fact]
    public async Task TestAChoiceOfAFeatureTakenOutOfTheListIsIgnored()
    {
        await using var h = await hubT.start();
        beta.Choose(h.App.DB, "hello", true);
        await h.restart();
        var (_, daemon, pc, cookie) = await h.registered("1.30.0");
        var ids = new List<object?>(beta.Defined.Features.Count);
        foreach (var f in beta.Defined.Features)
        {
            ids.Add(f.ID);
        }
        static List<object?> idsOf(object? b)
        {
            var mm = o(b);
            var got = new List<object?>();
            foreach (var f in (List<object?>)mm["features"]!)
            {
                got.Add(o(f)["id"]);
            }
            Assert.True((string?)mm["channel"] == "beta" && ((List<object?>)mm["concluded"]!).Count == beta.Defined.Concluded.Count, $"beta: {asJSON(b)}");
            return got;
        }

        var p = await h.dial("/ws/client", cookie);
        var told = idsOf((await p.next("snapshot"))["beta"]);
        Assert.True(asJSON(told) == asJSON(ids), $"snapshot: {asJSON(told)}");
        await pc.send(m(("type", "features"), ("features", l("machine.sessions")), ("web", "1.43.0"), ("beta", l("hello"))));
        told = idsOf((await pc.next("beta"))["beta"]);
        Assert.True(asJSON(told) == asJSON(ids), $"beta: {asJSON(told)}");
        await daemon.send(m(("type", "capabilities"), ("betaFeatures", l("hello"))));
        var enabled = enabledOf(await daemon.next("beta"));
        Assert.False(enabled.Contains("hello"), $"daemon: {asJSON(enabled)}");

        foreach (var (rid, on) in new (string, object?)[] { ("a", false), ("b", null) })
        {
            await pc.send(m(("type", "beta.set"), ("requestId", rid), ("id", "hello"), ("on", on)));
            var r = await resultOf(pc, rid);
            Assert.True(Equals(r["ok"], false) && r.GetValueOrDefault("error") is string { Length: > 0 }, $"{rid}: {asJSON(r)}");
        }
        await pc.notSent("beta");
        var choices = beta.Choices(h.App.DB);
        Assert.True(asJSON(choices) == asJSON(new Dictionary<string, bool> { ["hello"] = true }), $"choices: {asJSON(choices)}");
    }
}
