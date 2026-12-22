// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"context"
	"errors"
	"sort"
	"time"
)

// A gasho-daemon that can follow the Gasho server to another port says canFollowHub: true in its capabilities
// (4rtofl/Gasho.Daemon#50): when the URL it keeps (daemon.json's server) answers no more, or is gasho-web's, it asks
// /.well-known/gasho-hub and keeps the URL it is given. One connected by GASHO_HUB_URL says false (it cannot change
// that), and one older than that says nothing. An update to a version that moves the Gasho server off gasho-web's
// port waits until every gasho-daemon connected follows (package selfupdate).
//
// It follows only on the host it registered with: to another port, or from http:// to https://
// (4rtofl/Gasho.Daemon#389). The move an update waits for is such a one, so true is enough for it. To any other URL
// (another host, or https:// to http://, as web.env's GASHO_HUB_URL may name one) one that says true does not follow
// either: it is registered again by hand, as the update says (selfupdate.NotFollowingError).

// NotFollowing is a connected gasho-daemon that would not find the Gasho server once it moves.
type NotFollowing struct {
	// Name is its working server's name.
	Name string
	// Said: it said canFollowHub false (a gasho-daemon new enough to follow, connected by GASHO_HUB_URL); else it said
	// nothing (a gasho-daemon too old to follow).
	Said bool
}

// followsHubSaid keeps what a gasho-daemon's capabilities say of canFollowHub.
func (h *Hub) followsHubSaid(m, msg map[string]any) {
	id, ok := str(m["id"])
	if !ok {
		return
	}
	switch v := get(msg, "canFollowHub").(type) {
	case bool:
		h.followsHub[id] = v
	default:
		delete(h.followsHub, id)
	}
}

// ErrNoAnswer: the relay did not take the question in time (it is stopping, or too busy).
var ErrNoAnswer = errors.New("Gasho サーバーの中継から答えがありませんでした。")

// DaemonsNotFollowing is the connected gasho-daemons that do not say canFollowHub: true, by name; once the relay has
// ended (Wait), ErrStopped at once.
func (h *Hub) DaemonsNotFollowing(ctx context.Context) ([]NotFollowing, error) {
	answer := make(chan []NotFollowing, 1)
	h.enqueue(func() error {
		list := []NotFollowing{}
		for id := range h.daemons {
			follows, said := h.followsHub[id]
			if follows {
				continue
			}
			name := id
			if m := h.machines[id]; m != nil {
				if n, ok := str(m["name"]); ok && n != "" {
					name = n
				}
			}
			list = append(list, NotFollowing{Name: name, Said: said})
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
		answer <- list
		return nil
	})
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case list := <-answer:
		return list, nil
	case <-h.done:
		// The event loop has ended (Wait): what it answered before, if anything.
		select {
		case list := <-answer:
			return list, nil
		default:
			return nil, ErrStopped
		}
	case <-ctx.Done():
		return nil, ErrNoAnswer
	}
}
