// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The checks of a plugin's gasho-plugin.json (CheckManifest), the plugin API this Gasho server serves, and the values of
// settings: go/internal/plugins/manifest.go.

namespace Gasho.Hub.Plugins;

using Gasho.Hub.Catalog;
using Gasho.Hub.Json;

public static partial class plugins
{
    /// <summary>The major of the plugin API this Gasho server serves: plugins written for 1.0 ... 1.APIMinor.</summary>
    public const int APIMajor = 1;

    /// <summary>The minor of the plugin API this Gasho server serves.</summary>
    public const int APIMinor = 30;

    /// <summary>The plugin API this Gasho server serves.</summary>
    public const string API = "1.30";

    static readonly string[] permissions =
    [
        "session.input",
        "session.launch",
        "session.remove",
        "worktree.remove",
        "session.notification",
        // terminal opens the pty terminal of a session's folder in the web part (4rtofl/Gasho.Epic#84).
        "terminal",
    ];

    /// <summary>The names a theme (P16) may set.</summary>
    static readonly string[] themeNames =
    [
        "background", "foreground", "card", "card-foreground", "popover", "popover-foreground", "surface",
        "surface-raised", "surface-hover", "primary", "primary-foreground", "secondary", "secondary-foreground", "muted",
        "muted-foreground", "accent", "accent-foreground", "destructive", "border", "border-hover", "input", "ring",
        "sidebar", "sidebar-foreground", "sidebar-primary", "sidebar-primary-foreground", "sidebar-accent",
        "sidebar-accent-foreground", "sidebar-border", "sidebar-ring", "chart-1", "chart-2", "chart-3", "chart-4",
        "chart-5", "neutral-50", "neutral-100", "neutral-200", "neutral-300", "neutral-400", "neutral-500",
        "neutral-600", "neutral-700", "neutral-800", "neutral-900", "neutral-950", "radius",
    ];

    /// <summary>The plugin API that brought themes.</summary>
    const int themeAPIMinor = 6;

    /// <summary>The plugin API that brought the permission terminal.</summary>
    const int terminalAPIMinor = 22;

    const int themeValueMax = 64;

    /// <summary>How long a method of a daemon part may take when its manifest does not say.</summary>
    public const int DefaultTimeoutSeconds = 15;

    /// <summary>The longest a method may take.</summary>
    public const double MaxTimeoutSeconds = 120.0;

    /// <summary>`^[a-z][a-z0-9-]{1,31}$`.</summary>
    public static bool IsID(string s) => catalog.IsID(s);

    /// <summary>`^\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?$`.</summary>
    public static bool IsPluginVersion(string s) => catalog.IsVersion(s);

    static bool isDigits(string s)
    {
        if (s == "")
        {
            return false;
        }
        foreach (char c in s)
        {
            if (c is < '0' or > '9')
            {
                return false;
            }
        }
        return true;
    }

    static long parseOr(string s) => strconv.ParseInt(s) ?? long.MaxValue;

    /// <summary>`^(\d+)\.(\d+)$`.</summary>
    static (long Major, long Minor)? apiOf(string api)
    {
        var (a, b, ok) = strings.Cut(api, ".");
        if (!ok || !isDigits(a) || !isDigits(b))
        {
            return null;
        }
        return (parseOr(a), parseOr(b));
    }

