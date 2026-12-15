// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package selfupdate updates the Gasho server from Gasho (hub.update): src/self_update.rs of the Rust gasho-hub, as
// gasho-daemon updates itself and as the TypeScript gasho-hub did (self-update.ts and launcher.ts of 4rtofl/Gasho
// 3cbef57). Each version is installed in a folder of its own (install.Layout) and the service runs the one `current`
// links to. An update installs the new version beside the running one (from the releases, package release, or as it
// is when it is there already: that is how Gasho goes back to the version before, the TypeScript one too); runs it once
// to see that it starts and says its version; checks that it opens (migrating) a copy of the database (`check-db`);
// holds new commands and waits for those under way (their answers would be lost); copies the database aside
// (hub.db.before-<version>); writes the trial and switches `current`; and ends with UpdateExitCode, for the service
// manager (systemd: Restart=on-failure, launchd: KeepAlive) to start the new version. Until the switch nothing
// changes, so a failed update leaves the running version as it was.
//
// The new version is on trial until it has been up for a while and its checks passed (Confirm). One that ends before
// that is taken back at its next start, which it makes itself (StartOnTrial): `current` goes back to the version
// before, and it ends for the service to start that one. A Go (or Rust) version does this itself, before anything
// else; a TypeScript version has its launcher do it. Why a version on trial ended goes to last-error.json
// (RecordFailure), for the version before to show.
//
// The files (update.json, trial.json, rollback.json, last-error.json), the folders and the link are those of the
// TypeScript and the Rust gasho-hub: each goes back to the others, and each takes the others' trial.
//
// This file is go/internal/selfupdate/selfupdate.go; Updater.cs and Web.cs are updater.go and web.go.

namespace Gasho.Hub.SelfUpdate;

using Gasho.Hub.Install;
using Gasho.Hub.Release;
using Gasho.Hub.Relay;

public static partial class selfupdate
{
    /// <summary>How the Gasho server ends to be started again as another version (EX_TEMPFAIL: the service manager
    /// restarts it).</summary>
    public const int UpdateExitCode = 75;

    /// <summary>How long a version started by an update is on trial (GASHO_HUB_PROBATION_MS).</summary>
    public const long TrialMs = 60_000;

    /// <summary>The longest trial.</summary>
    public const long TrialMaxMs = 3_600_000;

    /// <summary>How long an update waits for the commands under way, before it gives up and changes nothing.</summary>
    public static readonly TimeSpan Drain = TimeSpan.FromSeconds(120);

    /// <summary>How often the commands under way are looked at while an update waits for them.</summary>
    public static readonly TimeSpan DrainPoll = TimeSpan.FromMilliseconds(500);

    /// <summary>Why a version on trial ended, when it did not record it (it was killed, or ended without saying why).
    /// </summary>
    public const string EndedUnconfirmed = "起動したあと、確かめが済む前に止まりました。";

    /// <summary>Why new commands are refused while an update waits for those under way.</summary>
    public const string Holding = relay.Updating;

    /// <summary>The time in milliseconds.</summary>
    public static long NowMs() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>How long a version started by an update is on trial: GASHO_HUB_PROBATION_MS when it is a number of
    /// milliseconds up to TrialMaxMs, else TrialMs.</summary>
    public static long TrialMsOf(string value, bool set) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>TrialMsOf GASHO_HUB_PROBATION_MS.</summary>
    public static long TrialMsFromEnv() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The last update that went through (update.json), or the last one that went back by itself
    /// (rollback.json).</summary>
    public record struct Record
    {
        /// <summary>The version it came from.</summary>
        public string From { get; set; }

        /// <summary>The version it went to.</summary>
        public string To { get; set; }

        /// <summary>When (Unix ms).</summary>
        public long At { get; set; }

        /// <summary>Why it went back, when it was recorded.</summary>
        public string? Error { get; set; }
    }

    /// <summary>An update on trial (trial.json): the version it came from and went to, and how many times the new one
    /// was started.</summary>
    public record struct Trial
    {
        /// <summary>The version it came from.</summary>
        public string From { get; set; }

        /// <summary>The version it went to.</summary>
        public string To { get; set; }

        /// <summary>When it was switched (Unix ms).</summary>
        public long At { get; set; }

        /// <summary>How many times the new version was started.</summary>
        public long Starts { get; set; }
    }

