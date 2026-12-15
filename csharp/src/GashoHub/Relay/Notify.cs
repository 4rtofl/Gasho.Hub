// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Which hook events become notifications, and which notifications only repeat what the user knows (notify.ts of the
// TypeScript gasho-hub, 4rtofl/Gasho.Legacy 3cbef57; src/notify.rs of the Rust one).
//
// go/internal/relay/notify.go (4rtofl/Gasho.Hub#208).

namespace Gasho.Hub.Relay;

public static partial class relay
{
    /// <summary>What a session is called in a notification: its title, its name, its folder's last part, or its id's
    /// start.</summary>
    internal static string sessionLabel(object? s, string sessionID)
    {
        if (get(s, "title") is var t && truthy(t))
        {
            return jsString(t);
        }
        if (get(s, "name") is var n && truthy(n))
        {
            return jsString(n);
        }
        if (str(get(s, "cwd")) is { Length: > 0 } cwd)
        {
            var parts = cwd.Split('/');
            for (int i = parts.Length - 1; i >= 0; i--)
            {
                if (parts[i] != "")
                {
                    return parts[i];
                }
            }
            return cwd;
        }
        return jsSlice(sessionID, 8);
    }

    internal const int maxTitle = 120;
    internal const int maxBody = 300;
    internal const int maxPluginID = 32;

    /// <summary>What a plugin says of a Stop (plugin API 1.15), when it can be shown.</summary>
    internal static Dictionary<string, object?>? pluginNotification(object? ev)
    {
        var n = get(ev, "notification");
        if (str(get(n, "plugin")) is not { } plugin || str(get(n, "title")) is not { } title || jsTrim(title) == "")
        {
            return null;
        }
        var @out = new Dictionary<string, object?> { ["plugin"] = jsSlice(plugin, maxPluginID), ["title"] = jsSlice(jsTrim(title), maxTitle) };
        if (str(get(n, "body")) is { } body && jsTrim(body) != "")
        {
            @out["body"] = jsSlice(jsTrim(body), maxBody);
        }
        return @out;
    }

    /// <summary>A hook event as kept and shown: what a plugin says of a Stop cut to what a notification holds, or left
    /// out. The latest events go to each browser that connects in one message, which long ones would make too long.
    /// </summary>
    internal static Dictionary<string, object?> boundedHook(Dictionary<string, object?> ev)
    {
        var @out = clone(ev);
        if (!ev.ContainsKey("notification"))
        {
            return @out;
        }
        @out.Remove("notification");
        if (pluginNotification(ev) is { } n)
        {
            @out["notification"] = n;
        }
        return @out;
    }

    /// <summary>ev.summary || undefined.</summary>
    internal static object? orUndefined(object? v) => truthy(v) ? v : undefined;

    /// <summary>The notification a hook event deserves, or null.</summary>
    internal static Dictionary<string, object?>? notificationFor(string machine, object? ev, object? session, string id)
    {
        string sessionID = strOr(get(ev, "sessionId"));
        string label = sessionLabel(session, sessionID);
        var n = new Dictionary<string, object?>
        {
            ["id"] = id,
            ["machine"] = machine,
            ["sessionId"] = sessionID,
            ["at"] = orNull(get(ev, "at")),
            ["read"] = false,
        };
        Dictionary<string, object?> done(string kind, string title, object? body)
        {
            n["kind"] = kind;
            n["title"] = title;
            set(n, "body", body);
            return n;
        }
        string @event = strOr(get(ev, "event"));
        string notificationType = strOr(get(ev, "notificationType"));
        if (@event == "Stop")
        {
            if (pluginNotification(ev) is { } said)
            {
                n["plugin"] = said["plugin"];
                return done("done", (string)said["title"]!, said.TryGetValue("body", out var body) ? body : undefined);
            }
            return done("done", label + " の応答が終わりました", orUndefined(get(ev, "summary")));
        }
        if (@event == "StopFailure")
        {
            return done("error", label + " がエラーで止まりました", orUndefined(get(ev, "summary")));
        }
        if (@event == "Notification" && notificationType == "permission_prompt")
        {
            // Claude Code says "needs your permission" for a question or a plan too; the request it is about says which.
            object? r = undefined;
            if (array(get(session, "permissionRequests")) is { Count: > 0 } requests)
            {
                r = requests[^1];
            }
            switch (strOr(get(r, "toolName")))
            {
                case "AskUserQuestion":
                    return done("permission", label + " が質問しています", truthy(get(r, "questions")) ? orUndefined(get(r, "summary")) : undefined);
                case "ExitPlanMode":
                    return done("permission", label + " が計画の承認を待っています", defined(get(r, "plan")) ? orUndefined(get(r, "summary")) : undefined);
            }
            return done("permission", label + " が権限の確認を待っています", orUndefined(get(ev, "summary")));
        }
        if (@event == "Notification" && notificationType == "idle_prompt")
        {
            return done("idle", label + " が入力を待っています", orUndefined(get(ev, "summary")));
        }
        return null;
    }

