// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package latest is the latest published versions of gasho-daemon and of the Gasho server: latest.ts of the
// TypeScript gasho-hub (4rtofl/Gasho 3cbef57), which asked npm, and src/latest.rs of the Rust one, which reads them
// from gasho.4rtofl.org (Gasho.Hub#4): <base>/latest.json is the latest release's manifest.json,
// {"version": "1.2.3", "platforms": {...}}, and is 404 while there are pre-releases only. Browsers show them beside
// what each working server and the Gasho server run, and offer the updates.
//
// The relay puts Check.Latest in snapshot.latest (absent with GASHO_LATEST_CHECK=off: Enabled) and passes each new
// state on to browsers (Subscribe). A browser's latest.check is Check.CheckNow(ctx, true) (Go's Check.Check: C# does
// not let a method have its class's name), which the relay is to call.
//
// They follow the release channel (package channel, Gasho.Epic#261): on Beta, <base>/latest.json; on Stable,
// <base>/stable/latest.json, the versions of Gasho.Epic's stable.json. A version older than the one running is never
// an update: on Stable, the state says Stable's versions as they are (the screen shows them), and HubAhead when the
// Gasho server runs a newer one than Stable's; the screen offers an update only to a newer version than the one
// running (docs/release-channel.md).

namespace Gasho.Hub.Latest;

using System.Threading.Channels;
using Gasho.Hub.Channel;
using Gasho.Hub.Db;
using Gasho.Hub.Json;

public static partial class latest
{
    /// <summary>Where gasho-daemon's releases are (the same name and default as gasho-daemon's install.rs).</summary>
    public const string DaemonReleasesEnv = "GASHO_DAEMON_RELEASES";

    /// <summary>gasho-daemon's releases when GASHO_DAEMON_RELEASES is not set.</summary>
    public const string DefaultDaemonReleases = "https://gasho.4rtofl.org/daemon";

    /// <summary>Where the Gasho server's releases are.</summary>
    public const string HubReleasesEnv = "GASHO_HUB_RELEASES";

    /// <summary>The Gasho server's releases when GASHO_HUB_RELEASES is not set.</summary>
    public const string DefaultHubReleases = "https://gasho.4rtofl.org/hub";

    /// <summary>Set to "off", it turns the look-ups off.</summary>
    public const string CheckEnv = "GASHO_LATEST_CHECK";

    /// <summary>How often the versions are looked up (timers.rs's latest timer).</summary>
    public static readonly TimeSpan Interval = TimeSpan.FromMinutes(30);

    /// <summary>Whether the versions are looked up: not with GASHO_LATEST_CHECK=off.</summary>
    public static bool Enabled() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>x.y.z, each part 1 to 9 digits (latest.ts's VERSION_RE).</summary>
    public static bool IsVersion(string v) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>-1, 0 or 1 as a is older than, the same as, or newer than b (x.y.z, each part a number; a part that is
    /// not counts as 0).</summary>
    public static int Compare(string a, string b) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Where a channel's latest.json is under base: base itself for Beta, &lt;base&gt;/stable for Stable.
    /// </summary>
    public static string ChannelBase(string @base, channel.Channel ch) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The version a latest.json says. It fails when it is not JSON or says no version.</summary>
    public static string ParseLatest(byte[] text) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Reads &lt;base&gt;/latest.json with the application's HTTP client.</summary>
    public static Task<string> FetchLatest(string @base, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Which program's version.</summary>
    public enum Which
    {
        /// <summary>gasho-daemon's.</summary>
        Daemon,

        /// <summary>The Gasho server's.</summary>
        Hub,
    }

    // Go's names: latest.Daemon, latest.Hub.
    public const Which Daemon = Which.Daemon;
    public const Which Hub = Which.Hub;

    /// <summary>Looks a version of a channel up: the version, "" while none is published (404), or why it could not be
    /// read.</summary>
    public delegate Task<string> Lookup(Which which, channel.Channel ch, CancellationToken ct);

    /// <summary>The look-ups of gasho.4rtofl.org (or what GASHO_DAEMON_RELEASES and GASHO_HUB_RELEASES say), read as it
    /// is made.</summary>
    public static Lookup ReleasesLookup() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The latest versions as browsers get them (LatestVersions in @gasho/protocol).</summary>
    public record struct State
    {
        /// <summary>The channel the versions are of ("beta" or "stable"); absent (null) until the first look-up.
        /// </summary>
        public channel.Channel? Channel { get; set; }

        /// <summary>Whether a look-up is under way (json: checking, left out when false).</summary>
        public bool Checking { get; set; }

        /// <summary>When they were last looked up (Unix ms; json: checkedAt, left out when 0).</summary>
        public long CheckedAt { get; set; }

        /// <summary>gasho-daemon's latest version (json: daemon, left out when "").</summary>
        public string Daemon { get; set; }

        /// <summary>Why gasho-daemon's could not be read (json: error, left out when "").</summary>
        public string Error { get; set; }

        /// <summary>The Gasho server's latest version (json: hub, left out when "").</summary>
        public string Hub { get; set; }

        /// <summary>On Stable, the Gasho server runs a newer version than Stable's (Hub); it stays as it is until Stable
        /// catches up.</summary>
        public bool HubAhead { get; set; }

        /// <summary>Why the Gasho server's could not be read (json: hubError, left out when "").</summary>
        public string HubError { get; set; }
    }

    /// <summary>The latest versions, kept and looked up again.</summary>
    public sealed class Check
    {
        /// <summary>Looks up the channel channelOf says (on the look-up's database ctx), as if the Gasho server ran
        /// running ("": version.Version).</summary>
        public Check WithChannel(Func<db.DB, channel.Channel> channelOf, string running) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>What is known now.</summary>
        public State State() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>What is known now, in JSON: snapshot.latest.</summary>
        public json.RawMessage Latest() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Gives a channel that gets each new state (Latest), and the function that stops it. A receiver that
        /// falls behind gets the newest state in place of the one it had not read.</summary>
        public (ChannelReader<json.RawMessage> States, Action Stop) Subscribe() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Looks the versions up now, in its own task; the timer looks them up again every Interval. ctx is
        /// the database the channel is read from.</summary>
        public void Start(db.DB ctx, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Go's Check.Check: looks the versions up, unless a look-up is under way (or, when a browser asked, one
        /// was just done: what is known is said again).</summary>
        public Task CheckNow(db.DB ctx, bool asked, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Looks the versions up again now, of the channel set: after the look-up under way, if one is.
        /// </summary>
        public Task ChannelChanged(db.DB ctx, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");
    }

    /// <summary>Keeps the versions lookup finds, of the channel hub.db keeps (channel.Get, on the look-up's ctx).
    /// </summary>
    public static Check New(Lookup lookup) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");
}
