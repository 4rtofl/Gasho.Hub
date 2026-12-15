// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The update of this Gasho server from Gasho (Updater): whether it can be, the one under way, and this version's trial
// (go/internal/selfupdate/updater.go).

namespace Gasho.Hub.SelfUpdate;

using Gasho.Hub.Install;
using Gasho.Hub.Relay;
using Gasho.Hub.WebRelease;

public static partial class selfupdate
{
    /// <summary>How this gasho-hub was installed and runs, for updates from Gasho.</summary>
    public record struct Setup
    {
        /// <summary>How it was installed.</summary>
        public install.Install Install { get; set; }

        /// <summary>Where the versions are.</summary>
        public install.Layout Layout { get; set; }

        /// <summary>Run as the service (service.RunAsService).</summary>
        public bool Service { get; set; }

        /// <summary>The service's file ("" when there is none): an update to a Go version checks that it runs the script
        /// that starts one.</summary>
        public string ServiceFile { get; set; }
    }

    /// <summary>What the Updater works with.</summary>
    public record struct Options
    {
        /// <summary>How this gasho-hub was installed and runs.</summary>
        public Setup Setup { get; set; }

        /// <summary>The running version.</summary>
        public string Version { get; set; }

        /// <summary>The Node.js a TypeScript version runs on.</summary>
        public string Node { get; set; }

        /// <summary>Where the versions are downloaded from (install.ReleasesBase).</summary>
        public string Releases { get; set; }

        /// <summary>hub.db.</summary>
        public string DBFile { get; set; }

        /// <summary>Copies the database (NoDB when null).</summary>
        public CopyDB? CopyDB { get; set; }

        /// <summary>The commands under way that an update waits for.</summary>
        public Func<int>? InFlight { get; set; }

        /// <summary>Refuses new commands with why, or takes them again ("").</summary>
        public Action<string>? Hold { get; set; }

        /// <summary>Info changed (sent to the browsers).</summary>
        public Action? Changed { get; set; }

        /// <summary>Ends the process (with the code), for the service to start the new version.</summary>
        public Action<int>? Exit { get; set; }

        /// <summary>How long an update waits for the commands under way.</summary>
        public TimeSpan Drain { get; set; }

        /// <summary>How often the commands under way are looked at meanwhile.</summary>
        public TimeSpan Poll { get; set; }

        /// <summary>The time in milliseconds (NowMs when null).</summary>
        public Func<long>? Now { get; set; }

        /// <summary>Writes a line of the log (hublog.Log by default).</summary>
        public Action<string>? Log { get; set; }

        /// <summary>Where gasho-web's releases are (webrelease.ReleasesBase), for an update to a version that moves to
        /// gasho-web (Web.cs).</summary>
        public string WebReleases { get; set; }

        /// <summary>What decides where the Gasho server and gasho-web listen (PortSettingFromEnv by default).</summary>
        public Func<PortSetting>? PortSetting { get; set; }

        /// <summary>The connected gasho-daemons that would not follow the Gasho server to its new port (null: none is
        /// asked about).</summary>
        public Func<CancellationToken, Task<List<relay.NotFollowing>>>? NotFollowing { get; set; }

        /// <summary>Gets gasho-web ready in web-release/ (l, base; webrelease.Prepare by default).</summary>
        public Func<install.Layout, string, CancellationToken, Task<webrelease.Prepared>>? PrepareWeb { get; set; }

        /// <summary>This Gasho server's port, which gasho-web must say it is on.</summary>
        public int HubPort { get; set; }

        /// <summary>Starts and stops gasho-web (on this machine by default).</summary>
        public WebControl? Web { get; set; }
    }

    /// <summary>The update of this Gasho server from Gasho: whether it can be, the one under way, and this version's
    /// trial.</summary>
    public sealed partial class Updater
    {
        /// <summary>Where the versions are.</summary>
        public install.Layout Layout() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Reads the versions installed beside this one, the one it replaced, its trial and what went back by
        /// itself.</summary>
        public void Load() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Whether this version is on trial (just started by an update).</summary>
        public bool OnTrial() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>HubUpdateInfo of @gasho/protocol.</summary>
        public Dictionary<string, object?> Info() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Begins an update to version (or back to it); the result (a CommandResult) says whether it has begun.
        /// </summary>
        public Dictionary<string, object?> Start(string version) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Ends this version's trial once it has been up for a while and its checks passed: the record for going
        /// back, and the versions and copies of the database no longer needed.</summary>
        public void Confirm() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Writes, on trial, why this version is ending: its next start goes back to the version before, with
        /// it.</summary>
        public void RecordFailure(string message) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>On trial, a stop is not a failure: the next start tries this version again.</summary>
        public void StoppedOnTrial() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Removes the folders of the versions no longer needed (all but the running one, the one to go back to
        /// and the one `current` links to) and what an update left half done, and returns the versions removed. The
        /// copies of the database are not touched here: a start after going back must keep the copy from before the
        /// version that migrated it (pruneDBCopies, at a confirm only).</summary>
        public List<string> Prune() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");
    }

    /// <summary>Makes the Updater.</summary>
    public static Updater New(Options o) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Why a gasho-hub built from a clone (or run from anywhere but the layout) cannot be updated from Gasho.
    /// </summary>
    public const string RepoReason = relay.RepoUpdateReason;

    /// <summary>What a gasho-hub built from a clone tells browsers of its update.</summary>
    public static Dictionary<string, object?> RepoInfo() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");
}
