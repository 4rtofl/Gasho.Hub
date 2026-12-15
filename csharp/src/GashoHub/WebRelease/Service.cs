// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// gasho-web's service (4rtofl/Gasho.Web go/internal/service): installed, stopped and started again, and asked whether
// it answers and where it says the Gasho server is (go/internal/webrelease/service.go).

namespace Gasho.Hub.WebRelease;

using Gasho.Hub.Install;

public static partial class webrelease
{
    /// <summary>gasho-web's systemd service (4rtofl/Gasho.Web go/internal/service).</summary>
    public const string SystemdUnit = "gasho-web";

    /// <summary>gasho-web's launchd agent's label.</summary>
    public const string LaunchdLabel = "local.gasho.web";

    /// <summary>Where gasho-web says where the Gasho server is.</summary>
    public const string WellKnownPath = "/.well-known/gasho-hub";

    /// <summary>How long `gasho-web install` may take: it waits for the trial of a version it takes over from (its own
    /// GASHO_WEB_PROBATION_MS, 60 s, and two minutes more).</summary>
    public static readonly TimeSpan InstallTimeout = TimeSpan.FromMinutes(5);

    /// <summary>How long gasho-web may take to answer once its service is started.</summary>
    public static TimeSpan AnswerTimeout { get; set; } = TimeSpan.FromSeconds(60);

    /// <summary>How long this Gasho server keeps asking itself through the URL gasho-web tells of (IsThisHub): a relay
    /// may answer 502 until this Gasho server serves (it has its port, and serves once its database is open).</summary>
    public static TimeSpan SelfWait { get; set; } = TimeSpan.FromSeconds(30);

    /// <summary>gasho-web's layout: GASHO_WEB_HOME, else $XDG_DATA_HOME/gasho/web (~/.local/share/gasho/web).</summary>
    public static string WebRoot() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The gasho-web installed (`current`'s); null when there is none.</summary>
    public static string? Installed() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>gasho-web's service's file; null on a system without systemd or launchd.</summary>
    public static string? ServiceFile() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Stop gasho-web's service and keep it from starting with the machine (or the login), its file left as it
    /// is: systemd's stop and disable; launchd's bootout (it may fail: the agent was not loaded) and disable.</summary>
    public static List<List<string>> StopCommands() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Undo StopCommands' disable, before gasho-web's `service install` starts it again (launchd refuses to
    /// bootstrap an agent disabled; systemd's is enabled by `service install` itself).</summary>
    public static List<List<string>> EnableCommands() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Stops gasho-web's service, if it is set up, so that its port is free for a version that serves the
    /// screen itself: it does not start again with the machine. What failed is said; the steps after it are run anyway.
    /// </summary>
    public static Task Stop(CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Whether gasho-web answers ConfigPath on port of the loopback (as any version, or 403: its
    /// GASHO_ALLOW_NETS leaves the loopback out), waiting up to wait.</summary>
    public static Task<bool> Answers(int port, TimeSpan wait, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The URL of the Gasho server gasho-web on port says it is (WellKnownPath, asked on the loopback); null
    /// with no error when it does not tell the loopback (403).</summary>
    public static Task<Uri?> HubSaid(int port, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Checks that hub, the URL gasho-web tells of, reaches this Gasho server, directly or through a relay
    /// (Tailscale Serve and the like): asked there with this start's mark (package hubself), it answers "self": true.
    /// Another Gasho server, or anything else, does not. Not followed: a redirect (a relay's sign-in, say).</summary>
    public static Task IsThisHub(Uri hub, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Has gasho-web serve the screen on webPort, telling of the Gasho server on hubPort: the gasho-web in
    /// web-release/ is installed (its `install`, as install.sh runs it) and taken away from there; then, unless gasho-web
    /// answers already, its service is enabled again and started (`service install`). It ends once gasho-web answers and
    /// tells of a URL that reaches this Gasho server (IsThisHub; hubPort is said when it does not). log takes what it
    /// says.</summary>
    public static Task Ensure(install.Layout l, int webPort, int hubPort, Action<string> log, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");
}
