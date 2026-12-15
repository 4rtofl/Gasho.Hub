// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package headings is 「手で決めた状態」 of the sidebar's worktrees (4rtofl/Gasho.Epic#221), as go/internal/headings: the
// headings the person makes (進行中, レビュー待ち…), in their order, and the heading each worktree was put in, kept in
// hub.db for every browser. It was the plugin Worktree Status (worktree-status 1.0.0), which kept both in its shared
// values (plugin_shared: headings and placed); they are moved here (FromPlugin), with the headings' ids as they were.
//
// A heading is kept in headings (id, title, position); a worktree put in one, in worktree_headings (machine, path,
// heading): an attribute of the worktree, as worktree_names is its name. A worktree put in none, or in a heading
// removed since, has no row: the screen shows it under 「その他」. Nothing is forgotten for being old: a worktree removed
// from its disk keeps its row.
//
// go/internal/headings/headings.go. Heading writes itself as JSON (json.Marshaler) as Go's struct tags write it.

namespace Gasho.Hub.Headings;

using Gasho.Hub.Db;
using Gasho.Hub.Json;
using static Gasho.Hub.Db.db;

public static class headings
{
    /// <summary>A heading of 「手で決めた状態」. ID is kept when the heading is renamed: the screens keep the order the
    /// person dragged the categories into, and the folding, by it.</summary>
    public record struct Heading(string ID, string Title) : json.Marshaler
    {
        public readonly byte[] MarshalJSON()
        {
            var w = new ByteWriter(64);
            w.Write("{\"id\":"u8);
            w.Write(json.Stringify(ID));
            w.Write(",\"title\":"u8);
            w.Write(json.Stringify(Title));
            w.Write((byte)'}');
            return w.ToArray();
        }
    }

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

    /// <summary>Set (meta) once a browser has changed the headings or put a worktree in one here: from then on, what the
    /// plugin writes to its shared values is no longer moved here (FromPlugin).</summary>
    const string ownKey = "worktree_headings_own";

    /// <summary>The headings until someone changes them: the plugin's, with its ids.</summary>
    public static readonly IReadOnlyList<Heading> Defaults = [new("in-progress", "進行中"), new("in-review", "レビュー待ち")];

    /// <summary>The headings, in their order.</summary>
    public static List<Heading> List(DB ctx) =>
        Select(ctx, "SELECT id, title FROM headings ORDER BY position, id", r => new Heading(r.Str("id"), r.Str("title")));

    /// <summary>The heading each worktree was put in, by working server, then by the worktree's folder.</summary>
    public static Dictionary<string, Dictionary<string, object?>> Placed(DB ctx)
    {
        var rows = Select(ctx, "SELECT machine, path, heading FROM worktree_headings ORDER BY machine, path",
            r => (Machine: r.Str("machine"), Path: r.Str("path"), Heading: r.Str("heading")));
        var output = new Dictionary<string, Dictionary<string, object?>>(StringComparer.Ordinal);
        foreach (var (machine, path, heading) in rows)
        {
            if (!output.TryGetValue(machine, out var paths))
            {
                output[machine] = paths = new Dictionary<string, object?>(StringComparer.Ordinal);
            }
            paths[path] = heading;
        }
        return output;
    }

    /// <summary>Whether there is a heading with this id.</summary>
    public static bool Exists(DB ctx, string id) => SelectOne<long>(ctx, "SELECT count(*) FROM headings WHERE id = ?", id) > 0;

    /// <summary>Adds a heading at the end; its id, or "" when there are MaxHeadings already.</summary>
    public static string Add(DB ctx, string title) => TransactionValue(ctx, ctx =>
    {
        var list = List(ctx);
        if (list.Count >= MaxHeadings)
        {
            return "";
        }
        var taken = new HashSet<string>(StringComparer.Ordinal);
        foreach (var h in list)
        {
            taken.Add(h.ID);
        }
        string id = newID(taken);
        Exec(ctx, "INSERT INTO headings (id, title, position) VALUES (?, ?, (SELECT coalesce(max(position), -1) + 1 FROM headings))", id, title);
        return id;
    });

