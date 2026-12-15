// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/plugins/manifest_test.go.

namespace Gasho.Hub.Tests.Plugins;

using Gasho.Hub.Json;
using Gasho.Hub.Plugins;
using static Gasho.Hub.Plugins.plugins;

public sealed class ManifestTests
{
    /// <summary>JSON as CheckManifest takes it.</summary>
    internal static object? value(string s) => Decode(utf8.Encode(s));

    internal static string text(object? v) => utf8.Decode(json.Marshal(v));

    static Dictionary<string, bool> files(params string[] names)
    {
        var output = new Dictionary<string, bool>(StringComparer.Ordinal);
        foreach (string n in names)
        {
            output[n] = true;
        }
        return output;
    }

    static string? error(Action f)
    {
        try
        {
            f();
            return null;
        }
        catch (GoError e)
        {
            return e.Message;
        }
    }

    [Fact]
    public void TestVersionsAreOrdered()
    {
        foreach (var (a, b, want) in new (string, string, int)[]
        {
            ("1.2.0", "1.10.0", -1), ("1.2.0-beta.1", "1.2.0", -1), ("1.2.0", "1.2.0", 0), ("1.2.0-a", "1.2.0-b", -1),
            // apps/hub/test/catalog.test.ts:111 (4rtofl/Gasho.Legacy 3cbef57).
            ("2.0.0", "1.99.99", 1), ("1.0.0", "1.0.0", 0), ("1.0.0-beta.1", "1.0.0", -1),
        })
        {
            Assert.True(CompareVersions(a, b) == want, $"{a} {b}: {CompareVersions(a, b)}");
        }
        Assert.True(IsPluginVersion("1.2.0-beta.1") && !IsPluginVersion("1.2"), "IsPluginVersion");
    }

    [Fact]
    public void TestAManifestIsChecked()
    {
        var fs = files("web.js", "gasho-plugin.json");
        string? err = error(() => CheckManifest(value("""{"id":"hello","name":" Hello ","version":"1.0.0","api":"1.0","web":{"js":"web.js"},"methods":{"x":{"kind":"read","timeoutSeconds":1.5}}}"""), "hello", fs));
        Assert.Equal("methods があるのに daemon がありません。", err);
        var ok = CheckManifest(value("""{"id":"hello","name":" Hello ","version":"1.0.0","api":"1.0","web":{"js":"web.js"}}"""), "hello", fs);
        Assert.Equal("""{"id":"hello","name":"Hello","version":"1.0.0","api":"1.0","web":{"js":"web.js"}}""", text(ok));
        err = error(() => CheckManifest(value("""{"id":"hello","name":"x","version":"1.0.0","api":"1.99","web":{"js":"web.js"}}"""), "", fs));
        Assert.Equal("このプラグインはプラグインの API 1.99 が要りますが、この Gasho は 1.30 までです。", err);
        Assert.Equal("1 以上にしてください。", SettingProblem(value("""{"type":"number","min":1}"""), value("0"), true));
    }

    // apps/hub/test/plugins.test.ts:109 (4rtofl/Gasho.Legacy 3cbef57).
    [Fact]
    public void TestSettingProblemChecksValuesAgainstTheirSettings()
    {
        var n = value("""{"type":"number","scope":"server","label":"n","min":0,"max":10}""");
        Assert.True(SettingProblem(n, value("5"), true) == "" && SettingProblem(n, value("11"), true).Contains("10 以下", StringComparison.Ordinal) &&
            SettingProblem(n, value("\"5\""), true).Contains('数', StringComparison.Ordinal), "number");
        var s = value("""{"type":"select","scope":"server","label":"s","options":[{"value":"a","label":"A"}]}""");
        Assert.True(SettingProblem(s, "a", true) == "" && SettingProblem(s, "b", true) != "" && SettingProblem(s, null, false) != "", "select");
        var (v, present) = SettingValue(n, null, false);
        Assert.True(!present && v is null, "no default");
        var d = value("""{"type":"string","scope":"server","label":"d","default":"x","maxLength":2}""");
        (v, present) = SettingValue(d, "long", true);
        Assert.True(present && v is "x", $"{v}");
    }

    /// <summary>plugins.test.ts's manifest.</summary>
    internal const string manifest = """
        {
        	"id": "hello", "name": "Hello", "version": "1.0.0", "api": "1.2",
        	"web": { "js": "web.js", "css": "web.css" },
        	"daemon": { "js": "daemon.js" },
        	"methods": { "greet": { "kind": "read" }, "save": { "kind": "write", "timeoutSeconds": 30 } },
        	"settings": {
        		"interval": { "type": "number", "scope": "server", "label": "間隔", "default": 60, "min": 0, "max": 3600 },
        		"compact": { "type": "boolean", "scope": "browser", "label": "詰めて出す" }
        	}
        }
        """;

