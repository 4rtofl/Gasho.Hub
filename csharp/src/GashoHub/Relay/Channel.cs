// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The release channel (package channel, Gasho.Epic#261; docs/release-channel.md): the screen reads it in
// ServerInfo.releaseChannel and sets it with server.channel.set; each gasho-daemon is told it in release.channel as it
// connects and as it changes; gasho-web reads it from /api/health (go/internal/relay/channel.go).

namespace Gasho.Hub.Relay;

using Gasho.Hub.Channel;

public static partial class relay
{
    /// <summary>What tells a gasho-daemon the channel.</summary>
    internal static Dictionary<string, object?> releaseChannelMessage(channel.Channel c) =>
        obj(("type", "release.channel"), ("channel", c.Value));

    public sealed partial class Hub
    {
        internal static readonly bool channelSetTaken = Client(static (h, m) =>
        {
            if (m.RequestID() is string rid)
            {
                h.setReleaseChannel(m.Conn, rid, m.Msg);
            }
        }, "server.channel.set");

        /// <summary>The channel hub.db keeps (releaseChannel, in Beta.cs, is it as a word, Beta when it cannot be read).
        /// </summary>
        internal channel.Channel storedChannel() => channel.Get(ctx);

        /// <summary>server.channel.set: keeps the channel and, when it changed, tells everyone (ChannelChanged).
        /// </summary>
        void setReleaseChannel(conn c, object? rid, Dictionary<string, object?> msg)
        {
            string word = str(get(msg, "channel")) ?? "";
            if (channel.Parse(word) is not { } ch)
            {
                serverResult(c, rid, failed("チャネルの指定が正しくありません（beta か stable）。"));
                return;
            }
            var before = storedChannel();
            channel.Set(ctx, ch);
            if (before != ch)
            {
                ChannelChanged();
            }
            serverResult(c, rid, succeeded());
        }

        /// <summary>Tells everyone of the channel hub.db keeps now: the browsers (server), each gasho-daemon
        /// (release.channel), the Beta features, which are all off on Stable (beta), and the look-ups of the latest
        /// versions (Sources.ChannelChanged), which look them up again.</summary>
        public void ChannelChanged()
        {
            var ch = storedChannel();
            broadcastServer();
            var msg = releaseChannelMessage(ch);
            foreach (var d in daemonList())
            {
                send(d, msg);
            }
            betaChanged();
            if (src.ChannelChanged is { } changed)
            {
                _ = Task.Run(changed);
            }
        }

        partial void helloChannel(conn c) => send(c, releaseChannelMessage(storedChannel()));

        partial void serverInfoChannel(Dictionary<string, object?> info) => info["releaseChannel"] = storedChannel().Value;
    }
}
