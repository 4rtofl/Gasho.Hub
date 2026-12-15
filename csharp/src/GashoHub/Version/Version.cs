// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package version holds the version of gasho-hub (go/internal/version).

namespace Gasho.Hub.Version;

using System.Reflection;

public static class version
{
    /// <summary>The version of this gasho-hub: x.y.z. The C# gasho-hub is not released (4rtofl/Gasho.Epic#788): it is
    /// the Go one's beside it (go/internal/version/version.go, which the release writes as it builds), read as this is
    /// built (GashoHub.csproj). `version` says it, /api/health answers it, and an update checks it. Settable, as Go's
    /// -ldflags -X sets it.</summary>
    public static string Version { get; set; } = FromBuild();

    /// <summary>The number of what gasho-hub offers the screens (its API and the messages of /ws/client), answered by
    /// /api/health: it goes up when a change breaks a screen built for the one before.</summary>
    public const int Protocol = 1;

    static string FromBuild()
    {
        foreach (var a in typeof(version).Assembly.GetCustomAttributes<AssemblyMetadataAttribute>())
        {
            if (a.Key == "GoVersion" && !string.IsNullOrEmpty(a.Value))
            {
                return a.Value;
            }
        }
        return "0.0.0";
    }
}
