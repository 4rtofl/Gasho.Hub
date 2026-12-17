// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"github.com/4rtofl/Gasho.Hub/go/internal/channel"
)

// The release channel (package channel, Gasho.Epic#261; docs/release-channel.md): the screen reads it in
// ServerInfo.releaseChannel and sets it with server.channel.set; each gasho-daemon is told it in release.channel as
// it connects and as it changes; gasho-web reads it from /api/health.

// storedChannel is the channel hub.db keeps (releaseChannel, in beta.go, is it as a word, Beta when it cannot be read).
func (h *Hub) storedChannel() (channel.Channel, error) {
	return channel.Get(h.ctx)
}

// releaseChannelMessage is what tells a gasho-daemon the channel.
func releaseChannelMessage(c channel.Channel) map[string]any {
	return map[string]any{"type": "release.channel", "channel": string(c)}
}

// setReleaseChannel is server.channel.set: keeps the channel and, when it changed, tells everyone (ChannelChanged).
func (h *Hub) setReleaseChannel(c *conn, rid any, msg map[string]any) error {
	word, _ := str(get(msg, "channel"))
	ch, ok := channel.Parse(word)
	if !ok {
		h.serverResult(c, rid, failed("チャネルの指定が正しくありません（beta か stable）。"))
		return nil
	}
	before, err := h.storedChannel()
	if err != nil {
		return err
	}
	if err := channel.Set(h.ctx, ch); err != nil {
		h.serverResult(c, rid, notSaved("チャネル", err))
		return err
	}
	if before != ch {
		if err := h.ChannelChanged(); err != nil {
			return err
		}
	}
	h.serverResult(c, rid, succeeded())
	return nil
}

// ChannelChanged tells everyone of the channel hub.db keeps now: the browsers (server), each gasho-daemon
// (release.channel), the Beta features, which are all off on Stable (beta), and the look-ups of the latest versions
// (Sources.ChannelChanged), which look them up again.
func (h *Hub) ChannelChanged() error {
	ch, err := h.storedChannel()
	if err != nil {
		return err
	}
	if err := h.broadcastServer(); err != nil {
		return err
	}
	msg := releaseChannelMessage(ch)
	for _, d := range h.daemonList() {
		h.send(d, msg)
	}
	if err := h.betaChanged(); err != nil {
		return err
	}
	if h.src.ChannelChanged != nil {
		go h.src.ChannelChanged()
	}
	return nil
}
