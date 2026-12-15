// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/staging_test.go: what the staging stage is told. It waits for the sessions of a gasho-daemon and
// the commands relayed (4rtofl/Gasho.Hub#208).

namespace Gasho.Hub.Tests.Relay;

using System.Net.WebSockets;
using Gasho.Hub.Relay;

public sealed class StagingTests
{
    static Dictionary<string, object?> m(params (string Key, object? Value)[] pairs) => peer.m(pairs);

    static List<object?> l(params object?[] items) => [.. items];

    static Task<relay.Idle> idle(hubT h) => h.Hub.Idle(TestContext.Current.CancellationToken);

    // The staging stage is told when a person last did something on a screen, and how many sessions an agent is taking
    // a turn in (4rtofl/Gasho.Epic#614). A page left open, with what it sends by itself, does not count as a person.
    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#208")]
    public async Task TestTheStagingStageIsToldWhenAPersonLastDidSomethingAndHowManySessionsAreAtWork()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, _) = await h.registered("1.10.0");
        var got = await idle(h);
        Assert.True(got == new relay.Idle(), $"at the start: {got}");

        // What a page sends by itself: not a person.
        foreach (var page in new[]
        {
            m(("type", "presence"), ("visible", true)),
            m(("type", "features"), ("features", l("machine.sessions"))),
            m(("type", "transcript.watch"), ("machine", machine), ("sessionIds", l("s1"))),
            m(("type", "machine.get"), ("machine", machine)),
            m(("type", "token.days.get")),
            m(("type", "notification.read"), ("ids", l())),
            m(("type", "plugin.catalog.get")),
            m(("type", "session.history"), ("requestId", "h"), ("machine", machine)),
        })
        {
            await browser.send(page);
        }
        await browser.send(m(("type", "ping")));
        await browser.next("pong");
        got = await idle(h);
        Assert.True(got.LastUserInputAt == 0, $"a page left open counted as a person: {got}");

        // Busy sessions count; one waiting for an answer, or idle, does not.
        await daemon.send(m(("type", "sessions"), ("sessions", l(
            m(("sessionId", "s1"), ("cwd", "/x"), ("status", "busy"), ("managed", true)),
            m(("sessionId", "s2"), ("cwd", "/x"), ("status", "waiting"), ("managed", true)),
            m(("sessionId", "s3"), ("cwd", "/x"), ("status", "idle"), ("managed", true)),
            m(("sessionId", "s4"), ("cwd", "/x"), ("status", "busy"), ("managed", true))))));
        await browser.next("machine", "machine.sessions");
        got = await idle(h);
        Assert.True(got.BusySessions == 2 && got.LastUserInputAt == 0, $"sessions at work: {got}");

        // A message sent to a session is a person's.
        long before = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();
        await browser.send(m(("type", "session.input"), ("requestId", "c"), ("machine", machine), ("sessionId", "s3"), ("text", "直して")));
        await daemon.next("session.input");
        got = await idle(h);
        Assert.True(got.LastUserInputAt >= before && got.LastUserInputAt <= DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(), $"after a message: {got} (from {before})");
        // And stays as it was while the page goes on by itself.
        await browser.send(m(("type", "presence"), ("visible", true)));
        await browser.send(m(("type", "ping")));
        await browser.next("pong");
        var again = await idle(h);
        Assert.True(again.LastUserInputAt == got.LastUserInputAt, $"moved by the page: {again}, was {got}");

        // The sessions of a working server gone are not at work here.
        await daemon.c.CloseAsync(WebSocketCloseStatus.NormalClosure, "", TestContext.Current.CancellationToken);
        await browser.next("machine");
        got = await idle(h);
        Assert.True(got.BusySessions == 0, $"offline: {got}");
    }
}
