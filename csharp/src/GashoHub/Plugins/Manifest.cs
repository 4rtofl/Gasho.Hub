// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The checks of a plugin's gasho-plugin.json (CheckManifest), the plugin API this Gasho server serves, and the values of
// settings: go/internal/plugins/manifest.go.

namespace Gasho.Hub.Plugins;

public static partial class plugins
{
    /// <summary>The major of the plugin API this Gasho server serves: plugins written for 1.0 ... 1.APIMinor.</summary>
    public const int APIMajor = 1;

    /// <summary>The minor of the plugin API this Gasho server serves.</summary>
    public const int APIMinor = 30;

    /// <summary>The plugin API this Gasho server serves.</summary>
    public const string API = "1.30";

    /// <summary>How long a method of a daemon part may take when its manifest does not say.</summary>
    public const int DefaultTimeoutSeconds = 15;

    /// <summary>The longest a method may take.</summary>
    public const double MaxTimeoutSeconds = 120.0;

    /// <summary>`^[a-z][a-z0-9-]{1,31}$`.</summary>
    public static bool IsID(string s) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>`^\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?$`.</summary>
    public static bool IsPluginVersion(string s) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Why this Gasho server cannot run a plugin written for the plugin API api ("" when it can).</summary>
    public static string APIProblem(object? api) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Orders two plugin versions ("1.2.0", "1.2.0-beta.1").</summary>
    public static int CompareVersions(string a, string b) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>A file of the plugin, relative to its folder ("web.js", "assets/x.js"): never one outside it; null for
    /// one that is not.</summary>
    public static string? SafeRelative(object? p) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Checks a plugin's gasho-plugin.json (raw, as Decode reads it): its fields, the plugin API it needs, and
    /// that the files it names are among files (paths relative to its folder). folder is the name of its folder, which
    /// must be its id ("" to not check it). It gives the manifest, or what is wrong with it.</summary>
    public static Object CheckManifest(object? raw, string folder, Dictionary<string, bool> files) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>The value a setting has: value when it fits the spec, otherwise its default (Ok false when there is
    /// neither).</summary>
    public static (object? Value, bool Ok) SettingValue(object? spec, object? value, bool present) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Why value does not fit a setting ("" when it does). present is false for no value at all.</summary>
    public static string SettingProblem(object? spec, object? value, bool present) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Whether a manifest (as CheckManifest made it) asks for the permission p.</summary>
    public static bool HasPermission(Object? m, string p) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");
}
