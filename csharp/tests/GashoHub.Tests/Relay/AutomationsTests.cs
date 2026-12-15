// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/relay_test.go's TestTheAutomationsOfAWorkingServerAreListedPausedAndTheirRunsRead and
// TestReactionsAreMadeChangedRemovedRunAndTheirRunsTold, the tests of automations.go. They wait for the commands relayed
// and the capabilities of a gasho-daemon (4rtofl/Gasho.Hub#208).

namespace Gasho.Hub.Tests.Relay;

public sealed class AutomationsTests
{
    static Dictionary<string, object?> m(params (string Key, object? Value)[] pairs) => peer.m(pairs);

    static List<object?> l(params object?[] items) => [.. items];

    static Dictionary<string, object?> o(object? v) => (Dictionary<string, object?>)v!;

    static string asJSON(object? v) => peer.asJSON(v);

    [Fact]
    public async Task TestTheAutomationsOfAWorkingServerAreListedPausedAndTheirRunsRead()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, cookie) = await h.registered("1.51.0");

        await browser.send(m(("type", "automation.set"), ("requestId", "a"), ("machine", machine), ("id", "a1"), ("enabled", false)));
        var r = await browser.next("command.result");
        Assert.True((string?)o(r["result"])["error"] == "この working server の gasho-daemon は古いため、自動処理を扱えません。gasho-daemon を更新してください。", $"too old: {asJSON(r)}");

        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canAutomations", true)));
        var machineOf = o((await browser.next("machine"))["machine"]);
        Assert.True(Equals(machineOf["canAutomations"], true), $"machine: {asJSON(machineOf)}");
        var review = m(("id", "a1"), ("name", "triage"), ("enabled", true), ("createdAt", 1), ("activeSince", 1), ("prompt", "/auto-review-triage {number}"),
            ("trigger", m(("type", "review"), ("repo", "o/r"), ("body", "判定: ❌ Reject"))), ("folder", m(("type", "worktree"))));
        await daemon.send(m(("type", "automations"), ("automations", l(review, "not one", m(("name", "no id"))))));
        string got = asJSON(o((await browser.next("machine"))["machine"])["automations"]);
        string want = asJSON(l(review));
        Assert.True(got == want, $"automations: {got}");
        // A browser that connects later has them in its snapshot.
        var later = await h.dial("/ws/client", cookie);
        var ms = (List<object?>)(await later.next("snapshot"))["machines"]!;
        got = asJSON(o(ms[0])["automations"]);
        Assert.True(got == want, $"snapshot: {got}");

        // Pausing is checked, recorded with the automation's name, relayed and answered; the new list follows.
        await browser.send(m(("type", "automation.set"), ("requestId", "b"), ("machine", machine), ("id", "a1")));
        r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "b" && (string?)o(r["result"])["error"] == "止めるか再開するかの指定が正しくありません。", $"wrong: {asJSON(r)}");
        await browser.send(m(("type", "automation.set"), ("requestId", "c"), ("machine", machine), ("id", "a1"), ("enabled", false)));
        var e = o((await browser.next("event"))["event"]);
        Assert.True((string?)e["event"] == "Gasho:automation.set" && ((string)e["summary"]!).StartsWith("[pause] triage (a1) (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        var set = await daemon.next("automation.set");
        Assert.True((string?)set["id"] == "a1" && Equals(set["enabled"], false) && (string?)set["requestId"] != "c", $"relayed: {asJSON(set)}");
        var paused = new Dictionary<string, object?>(review)
        {
            ["enabled"] = false,
        };
        await daemon.send(m(("type", "automations"), ("automations", l(paused))));
        var first = o(((List<object?>)o((await browser.next("machine"))["machine"])["automations"]!)[0]);
        Assert.True(Equals(first["enabled"], false), $"paused: {asJSON(first)}");
        await daemon.send(m(("type", "command.result"), ("requestId", set["requestId"]), ("result", m(("ok", true)))));
        r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "c" && Equals(o(r["result"])["ok"], true), $"result: {asJSON(r)}");

        // The runs are read through the gasho-daemon, and not written in the operations log.
        await browser.send(m(("type", "automation.runs"), ("requestId", "d"), ("machine", machine), ("id", "a1"), ("limit", 501)));
        r = await browser.next("command.result");
        Assert.True((string?)o(r["result"])["error"] == "記録の数の指定が正しくありません。", $"limit: {asJSON(r)}");
        await browser.send(m(("type", "automation.runs"), ("requestId", "e"), ("machine", machine), ("id", "a1"), ("limit", 20)));
        var runs = await daemon.next("automation.runs");
        Assert.True((string?)runs["id"] == "a1" && Equals(runs["limit"], 20.0), $"relayed: {asJSON(runs)}");
        var run = m(("id", "r1"), ("automationId", "a1"), ("name", "triage"), ("at", 5), ("sessionId", "s1"),
            ("event", m(("kind", "review"), ("at", 4), ("repo", "o/r"), ("number", 12), ("state", "commented"))));
        await daemon.send(m(("type", "command.result"), ("requestId", runs["requestId"]), ("result", m(("ok", true), ("automationRuns", l(run))))));
        r = await browser.next("command.result");
        got = asJSON(o(r["result"])["automationRuns"]);
        want = asJSON(l(run));
        Assert.True((string?)r["requestId"] == "e" && got == want, $"runs: {asJSON(r)}");
        await browser.notSent("event");
    }

    // The Reactions (4rtofl/Gasho.Epic#823, docs/automations.md): a browser makes one, renames it or changes its emoji,
    // removes it, runs it now and has its conversation started again, through a gasho-daemon that says canReactions;
    // what is wrong is answered without being relayed, an older gasho-daemon is not asked, and the runs it tells as they
    // are added and filled in reach the browsers.
    [Fact]
    public async Task TestReactionsAreMadeChangedRemovedRunAndTheirRunsTold()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, _) = await h.registered("1.51.0");
        async Task<Dictionary<string, object?>> result(string id)
        {
            var r = await browser.next("command.result");
            Assert.True((string?)r["requestId"] == id, $"result of {id}: {asJSON(r)}");
            return o(r["result"]);
        }

        // A gasho-daemon that answers only automation.set and automation.runs is not sent the others (were they relayed,
        // the gasho-daemon would find them before those below, named "old").
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canAutomations", true)));
        var mm = o((await browser.next("machine"))["machine"]);
        Assert.True(Equals(mm["canAutomations"], true) && mm.GetValueOrDefault("canReactions") is null, $"machine: {asJSON(mm)}");
        const string tooOld = "この working server の gasho-daemon は古いため、Reactions を扱えません。gasho-daemon を更新してください。";
        var olds = new[]
        {
            m(("type", "automation.create"), ("name", "old")), m(("type", "automation.edit"), ("id", "old"), ("name", "old")),
            m(("type", "automation.remove"), ("id", "old")), m(("type", "automation.run"), ("id", "old")), m(("type", "automation.chat"), ("id", "old")),
        };
        for (int i = 0; i < olds.Length; i++)
        {
            var c = olds[i];
            (c["requestId"], c["machine"]) = ("old" + i, machine);
            await browser.send(c);
            var r = await result("old" + i);
            Assert.True((string?)r["error"] == tooOld, $"{c["type"]} too old: {asJSON(r)}");
        }

        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canAutomations", true), ("canReactions", true)));
        mm = o((await browser.next("machine"))["machine"]);
        Assert.True(Equals(mm["canReactions"], true), $"machine: {asJSON(mm)}");

        // Made: a wrong name is answered at once; a right one is recorded and relayed, and the gasho-daemon answers with
        // the Reaction and its conversation's session.
        await browser.send(m(("type", "automation.create"), ("requestId", "a"), ("machine", machine), ("name", " "), ("emoji", "🔧")));
        var got = await result("a");
        Assert.True((string?)got["error"] == "名前は 1〜80 文字で入れてください。", $"wrong name: {asJSON(got)}");
        await browser.send(m(("type", "automation.create"), ("requestId", "b"), ("machine", machine), ("name", "ci-fix"), ("emoji", "🔧🔧")));
        got = await result("b");
        Assert.True((string?)got["error"] == "絵文字の指定が正しくありません。", $"wrong emoji: {asJSON(got)}");
        await browser.send(m(("type", "automation.create"), ("requestId", "c"), ("machine", machine), ("name", "ci-fix"), ("emoji", "🔧")));
        var e = o((await browser.next("event"))["event"]);
        Assert.True((string?)e["event"] == "Gasho:automation.create" && ((string)e["summary"]!).StartsWith("[create] ci-fix [emoji: 🔧] (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        var create = await daemon.next("automation.create");
        Assert.True((string?)create["name"] == "ci-fix" && (string?)create["emoji"] == "🔧" && (string?)create["requestId"] != "c", $"relayed: {asJSON(create)}");
        var draft = m(("id", "a2"), ("name", "ci-fix"), ("emoji", "🔧"), ("draft", true), ("enabled", false), ("createdAt", 1), ("activeSince", 1), ("chatSessionId", "s9"));
        await daemon.send(m(("type", "automations"), ("automations", l(draft))));
        string drafts = asJSON(o((await browser.next("machine"))["machine"])["automations"]);
        Assert.True(drafts == asJSON(l(draft)), $"draft: {drafts}");
        await daemon.send(m(("type", "command.result"), ("requestId", create["requestId"]), ("result", m(("ok", true), ("automationId", "a2"), ("sessionId", "s9")))));
        got = await result("c");
        Assert.True(Equals(got["ok"], true) && (string?)got["automationId"] == "a2" && (string?)got["sessionId"] == "s9", $"made: {asJSON(got)}");
        // Its conversation's session says the Reaction it is of.
        var chat = m(("sessionId", "s9"), ("cwd", "/home/rg"), ("status", "idle"), ("managed", true), ("automationId", "a2"));
        await daemon.send(m(("type", "sessions"), ("sessions", l(chat))));
        var session = o(((List<object?>)o((await browser.next("machine"))["machine"])["sessions"]!)[0]);
        Assert.True((string?)session["automationId"] == "a2", $"session: {asJSON(session)}");

        // Renamed, and the emoji taken away with null: recorded with the name it had.
        await browser.send(m(("type", "automation.edit"), ("requestId", "d"), ("machine", machine), ("id", "a2"), ("name", "ci"), ("emoji", null)));
        e = o((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).StartsWith("[edit] ci-fix (a2) [name: ci] [emoji: none] (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        var edit = await daemon.next("automation.edit");
        Assert.True((string?)edit["id"] == "a2" && (string?)edit["name"] == "ci" && edit.TryGetValue("emoji", out var emoji) && emoji is null, $"relayed: {asJSON(edit)}");
        await daemon.send(m(("type", "command.result"), ("requestId", edit["requestId"]), ("result", m(("ok", true)))));
        got = await result("d");
        Assert.True(Equals(got["ok"], true), $"edited: {asJSON(got)}");

        // Run now, its conversation started again and removed: each recorded and relayed, and the answer comes back.
        foreach (var (typ, summary) in new (string, string)[]
        {
            ("automation.run", "[run] ci-fix (a2)"), ("automation.chat", "[chat] ci-fix (a2)"), ("automation.remove", "[remove] ci-fix (a2)"),
        })
        {
            await browser.send(m(("type", typ), ("requestId", typ), ("machine", machine)));
            got = await result(typ);
            Assert.True((string?)got["error"] == "自動処理の指定が正しくありません。", $"{typ} without an id: {asJSON(got)}");
            await browser.send(m(("type", typ), ("requestId", typ), ("machine", machine), ("id", "a2")));
            e = o((await browser.next("event"))["event"]);
            Assert.True((string?)e["event"] == "Gasho:" + typ && ((string)e["summary"]!).StartsWith(summary + " (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
            var relayed = await daemon.next(typ);
            Assert.True((string?)relayed["id"] == "a2", $"relayed: {asJSON(relayed)}");
            var answer = m(("ok", true));
            if (typ != "automation.remove")
            {
                answer["sessionId"] = "s10";
            }
            await daemon.send(m(("type", "command.result"), ("requestId", relayed["requestId"]), ("result", answer)));
            got = await result(typ);
            Assert.True(Equals(got["ok"], true) && (string?)got.GetValueOrDefault("sessionId") == (string?)answer.GetValueOrDefault("sessionId"), $"{typ}: {asJSON(got)}");
        }

        // A run told as it is added or filled in goes to every browser with its working server, not kept; a summary
        // longer than 4000 is cut there, and what is not a run is not told.
        var run = m(("id", "r1"), ("automationId", "a2"), ("name", "ci-fix"), ("at", 5), ("sessionId", "s1"), ("finishedAt", 9),
            ("summary", new string('あ', 4001)), ("event", m(("kind", "manual"), ("at", 5))));
        await daemon.send(m(("type", "automationRun"), ("run", run)));
        var told = await browser.next("automationRun");
        var r1 = o(told["run"]);
        Assert.True((string?)told["machine"] == machine && (string?)r1["id"] == "r1" && Equals(r1["finishedAt"], 9.0) && (string?)r1["summary"] == new string('あ', 4000) &&
            (string?)o(r1["event"])["kind"] == "manual", $"run: {asJSON(told)}");
        await daemon.send(m(("type", "automationRun"), ("run", m(("id", "r2")))));
        await daemon.send(m(("type", "automationRun"), ("run", "r3")));
        await browser.notSent("automationRun");
    }
}