    /// <summary>Reads update.json or rollback.json; null when it is not there or not one.</summary>
    public static Record? ReadRecord(string file) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Reads trial.json; null when it is not there or not one.</summary>
    public static Trial? ReadTrial(string file) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Writes a file aside and renames it over the file, so that it is never read half written
    /// (JSON.stringify(v, null, 2)).</summary>
    public static void WriteJSON(string file, object? value) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Whether versions/&lt;version&gt; holds a version that can be started: gasho-hub that may be run, or the
    /// TypeScript one's cli.js. A folder that another process is still putting in place (or removing) is not one.
    /// </summary>
    public static bool Startable(install.Layout l, string version) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Points `current` at version, at once: the link is made aside and renamed over the old one. Refused
    /// unless the version is there whole (Startable), so that `current` never links to a folder half put in place or
    /// removed.</summary>
    public static void SwitchTo(install.Layout l, string version) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The version `current` links to; "" when it links to none.</summary>
    public static string CurrentVersion(install.Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Orders x.y.z versions by their numbers.</summary>
    public static int CompareVersions(string a, string b) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The versions installed in `versions` (Go, Rust or TypeScript), oldest first.</summary>
    public static List<string> InstalledVersions(install.Layout l, string node) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Starts the trial of to: written before `current` is switched, so that the new version's starts are
    /// counted.</summary>
    public static void BeginTrial(install.Layout l, string from, string to, long now) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>What gasho-hub `start`, as the service, does first.</summary>
    public enum PlanKind
    {
        /// <summary>No trial, or a trial of `current` that is not this version (started by hand): start.</summary>
        PlanStart,

        /// <summary>A trial of another version than `current` (a switch that did not finish, one done by hand): forget
        /// it, start.</summary>
        PlanDropTrial,

        /// <summary>The first start of this version on trial: count it, then start.</summary>
        PlanTry,

        /// <summary>This version on trial started before and ended without being confirmed: go back to the version
        /// before.</summary>
        PlanRollback,
    }

    // Go's names: selfupdate.PlanStart, selfupdate.PlanDropTrial, selfupdate.PlanTry, selfupdate.PlanRollback.
    public const PlanKind PlanStart = PlanKind.PlanStart;
    public const PlanKind PlanDropTrial = PlanKind.PlanDropTrial;
    public const PlanKind PlanTry = PlanKind.PlanTry;
    public const PlanKind PlanRollback = PlanKind.PlanRollback;

    /// <summary>What gasho-hub `start`, as the service, does first, by the trial on record (hasTrial) and the version
    /// `current` links to.</summary>
    public static PlanKind PlanStartOf(Trial trial, bool hasTrial, string current, string version) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>What gasho-hub `start`, as the service, does before anything else (the TypeScript launcher's launch):
    /// counts its start when it is on trial, or takes it back when it started before and was not confirmed: `current`
    /// goes back to the version before, with why (rollback.json). It returns the version it went back to ("" when it did
    /// not); the process then ends with UpdateExitCode, for the service to start that one. Nothing here may fail the
    /// start: what cannot be read is no trial, and what cannot be written is logged.</summary>
    public static string StartOnTrial(install.Layout l, string version, Action<string> log, long now) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>A stop of version on trial (SIGTERM, a restart of the machine, the port still held by the version
    /// before) is not a failure: its next start tries it again. By the trial on record, so that it holds from the moment
    /// StartOnTrial counted the start.</summary>
    public static void StoppedOnTrial(install.Layout l, string version) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Writes, on trial, why version is ending: its next start goes back to the version before, with it.
    /// </summary>
    public static void RecordFailure(install.Layout l, string version, string message, long now) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>A hidden folder of `versions` to put version together in, before it is renamed into place (Prune
    /// removes one an install left).</summary>
    public static string StagingDir(install.Layout l, string version) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Whether dir holds a whole release: gasho-hub that may be run. Since 1.2.0 a release has no screen:
    /// gasho-web serves it (4rtofl/Gasho.Epic#4).</summary>
    public static bool WholeRelease(string dir) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Whether the version in dir serves the screen itself, on 7740 (the versions before 1.2.0, the TypeScript
    /// ones too): going back to it, gasho-web is stopped to free its port.</summary>
    public static bool ServesScreen(string dir) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Renames a release put together in staged (a hidden folder of `versions`) into versions/&lt;version&gt;,
    /// replacing a folder there that is not a whole install.</summary>
    public static string FinishVersion(install.Layout l, string version, string staged) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Installs version in its folder of `versions` from the releases at releases, unless it is there (then it
    /// is used as it is, the TypeScript one too). It returns its folder and whether it was installed now. The tarball is
    /// downloaded and unpacked beside the versions in hidden places (removed whatever happens), checked, and renamed into
    /// place, so that a folder of `versions` is always a whole install.</summary>
    public static Task<(string Dir, bool Installed)> InstallVersion(install.Layout l, string version, string node, string releases, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>InstallVersion with the release's manifest, when it was fetched already (null: fetched here).</summary>
    public static Task<(string Dir, bool Installed)> InstallVersionOf(install.Layout l, string version, string node, string releases, release.Manifest? manifest, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Copies the database to a file (a consistent copy while the Gasho server keeps it open).</summary>
    public delegate void CopyDB(string to, CancellationToken ct);

    /// <summary>The copy of a database that is not there: nothing.</summary>
    public static void NoDB(string to, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Checks an installed version before anything changes: it runs and says it is version (and a TypeScript
    /// version's launcher loads); and it opens (migrating) a copy of the database, when there is one. The error says why
    /// it does not pass, in words for the screen.</summary>
    public static Task CheckVersion(string dir, string version, string node, string dbFile, string scratch, CopyDB copyDB, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>CheckVersion of a version that must serve its screen (screen: one before 1.2.0, which an update goes
    /// back to), or of one that leaves it to gasho-web, whose screen is not looked for.</summary>
    public static Task CheckVersionOf(string dir, string version, string node, string dbFile, string scratch, CopyDB copyDB, bool screen, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Removes a database file with its write-ahead log.</summary>
    public static void RemoveDB(string file) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The copy of the database kept before an update to version (to go back by hand if ever needed).
    /// </summary>
    public static string DBCopyBefore(string dbFile, string version) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Puts the TypeScript launcher beside `current`, for a TypeScript version, from that version when it is
    /// not there (the service's script runs it; the TypeScript gasho-hub puts its own there once confirmed).</summary>
    public static void EnsureLauncher(install.Layout l, string dir) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");
}
