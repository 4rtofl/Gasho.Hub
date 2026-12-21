// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"bytes"
	"slices"

	"github.com/4rtofl/Gasho.Hub/go/internal/beta"
)

// ---- Beta features (package beta, 4rtofl/Gasho.Epic#262, docs/beta-features.md) ----
//
// Every browser is given the Beta features in its snapshot (beta). A page says what it is with features: web (the
// version of gasho-web that served it) and beta (the ids of the Beta features it knows); from then on it is sent beta
// again each time what it is told changes. A gasho-daemon says the ids it knows in its capabilities (betaFeatures);
// from then on it is sent beta (enabled: the ids enabled, the screen left out) each time they change. What is told
// changes when a browser turns a feature On or Off (beta.set: kept in hub.db, the same for every device), when the
// channel changes, and when a gasho-daemon connects, says its capabilities or goes.

const (
	// maxBetaIDs is the most ids a part's list is taken with.
	maxBetaIDs = 500
	maxVersion = 64
	// unknownBetaFeature is why beta.set is refused for an id the list of this Gasho server does not have.
	unknownBetaFeature = "この Beta 機能は、この Gasho サーバーの一覧にありません。Gasho サーバーを更新してください。"
)

// betaIDsOf is the ids of a list a part said, those that may be ids, each once; nil when it is not a list.
func betaIDsOf(v any) []string {
	list, ok := array(v)
	if !ok {
		return nil
	}
	out := []string{}
	for _, x := range list {
		if s, ok := str(x); ok && beta.IsID(s) && !slices.Contains(out, s) && len(out) < maxBetaIDs {
			out = append(out, s)
		}
	}
	return out
}

func versionOf(v any) string {
	if s, ok := str(v); ok && len(s) <= maxVersion {
		return s
	}
	return ""
}

// releaseChannel is the channel the Gasho server is on (4rtofl/Gasho.Epic#261, package channel): Beta when hub.db
// cannot be read.
func (h *Hub) releaseChannel() string {
	c, err := h.storedChannel()
	if err != nil {
		return beta.ChannelBeta
	}
	return string(c)
}

// betaSituation is what decides the Beta features for a page (web), or for the gasho-daemons (web nil).
func (h *Hub) betaSituation(web *beta.Part) beta.Situation {
	s := beta.Situation{Channel: h.releaseChannel(), Choices: h.betaChoices, Web: web}
	for _, id := range h.order {
		d := h.daemons[id]
		m := h.machines[id]
		if d == nil || m == nil {
			continue
		}
		s.Daemons = append(s.Daemons, beta.DaemonPart{
			Part:    beta.Part{Version: strOr(m["daemonVersion"]), Features: d.betaFeatures},
			Machine: id,
			Name:    strOr(m["name"]),
		})
	}
	return s
}

// betaInfo is what a browser is told of the Beta features: for a page that has not said what it is, as for one of no
// version.
func (h *Hub) betaInfo(c *conn) beta.Info {
	web := c.web
	if web == nil {
		web = &beta.Part{}
	}
	return h.betaList.States(h.betaSituation(web))
}

// sendBeta sends c what it is told of the Beta features, unless it was told that already.
func (h *Hub) sendBeta(c *conn) {
	var msg map[string]any
	if c.daemon {
		msg = map[string]any{"type": "beta", "enabled": h.betaList.Enabled(h.betaSituation(nil))}
	} else {
		msg = map[string]any{"type": "beta", "beta": h.betaInfo(c)}
	}
	text := encode(msg)
	if bytes.Equal(text, c.betaSent) {
		return
	}
	c.betaSent = text
	h.sendBytes(c, text)
}

// betaChanged tells the pages and the gasho-daemons that said what they are of the Beta features, where it changed.
func (h *Hub) betaChanged() error {
	for _, c := range h.clients {
		if c.web != nil {
			h.sendBeta(c)
		}
	}
	for _, d := range h.daemonList() {
		if d.betaFeatures != nil {
			h.sendBeta(d)
		}
	}
	h.senjuBetaChanged()
	// The hub parts run while wasm-plugins is On.
	if err := h.hubSync(); err != nil {
		return err
	}
	// What gasho-daemons are told to run holds the plugins' components while wasm-plugins is enabled for them.
	return h.wasmChanged()
}

// betaSaid takes what a page says of itself (features: web, beta); nothing when it says no beta.
func (h *Hub) betaSaid(c *conn, msg map[string]any) {
	ids := betaIDsOf(get(msg, "beta"))
	if ids == nil {
		return
	}
	c.web = &beta.Part{Version: versionOf(get(msg, "web")), Features: ids}
	c.betaSent = nil
	h.sendBeta(c)
}

// betaSet is a browser's beta.set (id, on: true, false, or null for the default), answered with server.result once
// every page and gasho-daemon was told.
func (h *Hub) betaSet(c *conn, msg map[string]any) error {
	rid, ok := str(msg["requestId"])
	if !ok || rid == "" || jsLen(rid) > 100 {
		return nil
	}
	id, _ := str(get(msg, "id"))
	if _, known := h.betaList.Find(id); !known {
		h.serverResult(c, rid, failed(unknownBetaFeature))
		return nil
	}
	var on *bool
	switch v := get(msg, "on"); v {
	case true, false:
		b := v.(bool)
		on = &b
	case nil:
	default:
		h.serverResult(c, rid, failed("on は true・false・null のどれかにしてください。"))
		return nil
	}
	if err := beta.Choose(h.ctx, id, on); err != nil {
		h.serverResult(c, rid, notSaved("Beta 機能の On/Off", err))
		return err
	}
	if on == nil {
		delete(h.betaChoices, id)
	} else {
		h.betaChoices[id] = *on
	}
	if err := h.betaChanged(); err != nil {
		return err
	}
	h.serverResult(c, rid, succeeded())
	return nil
}

// daemonBetaSaid takes the ids a gasho-daemon says in its capabilities (betaFeatures).
func (h *Hub) daemonBetaSaid(c *conn, msg map[string]any) {
	c.betaFeatures = betaIDsOf(get(msg, "betaFeatures"))
	if c.betaFeatures == nil {
		c.betaSent = nil
	}
}
