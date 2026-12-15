// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/check_test.go, but TestJavaScriptChecks and js (JsTests.cs).

namespace Gasho.Hub.Tests.Relay;

using Gasho.Hub.Json;
using static Gasho.Hub.Relay.relay;
using static Gasho.Hub.Tests.Relay.JsTests;

public sealed class CheckTests
{
    // src/relay/check.rs: versions.
    [Fact]
    public void TestVersions()
    {
        Assert.True(versionAtLeast("0.11.2", 0, 11) && !versionAtLeast("0.9.9", 0, 10) && !versionAtLeast("", 0, 1) && versionAtLeast("1", 0, 99), "versionAtLeast");
        Assert.True(versionAfter("0.21.2", [0, 21, 1]) && !versionAfter("0.21.1", [0, 21, 1]), "versionAfter");
    }

    // src/relay/check.rs: commands.
    [Fact]
    public void TestCommands()
    {
        var wrong = new List<string>();
        void want(string text, string expected)
        {
            string got = validateCommand(js(text));
            if (got != expected)
            {
                wrong.Add($"{text}: {got}");
            }
        }
        want("""{"type":"nope"}""", "不明な命令です。");
        want("""{"type":"session.input","sessionId":"","text":"x"}""", "セッションの指定が正しくありません。");
        if (validateCommand(js("""{"type":"session.input","sessionId":"s","text":" /model opus"}""")) is var model && !model.StartsWith("モデルは", StringComparison.Ordinal))
        {
            wrong.Add(model);
        }
        want("""{"type":"session.input","sessionId":"s","text":"/effort ultracode on"}""", "");
        // Fast is switched by the tools button (4rtofl/Gasho.Epic#780): a boolean is passed, /fast is refused with or
        // without on|off, as gasho-daemon does, and a word that only starts with fast is not.
        const string fastRefused = "Fast は、入力欄のツールのボタンで切り替えてください。ツールのボタンなら、このセッションだけに効き、切り替えられなかったときも知らせます。";
        foreach (var (text, expected) in new (string, string)[]
        {
            ("""{"type":"session.input","sessionId":"s","text":"x","fast":true}""", ""),
            ("""{"type":"session.input","sessionId":"s","text":"x","fast":false}""", ""),
            ("""{"type":"session.input","sessionId":"s","text":"x","fast":"on"}""", "Fast の指定が正しくありません。"),
            ("""{"type":"session.input","sessionId":"s","text":"x","fast":null}""", "Fast の指定が正しくありません。"),
            ("""{"type":"session.input","sessionId":"s","text":"/fast"}""", fastRefused),
            ("""{"type":"session.input","sessionId":"s","text":" /fast on"}""", fastRefused),
            ("""{"type":"session.input","sessionId":"s","text":"/FAST off"}""", fastRefused),
            ("""{"type":"session.input","sessionId":"s","text":"/fast\nどうぞ"}""", fastRefused),
            ("""{"type":"session.input","sessionId":"s","text":"/faster"}""", ""),
            ("""{"type":"session.input","sessionId":"s","text":"速く /fast on"}""", ""),
        })
        {
            want(text, expected);
        }
        want("""{"type":"session.input","sessionId":"s","text":" ! "}""", "「!」のあとに、実行するコマンドを入れてください。");
        want("""{"type":"session.interrupt","sessionId":"s"}""", "");
        want("""{"type":"session.cancelInput","sessionId":"s","inputId":"r1"}""", "");
        foreach (var text in new[] { """{"type":"session.cancelInput","sessionId":"s"}""", """{"type":"session.cancelInput","sessionId":"s","inputId":""}""", """{"type":"session.cancelInput","sessionId":"s","inputId":1}""" })
        {
            want(text, "取り消す指示の指定が正しくありません。");
        }
        foreach (var (text, expected) in new (string, string)[]
        {
            ("""{"type":"repo.cloneable"}""", ""),
            ("""{"type":"automation.set","id":"a1","enabled":true}""", ""),
            ("""{"type":"automation.set","id":"","enabled":true}""", "自動処理の指定が正しくありません。"),
            ("""{"type":"automation.set","id":"a1"}""", "止めるか再開するかの指定が正しくありません。"),
            ("""{"type":"automation.runs"}""", ""),
            ("""{"type":"automation.runs","id":"a1","limit":500}""", ""),
            ("""{"type":"automation.runs","limit":0}""", "記録の数の指定が正しくありません。"),
            ("""{"type":"automation.runs","limit":1.5}""", "記録の数の指定が正しくありません。"),
        })
        {
            want(text, expected);
        }
        want("""{"type":"session.pin","sessionId":"s","pinned":false}""", "");
        foreach (var (text, expected) in new (string, string)[]
        {
            ("""{"type":"session.pin","pinned":true}""", "セッションの指定が正しくありません。"),
            ("""{"type":"session.pin","sessionId":"s"}""", "固定の指定が正しくありません。"),
            ("""{"type":"session.pin","sessionId":"s","pinned":"true"}""", "固定の指定が正しくありません。"),
        })
        {
            want(text, expected);
        }
        // The Reactions (4rtofl/Gasho.Epic#823): a name of 1 to 80, one emoji or none, the id as automation.set has it. An
        // edit takes emoji: null to take the emoji away; a new one is made without one by leaving it out.
        const string wrongID = "自動処理の指定が正しくありません。", wrongName = "名前は 1〜80 文字で入れてください。", wrongEmoji = "絵文字の指定が正しくありません。";
        foreach (var (text, expected) in new (string, string)[]
        {
            ("""{"type":"automation.create","name":"ci-fix"}""", ""),
            ("""{"type":"automation.create","name":"ci-fix","emoji":"🔧"}""", ""),
            ("{\"type\":\"automation.create\",\"name\":\"" + new string('あ', 80) + "\"}", ""),
            ("{\"type\":\"automation.create\",\"name\":\"" + new string('あ', 81) + "\"}", wrongName),
            ("""{"type":"automation.create"}""", wrongName),
            ("""{"type":"automation.create","name":"  "}""", wrongName),
            ("""{"type":"automation.create","name":"a\nb"}""", wrongName),
            ("""{"type":"automation.create","name":1}""", wrongName),
            ("""{"type":"automation.create","name":"ci-fix","emoji":""}""", wrongEmoji),
            ("""{"type":"automation.create","name":"ci-fix","emoji":null}""", wrongEmoji),
            ("""{"type":"automation.create","name":"ci-fix","emoji":"🔧🔨"}""", wrongEmoji),
            ("""{"type":"automation.create","name":"ci-fix","emoji":"ci"}""", wrongEmoji),
            ("""{"type":"automation.edit","id":"a1"}""", ""),
            ("""{"type":"automation.edit","id":"a1","name":"ci","emoji":"🛠️"}""", ""),
            ("""{"type":"automation.edit","id":"a1","emoji":null}""", ""),
            ("""{"type":"automation.edit","id":"a1","emoji":""}""", wrongEmoji),
            ("""{"type":"automation.edit","id":"a1","emoji":7}""", wrongEmoji),
            ("""{"type":"automation.edit","id":"a1","name":""}""", wrongName),
            ("""{"type":"automation.edit","id":"a1","name":null}""", wrongName),
            ("""{"type":"automation.edit","name":"ci"}""", wrongID),
            ("""{"type":"automation.remove","id":"a1"}""", ""),
            ("""{"type":"automation.remove"}""", wrongID),
            ("""{"type":"automation.run","id":"a1"}""", ""),
            ("{\"type\":\"automation.run\",\"id\":\"" + new string('a', 101) + "\"}", wrongID),
            ("""{"type":"automation.chat","id":"a1"}""", ""),
            ("""{"type":"automation.chat","id":""}""", wrongID),
        })
        {
            want(text, expected);
        }
        Assert.True(wrong.Count == 0, string.Join("\n", wrong));
    }

