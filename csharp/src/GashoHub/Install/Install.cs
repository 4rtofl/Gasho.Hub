// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package install is how this gasho-hub was installed: built from a clone of the repository (go build), or by
// install.sh (`gasho-hub install`) in a folder of its own per version (Layout), which Gasho can update: src/install.rs
// of the Rust gasho-hub, modeled on gasho-daemon's. The folders, the files beside them and the service's command are
// shared with the TypeScript gasho-hub (npm's 0.y.z, install.ts and launcher.ts of 4rtofl/Gasho 3cbef57) and the Rust
// one, so that each can run from what another set up: a folder of `versions` holds a release flat (gasho-hub and web/
// side by side, as its tarball has them), or the npm package of the TypeScript one (node_modules/@4rtofl/gasho-hub).

namespace Gasho.Hub.Install;

public static partial class install
{
    /// <summary>The TypeScript gasho-hub's npm package (0.y.z), as a folder of `versions` holds it.</summary>
    public const string TSPackage = "@4rtofl/gasho-hub";

    /// <summary>The program of a release (before 1.2.0, the screen in web/ was beside it).</summary>
    public const string Program = "gasho-hub";

    /// <summary>The screen of a release before 1.2.0, beside the program (since then, gasho-web's).</summary>
    public const string Web = "web";

    /// <summary>How the service marks the process it starts (the TypeScript launcher's GASHO_HUB_LAUNCHER): with
    /// INVOCATION_ID (systemd) or XPC_SERVICE_NAME (launchd), the Gasho server knows that it runs as the service.
    /// </summary>
    public const string LauncherEnv = "GASHO_HUB_LAUNCHER";

    /// <summary>What the service set up by `gasho-hub install` runs: /bin/sh -c ServiceScript gasho-hub &lt;node&gt;
    /// &lt;root&gt; start. It runs current's gasho-hub if it has one, else the TypeScript gasho-hub's launcher (beside
    /// `current`, launcher.ts), so that a version that goes back by switching `current` starts as it is, whichever it
    /// is. Either finds its layout in GASHO_HUB_HOME and knows it runs as the service by GASHO_HUB_LAUNCHER, as the
    /// TypeScript launcher sets them. The values are arguments, never quoted into it. The same text as the Rust
    /// gasho-hub's: a service's file written by either runs the other.</summary>
    public const string ServiceScript = "n=$1 r=$2; shift 2; export GASHO_HUB_HOME=\"$r\" GASHO_HUB_LAUNCHER=1; [ -x \"$r/current/gasho-hub\" ] && exec \"$r/current/gasho-hub\" \"$@\"; exec \"$n\" --disable-warning=ExperimentalWarning \"$r/launcher.mjs\" \"$@\"";

    /// <summary>Where `gasho-hub install` and updates put gasho-hub: each version in a folder of its own
    /// (versions/1.0.0/, flat), and `current`, a link to the one the service runs. Switching versions changes the link
    /// alone; the service's file stays as it is. The database, the plugins and the caches are not here (package
    /// config).</summary>
    public record struct Layout
    {
        /// <summary>The layout's folder.</summary>
        public string Root { get; set; }

        /// <summary>The folder of the versions.</summary>
        public string Versions { get; set; }

        /// <summary>The link to the version in use (versions/&lt;version&gt;).</summary>
        public string Current { get; set; }

        /// <summary>The TypeScript gasho-hub's launcher (lib/launcher.js of its last version that started well): what
        /// the service runs when `current` is a TypeScript version.</summary>
        public string Launcher { get; set; }

        /// <summary>The last update that went through: { from, to, at }.</summary>
        public string UpdateFile { get; set; }

        /// <summary>An update on trial: { from, to, at, starts }.</summary>
        public string TrialFile { get; set; }

        /// <summary>The last update that went back by itself: { from, to, error, at }.</summary>
        public string RollbackFile { get; set; }

        /// <summary>Why the version on trial ended: { message, at }.</summary>
        public string LastErrorFile { get; set; }
    }

