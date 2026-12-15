// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package sidebaritems is the arrangement of the sidebar's items (4rtofl/Gasho.Epic#768): the order the person put the
// items in (order: the items' ids) and the items a plugin added that they hid (hidden: ids), kept in hub.db so that
// every browser and every screen (Web, GPUI) shows the same sidebar.
//
// The ids are the screens' (home, devices, plugins, automations, beta, plugin:<plugin's id>:<item's id>): the Gasho
// server does not read them, and keeps the ids it does not know (a plugin removed since, an item of another screen
// only). Both lists are kept in sidebar_items (list, position, id). With no row, nobody has changed the sidebar: the
// screens show their default order, and ServerInfo has no sidebarItems.

namespace Gasho.Hub.SidebarItems;

using Gasho.Hub.Db;

public static partial class sidebaritems
{
    /// <summary>The most characters (UTF-16 units, as the screens count them) of an item's id.</summary>
    public const int MaxID = 200;

    /// <summary>The most ids of each list.</summary>
    public const int MaxItems = 200;

    /// <summary>How the ids that may be hidden begin: only an item a plugin added may be hidden.</summary>
    public const string HiddenPrefix = "plugin:";

    /// <summary>The arrangement of the sidebar's items.</summary>
    public record struct Items
    {
        /// <summary>The items' ids, in the order the person put them in (json: order).</summary>
        public List<string> Order { get; set; }

        /// <summary>The ids of the items a plugin added that the person hid (json: hidden).</summary>
        public List<string> Hidden { get; set; }
    }

    /// <summary>The arrangement kept; null when nobody has changed it (the default).</summary>
    public static Items? Get(db.DB ctx) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Keeps the arrangement as it is (the relay checks it: each id once in each list, within the limits); both
    /// lists empty go back to the default.</summary>
    public static void Set(db.DB ctx, Items items) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");
}
