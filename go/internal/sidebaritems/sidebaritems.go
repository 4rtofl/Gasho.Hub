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
package sidebaritems

import (
	"context"

	"go.laravel.com/db"
)

const (
	// MaxID is the most characters (UTF-16 units, as the screens count them) of an item's id.
	MaxID = 200
	// MaxItems is the most ids of each list.
	MaxItems = 200
	// HiddenPrefix is how the ids that may be hidden begin: only an item a plugin added may be hidden.
	HiddenPrefix = "plugin:"

	listOrder  = "order"
	listHidden = "hidden"
)

// Items is the arrangement of the sidebar's items.
type Items struct {
	Order  []string `json:"order"`
	Hidden []string `json:"hidden"`
}

// Get is the arrangement kept; ok false when nobody has changed it (the default).
func Get(ctx context.Context) (Items, bool, error) {
	rows, err := db.Select[struct {
		List string `db:"list"`
		ID   string `db:"id"`
	}](ctx, "SELECT list, id FROM sidebar_items ORDER BY list, position")
	if err != nil || len(rows) == 0 {
		return Items{}, false, err
	}
	items := Items{Order: []string{}, Hidden: []string{}}
	for _, r := range rows {
		switch r.List {
		case listOrder:
			items.Order = append(items.Order, r.ID)
		case listHidden:
			items.Hidden = append(items.Hidden, r.ID)
		}
	}
	return items, true, nil
}

// Set keeps the arrangement as it is (the relay checks it: each id once in each list, within the limits); both lists
// empty go back to the default.
func Set(ctx context.Context, items Items) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Exec(ctx, "DELETE FROM sidebar_items"); err != nil {
			return err
		}
		for list, ids := range map[string][]string{listOrder: items.Order, listHidden: items.Hidden} {
			for k, id := range ids {
				if _, err := db.Exec(ctx, "INSERT INTO sidebar_items (list, position, id) VALUES (?, ?, ?)", list, k, id); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
