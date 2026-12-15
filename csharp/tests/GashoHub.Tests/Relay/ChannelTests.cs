// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/channel_test.go: the release channel, through the relay. The devices are made with package store
// here, as in RelayTests, not with /api/pair as Go's test does.

namespace Gasho.Hub.Tests.Relay;

using Gasho.Hub.Channel;
using Gasho.Hub.Relay;

public sealed class ChannelTests
{
    static Dictionary<string, object?> m(params (string Key, object? Value)[] pairs) => peer.m(pairs);

    static Dictionary<string, object?> o(object? v) => (Dictionary<string, object?>)v!;

    static string asJSON(object? v) => peer.asJSON(v);

    [Fact]
    public async Task TestTheReleaseChannelIsBetaUntilSetAndEveryoneIsToldOfIt()
    {
        using var changed = new SemaphoreSlim(0);
        await using var h = await hubT.start(new relay.Sources { ChannelChanged = () => changed.Release() });

        // Nothing set: Beta, in the snapshot and to a gasho-daemon as it connects.
        var (machine, token) = h.machine("ubuntu");
        var (_, cookie) = h.browser("iPhone");
        var browser = await h.dial("/ws/client", cookie);
        var s = o((await browser.next("snapshot"))["server"]);
        Assert.True((string?)s["releaseChannel"] == "beta", $"snapshot: {asJSON(s)}");
        var daemon = await h.dial("/ws/daemon");
        await daemon.send(m(("type", "hello"), ("machineId", machine), ("token", token), ("daemonVersion", "1.40.0")));
        await daemon.next("welcome");
        var got = await daemon.next("release.channel");
        Assert.True((string?)got["channel"] == "beta", $"hello: {asJSON(got)}");
        await browser.next("machine");

        // Set to Stable: kept, and told to the browsers, the gasho-daemons and the look-ups of the latest versions.
        await browser.send(m(("type", "server.channel.set"), ("requestId", "a"), ("channel", "stable")));
        s = o((await browser.next("server"))["server"]);
        Assert.True((string?)s["releaseChannel"] == "stable", $"server: {asJSON(s)}");
        got = await daemon.next("release.channel");
        Assert.True((string?)got["channel"] == "stable", $"daemon: {asJSON(got)}");
        var r = await browser.next("server.result");
        Assert.True((string?)r["requestId"] == "a" && Equals(o(r["result"])["ok"], true), $"result: {asJSON(r)}");
        Assert.True(await changed.WaitAsync(TimeSpan.FromSeconds(5), TestContext.Current.CancellationToken), "not told of the change");
        var c = channel.Get(h.App.DB);
        Assert.True(c == channel.Stable, $"kept: {c}");

        // The same again: answered, nothing to tell.
        await browser.send(m(("type", "server.channel.set"), ("requestId", "b"), ("channel", "stable")));
        r = await browser.next("server", "server.result");
        Assert.True((string?)r["type"] == "server.result" && Equals(o(r["result"])["ok"], true), $"same: {asJSON(r)}");
        Assert.False(changed.CurrentCount > 0, "told of no change");

        // Not a channel.
        object?[] bad = ["nightly", "", 1, null];
        for (int i = 0; i < bad.Length; i++)
        {
            string rid = ((char)('c' + i)).ToString();
            await browser.send(m(("type", "server.channel.set"), ("requestId", rid), ("channel", bad[i])));
            r = await browser.next("server.result");
            Assert.True((string?)r["requestId"] == rid && (string?)o(r["result"]).GetValueOrDefault("error") == "チャネルの指定が正しくありません（beta か stable）。",
                $"{asJSON(bad[i])}: {asJSON(r)}");
        }

        // Kept across a restart: a gasho-daemon that connects again is told Stable.
        await h.restart();
        var again = await h.dial("/ws/daemon");
        await again.send(m(("type", "hello"), ("machineId", machine), ("token", token), ("daemonVersion", "1.40.0")));
        await again.next("welcome");
        got = await again.next("release.channel");
        Assert.True((string?)got["channel"] == "stable", $"again: {asJSON(got)}");
        var other = await h.dial("/ws/client", cookie);
        s = o((await other.next("snapshot"))["server"]);
        Assert.True((string?)s["releaseChannel"] == "stable", $"snapshot again: {asJSON(s)}");

        // Back to Beta.
        await other.send(m(("type", "server.channel.set"), ("requestId", "z"), ("channel", "beta")));
        got = await again.next("release.channel");
        Assert.True((string?)got["channel"] == "beta", $"beta: {asJSON(got)}");
    }
}