    internal sealed class gateState
    {
        /// <summary>The session has been reported waiting for input (a Stop, StopFailure or idle_prompt) since it last did
        /// anything.</summary>
        internal bool told;

        /// <summary>The turn going on began with a prompt Claude Code submitted by itself (HookEvent.automatic).</summary>
        internal bool automatic;

        /// <summary>The id of the last notification of the session.</summary>
        internal string last = "";
    }

    /// <summary>Keeps notifications that only repeat what the user knows from reaching them (#91), per session:
    ///
    /// - idle_prompt comes 60 s after the session last did anything, also when that was a reply that a Stop already
    ///   reported. It is dropped when the session has been reported waiting since its last hook of any other kind.
    /// - A turn that Claude Code began by itself ends in a Stop with no input from the user. Its notification is dropped
    ///   while the session's last one is still unread.
    ///
    /// Kept in memory only.</summary>
    internal sealed class notificationGate
    {
        readonly Dictionary<string, gateState> sessions = new(StringComparer.Ordinal);

        /// <summary>The id of the last notification sent for a session ("" for none), to know beforehand whether it is
        /// still unread.</summary>
        internal string lastOf(string machine, string sessionID) =>
            sessions.TryGetValue(machine + "/" + sessionID, out var s) ? s.last : "";

        /// <summary>Whether to send n (made of ev, null for none); unread says whether a notification is still unread.
        /// </summary>
        internal bool pass(string machine, object? ev, Dictionary<string, object?>? n, Func<string, bool> unread)
        {
            string key = machine + "/" + strOr(get(ev, "sessionId"));
            string @event = strOr(get(ev, "event"));
            if (@event == "SessionEnd")
            {
                sessions.Remove(key);
                return n is not null;
            }
            if (!sessions.TryGetValue(key, out var s))
            {
                s = new gateState();
                sessions[key] = s;
            }
            bool send = n is not null;
            if (@event == "UserPromptSubmit")
            {
                s.told = false;
                s.automatic = isTrue(get(ev, "automatic"));
            }
            else if (@event == "Stop" || @event == "StopFailure")
            {
                // A failure is notified even in a turn of its own: it may need the user. So is what a plugin says of this
                // turn: it is news, whoever began the turn.
                bool plugin = n?.ContainsKey("plugin") ?? false;
                if (@event == "Stop" && !plugin && s.automatic && s.last != "" && unread(s.last))
                {
                    send = false;
                }
                s.automatic = false;
                s.told = true;
            }
            else if (@event == "Notification" && strOr(get(ev, "notificationType")) == "idle_prompt")
            {
                if (s.told)
                {
                    send = false;
                }
                s.told = true;
            }
            else
            {
                s.told = false;
            }
            if (send && n?.GetValueOrDefault("id") is string id)
            {
                s.last = id;
            }
            return send;
        }
    }
}
