// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// A gasho-daemon that can follow the Gasho server to another port says canFollowHub: true in its capabilities
// (4rtofl/Gasho.Daemon#50): when the URL it keeps (daemon.json's server) answers no more, or is gasho-web's, it asks
// /.well-known/gasho-hub and keeps the URL it is given. One connected by GASHO_HUB_URL says false (it cannot change
// that), and one older than that says nothing. An update to a version that moves the Gasho server off gasho-web's port
// waits until every gasho-daemon connected follows (package selfupdate). go/internal/relay/follow.go.

namespace Gasho.Hub.Relay;

public static partial class relay
{
    /// <summary>A connected gasho-daemon that would not find the Gasho server once it moves.</summary>
    public record struct NotFollowing
    {
        /// <summary>Its working server's name.</summary>
        public string Name { get; set; }

        /// <summary>It said canFollowHub false (a gasho-daemon new enough to follow, connected by GASHO_HUB_URL); else it
        /// said nothing (a gasho-daemon too old to follow).</summary>
        public bool Said { get; set; }
    }

    /// <summary>The relay did not take the question in time (it is stopping, or too busy).</summary>
    public class ErrNoAnswer() : GoError("Gasho サーバーの中継から答えがありませんでした。");

    public sealed partial class Hub
    {
        /// <summary>The connected gasho-daemons that do not say canFollowHub: true, by name. ErrNoAnswer when the relay
        /// does not answer in 10 seconds, or before ct ends.</summary>
        public Task<List<NotFollowing>> DaemonsNotFollowing(CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#208");
    }
}
