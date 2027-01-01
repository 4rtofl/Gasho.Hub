// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// Setting a working server up from a screen (4rtofl/Gasho.Epic#2163): the commands that look at the agents, Git and the
// GitHub CLI there, install them, set Git's identity and log the GitHub CLI in, and what gasho-daemon tells of them.
//
// What is told of a tool can hold the code of a login and Git's e-mail address. It is passed on and kept nowhere: not in
// MachineInfo, which hub.db has, nor in the operations log, nor in gasho-hub's log. docs/setup-tools.md.

import "strings"

const (
	maxGitName  = 200
	setupTooOld = "ソフトの導入とログインを扱えません。gasho-daemon を更新してください。"
)

// setupCommands are the commands about the tools; each answers with command.result.
var setupCommands = []string{"setup.get", "setup.install", "setup.git", "setup.github.login", "setup.github.login.cancel"}

// setupTools are the tools, as SetupToolId has them.
var setupTools = []string{"claude", "codex", "antigravity", "qwen", "git", "gh"}

func isSetupCommand(t string) bool { return oneOf(t, setupCommands) }

// validateSetupCommand checks a command about the tools: an error message, or "". Whether the person agreed to a tool's
// terms is gasho-daemon's to ask for.
func validateSetupCommand(cmd any) string {
	v := func(k string) any { return get(cmd, k) }
	// plain is v(k) without the spaces around it: 1 to max characters, none of them a control character, "<" or ">".
	plain := func(k string, max int) (string, bool) {
		s, ok := str(v(k))
		s = jsTrim(s)
		return s, ok && s != "" && jsLen(s) <= max && !hasControl(s) && !strings.ContainsAny(s, "<>")
	}
	switch strOr(v("type")) {
	case "setup.install":
		if !oneOf(v("tool"), setupTools) {
			return "ソフトの指定が正しくありません。"
		}
		if defined(v("termsAccepted")) && !isBool(v("termsAccepted")) {
			return "termsAccepted の指定が正しくありません。"
		}
	case "setup.git":
		if _, ok := plain("name", maxGitName); !ok {
			return "名前は 1〜200 文字で、改行と < > を入れずに書いてください。"
		}
		email, ok := plain("email", maxEmail)
		local, domain, at := strings.Cut(email, "@")
		if !ok || !at || local == "" || domain == "" || len(strings.Fields(email)) != 1 {
			return "メールアドレスの書き方が正しくありません。"
		}
	case "setup.github.login.cancel":
		if _, ok := idOf(v("loginId"), maxLoginID); !ok {
			return "ログインの指定が正しくありません。"
		}
	}
	return ""
}

// setupSummary is what the audit trail says of a command about the tools: the tool it is about. Git's name and e-mail
// address are not written down.
func setupSummary(cmd map[string]any) string {
	switch strOr(cmd["type"]) {
	case "setup.install":
		return "[" + strOr(cmd["tool"]) + "]"
	case "setup.git":
		return "[git]"
	case "setup.github.login", "setup.github.login.cancel":
		return "[gh]"
	}
	return ""
}

// onSetupTool passes a tool a working server tells on to every screen.
func (h *Hub) onSetupTool(machine string, msg map[string]any) {
	tool := get(msg, "tool")
	if !oneOf(get(tool, "id"), setupTools) {
		return
	}
	h.broadcast(map[string]any{"type": "setup.tool", "machine": machine, "tool": tool})
}
