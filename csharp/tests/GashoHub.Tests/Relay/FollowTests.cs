// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/follow_test.go.

namespace Gasho.Hub.Tests.Relay;

using System.Net.WebSockets;
using Gasho.Hub.Relay;

public sealed class FollowTests
{
    /// <summary>Waits until the relay has taken in what was sent, and says who does not follow.</summary>
    static async Task notFollowing(hubT h, params relay.NotFollowing[] want)
    {
        List<relay.NotFollowing> got = [];
        for (var until = DateTime.UtcNow.AddSeconds(5); DateTime.UtcNow < until; await Task.Delay(20, TestContext.Current.CancellationToken))
        {
            got = await h.Hub.DaemonsNotFollowing(TestContext.Current.CancellationToken);
            if (got.SequenceEqual(want))
            {
                return;
            }
        }
        Assert.Fail($"not following: {string.Join(", ", got)}, want {string.Join(", ", want)}");
    }

    [Fact]
    public async Task TestTheGashoDaemonsThatDoNotFollowTheGashoServerAreKnownByName()
    {
        await using var h = await hubT.start();
        await notFollowing(h);
        var (_, daemon, browser, _) = await h.registered("0.41.0");
        // Connected, nothing said yet: an older gasho-daemon.
        await notFollowing(h, new relay.NotFollowing { Name = "ubuntu" });
        await daemon.send(peer.m(("type", "capabilities"), ("canLaunch", true), ("canFollowHub", false)));
        var machine = (Dictionary<string, object?>)(await browser.next("machine"))["machine"]!;
        Assert.False(machine.ContainsKey("canFollowHub"), "browsers are told canFollowHub");
        await notFollowing(h, new relay.NotFollowing { Name = "ubuntu", Said = true });
        await daemon.send(peer.m(("type", "capabilities"), ("canLaunch", true), ("canFollowHub", true)));
        await notFollowing(h);
        // Capabilities without it again: it is not taken as following.
        await daemon.send(peer.m(("type", "capabilities"), ("canLaunch", true)));
        await notFollowing(h, new relay.NotFollowing { Name = "ubuntu" });
        await daemon.send(peer.m(("type", "capabilities"), ("canLaunch", true), ("canFollowHub", true)));
        await notFollowing(h);
        // Gone: not connected, nothing to wait for.
        daemon.c.Abort();
        await browser.next("machine");
        await notFollowing(h);
    }
}