    /// <summary>`^[A-Za-z][\w-]{0,63}$`.</summary>
    static bool isKey(string s)
    {
        if (s == "" || s.Length > 64)
        {
            return false;
        }
        static bool alpha(char c) => c is >= 'a' and <= 'z' or >= 'A' and <= 'Z';
        if (!alpha(s[0]))
        {
            return false;
        }
        for (int i = 1; i < s.Length; i++)
        {
            char c = s[i];
            if (!alpha(c) && c is not (>= '0' and <= '9') && c != '_' && c != '-')
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>Why this Gasho server cannot run a plugin written for the plugin API api ("" when it can).</summary>
    public static string APIProblem(object? api)
    {
        string s = asString(api) ?? "";
        if (apiOf(s) is not { } v)
        {
            return "api は 1.0 の形で書いてください。";
        }
        if (v.Major != APIMajor || v.Minor > APIMinor)
        {
            return $"このプラグインはプラグインの API {s} が要りますが、この Gasho は {API} までです。";
        }
        return "";
    }

    /// <summary>Orders two plugin versions ("1.2.0", "1.2.0-beta.1").</summary>
    public static int CompareVersions(string a, string b)
    {
        static (double[] Nums, string Pre) parse(string v)
        {
            var nums = new double[3];
            int i = 0;
            for (int k = 0; k < 3; k++)
            {
                int start = i;
                while (i < v.Length && v[i] is >= '0' and <= '9')
                {
                    i++;
                }
                if (i == start || (k < 2 && (i >= v.Length || v[i] != '.')))
                {
                    return (new double[3], "");
                }
                double n = double.Parse(v.AsSpan(start, i - start), System.Globalization.CultureInfo.InvariantCulture);
                nums[k] = double.IsInfinity(n) ? double.MaxValue : n;
                if (k < 2)
                {
                    i++;
                }
            }
            string pre = "";
            if (v[i..].StartsWith('-'))
            {
                string rest = v[(i + 1)..];
                int end = 0;
                while (end < rest.Length && rest[end] is >= 'a' and <= 'z' or >= 'A' and <= 'Z' or >= '0' and <= '9' or '.' or '-')
                {
                    end++;
                }
                pre = rest[..end];
            }
            return (nums, pre);
        }
        var (x, xp) = parse(a);
        var (y, yp) = parse(b);
        for (int i = 0; i < 3; i++)
        {
            if (x[i] != y[i])
            {
                return x[i] < y[i] ? -1 : 1;
            }
        }
        // A pre-release comes before its release.
        if (xp == yp)
        {
            return 0;
        }
        if (xp == "")
        {
            return 1;
        }
        if (yp == "")
        {
            return -1;
        }
        return string.CompareOrdinal(xp, yp) < 0 ? -1 : 1;
    }

    /// <summary>A file of the plugin, relative to its folder ("web.js", "assets/x.js"): never one outside it; null for
    /// one that is not.</summary>
    public static string? SafeRelative(object? p)
    {
        if (asString(p) is not { } s || s == "" || jsLen(s) > 300 || strings.ContainsAny(s, "\0\\"))
        {
            return null;
        }
        foreach (string part in s.Split('/'))
        {
            if (part is "" or "." or "..")
            {
                return null;
            }
        }
        return s;
    }

    /// <summary>`typeof v === "string" &amp;&amp; v.trim().length &gt; 0 &amp;&amp; v.length &lt;= max`.</summary>
    static bool isText(object? v, bool present, int max) => present && asString(v) is { } s && jsTrim(s) != "" && jsLen(s) <= max;

    static string settingError(string key, object? specV)
    {
        string w = "settings." + key;
        if (asObject(specV) is not { } spec)
        {
            return w + " が正しくありません。";
        }
        var (label, hasLabel) = spec.Get("label");
        if (!isText(label, hasLabel, 80))
        {
            return w + ".label を80文字までで書いてください。";
        }
        var (description, hasDescription) = spec.Get("description");
        if (hasDescription && (asString(description) is not { } ds || jsLen(ds) > 300))
        {
            return w + ".description は300文字までです。";
        }
        if (asString(spec.Get("scope").Value) is not ("browser" or "server"))
        {
            return w + ".scope は browser か server です。";
        }
        var (d, hasDefault) = spec.Get("default");
        switch (asString(spec.Get("type").Value) ?? "")
        {
            case "boolean":
                if (hasDefault && d is not bool)
                {
                    return w + ".default は true か false です。";
                }
                return "";
            case "number":
                foreach (string k in (string[])["default", "min", "max", "step"])
                {
                    // asNumber has no infinity (nor NaN) for a number.
                    var (v, ok) = spec.Get(k);
                    if (ok && asNumber(v) is null)
                    {
                        return $"{w}.{k} は数です。";
                    }
                }
                return "";
            case "string":
                {
                    var (m, ok) = spec.Get("maxLength");
                    if (ok && (asNumber(m) is not { } n || n != Math.Truncate(n) || n < 1))
                    {
                        return w + ".maxLength は1以上の整数です。";
                    }
                    if (hasDefault && d is not string)
                    {
                        return w + ".default は文字列です。";
                    }
                    return "";
                }
            case "select":
                {
                    if (spec.Get("options").Value is not List<object?> { Count: > 0 } options)
                    {
                        return w + ".options に選択肢を並べてください。";
                    }
                    foreach (object? o in options)
                    {
                        var (label2, hasLabel2) = get(o, "label");
                        if (get(o, "value").Value is not string || !isText(label2, hasLabel2, 80))
                        {
                            return w + ".options が正しくありません。";
                        }
                    }
                    if (hasDefault && !options.Exists(o => get(o, "value") is (var v, true) && equal(v, d)))
                    {
                        return w + ".default は options のどれかです。";
                    }
                    return "";
                }
        }
        return w + ".type は boolean、number、string、select のどれかです。";
    }

    /// <summary>What is wrong with a theme (P16) of a plugin written for the plugin API api ("" when nothing is).
    /// </summary>
    static string themeError(object? themeV, string api)
    {
        if (apiOf(api) is not { } v || v.Minor < themeAPIMinor)
        {
            return $"theme を使うには、api を 1.{themeAPIMinor} 以上にしてください。";
        }
        if (asObject(themeV) is not { } theme || theme.Len() == 0)
        {
            return "theme に、名前と値を1つ以上書いてください。";
        }
        foreach (string key in theme.keys)
        {
            if (!themeNames.Contains(key))
            {
                return $"theme に {jsSlice(key, 40)} という名前はありません。";
            }
            // One CSS value: it cannot end the declaration, or the rule, it is put in.
            object? value = theme.values[key];
            string s = asString(value) ?? "";
            if (!isText(value, true, themeValueMax) || strings.ContainsAny(s, ";{}"))
            {
                return $"theme.{key} は、; {{ }} を含まない{themeValueMax}文字までの値にしてください。";
            }
        }
        return "";
    }

    /// <summary>Checks a plugin's gasho-plugin.json (raw, as Decode reads it): its fields, the plugin API it needs, and
    /// that the files it names are among files (paths relative to its folder). folder is the name of its folder, which
    /// must be its id ("" to not check it). It gives the manifest, or throws what is wrong with it.</summary>
    public static Object CheckManifest(object? raw, string folder, Dictionary<string, bool> files)
    {
        if (asObject(raw) is not { } r)
        {
            throw errors.New("gasho-plugin.json が JSON のオブジェクトではありません。");
        }
        if (asString(r.Get("id").Value) is not { } id || !IsID(id))
        {
            throw errors.New("id は、英小文字で始まり、英小文字・数字・- からなる2〜32文字にしてください。");
        }
        if (folder != "" && folder != id)
        {
            throw errors.New($"フォルダーの名前（{folder}）と id（{id}）が違います。");
        }
        var (name, hasName) = r.Get("name");
        if (!isText(name, hasName, 40))
        {
            throw errors.New("name を40文字までで書いてください。");
        }
        if (asString(r.Get("version").Value) is not { } version || !IsPluginVersion(version))
        {
            throw errors.New("version は 1.2.0 の形で書いてください。");
        }
        var (description, hasDescription) = r.Get("description");
        if (hasDescription && (asString(description) is not { } d || jsLen(d) > 300))
        {
            throw errors.New("description は300文字までです。");
        }
        // Which genres there are is up to the catalog: any id of the right form is kept.
        var (genre, hasGenre) = r.Get("genre");
        if (hasGenre && (asString(genre) is not { } g || !IsID(g)))
        {
            throw errors.New("genre は、英小文字で始まり、英小文字・数字・- からなる2〜32文字のジャンルの ID にしてください。");
        }
        object? apiV = r.Get("api").Value;
        string wrong = APIProblem(apiV);
        if (wrong != "")
        {
            throw errors.New(wrong);
        }
        string api = asString(apiV) ?? "";
        var m = NewObject();
        m.Set("id", id);
        m.Set("name", jsTrim(asString(name) ?? ""));
        m.Set("version", version);
        m.Set("api", api);
        if (jsTrim(asString(description) ?? "") is { Length: > 0 } trimmed)
        {
            m.Set("description", trimmed);
        }
        if (hasGenre)
        {
            m.Set("genre", genre);
        }
        string fileOf(object? v, string what)
        {
            if (SafeRelative(v) is not { } rel)
            {
                throw errors.New($"{what} のファイルの指定が正しくありません。");
            }
            if (!files.GetValueOrDefault(rel))
            {
                throw errors.New($"{what} のファイル（{rel}）がありません。ビルドしましたか。");
            }
            return rel;
        }
        if (r.Get("web") is (var webV, true))
        {
            if (asObject(webV) is not { } web)
            {
                throw errors.New("web が正しくありません。");
            }
            var w = NewObject();
            w.Set("js", fileOf(web.Get("js").Value, "web.js"));
            if (web.Get("css") is (var css, true))
            {
                w.Set("css", fileOf(css, "web.css"));
            }
            m.Set("web", w);
        }
        if (r.Get("daemon") is (var daemonV, true))
        {
            if (asObject(daemonV) is not { } daemon)
            {
                throw errors.New("daemon が正しくありません。");
            }
            string rel = fileOf(daemon.Get("js").Value, "daemon.js");
            var dm = NewObject();
            dm.Set("js", rel);
            m.Set("daemon", dm);
        }
        if (r.Get("theme") is (var themeV, true))
        {
            string bad = themeError(themeV, api);
            if (bad != "")
            {
                throw errors.New(bad);
            }
            var theme = asObject(themeV)!;
            var t = NewObject();
            foreach (string k in theme.keys)
            {
                t.Set(k, jsTrim(asString(theme.values[k]) ?? ""));
            }
            m.Set("theme", t);
        }
        if (!m.Has("web") && !m.Has("daemon") && !m.Has("theme"))
        {
            throw errors.New("web・daemon・theme のどれかは要ります。");
        }
        if (r.Get("methods") is (var methodsV, true))
        {
            if (asObject(methodsV) is not { } methods)
            {
                throw errors.New("methods が正しくありません。");
            }
            var output = NewObject();
            foreach (string key in methods.keys)
            {
                object? spec = methods.values[key];
                if (!isKey(key))
                {
                    throw errors.New($"methods の名前（{key}）が正しくありません。");
                }
                string kind = asString(get(spec, "kind").Value) ?? "";
                if (kind is not ("read" or "write"))
                {
                    throw errors.New($"methods.{key}.kind は read か write です。");
                }
                var (t, hasT) = get(spec, "timeoutSeconds");
                double? n = asNumber(t);
                if (hasT && (n is not { } secs || !(secs > 0 && secs <= MaxTimeoutSeconds)))
                {
                    throw errors.New($"methods.{key}.timeoutSeconds は {jsNumber(MaxTimeoutSeconds)} までの秒数です。");
                }
                // A whole number of seconds, at least 1: a manifest may say 1.5 or 0.5, and what goes to gasho-daemon is
                // whole.
                var s = NewObject();
                s.Set("kind", kind);
                if (hasT)
                {
                    s.Set("timeoutSeconds", new json.Number(strconv.Itoa(Math.Max((long)Math.Floor(n!.Value + 0.5), 1))));
                }
                output.Set(key, s);
            }
            if (output.Len() > 0 && !m.Has("daemon"))
            {
                throw errors.New("methods があるのに daemon がありません。");
            }
            m.Set("methods", output);
        }
        if (r.Get("permissions") is (var permsV, true))
        {
            var list = permsV as List<object?>;
            if (list is null || !list.TrueForAll(x => asString(x) is { } s && permissions.Contains(s)))
            {
                throw errors.New("permissions に使えるのは session.input、session.launch、session.remove、worktree.remove、session.notification、terminal です。");
            }
            if (list.Contains("terminal") && (apiOf(api) is not { } v || v.Minor < terminalAPIMinor))
            {
                throw errors.New($"permissions の terminal を使うには、api を 1.{terminalAPIMinor} 以上にしてください。");
            }
            var seen = new List<object?>();
            foreach (object? p in list)
            {
                if (!seen.Contains(p))
                {
                    seen.Add(p);
                }
            }
            m.Set("permissions", seen);
        }
        if (r.Get("settings") is (var settingsV, true))
        {
            if (asObject(settingsV) is not { } settings)
            {
                throw errors.New("settings が正しくありません。");
            }
            foreach (string key in settings.keys)
            {
                if (!isKey(key))
                {
                    throw errors.New($"settings の名前（{key}）が正しくありません。");
                }
                string bad = settingError(key, settings.values[key]);
                if (bad != "")
                {
                    throw errors.New(bad);
                }
            }
            m.Set("settings", settings);
        }
        return m;
    }

    /// <summary>The value a setting has: value when it fits the spec, otherwise its default (Ok false when there is
    /// neither).</summary>
    public static (object? Value, bool Ok) SettingValue(object? spec, object? value, bool present)
    {
        if (SettingProblem(spec, value, present) == "")
        {
            return (value, present);
        }
        return get(spec, "default");
    }

    /// <summary>Why value does not fit a setting ("" when it does). present is false for no value at all.</summary>
    public static string SettingProblem(object? spec, object? value, bool present)
    {
        double? n(string k) => asNumber(get(spec, k).Value);
        switch (asString(get(spec, "type").Value) ?? "")
        {
            case "boolean":
                if (!present || value is not bool)
                {
                    return "true か false を選んでください。";
                }
                break;
            case "number":
                {
                    if (!present || asNumber(value) is not { } v)
                    {
                        return "数を入れてください。";
                    }
                    if (n("min") is { } min && v < min)
                    {
                        return jsNumber(min) + " 以上にしてください。";
                    }
                    if (n("max") is { } max && v > max)
                    {
                        return jsNumber(max) + " 以下にしてください。";
                    }
                    break;
                }
            case "string":
                {
                    if (!present || asString(value) is not { } v)
                    {
                        return "文字を入れてください。";
                    }
                    double m = n("maxLength") ?? 10_000;
                    if (jsLen(v) > m)
                    {
                        return jsNumber(m) + "文字までです。";
                    }
                    break;
                }
            case "select":
                {
                    var options = get(spec, "options").Value as List<object?>;
                    if (!present || options is null || !options.Exists(o => get(o, "value") is (var v, true) && equal(v, value)))
                    {
                        return "選択肢から選んでください。";
                    }
                    break;
                }
        }
        return "";
    }

    /// <summary>Whether a manifest (as CheckManifest made it) asks for the permission p.</summary>
    public static bool HasPermission(Object? m, string p) => m?.Get("permissions").Value is List<object?> l && l.Contains(p);
}
