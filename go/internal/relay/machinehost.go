// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"reflect"

	"github.com/4rtofl/Gasho.Hub/go/internal/machinehost"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// ---- the machines things run on (4rtofl/Gasho.Epic#2165) ----
//
// A gasho-daemon (capabilities) and a gasho-senju (hello) say which machine they run on (MachineHost). The screens are
// told it with the working server, the Senju and the Gasho server itself (Sources.Server), and show those with the same
// mark as one machine. It is kept in hub.db: those offline as gasho-hub starts again are still one machine.

// machineHostOf is what a gasho-daemon or a gasho-senju said of its machine, with the fields a screen knows, each only
// when it is of its form; undefined when none is.
func machineHostOf(v any) any {
	host := map[string]any{}
	if mark, ok := str(get(v, "mark")); ok && machinehost.IsMark(mark) {
		host["mark"] = mark
	}
	switch os, _ := str(get(v, "os")); os {
	case "macos", "linux", "windows":
		host["os"] = os
	}
	if name, ok := str(get(v, "osName")); ok {
		if name = jsTrim(jsSlice(name, machinehost.MaxOSName)); name != "" && !hasControl(name) {
			host["osName"] = name
		}
	}
	if len(host) == 0 {
		return undefined
	}
	return host
}

// keepHost keeps the machine the device id runs on in hub.db, when it is not the one before.
func (h *Hub) keepHost(id string, before, host any) {
	if !defined(host) {
		host = nil
	}
	if reflect.DeepEqual(before, host) {
		return
	}
	said, _ := host.(map[string]any)
	h.kept("device_hosts", store.SetDeviceHost(h.ctx, id, said))
}
