// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/latest/latest_test.go. The look-ups' database (Go's ctx) is none here: the channel is given.

namespace Gasho.Hub.Tests.Latest;

using System.Text;
using Gasho.Hub.Channel;
using Gasho.Hub.Db;
using Gasho.Hub.Go;
using Gasho.Hub.Json;
using Gasho.Hub.Latest;
using Gasho.Hub.Version;
using Microsoft.AspNetCore.Http;

[Collection(EnvCollection.Name)]
public sealed class LatestTests : IDisposable
{
    readonly T t = new();

    public void Dispose() => t.Dispose();

    static CancellationToken ct => TestContext.Current.CancellationToken;

    // The look-ups' database: the channel is given in these tests, so none.
    static readonly db.DB none = null!;

    [Fact]
    public void TestALatestJSONSaysItsVersion()
    {
        Assert.Equal("1.2.3", latest.ParseLatest(@"{""version"":""1.2.3"",""platforms"":{}}"u8.ToArray()));
        foreach (string bad in new[] { @"{""version"":""1.2""}", @"{""version"":""v1.2.3""}", "<html>" })
        {
            Assert.Throws<GoError>(() => latest.ParseLatest(Encoding.UTF8.GetBytes(bad)));
        }
        Assert.True(latest.IsVersion("0.41.0"));
        Assert.False(latest.IsVersion("1.2.3-beta"));
        Assert.False(latest.IsVersion("1234567890.0.0"));
    }

    static Dictionary<string, object?> unmarshal(json.RawMessage m) => (Dictionary<string, object?>)json.Unmarshal(m.Bytes)!;