    // One emoji, as a Reaction has it (4rtofl/Gasho.Epic#823): with its variation selector, skin tone, ZWJ, keycap and
    // tags; not two, not a letter or a word.
    [Fact]
    public void TestEmoji()
    {
        var wrong = new List<string>();
        foreach (var e in new[]
        {
            "🔧", "❤️", "☺", "‼️", "™️", "⬆️", "👍🏽", "👨‍👩‍👧‍👦", "🏳️‍🌈", "🇯🇵", "1️⃣", "#⃣", "🏴󠁧󠁢󠁥󠁮󠁧󠁿", "©️", "㊗️", "🫠",
            string.Concat(Enumerable.Repeat("👨‍", 10)) + "👨",
        })
        {
            if (!isEmoji(e))
            {
                wrong.Add($"{peer.asJSON(e)} is one");
            }
        }
        foreach (var e in new object?[]
        {
            "", "a", "あ", "ci", "🔧🔧", "🇯", "🇯🇵🇯", "1", "1⃣⃣", "🔧 ", " 🔧", "\u200D🔧", "🔧\u200D", "🏽", "\uFE0F", "🔧\n", "\u200B", "\u2060", "\u2014",
            string.Concat(Enumerable.Repeat("👨‍", 11)) + "👨", null, 1,
        })
        {
            if (isEmoji(e))
            {
                wrong.Add($"{peer.asJSON(e)} is not one");
            }
        }
        Assert.True(wrong.Count == 0, string.Join("\n", wrong));
    }

