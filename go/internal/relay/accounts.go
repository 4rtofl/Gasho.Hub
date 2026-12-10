package relay

// The accounts of Claude and Codex on a working server (4rtofl/Gasho.Epic#161): the commands that log in, log out and
// choose the default one, and what the relay keeps of the accounts a gasho-daemon tells (capabilities → MachineInfo).
// Only the fields the protocol names are kept, so that nothing else a gasho-daemon sends (a token above all) gets to a
// browser.

import (
	"fmt"
	"strings"
)

const (
	maxAccounts    = 20
	maxAccountID   = 100
	maxLoginID     = 100
	maxEmail       = 320
	maxLoginURL    = 2048
	maxUserCode    = 100
	maxLoginError  = 1000
	maxLoginCode   = 1000
	accountsTooOld = "アカウントを扱えません。gasho-daemon を更新してください。"
)

// accountAgents are the agents whose accounts Gasho handles. Antigravity is not one: agy keeps its own login
// (`agy acp --login`), which Gasho neither reads nor carries (4rtofl/Gasho.Epic#79).
var accountAgents = []string{"claude", "codex"}

// accountCommands are the commands about accounts; each answers with command.result.
var accountCommands = []string{
	"account.login.start", "account.login.code", "account.login.cancel", "account.logout", "account.default.set",
}

func isAccountCommand(t string) bool { return oneOf(t, accountCommands) }

// idOf is a string of 1 to max characters without control characters.
func idOf(v any, max int) (string, bool) {
	s, ok := str(v)
	if !ok || s == "" || jsLen(s) > max || hasControl(s) {
		return "", false
	}
	return s, true
}

// validateAccountCommand checks a command about accounts: an error message, or "".
func validateAccountCommand(cmd any) string {
	v := func(k string) any { return get(cmd, k) }
	agent := func() string {
		if oneOf(v("agent"), accountAgents) {
			return ""
		}
		return "エージェントの指定が正しくありません。"
	}
	login := func() string {
		if _, ok := idOf(v("loginId"), maxLoginID); ok {
			return ""
		}
		return "ログインの指定が正しくありません。"
	}
	account := func() string {
		if _, ok := idOf(v("account"), maxAccountID); ok {
			return ""
		}
		return "アカウントの指定が正しくありません。"
	}
	switch strOr(v("type")) {
	case "account.login.start":
		return agent()
	case "account.login.code":
		if e := login(); e != "" {
			return e
		}
		code, ok := str(v("code"))
		if !ok || jsTrim(code) == "" {
			return "コードを入れてください。"
		}
		if jsLen(code) > maxLoginCode || hasControl(code) {
			return "コードの指定が正しくありません。"
		}
		return ""
	case "account.login.cancel":
		return login()
	case "account.logout", "account.default.set":
		if e := agent(); e != "" {
			return e
		}
		if v("type") == "account.logout" && defined(v("force")) && !isBool(v("force")) {
			return "force の指定が正しくありません。"
		}
		return account()
	}
	return ""
}

// sessionAccountError checks the account a session is to run with (session.launch, session.fork, session.resume): an
// error message, or "". Without one, the session runs with its agent's default account, as before.
func sessionAccountError(cmd any) string {
	if a := get(cmd, "account"); defined(a) {
		if _, ok := idOf(a, maxAccountID); !ok {
			return "アカウントの指定が正しくありません。"
		}
	}
	return ""
}

// cannotPickAccount is the error for a session asked to run with an account on a working server whose gasho-daemon
// cannot choose one for the session's agent, or "". Such a gasho-daemon would start the session with the default
// account. A conversation opened again (session.resume) is taken as Claude Code's: the command does not say its agent,
// and gasho-daemon refuses an account it cannot choose for Codex's.
func (h *Hub) cannotPickAccount(machine string, cmd map[string]any) string {
	t := strOr(cmd["type"])
	if !defined(get(cmd, "account")) || (t != "session.launch" && t != "session.fork" && t != "session.resume") {
		return ""
	}
	agent := strOr(cmd["agent"])
	if t == "session.fork" {
		agent = strOr(get(h.session(machine, cmd["sessionId"]), "agent"))
	}
	can := func(k string) bool { return truthy(get(h.machines[machine], k)) }
	switch agent {
	case "", "claude":
		if can("canPickAccount") {
			return ""
		}
		return "この working server では、Claude Code のセッションのアカウントを選べません。gasho-daemon を更新し、Beta 機能「セッションごとに Claude Code のアカウントを選ぶ」を On にしてください。"
	case "codex":
		if can("canPickCodexAccount") {
			return ""
		}
		return "この working server では、Codex のセッションのアカウントを選べません。gasho-daemon を更新し、Beta 機能「Codex のセッションごとにアカウントを選ぶ」を On にしてください。"
	}
	return agentNames[agent] + " のセッションでは、アカウントを選べません。"
}

