// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The release channel (package channel, Gasho.Epic#261; docs/release-channel.md): the screen reads it in
// ServerInfo.releaseChannel and sets it with server.channel.set; each gasho-daemon is told it in release.channel as it
// connects and as it changes; gasho-web reads it from /api/health (go/internal/relay/channel.go).

namespace Gasho.Hub.Relay;

public static partial class relay
{
    public sealed partial class Hub
    {
        /// <summary>Tells everyone of the channel hub.db keeps now: the browsers (server), each gasho-daemon
        /// (release.channel), the Beta features, which are all off on Stable (beta), and the look-ups of the latest
        /// versions (Sources.ChannelChanged), which look them up again.</summary>
        public void ChannelChanged() => throw new NotImplementedException("4rtofl/Gasho.Hub#215");
    }
}