    // src/relay/check.rs: base64.
    [Fact]
    public void TestBase64()
    {
        Assert.True(isBase64("aGk=") && !isBase64("a=b=") && base64Bytes("aGk=") == 2, "base64");
    }

    // apps/hub/test/hub.test.ts:1204 (4rtofl/Gasho.Legacy 3cbef57); src/relay/check.rs.
    [Fact]
    public void TestValidateCommandChecksAnAnswerToAPermissionRequest()
    {
        string with(string extra)
        {
            var c = (Dictionary<string, object?>)js("""{"type":"permission.answer","sessionId":"s1","permissionId":"p1","decision":"allow"}""")!;
            foreach (var (k, v) in (Dictionary<string, object?>)js(extra)!)
            {
                c[k] = v;
            }
            return validateCommand(c);
        }
        var wrong = new List<string>();
        foreach (var fine in new[]
        {
            "{}", """{"decision":"always"}""",
            // Answers to Claude's questions, the mode an approved plan goes on in, and what to tell Claude on a denial.
            """{"answers":[{"picked":[1]},{"picked":[0,2],"text":"ほかにも"}]}""",
            """{"answers":[{"picked":[],"text":"どちらでもない"}]}""",
            """{"mode":"auto"}""", """{"mode":"default"}""",
            """{"decision":"deny","message":"ファイル名を変えて"}""",
        })
        {
            if (with(fine) is var got && got != "")
            {
                wrong.Add($"{fine}: {got}");
            }
        }
        foreach (var refused in new[]
        {
            """{"permissionId":""}""", """{"decision":"maybe"}""", """{"answers":[]}""", """{"answers":[{"picked":[-1]}]}""",
            """{"answers":[{"picked":[1.5]}]}""", """{"answers":[{"picked":"1"}]}""", """{"answers":[{"picked":[],"text":3}]}""",
            """{"mode":"bypassPermissions"}""", "{\"decision\":\"deny\",\"message\":\"" + new string('x', 20_001) + "\"}",
        })
        {
            if (with(refused) == "")
            {
                wrong.Add($"{refused[..Math.Min(80, refused.Length)]}: taken");
            }
        }
        if (with("{\"answers\":[{\"picked\":[],\"text\":\"" + new string('あ', 4001) + "\"}]}") is var long_ && !long_.Contains("4000文字まで", StringComparison.Ordinal))
        {
            wrong.Add(long_);
        }
        Assert.True(wrong.Count == 0, string.Join("\n", wrong));
    }

    [Fact]
    public void TestAnswerSummaryAndPosixJoin()
    {
        var r = js("""{"id":"p1","toolName":"AskUserQuestion","questions":[{"header":"色","options":[{"label":"赤"},{"label":"青"}]}]}""");
        var cmd = js("""{"decision":"allow","answers":[{"picked":[1,5],"text":" ほか "}]}""");
        Assert.Equal("[answer] 色 → 青, ?, ほか", answerSummary(cmd, r));
        Assert.Equal("[deny] Bash ls — 違う", answerSummary(js("""{"decision":"deny","message":" 違う "}"""), js("""{"toolName":"Bash","summary":"ls"}""")));
        Assert.Equal("[allow]", answerSummary(js("""{"decision":"allow"}"""), undefined));
        foreach (var (dir, name, want) in new (string, string, string)[] { ("/a/b", "c", "/a/b/c"), ("/a/b/", "../c", "/a/c"), ("/", "x", "/x"), ("", "", "."), ("a", "b/", "a/b/") })
        {
            Assert.True(posixJoin(dir, name) == want, $"posixJoin({fmt.V(dir)}, {fmt.V(name)}): {fmt.V(posixJoin(dir, name))}");
        }
    }

