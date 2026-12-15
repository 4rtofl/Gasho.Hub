// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/media_test.go: the parts of files for /media/, read from their working servers through the relay.

namespace Gasho.Hub.Tests.Relay;

using Gasho.Hub.Relay;

public sealed class MediaTests
{
    static Dictionary<string, object?> m(params (string Key, object? Value)[] pairs) => peer.m(pairs);

    static string asJSON(object? v) => peer.asJSON(v);

    static string show(relay.MediaAnswer a) =>
        $"{{Status:{a.Status} Error:{a.Error} Mime:{a.Mime} Size:{a.Size} Mtime:{a.Mtime} Offset:{a.Offset} Bytes:{Convert.ToHexString(a.Bytes)}}}";

    // A read of a part of a file is relayed to its working server and answered with what it gave; a read under way
    // fails when the working server's connection is gone, and one of a working server that is not connected at once
    // (fail_media and Event::Media of the Rust gasho-hub).
    [Fact]
    public async Task TestMediaPartsAreReadFromTheWorkingServerAndFailWhenItIsGone()
    {
        await using var h = await hubT.start();
        var (machine, daemon, _, _) = await h.registered("0.41.0");

        var got = h.Hub.Media(machine, "s1", "/tmp/a.png", 2, 3);
        var ask = await daemon.next("media.get");
        Assert.True((string?)ask["sessionId"] == "s1" && (string?)ask["path"] == "/tmp/a.png" && Equals(ask["offset"], 2.0) && Equals(ask["length"], 3.0),
            $"asked: {asJSON(ask)}");
        // An answer to another request is not taken for it.
        await daemon.send(m(("type", "media"), ("requestId", "other"), ("error", "x")));
        await daemon.send(m(("type", "media"), ("requestId", ask["requestId"]),
            ("media", m(("mime", "image/PNG"), ("size", 10), ("mtime", 7), ("offset", 2), ("data", "AQID")))));
        var part = await got.WaitAsync(TimeSpan.FromSeconds(5), TestContext.Current.CancellationToken);
        Assert.True(!part.Failed() && part.Mime == "image/png" && part.Size == 10 && part.Mtime == 7 && part.Bytes.AsSpan().SequenceEqual((byte[])[1, 2, 3]),
            $"part: {show(part)}");

        got = h.Hub.Media(machine, "s1", "/tmp/a.png", 0, 0);
        await daemon.next("media.get");
        daemon.c.Abort();
        var gone = await got.WaitAsync(TimeSpan.FromSeconds(5), TestContext.Current.CancellationToken);
        Assert.True(gone.Status == 503 && gone.Error == "working server との接続が切れました。", $"gone: {show(gone)}");
        var offline = await h.Hub.Media(machine, "s1", "/tmp/a.png", 0, 0).WaitAsync(TimeSpan.FromSeconds(5), TestContext.Current.CancellationToken);
        Assert.True(offline.Status == 503 && offline.Error == "この working server はオフラインです。", $"offline: {show(offline)}");
    }

    // Any well-formed type is taken (application/octet-stream for a file that is neither an image nor a video:
    // 4rtofl/Gasho.Epic#73); one that is not is a wrong answer.
    [Fact]
    public async Task TestMediaPartsOfAnyTypeAreTaken()
    {
        await using var h = await hubT.start();
        var (machine, daemon, _, _) = await h.registered("0.41.0");
        var failures = new List<string>();
        foreach (var (mime, want) in new (string, int)[]
        {
            ("application/octet-stream", 0),
            ("Application/ZIP", 0),
            ("text/html", 0),
            ("application/pdf; x=1", 502),
            ("application", 502),
            ("/octet-stream", 502),
            ("", 502),
        })
        {
            var got = h.Hub.Media(machine, "s1", "/tmp/a.zip", 0, 3);
            var ask = await daemon.next("media.get");
            await daemon.send(m(("type", "media"), ("requestId", ask["requestId"]),
                ("media", m(("mime", mime), ("size", 3), ("mtime", 7), ("offset", 0), ("data", "AQID")))));
            var part = await got.WaitAsync(TimeSpan.FromSeconds(5), TestContext.Current.CancellationToken);
            if (part.Status != want || want == 0 && (part.Mime != mime.ToLowerInvariant() || !part.Bytes.AsSpan().SequenceEqual((byte[])[1, 2, 3])))
            {
                failures.Add($"{asJSON(mime)}: {show(part)}");
            }
        }
        Assert.True(failures.Count == 0, string.Join("\n", failures));
    }
}
