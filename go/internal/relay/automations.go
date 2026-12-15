// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// The automations of a working server (4rtofl/Gasho.Epic#251, docs/automations.md): gasho-daemon keeps them and tells
// their list (automations → MachineInfo.automations); a browser pauses or resumes one and reads what they started
// (automation.set, automation.runs), relayed to the gasho-daemon that has them. The screens call them Reactions
// (4rtofl/Gasho.Epic#823): a browser makes one (a draft, with its conversation's session), renames it or changes its
// emoji, removes it, runs it now and has its conversation's session started again when it is gone (automation.create,
// automation.edit, automation.remove, automation.run, automation.chat), relayed to a gasho-daemon that says
// canReactions.

import "fmt"

const (
	maxAutomationID   = 100
	maxAutomationRuns = 500
	maxAutomationName = 80
	maxEmoji          = 32
	maxRunSummary     = 4000
	automationsTooOld = "自動処理を扱えません。gasho-daemon を更新してください。"
	reactionsTooOld   = "Reactions を扱えません。gasho-daemon を更新してください。"
)

// automationCommands are the commands about automations; each answers with command.result.
var automationCommands = []string{
	"automation.set", "automation.runs", "automation.create", "automation.edit", "automation.remove", "automation.run", "automation.chat",
}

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
	name := func() string {
		if s, ok := str(v("name")); ok && jsTrim(s) != "" && jsLen(s) <= maxAutomationName && !hasControl(s) {
			return ""
		}
		return "名前は 1〜80 文字で入れてください。"
	}
	const wrongEmoji = "絵文字の指定が正しくありません。"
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
	case "automation.create":
		if e := name(); e != "" {
			return e
		}
		if defined(v("emoji")) && !isEmoji(v("emoji")) {
			return wrongEmoji
		}
	case "automation.edit":
		if e := id(); e != "" {
			return e
		}
		if defined(v("name")) {
			if e := name(); e != "" {
				return e
			}
		}
		// null takes the emoji away: the initials of the name are shown in its place.
		if e := v("emoji"); defined(e) && e != nil && !isEmoji(e) {
			return wrongEmoji
		}
	case "automation.remove", "automation.run", "automation.chat":
		return id()
	}
	return ""
}

// isEmoji is one emoji: a string of 1 to maxEmoji UTF-16 units, with no space or control character, that is a flag
// (two regional indicators), a keycap ([0-9#*], U+FE0F, U+20E3), or emoji joined by ZWJ, each one followed by its
// variation selectors, skin tones and tags. The base of each is in the blocks emoji are in (©, ®, ‼, ⁉, U+2100–U+2BFF,
// 〰, 〽, ㊗, ㊙, U+1F000–U+1FAFF): Go has no grapheme clusters nor the Emoji property, and this keeps a letter, a word
// and the invisible characters (U+200B and the like) out.
func isEmoji(v any) bool {
	s, ok := str(v)
	if !ok || s == "" || jsLen(s) > maxEmoji || hasControl(s) || hasSpace(s) {
		return false
	}
	rs := []rune(s)
	if len(rs) == 2 && isRegionalIndicator(rs[0]) && isRegionalIndicator(rs[1]) {
		return true
	}
	if r := rs[0]; r == '#' || r == '*' || r >= '0' && r <= '9' {
		rest := rs[1:]
		if len(rest) > 0 && rest[0] == 0xFE0F {
			rest = rest[1:]
		}
		return len(rest) == 1 && rest[0] == 0x20E3
	}
	base := true
	for _, r := range rs {
		switch {
		case base:
			if !isEmojiBase(r) {
				return false
			}
			base = false
		case r == 0x200D:
			base = true
		case !isEmojiExtender(r):
			return false
		}
	}
	return !base
}

func isRegionalIndicator(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }

func isEmojiBase(r rune) bool {
	switch {
	case r == 0xA9, r == 0xAE, r == 0x203C, r == 0x2049, r == 0x3030, r == 0x303D, r == 0x3297, r == 0x3299:
		return true
	case r >= 0x2100 && r <= 0x2BFF:
		return true
	case r >= 0x1F000 && r <= 0x1FAFF:
		return !isRegionalIndicator(r) && !(r >= 0x1F3FB && r <= 0x1F3FF)
	}
	return false
}

// isEmojiExtender is what may follow an emoji in the same one: a variation selector, a skin tone, a tag, the keycap.
func isEmojiExtender(r rune) bool {
	return r == 0xFE0E || r == 0xFE0F || r == 0x20E3 || r >= 0x1F3FB && r <= 0x1F3FF || r >= 0xE0020 && r <= 0xE007F
}

// automationSummary is what the audit trail says of a command about automations: automation.runs only reads, and is
// not written down.
func (h *Hub) automationSummary(machine string, cmd map[string]any) string {
	id := jsSlice(strOr(cmd["id"]), maxAutomationID)
	named := func(what string) string {
		if name := h.automationName(machine, id); name != "" {
			return fmt.Sprintf("%s %s (%s)", what, jsSlice(name, 300), id)
		}
		return what + " " + id
	}
	emoji := func() string {
		e, has := cmd["emoji"]
		switch {
		case !has:
			return ""
		case e == nil:
			return " [emoji: none]"
		}
		return " [emoji: " + jsSlice(strOr(e), maxEmoji) + "]"
	}
	switch strOr(cmd["type"]) {
	case "automation.set":
		if isTrue(cmd["enabled"]) {
			return named("[resume]")
		}
		return named("[pause]")
	case "automation.create":
		return "[create] " + jsSlice(strOr(cmd["name"]), 300) + emoji()
	case "automation.edit":
		renamed := ""
		if n, ok := str(cmd["name"]); ok {
			renamed = " [name: " + jsSlice(n, 300) + "]"
		}
		return named("[edit]") + renamed + emoji()
	case "automation.remove":
		return named("[remove]")
	case "automation.run":
		return named("[run]")
	case "automation.chat":
		return named("[chat]")
	}
	return ""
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

// automationRunOf is a run a gasho-daemon told as it was added or filled in (automationRun), or nil for what is not one
// (an object with its id and its automation's). It is not kept: the browsers are told it, and read the runs again
// through automation.runs. A summary longer than the gasho-daemon may write is cut there; the rest is passed on as it
// is.
func automationRunOf(v any) map[string]any {
	run, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	if _, ok := idOf(get(run, "id"), maxAutomationID); !ok {
		return nil
	}
	if _, ok := idOf(get(run, "automationId"), maxAutomationID); !ok {
		return nil
	}
	if s, ok := str(run["summary"]); ok && jsLen(s) > maxRunSummary {
		run["summary"] = jsSlice(s, maxRunSummary)
	}
	return run
}
