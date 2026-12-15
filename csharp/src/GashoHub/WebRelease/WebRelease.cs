// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package webrelease gets gasho-web (4rtofl/Gasho.Web), the screen of Gasho, ready for the update that moves the Gasho
// server off port 7740 (4rtofl/Gasho.Epic#4, Gasho.Hub#29). The version that serves the screen still (1.1.x) takes
// the latest release of gasho-web from where its install.sh takes it, checks its size and SHA-256, unpacks it in
// web-release/<version>/ of its layout, and runs it once on a free port of the loopback to see that it starts and
// serves. It installs nothing: gasho-web's own folders, its service and ~/.local/bin are left as they are, so that
// nothing of gasho-web runs (or starts with the machine, racing for 7740) while this version serves the screen. The
// version the update switches to runs that gasho-web's `install` once it has moved off 7740, as install.sh would.
//
// web-release/ holds one version at most. Whatever fails, it is removed: nothing is left half done.
//
// This file is go/internal/webrelease/webrelease.go; Service.cs is service.go.

namespace Gasho.Hub.WebRelease;

using Gasho.Hub.Install;

public static partial class webrelease
{
    /// <summary>Where gasho-web's releases are (the name and default of gasho-web's install.sh).</summary>
    public const string ReleasesEnv = "GASHO_WEB_RELEASES";

    /// <summary>gasho.4rtofl.org/web.</summary>
    public const string DefaultReleases = "https://gasho.4rtofl.org/web";

    /// <summary>gasho-web's program in a release.</summary>
    public const string Program = "gasho-web";

    /// <summary>gasho-web's screen, beside its program.</summary>
    public const string Web = "web";

    /// <summary>What gasho-web answers with its version (and where the screen connects).</summary>
    public const string ConfigPath = "/web/config.json";

    /// <summary>How long gasho-web may take to answer when it is tried.</summary>
    public static TimeSpan StartTimeout { get; set; } = TimeSpan.FromSeconds(30);

    /// <summary>GASHO_WEB_RELEASES, else gasho.4rtofl.org/web, without a trailing slash.</summary>
    public static string ReleasesBase() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>How to install gasho-web by hand.</summary>
    public static string InstallCommand() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>web-release/ of the layout.</summary>
    public static string Dir(install.Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The gasho-web in web-release/.</summary>
    public record struct Prepared
    {
        /// <summary>Its version.</summary>
        public string Version { get; set; }

        /// <summary>Its folder (web-release/&lt;version&gt;), with gasho-web and web/ side by side.</summary>
        public string Dir { get; set; }

        /// <summary>Its gasho-web.</summary>
        public readonly string Program() => throw new NotImplementedException("4rtofl/Gasho.Hub#213");
    }

    /// <summary>Whether dir holds a whole release of gasho-web: gasho-web that may be run, and its screen.</summary>
    public static bool Whole(string dir) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The gasho-web in web-release/; null when there is none, or it is not whole. A hidden folder (one being
    /// put together) is not one.</summary>
    public static Prepared? Find(install.Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Removes web-release/ and all in it.</summary>
    public static void Remove(install.Layout l) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The environment gasho-web is run with: this process's, without the Gasho server's settings (hub.env is
    /// read into it, and gasho-web would take a value set in the environment over its own web.env) nor the marks of the
    /// service (gasho-web would take itself for its own service). gasho-web's own GASHO_WEB_HOME, GASHO_WEB_ENV and
    /// GASHO_WEB_RELEASES are kept; extra (NAME=value) is added.</summary>
    public static List<string> Env(params string[] extra) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Puts the latest release of gasho-web (from base, as ReleasesBase) in web-release/, in place of what is
    /// there, and checks that it starts (Check). The error says why not, in words for the screen; web-release/ is
    /// removed then.</summary>
    public static Task<Prepared> Prepare(install.Layout l, string @base, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Runs the gasho-web in dir: it says version v to `version`, and `start` on a free port of the loopback
    /// answers ConfigPath as that version (or 403: its GASHO_ALLOW_NETS leaves the loopback out) before StartTimeout;
    /// then it is stopped. It reads its own web.env as the service will, so that a mistake there is found now.</summary>
    public static Task Check(string dir, string v, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");
}
