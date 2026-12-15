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
// go/internal/relay/sidebaritems.go exports nothing; 4rtofl/Gasho.Hub#215 writes it.

namespace Gasho.Hub.Relay;

public static partial class relay
{
}
