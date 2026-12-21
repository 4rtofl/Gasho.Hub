// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// The accounts of Claude, Codex and Antigravity on a working server (4rtofl/Gasho.Epic#161, #777): the commands that log
// in, log out, choose the default one and add an API connection, and what the relay keeps of the accounts a gasho-daemon
// tells (capabilities → MachineInfo). Only the fields the protocol names are kept, so that nothing else a gasho-daemon
// sends (a token above all) gets to a browser.

import (
	"fmt"
	"net/netip"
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
	maxAPIName     = 64
	maxAPIModel    = 200
	accountsTooOld = "アカウントを扱えません。gasho-daemon を更新してください。"
	// antigravityAccountsTooOld is why a command about Antigravity's accounts is refused for a gasho-daemon that does
	// not say canManageAntigravityAccounts (the Beta feature unified-accounts, 4rtofl/Gasho.Epic#777).
	antigravityAccountsTooOld = "Antigravity のアカウントを扱えません。gasho-daemon を更新してください。"
	// addAPITooOld is why account.api.add is refused for a gasho-daemon that does not say canAddApiAccount.
	addAPITooOld = "API 接続を登録できません。gasho-daemon を更新してください。"
	// cvpTooOld is why account.cvp.set is refused for a gasho-daemon that does not say canSetAccountCvp
	// (4rtofl/Gasho.Epic#1069).
	cvpTooOld = "アカウントの CVP を設定できません。gasho-daemon を更新してください。"
	// What account.api.add may carry, as gasho-daemon account add-api checks it (Gasho.Daemon's accounts/api.rs).
	maxAPIURL           = 2048
	maxAPIKey           = 4096
	maxAPIContextTokens = 100_000_000
)

// accountAgents are the agents whose accounts Gasho handles. Antigravity's are handled by a gasho-daemon that says
// canManageAntigravityAccounts (4rtofl/Gasho.Epic#777); an older one leaves agy's own login alone.
var accountAgents = []string{"claude", "codex", "antigravity"}

// usageAgents are the agents whose usage Gasho reads, account by account. Antigravity's is read by a gasho-daemon that
// says canReadAntigravityUsage (4rtofl/Gasho.Epic#1053).
var usageAgents = []string{"claude", "codex", "antigravity"}

// accountCommands are the commands about accounts; each answers with command.result.
var accountCommands = []string{
	"account.login.start", "account.login.code", "account.login.cancel", "account.logout", "account.default.set",
	"account.api.add", "account.cvp.set",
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
	case "account.api.add":
		return apiAddError(cmd)
	case "account.cvp.set":
		// The Cyber Verification Program is Claude's: Codex's and Antigravity's accounts have none
		// (4rtofl/Gasho.Epic#1069).
		if v("agent") != "claude" {
			return "CVP は、Claude Code のアカウントだけに設定できます。"
		}
		if !isBool(v("enabled")) {
			return "enabled の指定が正しくありません。"
		}
		return account()
	}
	return ""
}

// apiAddError checks an API connection to add (account.api.add) as gasho-daemon account add-api does: an error message,
// or "". No message tells the key, nor any part of it.
func apiAddError(cmd any) string {
	v := func(k string) any { return get(cmd, k) }
	if _, ok := apiTextOf(v("name"), maxAPIName); !ok {
		return fmt.Sprintf("名前は、制御文字を含まない 1〜%d 文字にしてください。", maxAPIName)
	}
	url, ok := str(v("url"))
	if !ok {
		return "URL が正しくありません。"
	}
	if e := apiURLError(url); e != "" {
		return e
	}
	if _, ok := apiTextOf(v("model"), maxAPIModel); !ok {
		return fmt.Sprintf("モデル名は、制御文字を含まない 1〜%d 文字にしてください。", maxAPIModel)
	}
	if n := v("contextTokens"); defined(n) {
		if tokens, ok := safeInteger(n); !ok || tokens < 1 || tokens > maxAPIContextTokens {
			return fmt.Sprintf("コンテキストのトークン数は、1〜%d にしてください。", maxAPIContextTokens)
		}
	}
	if !isAPIKey(v("key")) {
		return fmt.Sprintf("API キーは、空白と制御文字を含まない 1〜%d バイトの 1 行にしてください。", maxAPIKey)
	}
	return ""
}

// apiTextOf is a name or a model of an API connection: trimmed, 1 to max characters, without control characters.
func apiTextOf(v any, max int) (string, bool) {
	s, ok := str(v)
	if !ok {
		return "", false
	}
	s = jsTrim(s)
	if s == "" || jsLen(s) > max || hasControl(s) {
		return "", false
	}
	return s, true
}

// isAPIKey is an API key: trimmed, 1 to maxAPIKey bytes of visible characters.
func isAPIKey(v any) bool {
	s, ok := str(v)
	if !ok {
		return false
	}
	s = jsTrim(s)
	return s != "" && len(s) <= maxAPIKey && !hasControl(s) && !hasSpace(s)
}