    /// <summary>The layout under root.</summary>
    public static Layout LayoutIn(string root) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The layout under GASHO_HUB_HOME, else under $XDG_DATA_HOME/gasho/hub (~/.local/share/gasho/hub), as the
    /// TypeScript gasho-hub's layoutOf.</summary>
    public static Layout LayoutOf() => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>How this gasho-hub was installed: Managed with its Version when it is the gasho-hub of a folder of
    /// `versions` (installed by `gasho-hub install` or by an update), else from a clone (or run from anywhere else) with
    /// its Program.</summary>
    public record struct Install
    {
        /// <summary>Whether it is the gasho-hub of a folder of `versions`.</summary>
        public bool Managed { get; set; }

        /// <summary>The folder of `versions` it runs from (Managed).</summary>
        public string Version { get; set; }

        /// <summary>The program as it is (not Managed).</summary>
        public string Program { get; set; }
    }

    /// <summary>A gasho-hub installed in versions/&lt;version&gt; of the layout.</summary>
    public static Install Managed(string version) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>A gasho-hub built from a clone (or run from where install.sh unpacked it).</summary>
    public static Install Repo(string program) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>How the program at program (its real path) was installed: as the gasho-hub of a folder of versionsDirs,
    /// or else built from a clone (or run from anywhere else, such as where install.sh unpacked it).</summary>
    public static Install InstallOf(string program, List<string> versionsDirs) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>How this program was installed.</summary>
    public static Install ThisInstall(Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>This program's real path (through ~/.local/bin/gasho-hub and `current`).</summary>
    public static string ThisProgram() => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>HOME.</summary>
    public static string HomeDir() => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>What runs on the Gasho server's machine to install gasho-hub, to switch from the TypeScript one, or to
    /// set it up again.</summary>
    public static string InstallCommand() => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Where releases are downloaded from: GASHO_HUB_RELEASES, else gasho.4rtofl.org/hub (the same as package
    /// latest reads).</summary>
    public static string ReleasesBase() => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>A version as a release (and the npm registry) has it, and as a folder of `versions` is named: x.y.z.
    /// </summary>
    public static bool IsVersion(string s) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>This machine as Node.js names it (process.platform-process.arch), as a release names its tarballs.
    /// </summary>
    public static string Machine() => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The folder of version.</summary>
    public static string VersionDir(Layout l, string version) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The layout's versions folder, as configured and as its real path (they differ when a folder above it is
    /// a link).</summary>
    public static List<string> VersionsDirs(Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>gasho-hub in a folder of `versions` (or wherever a release is unpacked).</summary>
    public static string BinaryIn(string dir) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The TypeScript gasho-hub's cli.js in a folder of `versions`.</summary>
    public static string CLIIn(string dir) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The TypeScript gasho-hub's launcher in a folder of `versions`.</summary>
    public static string TSLauncherIn(string dir) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The TypeScript gasho-hub's package in a folder of `versions`.</summary>
    public static string TSPackageIn(string dir) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The screen of the version installed in dir: web/ beside gasho-hub, or the TypeScript package's.
    /// </summary>
    public static string WebIn(string dir) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Whether path is a file (through links).</summary>
    public static bool IsFile(string path) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Whether a file may be run (fs.accessSync(file, X_OK)).</summary>
    public static bool Executable(string file) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>What runs the version installed in dir: its gasho-hub if it may be run (as ServiceScript chooses, with
    /// [ -x ]), else the TypeScript one's cli.js on Node.js; null when it has neither (not a whole install).</summary>
    public static List<string>? ProgramIn(string dir, string node) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>What the service set up by `gasho-hub install` runs (before "start"), with node for a version without
    /// gasho-hub (the TypeScript one).</summary>
    public static List<string> ManagedArgv(string node, Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>What the service runs (before "start"): the version that `current` links to (ServiceScript), or the
    /// program built from a clone.</summary>
    public static List<string> ServiceArgv(Install i, string node, Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");
}
