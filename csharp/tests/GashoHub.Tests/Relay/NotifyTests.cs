// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/notify_test.go.

namespace Gasho.Hub.Tests.Relay;

using static Gasho.Hub.Relay.relay;
using static Gasho.Hub.Tests.Relay.JsTests;

public sealed class NotifyTests
{
    /// <summary>hub.test.ts's session.</summary>
    static object? session() =>
        js("""{"sessionId":"s1","cwd":"/home/rg/repos/Bobert","title":"プラグインの整理","status":"idle","rcMode":"server","prLinks":[],"managed":true}""");

    // apps/hub/test/hub.test.ts:309 (4rtofl/Gasho.Legacy 3cbef57); src/notify.rs.
    [Fact]
    public void TestNotificationForCoversPermissionIdleAndErrorsAndIgnoresOtherEvents()
    {
        var s = session();
        object? kind(string ev, string id) => notificationFor("m", js(ev), s, id)?["kind"];
        Assert.Equal("permission", kind("""{"sessionId":"s1","at":1,"event":"Notification","notificationType":"permission_prompt"}""", "1"));
        Assert.Equal("idle", kind("""{"sessionId":"s1","at":1,"event":"Notification","notificationType":"idle_prompt"}""", "2"));
        Assert.Equal("error", kind("""{"sessionId":"s1","at":1,"event":"StopFailure"}""", "3"));
        Assert.Null(kind("""{"sessionId":"s1","at":1,"event":"PreToolUse"}""", "4"));
        Assert.Equal("s1 の応答が終わりました", notificationFor("m", js("""{"sessionId":"s1","at":1,"event":"Stop"}"""), undefined, "5")!["title"]);
    }

    [Fact]
    public void TestNotificationsSayWhatTheSessionWaitsFor()
    {
        var s = js("""
            {"sessionId":"s1","cwd":"/home/rg/repos/Bobert/","status":"waiting","permissionRequests":[
                {"id":"p1","toolName":"Bash","summary":"ls"},{"id":"p2","toolName":"AskUserQuestion","questions":[{}],"summary":"どちら？"}]}
            """);
        var n = notificationFor("m", js("""{"sessionId":"s1","at":1,"event":"Notification","notificationType":"permission_prompt","summary":"x"}"""), s, "1")!;
        Assert.True((string?)n["title"] == "Bobert が質問しています" && (string?)n["body"] == "どちら？", fmt.V(n));
        // What a plugin says of a Stop is shown in its place, and kept cut to what a notification holds.
        var ev = (Dictionary<string, object?>)js("""{"sessionId":"s1","at":1,"event":"Stop","summary":"終わり","notification":{"plugin":"pr-watch","title":"  PR を出しました  ","body":" ","extra":1}}""")!;
        n = notificationFor("m", ev, s, "2")!;
        Assert.True((string?)n["title"] == "PR を出しました" && (string?)n["plugin"] == "pr-watch" && !defined(get(n, "body")), fmt.V(n));
        Assert.Equal("""{"plugin":"pr-watch","title":"PR を出しました"}""", System.Text.Encoding.UTF8.GetString(encode(boundedHook(ev)["notification"])));
        Assert.False(boundedHook((Dictionary<string, object?>)js("""{"notification":{"title":3}}""")!).ContainsKey("notification"),
            "a notification that cannot be shown is left out");
        Assert.Equal("01234567", sessionLabel(undefined, "0123456789"));
    }

    // The gate of #91: idle_prompt after a reported Stop, and a Stop of a turn Claude Code began by itself while the last
    // notification is unread, are dropped.
    [Fact]
    public void TestNotificationGate()
    {
        var g = new notificationGate();
        bool unread = true;
        bool pass(string ev, string id)
        {
            var e = js(ev);
            return g.pass("m", e, notificationFor("m", e, undefined, id), _ => unread);
        }
        Assert.True(pass("""{"sessionId":"s","event":"Stop","at":1}""", "a"), "a Stop is notified");
        Assert.False(pass("""{"sessionId":"s","event":"Notification","notificationType":"idle_prompt","at":2}""", "b"), "idle_prompt after a Stop is dropped");
        pass("""{"sessionId":"s","event":"PreToolUse","at":3}""", "");
        Assert.True(pass("""{"sessionId":"s","event":"Notification","notificationType":"idle_prompt","at":4}""", "c"), "idle_prompt after something else is notified");
        pass("""{"sessionId":"s","event":"UserPromptSubmit","automatic":true,"at":5}""", "");
        Assert.False(pass("""{"sessionId":"s","event":"Stop","at":6}""", "d"), "a Stop of an automatic turn is dropped while the last is unread");
        Assert.Equal("c", g.lastOf("m", "s"));
        pass("""{"sessionId":"s","event":"UserPromptSubmit","automatic":true,"at":7}""", "");
        unread = false;
        Assert.True(pass("""{"sessionId":"s","event":"Stop","at":8}""", "e"), "a Stop of an automatic turn is notified once the last was read");
        Assert.True(!pass("""{"sessionId":"s","event":"SessionEnd","at":9}""", "") && g.lastOf("m", "s") == "", "SessionEnd forgets the session");
    }
}
