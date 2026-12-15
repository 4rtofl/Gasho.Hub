// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/beta/beta_test.go.

namespace Gasho.Hub.Tests.Beta;

using Gasho.Hub.Beta;
using Gasho.Hub.Json;

public sealed class BetaTests
{
    static bool same(Dictionary<string, string>? got, Dictionary<string, string> want) =>
        got is not null && got.Count == want.Count && want.All(kv => got.TryGetValue(kv.Key, out var v) && v == kv.Value);

    static beta.DaemonPart daemon(string machine, string version, params string[] ids) =>
        new() { Part = new beta.Part { Version = version, Features = [.. ids] }, Machine = machine, Name = "name-" + machine };

    // The list this Gasho server is built with is right (Defined would not be read otherwise), and an empty list is
    // told as empty lists, not as null (4rtofl/Gasho.Hub#126).
    [Fact]
    public void TestTheListIsRightAndAnEmptyOneIsToldAsEmptyLists()
    {
        Assert.True(beta.Defined.Features is not null && beta.Defined.Concluded is not null, "defined");
        var empty = beta.Parse("{}"u8.ToArray());
        var s = new beta.Situation { Channel = beta.ChannelBeta, Choices = new() { ["gone"] = true }, Web = new beta.Part { Version = "1.43.0", Features = ["gone"] } };
        Assert.Equal("""{"channel":"beta","features":[],"concluded":[]}""", utf8.Decode(json.Marshal(empty.States(s))));
        var got = empty.Enabled(s);
        Assert.True(got is not null && got.Count == 0, "enabled");
    }

    [Fact]
    public void TestAListThatIsNotRightIsRefused()
    {
        const string feature = """{"id": "x", "name": "X", "description": "d", "epic": "4rtofl/Gasho.Epic#1", "status": "trial", "default": true""";
        const string concluded = """{"id": "y", "name": "Y", "description": "d", "epic": "4rtofl/Gasho.Epic#1", "judge": "4rtofl/Gasho.Epic#2" """;
        var wrong = new List<string>();
        foreach (var (name, text, why) in new (string, string, string)[]
        {
            ("an id twice", """{"features": [""" + feature + "}, " + feature + "}]}", "2 つ"),
            ("an id on trial and concluded", """{"features": [""" + feature + """}], "concluded": [""" + concluded.Replace("\"y\"", "\"x\"") + """, "result": "drop", "reason": "r"}]}""", "2 つ"),
            ("an id not a-z", """{"features": [""" + feature.Replace("\"x\"", "\"X\"") + "}]}", "id"),
            ("a status unknown", """{"features": [""" + feature.Replace("\"trial\"", "\"testing\"") + "}]}", "status"),
            ("a part unknown", """{"features": [""" + feature + """, "requires": {"gpui": "1.0.0"}}]}""", "部品"),
            ("a version not x.y.z", """{"features": [""" + feature + """, "requires": {"web": "1.43"}}]}""", "版"),
            ("an epic not an Issue", """{"features": [""" + feature.Replace("#1", "") + "}]}", "epic"),
            ("a field unknown", """{"features": [""" + feature + """, "owner": "me"}]}""", "unknown field"),
            ("a result unknown", """{"concluded": [""" + concluded + """, "result": "adopted", "reason": "r"}]}""", "result"),
            ("no reason", """{"concluded": [""" + concluded + """, "result": "ga", "reason": " "}]}""", "reason"),
            ("a plugin without its id", """{"concluded": [""" + concluded + """, "result": "plugin", "reason": "r"}]}""", "plugin"),
            ("an id of a plugin not one", """{"concluded": [""" + concluded + """, "result": "ga", "reason": "r", "plugin": "p"}]}""", "plugin"),
        })
        {
            try
            {
                beta.Parse(utf8.Encode(text));
                wrong.Add($"{name}: taken");
            }
            catch (GoError e) when (!e.Message.Contains(why, StringComparison.Ordinal))
            {
                wrong.Add($"{name}: {e.Message}");
            }
            catch (GoError)
            {
            }
        }
        Assert.True(wrong.Count == 0, string.Join("\n", wrong));
        var l = beta.Parse(utf8.Encode("""{"features": [""" + feature + """}], "concluded": [""" + concluded + """, "result": "plugin", "reason": "r", "plugin": "p"}]}"""));
        Assert.True(l.Features[0].Requires is not null && l.Concluded[0].Plugin == "p", json.StringifyString(l));
    }

