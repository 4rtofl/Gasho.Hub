// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import "github.com/4rtofl/Gasho.Hub/go/internal/store"

// HandedOver tells the browsers and the gasho-daemons what a working server handed over (package handover), which is
// in hub.db by now: the headings and the settings are everyone's, the names and the places of the worktrees its own.
func (h *Hub) HandedOver(id string) {
	h.enqueue(func() error {
		if err := h.broadcastServer(); err != nil {
			return err
		}
		if h.machines[id] != nil {
			if err := h.worktreesKept(id); err != nil {
				return err
			}
			h.broadcastMachine(id)
		}
		if err := h.sendLaunchDefaults(); err != nil {
			return err
		}
		if err := h.sendAgentDefaults(); err != nil {
			return err
		}
		settings, err := h.orchestrationSettings()
		if err != nil {
			return err
		}
		for _, d := range h.daemonList() {
			h.send(d, orchestrationMessage(settings))
		}
		return nil
	})
}

// worktreesKept puts the names and the headings that hub.db has of a working server's worktrees on it.
func (h *Hub) worktreesKept(id string) error {
	names, err := store.WorktreeNames(h.ctx, id)
	if err != nil {
		return err
	}
	if names == nil {
		delete(h.machines[id], "worktreeNames")
	} else {
		h.machines[id]["worktreeNames"] = names
	}
	_, err = h.placeHeadings()
	return err
}
