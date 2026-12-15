// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// The automations of a working server (4rtofl/Gasho.Epic#251, docs/automations.md): gasho-daemon keeps them and tells
// their list (automations → MachineInfo.automations); a browser pauses or resumes one and reads what they started
// (automation.set, automation.runs), relayed to the gasho-daemon that has them.

import "fmt"

const (
	maxAutomationID   = 100
	maxAutomationRuns = 500
	automationsTooOld = "自動処理を扱えません。gasho-daemon を更新してください。"
)

// automationCommands are the commands about automations; each answers with command.result.
var automationCommands = []string{"automation.set", "automation.runs"}

func isAutomationCommand(t string) bool { return oneOf(t, automationCommands) }

// validateAutomationCommand checks a command about automations: an error message, or "".
func validateAutomationCommand(cmd any) string {
	v := func(k string) any { return get(cmd, k) }
	id := func() string {
		if _, ok := idOf(v("id"), maxAutomationID); ok {
			return ""
		}
		return "自動処理の指定が正しくありません。"
	}
	switch strOr(v("type")) {
	case "automation.set":
		if e := id(); e != "" {
			return e
		}
		if !isBool(v("enabled")) {
			return "止めるか再開するかの指定が正しくありません。"
		}
	case "automation.runs":
		if defined(v("id")) {
			if e := id(); e != "" {
				return e
			}
		}
		if defined(v("limit")) {
			if n, ok := safeInteger(v("limit")); !ok || n < 1 || n > maxAutomationRuns {
				return "記録の数の指定が正しくありません。"
			}
		}
	}
	return ""
}

// automationSummary is what the audit trail says of a command about automations: automation.runs only reads, and is
// not written down.
func (h *Hub) automationSummary(machine string, cmd map[string]any) string {
	if strOr(cmd["type"]) != "automation.set" {
		return ""
	}
	what := "[pause]"
	if isTrue(cmd["enabled"]) {
		what = "[resume]"
	}
	id := jsSlice(strOr(cmd["id"]), maxAutomationID)
	if name := h.automationName(machine, id); name != "" {
		return fmt.Sprintf("%s %s (%s)", what, jsSlice(name, 300), id)
	}
	return what + " " + id
}

// automationName is the name of an automation the working server told, or "".
func (h *Hub) automationName(machine, id string) string {
	list, _ := array(get(h.machines[machine], "automations"))
	for _, a := range list {
		if get(a, "id") == id {
			return strOr(get(a, "name"))
		}
	}
	return ""
}

// automationsOf is the list of automations a gasho-daemon told, without what is not an automation (an object with an
// id): the rest is passed on as it is, as repos is.
func automationsOf(v any) []any {
	list, _ := array(v)
	kept := []any{}
	for _, a := range list {
		if _, ok := idOf(get(a, "id"), maxAutomationID); ok && isObject(a) {
			kept = append(kept, a)
		}
	}
	return kept
}
