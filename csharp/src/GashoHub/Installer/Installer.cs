// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package installer is `gasho-hub install`: what install.sh runs once it has downloaded a release, checked it and
// unpacked it (src/installer.rs of the Rust gasho-hub, as gasho-daemon's). It puts the release in its folder of the
// layout (versions/<version>/, flat, as the tarball has it), links ~/.local/bin/gasho-hub to `current`'s, writes the
// service's file (systemd, launchd) and, by what it finds installed:
//
//   - another version (the TypeScript gasho-hub 0.x, or a 1.x): takes over from it as an update does. It checks the
//     release on a copy of the database, keeps the database as it was (hub.db.before-<version>), writes trial.json
//     (from that version, to this one), switches `current`, has the service manager start this version, and waits
//     until its trial ends: confirmed (0), gone back to the version before by itself (1), or still not settled (2)
//   - this version: sets the service's file and the links right
//   - nothing: switches `current` to it and starts the service
//
// With GASHO_HUB_CHANNEL (beta or stable; https://gasho.4rtofl.org/hub/stable/install.sh sets stable), it leaves the
// release channel for the Gasho server to take in as it starts (channel.SetPending): this version then starts on it,
// and when it runs already, it is started again to take it in. Without it, the channel is kept as it is.
//
// Also here: `service install`, `service use` and `service print`.

namespace Gasho.Hub.Installer;

using Gasho.Hub.Channel;
using Gasho.Hub.Install;
using Gasho.Hub.SelfUpdate;

public static partial class installer
{
    /// <summary>How `gasho-hub install` ends when the version it took over from came back.</summary>
    public const int ExitRolledBack = 1;

    /// <summary>How it ends when the trial had not ended.</summary>
    public const int ExitUnsettled = 2;

    /// <summary>Marks the line `gasho-hub install` adds, so that it is added once.</summary>
    public const string RCMark = "# added by gasho-hub install";

    /// <summary>Puts the release unpacked in from in versions/&lt;version&gt;: copied into a hidden folder first and
    /// then renamed, so that a folder of `versions` is always a whole release. One there already is kept.</summary>
    public static string PlaceRelease(install.Layout l, string v, string from) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>~/.local/bin.</summary>
    public static string BinDir(string home) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Links ~/.local/bin/gasho-hub to `current`'s gasho-hub (made aside and renamed over the link before). A
    /// file there that is no link is left as it is: Taken is true then. It returns the link.</summary>
    public static (string Link, bool Taken) LinkBin(install.Layout l, string home) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Whether dir is one of the folders of a PATH.</summary>
    public static bool OnPath(string dir, string path) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The shell's file that puts ~/.local/bin on PATH, and the line for it: by the name of the login shell
    /// ($SHELL).</summary>
    public static (string File, string Line) RCFor(string home, string shell, string zdotdir, bool macos) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Adds line (with RCMark) at the end of file, unless it has it, and says whether it added it.</summary>
    public static bool AddLine(string file, string line) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>How a trial ended.</summary>
    public record struct TrialEnd
    {
        /// <summary>Whether the version was confirmed.</summary>
        public bool Confirmed { get; set; }

        /// <summary>Why it went back (not Confirmed), when it was recorded.</summary>
        public string? Error { get; set; }
    }

    /// <summary>How the trial of to, switched to from from at since, stands by the files of the layout: confirmed when
    /// `current` is to and no trial of it is on record (the version confirmed removes it), gone back when the record of
    /// what went back by itself says so since the switch. Null while it is on trial.</summary>
    public static TrialEnd? TrialEndOf(install.Layout l, string from, string to, long since) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Waits until the trial ends (its end), or wait has gone by (null).</summary>
    public static Task<TrialEnd?> WaitForTrial(install.Layout l, string from, string to, long since, TimeSpan wait) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>How long to wait for the trial: the trial itself, and time for the service manager to start each version
    /// and for the version before to start again when it goes back.</summary>
    public static TimeSpan TrialWait(long trialMs) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>What is installed, as `gasho-hub install` finds it: nothing (""), this version (This), or another
    /// version (Other), which `current` links to and which is there to go back to.</summary>
    public record struct Found
    {
        /// <summary>This version is installed.</summary>
        public bool This { get; set; }

        /// <summary>Another version is ("" for none).</summary>
        public string Other { get; set; }
    }

    /// <summary>What is installed in l, for version v.</summary>
    public static Found FoundIn(install.Layout l, string v) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The service's file that runs gasho-hub as how says.</summary>
    public static string ServiceText(install.Install how, install.Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Copies hub.db, opened read only (never migrated: the running Gasho server keeps it), into a file, with
    /// SQLite's VACUUM INTO. Close ends it.</summary>
    public static (selfupdate.CopyDB Copy, Action Close) DatabaseCopier(string dbFile) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>`install` (see the package's doc): run from what install.sh unpacked. It returns how it ends; an error
    /// when the release cannot be put in place or checked, or the service cannot be set up (nothing is switched then).
    /// </summary>
    public static Task<int> Install(List<string> args, install.Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The channel GASHO_HUB_CHANNEL names: null when it is empty (the channel is kept as it is); an error for
    /// one that names none.</summary>
    public static channel.Channel? ChannelOf(string value) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>`service install`: it writes the service's file again for the version installed (`current`, as
    /// `gasho-hub install` set it up) or, built from a clone, for this program, and has the service manager enable it
    /// and (re)start the Gasho server with it, unless another Gasho server holds the port. It installs nothing:
    /// install.sh does.</summary>
    public static Task ServiceInstall(install.Install i, install.Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>`service print`: the service's file for this install.</summary>
    public static string ServicePrint(install.Install i, install.Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>`service use &lt;version&gt;`: from a shell, it switches to another version (installing a 1.x when it is
    /// not there), on trial as an update is, and restarts the service. The way back when the screen cannot be opened. To
    /// a version that serves the screen itself (before 1.2.0), gasho-web is stopped first, as the update does.</summary>
    public static Task ServiceUse(List<string> args, install.Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");
}