    [Fact]
    public async Task TestKeptWhenALookUpFailsAndAskedAgainOnlyAfterAWhile()
    {
        var mu = new Lock();
        var answers = new Dictionary<latest.Which, Queue<(string Version, string? Err)>>
        {
            [latest.Daemon] = new([("1.0.0", null), ("", "HTTP 500"), ("1.0.1", null)]),
            [latest.Hub] = new([("", null), ("1.1.0", null), ("", "timeout")]),
        };
        int asked = 0;
        var c = latest.New((which, _, _) =>
        {
            lock (mu)
            {
                asked++;
                var q = answers[which];
                if (q.Count == 0)
                {
                    throw errors.New("no more");
                }
                var (v, err) = q.Dequeue();
                return err is null ? Task.FromResult(v) : throw errors.New(err);
            }
        }).WithChannel(_ => channel.Beta, "");
        var (seen, stop) = c.Subscribe();
        try
        {
            await c.CheckNow(none, false, ct);
            var now = c.State();
            Assert.Equal(channel.Beta, now.Channel);
            Assert.Equal("1.0.0", now.Daemon);
            Assert.Equal("", now.Error);
            Assert.Equal("", now.Hub);
            Assert.Equal("Gasho サーバーの版は、まだ公開されていません。", now.HubError);
            async Task<Dictionary<string, object?>> next() => unmarshal(await seen.ReadAsync(ct));
            Assert.Equal(true, (await next()).GetValueOrDefault("checking"));
            Assert.Null((await next()).GetValueOrDefault("checking"));

            // Just looked up: a browser's "check now" is answered with what is known.
            await c.CheckNow(none, true, ct);
            Assert.Equal(2, asked);
            Assert.Equal("1.0.0", (await next())["daemon"]);

            await c.CheckNow(none, false, ct);
            var failed = c.State();
            Assert.Equal("1.0.0", failed.Daemon);
            Assert.Equal("最新の版を調べられませんでした：HTTP 500", failed.Error);
            Assert.Equal("1.1.0", failed.Hub);
            Assert.Equal("", failed.HubError);
            Assert.False(failed.Checking);

            await c.CheckNow(none, false, ct);
            var after = c.State();
            Assert.Equal("1.0.1", after.Daemon);
            Assert.Equal("", after.Error);
            Assert.Equal("1.1.0", after.Hub);
            Assert.Equal("Gasho サーバーの最新の版を調べられませんでした：timeout", after.HubError);
            string got = Encoding.UTF8.GetString(c.Latest().Bytes);
            Assert.Contains(@"""checkedAt"":", got, StringComparison.Ordinal);
            Assert.DoesNotContain("checking", got, StringComparison.Ordinal);
        }
        finally
        {
            stop();
        }
    }

    [Fact]
    public async Task TestReleasesAreLookedUpWithTheApplicationsHTTPClient()
    {
        await using var srv = await TestServer.Start(async c =>
        {
            if (!c.Request.Headers.UserAgent.ToString().StartsWith("gasho-hub/", StringComparison.Ordinal))
            {
                c.Response.StatusCode = 400;
                return;
            }
            switch (c.Request.Path.Value)
            {
                case "/daemon/latest.json":
                    await c.Response.WriteAsync(@"{""version"":""2.0.0"",""platforms"":{}}");
                    break;
                case "/hub/latest.json":
                    c.Response.StatusCode = 404;
                    break;
                case "/daemon/stable/latest.json":
                    await c.Response.WriteAsync(@"{""version"":""1.9.0"",""platforms"":{}}");
                    break;
                case "/hub/stable/latest.json":
                    await c.Response.WriteAsync(@"{""version"":""1.8.0"",""platforms"":{}}");
                    break;
                default:
                    c.Response.StatusCode = 500;
                    break;
            }
        });
        t.Setenv(latest.DaemonReleasesEnv, srv.URL + "/daemon/");
        t.Setenv(latest.HubReleasesEnv, srv.URL + "/hub");
        var lookup = latest.ReleasesLookup();
        Assert.Equal("2.0.0", await lookup(latest.Daemon, channel.Beta, ct));
        Assert.Equal("", await lookup(latest.Hub, channel.Beta, ct));
        Assert.Equal("1.9.0", await lookup(latest.Daemon, channel.Stable, ct));
        Assert.Equal("1.8.0", await lookup(latest.Hub, channel.Stable, ct));
        var err = await Assert.ThrowsAsync<GoError>(() => latest.FetchLatest(srv.URL + "/other", ct));
        Assert.Equal(srv.URL + "/other/latest.json を読めませんでした：HTTP 500", err.Message);
    }

    [Fact]
    public void TestOffTurnsTheLookUpsOff()
    {
        t.Setenv(latest.CheckEnv, "off");
        Assert.False(latest.Enabled());
        t.Setenv(latest.CheckEnv, "");
        Assert.True(latest.Enabled());
    }

    [Fact]
    public void TestVersionsCompareByEachPart()
    {
        foreach (var (a, b, want) in new[]
        {
            ("1.2.3", "1.2.3", 0), ("1.2.10", "1.2.9", 1), ("1.10.0", "1.9.9", 1), ("2.0.0", "10.0.0", -1), ("1.2", "1.2.0", 0),
        })
        {
            Assert.True(latest.Compare(a, b) == want, $"Compare({a}, {b}) = {latest.Compare(a, b)}");
        }
        Assert.Equal("https://x/hub/stable", latest.ChannelBase("https://x/hub/", channel.Stable));
        Assert.Equal("https://x/hub", latest.ChannelBase("https://x/hub", channel.Beta));
    }

    // fixed answers each channel's versions as given.
    static latest.Lookup @fixed(Dictionary<channel.Channel, string[]> versions, List<channel.Channel>? asked)
    {
        var mu = new Lock();
        return (which, ch, _) =>
        {
            lock (mu)
            {
                if (which == latest.Hub)
                {
                    asked?.Add(ch);
                }
                return Task.FromResult(versions.TryGetValue(ch, out var v) ? v[(int)which] : "");
            }
        };
    }

    [Fact]
    public async Task TestTheVersionsAreThoseOfTheChannelSet()
    {
        var ch = channel.Beta;
        var asked = new List<channel.Channel>();
        var c = latest.New(@fixed(new()
        {
            [channel.Beta] = ["1.50.0", "1.45.0"],
            [channel.Stable] = ["1.41.0", "1.42.0"],
        }, asked)).WithChannel(_ => ch, "1.44.0");

        // Nothing set: Beta, as before.
        await c.CheckNow(none, false, ct);
        var s = c.State();
        Assert.True(s.Channel == channel.Beta && s.Daemon == "1.50.0" && s.Hub == "1.45.0" && !s.HubAhead, $"beta {s}");

        // Stable: only stable.json's versions. 1.42.0 is older than 1.44.0, which runs: said as it is, with HubAhead, and
        // not newer than the one running, so no update.
        ch = channel.Stable;
        await c.ChannelChanged(none, ct);
        s = c.State();
        Assert.True(s.Channel == channel.Stable && s.Daemon == "1.41.0" && s.Hub == "1.42.0" && s.HubAhead && s.Error == "" && s.HubError == "", $"stable {s}");
        Assert.False(latest.Compare(s.Hub, "1.44.0") > 0, "an older version is an update");
        var m = unmarshal(c.Latest());
        Assert.Equal("stable", m["channel"]);
        Assert.Equal(true, m["hubAhead"]);
        Assert.Equal("1.42.0", m["hub"]);
        Assert.Equal([channel.Beta, channel.Stable], asked);
    }

    [Fact]
    public async Task TestOnStableANewerVersionIsAnUpdateAndTheRunningOneIsNotAhead()
    {
        foreach (string running in new[] { "1.40.0", "1.42.0" })
        {
            var c = latest.New(@fixed(new() { [channel.Stable] = ["1.41.0", "1.42.0"] }, null))
                .WithChannel(_ => channel.Stable, running);
            await c.CheckNow(none, false, ct);
            var s = c.State();
            Assert.True(s.Hub == "1.42.0" && !s.HubAhead, $"{running}: {s}");
        }
        Assert.Equal(version.Version, latest.New(null!).running);
    }

    [Fact]
    public async Task TestWhatWasKnownOfAnotherChannelIsNotKept()
    {
        var ch = channel.Beta;
        var c = latest.New(@fixed(new() { [channel.Beta] = ["1.50.0", "1.45.0"] }, null))
            .WithChannel(_ => ch, "1.44.0");
        await c.CheckNow(none, false, ct);
        // Stable while stable.json is not there yet (404).
        ch = channel.Stable;
        await c.ChannelChanged(none, ct);
        var s = c.State();
        Assert.Equal("", s.Daemon);
        Assert.Equal("", s.Hub);
        Assert.False(s.HubAhead);
        Assert.Equal("Stable の gasho-daemon の版は、まだ公開されていません。", s.Error);
        Assert.Equal("Stable の Gasho サーバーの版は、まだ公開されていません。", s.HubError);
    }

    [Fact]
    public async Task TestAChannelSetDuringALookUpIsLookedUpAfterIt()
    {
        var ch = channel.Beta;
        var mu = new Lock();
        var started = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        var release = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        bool first = true;
        var asked = new List<channel.Channel>();
        var c = latest.New(async (which, got, _) =>
        {
            bool wait;
            lock (mu)
            {
                if (which == latest.Hub)
                {
                    asked.Add(got);
                }
                wait = first && which == latest.Hub;
                if (wait)
                {
                    first = false;
                }
            }
            if (wait)
            {
                started.SetResult();
                await release.Task;
            }
            return "1.0.0";
        }).WithChannel(_ =>
        {
            lock (mu)
            {
                return ch;
            }
        }, "1.0.0");
        var done = Task.Run(() => c.CheckNow(none, false, ct), ct);
        await started.Task;
        lock (mu)
        {
            ch = channel.Stable;
        }
        await c.ChannelChanged(none, ct);
        release.SetResult();
        await done;
        var s = c.State();
        Assert.True(s.Channel == channel.Stable && !s.Checking, $"{s}");
        Assert.Equal(2, asked.Count);
        Assert.Equal(channel.Stable, asked[1]);
    }
}
