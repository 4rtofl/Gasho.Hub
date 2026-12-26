// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
)

// What the daemon parts of plugins do on GitHub, for the operations log, and the images they show (plugin API 2.2,
// 4rtofl/Gasho.Hub#403).

// askedKeep is how long it is known who asked a working server for what a plugin does: past the longest it may take (the
// time of a method), as a part may go on once it answered.
const askedKeep = 10 * time.Minute

// asker is who asked a working server for what a plugin does (a plugin.view.event or a plugin.request): a browser, or
// "hub" for its hub part, about session ("" for none).
type asker struct {
	machine, plugin, session, by string
}

// askedBy keeps who made the request id, for askedKeep.
func (h *Hub) askedBy(id string, a asker) {
	h.plugins.asked[id] = a
	h.after(askedKeep, func() { delete(h.plugins.asked, id) })
}

// onPluginOperation is a gasho-daemon's plugin.operation: something a plugin's daemon part wrote on GitHub, recorded in
// one line as a call of a method is, with who made the request it came of; without, when that is not known.
func (h *Hub) onPluginOperation(machine string, msg map[string]any) {
	entry, ok := h.pluginEntry(get(msg, "plugin"))
	if !ok {
		return
	}
	s, _ := str(get(msg, "summary"))
	summary := jsSlice(strings.Join(strings.Fields(s), " "), 300)
	if summary == "" {
		return
	}
	rid, _ := str(get(msg, "requestId"))
	a := h.plugins.asked[rid]
	who := "via " + entry.ID
	if a.machine == machine && a.plugin == entry.ID {
		who = "by " + a.by + " " + who
	} else {
		a = asker{}
	}
	h.audit(map[string]any{
		"machine": machine, "sessionId": a.session, "event": "Gasho:plugin.call", "at": now(),
		"summary": fmt.Sprintf("%s：%s (%s)", entry.Name(), summary, who),
	})
}

// IsAssetName says whether s names an image a plugin shows: its SHA-256, 64 lowercase hex digits.
func IsAssetName(s string) bool {
	return len(s) == 64 && strings.Trim(s, "0123456789abcdef") == ""
}

// PluginAsset reads a part of an image that the daemon part of a plugin shows from a working server
// (plugin.asset.get), for /plugin-assets/, as Media reads one of a session's files. Only a gasho-daemon of plugin API 2.2
// is asked, for a plugin that is enabled.
func (h *Hub) PluginAsset(machine, plugin, name string, offset, length int64) MediaAnswer {
	return h.awaitMedia(func(done chan<- MediaAnswer) error {
		if !IsAssetName(name) {
			done <- mediaFailed(http.StatusNotFound, "画像の指定が正しくありません。")
			return nil
		}
		if offset < 0 || length < 0 || length > MaxMediaPart {
			done <- mediaFailed(http.StatusBadRequest, "読む範囲の指定が正しくありません。")
			return nil
		}
		entry, ok := h.pluginEntry(plugin)
		if !ok || entry.Old != nil {
			done <- mediaFailed(http.StatusNotFound, whyNoPlugin(entry))
			return nil
		}
		enabled, err := plugins.Enabled(h.ctx, entry.ID)
		if err != nil {
			done <- mediaFailed(http.StatusInternalServerError, "読めませんでした。")
			return err
		}
		daemon := h.daemons[machine]
		switch {
		case !enabled:
			done <- mediaFailed(http.StatusForbidden, entry.Name()+" は無効です。")
		case daemon == nil:
			done <- mediaFailed(http.StatusServiceUnavailable, "この working server はオフラインです。")
		case !h.takesViews(machine):
			done <- mediaFailed(http.StatusServiceUnavailable, oldDaemon)
		default:
			h.askMedia(daemon, map[string]any{"type": "plugin.asset.get", "plugin": entry.ID, "name": name},
				&pendingMedia{machine: machine, answer: "plugin.asset", offset: offset, length: length, done: done})
		}
		return nil
	})
}
