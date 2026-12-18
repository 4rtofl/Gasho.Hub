// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import "time"

// The messages a gasho-daemon sends to a session at a time (4rtofl/Gasho.Epic#849, the Beta feature
// scheduled-messages; docs/scheduled-messages.md). gasho-daemon keeps them and sends them; gasho-hub checks the
// commands (check.go), relays them only to a gasho-daemon that says canScheduleMessages (client.go), and keeps the list
// it tells (scheduledMessages) as MachineInfo.scheduledMessages, for the screens.

// scheduledMessagesOf is the list a gasho-daemon told, without what is not a scheduled message (an object with its id,
// its session, when it is sent and its state).
func scheduledMessagesOf(v any) []any {
	list, _ := array(v)
	kept := []any{}
	for _, m := range list {
		if _, ok := idOf(get(m, "id"), maxScheduledID); !ok {
			continue
		}
		if s, ok := str(get(m, "sessionId")); !ok || s == "" || jsLen(s) > maxSessionID {
			continue
		}
		if _, ok := safeInteger(get(m, "sendAt")); !ok {
			continue
		}
		if _, ok := str(get(m, "state")); !ok {
			continue
		}
		kept = append(kept, m)
	}
	return kept
}

// sendAtTag is "[at: <time in UTC>]" for the operations log.
func sendAtTag(v any) string {
	at, ok := safeInteger(v)
	if !ok {
		return ""
	}
	return "[at: " + time.UnixMilli(at).UTC().Format("2006-01-02T15:04Z") + "]"
}
