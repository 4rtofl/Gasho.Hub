// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// 「手で決めた状態」: the headings of the sidebar's worktrees (package headings, 4rtofl/Gasho.Epic#221).
//
// The headings, in their order, are ServerInfo.headings ({ id, title }[]), told again to every browser (server) when
// one changes them. The heading each worktree was put in is MachineInfo.worktreeHeadings (the worktree's folder → the
// heading's id, absent when none is put in any), told again with its working server (machine), as worktreeNames is.
//
// A browser asks with heading.add (title), heading.rename (id, title), heading.move (id, delta -1 or 1),
// heading.remove (id: the worktrees put in it go back to 「その他」) and worktree.place (machine, path, heading: absent
// or null takes the worktree out of its heading), each with a requestId, answered with server.result once every browser
// was told; heading.add's result has the new heading's id (CommandResult.headingId).
//
// go/internal/relay/headings.go.

namespace Gasho.Hub.Relay;

using Gasho.Hub.Headings;

public static partial class relay
{
    internal const string noHeading = "見出しが見つかりません。";

    /// <summary>A heading's title as a browser gave it, trimmed, or why it cannot be one.</summary>
    internal static (string Title, string Wrong) headingTitleOf(object? v)
    {
        string? s = str(v);
        string title = jsTrim(s ?? "");
        if (s is null || title == "")
        {
            return ("", "見出しの名前を入れてください。");
        }
        if (jsLen(title) > headings.MaxTitle)
        {
            return ("", $"見出しの名前は{headings.MaxTitle}文字までです。");
        }
        if (hasControl(title))
        {
            return ("", "見出しの名前に改行や制御文字は使えません。");
        }
        return (title, "");
    }

    /// <summary>maps.Equal of what worktreeHeadings hold (a worktree's folder → a heading's id): null is empty.</summary>
    static bool samePlaces(Dictionary<string, object?>? a, Dictionary<string, object?>? b)
    {
        if ((a?.Count ?? 0) != (b?.Count ?? 0))
        {
            return false;
        }
        foreach (var (k, v) in a ?? [])
        {
            if (!b!.TryGetValue(k, out var w) || !Equals(v, w))
            {
                return false;
            }
        }
        return true;
    }

    public sealed partial class Hub
    {
        internal static readonly bool headingTaken = Client(static (h, m) => h.onHeadingMessage(m.Conn, m.Type, m.Msg),
            "heading.add", "heading.rename", "heading.move", "heading.remove", "worktree.place");

        /// <summary>Puts on each working server the heading each of its worktrees was put in
        /// (MachineInfo.worktreeHeadings); the working servers whose worktrees changed.</summary>
        internal List<string> placeHeadings()
        {
            var placed = headings.Placed(ctx);
            var changed = new List<string>();
            foreach (string id in order)
            {
                if (!machines.TryGetValue(id, out var m))
                {
                    continue;
                }
                var was = m.GetValueOrDefault("worktreeHeadings") as Dictionary<string, object?>;
                var now = placed.GetValueOrDefault(id);
                if (samePlaces(was, now))
                {
                    continue;
                }
                if (now is null)
                {
                    m.Remove("worktreeHeadings");
                }
                else
                {
                    m["worktreeHeadings"] = now;
                }
                changed.Add(id);
            }
            return changed;
        }

        /// <summary>Tells every browser the headings and where the worktrees are, as they are now.</summary>
        void headingsChanged()
        {
            broadcastServer();
            worktreesPlaced();
        }

        /// <summary>Tells every browser the working servers whose worktrees were put in other headings.</summary>
        void worktreesPlaced()
        {
            foreach (string id in placeHeadings())
            {
                broadcastMachine(id);
            }
        }

        /// <summary>Moves again what the plugin Worktree Status wrote to its shared values, as long as no browser has
        /// changed the headings here: a screen that still runs it (one not updated yet) loses nothing it does meanwhile.
        /// </summary>
        internal void headingsFromPlugin(string plugin, string key)
        {
            if (plugin != headings.Plugin || (key != headings.PluginTitles && key != headings.PluginPlaced))
            {
                return;
            }
            if (headings.Own(ctx))
            {
                return;
            }
            headings.FromPlugin(ctx);
            headingsChanged();
        }

        /// <summary>A browser's heading.add, heading.rename, heading.move, heading.remove or worktree.place.</summary>
        void onHeadingMessage(conn c, string t, Dictionary<string, object?> msg)
        {
            if (str(msg.GetValueOrDefault("requestId")) is not { } rid || rid == "" || jsLen(rid) > 100)
            {
                return;
            }
            serverResult(c, rid, headingCommand(t, msg));
        }

        Dictionary<string, object?> headingCommand(string t, Dictionary<string, object?> msg)
        {
            string id = str(get(msg, "id")) ?? "";
            switch (t)
            {
                case "heading.add":
                {
                    var (title, wrong) = headingTitleOf(get(msg, "title"));
                    if (wrong != "")
                    {
                        return failed(wrong);
                    }
                    string added = headings.Add(ctx, title);
                    if (added == "")
                    {
                        return failed($"見出しは{headings.MaxHeadings}個までです。");
                    }
                    headingsTakenOver();
                    return obj(("ok", true), ("headingId", added));
                }
                case "heading.rename":
                {
                    var (title, wrong) = headingTitleOf(get(msg, "title"));
                    if (wrong != "")
                    {
                        return failed(wrong);
                    }
                    if (!headings.Rename(ctx, id, title))
                    {
                        return failed(noHeading);
                    }
                    break;
                }
                case "heading.move":
                {
                    double delta = number(get(msg, "delta")) ?? 0;
                    if (delta != -1 && delta != 1)
                    {
                        return failed("並べ替えの向きが正しくありません。");
                    }
                    if (!headings.Move(ctx, id, (int)delta))
                    {
                        return failed(noHeading);
                    }
                    break;
                }
                case "heading.remove":
                    if (!headings.Remove(ctx, id).Found)
                    {
                        return failed(noHeading);
                    }
                    break;
                case "worktree.place":
                {
                    if (str(get(msg, "machine")) is not { } machine || !machines.ContainsKey(machine))
                    {
                        return failed("working server が見つかりません。");
                    }
                    object? path = get(msg, "path");
                    if (folderError(path) is var wrong && wrong != "")
                    {
                        return failed(wrong);
                    }
                    object? heading = get(msg, "heading");
                    string? into = str(heading);
                    if (defined(heading) && heading is not null && (into is null || into == ""))
                    {
                        return failed(noHeading);
                    }
                    if (!headings.Place(ctx, machine, strOr(path), into ?? ""))
                    {
                        return failed(noHeading);
                    }
                    headings.TakeOver(ctx);
                    worktreesPlaced();
                    return succeeded();
                }
            }
            headingsTakenOver();
            return succeeded();
        }

        /// <summary>Records that a browser changed the headings here, and tells every browser.</summary>
        void headingsTakenOver()
        {
            headings.TakeOver(ctx);
            headingsChanged();
        }

        partial void startHeadings() => placeHeadings();

        partial void serverInfoHeadings(Dictionary<string, object?> info) => info["headings"] = headings.List(ctx);
    }
}