// apiURLError checks the URL an API connection's sessions send its key to: https, or http to this machine, a private
// address or a Tailscale address; without a user name or password. An error message, or "".
func apiURLError(url string) string {
	url = jsTrim(url)
	bad := "URL が正しくありません。"
	if len(url) > maxAPIURL || hasControl(url) || hasSpace(url) {
		return bad
	}
	https, rest := true, ""
	switch {
	case strings.HasPrefix(url, "https://"):
		rest = url[len("https://"):]
	case strings.HasPrefix(url, "http://"):
		https, rest = false, url[len("http://"):]
	default:
		return "URL は https:// か http:// で始めてください。"
	}
	authority := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		authority = rest[:i]
	}
	if strings.Contains(authority, "@") {
		return "ユーザー名やパスワードを含む URL は使えません。"
	}
	host, ok := apiHostOf(authority)
	if !ok {
		return bad
	}
	if !https && !isNearHost(host) {
		return "http の URL は、このマシン・プライベートアドレス・Tailscale のアドレスだけに使えます。ほかは https にしてください。"
	}
	return ""
}

// apiHostOf is the host of host[:port] (an IPv6 address in brackets), in lowercase.
func apiHostOf(authority string) (string, bool) {
	host, port, hasPort := authority, "", false
	if r, ok := strings.CutPrefix(authority, "["); ok {
		end := strings.Index(r, "]")
		if end < 0 {
			return "", false
		}
		host = r[:end]
		port, hasPort = strings.CutPrefix(r[end+1:], ":")
	} else if i := strings.LastIndex(authority, ":"); i >= 0 {
		host, port, hasPort = authority[:i], authority[i+1:], true
	}
	if hasPort {
		if port == "" || len(port) > 5 || strings.ContainsFunc(port, func(r rune) bool { return r < '0' || r > '9' }) {
			return "", false
		}
	}
	host = strings.ToLower(host)
	if host == "" {
		return "", false
	}
	if a, err := netip.ParseAddr(host); err == nil && a.Zone() == "" {
		return host, true
	}
	for i := 0; i < len(host); i++ {
		if c := host[i]; !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.') {
			return "", false
		}
	}
	return host, true
}

// isNearHost is this machine, a private address, or one of Tailscale's (its addresses, and the names of its MagicDNS).
func isNearHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".ts.net") {
		return true
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	a = a.Unmap()
	if a.Is4() {
		b := a.As4()
		// Tailscale's addresses are in 100.64.0.0/10.
		return a.IsLoopback() || a.IsPrivate() || b[0] == 100 && b[1]&0xc0 == 64
	}
	// Loopback, unique local (fc00::/7, Tailscale's fd7a:115c:a1e0::/48 among them).
	return a == netip.IPv6Loopback() || a.As16()[0]&0xfe == 0xfc
}

// apiAddCommand is what account.api.add carries to gasho-daemon: the fields the protocol names, nothing else.
func apiAddCommand(cmd map[string]any) map[string]any {
	out := map[string]any{"type": "account.api.add"}
	for _, k := range []string{"name", "url", "model", "contextTokens", "key"} {
		if v := get(cmd, k); defined(v) {
			out[k] = v
		}
	}
	return out
}

// withoutSecret is a message a gasho-daemon answered with, without the secret a command carried (account.api.add's
// key), should it have told it back: so that it is not shown, nor relayed.
func withoutSecret(s, secret string) string {
	if secret == "" {
		return s
	}
	if k := jsTrim(secret); k != "" {
		s = strings.ReplaceAll(s, k, "…")
	}
	return strings.ReplaceAll(s, secret, "…")
}

// cannotSetDefault is the error for a command that makes an API connection the default account, or "": the default
// account is what Gasho reads the plan's usage and Claude Code's state with (4rtofl/Gasho.Epic#715). Nor is the CVP set
// for an API connection: it is a program of Claude's accounts, not of a model reached by a key (4rtofl/Gasho.Epic#1069).
func (h *Hub) cannotSetDefault(machine string, cmd map[string]any) string {
	t := strOr(cmd["type"])
	if t != "account.default.set" && t != "account.cvp.set" || !defined(h.apiOf(machine, strOr(cmd["agent"]), strOr(cmd["account"]))) {
		return ""
	}
	if t == "account.cvp.set" {
		return "API 接続には、CVP を設定できません。"
	}
	return "API 接続は、既定のアカウントにできません。"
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
	case "antigravity":
		if can("canPickAntigravityAccount") {
			return ""
		}
		return "この working server では、Antigravity のセッションのアカウントを選べません。gasho-daemon を更新してください。"
	case "", "claude":
		if can("canPickAccount") {
			return ""
		}
		return "この working server では、Claude Code のセッションのアカウントを選べません。gasho-daemon を更新してください。"
	case "codex":
		if can("canPickCodexAccount") {
			return ""
		}
		return "この working server では、Codex のセッションのアカウントを選べません。gasho-daemon を更新してください。"
	}
	return agentNames[agent] + " のセッションでは、アカウントを選べません。"
}

