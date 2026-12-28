// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"context"
	"time"
)

// What the staging stage asks of the relay (4rtofl/Gasho.Epic#614, docs/staging.md): when a person last did something
// on a screen, and how many sessions are taking a turn. The stage's front desk (a Durable Object of Gasho.Epic) puts a
// slot to sleep when no one has touched it for a while and no agent is at work.

// humanInputs are the messages from a browser that a person's action sends: a message sent to a session, a session
// launched, stopped, resumed, woken, renamed, forked or removed, a permission answered, a setting changed, a terminal
// typed in, a plugin added or set, and the like. What a page sends by itself, with no one at it, is not one: keeping
// the connection (ping, presence), saying what it takes (features, transcript.watch, push.subscribe), reading what it
// shows (machine.get, transcript.get, dir.get, file.get, git.graph.get, usage.get, token.days.get, plugin.catalog.get,
// latest.check and the listings session.history, session.skills, automation.runs, repo.cloneable, github.refs), marking the
// notifications it showed as read (notification.read), sizing a terminal (terminal.resize), what follows from showing a browser (browser.show, browser.resize,
// browser.frame.ack and what it asks of the page) or the HTML of a reply (html.open, html.close, html.show, html.layout,
// html.frame.ack, html.selection.get) and a plugin's own calls (plugin.request, plugin.shared). Nor is anything a gasho-daemon tells. A message counts whether or not it is then
// refused (invalid, or its working server offline): a person sent it all the same.
var humanInputs = map[string]bool{
	// Commands relayed to a working server, but the listings.
	"session.launch": true, "session.input": true, "session.cancelInput": true, "session.interrupt": true,
	"session.stopTask": true, "session.rename": true, "session.fork": true, "session.handoff": true, "session.remove": true,
	"session.resume": true, "session.wake": true, "session.end": true, "permission.answer": true,
	"folder.create": true, "repo.clone": true, "repo.register": true, "repo.unregister": true, "file.write": true,
	"worktree.remove": true, "daemon.update": true, "account.login.start": true, "account.login.code": true,
	"account.login.cancel": true, "account.logout": true, "account.default.set": true, "account.api.add": true,
	"account.cvp.set": true, "automation.set": true, "automation.create": true, "automation.edit": true, "automation.remove": true,
	"automation.run": true, "automation.chat": true,
	// The Gasho server's own settings and the screen's arrangement. beta.set and server.channel.set are not taken any
	// more (docs/compatibility.md), but an older screen's are still a person's.
	"beta.set": true, "hub.update": true, "server.channel.set": true, "defaultAgent.set": true,
	"homeNotificationKinds.set": true, "defaultEffort.set": true, "defaultModel.set": true, "agentDefault.set": true,
	"worktree.name": true, "heading.add": true, "heading.rename": true, "heading.move": true, "heading.remove": true,
	"worktree.place": true, "sidebarItems.set": true, "orchestration.set": true,
	// The browser of a session.
	"browser.open": true, "browser.close": true, "browser.tab.add": true, "browser.tab.close": true,
	"browser.tab.select": true, "browser.navigate": true, "browser.history": true, "browser.input": true,
	"browser.select.choose": true,
	"browser.control":       true, "browser.install": true, "browser.data.clear": true,
	// The HTML in a reply: not opening or closing it, which scrolling the conversation does.
	"html.page.select": true, "html.reload": true, "html.theme": true, "html.input": true, "html.select.choose": true,
	"html.source.get": true,
	// Terminals and plugins.
	"terminal.open": true, "terminal.input": true, "terminal.close": true, "terminal.end": true,
	"plugin.enable": true, "plugin.setting": true, "plugin.install": true, "plugin.update": true, "plugin.remove": true,
}

// noteInput keeps when a browser's message of type t came, if it is a person's action.
func (h *Hub) noteInput(t string) {
	if humanInputs[t] {
		h.lastUserInput.Store(now())
	}
}

// Idle is what the staging stage is told (GET /staging/idle).
type Idle struct {
	// LastUserInputAt is when a person last did something on a screen (Unix ms), 0 when no one has since the Gasho
	// server started.
	LastUserInputAt int64
	// BusySessions is how many sessions an agent is taking a turn in (status "busy"), on the working servers
	// connected. A session waiting for an answer is not one: it waits for a person.
	BusySessions int
}

// Idle tells when a person last did something and how many sessions are at work, as the event loop has them; once the
// relay has ended (Wait), ErrStopped at once.
func (h *Hub) Idle(ctx context.Context) (Idle, error) {
	busy := make(chan int, 1)
	h.enqueue(func() error {
		n := 0
		for id := range h.daemons {
			list, _ := array(get(h.machines[id], "sessions"))
			for _, s := range list {
				if strOr(get(s, "status")) == "busy" {
					n++
				}
			}
		}
		busy <- n
		return nil
	})
	t := time.NewTimer(5 * time.Second)
	defer t.Stop()
	select {
	case n := <-busy:
		return Idle{LastUserInputAt: h.lastUserInput.Load(), BusySessions: n}, nil
	case <-h.done:
		// The event loop has ended (Wait): what it answered before, if anything.
		select {
		case n := <-busy:
			return Idle{LastUserInputAt: h.lastUserInput.Load(), BusySessions: n}, nil
		default:
			return Idle{}, ErrStopped
		}
	case <-t.C:
		return Idle{}, context.DeadlineExceeded
	case <-ctx.Done():
		return Idle{}, ctx.Err()
	}
}
