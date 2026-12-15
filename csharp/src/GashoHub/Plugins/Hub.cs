// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What browsers see of the plugins (Infos), how their daemon parts stand on the working servers, and the kept events
// of daemon parts (Retained): go/internal/plugins/hub.go.

namespace Gasho.Hub.Plugins;

using Gasho.Hub.Db;
using Gasho.Hub.Json;

public static partial class plugins
{
    /// <summary>Whether a plugin is enabled: one never changed is.</summary>
    public static bool Enabled(db.DB ctx, string id) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>The settings of a plugin that the Gasho server keeps (scope "server"), as saved.</summary>
    public static Object Settings(db.DB ctx, string id) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>The JSON values a plugin's web part keeps for every browser (useSharedState), as saved.</summary>
    public static Object Shared(db.DB ctx, string id) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>The values of the settings the Gasho server keeps (scope "server") of a plugin with manifest, with the
    /// defaults of those not set.</summary>
    public static Object Values(db.DB ctx, string id, Object? manifest) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Says whether a gasho-daemon (its plugin API api) runs a plugin written for wants: the same major as this
    /// Gasho server, and a minor up to the daemon's (a 1.1 plugin may use what a 1.0 gasho-daemon does not give its
    /// daemon part).</summary>
    public static bool Supports(string api, string wants) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>The URL a browser loads a file of a version of a plugin from.</summary>
    public static string FileURL(string id, string hash, string file) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>How a gasho-daemon says one of its plugins stands.</summary>
    public record struct PluginStatus
    {
        /// <summary>json: id.</summary>
        public string ID { get; set; }

        /// <summary>json: state.</summary>
        public string State { get; set; }

        /// <summary>The version it runs (json: hash, left out when "").</summary>
        public string Hash { get; set; }

        /// <summary>json: error, left out when "".</summary>
        public string Error { get; set; }
    }

    /// <summary>What a connected gasho-daemon said about the plugins it runs (plugin.status).</summary>
    public record struct DaemonStatus
    {
        /// <summary>Its plugin API.</summary>
        public string API { get; set; }

        /// <summary>How each plugin stands, by id.</summary>
        public Dictionary<string, PluginStatus> Plugins { get; set; }
    }

    /// <summary>Reads a gasho-daemon's plugin.status; null when it is not one.</summary>
    public static DaemonStatus? ParseStatus(json.RawMessage msg) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>How a plugin's daemon part stands on a working server, as browsers see it.</summary>
    public record struct DaemonState
    {
        /// <summary>json: state.</summary>
        public string State { get; set; }

        /// <summary>json: error, left out when "".</summary>
        public string Error { get; set; }
    }

    /// <summary>How the daemon part of e stands on a working server: connected says whether the working server is
    /// connected (with a gasho-daemon the relay knows), status is what its gasho-daemon said (null when it said
    /// nothing).</summary>
    public static DaemonState DaemonStateOf(Entry e, bool enabled, bool connected, DaemonStatus? status) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>How the daemon part of e stands on each working server, by its id: the relay's to say, as it knows the
    /// working servers (DaemonStateOf for each).</summary>
    public delegate Dictionary<string, DaemonState> DaemonStates(Entry e, bool enabled);

    /// <summary>Where a browser loads a plugin's web part from.</summary>
    public record struct WebURLs
    {
        /// <summary>json: js, left out when "".</summary>
        public string JS { get; set; }

        /// <summary>json: css, left out when "".</summary>
        public string CSS { get; set; }
    }

    /// <summary>An installed plugin as browsers see it (PluginInfo of the protocol).</summary>
    public record struct Info : json.Marshaler
    {
        /// <summary>json: id.</summary>
        public string ID { get; set; }

        /// <summary>json: manifest.</summary>
        public Object? Manifest { get; set; }

        /// <summary>json: dev.</summary>
        public bool Dev { get; set; }

        /// <summary>json: enabled.</summary>
        public bool Enabled { get; set; }

        /// <summary>json: values.</summary>
        public Object? Values { get; set; }

        /// <summary>json: shared.</summary>
        public Object? Shared { get; set; }

        /// <summary>json: hash, left out when "".</summary>
        public string Hash { get; set; }

        /// <summary>json: web, left out when null.</summary>
        public WebURLs? Web { get; set; }

        /// <summary>json: error, left out when "".</summary>
        public string Error { get; set; }

        /// <summary>There for a plugin with a daemon part (an empty object with no working server); written by
        /// MarshalJSON.</summary>
        public Dictionary<string, DaemonState>? Daemon { get; set; }

        /// <summary>Writes daemon as an object (empty too) for a plugin with a daemon part, and leaves it out for others.
        /// </summary>
        public readonly byte[] MarshalJSON() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");
    }

    /// <summary>The plugin e as browsers see it; daemon says how its daemon part stands (null: no working server).
    /// </summary>
    public static Info InfoOf(db.DB ctx, Entry e, DaemonStates? daemon) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>The installed plugins as browsers see them, in JSON: snapshot.plugins (and plugin.list).</summary>
    public static json.RawMessage Infos(db.DB ctx, List<Entry> entries, DaemonStates? daemon) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>The kept events (retain) of a plugin on one working server, at most: the oldest go first.</summary>
    public const int MaxRetained = 32;

    /// <summary>The kept events of daemon parts (retain), by "&lt;plugin&gt;\x00&lt;machine&gt;\x00&lt;topic&gt;", in
    /// the order they were kept, with the version of the plugin that sent each. The relay keeps them (Put when a daemon
    /// part asks, Delete when its plugin is removed, disabled or replaced).</summary>
    public sealed class Retained
    {
        /// <summary>Keeps event, the newest of topic of the plugin on the working server machine, sent by the version
        /// hash of the plugin: last, in place of the one kept before. Of the plugin on that working server, the oldest
        /// beyond MaxRetained are dropped.</summary>
        public void Put(string plugin, string machine, string topic, json.RawMessage @event, string hash) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>Forgets the kept events for which drop says so (given each key and the version that sent it), in
        /// their order.</summary>
        public void Delete(Func<string, string, bool> drop) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>The kept events, in JSON: snapshot.pluginEvents (an empty list when there are none).</summary>
        public json.RawMessage Events() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");
    }
}
