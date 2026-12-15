// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package headings is 「手で決めた状態」 of the sidebar's worktrees (4rtofl/Gasho.Epic#221), as go/internal/headings: the
// headings the person makes (進行中, レビュー待ち…), in their order, and the heading each worktree was put in, kept in
// hub.db for every browser. It was the plugin Worktree Status (worktree-status 1.0.0), which kept both in its shared
// values (plugin_shared: headings and placed); they are moved here (FromPlugin), with the headings' ids as they were.
//
// FromPlugin is here already, as the migration worktree_headings runs it (4rtofl/Gasho.Hub#205); the rest is
// 4rtofl/Gasho.Hub#209's.

namespace Gasho.Hub.Headings;

using Gasho.Hub.Db;
using Gasho.Hub.Json;
using static Gasho.Hub.Db.db;

public static class headings
{
    /// <summary>A heading of 「手で決めた状態」. ID is kept when the heading is renamed: the screens keep the order the
    /// person dragged the categories into, and the folding, by it.</summary>
    public record struct Heading(string ID, string Title);

    /// <summary>The most characters of a heading's title (the screen shows a category's title up to this many).</summary>
    public const int MaxTitle = 80;

    /// <summary>The most headings kept.</summary>
    public const int MaxHeadings = 100;

    /// <summary>The most characters of a heading's id moved from the plugin.</summary>
    const int maxID = 100;

    /// <summary>The plugin the headings were moved from, and the keys of its shared values.</summary>
    public const string Plugin = "worktree-status";
    public const string PluginTitles = "headings";
    public const string PluginPlaced = "placed";

    /// <summary>The headings until someone changes them: the plugin's, with its ids.</summary>
    public static readonly IReadOnlyList<Heading> Defaults = [new("in-progress", "進行中"), new("in-review", "レビュー待ち")];

    /// <summary>The headings, in their order.</summary>
    public static List<Heading> List(DB ctx) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>The heading each worktree was put in, by working server, then by the worktree's folder.</summary>
    public static Dictionary<string, Dictionary<string, object?>> Placed(DB ctx) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Whether there is a heading with this id.</summary>
    public static bool Exists(DB ctx, string id) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Adds a heading at the end; its id, or "" when there are MaxHeadings already.</summary>
    public static string Add(DB ctx, string title) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Renames a heading; false when there is none with this id.</summary>
    public static bool Rename(DB ctx, string id, string title) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Moves a heading up (-1) or down (1) by one; unchanged at the end it is moved past. False when there is
    /// none with this id.</summary>
    public static bool Move(DB ctx, string id, int delta) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Removes a heading, and takes the worktrees put in it out (they go back to 「その他」): the working
    /// servers of those worktrees. False when there is no heading with this id.</summary>
    public static (bool Found, List<string>? Machines) Remove(DB ctx, string id) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Puts a worktree in a heading, or takes it out ("": back to 「その他」); false when there is no heading
    /// with this id.</summary>
    public static bool Place(DB ctx, string machine, string path, string heading) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Forgets where the worktrees of a working server whose registration was revoked were put.</summary>
    public static void ForgetMachine(DB ctx, string machine) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Whether a browser has changed the headings, or put a worktree in one, here.</summary>
    public static bool Own(DB ctx) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Records that a browser changed the headings or put a worktree in one here: what the plugin writes is no
    /// longer moved here.</summary>
    public static void TakeOver(DB ctx) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Makes the headings and the worktrees put in them those of the plugin Worktree Status (its shared values
    /// headings and placed, as its 1.0.0 wrote them), with their ids: its defaults when it has no headings, and none put
    /// in any when it has no placed. What cannot be read is left out: a heading without an id or a title, an id already
    /// taken, a worktree whose key is not a working server and an absolute folder, or one put in a heading that is not
    /// there. The plugin's values are left as they are, for an older screen that still runs it.</summary>
    public static void FromPlugin(DB ctx) => Transaction(ctx, ctx =>
    {
        var rows = Select(ctx, "SELECT key, value FROM plugin_shared WHERE plugin = ? AND key IN (?, ?)",
            r => (Key: r.Str("key"), Value: r.Str("value")), Plugin, PluginTitles, PluginPlaced);
        IReadOnlyList<Heading> list = Defaults;
        Dictionary<string, object?>? placed = null;
        foreach (var r in rows)
        {
            switch (r.Key)
            {
                case PluginTitles:
                    // json.Unmarshal into []any: an array, or null (no headings); anything else is an error, and the
                    // defaults stay.
                    if (json.TryUnmarshal(utf8.Encode(r.Value), out var v) && v is null or List<object?>)
                    {
                        list = pluginHeadings(v as List<object?> ?? []);
                    }
                    break;
                case PluginPlaced:
                    placed = json.TryUnmarshal(utf8.Encode(r.Value), out var p) ? p as Dictionary<string, object?> : null;
                    break;
            }
        }
        foreach (var q in (string[])["DELETE FROM worktree_headings", "DELETE FROM headings"])
        {
            Exec(ctx, q);
        }
        var known = new HashSet<string>(StringComparer.Ordinal);
        for (int k = 0; k < list.Count; k++)
        {
            Exec(ctx, "INSERT INTO headings (id, title, position) VALUES (?, ?, ?)", list[k].ID, list[k].Title, (long)k);
            known.Add(list[k].ID);
        }
        foreach (var (key, value) in placed ?? [])
        {
            var (machine, path, found) = strings.Cut(key, "\u001f");
            if (value is not string heading || !known.Contains(heading) || !found || machine == "" || !path.StartsWith('/'))
            {
                continue;
            }
            Exec(ctx, "INSERT INTO worktree_headings (machine, path, heading) VALUES (?, ?, ?) " +
                "ON CONFLICT(machine, path) DO UPDATE SET heading = excluded.heading", machine, path, heading);
        }
    });

    /// <summary>The headings of the plugin's value headings ({ id, title }[]) that can be read, in its order.</summary>
    static List<Heading> pluginHeadings(List<object?> v)
    {
        var output = new List<Heading>();
        var taken = new HashSet<string>(StringComparer.Ordinal);
        foreach (var x in v)
        {
            var o = x as Dictionary<string, object?>;
            string id = o?.GetValueOrDefault("id") as string ?? "";
            string title = strings.TrimSpace(o?.GetValueOrDefault("title") as string ?? "");
            if (id == "" || utf8.RuneCountInString(id) > maxID || taken.Contains(id) || title == "" || output.Count >= MaxHeadings)
            {
                continue;
            }
            if (utf8.RuneCountInString(title) > MaxTitle)
            {
                int i = 0;
                for (int n = 0; n < MaxTitle; n++)
                {
                    utf8.CodePoint(title, ref i);
                }
                title = title[..i];
            }
            taken.Add(id);
            output.Add(new Heading(id, title));
        }
        return output;
    }
}