    // Qwen Code names a model with its auth type in parentheses (4rtofl/Gasho.Epic#837).
    [Fact]
    public void TestAQwenCodeModelWithItsAuthTypeInParenthesesIsKept()
    {
        Assert.Equal("""[{"defaultEffort":"high","efforts":["none","low","high"],"id":"qwen4-35b(openai)","name":"Qwen4"}]""", utf8.Decode(encode(agentModelsOf(js("""[{"id":"qwen4-35b(openai)","name":"Qwen4","efforts":["none","low","high"],"defaultEffort":"high"}]""")))));
        Assert.False(isAgentModel("(openai)"));
    }

    [Fact]
    public void TestWhatWorkingServersTellIsKeptToWhatIsExpected()
    {
        var agents = agentsOf(js("""{"claude":{"status":"available","version":"2.1.0-beta.1","canLaunch":true,"operations":["model","x","model"]},"codex":{"status":"nope"},"antigravity":{"status":"loginRequired","version":"1.5.26","canLaunch":true,"operations":["effort","files","skills","ultracode","fast","chat","talk","chat"]},"gemini":{"status":"available"}}"""));
        Assert.Equal("""{"antigravity":{"canLaunch":true,"operations":["effort","files","skills","ultracode","fast","chat"],"status":"loginRequired","version":"1.5.26"},"claude":{"canLaunch":true,"operations":["model"],"status":"available","version":"2.1.0-beta.1"}}""", utf8.Decode(encode(agents)));
        Assert.Equal("""[{"efforts":["low"],"id":"gpt-5.6-luna","name":"GPT-5.6-Luna"}]""", utf8.Decode(encode(agentModelsOf(js("""[{"id":"gpt-5.6-luna","name":"GPT-5.6-Luna","efforts":["low","x y"],"defaultEffort":"X"},{"id":"-a","name":"A","efforts":[]},{"id":"b","name":"","efforts":[]},{"id":"c","name":"C"}]""")))));
        var update = updateInfoFor("0.30.0", js("""{"canUpdate":true,"installed":["0.29.0","x"],"progress":{"version":"0.31.0","step":"wait","at":5},"trialMs":0}"""));
        Assert.Equal("""{"canUpdate":true,"installed":["0.29.0"],"progress":{"at":5,"step":"wait","version":"0.31.0"}}""", utf8.Decode(encode(update)));
        var renamed = (Dictionary<string, object?>)updateInfoFor("0.21.1", js("""{"canUpdate":true,"previous":"0.20.0"}"""))!;
        Assert.True(renamed["canUpdate"] is false && renamed["command"] is daemonInstallCommand && !defined(get(renamed, "previous")), json.StringifyString(renamed));
        Assert.False(defined(updateInfoOf(undefined)) || defined(agentsOf("x")) || defined(featuresOf(null)), "what is not an object is not kept");
        var days = tokenDaysOf(js("""[["2026-12-01",5],["2026-12-02",-1],["2026-1-03",3],["2026-12-04",2.5],["2026-12-05",0]]"""));
        Assert.True(days.Count == 2 && days[0] == new tokenDay("2026-12-01", 5) && days[1] == new tokenDay("2026-12-05", 0), string.Join(", ", days));
        Assert.True(isPlanUsage(js("""{"at":1,"available":true,"fiveHour":{"percent":3},"models":[{"name":"Opus","percent":1,"resetsAt":2}]}""")) &&
            !isPlanUsage(js("""{"at":1,"available":true,"models":[{"name":"","percent":1}]}""")), "isPlanUsage");
        Assert.True(isMemory(js("""{"total":2,"used":1}""")) && !isMemory(js("""{"total":0,"used":0}""")), "isMemory");
    }
}