    [Fact]
    public void TestVersionsAreComparedByTheirNumbers()
    {
        foreach (var (have, want, ok) in new (string, string, bool)[]
        {
            ("1.43.0", "1.43.0", true),
            ("1.43.1", "1.43.0", true),
            ("1.100.0", "1.43.0", true),
            ("2.0.0", "1.43.0", true),
            ("1.42.9", "1.43.0", false),
            ("1.43.0-dev", "1.43.0", true),
            ("", "1.43.0", false),
            ("1.43", "1.43.0", false),
        })
        {
            Assert.True(beta.AtLeast(have, want) == ok, $"{have} ≥ {want}: {beta.AtLeast(have, want)}");
        }
    }

    [Fact]
    public void TestAFeatureIsEnabledOnBetaWhenOnAndEveryPartItRequiresIsThere()
    {
        var l = beta.Parse(utf8.Encode("""
            {"features": [
            {"id": "both", "name": "B", "description": "d", "epic": "o/r#1", "status": "trial", "default": true, "requires": {"web": "1.43.0", "daemon": "1.30.0"}},
            {"id": "off", "name": "O", "description": "d", "epic": "o/r#1", "status": "iterate", "default": false}]}
            """));
        var web = new beta.Part { Version = "1.43.0", Features = ["both"] };
        var s = new beta.Situation { Channel = beta.ChannelBeta, Web = web, Daemons = [daemon("a", "1.30.0", "both")] };
        Assert.Equal(["both"], l.Enabled(s));
        // Chosen, a feature follows the choice; on Stable, none is enabled, and each keeps its choice.
        s.Choices = new() { ["both"] = false, ["off"] = true, ["gone"] = true };
        Assert.Equal(["off"], l.Enabled(s));
        s.Channel = beta.ChannelStable;
        var info = l.States(s);
        Assert.True(l.Enabled(s).Count == 0 && info.Features[1].On && info.Features[1].Chosen && info.Channel == "stable", $"stable: {json.StringifyString(info)}");

        // The parts missing, each with why: a page too old, a gasho-daemon that does not know it, one too old.
        s = new beta.Situation
        {
            Channel = beta.ChannelBeta,
            Web = new beta.Part { Version = "1.42.0", Features = ["both"] },
            Daemons = [daemon("a", "1.30.0"), daemon("b", "1.29.9", "both"), daemon("c", "1.31.0", "both")],
        };
        beta.Missing[] want =
        [
            new() { Part = "web", Need = "1.43.0", Have = "1.42.0", Reason = beta.TooOld },
            new() { Part = "daemon", Need = "1.30.0", Have = "1.30.0", Reason = beta.Undeclared, Machine = "a", Name = "name-a" },
            new() { Part = "daemon", Need = "1.30.0", Have = "1.29.9", Reason = beta.TooOld, Machine = "b", Name = "name-b" },
        ];
        var got = l.States(s).Features[0];
        Assert.True(!got.Enabled && got.Missing.SequenceEqual(want), $"missing: {json.StringifyString(got)}");
        // No gasho-daemon connected: it is missing. For the gasho-daemons (no page), the screen is not looked at.
        s = new beta.Situation { Channel = beta.ChannelBeta };
        Assert.Equal([new beta.Missing { Part = "daemon", Need = "1.30.0", Reason = beta.Offline }], l.States(s).Features[0].Missing);
        s.Daemons = [daemon("a", "1.30.0", "both")];
        Assert.Equal(["both"], l.Enabled(s));
    }

