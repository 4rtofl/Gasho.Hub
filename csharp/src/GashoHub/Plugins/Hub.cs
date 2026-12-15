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
    // ---- what hub.db keeps of plugins ----

    /// <summary>Whether a plugin is enabled: one never changed is.</summary>
    public static bool Enabled(db.DB ctx, string id)
    {
        var rows = db.Select<long>(ctx, "SELECT enabled FROM plugins WHERE id = ?", id);
        return rows.Count == 0 || rows[0] == 1;
    }

    /// <summary>The values of a plugin kept in table (plugin_settings or plugin_shared), as saved: one that cannot be
    /// read is left out.</summary>
    static Object values(db.DB ctx, string table, string id)
    {
        var rows = db.Select(ctx, "SELECT key, value FROM " + table + " WHERE plugin = ?", r => (Key: r.Str("key"), Value: r.Str("value")), id);
        var output = NewObject();
        foreach (var (key, value) in rows)
        {
            try
            {
                output.Set(key, Decode(utf8.Encode(value)));
            }
            catch (json.Error)
            {
            }
        }
        return output;
    }

    /// <summary>The settings of a plugin that the Gasho server keeps (scope "server"), as saved.</summary>
    public static Object Settings(db.DB ctx, string id) => values(ctx, "plugin_settings", id);

    /// <summary>The JSON values a plugin's web part keeps for every browser (useSharedState), as saved.</summary>
    public static Object Shared(db.DB ctx, string id) => values(ctx, "plugin_shared", id);

    /// <summary>The values of the settings the Gasho server keeps (scope "server") of a plugin with manifest, with the
    /// defaults of those not set.</summary>
    public static Object Values(db.DB ctx, string id, Object? manifest)
    {
        var saved = Settings(ctx, id);
        var output = NewObject();
        var settings = asObject(manifest?.Get("settings").Value);
        foreach (string key in settings?.Keys() ?? [])
        {
            object? spec = settings!.values[key];
            if (asString(get(spec, "scope").Value) != "server")
            {
                continue;
            }
            var (value, present) = saved.Get(key);
            if (SettingValue(spec, value, present) is (var v, true))
            {
                output.Set(key, v);
            }
        }
        return output;
    }

    // ---- the relay's part ----

    /// <summary>`/^(\d+)\.(\d+)/`.</summary>
    static (long Major, long Minor)? apiPrefix(string api)
    {
        static int digits(string s, int from)
        {
            int n = from;
            while (n < s.Length && s[n] is >= '0' and <= '9')
            {
                n++;
            }
            return n - from;
        }
        int a = digits(api, 0);
        if (a >= api.Length || api[a] != '.')
        {
            return null;
        }
        int b = digits(api, a + 1);
        if (a == 0 || b == 0)
        {
            return null;
        }
        return (parseOr(api[..a]), parseOr(api.Substring(a + 1, b)));
    }

    /// <summary>Says whether a gasho-daemon (its plugin API api) runs a plugin written for wants: the same major as this
    /// Gasho server, and a minor up to the daemon's (a 1.1 plugin may use what a 1.0 gasho-daemon does not give its
    /// daemon part).</summary>
    public static bool Supports(string api, string wants) =>
        apiPrefix(api) is { } have && apiPrefix(wants) is { } w && have.Major == APIMajor && w.Major == have.Major && have.Minor >= w.Minor;

    /// <summary>The URL a browser loads a file of a version of a plugin from.</summary>
    public static string FileURL(string id, string hash, string file) =>
        "/plugins/" + encodeURIComponent(id) + "/" + hash + "/" + string.Join('/', file.Split('/').Select(encodeURIComponent));

    /// <summary>How a gasho-daemon says one of its plugins stands.</summary>
    public record struct PluginStatus
    {
        public PluginStatus()
        {
        }

        /// <summary>json: id.</summary>
        public string ID { get; set; } = "";

        /// <summary>json: state.</summary>
        public string State { get; set; } = "";

        /// <summary>The version it runs (json: hash, left out when "").</summary>
        public string Hash { get; set; } = "";

        /// <summary>json: error, left out when "".</summary>
        public string Error { get; set; } = "";
    }

    /// <summary>What a connected gasho-daemon said about the plugins it runs (plugin.status).</summary>
    public record struct DaemonStatus
    {
        public DaemonStatus()
        {
        }

        /// <summary>Its plugin API.</summary>
        public string API { get; set; } = "";

        /// <summary>How each plugin stands, by id.</summary>
        public Dictionary<string, PluginStatus> Plugins { get; set; } = new(StringComparer.Ordinal);
    }

    /// <summary>Reads a gasho-daemon's plugin.status; null when it is not one.</summary>
    public static DaemonStatus? ParseStatus(json.RawMessage msg)
    {
        object? v;
        try
        {
            v = Decode(msg.Bytes);
        }
        catch (json.Error)
        {
            return null;
        }
        if (asString(get(v, "api").Value) is not { } api || get(v, "plugins").Value is not List<object?> list)
        {
            return null;
        }
        var status = new DaemonStatus { API = jsSlice(api, 20) };
        for (int i = 0; i < list.Count && i < 200; i++)
        {
            object? p = list[i];
            if (asString(get(p, "id").Value) is not { } id)
            {
                continue;
            }
            string state = asString(get(p, "state").Value) ?? "";
            if (state is not ("running" or "stopped" or "off" or "failed"))
            {
                continue;
            }
            var s = new PluginStatus { ID = id, State = state };
            if (asString(get(p, "hash").Value) is { } h)
            {
                s.Hash = jsSlice(h, 64);
            }
            if (asString(get(p, "error").Value) is { } e)
            {
                s.Error = jsSlice(e, 500);
            }
            status.Plugins[id] = s;
        }
        return status;
    }

    /// <summary>How a plugin's daemon part stands on a working server, as browsers see it.</summary>
    public record struct DaemonState
    {
        public DaemonState()
        {
        }

        /// <summary>json: state.</summary>
        public string State { get; set; } = "";

        /// <summary>json: error, left out when "".</summary>
        public string Error { get; set; } = "";
    }

    /// <summary>How the daemon part of e stands on a working server: connected says whether the working server is
    /// connected (with a gasho-daemon the relay knows), status is what its gasho-daemon said (null when it said
    /// nothing).</summary>
    public static DaemonState DaemonStateOf(Entry e, bool enabled, bool connected, DaemonStatus? status)
    {
        if (!connected)
        {
            return new DaemonState { State = "offline" };
        }
        string wants = API;
        if (e.Revision?.Manifest?.Get("api") is (string s, true))
        {
            wants = s;
        }
        if (status is not { } st || !Supports(st.API, wants))
        {
            return new DaemonState { State = "old" };
        }
        if (!enabled)
        {
            return new DaemonState { State = "off" };
        }
        if (!st.Plugins.TryGetValue(e.ID, out var own))
        {
            return new DaemonState { State = "stopped" };
        }
        return new DaemonState { State = own.State, Error = own.Error };
    }

    /// <summary>How the daemon part of e stands on each working server, by its id: the relay's to say, as it knows the
    /// working servers (DaemonStateOf for each).</summary>
    public delegate Dictionary<string, DaemonState> DaemonStates(Entry e, bool enabled);

    /// <summary>Where a browser loads a plugin's web part from.</summary>
    public record struct WebURLs
    {
        public WebURLs()
        {
        }

        /// <summary>json: js, left out when "".</summary>
        public string JS { get; set; } = "";

        /// <summary>json: css, left out when "".</summary>
        public string CSS { get; set; } = "";
    }

    /// <summary>An installed plugin as browsers see it (PluginInfo of the protocol).</summary>
    public record struct Info : json.Marshaler
    {
        public Info()
        {
        }

        /// <summary>json: id.</summary>
        public string ID { get; set; } = "";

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
        public string Hash { get; set; } = "";

        /// <summary>json: web, left out when null.</summary>
        public WebURLs? Web { get; set; }

        /// <summary>json: error, left out when "".</summary>
        public string Error { get; set; } = "";

        /// <summary>There for a plugin with a daemon part (an empty object with no working server); written by
        /// MarshalJSON.</summary>
        public Dictionary<string, DaemonState>? Daemon { get; set; }

        /// <summary>Writes daemon as an object (empty too) for a plugin with a daemon part, and leaves it out for others.
        /// The fields are in Go's order, as json.Marshal writes them.</summary>
        public readonly byte[] MarshalJSON()
        {
            var w = new ByteWriter(512);
            void key(string k)
            {
                w.Write(w.Length == 0 ? (byte)'{' : (byte)',');
                w.Write(json.Marshal(k));
                w.Write((byte)':');
            }
            key("id");
            w.Write(json.Marshal(ID ?? ""));
            key("manifest");
            w.Write(Manifest?.MarshalJSON() ?? "null"u8.ToArray());
            key("dev");
            w.Write(Dev ? "true"u8 : "false"u8);
            key("enabled");
            w.Write(Enabled ? "true"u8 : "false"u8);
            key("values");
            w.Write(Values?.MarshalJSON() ?? "null"u8.ToArray());
            key("shared");
            w.Write(Shared?.MarshalJSON() ?? "null"u8.ToArray());
            if (!string.IsNullOrEmpty(Hash))
            {
                key("hash");
                w.Write(json.Marshal(Hash));
            }
            if (Web is { } web)
            {
                key("web");
                w.Write(webJSON(web));
            }
            if (!string.IsNullOrEmpty(Error))
            {
                key("error");
                w.Write(json.Marshal(Error));
            }
            if (Daemon is { } daemon)
            {
                key("daemon");
                w.Write((byte)'{');
                bool first = true;
                foreach (var id in daemon.Keys.Order(json.KeyOrder))
                {
                    if (!first)
                    {
                        w.Write((byte)',');
                    }
                    first = false;
                    w.Write(json.Marshal(id));
                    w.Write((byte)':');
                    w.Write(stateJSON(daemon[id]));
                }
                w.Write((byte)'}');
            }
            w.Write((byte)'}');
            return w.ToArray();
        }

        static byte[] webJSON(WebURLs web)
        {
            var w = new ByteWriter(128);
            w.Write((byte)'{');
            if (!string.IsNullOrEmpty(web.JS))
            {
                w.Write("\"js\":"u8);
                w.Write(json.Marshal(web.JS));
            }
            if (!string.IsNullOrEmpty(web.CSS))
            {
                w.Write(w.Length > 1 ? ",\"css\":"u8 : "\"css\":"u8);
                w.Write(json.Marshal(web.CSS));
            }
            w.Write((byte)'}');
            return w.ToArray();
        }

        static byte[] stateJSON(DaemonState s)
        {
            var w = new ByteWriter(64);
            w.Write("{\"state\":"u8);
            w.Write(json.Marshal(s.State ?? ""));
            if (!string.IsNullOrEmpty(s.Error))
            {
                w.Write(",\"error\":"u8);
                w.Write(json.Marshal(s.Error));
            }
            w.Write((byte)'}');
            return w.ToArray();
        }
    }

    /// <summary>The plugin e as browsers see it; daemon says how its daemon part stands (null: no working server).
    /// </summary>
    public static Info InfoOf(db.DB ctx, Entry e, DaemonStates? daemon)
    {
        var manifest = NewObject();
        if (e.Revision is not null)
        {
            manifest = e.Revision.Manifest ?? NewObject();
        }
        else
        {
            manifest.Set("id", e.ID);
            manifest.Set("name", e.ID);
            manifest.Set("version", "");
            manifest.Set("api", "");
        }
        bool enabled = Enabled(ctx, e.ID);
        var info = new Info { ID = e.ID, Manifest = manifest, Dev = e.Dev, Enabled = enabled, Values = NewObject(), Error = e.Error ?? "" };
        if (e.Revision is not null)
        {
            info.Values = Values(ctx, e.ID, manifest);
        }
        info.Shared = Shared(ctx, e.ID);
        if (e.Revision is not null)
        {
            info.Hash = e.Revision.Hash;
            if (manifest.Get("web") is (var web, true))
            {
                string url(string k) => asString(get(web, k).Value) is { } f ? FileURL(e.ID, e.Revision.Hash, f) : "";
                info.Web = new WebURLs { JS = url("js"), CSS = url("css") };
            }
        }
        if (manifest.Has("daemon"))
        {
            info.Daemon = new Dictionary<string, DaemonState>(StringComparer.Ordinal);
            if (daemon is not null)
            {
                foreach (var (id, s) in daemon(e, enabled))
                {
                    info.Daemon[id] = s;
                }
            }
        }
        return info;
    }

    /// <summary>The installed plugins as browsers see them, in JSON: snapshot.plugins (and plugin.list).</summary>
    public static json.RawMessage Infos(db.DB ctx, List<Entry> entries, DaemonStates? daemon)
    {
        var output = new List<Info>(entries.Count);
        foreach (var e in entries)
        {
            output.Add(InfoOf(ctx, e, daemon));
        }
        return new json.RawMessage(json.Marshal(output));
    }

    // ---- the events of daemon parts ----

    /// <summary>The kept events (retain) of a plugin on one working server, at most: the oldest go first.</summary>
    public const int MaxRetained = 32;

    /// <summary>The kept events of daemon parts (retain), by "&lt;plugin&gt;\x00&lt;machine&gt;\x00&lt;topic&gt;", in
    /// the order they were kept, with the version of the plugin that sent each. The relay keeps them (Put when a daemon
    /// part asks, Delete when its plugin is removed, disabled or replaced).</summary>
    public sealed class Retained
    {
        readonly List<string> keys = [];
        readonly Dictionary<string, (json.RawMessage Event, string Hash)> events = new(StringComparer.Ordinal);

        /// <summary>Keeps event, the newest of topic of the plugin on the working server machine, sent by the version
        /// hash of the plugin: last, in place of the one kept before. Of the plugin on that working server, the oldest
        /// beyond MaxRetained are dropped.</summary>
        public void Put(string plugin, string machine, string topic, json.RawMessage @event, string hash)
        {
            string key = plugin + "\0" + machine + "\0" + topic;
            keys.RemoveAll(k => k == key);
            keys.Add(key);
            events[key] = (@event, hash);
            string prefix = plugin + "\0" + machine + "\0";
            int drop = keys.Count(k => k.StartsWith(prefix, StringComparison.Ordinal)) - MaxRetained;
            Delete((k, _) =>
            {
                if (drop > 0 && k.StartsWith(prefix, StringComparison.Ordinal))
                {
                    drop--;
                    return true;
                }
                return false;
            });
        }

        /// <summary>Forgets the kept events for which drop says so (given each key and the version that sent it), in
        /// their order.</summary>
        public void Delete(Func<string, string, bool> drop)
        {
            var kept = new List<string>(keys.Count);
            foreach (string k in keys)
            {
                if (drop(k, events[k].Hash))
                {
                    events.Remove(k);
                    continue;
                }
                kept.Add(k);
            }
            keys.Clear();
            keys.AddRange(kept);
        }

        /// <summary>The kept events, in JSON: snapshot.pluginEvents (an empty list when there are none).</summary>
        public json.RawMessage Events()
        {
            var output = new List<json.RawMessage>(keys.Count);
            foreach (string k in keys)
            {
                output.Add(events[k].Event);
            }
            try
            {
                return new json.RawMessage(json.Marshal(output));
            }
            catch (json.Error)
            {
                // Go's json.Marshal gives nothing for an event that is not JSON: written as null.
                return json.RawMessage.Of("null");
            }
        }
    }
}