    /// <summary>An id no heading has, as the plugin made them (h-&lt;time&gt;-&lt;random&gt;).</summary>
    static string newID(HashSet<string> taken)
    {
        while (true)
        {
            var b = System.Security.Cryptography.RandomNumberGenerator.GetBytes(4);
            ulong n = (ulong)b[0] << 24 | (ulong)b[1] << 16 | (ulong)b[2] << 8 | b[3];
            string id = "h-" + base36((ulong)DateTimeOffset.UtcNow.ToUnixTimeMilliseconds()) + "-" + base36(n % (36 * 36 * 36 * 36));
            if (!taken.Contains(id))
            {
                return id;
            }
        }
    }

    /// <summary>strconv.FormatUint(n, 36).</summary>
    static string base36(ulong n)
    {
        const string digits = "0123456789abcdefghijklmnopqrstuvwxyz";
        var b = new System.Text.StringBuilder();
        do
        {
            b.Insert(0, digits[(int)(n % 36)]);
            n /= 36;
        }
        while (n > 0);
        return b.ToString();
    }

    /// <summary>Renames a heading; false when there is none with this id.</summary>
    public static bool Rename(DB ctx, string id, string title) => Exec(ctx, "UPDATE headings SET title = ? WHERE id = ?", title, id) > 0;

    /// <summary>Moves a heading up (-1) or down (1) by one; unchanged at the end it is moved past. False when there is
    /// none with this id.</summary>
    public static bool Move(DB ctx, string id, int delta) => TransactionValue(ctx, ctx =>
    {
        var list = List(ctx);
        int i = -1;
        for (int k = 0; k < list.Count; k++)
        {
            if (list[k].ID == id)
            {
                i = k;
            }
        }
        if (i < 0)
        {
            return false;
        }
        int j = i + delta;
        if (j < 0 || j >= list.Count)
        {
            return true;
        }
        (list[i], list[j]) = (list[j], list[i]);
        setOrder(ctx, list);
        return true;
    });

    /// <summary>Numbers the headings' positions in the order of list.</summary>
    static void setOrder(DB ctx, List<Heading> list)
    {
        for (int k = 0; k < list.Count; k++)
        {
            Exec(ctx, "UPDATE headings SET position = ? WHERE id = ?", (long)k, list[k].ID);
        }
    }

    /// <summary>Removes a heading, and takes the worktrees put in it out (they go back to 「その他」): the working
    /// servers of those worktrees. False when there is no heading with this id.</summary>
    public static (bool Found, List<string>? Machines) Remove(DB ctx, string id)
    {
        List<string>? machines = null;
        bool found = TransactionValue(ctx, ctx =>
        {
            if (Exec(ctx, "DELETE FROM headings WHERE id = ?", id) == 0)
            {
                return false;
            }
            machines = Select<string>(ctx, "SELECT DISTINCT machine FROM worktree_headings WHERE heading = ? ORDER BY machine", id);
            Exec(ctx, "DELETE FROM worktree_headings WHERE heading = ?", id);
            return true;
        });
        return (found, machines);
    }

    /// <summary>Puts a worktree in a heading, or takes it out ("": back to 「その他」); false when there is no heading
    /// with this id.</summary>
    public static bool Place(DB ctx, string machine, string path, string heading)
    {
        if (heading == "")
        {
            Exec(ctx, "DELETE FROM worktree_headings WHERE machine = ? AND path = ?", machine, path);
            return true;
        }
        return TransactionValue(ctx, ctx =>
        {
            if (!Exists(ctx, heading))
            {
                return false;
            }
            Exec(ctx, "INSERT INTO worktree_headings (machine, path, heading) VALUES (?, ?, ?) " +
                "ON CONFLICT(machine, path) DO UPDATE SET heading = excluded.heading", machine, path, heading);
            return true;
        });
    }

    /// <summary>Forgets where the worktrees of a working server whose registration was revoked were put.</summary>
    public static void ForgetMachine(DB ctx, string machine) => Exec(ctx, "DELETE FROM worktree_headings WHERE machine = ?", machine);

    /// <summary>Whether a browser has changed the headings, or put a worktree in one, here.</summary>
    public static bool Own(DB ctx) => SelectOne<long>(ctx, "SELECT count(*) FROM meta WHERE key = ?", ownKey) > 0;

    /// <summary>Records that a browser changed the headings or put a worktree in one here: what the plugin writes is no
    /// longer moved here.</summary>
    public static void TakeOver(DB ctx) => Exec(ctx, "INSERT INTO meta (key, value) VALUES (?, '1') ON CONFLICT(key) DO NOTHING", ownKey);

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