// accountSummary is what the audit trail says of a command about accounts. The code a browser sends to finish a login
// is not written down.
func (h *Hub) accountSummary(machine string, cmd map[string]any) string {
	agent := strOr(cmd["agent"])
	switch strOr(cmd["type"]) {
	case "account.login.start":
		return "[" + agent + "]"
	case "account.login.code", "account.login.cancel":
		return "[login: " + jsSlice(strOr(cmd["loginId"]), maxLoginID) + "]"
	case "account.logout", "account.default.set":
		force := ""
		if strOr(cmd["type"]) == "account.logout" && truthy(cmd["force"]) {
			force = " [force]"
		}
		return fmt.Sprintf("[%s] %s%s", agent, h.accountName(machine, agent, strOr(cmd["account"])), force)
	}
	return ""
}

// accountName is how the audit trail names an account: its e-mail address and id, or its id alone.
func (h *Hub) accountName(machine, agent, id string) string {
	id = jsSlice(id, maxAccountID)
	if email := h.accountEmail(machine, agent, id); email != "" {
		return fmt.Sprintf("%s (%s)", email, id)
	}
	return id
}

// sessionAccountSummary is what the audit trail says of the account a session is to run with, or "".
func (h *Hub) sessionAccountSummary(machine, agent string, cmd map[string]any) string {
	id, ok := str(cmd["account"])
	if !ok || id == "" {
		return ""
	}
	if agent == "" {
		agent = "claude"
	}
	return "[account: " + h.accountName(machine, agent, id) + "]"
}

// accountEmail is the e-mail address of an account the working server told, or "".
func (h *Hub) accountEmail(machine, agent, id string) string {
	list, _ := array(get(get(get(h.machines[machine], "accounts"), agent), "accounts"))
	for _, a := range list {
		if get(a, "id") == id {
			return strOr(get(a, "email"))
		}
	}
	return ""
}

// machineAccountsOf is a working server's accounts (MachineAccounts), kept to what is expected.
func machineAccountsOf(v any) any {
	if !isObject(v) {
		return undefined
	}
	kept := map[string]any{}
	for _, kind := range accountAgents {
		if a := agentAccountsOf(get(v, kind)); defined(a) {
			kept[kind] = a
		}
	}
	return kept
}

// agentAccountsOf is one agent's accounts (AgentAccounts): those that are not as expected are left out.
func agentAccountsOf(v any) any {
	list, ok := array(get(v, "accounts"))
	if !isObject(v) || !ok {
		return undefined
	}
	accounts := []any{}
	seen := map[string]bool{}
	for _, a := range list {
		id, ok := idOf(get(a, "id"), maxAccountID)
		status := get(a, "status")
		if !ok || seen[id] || !oneOf(status, agentStatuses) || len(accounts) >= maxAccounts {
			continue
		}
		seen[id] = true
		account := map[string]any{"id": id, "status": status, "default": isTrue(get(a, "default"))}
		if email, ok := idOf(get(a, "email"), maxEmail); ok {
			account["email"] = email
		}
		if plan, ok := str(get(a, "plan")); ok && isSubscriptionType(plan) {
			account["plan"] = plan
		}
		accounts = append(accounts, account)
	}
	kept := map[string]any{"accounts": accounts}
	if login := accountLoginOf(get(v, "login")); defined(login) {
		kept["login"] = login
	}
	return kept
}

// accountLoginOf is a login under way (AccountLogin), kept to what is expected; undefined when it is not as expected.
func accountLoginOf(v any) any {
	id, ok := idOf(get(v, "loginId"), maxLoginID)
	if !ok {
		return undefined
	}
	url, ok := str(get(v, "url"))
	if !ok || !strings.HasPrefix(url, "https://") || jsLen(url) > maxLoginURL || hasSpace(url) || hasControl(url) {
		return undefined
	}
	startedAt, ok := safeInteger(get(v, "startedAt"))
	if !ok {
		return undefined
	}
	login := map[string]any{"loginId": id, "url": url, "needsCode": isTrue(get(v, "needsCode")), "startedAt": startedAt}
	if code, ok := idOf(get(v, "userCode"), maxUserCode); ok {
		login["userCode"] = code
	}
	if e, ok := str(get(v, "error")); ok && e != "" {
		login["error"] = jsSlice(e, maxLoginError)
	}
	return login
}

// accountResultOf is a working server's answer to a command about accounts (CommandResult), kept to what is expected.
func accountResultOf(r any) any {
	if !isObject(r) {
		return r
	}
	kept := map[string]any{"ok": isTrue(get(r, "ok"))}
	if e, ok := str(get(r, "error")); ok {
		kept["error"] = e
	}
	if login := accountLoginOf(get(r, "login")); defined(login) {
		kept["login"] = login
	}
	if n, ok := safeInteger(get(r, "stoppedTurns")); ok && n >= 0 {
		kept["stoppedTurns"] = n
	}
	if list, ok := array(get(r, "inUse")); ok {
		inUse := []any{}
		for _, id := range list {
			if s, ok := idOf(id, maxSessionID); ok {
				inUse = append(inUse, s)
			}
		}
		kept["inUse"] = inUse
	}
	return kept
}
