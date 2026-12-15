// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The update that moves the Gasho server off port 7740, gasho-web taking the screen over (4rtofl/Gasho.Epic#4): where
// the two listen after the move, the gasho-daemons that must follow, and gasho-web started and stopped
// (go/internal/selfupdate/web.go).

namespace Gasho.Hub.SelfUpdate;

using Gasho.Hub.Config;
using Gasho.Hub.Install;
using Gasho.Hub.Relay;

public static partial class selfupdate
{
    /// <summary>The port of the Gasho server once it moves to gasho-web, unless hub.env says another
    /// (4rtofl/Gasho.Epic#4: 7741 is gasho-daemon's port for Claude Code's hooks).</summary>
    public const int HubPort = config.DefaultPort;

    /// <summary>What decides where the Gasho server and gasho-web listen after the move.</summary>
    public record struct PortSetting
    {
        /// <summary>GASHO_HUB_PORT ("" when it is not set: the Gasho server moves to HubPort).</summary>
        public string HubPort { get; set; }

        /// <summary>hub.env ("" when it is not read).</summary>
        public string HubEnv { get; set; }

        /// <summary>gasho-web's web.env ("" when it is not read).</summary>
        public string WebEnv { get; set; }

        /// <summary>What web.env says of GASHO_WEB_PORT.</summary>
        public string WebPort { get; set; }

        /// <summary>What web.env says of GASHO_HUB_URL.</summary>
        public string WebHubURL { get; set; }

        /// <summary>Whether the Gasho server moves to HubPort (hub.env does not say its port).</summary>
        public readonly bool Moves() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Says (throws) why the move cannot go on with this setting, in words for the screen; returns when it
        /// can. When the Gasho server keeps the port hub.env gives, gasho-web must not want it, and must be told where the
        /// Gasho server is unless it is HubPort (gasho-web's default). The Gasho server never writes web.env.</summary>
        public readonly void Check() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");
    }

    /// <summary>gasho-web's web.env, as gasho-web finds it: GASHO_WEB_ENV, or $XDG_CONFIG_HOME/gasho/web.env
    /// (~/.config/gasho/web.env); "" for GASHO_WEB_ENV=off.</summary>
    public static string WebEnvFile(Func<string, string> getenv) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Reads the setting from the environment (hub.env is read into it) and web.env. lookup gives a variable's
    /// value, null when it is not set.</summary>
    public static PortSetting PortSettingOf(Func<string, string> getenv, Func<string, string?> lookup) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>PortSettingOf this process's environment.</summary>
    public static PortSetting PortSettingFromEnv() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Says (throws) why the move waits for the gasho-daemons connected, in words for the screen; returns when
    /// every one follows the Gasho server to its new port.</summary>
    public static void NotFollowingError(List<relay.NotFollowing> list) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Starts and stops gasho-web (package webrelease), for the version that serves no screen.</summary>
    public interface WebControl
    {
        /// <summary>Has gasho-web serve the screen: installs the one in web-release/, and starts its service unless it
        /// answers already.</summary>
        Task Ensure(CancellationToken ct);

        /// <summary>Stops gasho-web's service and keeps it from starting with the machine, for a version that serves the
        /// screen itself on its port.</summary>
        Task Stop(CancellationToken ct);

        /// <summary>Whether gasho-web answers on its port now.</summary>
        Task<bool> Answers(CancellationToken ct);
    }

    /// <summary>The rollback (its at) after which this Gasho server started gasho-web again (StartsWeb), so that it does
    /// so once.</summary>
    public static string WebStartedFile(install.Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    public sealed partial class Updater
    {
        /// <summary>Whether this start of the Gasho server starts gasho-web's service: on trial, as it takes the screen
        /// over; and once after a version that serves the screen itself went back to it by itself (rollback.json), as
        /// gasho-web was stopped for that version. Otherwise gasho-web, enabled as a service, starts by itself with the
        /// login or the machine: one stopped by its user is left stopped (4rtofl/Gasho.Hub#29).</summary>
        public bool StartsWeb() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Whether gasho-web answers on its port (WebControl.Answers).</summary>
        public Task<bool> WebAnswers(CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Says (throws) why this version, on trial after one that served the screen itself, does not take over
        /// from it: no gasho-web was got ready (web-release/) nor is installed. The version before (1.1.0 and after) gets
        /// it ready as it updates; 1.0.x, the TypeScript one and install.sh do not. Checked before the port is taken: it
        /// goes back at once.</summary>
        public void NotReadyForWeb() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Whether this Gasho server starts gasho-web: installed by install.sh and run as the service.</summary>
        public bool ManagesWeb() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

        /// <summary>Has gasho-web serve the screen (WebControl.Ensure). On trial, when it cannot, why is recorded and
        /// gasho-web stopped: the version before, which serves the screen itself, takes the port back as this one ends.
        /// </summary>
        public Task EnsureWeb(CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");
    }
}
