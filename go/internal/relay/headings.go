// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"context"
	"fmt"
	"maps"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/headings"
)

// ---- 「手で決めた状態」: the headings of the sidebar's worktrees (package headings, 4rtofl/Gasho.Epic#221) ----
//
// The headings, in their order, are ServerInfo.headings ({ id, title }[]), told again to every browser (server) when
// one changes them. The heading each worktree was put in is MachineInfo.worktreeHeadings (the worktree's folder → the
// heading's id, absent when none is put in any), told again with its working server (machine), as worktreeNames is.
//
// A browser asks with heading.add (title), heading.rename (id, title), heading.move (id, delta -1 or 1),
// heading.remove (id: the worktrees put in it go back to 「その他」) and worktree.place (machine, path, heading: absent
// or null takes the worktree out of its heading), each with a requestId, answered with server.result once every browser
// was told; heading.add's result has the new heading's id (CommandResult.headingId).

const noHeading = "見出しが見つかりません。"

// headingTitleOf is a heading's title as a browser gave it, trimmed, or why it cannot be one.
func headingTitleOf(v any) (string, string) {
	s, ok := str(v)
	title := jsTrim(s)
	switch {
	case !ok || title == "":
		return "", "見出しの名前を入れてください。"
	case jsLen(title) > headings.MaxTitle:
		return "", fmt.Sprintf("見出しの名前は%d文字までです。", headings.MaxTitle)
	case hasControl(title):
		return "", "見出しの名前に改行や制御文字は使えません。"
	}
	return title, ""
}

// placeHeadings puts on each working server the heading each of its worktrees was put in (MachineInfo.worktreeHeadings);
// the working servers whose worktrees changed.
func (h *Hub) placeHeadings() ([]string, error) {
	placed, err := headings.Placed(h.ctx)
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, id := range h.order {
		m := h.machines[id]
		if m == nil {
			continue
		}
		was, _ := m["worktreeHeadings"].(map[string]any)
		now := placed[id]
		if maps.Equal(was, now) {
			continue
		}
		if now == nil {
			delete(m, "worktreeHeadings")
		} else {
			m["worktreeHeadings"] = now
		}
		changed = append(changed, id)
	}
	return changed, nil
}

// headingsChanged tells every browser the headings and where the worktrees are, as they are now.
func (h *Hub) headingsChanged() error {
	if err := h.broadcastServer(); err != nil {
		return err
	}
	return h.worktreesPlaced()
}

// worktreesPlaced tells every browser the working servers whose worktrees were put in other headings.
func (h *Hub) worktreesPlaced() error {
	changed, err := h.placeHeadings()
	if err != nil {
		return err
	}
	for _, id := range changed {
		h.broadcastMachine(id)
	}
	return nil
}

// headingsFromPlugin moves again what the plugin Worktree Status wrote to its shared values, as long as no browser has
// changed the headings here: a screen that still runs it (one not updated yet) loses nothing it does meanwhile. Whether
// it moved them: every browser is to be told then (headingsChanged).
func headingsFromPlugin(ctx context.Context, plugin, key string) (bool, error) {
	if plugin != headings.Plugin || (key != headings.PluginTitles && key != headings.PluginPlaced) {
		return false, nil
	}
	own, err := headings.Own(ctx)
	if err != nil || own {
		return false, err
	}
	return true, headings.FromPlugin(ctx)
}

// onHeadingMessage is a browser's heading.add, heading.rename, heading.move, heading.remove or worktree.place.
func (h *Hub) onHeadingMessage(c *conn, t string, msg map[string]any) error {
	rid, ok := str(msg["requestId"])
	if !ok || rid == "" || jsLen(rid) > 100 {
		return nil
	}
	result, err := h.headingCommand(t, msg)
	if result != nil {
		h.serverResult(c, rid, result)
	}
	return err
}

// headingCommand does what onHeadingMessage was asked: the answer (nil when there is none to give), and the error to
// log.
func (h *Hub) headingCommand(t string, msg map[string]any) (map[string]any, error) {
	id, _ := str(get(msg, "id"))
	result, what, refused := succeeded(), "見出し", noHeading
	// change makes the change; false when it cannot be made (refused).
	var change func(ctx context.Context) (bool, error)
	switch t {
	case "heading.add":
		title, wrong := headingTitleOf(get(msg, "title"))
		if wrong != "" {
			return failed(wrong), nil
		}
		refused = fmt.Sprintf("見出しは%d個までです。", headings.MaxHeadings)
		change = func(ctx context.Context) (bool, error) {
			added, err := headings.Add(ctx, title)
			result["headingId"] = added
			return added != "", err
		}
	case "heading.rename":
		title, wrong := headingTitleOf(get(msg, "title"))
		if wrong != "" {
			return failed(wrong), nil
		}
		change = func(ctx context.Context) (bool, error) { return headings.Rename(ctx, id, title) }
	case "heading.move":
		delta, _ := number(get(msg, "delta"))
		if delta != -1 && delta != 1 {
			return failed("並べ替えの向きが正しくありません。"), nil
		}
		change = func(ctx context.Context) (bool, error) { return headings.Move(ctx, id, int(delta)) }
	case "heading.remove":
		change = func(ctx context.Context) (bool, error) {
			found, _, err := headings.Remove(ctx, id)
			return found, err
		}
	case "worktree.place":
		machine, isString := str(get(msg, "machine"))
		if _, known := h.machines[machine]; !isString || !known {
			return failed("working server が見つかりません。"), nil
		}
		path := get(msg, "path")
		if wrong := folderError(path); wrong != "" {
			return failed(wrong), nil
		}
		heading := get(msg, "heading")
		into, isString := str(heading)
		if defined(heading) && heading != nil && (!isString || into == "") {
			return failed(noHeading), nil
		}
		what = "worktree を入れた見出し"
		change = func(ctx context.Context) (bool, error) { return headings.Place(ctx, machine, strOr(path), into) }
	}
	// The change and the record that a browser made one here are both kept or neither is: one answered as not kept can
	// be asked for again.
	done, err := db.TransactionValue(h.ctx, func(ctx context.Context) (bool, error) {
		if done, err := change(ctx); err != nil || !done {
			return false, err
		}
		return true, headings.TakeOver(ctx)
	})
	if err != nil {
		return notSaved(what, err), err
	}
	if !done {
		return failed(refused), nil
	}
	tell := h.headingsChanged
	if t == "worktree.place" {
		tell = h.worktreesPlaced
	}
	if err := tell(); err != nil {
		return nil, err
	}
	return result, nil
}
