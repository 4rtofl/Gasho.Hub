// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The arrangement of the sidebar's items (package sidebaritems, 4rtofl/Gasho.Epic#768, docs/sidebar-items.md).
//
// The order the person put the sidebar's items in, and the items a plugin added that they hid, are
// ServerInfo.sidebarItems ({ order: string[], hidden: string[] }), absent while nobody has changed them (the screens
// show their default order). A browser changes them with sidebarItems.set (requestId, order, hidden), answered with
// server.result once every browser was told (server); order [] and hidden [] go back to the default. The ids are the
// screens': the Gasho server checks their form only, and keeps those it does not know.
//
// The Beta feature sidebar-items (docs/beta-features.md) is judged by the screens, page by page: the Gasho server keeps
// and tells the arrangement whatever the channel, as it does the headings of the worktrees, and a screen where the
// feature is not enabled neither sends sidebarItems.set nor reads sidebarItems.
//
// go/internal/relay/sidebaritems.go.

namespace Gasho.Hub.Relay;

using Gasho.Hub.SidebarItems;

public static partial class relay
{
    /// <summary>A list of ids as a browser gave it, each once in the order it first came, or why it cannot be one: a
    /// list of more than MaxItems (counted as given), an id that is not a string, empty or longer than MaxID, and in
    /// hidden, one of an item no plugin added.</summary>
    internal static (List<string>? IDs, string Wrong) sidebarIDsOf(object? v, bool hidden)
    {
        if (array(v) is not { } list)
        {
            return (null, "サイドバーの項目の指定が正しくありません。");
        }
        if (list.Count > sidebaritems.MaxItems)
        {
            return (null, $"サイドバーの項目は{sidebaritems.MaxItems}個までです。");
        }
        var output = new List<string>();
        foreach (object? x in list)
        {
            if (str(x) is not { } id)
            {
                return (null, "サイドバーの項目の指定が正しくありません。");
            }
            if (id == "")
            {
                return (null, "サイドバーの項目の ID が空です。");
            }
            if (jsLen(id) > sidebaritems.MaxID)
            {
                return (null, $"サイドバーの項目の ID は{sidebaritems.MaxID}文字までです。");
            }
            if (hidden && !id.StartsWith(sidebaritems.HiddenPrefix, StringComparison.Ordinal))
            {
                return (null, "隠せるのは、プラグインが足した項目だけです。");
            }
            if (!output.Contains(id))
            {
                output.Add(id);
            }
        }
        return (output, "");
    }

    public sealed partial class Hub
    {
        internal static readonly bool sidebarItemsSetTaken = Client(static (h, m) =>
        {
            if (m.RequestID() is string rid)
            {
                h.serverResult(m.Conn, rid, h.sidebarItemsSet(m.Msg));
            }
        }, "sidebarItems.set");

        /// <summary>A browser's sidebarItems.set: what to answer with server.result.</summary>
        Dictionary<string, object?> sidebarItemsSet(Dictionary<string, object?> msg)
        {
            var (order, wrong) = sidebarIDsOf(get(msg, "order"), false);
            if (wrong != "")
            {
                return failed(wrong);
            }
            (var hidden, wrong) = sidebarIDsOf(get(msg, "hidden"), true);
            if (wrong != "")
            {
                return failed(wrong);
            }
            sidebaritems.Set(ctx, new sidebaritems.Items { Order = order!, Hidden = hidden! });
            broadcastServer();
            return succeeded();
        }

        partial void serverInfoSidebarItems(Dictionary<string, object?> info)
        {
            // Absent while nobody has changed the sidebar's items: the screens show their default order.
            if (sidebaritems.Get(ctx) is { } items)
            {
                info["sidebarItems"] = obj(("order", items.Order), ("hidden", items.Hidden));
            }
        }
    }
}
