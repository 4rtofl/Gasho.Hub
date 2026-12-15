// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package beta is the Beta features of Gasho (4rtofl/Gasho.Epic#262): the list of them (features.json, the one place
// they are defined), the On/Off the person chose for each (hub.db, beta_features: the same on every device), and
// whether each is enabled, as the Gasho server decides it and tells the screens and the gasho-daemons (package relay,
// docs/beta-features.md).
//
// A feature is enabled only on the Beta channel, when it is On (its default while the person has not chosen), and when
// every part it requires is there: the part is at least the version the list asks for, and says it knows the feature's
// id. The screen (web) is judged page by page, with what each page said; gasho-daemon, over every gasho-daemon
// connected (and one at least must be).
//
// The choices of ids the list does not have are kept: a newer or an older Gasho server, run on the same hub.db, may
// have them.
//
// go/internal/beta/beta.go and state.go. features.json is Go's own (go/internal/beta/features.json), put in the binary
// as it is built (GashoHub.csproj); there is no copy of it here. Its types write themselves as JSON (json.Marshaler) in
// the order and with the omitempty of Go's struct tags.

namespace Gasho.Hub.Beta;

using Gasho.Hub.Db;
using Gasho.Hub.Json;

public static partial class beta
{
    /// <summary>The part of Gasho that is the screen.</summary>
    public const string Web = "web";

    /// <summary>The part of Gasho that is gasho-daemon.</summary>
    public const string Daemon = "daemon";

    /// <summary>The parts, in the order the missing ones are told.</summary>
    public static readonly List<string> Parts = [Web, Daemon];

    /// <summary>A feature on trial (the label beta of 4rtofl/Gasho.Epic#263).</summary>
    public const string Trial = "trial";

    /// <summary>A feature on trial again (the label beta:iterate).</summary>
    public const string Iterate = "iterate";

    /// <summary>A concluded feature that became part of Gasho (beta:ga).</summary>
    public const string GA = "ga";

    /// <summary>A concluded feature that became a plugin (beta:plugin).</summary>
    public const string Plugin = "plugin";

    /// <summary>A concluded feature that was dropped (beta:drop).</summary>
    public const string Drop = "drop";

    /// <summary>The Beta channel (4rtofl/Gasho.Epic#261): Beta features are enabled on it only.</summary>
    public const string ChannelBeta = "beta";

    /// <summary>The Stable channel.</summary>
    public const string ChannelStable = "stable";

    /// <summary>Why a part is missing: older than the version needed, or it did not say its version.</summary>
    public const string TooOld = "version";

    /// <summary>Why a part is missing: new enough, but it does not say it knows the feature.</summary>
    public const string Undeclared = "undeclared";

    /// <summary>Why a part is missing: no gasho-daemon is connected.</summary>
    public const string Offline = "offline";

    /// <summary>A Beta feature on trial.</summary>
    public record struct Feature : json.Marshaler
    {
        /// <summary>Its id (json: id).</summary>
        public string ID { get; set; }

        /// <summary>Its name (json: name).</summary>
        public string Name { get; set; }

        /// <summary>What it does (json: description).</summary>
        public string Description { get; set; }

        /// <summary>The Issue of Gasho.Epic it came from ("4rtofl/Gasho.Epic#262").</summary>
        public string Epic { get; set; }

        /// <summary>The Issue where it is judged: absent ("") until 4rtofl/Gasho.Epic#263's flow makes it.</summary>
        public string Judge { get; set; }

        /// <summary>Trial or Iterate (json: status).</summary>
        public string Status { get; set; }

        /// <summary>Whether it is On while the person has not chosen.</summary>
        public bool Default { get; set; }

        /// <summary>The least version of each part it needs (Web, Daemon); a part not there is not needed.</summary>
        public Dictionary<string, string> Requires { get; set; }

        internal readonly void fields(writer w) => w
            .Field("id", ID).Field("name", Name).Field("description", Description).Field("epic", Epic)
            .Omit("judge", Judge).Field("status", Status).Field("default", Default).Field("requires", Requires);

        public readonly byte[] MarshalJSON()
        {
            var w = new writer();
            fields(w);
            return w.End();
        }
    }