    // The 23 features of the list became regular ones on 2026-12-14 (4rtofl/Gasho.Epic#750, 4rtofl/Gasho.Hub#194): the
    // list this Gasho server is built with has each of them concluded as ga, so none is enabled or told as a feature,
    // on any channel.
    [Fact]
    public void TestTheFeaturesOfTheListAreConcludedAsGA()
    {
        List<string> ga =
        [
            "session-paging", "plugin-page-popout", "skill-tags", "attachment-thumbnails", "settings-sidebar",
            "plugins-card-grid", "ai-response-cards", "github-automations", "kanban-plugin-chat", "notification-read-all",
            "clone-palette", "devices-cards", "session-accounts", "codex-account-servers", "account-usage",
            "activity-while-working", "reply-images", "reply-visuals", "just-chat-pickers", "beta-screen-columns",
            "work-steps", "api-accounts", "review-request-automations",
        ];
        var concluded = new List<string>();
        foreach (var c in beta.Defined.Concluded)
        {
            if (c.Result == beta.GA && c.Reason.Contains("4rtofl/Gasho.Epic#750", StringComparison.Ordinal))
            {
                concluded.Add(c.ID);
            }
        }
        Assert.Equal(ga, concluded);
        var web = new beta.Part { Version = "1.83.0", Features = ga };
        var s = new beta.Situation
        {
            Channel = beta.ChannelBeta,
            Web = web,
            Daemons = [new beta.DaemonPart { Part = new beta.Part { Version = "1.83.0", Features = ga }, Machine = "a", Name = "name-a" }],
        };
        Assert.Empty(beta.Defined.Enabled(s));
        foreach (var id in ga)
        {
            Assert.True(beta.Defined.Find(id) is null, $"{id}: still a feature");
        }
    }

    // The sidebar's items, put in order and hidden in 「その他のツール」 (4rtofl/Gasho.Epic#768, 4rtofl/Gasho.Hub#198),
    // are a feature on trial of the screens only: told in the list, and enabled on the Beta channel for a page of
    // gasho-web 1.89.0 or later that knows it, with no gasho-daemon needed; never on Stable.
    [Fact]
    public void TestTheSidebarItemsAreAFeatureOfTheScreens()
    {
        var found = beta.Defined.Find("sidebar-items");
        Assert.True(found is { } f && f.Name == "サイドバーの項目の並べ替えとその他のツール" && f.Epic == "4rtofl/Gasho.Epic#768" && f.Status == beta.Trial &&
            f.Default && same(f.Requires, new() { [beta.Web] = "1.89.0" }), $"sidebar-items: {json.StringifyString(found)}");
        var web = new beta.Part { Version = "1.89.0", Features = ["sidebar-items"] };
        var s = new beta.Situation { Channel = beta.ChannelBeta, Web = web };
        Assert.Equal(["sidebar-items"], beta.Defined.Enabled(s));
        Assert.True(beta.Defined.States(s).Features.Any(st => st.Feature.ID == "sidebar-items" && st.Enabled), $"not told: {json.StringifyString(beta.Defined.States(s))}");
        var wrong = new List<string>();
        foreach (var (name, other) in new (string, beta.Situation)[]
        {
            ("on Stable", new() { Channel = beta.ChannelStable, Web = web }),
            ("for an older page", new() { Channel = beta.ChannelBeta, Web = new beta.Part { Version = "1.88.0", Features = ["sidebar-items"] } }),
            ("for a page unknowing", new() { Channel = beta.ChannelBeta, Web = new beta.Part { Version = "1.89.0", Features = [] } }),
            ("when Off", new() { Channel = beta.ChannelBeta, Web = web, Choices = new() { ["sidebar-items"] = false } }),
        })
        {
            if (beta.Defined.Enabled(other) is { Count: > 0 } got)
            {
                wrong.Add($"{name}: {string.Join(",", got)}");
            }
        }
        Assert.True(wrong.Count == 0, string.Join("\n", wrong));
    }