    /// <summary>base with the keys of extra (null: the key left out).</summary>
    static Object with(string @base, string extra)
    {
        var b = (Object)value(@base)!;
        var output = NewObject();
        foreach (string k in b.keys)
        {
            output.Set(k, b.values[k]);
        }
        var e = (Object)value(extra)!;
        foreach (string k in e.keys)
        {
            if (e.values[k] is null)
            {
                int i = output.keys.IndexOf(k);
                if (i >= 0)
                {
                    output.keys.RemoveAt(i);
                    output.values.Remove(k);
                }
                continue;
            }
            output.Set(k, e.values[k]);
        }
        return output;
    }

    // apps/hub/test/plugins.test.ts:55 (4rtofl/Gasho.Legacy 3cbef57). undefined in the TypeScript test is null here:
    // the key is left out.
    [Fact]
    public void TestCheckManifestTakesAGoodManifestAndSaysWhatIsWrongWithABadOne()
    {
        var all = files("gasho-plugin.json", "web.js", "web.css", "daemon.js");
        var ok = CheckManifest(value(manifest), "hello", all);
        Assert.Equal("""{"id":"hello","name":"Hello","version":"1.0.0","api":"1.2","web":{"js":"web.js","css":"web.css"},"daemon":{"js":"daemon.js"},"methods":{"greet":{"kind":"read"},"save":{"kind":"write","timeoutSeconds":30}},"settings":{"interval":{"type":"number","scope":"server","label":"間隔","default":60,"min":0,"max":3600},"compact":{"type":"boolean","scope":"browser","label":"詰めて出す"}}}""", text(ok));
        // A number of seconds with a fraction is still taken, as a whole number of at least 1.
        foreach (var (tm, whole) in new Dictionary<string, string> { ["1.005"] = "1", ["2.5"] = "3", ["0.4"] = "1", ["119.6"] = "120", ["120.0"] = "120" })
        {
            var m = CheckManifest(with(manifest, """{"methods":{"save":{"kind":"write","timeoutSeconds":""" + tm + "}}}"), "hello", all);
            var methods = m.Get("methods").Value;
            var save = get(methods, "save").Value;
            var ts = get(save, "timeoutSeconds").Value;
            Assert.True(text(ts) == whole, $"{tm}: {ts}");
        }
        Assert.False(ok.Has("genre"), "genre");
        // A genre is kept whatever its id, as long as it is of the right form: which genres there are is up to the
        // catalog.
        var g = CheckManifest(with(manifest, """{"genre":"devtools"}"""), "hello", all);
        Assert.Equal("devtools", g.Get("genre").Value);
        string bad(string extra, string folder, Dictionary<string, bool> fs) => error(() => CheckManifest(with(manifest, extra), folder, fs)) ?? "";
        static void says(string said, string part) => Assert.True(said.Contains(part, StringComparison.Ordinal), $"\"{said}\" should say \"{part}\"");
        says(bad("""{"id":"Hello"}""", "hello", all), "id");
        says(bad("{}", "other", all), "フォルダーの名前");
        says(bad("""{"api":"2.0"}""", "hello", all), "API 2.0");
        // 1.23 brought the chats and the conversation parts of the web part (4rtofl/Gasho.Epic#176).
        Assert.Equal("", bad("""{"api":"1.23"}""", "hello", all));
        // 1.24 brought useResumeSession, which sends session.resume with the permission session.launch (4rtofl/Gasho.Epic#209).
        Assert.Equal("", bad("""{"api":"1.24","permissions":["session.launch"]}""", "hello", all));
        // 1.25 brought the attachment viewers of the web part (4rtofl/Gasho.Epic#162).
        Assert.Equal("", bad("""{"api":"1.25"}""", "hello", all));
        // 1.26 brought the agent antigravity to useLaunchSession, under the permission session.launch (4rtofl/Gasho.Epic#79).
        Assert.Equal("", bad("""{"api":"1.26","permissions":["session.launch"]}""", "hello", all));
        // 1.27 brought the plugin's copies of a body's images to the web part's Markdown (4rtofl/Gasho.Epic#240).
        Assert.Equal("", bad("""{"api":"1.27"}""", "hello", all));
        // 1.28 brought the checkboxes of task lists that the web part's Markdown lets be pressed (4rtofl/Gasho.Epic#245).
        Assert.Equal("", bad("""{"api":"1.28"}""", "hello", all));
        // 1.29 brought the place at the foot of an AI Response card (replyCardEnd, 4rtofl/Gasho.Epic#471), and 1.30 the
        // model and effort buttons of MessageInput (4rtofl/Gasho.Epic#649).
        foreach (string api in (string[])["1.29", "1.30"])
        {
            Assert.True(bad("{\"api\":\"" + api + "\"}", "hello", all) == "", $"api {api}");
        }
        says(bad("""{"api":"1.31"}""", "hello", all), "API 1.31");
        says(bad("""{"api":"1.31"}""", "hello", all), "この Gasho は 1.30 までです");
        says(bad("""{"version":"1"}""", "hello", all), "version");
        says(bad("""{"genre":"Dev Tools"}""", "hello", all), "genre");
        says(bad("""{"genre":["devtools"]}""", "hello", all), "genre");
        says(bad("""{"web":{"js":"../x.js"}}""", "hello", all), "web.js");
        says(bad("{}", "hello", files("gasho-plugin.json", "web.js", "web.css")), "daemon.js のファイル（daemon.js）がありません");
        says(bad("""{"web":null,"daemon":null}""", "hello", all), "web・daemon・theme");
        says(bad("""{"methods":{"go":{"kind":"maybe"}}}""", "hello", all), "kind");
        says(bad("""{"permissions":["root"]}""", "hello", all), "permissions");
        // The permission terminal is of the plugin API 1.22.
        says(bad("""{"api":"1.21","permissions":["terminal"]}""", "hello", all), "api を 1.22 以上");
        var term = CheckManifest(with(manifest, """{"api":"1.22","permissions":["terminal","terminal"]}"""), "hello", all);
        Assert.True(HasPermission(term, "terminal") && !HasPermission(term, "session.input") && !HasPermission(null, "terminal"), "terminal");
        var perms = term.Get("permissions").Value;
        Assert.True(((List<object?>)perms!).Count == 1, $"terminal kept once: {text(perms)}");
        says(bad("""{"settings":{"x":{"type":"select","scope":"server","label":"x","options":[]}}}""", "hello", all), "options");

        // A theme alone is a plugin (API 1.6). Only Gasho's names, and values that stay one CSS value.
        const string theme = """{"id":"hello","name":"Hello","version":"1.0.0","api":"1.6","theme":{"background":" #10141c ","neutral-950":"oklch(0.2 0 0)"}}""";
        var onlyManifest = files("gasho-plugin.json");
        var th = CheckManifest(value(theme), "hello", onlyManifest);
        Assert.Equal("""{"background":"#10141c","neutral-950":"oklch(0.2 0 0)"}""", text(th.Get("theme").Value));
        string badTheme(string extra) => error(() => CheckManifest(with(theme, extra), "hello", onlyManifest)) ?? "";
        says(badTheme("""{"api":"1.5"}"""), "api を 1.6 以上");
        says(badTheme("""{"theme":{}}"""), "1つ以上");
        says(badTheme("""{"theme":{"color-white":"#fff"}}"""), "color-white という名前はありません");
        says(badTheme("""{"theme":{"__proto__":"#fff"}}"""), "__proto__ という名前はありません");
        says(badTheme("""{"theme":{"background":"red; color: blue"}}"""), "theme.background");
        says(badTheme("""{"theme":{"background":"#000 } body { display: none"}}"""), "theme.background");
        says(badTheme("{\"theme\":{\"background\":\"" + new string('x', 65) + "\"}}"), "theme.background");
    }

    [Fact]
    public void TestDaemonsRunPluginsOfTheirAPI()
    {
        Assert.True(Supports("1.22", "1.0") && Supports("1.2x", "1.2") && !Supports("1.1", "1.2") && !Supports("2.0", "2.0") && !Supports("x", "1.0"), "Supports");
        Assert.Equal("/plugins/a/0123456789abcdef/assets/x%20y.js", FileURL("a", "0123456789abcdef", "assets/x y.js"));
    }

    [Fact]
    public void TestJSHelpers()
    {
        Assert.True(jsTrim("﻿ a 　") == "a" && jsSlice("a😀b", 2) == "a" && jsSlice("a😀b", 3) == "a😀" && jsLen("😀") == 2, "js");
        Assert.Equal("%C3%A9%2F%20(x)!", encodeURIComponent("é/ (x)!"));
        Assert.True(equal(value("""{"a":[1,"x"],"b":null}"""), value("""{"b":null,"a":[1,"x"]}""")) && !equal(value("1"), value("1.0")), "equal");
        Assert.Throws<json.Error>(() => Decode(utf8.Encode("{} x")));
    }
}