    /// <summary>A Beta feature whose trial is over: what became of it, and why.</summary>
    public record struct Concluded : json.Marshaler
    {
        /// <summary>Its id (json: id).</summary>
        public string ID { get; set; }

        /// <summary>Its name (json: name).</summary>
        public string Name { get; set; }

        /// <summary>What it did (json: description).</summary>
        public string Description { get; set; }

        /// <summary>The Issue of Gasho.Epic it came from.</summary>
        public string Epic { get; set; }

        /// <summary>The Issue where it was judged ("" for none).</summary>
        public string Judge { get; set; }

        /// <summary>GA, Plugin or Drop.</summary>
        public string Result { get; set; }

        /// <summary>Why.</summary>
        public string Reason { get; set; }

        /// <summary>The id of the plugin it became (Result Plugin); "" for none.</summary>
        public string Plugin { get; set; }

        public readonly byte[] MarshalJSON() => new writer()
            .Field("id", ID).Field("name", Name).Field("description", Description).Field("epic", Epic)
            .Omit("judge", Judge).Field("result", Result).Field("reason", Reason).Omit("plugin", Plugin).End();
    }

    /// <summary>The list of features.json.</summary>
    public record struct List : json.Marshaler
    {
        /// <summary>The features on trial.</summary>
        public List<Feature> Features { get; set; }

        /// <summary>The features whose trial is over.</summary>
        public List<Concluded> Concluded { get; set; }

        /// <summary>The feature on trial with this id; null for none.</summary>
        public readonly Feature? Find(string id)
        {
            foreach (var f in Features ?? [])
            {
                if (f.ID == id)
                {
                    return f;
                }
            }
            return null;
        }

        /// <summary>The features of l as they are in s.</summary>
        public readonly Info States(Situation s)
        {
            var info = new Info { Channel = s.Channel, Features = new List<State>(Features?.Count ?? 0), Concluded = Concluded };
            foreach (var f in Features ?? [])
            {
                var st = new State { Feature = f, On = f.Default, Missing = missing(f, s) };
                if (s.Choices is not null && s.Choices.TryGetValue(f.ID, out bool on))
                {
                    (st.On, st.Chosen) = (on, true);
                }
                st.Enabled = s.Channel == ChannelBeta && st.On && st.Missing.Count == 0;
                info.Features.Add(st);
            }
            return info;
        }

        /// <summary>The ids of the features enabled in s.</summary>
        public readonly List<string> Enabled(Situation s)
        {
            var output = new List<string>();
            foreach (var st in States(s).Features)
            {
                if (st.Enabled)
                {
                    output.Add(st.Feature.ID);
                }
            }
            return output;
        }

        public readonly byte[] MarshalJSON() => new writer().Field("features", Features).Field("concluded", Concluded).End();
    }

    /// <summary>The list this Gasho server was built with (features.json).</summary>
    public static List Defined { get; } = mustParse(features());

    /// <summary>features.json, as GashoHub.csproj puts it in the binary.</summary>
    static byte[] features()
    {
        using var stream = typeof(beta).Assembly.GetManifestResourceStream("Gasho.Hub.Beta.features.json") ??
            throw new InvalidOperationException("beta: features.json is not in the binary");
        var output = new MemoryStream();
        stream.CopyTo(output);
        return output.ToArray();
    }

    static List mustParse(byte[] data)
    {
        try
        {
            return Parse(data);
        }
        catch (GoError e)
        {
            // Go panics: the list it was built with is not right.
            throw new InvalidOperationException("beta: features.json: " + e.Message, e);
        }
    }