    // The accounts of a machine in one list, added from ＋ (4rtofl/Gasho.Epic#777, 4rtofl/Gasho.Hub#201), are a feature
    // on trial of the screens and gasho-daemon: enabled on the Beta channel only for a page and every gasho-daemon of
    // 1.89.0 or later that know it; never on Stable.
    [Fact]
    public void TestTheUnifiedAccountsAreAFeatureOfTheScreensAndGashoDaemon()
    {
        var found = beta.Defined.Find("unified-accounts");
        Assert.True(found is { } f && f.Epic == "4rtofl/Gasho.Epic#777" && f.Status == beta.Trial && f.Default &&
            f.Description.StartsWith("アカウントを機械ごとの 1 つの一覧にし、＋からプロバイダを選んで登録します。", StringComparison.Ordinal) &&
            same(f.Requires, new() { [beta.Web] = "1.89.0", [beta.Daemon] = "1.89.0" }), $"unified-accounts: {json.StringifyString(found)}");
        var web = new beta.Part { Version = "1.89.0", Features = ["unified-accounts"] };
        static List<beta.DaemonPart> daemons(string version, params string[] ids) =>
            [new beta.DaemonPart { Part = new beta.Part { Version = version, Features = [.. ids] }, Machine = "m", Name = "m" }];
        var s = new beta.Situation { Channel = beta.ChannelBeta, Web = web, Daemons = daemons("1.89.0", "unified-accounts") };
        Assert.Contains("unified-accounts", beta.Defined.Enabled(s));
        var wrong = new List<string>();
        foreach (var (name, other) in new (string, beta.Situation)[]
        {
            ("on Stable", new() { Channel = beta.ChannelStable, Web = web, Daemons = daemons("1.89.0", "unified-accounts") }),
            ("for an older page", new() { Channel = beta.ChannelBeta, Web = new beta.Part { Version = "1.88.0", Features = ["unified-accounts"] }, Daemons = daemons("1.89.0", "unified-accounts") }),
            ("with an older daemon", new() { Channel = beta.ChannelBeta, Web = web, Daemons = daemons("1.88.0", "unified-accounts") }),
            ("with a daemon unknowing", new() { Channel = beta.ChannelBeta, Web = web, Daemons = daemons("1.89.0") }),
            ("with no daemon connected", new() { Channel = beta.ChannelBeta, Web = web }),
            ("when Off", new() { Channel = beta.ChannelBeta, Web = web, Daemons = daemons("1.89.0", "unified-accounts"), Choices = new() { ["unified-accounts"] = false } }),
        })
        {
            if (beta.Defined.Enabled(other) is var got && got.Contains("unified-accounts"))
            {
                wrong.Add($"{name}: {string.Join(",", got)}");
            }
        }
        Assert.True(wrong.Count == 0, string.Join("\n", wrong));
    }

    // The tools button of the prompt input, with Ultracode and Fast (4rtofl/Gasho.Epic#780, 4rtofl/Gasho.Hub#202), is a
    // feature on trial of the screens only: told in the list, and enabled on the Beta channel for a page of gasho-web
    // 1.89.0 or later that knows it, with no gasho-daemon needed (whether a working server can is told by its features
    // and operations); never on Stable.
    [Fact]
    public void TestThePromptToolsAreAFeatureOfTheScreens()
    {
        var found = beta.Defined.Find("prompt-tools");
        Assert.True(found is { } f && f.Name == "入力欄のツールのボタン（Ultracode と Fast）" && f.Epic == "4rtofl/Gasho.Epic#780" && f.Status == beta.Trial &&
            f.Default && same(f.Requires, new() { [beta.Web] = "1.89.0" }), $"prompt-tools: {json.StringifyString(found)}");
        var web = new beta.Part { Version = "1.89.0", Features = ["prompt-tools"] };
        var s = new beta.Situation { Channel = beta.ChannelBeta, Web = web };
        Assert.Equal(["prompt-tools"], beta.Defined.Enabled(s));
        Assert.True(beta.Defined.States(s).Features.Any(st => st.Feature.ID == "prompt-tools" && st.Enabled), $"not told: {json.StringifyString(beta.Defined.States(s))}");
        var wrong = new List<string>();
        foreach (var (name, other) in new (string, beta.Situation)[]
        {
            ("on Stable", new() { Channel = beta.ChannelStable, Web = web }),
            ("for an older page", new() { Channel = beta.ChannelBeta, Web = new beta.Part { Version = "1.88.0", Features = ["prompt-tools"] } }),
            ("for a page unknowing", new() { Channel = beta.ChannelBeta, Web = new beta.Part { Version = "1.89.0", Features = ["sidebar-items"] } }),
            ("when Off", new() { Channel = beta.ChannelBeta, Web = web, Choices = new() { ["prompt-tools"] = false } }),
        })
        {
            if (beta.Defined.Enabled(other) is var got && got.Contains("prompt-tools"))
            {
                wrong.Add($"{name}: {string.Join(",", got)}");
            }
        }
        Assert.True(wrong.Count == 0, string.Join("\n", wrong));
    }

