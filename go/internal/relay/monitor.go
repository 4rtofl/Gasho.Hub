// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// The load of a working server (CPU, memory, GPUs, disks, network), which its gasho-daemon reads only while a screen
// watches it, sent to the screens that do (4rtofl/Gasho.Epic#2234). docs/monitor.md.
//
// Who watches is never counted up and down: it is looked for anew among the connections there are (monitorSync), so
// that no order of connecting, leaving and starting again leaves a gasho-daemon reading for no one, or not at all.

import (
	"encoding/json"
	"slices"
)

// maxMonitorSample is the most bytes of a sample passed on, as MonitorSample says; a larger one is dropped.
const maxMonitorSample = 16 << 10

// monitorWatch takes the working server a screen watches now, in place of the one before; without machine, it watches
// none. A machine that is not one is not taken: the screen keeps what it said.
func (h *Hub) monitorWatch(c *conn, msg map[string]any) {
	machine := ""
	if said := get(msg, "machine"); defined(said) {
		if machine = strOr(said); machine == "" {
			return
		}
	}
	before := c.monitorMachine
	c.monitorMachine = machine
	h.monitorSync(before)
	h.monitorSync(machine)
}

// monitorWatched is whether a screen connected watches a working server.
func (h *Hub) monitorWatched(machine string) bool {
	return slices.ContainsFunc(h.clients, func(c *conn) bool { return c.monitorMachine == machine })
}

// monitorSync has the gasho-daemon of a working server read its load, or read it no longer, as screens watch it: told
// as that changes, and only to one that said on this connection that it can.
func (h *Hub) monitorSync(machine string) {
	d := h.daemons[machine]
	if d == nil || !d.canMonitor {
		return
	}
	if on := h.monitorWatched(machine); on != d.monitorOn {
		d.monitorOn = on
		h.send(d, map[string]any{"type": "monitor.set", "on": on})
	}
}

// monitorSaid follows what a gasho-daemon says in its capabilities: it is asked for its load if it is watched, or its
// samples are over. One that was asked for it and says no longer that it can is told once to stop: it may still be
// reading, and nothing would stop it later.
func (h *Hub) monitorSaid(d *conn, msg map[string]any) {
	if !isTrue(get(msg, "canMonitor")) {
		if d.monitorOn {
			h.send(d, map[string]any{"type": "monitor.set", "on": false})
		}
		h.monitorEnded(d)
		return
	}
	d.canMonitor = true
	h.monitorSync(d.machine)
}

// monitorEnded is a gasho-daemon that sends no more samples, as its connection ended or was replaced, or it can no
// longer: the screens that watch it are told (machine.monitor without a sample) if it was sending them.
func (h *Hub) monitorEnded(d *conn) {
	on := d.monitorOn
	d.canMonitor, d.monitorOn = false, false
	if on {
		h.toMonitors(d.machine, obj("type", "machine.monitor", "machine", d.machine))
	}
}

// monitorSample passes a sample on, as it came, to the screens that watch the working server. One that no screen
// watches is told again to stop.
func (h *Hub) monitorSample(d *conn, sample json.RawMessage) {
	// A connection replaced may still have had some on their way.
	if h.daemons[d.machine] != d || !d.canMonitor {
		return
	}
	if !d.monitorOn {
		h.send(d, map[string]any{"type": "monitor.set", "on": false})
		return
	}
	if len(sample) > maxMonitorSample {
		return
	}
	if _, ok := finite(get(decode(sample), "at")); !ok {
		return
	}
	h.toMonitors(d.machine, map[string]any{"type": "machine.monitor", "machine": d.machine, "sample": sample})
}

// toMonitors sends a message to the screens that watch a working server.
func (h *Hub) toMonitors(machine string, msg map[string]any) {
	text := encode(msg)
	for _, c := range h.clients {
		if c.monitorMachine == machine {
			h.sendBytes(c, text)
		}
	}
}
