// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/relay_test.go's TestTheAutomationsOfAWorkingServerAreListedPausedAndTheirRunsRead, the test of
// automations.go. It waits for the commands relayed and the capabilities of a gasho-daemon (4rtofl/Gasho.Hub#208).

namespace Gasho.Hub.Tests.Relay;

public sealed class AutomationsTests
{
    static Dictionary<string, object?> m(params (string Key, object? Value)[] pairs) => peer.m(pairs);

    static List<object?> l(params object?[] items) => [.. items];

    static Dictionary<string, object?> o(object? v) => (Dictionary<string, object?>)v!;

    static string asJSON(object? v) => peer.asJSON(v);

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#208")]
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
}