// accountSummary is what the audit trail says of a command about accounts. The code a browser sends to finish a login
// is not written down, nor the URL and the key of an API connection added: what the operations log says reaches every
// browser and hub.db, and the URL and the key stay on the working server (4rtofl/Gasho.Epic#715, #777).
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
	case "account.cvp.set":
		cvp := "off"
		if isTrue(cmd["enabled"]) {
			cvp = "on"
		}
		return fmt.Sprintf("[%s] %s [cvp: %s]", agent, h.accountName(machine, agent, strOr(cmd["account"])), cvp)
	case "account.api.add":
		name, _ := apiTextOf(cmd["name"], maxAPIName)
		model, _ := apiTextOf(cmd["model"], maxAPIModel)
		return fmt.Sprintf("[api] %s (%s)", name, model)
	}
	return ""
}

// accountName is how the audit trail names an account: its e-mail address, or the name of its API connection, and
// its id; or its id alone.
func (h *Hub) accountName(machine, agent, id string) string {
	id = jsSlice(id, maxAccountID)
	if email := h.accountEmail(machine, agent, id); email != "" {
		return fmt.Sprintf("%s (%s)", email, id)
	}
	if name := strOr(get(h.apiOf(machine, agent, id), "name")); name != "" {
		return fmt.Sprintf("%s (%s)", name, id)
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
	return strOr(get(h.account(machine, agent, id), "email"))
}

// apiOf is the API connection (AgentAccount's api) of an account the working server told, or undefined.
func (h *Hub) apiOf(machine, agent, id string) any {
	return get(h.account(machine, agent, id), "api")
}

// account is an account the working server told, as it was kept, or undefined.
func (h *Hub) account(machine, agent, id string) any {
	list, _ := array(get(get(get(h.machines[machine], "accounts"), agent), "accounts"))
	for _, a := range list {
		if get(a, "id") == id {
			return a
		}
	}
	return undefined
}

// machineAccountsOf is a working server's accounts (MachineAccounts), kept to what is expected.
func machineAccountsOf(v any) any {
	if !isObject(v) {
		return undefined
	}
	kept := map[string]any{}
	for _, kind := range accountAgents {
		if a := agentAccountsOf(kind, get(v, kind)); defined(a) {
			kept[kind] = a
		}
	}
	return kept
}

// agentAccountsOf is one agent's accounts (AgentAccounts): those that are not as expected are left out. An account of
// Claude Code's, not an API connection, keeps the models Claude Code offers it (modelCatalog, 4rtofl/Gasho.Epic#1159).
func agentAccountsOf(kind string, v any) any {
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
		account := map[string]any{"id": id, "status": status, "default": isTrue(get(a, "default"))}
		if api := get(a, "api"); defined(api) {
			// An API connection whose api is not as expected is left out, not kept as an account of Claude: it could
			// then be made the default one.
			kept, ok := accountAPIOf(api)
			if !ok {
				continue
			}
			account["api"], account["default"] = kept, false
		} else {
			if email, ok := idOf(get(a, "email"), maxEmail); ok {
				account["email"] = email
			}
			if plan, ok := str(get(a, "plan")); ok && isSubscriptionType(plan) {
				account["plan"] = plan
			}
			// Whether the CVP is set On for a Claude Code account (4rtofl/Gasho.Epic#1069): an API connection, Codex's
			// and Antigravity's accounts have none.
			if kind == "claude" && isTrue(get(a, "cvp")) {
				account["cvp"] = true
			}
			if catalog := catalogOf(get(a, "modelCatalog")); kind == "claude" && defined(catalog) {
				account["modelCatalog"] = catalog
			}
		}
		seen[id] = true
		accounts = append(accounts, account)
	}
	kept := map[string]any{"accounts": accounts}
	if login := accountLoginOf(get(v, "login")); defined(login) {
		kept["login"] = login
	}
	return kept
}

// accountAPIOf is an account's API connection (AgentAccount's api): its name and model only, so that its URL and key do
// not get to a browser even if a gasho-daemon sends them.
func accountAPIOf(v any) (map[string]any, bool) {
	name, ok := idOf(get(v, "name"), maxAPIName)
	if !ok {
		return nil, false
	}
	model, ok := idOf(get(v, "model"), maxAPIModel)
	if !ok {
		return nil, false
	}
	return map[string]any{"name": name, "model": model}, true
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

// accountResultOf is a working server's answer to a command about accounts (CommandResult), kept to what is expected:
// account is the id of an API connection added (account.api.add). secret is what the command carried that must not be
// told back (account.api.add's key), or "".
func accountResultOf(r any, secret string) any {
	if !isObject(r) {
		return r
	}
	kept := map[string]any{"ok": isTrue(get(r, "ok"))}
	if e, ok := str(get(r, "error")); ok {
		kept["error"] = withoutSecret(e, secret)
	}
	if login := accountLoginOf(get(r, "login")); defined(login) {
		if e, ok := str(get(login, "error")); ok {
			login.(map[string]any)["error"] = withoutSecret(e, secret)
		}
		kept["login"] = login
	}
	if id, ok := idOf(get(r, "account"), maxAccountID); ok && withoutSecret(id, secret) == id {
		kept["account"] = id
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
