// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"fmt"
	"slices"
	"strings"

	"github.com/4rtofl/Gasho.Hub/go/internal/sidebaritems"
)

// ---- The arrangement of the sidebar's items (package sidebaritems, 4rtofl/Gasho.Epic#768, docs/sidebar-items.md) ----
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

// sidebarIDsOf is a list of ids as a browser gave it, each once in the order it first came, or why it cannot be one: a
// list of more than MaxItems (counted as given), an id that is not a string, empty or longer than MaxID, and in hidden,
// one of an item no plugin added.
func sidebarIDsOf(v any, hidden bool) ([]string, string) {
	list, ok := array(v)
	switch {
	case !ok:
		return nil, "サイドバーの項目の指定が正しくありません。"
	case len(list) > sidebaritems.MaxItems:
		return nil, fmt.Sprintf("サイドバーの項目は%d個までです。", sidebaritems.MaxItems)
	}
	out := []string{}
	for _, x := range list {
		id, ok := str(x)
		switch {
		case !ok:
			return nil, "サイドバーの項目の指定が正しくありません。"
		case id == "":
			return nil, "サイドバーの項目の ID が空です。"
		case jsLen(id) > sidebaritems.MaxID:
			return nil, fmt.Sprintf("サイドバーの項目の ID は%d文字までです。", sidebaritems.MaxID)
		case hidden && !strings.HasPrefix(id, sidebaritems.HiddenPrefix):
			return nil, "隠せるのは、プラグインが足した項目だけです。"
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, ""
}

// sidebarItemsSet is a browser's sidebarItems.set, answered with server.result once every page was told.
func (h *Hub) sidebarItemsSet(c *conn, rid any, msg map[string]any) error {
	order, wrong := sidebarIDsOf(get(msg, "order"), false)
	if wrong != "" {
		h.serverResult(c, rid, failed(wrong))
		return nil
	}
	hidden, wrong := sidebarIDsOf(get(msg, "hidden"), true)
	if wrong != "" {
		h.serverResult(c, rid, failed(wrong))
		return nil
	}
	if err := sidebaritems.Set(h.ctx, sidebaritems.Items{Order: order, Hidden: hidden}); err != nil {
		h.serverResult(c, rid, notSaved("サイドバーの項目", err))
		return err
	}
	if err := h.broadcastServer(); err != nil {
		return err
	}
	h.serverResult(c, rid, succeeded())
	return nil
}