    /// <summary>Whether s may be the id of a feature: a-z first, then a-z, 0-9 and -, up to 64.</summary>
    public static bool IsID(string s)
    {
        if (s.Length is < 1 or > 64 || s[0] is < 'a' or > 'z')
        {
            return false;
        }
        foreach (char c in s.AsSpan(1))
        {
            if (!(c is >= 'a' and <= 'z' or >= '0' and <= '9' || c == '-'))
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#[1-9][0-9]*$: an Issue (owner/repo#number).</summary>
    static bool isIssue(string s)
    {
        static bool name(ReadOnlySpan<char> s)
        {
            if (s.IsEmpty)
            {
                return false;
            }
            foreach (char c in s)
            {
                if (!(c is >= 'A' and <= 'Z' or >= 'a' and <= 'z' or >= '0' and <= '9' || c is '_' or '.' or '-'))
                {
                    return false;
                }
            }
            return true;
        }
        int slash = s.IndexOf('/');
        int hash = s.IndexOf('#');
        if (slash < 0 || hash < slash)
        {
            return false;
        }
        var number = s.AsSpan(hash + 1);
        return name(s.AsSpan(0, slash)) && name(s.AsSpan(slash + 1, hash - slash - 1)) &&
            number.Length > 0 && number[0] is >= '1' and <= '9' && !number.ContainsAnyExceptInRange('0', '9');
    }

    /// <summary>^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$.</summary>
    static bool isVersion(string s)
    {
        var parts = s.Split('.');
        if (parts.Length != 3)
        {
            return false;
        }
        foreach (var p in parts)
        {
            if (p.Length == 0 || p.AsSpan().ContainsAnyExceptInRange('0', '9') || (p.Length > 1 && p[0] == '0'))
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>Reads a list, and refuses one that is not right: unknown fields, an id twice (on trial or concluded), a
    /// state, result, part or version it does not know.</summary>
    public static List Parse(byte[] data)
    {
        var l = new decoder(data).List();
        var seen = new HashSet<string>(StringComparer.Ordinal);
        void common(string id, string name, string description, string epic, string judge)
        {
            if (!IsID(id))
            {
                throw new GoError($"id {quote(id)}: a-z で始め、a-z・0-9・- の 64 文字まで");
            }
            if (seen.Contains(id))
            {
                throw new GoError($"id {quote(id)} が 2 つある");
            }
            if (strings.TrimSpace(name) == "" || strings.TrimSpace(description) == "")
            {
                throw new GoError($"{id}: name と description が要る");
            }
            if (!isIssue(epic))
            {
                throw new GoError($"{id}: epic {quote(epic)} は owner/repo#番号 の形");
            }
            if (judge != "" && !isIssue(judge))
            {
                throw new GoError($"{id}: judge {quote(judge)} は owner/repo#番号 の形");
            }
            seen.Add(id);
        }
        for (int i = 0; i < (l.Features?.Count ?? 0); i++)
        {
            var f = l.Features![i];
            if (f.Requires is null)
            {
                f.Requires = new Dictionary<string, string>(StringComparer.Ordinal);
                l.Features[i] = f;
            }
            common(f.ID, f.Name, f.Description, f.Epic, f.Judge);
            if (f.Status != Trial && f.Status != Iterate)
            {
                throw new GoError($"{f.ID}: status {quote(f.Status)} は trial か iterate");
            }
            // Go ranges over the map in no order: the first part refused is any of them.
            foreach (var (part, v) in f.Requires)
            {
                if (!Parts.Contains(part))
                {
                    throw new GoError($"{f.ID}: 部品 {quote(part)} は web か daemon");
                }
                if (!isVersion(v))
                {
                    throw new GoError($"{f.ID}: {part} の版 {quote(v)} は x.y.z の形");
                }
            }
        }
        foreach (var c in l.Concluded ?? [])
        {
            common(c.ID, c.Name, c.Description, c.Epic, c.Judge);
            if (c.Result != GA && c.Result != Plugin && c.Result != Drop)
            {
                throw new GoError($"{c.ID}: result {quote(c.Result)} は ga・plugin・drop");
            }
            if (strings.TrimSpace(c.Reason) == "")
            {
                throw new GoError($"{c.ID}: reason が要る");
            }
            if ((c.Result == Plugin) != (c.Plugin != ""))
            {
                throw new GoError($"{c.ID}: plugin は result が plugin のときだけ、必ず書く");
            }
        }
        l.Features ??= [];
        l.Concluded ??= [];
        return l;
    }

    /// <summary>Whether version (x.y.z; anything after a - or a + is not looked at) is want or newer. A version that is
    /// not x.y.z is not.</summary>
    public static bool AtLeast(string version, string want)
    {
        if (numbers(version) is not { } a || numbers(want) is not { } b)
        {
            return false;
        }
        for (int i = 0; i < 3; i++)
        {
            if (a[i] != b[i])
            {
                return a[i] > b[i];
            }
        }
        return true;
    }

    static ulong[]? numbers(string? v)
    {
        v ??= "";
        int cut = v.AsSpan().IndexOfAny('-', '+');
        if (cut >= 0)
        {
            v = v[..cut];
        }
        var parts = v.Split('.');
        if (parts.Length != 3)
        {
            return null;
        }
        var output = new ulong[3];
        for (int i = 0; i < 3; i++)
        {
            if (strconv.ParseUint(parts[i], 64) is not { } n || parts[i].AsSpan().ContainsAnyExceptInRange('0', '9'))
            {
                return null;
            }
            output[i] = n;
        }
        return output;
    }

    /// <summary>The On/Off the person chose, by id: those of ids the list does not have too.</summary>
    public static Dictionary<string, bool> Choices(db.DB ctx)
    {
        var rows = db.Select(ctx, "SELECT id, choice FROM beta_features", r => (ID: r.Str("id"), Choice: r.Long("choice")));
        var output = new Dictionary<string, bool>(rows.Count, StringComparer.Ordinal);
        foreach (var (id, choice) in rows)
        {
            output[id] = choice != 0;
        }
        return output;
    }

    /// <summary>Keeps the On/Off chosen for id; null forgets it (back to the default).</summary>
    public static void Choose(db.DB ctx, string id, bool? on)
    {
        if (on is not { } v)
        {
            db.Exec(ctx, "DELETE FROM beta_features WHERE id = ?", id);
            return;
        }
        db.Exec(ctx, "INSERT INTO beta_features (id, choice) VALUES (?, ?) ON CONFLICT(id) DO UPDATE SET choice = excluded.choice", id, v ? 1L : 0L);
    }

    /// <summary>What a part (a page of the screen, a gasho-daemon) said of itself.</summary>
    public record struct Part
    {
        /// <summary>Its version ("" when it did not say).</summary>
        public string Version { get; set; }

        /// <summary>The ids of the Beta features it knows; null when it did not say any (an older part).</summary>
        public List<string>? Features { get; set; }
    }

    /// <summary>A connected gasho-daemon.</summary>
    public record struct DaemonPart
    {
        /// <summary>What it said of itself (embedded in Go: its fields are promoted).</summary>
        public Part Part { get; set; }

        /// <summary>The working server's id.</summary>
        public string Machine { get; set; }

        /// <summary>The working server's name.</summary>
        public string Name { get; set; }
    }

    /// <summary>What whether a feature is enabled depends on.</summary>
    public record struct Situation
    {
        /// <summary>The release channel (ChannelBeta, ChannelStable).</summary>
        public string Channel { get; set; }

        /// <summary>The On/Off the person chose, by id.</summary>
        public Dictionary<string, bool> Choices { get; set; }

        /// <summary>The page it is decided for; null decides it without the screen (for the gasho-daemons).</summary>
        public Part? Web { get; set; }

        /// <summary>The gasho-daemons connected.</summary>
        public List<DaemonPart> Daemons { get; set; }
    }

    /// <summary>A part a feature lacks.</summary>
    public record struct Missing : json.Marshaler
    {
        /// <summary>The part (Web, Daemon).</summary>
        public string Part { get; set; }

        /// <summary>The version it needs.</summary>
        public string Need { get; set; }

        /// <summary>Why it is missing (TooOld, Undeclared, Offline).</summary>
        public string Reason { get; set; }

        /// <summary>The version it has, when it said one.</summary>
        public string Have { get; set; }

        /// <summary>The working server whose gasho-daemon it is.</summary>
        public string Machine { get; set; }

        /// <summary>The name of the working server whose gasho-daemon it is.</summary>
        public string Name { get; set; }

        public readonly byte[] MarshalJSON() => new writer()
            .Field("part", Part).Field("need", Need).Field("reason", Reason)
            .Omit("have", Have).Omit("machine", Machine).Omit("name", Name).End();
    }

    /// <summary>A feature on trial as it is now.</summary>
    public record struct State : json.Marshaler
    {
        /// <summary>The feature (embedded in Go: its fields are promoted, and written in the same JSON object).</summary>
        public Feature Feature { get; set; }

        /// <summary>The person's choice, else the default.</summary>
        public bool On { get; set; }

        /// <summary>Whether the person chose.</summary>
        public bool Chosen { get; set; }

        /// <summary>On the Beta channel, On, and nothing Missing.</summary>
        public bool Enabled { get; set; }

        /// <summary>The parts it lacks.</summary>
        public List<Missing> Missing { get; set; }

        public readonly byte[] MarshalJSON()
        {
            var w = new writer();
            Feature.fields(w);
            return w.Field("on", On).Field("chosen", Chosen).Field("enabled", Enabled).Field("missing", Missing).End();
        }
    }

    /// <summary>What the screens are told.</summary>
    public record struct Info : json.Marshaler
    {
        /// <summary>The release channel.</summary>
        public string Channel { get; set; }

        /// <summary>The features on trial, as they are.</summary>
        public List<State> Features { get; set; }

        /// <summary>The features whose trial is over.</summary>
        public List<Concluded> Concluded { get; set; }

        public readonly byte[] MarshalJSON() => new writer()
            .Field("channel", Channel).Field("features", Features).Field("concluded", Concluded).End();
    }

    static List<Missing> missing(Feature f, Situation s)
    {
        var output = new List<Missing>();
        void judge(string part, Part p, Missing m)
        {
            string need = f.Requires?.GetValueOrDefault(part) ?? "";
            (m.Part, m.Need, m.Have) = (part, need, p.Version);
            if (!AtLeast(p.Version ?? "", need))
            {
                m.Reason = TooOld;
            }
            else if (p.Features is null || !p.Features.Contains(f.ID))
            {
                m.Reason = Undeclared;
            }
            else
            {
                return;
            }
            output.Add(m);
        }
        foreach (var part in Parts)
        {
            if (f.Requires is null || !f.Requires.TryGetValue(part, out string? need))
            {
                continue;
            }
            switch (part)
            {
                case Web:
                    if (s.Web is { } web)
                    {
                        judge(Web, web, new Missing());
                    }
                    break;
                case Daemon:
                    if (s.Daemons is null || s.Daemons.Count == 0)
                    {
                        output.Add(new Missing { Part = Daemon, Need = need, Reason = Offline });
                    }
                    foreach (var d in s.Daemons ?? [])
                    {
                        judge(Daemon, d.Part, new Missing { Machine = d.Machine, Name = d.Name });
                    }
                    break;
            }
        }
        return output;
    }

    /// <summary>strconv.Quote (fmt's %q): Go's escapes, and what is not printable as \x, \u or \U.</summary>
    static string quote(string s)
    {
        var b = new System.Text.StringBuilder(s.Length + 2).Append('"');
        for (int i = 0; i < s.Length;)
        {
            int r = utf8.CodePoint(s, ref i);
            string q = r == '"' ? "\\\"" : r == '\'' ? "'" : strconv.QuoteRune(r);
            b.Append(r is '"' or '\'' ? q : q[1..^1]);
        }
        return b.Append('"').ToString();
    }

    /// <summary>Writes a JSON object in the order of a Go struct's fields, each value as encoding/json writes it.</summary>
    internal sealed class writer
    {
        readonly ByteWriter w = new(256);
        bool first = true;

        public writer() => w.Write((byte)'{');

        public writer Field(string key, object? value)
        {
            if (!first)
            {
                w.Write((byte)',');
            }
            first = false;
            w.Write(json.Stringify(key));
            w.Write((byte)':');
            w.Write(json.Stringify(value));
            return this;
        }

        /// <summary>A field with omitempty: left out when it is "".</summary>
        public writer Omit(string key, string? value) => string.IsNullOrEmpty(value) ? this : Field(key, value);

        public byte[] End()
        {
            w.Write((byte)'}');
            return w.ToArray();
        }
    }
}
