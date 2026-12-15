// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// notFollowing waits until the relay has taken in what was sent, and says who does not follow.
func (h *hubT) notFollowing(want []relay.NotFollowing) {
	h.t.Helper()
	var got []relay.NotFollowing
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		var err error
		if got, err = h.hub.DaemonsNotFollowing(context.Background()); err != nil {
			h.t.Fatal(err)
		}
		if reflect.DeepEqual(got, want) {
			return
		}
	}
	h.t.Fatalf("not following: %v, want %v", got, want)
}

func TestTheGashoDaemonsThatDoNotFollowTheGashoServerAreKnownByName(t *testing.T) {
	h := start(t)
	h.notFollowing([]relay.NotFollowing{})
	_, daemon, browser, _ := h.registered("0.41.0")
	// Connected, nothing said yet: an older gasho-daemon.
	h.notFollowing([]relay.NotFollowing{{Name: "ubuntu"}})
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canFollowHub": false})
	machine := browser.next("machine")["machine"].(map[string]any)
	if _, told := machine["canFollowHub"]; told {
		t.Fatalf("browsers are told canFollowHub: %v", machine)
	}
	h.notFollowing([]relay.NotFollowing{{Name: "ubuntu", Said: true}})
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canFollowHub": true})
	h.notFollowing([]relay.NotFollowing{})
	// Capabilities without it again: it is not taken as following.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true})
	h.notFollowing([]relay.NotFollowing{{Name: "ubuntu"}})
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canFollowHub": true})
	h.notFollowing([]relay.NotFollowing{})
	// Gone: not connected, nothing to wait for.
	daemon.c.CloseNow()
	browser.next("machine")
	h.notFollowing([]relay.NotFollowing{})
}