    // Removing a worktree in the background (4rtofl/Gasho.Epic#804, 4rtofl/Gasho.Hub#232) is a feature on trial of the
    // screen only: gasho-daemon already removes it in the background, so it is enabled on the Beta channel for a page of
    // gasho-web 1.90.0 or later that knows it; never on Stable.
    [Fact]
    public void TestRemovingAWorktreeInTheBackgroundIsAFeatureOfTheScreen()
    {
        var found = beta.Defined.Find("worktree-remove-background");
        Assert.True(found is { } f && f.Name == "worktree の削除を裏で進める" && f.Epic == "4rtofl/Gasho.Epic#804" && f.Status == beta.Trial &&
            f.Default && same(f.Requires, new() { [beta.Web] = "1.90.0" }), $"worktree-remove-background: {json.StringifyString(found)}");
        var web = new beta.Part { Version = "1.90.0", Features = ["worktree-remove-background"] };
        Assert.Equal(["worktree-remove-background"], beta.Defined.Enabled(new beta.Situation { Channel = beta.ChannelBeta, Web = web }));
        var wrong = new List<string>();
        foreach (var (name, other) in new (string, beta.Situation)[]
        {
            ("on Stable", new() { Channel = beta.ChannelStable, Web = web }),
            ("for an older page", new() { Channel = beta.ChannelBeta, Web = new beta.Part { Version = "1.89.0", Features = ["worktree-remove-background"] } }),
            ("for a page unknowing", new() { Channel = beta.ChannelBeta, Web = new beta.Part { Version = "1.90.0", Features = ["prompt-tools"] } }),
            ("when Off", new() { Channel = beta.ChannelBeta, Web = web, Choices = new() { ["worktree-remove-background"] = false } }),
        })
        {
            if (beta.Defined.Enabled(other) is var got && got.Contains("worktree-remove-background"))
            {
                wrong.Add($"{name}: {string.Join(",", got)}");
            }
        }
        Assert.True(wrong.Count == 0, string.Join("\n", wrong));
    }

    // The Reactions (4rtofl/Gasho.Epic#823, 4rtofl/Gasho.Hub#248) are a feature on trial of the screens and gasho-daemon:
    // enabled on the Beta channel only for a page and every gasho-daemon of 1.91.0 or later that know it; never on
    // Stable. The relay passes their messages whether it is enabled or not (docs/automations.md).
    [Fact]
    public void TestTheReactionsAreAFeatureOfTheScreensAndGashoDaemon()
    {
        var found = beta.Defined.Find("reactions");
        Assert.True(found is { } f && f.Name == "Reactions" && f.Epic == "4rtofl/Gasho.Epic#823" && f.Status == beta.Trial && f.Default &&
            same(f.Requires, new() { [beta.Web] = "1.91.0", [beta.Daemon] = "1.91.0" }), $"reactions: {json.StringifyString(found)}");
        var web = new beta.Part { Version = "1.91.0", Features = ["reactions"] };
        static List<beta.DaemonPart> daemon(string version, params string[] ids) =>
            [new beta.DaemonPart { Part = new beta.Part { Version = version, Features = [.. ids] }, Machine = "m", Name = "m" }];
        var s = new beta.Situation { Channel = beta.ChannelBeta, Web = web, Daemons = daemon("1.91.0", "reactions") };
        Assert.Equal(["reactions"], beta.Defined.Enabled(s));
        var wrong = new List<string>();
        foreach (var (name, other) in new (string, beta.Situation)[]
        {
            ("on Stable", new() { Channel = beta.ChannelStable, Web = web, Daemons = daemon("1.91.0", "reactions") }),
            ("for an older page", new() { Channel = beta.ChannelBeta, Web = new beta.Part { Version = "1.90.0", Features = ["reactions"] }, Daemons = daemon("1.91.0", "reactions") }),
            ("for a page unknowing", new() { Channel = beta.ChannelBeta, Web = new beta.Part { Version = "1.91.0", Features = [] }, Daemons = daemon("1.91.0", "reactions") }),
            ("with an older daemon", new() { Channel = beta.ChannelBeta, Web = web, Daemons = daemon("1.90.0", "reactions") }),
            ("with a daemon unknowing", new() { Channel = beta.ChannelBeta, Web = web, Daemons = daemon("1.91.0") }),
            ("with no daemon connected", new() { Channel = beta.ChannelBeta, Web = web }),
            ("when Off", new() { Channel = beta.ChannelBeta, Web = web, Daemons = daemon("1.91.0", "reactions"), Choices = new() { ["reactions"] = false } }),
        })
        {
            if (beta.Defined.Enabled(other) is var got && got.Contains("reactions"))
            {
                wrong.Add($"{name}: {string.Join(",", got)}");
            }
        }
        Assert.True(wrong.Count == 0, string.Join("\n", wrong));
    }
}
