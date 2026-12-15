// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"fmt"
	"maps"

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
// changed the headings here: a screen that still runs it (one not updated yet) loses nothing it does meanwhile.
func (h *Hub) headingsFromPlugin(plugin, key string) error {
	if plugin != headings.Plugin || (key != headings.PluginTitles && key != headings.PluginPlaced) {
		return nil
	}
	own, err := headings.Own(h.ctx)
	if err != nil || own {
		return err
	}
	if err := headings.FromPlugin(h.ctx); err != nil {
		return err
	}
	return h.headingsChanged()
}

// onHeadingMessage is a browser's heading.add, heading.rename, heading.move, heading.remove or worktree.place.
func (h *Hub) onHeadingMessage(c *conn, t string, msg map[string]any) error {
	rid, ok := str(msg["requestId"])
	if !ok || rid == "" || jsLen(rid) > 100 {
		return nil
	}
	result, err := h.headingCommand(t, msg)
	if err != nil {
		return err
	}
	h.serverResult(c, rid, result)
	return nil
}

func (h *Hub) headingCommand(t string, msg map[string]any) (map[string]any, error) {
	id, _ := str(get(msg, "id"))
	switch t {
	case "heading.add":
		title, wrong := headingTitleOf(get(msg, "title"))
		if wrong != "" {
			return failed(wrong), nil
		}
		added, err := headings.Add(h.ctx, title)
		if err != nil {
			return nil, err
		}
		if added == "" {
			return failed(fmt.Sprintf("見出しは%d個までです。", headings.MaxHeadings)), nil
		}
		if err := h.headingsTakenOver(); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "headingId": added}, nil
	case "heading.rename":
		title, wrong := headingTitleOf(get(msg, "title"))
		if wrong != "" {
			return failed(wrong), nil
		}
		found, err := headings.Rename(h.ctx, id, title)
		if err != nil || !found {
			return failed(noHeading), err
		}
	case "heading.move":
		delta, _ := number(get(msg, "delta"))
		if delta != -1 && delta != 1 {
			return failed("並べ替えの向きが正しくありません。"), nil
		}
		found, err := headings.Move(h.ctx, id, int(delta))
		if err != nil || !found {
			return failed(noHeading), err
		}
	case "heading.remove":
		found, _, err := headings.Remove(h.ctx, id)
		if err != nil || !found {
			return failed(noHeading), err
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
		found, err := headings.Place(h.ctx, machine, strOr(path), into)
		if err != nil || !found {
			return failed(noHeading), err
		}
		if err := headings.TakeOver(h.ctx); err != nil {
			return nil, err
		}
		return succeeded(), h.worktreesPlaced()
	}
	return succeeded(), h.headingsTakenOver()
}

// headingsTakenOver records that a browser changed the headings here, and tells every browser.
func (h *Hub) headingsTakenOver() error {
	if err := headings.TakeOver(h.ctx); err != nil {
		return err
	}
	return h.headingsChanged()
}
