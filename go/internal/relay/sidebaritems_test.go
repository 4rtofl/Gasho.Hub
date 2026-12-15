// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// sidebarItemsOf is ServerInfo.sidebarItems of a snapshot or a server message (nil when it has none).
func sidebarItemsOf(m map[string]any) any {
	return m["server"].(map[string]any)["sidebarItems"]
}

func sidebarItems(order, hidden []any) any {
	return map[string]any{"order": order, "hidden": hidden}
}

// ids is n ids of plugins' items.
func ids(n int) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = fmt.Sprintf("plugin:p:%d", i)
	}
	return out
}

// The order of the sidebar's items and those hidden are the Gasho server's: absent until someone changes them, told to
// every browser when one does, and kept over a restart; ids it does not know are kept as they are, each once
// (4rtofl/Gasho.Hub#198).
func TestTheSidebarItemsAreToldToEveryBrowserAndKept(t *testing.T) {
	h := start(t)
	_, _, pc, cookie := h.registered("1.24.0")
	phone := h.browserOf(cookie)
	if got := sidebarItemsOf(h.browserOfSnapshot(cookie)); got != nil {
		t.Fatalf("at first: %v", got)
	}

	pc.send(map[string]any{"type": "sidebarItems.set", "requestId": "a",
		"order":  []any{"plugin:just-chat:chat", "home", "devices", "home", "plugin:gone:x", "beta"},
		"hidden": []any{"plugin:kanban:board", "plugin:kanban:board", "plugin:gone:x"}})
	want := sidebarItems([]any{"plugin:just-chat:chat", "home", "devices", "plugin:gone:x", "beta"}, []any{"plugin:kanban:board", "plugin:gone:x"})
	for _, p := range []*peer{pc, phone} {
		if got := sidebarItemsOf(p.next("server")); !reflect.DeepEqual(got, want) {
			t.Fatalf("set: %v", got)
		}
	}
	if r := resultOf(t, pc, "a"); r["ok"] != true {
		t.Fatalf("set: %v", r)
	}

	h.restart()
	if got := sidebarItemsOf(h.browserOfSnapshot(cookie)); !reflect.DeepEqual(got, want) {
		t.Fatalf("after a restart: %v", got)
	}
}

// order [] and hidden [] go back to the default: sidebarItems is no longer told, after a restart too. Only one of the
// two empty is kept as it is.
func TestEmptyListsGoBackToTheDefault(t *testing.T) {
	h := start(t)
	_, _, pc, cookie := h.registered("1.24.0")
	set := func(rid string, order, hidden []any) any {
		t.Helper()
		pc.send(map[string]any{"type": "sidebarItems.set", "requestId": rid, "order": order, "hidden": hidden})
		got := sidebarItemsOf(pc.next("server"))
		if r := resultOf(t, pc, rid); r["ok"] != true {
			t.Fatalf("%s: %v", rid, r)
		}
		return got
	}
	if got := set("a", []any{}, []any{"plugin:p:x"}); !reflect.DeepEqual(got, sidebarItems([]any{}, []any{"plugin:p:x"})) {
		t.Fatalf("hidden only: %v", got)
	}
	if got := set("b", []any{}, []any{}); got != nil {
		t.Fatalf("back to the default: %v", got)
	}
	h.restart()
	if got := sidebarItemsOf(h.browserOfSnapshot(cookie)); got != nil {
		t.Fatalf("after a restart: %v", got)
	}
}

// What cannot be kept fails with why, and changes nothing: no server is told, and what was kept stays.
func TestSidebarItemsThatCannotBeKeptChangeNothing(t *testing.T) {
	h := start(t)
	_, _, pc, cookie := h.registered("1.24.0")
	phone := h.browserOf(cookie)
	kept := sidebarItems([]any{"devices", "home"}, []any{"plugin:p:x"})
	pc.send(map[string]any{"type": "sidebarItems.set", "requestId": "kept", "order": []any{"devices", "home"}, "hidden": []any{"plugin:p:x"}})
	pc.next("server")
	phone.next("server")
	resultOf(t, pc, "kept")

	long := "plugin:p:" + strings.Repeat("a", 200-len("plugin:p:"))
	for rid, msg := range map[string]map[string]any{
		"order too many":     {"order": ids(201), "hidden": []any{}},
		"hidden too many":    {"order": []any{}, "hidden": ids(201)},
		"too many, repeated": {"order": append(ids(200), "plugin:p:0"), "hidden": []any{}},
		"an empty id":        {"order": []any{"home", ""}, "hidden": []any{}},
		"an empty hidden":    {"order": []any{}, "hidden": []any{""}},
		"an id too long":     {"order": []any{long + "b"}, "hidden": []any{}},
		"a hidden too long":  {"order": []any{}, "hidden": []any{long + "b"}},
		"not a string":       {"order": []any{"home", 1}, "hidden": []any{}},
		"hidden of Gasho":    {"order": []any{}, "hidden": []any{"devices"}},
		"hidden 'plugin'":    {"order": []any{}, "hidden": []any{"plugins"}},
		"no order":           {"hidden": []any{}},
		"no hidden":          {"order": []any{}},
		"order not a list":   {"order": "home", "hidden": []any{}},
		"hidden null":        {"order": []any{}, "hidden": nil},
	} {
		msg["type"], msg["requestId"] = "sidebarItems.set", rid
		pc.send(msg)
		if r := resultOf(t, pc, rid); r["ok"] != false || r["error"] == "" {
			t.Fatalf("%s: %v", rid, r)
		}
	}
	phone.notSent("server")
	if got := sidebarItemsOf(h.browserOfSnapshot(cookie)); !reflect.DeepEqual(got, kept) {
		t.Fatalf("kept: %v", got)
	}

	// At the limits, it is kept: 200 ids of 200 characters.
	at := make([]any, 200)
	for i := range at {
		at[i] = fmt.Sprintf("%s%03d", long[:197], i)
	}
	pc.send(map[string]any{"type": "sidebarItems.set", "requestId": "limits", "order": at, "hidden": at})
	if got := sidebarItemsOf(phone.next("server")); !reflect.DeepEqual(got, sidebarItems(at, at)) {
		t.Fatalf("at the limits: %v", got)
	}
	if r := resultOf(t, pc, "limits"); r["ok"] != true {
		t.Fatalf("at the limits: %v", r)
	}
}
