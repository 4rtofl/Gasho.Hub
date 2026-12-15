// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package service keeps the Gasho server running: a systemd user service on Linux
// (~/.config/systemd/user/gasho-hub.service), a launchd agent on macOS (~/Library/LaunchAgents/local.gasho.hub.plist),
// the same files as the TypeScript gasho-hub's (service.ts of 4rtofl/Gasho 3cbef57) and the Rust one's (src/service.rs).
// They run install.ServiceScript, which starts the version `current` links to; systemd starts it again when it ends
// with a failure (an update ends with 75), without giving up. Settings go in hub.env, never in the service's file.

namespace Gasho.Hub.Service;

using Gasho.Hub.Install;

public static partial class service
{
    /// <summary>The systemd user service.</summary>
    public const string SystemdUnit = "gasho-hub.service";

    /// <summary>The launchd agent's label.</summary>
    public const string LaunchdLabel = "local.gasho.hub";

    /// <summary>How long launchd's agent may take to go after `launchctl bootout`, in steps of 0.2 s (10 s).</summary>
    public const int LaunchdGonePolls = 50;

    /// <summary>How many quiet tries of `launchctl bootstrap`, a second apart, come before its last one (whose error is
    /// shown).</summary>
    public const int LaunchdBootstrapRetries = 5;

    /// <summary>What a service's file says.</summary>
    public record struct Input
    {
        /// <summary>What runs the Gasho server, before "start".</summary>
        public List<string> Argv { get; set; }

        /// <summary>The folder it runs in.</summary>
        public string Cwd { get; set; }

        /// <summary>PATH for the Gasho server: gh (the plugin catalog) and node (a TypeScript version to go back to) are
        /// found in it.</summary>
        public string Path { get; set; }

        /// <summary>HOME.</summary>
        public string Home { get; set; }
    }

    /// <summary>A command run to (re)load the service; one that MayFail is run quietly and its failure ignored.
    /// </summary>
    public record struct Step
    {
        /// <summary>The command.</summary>
        public List<string> Argv { get; set; }

        /// <summary>Whether its failure is ignored.</summary>
        public bool MayFail { get; set; }
    }

    /// <summary>Where the service's file goes; null on a system without systemd or launchd.</summary>
    public static string? File(string home) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The service's file for this system; null on a system without systemd or launchd.</summary>
    public static string? Text(Input o) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The systemd user service. StartLimitIntervalSec=0: systemd never gives up starting it; a known good
    /// version that cannot bind its port yet keeps being tried instead of leaving Gasho down.</summary>
    public static string SystemdUnitText(Input o) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The launchd agent: KeepAlive starts it again whenever it ends.</summary>
    public static string LaunchdPlist(Input o) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>What a service's file runs: the words of ExecStart (systemd) or of ProgramArguments (launchd); null when
    /// it has neither.</summary>
    public static List<string>? Argv(string text) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Whether the service's file runs install.ServiceScript on l: the form that starts either a Go (or Rust)
    /// or a TypeScript version. The TypeScript gasho-hub's own file (`node launcher.mjs start`) cannot start a Go
    /// version.</summary>
    public static bool RunsScript(string text, install.Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Writes the service's file, keeping a different one before it as &lt;file&gt;.bak. It says whether it
    /// changed.</summary>
    public static bool WriteFile(string file, string text) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The commands that make the service manager read the service's file again, enable it, and (with start)
    /// start the Gasho server with it, stopping the one it runs now. Without start, launchd's bootstrap is left for
    /// later: it starts the agent at once.</summary>
    public static List<Step> ActivateCommands(string file, int uid, bool start) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>launchd's commands that replace a loaded agent with the one in file: bootout (it may fail: the agent was
    /// not loaded yet), then wait until launchd has let the agent go, then bootstrap, tried again a second later when it
    /// fails anyway, quietly but for the last try (#87 of 4rtofl/Gasho).</summary>
    public static List<Step> LaunchdReplaceCommands(string label, string file, int uid) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Runs the steps; the first that fails (and may not) ends them with why.</summary>
    public static void RunSteps(List<Step> steps) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The command that restarts the running service (`service use`).</summary>
    public static List<string> RestartCommand(int uid) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The command that starts the service later, for a message.</summary>
    public static string StartLater(string file, int uid) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Says how to keep a user service running while its user is logged out (Linux, when lingering is off).
    /// </summary>
    public static void LingerHint() => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Where the service's log is, for a message.</summary>
    public static string LogHint(string home) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Whether the Gasho server runs as a service that starts it again when it ends: started by the service's
    /// script (which marks the environment, as the TypeScript launcher does) under systemd (INVOCATION_ID) or launchd
    /// (XPC_SERVICE_NAME), as the TypeScript gasho-hub's runAsService.</summary>
    public static bool RunAsService() => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>RunAsService with the environment given (env: a variable's value, null when it is not set).</summary>
    public static bool RunAsServiceIn(Func<string, string?> env) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Whether another program has host:port already (another Gasho server, or gasho-web): it answers there,
    /// or the port cannot be listened on (package port).</summary>
    public static bool PortInUse(string host, int p) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The Node.js the service runs a TypeScript version with (when `current` goes back to one): the first
    /// node on PATH, as a path Homebrew keeps; "node" when there is none.</summary>
    public static string Node() => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Not Homebrew's folder for this version of Node.js, which an upgrade removes: a link Homebrew keeps
    /// across its versions that leads to the same Node.js (node-path.ts of the TypeScript gasho-hub). realpath gives a
    /// path's real path, null when it cannot.</summary>
    public static string StableNode(string node, Func<string, string?> realpath) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>Homebrew's folder for one version of Node.js (&lt;prefix&gt;/Cellar/node[@x]/&lt;version&gt;/bin/node):
    /// its prefix and formula; null for any other node.</summary>
    public static (string Prefix, string Formula)? CellarNode(string node) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The PATH the service gets: Node.js's folder first (when there is one), then this shell's PATH.</summary>
    public static string Path(string node, string envPath) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The first name on PATH that may be run; "" when there is none.</summary>
    public static string Which(string name) => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>This user's id.</summary>
    public static int UID() => throw new NotImplementedException("4rtofl/Gasho.Hub#212");

    /// <summary>The name of the user running this (os.userInfo().username).</summary>
    public static string UserName() => throw new NotImplementedException("4rtofl/Gasho.Hub#212");
}
