// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// The relay's checks of what browsers and gasho-daemons send (hub.ts of the TypeScript gasho-hub, 4rtofl/Gasho.Legacy
// 3cbef57; src/relay/check.rs of the Rust one): the commands it relays, and what it keeps of what working servers
// tell. The words are its own.

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/4rtofl/Gasho.Hub/go/internal/machinepath"
)

const (
	maxPath      = 1024
	maxRepo      = 300
	maxInput     = 20_000
	maxName      = 60
	maxSessionID = 100
	maxEnds      = 100
	maxTaskID    = 100
	maxInputID   = 100
	// maxScheduledID is the longest id of a scheduled message (gasho-daemon makes UUIDs).
	maxScheduledID = 100
	maxPushed      = 100
	maxChecked     = 100
	maxFilePath    = 4096
	maxWriteBytes  = 1024 * 1024
	maxFiles       = 5
	maxFilesBytes  = 10 * 1024 * 1024
	maxQuestions   = 10
	maxOptions     = 20
	maxAnswer      = 4000
	// An agent's list of models, and the effort levels of one of them.
	maxAgentModels  = 50
	maxAgentEfforts = 10
	// The profiles a gasho-daemon launches sessions with, and the length of one.
	maxProfiles = 20
	maxProfile  = 40
	// A model of Claude Code's list (CatalogModel, 4rtofl/Gasho.Epic#1159): its value, and resolvedModel; its name and
	// description; the models of a list.
	maxModelValue       = 100
	maxCatalogName      = 60
	maxCatalogDescribed = 300
	maxCatalog          = 50

	// maxPermissionID is the longest id of a question an answer can name.
	maxPermissionID = 100
	// maxPermissionSetting is the longest id of a permission setting of a session (session.setPermissions).
	maxPermissionSetting = 128

	// inputTooLong is why an input longer than maxInput is refused (gasho-daemon's TOO_LONG).
	inputTooLong = "入力が長すぎます。20,000 文字までにしてください。"
)

var (
	// models are Claude Code's aliases, which every gasho-daemon takes (SessionModel). Another model is a value of
	// Claude Code's list (modelCatalog), taken by a gasho-daemon that tells such a list.
	models      = []string{"default", "opus", "fable", "sonnet", "haiku"}
	efforts     = []string{"low", "medium", "high", "xhigh", "max"}
	features    = []string{"model", "effort", "ultracode", "fast", "simplify", "gasshoMode", "plan", "goal", "orchestration", "files"}
	notifyKinds = []string{"done", "permission", "idle", "error"}
	// agentKinds are the agents Gasho knows (AgentKind); antigravity is Antigravity CLI (`agy acp`, 4rtofl/Gasho.Epic#79),
	// qwen is Qwen Code (`qwen --acp`, 4rtofl/Gasho.Epic#793).
	agentKinds = []string{"claude", "codex", "antigravity", "qwen"}
	// sessionProfiles are the settings a session can be launched with (session.launch's profile): "chat" for a chat that
	// belongs to no folder (4rtofl/Gasho.Epic#176).
	sessionProfiles = []string{"chat"}
	agentStatuses   = []string{"available", "loginRequired", "unknown"}
	// agentOperations are what an agent can do (AgentInfo.operations); "chat" says gasho-daemon launches the agent as a
	// chat (session.launch's profile "chat"), as it does Antigravity (4rtofl/Gasho.Epic#649).
	agentOperations = []string{"model", "effort", "ultracode", "fast", "simplify", "gasshoMode", "plan", "goal", "orchestration", "files", "fork", "background", "skills", "shell", "chat"}
	updateSteps     = []string{"install", "check", "wait", "restart", "trial"}
	// agentNames are the names, for people, of the agents a session is launched with only on a gasho-daemon that says it
	// can (AgentInfo.canLaunch): one that does not know the agent would launch Claude Code in its place.
	agentNames = map[string]string{"codex": "Codex", "antigravity": "Antigravity", "qwen": "Qwen Code"}
	// agentInstallHints are what to do when a working server does not tell such an agent at all: it is not installed,
	// or gasho-daemon is older than the agent.
	agentInstallHints = map[string]string{
		"codex":       "Codex を入れて、gasho-daemon を更新してください。",
		"antigravity": "agy を入れて、gasho-daemon を更新してください。",
		"qwen":        "Qwen Code を入れ、gasho-daemon を更新してください。",
	}
)

// oneOf is a string of the list.
func oneOf(v any, list []string) bool {
	s, ok := str(v)
	return ok && slices.Contains(list, s)
}

// isModel is a session's model (SessionModel): an alias, or a value of Claude Code's list ("claude-mythos-5-2").
func isModel(v any) bool {
	s, ok := str(v)
	return ok && isModelValue(s)
}

// isOtherAgent is an agent named and not Claude Code, which is launched when none is named.
func isOtherAgent(v any) bool {
	agent := strOr(v)
	return agent != "" && agent != "claude"
}

// isAlias is one of Claude Code's aliases, which every gasho-daemon takes.
func isAlias(v any) bool { return oneOf(v, models) }

// isModelValue is ^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$: what Claude Code's --model and /model take, as its list of models
// names it (a letter or a digit first, so that it is never taken for an option).
func isModelValue(s string) bool {
	if len(s) < 1 || len(s) > maxModelValue {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		alnum := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		if !alnum && (i == 0 || c != '-' && c != '.' && c != '_') {
			return false
		}
	}
	return true
}

func isEffort(v any) bool { return oneOf(v, efforts) }

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// isVersion is ^\d{1,9}\.\d{1,9}\.\d{1,9}$.
func isVersion(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if len(p) < 1 || len(p) > 9 || !allDigits(p) {
			return false
		}
	}
	return true
}

// isAgentVersion is an agent's version: x.y.z, with a pre-release after it.
func isAgentVersion(s string) bool {
	core, rest, cut := s, "", false
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		core, rest, cut = s[:i], s[i+1:], true
	}
	if !isVersion(core) {
		return false
	}
	if !cut {
		return true
	}
	if len(rest) < 1 || len(rest) > 40 {
		return false
	}
	for i := 0; i < len(rest); i++ {
		if c := rest[i]; !isAlnum(c) && c != '.' && c != '+' && c != '-' {
			return false
		}
	}
	return true
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// isAgentModel is ^[A-Za-z0-9][A-Za-z0-9._:/@+()-]{0,99}$: the id of a model of an agent's list ("gpt-5.6-luna";
// Qwen Code's end in its auth type in parentheses, "qwen3-coder(openai)").
func isAgentModel(v any) bool {
	s, ok := str(v)
	if !ok || len(s) < 1 || len(s) > 100 || !isAlnum(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if c := s[i]; !isAlnum(c) && !strings.ContainsRune("._:/@+()-", rune(c)) {
			return false
		}
	}
	return true
}

// validPermissionID is ^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$: the id of a permission setting of a session
// (session.setPermissions): "read-only", or a profile of codex-acp's ("permission-profile:team-dev"). Whether the
// session offers it is gasho-daemon's to say.
func validPermissionID(v any) bool {
	s, ok := str(v)
	if !ok || len(s) < 1 || len(s) > maxPermissionSetting || !isAlnum(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if c := s[i]; !isAlnum(c) && !strings.ContainsRune("._:/-", rune(c)) {
			return false
		}
	}
	return true
}

// isAgentEffort is ^[a-z][a-z0-9_-]{0,31}$: an effort level as an agent names it ("xhigh").
func isAgentEffort(v any) bool {
	s, ok := str(v)
	if !ok || len(s) < 1 || len(s) > 32 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if c := s[i]; !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// agentModelsOf is an agent's list of models, kept to the models that are as expected.
func agentModelsOf(v any) any {
	list, ok := array(v)
	if !ok {
		return undefined
	}
	kept := []any{}
	for _, m := range list {
		name, ok := str(get(m, "name"))
		raw, isList := array(get(m, "efforts"))
		if len(kept) == maxAgentModels || !isAgentModel(get(m, "id")) || !ok || jsLen(name) < 1 || jsLen(name) > 60 || !isList {
			continue
		}
		efforts := []any{}
		for _, e := range raw {
			if isAgentEffort(e) && !slices.Contains(efforts, e) && len(efforts) < maxAgentEfforts {
				efforts = append(efforts, e)
			}
		}
		model := map[string]any{"id": get(m, "id"), "name": name, "efforts": efforts}
		if d := get(m, "defaultEffort"); isAgentEffort(d) {
			model["defaultEffort"] = d
		}
		if isTrue(get(m, "fast")) {
			model["fast"] = true
		}
		kept = append(kept, model)
	}
	return kept
}

// catalogOf is a list of the models Claude Code offers (CatalogModel[]), kept to what the protocol names: a model that
// is not as expected is left out, a value is kept once, and the list is cut at maxCatalog. Its names and order are
// Claude Code's; nothing in it is taken for a model Gasho knows.
func catalogOf(v any) any {
	list, ok := array(v)
	if !ok {
		return undefined
	}
	kept := []any{}
	seen := map[string]bool{}
	for _, m := range list {
		value, ok := str(get(m, "value"))
		name, named := str(get(m, "displayName"))
		if len(kept) == maxCatalog || !ok || !isModelValue(value) || seen[value] || !named || jsLen(name) < 1 || jsLen(name) > maxCatalogName {
			continue
		}
		model := map[string]any{"value": value, "displayName": name}
		if r, ok := str(get(m, "resolvedModel")); ok && isModelValue(r) {
			model["resolvedModel"] = r
		}
		if d, ok := str(get(m, "description")); ok && d != "" {
			model["description"] = jsSlice(d, maxCatalogDescribed)
		}
		if isTrue(get(m, "overflow")) {
			model["overflow"] = true
		}
		if raw, ok := array(get(m, "effortLevels")); ok {
			levels := []any{}
			for _, e := range raw {
				if isEffort(e) && !slices.Contains(levels, e) {
					levels = append(levels, e)
				}
			}
			model["effortLevels"] = levels
		}
		if isTrue(get(m, "fast")) {
			model["fast"] = true
		}
		seen[value] = true
		kept = append(kept, model)
	}
	return kept
}

// catalogHas is whether a list of models (as catalogOf kept it) has the value.
func catalogHas(catalog any, value string) bool {
	list, _ := array(catalog)
	for _, m := range list {
		if get(m, "value") == value {
			return true
		}
	}
	return false
}

// isPluginID is ^[a-z][a-z0-9-]{1,31}$: a plugin's id (the plugin a command came from).
func isPluginID(s string) bool {
	if len(s) < 2 || len(s) > 32 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if c := s[i]; !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// versionAtLeast is whether a gasho-daemon's version is at least major.minor.
func versionAtLeast(version string, major, minor int64) bool {
	parts := strings.Split(version, ".")
	var a, b int64
	if len(parts) > 0 {
		a = parseInt(parts[0])
	}
	if len(parts) > 1 {
		b = parseInt(parts[1])
	}
	return a > major || a == major && b >= minor
}

// parseInt is Number.parseInt(n, 10) || 0.
func parseInt(s string) int64 {
	s = jsTrimStart(s)
	sign := int64(1)
	if rest, ok := strings.CutPrefix(s, "-"); ok {
		sign, s = -1, rest
	} else {
		s = strings.TrimPrefix(s, "+")
	}
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, err := strconv.ParseInt(s[:end], 10, 64)
	if err != nil {
		return 0
	}
	return sign * n
}

// versionAfter is whether version (x.y.z) comes after than; an unknown version does not.
func versionAfter(version string, than [3]int64) bool {
	if !isVersion(version) {
		return false
	}
	for i, p := range strings.Split(version, ".") {
		v, _ := strconv.ParseInt(p, 10, 64)
		if v != than[i] {
			return v > than[i]
		}
	}
	return false
}

// legacyFeatures is what a gasho-daemon that does not list its features (older than 0.6.0) can do with an input.
func legacyFeatures(daemonVersion string) []string {
	if versionAtLeast(daemonVersion, 0, 5) {
		return []string{"model", "files"}
	}
	return nil
}

// agentsOf is the agents a gasho-daemon says it found, kept to what is expected.
func agentsOf(u any) any {
	if _, ok := u.(map[string]any); !ok {
		if _, ok := u.([]any); !ok {
			return undefined
		}
	}
	agents := map[string]any{}
	for _, kind := range agentKinds {
		a := get(u, kind)
		if !truthy(a) {
			continue
		}
		status := get(a, "status")
		if !oneOf(status, agentStatuses) {
			continue
		}
		info := map[string]any{"status": status}
		if v, ok := str(get(a, "version")); ok && isAgentVersion(v) {
			info["version"] = v
		}
		if isTrue(get(a, "canLaunch")) {
			info["canLaunch"] = true
		}
		if ops, ok := array(get(a, "operations")); ok {
			seen := []any{}
			for _, o := range ops {
				if oneOf(o, agentOperations) && !slices.Contains(seen, o) {
					seen = append(seen, o)
				}
			}
			info["operations"] = seen
		}
		if models := agentModelsOf(get(a, "models")); defined(models) {
			info["models"] = models
		}
		agents[kind] = info
	}
	return agents
}

const (
	trialMaxMs           = 3_600_000.0
	daemonInstallCommand = "curl -fsSL https://gasho.4rtofl.org/daemon/install.sh | sh"
	updateTooOld         = "この working server の gasho-daemon は古いため、Gasho からは更新できません。working server で curl -fsSL https://gasho.4rtofl.org/daemon/install.sh | sh を実行してください。"
	updateRenamed        = "この working server の gasho-daemon は、パッケージの名前が変わる前の版のため、Gasho からは更新できません。working server でこのコマンドを一度実行してください。これからは Gasho から更新できます。"
)

var lastBeforeRename = [3]int64{0, 21, 1}

// updateInfoOf is what a gasho-daemon says about updating it, kept to what is expected.
func updateInfoOf(u any) any {
	if _, ok := u.(map[string]any); !ok {
		if _, ok := u.([]any); !ok {
			return undefined
		}
	}
	text := func(v any, max int) any {
		if s, ok := str(v); ok && s != "" {
			return jsSlice(s, max)
		}
		return undefined
	}
	version := func(v any) any {
		if s, ok := str(v); ok && isVersion(s) {
			return s
		}
		return undefined
	}
	at := func(v any) any {
		if _, ok := finite(v); ok {
			return v
		}
		return undefined
	}
	sub := func(k string) any {
		v := get(u, k)
		if v == nil || !defined(v) {
			return map[string]any{}
		}
		return v
	}
	p, f, b := sub("progress"), sub("failed"), sub("rolledBack")
	installed := []any{}
	if list, ok := array(get(u, "installed")); ok {
		for _, v := range list {
			if defined(version(v)) && len(installed) < 50 {
				installed = append(installed, v)
			}
		}
	}
	progress, failed, rolledBack := undefined, undefined, undefined
	step := undefined
	if oneOf(get(p, "step"), updateSteps) {
		step = get(p, "step")
	}
	if v, a := version(get(p, "version")), at(get(p, "at")); defined(v) && defined(step) && defined(a) {
		progress = map[string]any{"version": v, "step": step, "at": a}
	}
	if v, e, a := version(get(f, "version")), text(get(f, "error"), 2000), at(get(f, "at")); defined(v) && defined(e) && defined(a) {
		failed = map[string]any{"version": v, "error": e, "at": a}
	}
	if from, to, a := version(get(b, "from")), version(get(b, "to")), at(get(b, "at")); defined(from) && defined(to) && defined(a) {
		rolledBack = obj("from", from, "to", to, "error", text(get(b, "error"), 2000), "at", a)
	}
	trial := undefined
	if t, ok := number(get(u, "trialMs")); ok && t > 0 && t <= trialMaxMs {
		trial = get(u, "trialMs")
	}
	inst := undefined
	if len(installed) > 0 {
		inst = installed
	}
	return obj(
		"canUpdate", isTrue(get(u, "canUpdate")),
		"reason", text(get(u, "reason"), 500),
		"command", text(get(u, "command"), 300),
		"installed", inst,
		"previous", version(get(u, "previous")),
		"progress", progress,
		"failed", failed,
		"rolledBack", rolledBack,
		"trialMs", trial,
	)
}

// updateInfoFor is what a gasho-daemon of daemonVersion says about updating it; one from before the package was
// renamed is told to be moved by hand.
func updateInfoFor(daemonVersion string, u any) any {
	info := updateInfoOf(u)
	m, ok := info.(map[string]any)
	if !ok || versionAfter(daemonVersion, lastBeforeRename) {
		return info
	}
	m["canUpdate"] = false
	m["reason"] = updateRenamed
	m["command"] = daemonInstallCommand
	delete(m, "installed")
	delete(m, "previous")
	return m
}

// filePathError checks a path inside a session's folder: an error message, or "".
func filePathError(v any, file bool) string {
	p, ok := str(v)
	if !ok || jsLen(p) > maxFilePath || strings.ContainsRune(p, 0) {
		return "パスの指定が正しくありません。"
	}
	if p == "" {
		if file {
			return "ファイルを指定してください。"
		}
		return ""
	}
	if machinepath.IsAbs(p) {
		return "セッションのフォルダーの中のパスを指定してください。"
	}
	for _, s := range strings.Split(p, "/") {
		if s == "" || s == "." || s == ".." {
			return "セッションのフォルダーの中のパスを指定してください。"
		}
	}
	return ""
}

// nameError checks a session's name: an error message, or "" when it is fine (or left out where not required).
func nameError(name any, required bool) string {
	if !defined(name) && !required {
		return ""
	}
	n, ok := str(name)
	if !ok || jsTrim(n) == "" {
		return "名前を入れてください。"
	}
	if jsLen(jsTrim(n)) > maxName {
		return fmt.Sprintf("名前は%d文字までです。", maxName)
	}
	if hasControl(n) {
		return "名前に改行や制御文字は使えません。"
	}
	return ""
}

// worktreeNameOf is the name given to a worktree: "" to take it away, or an error message.
func worktreeNameOf(name any) (string, string) {
	if !defined(name) {
		return "", ""
	}
	n, ok := str(name)
	if !ok {
		return "", "名前が正しくありません。"
	}
	trimmed := jsTrim(n)
	if jsLen(trimmed) > maxName {
		return "", fmt.Sprintf("名前は%d文字までです。", maxName)
	}
	if hasControl(trimmed) {
		return "", "名前に改行や制御文字は使えません。"
	}
	return trimmed, ""
}

// folderError checks an absolute path on a working server: an error message, or "".
func folderError(dir any) string {
	if d, ok := str(dir); ok && machinepath.IsAbs(d) && jsLen(d) <= maxPath && !hasControl(d) {
		return ""
	}
	return "フォルダーを絶対パスで指定してください。"
}

func folderNameError(v any) string {
	name, ok := str(v)
	if !ok || name == "" {
		return "フォルダーの名前を入れてください。"
	}
	if name != jsTrim(name) {
		return "フォルダーの名前の前後に空白は使えません。"
	}
	if name == "." || name == ".." || strings.Contains(name, "/") || strings.HasPrefix(name, "-") || hasControl(name) {
		return "このフォルダーの名前は使えません。"
	}
	if len(name) > 255 {
		return "フォルダーの名前が長すぎます。"
	}
	return ""
}

func answersError(answers any) string {
	const wrong = "質問への答えが正しくありません。"
	list, ok := array(answers)
	if !ok || len(list) == 0 || len(list) > maxQuestions {
		return wrong
	}
	for _, a := range list {
		picked, ok := array(get(a, "picked"))
		if !ok || len(picked) > maxOptions {
			return wrong
		}
		for _, k := range picked {
			if n, ok := safeInteger(k); !ok || n < 0 || n >= maxOptions {
				return wrong
			}
		}
		text := get(a, "text")
		t, isString := str(text)
		if defined(text) && !isString {
			return wrong
		}
		if isString && jsLen(t) > maxAnswer {
			return fmt.Sprintf("答えは%d文字までです。", maxAnswer)
		}
	}
	return ""
}

// answerSummary is how an answer to a permission request is recorded (r: the request, undefined when it is not known).
func answerSummary(cmd, r any) string {
	decision := strOr(get(cmd, "decision"))
	message := ""
	if m, ok := str(get(cmd, "message")); ok {
		message = jsTrim(m)
	}
	answers := get(cmd, "answers")
	if questions, ok := array(get(r, "questions")); ok && decision != "deny" && answers != nil && defined(answers) {
		parts := make([]string, 0, len(questions))
		for i, q := range questions {
			a := undefined
			if list, ok := array(answers); ok && i < len(list) {
				a = list[i]
			}
			chosen := []string{}
			if picked, ok := array(get(a, "picked")); ok {
				for _, k := range picked {
					label := "?"
					if n, ok := safeInteger(k); ok && n >= 0 {
						if options, ok := array(get(q, "options")); ok && n < int64(len(options)) {
							if l, ok := str(get(options[n], "label")); ok {
								label = l
							}
						}
					}
					chosen = append(chosen, label)
				}
			}
			if t, ok := str(get(a, "text")); ok && jsTrim(t) != "" {
				chosen = append(chosen, jsTrim(t))
			}
			header := get(q, "header")
			if header == nil || !defined(header) {
				header = get(q, "question")
			}
			parts = append(parts, jsString(header)+" → "+strings.Join(chosen, ", "))
		}
		return jsSlice("[answer] "+strings.Join(parts, " / "), 300)
	}
	if defined(r) && defined(get(r, "plan")) {
		summary := strOr(get(r, "summary"))
		if decision != "deny" {
			return jsSlice(jsTrim("[approve] "+summary), 300)
		}
		if message != "" {
			return jsSlice("[revise] "+message, 300)
		}
	}
	what := ""
	if defined(r) {
		summary := ""
		if s := get(r, "summary"); s != nil && defined(s) {
			summary = jsString(s)
		}
		what = jsTrim(jsString(get(r, "toolName")) + " " + summary)
	}
	if message != "" {
		message = " — " + message
	}
	return jsSlice(jsTrim("["+decision+"] "+what+message), 300)
}

const base64Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

// isBase64 is ^[A-Za-z0-9+/]*={0,2}$.
func isBase64(s string) bool {
	body := strings.TrimRight(s, "=")
	if len(s)-len(body) > 2 {
		return false
	}
	for i := 0; i < len(body); i++ {
		if strings.IndexByte(base64Alphabet, body[i]) < 0 {
			return false
		}
	}
	return true
}

// base64Bytes is the size of the data a base64 string holds.
func base64Bytes(data string) int {
	n := len(data) * 3 / 4
	switch {
	case strings.HasSuffix(data, "=="):
		return n - 2
	case strings.HasSuffix(data, "="):
		return n - 1
	}
	return n
}

// tokenDay is the tokens of one day.
type tokenDay struct {
	Day    string
	Tokens int64
}

// tokenDaysOf is the days a working server told, without what cannot be one: at most the last 400.
func tokenDaysOf(v any) []tokenDay {
	list, ok := array(v)
	if !ok {
		return nil
	}
	var days []tokenDay
	for _, d := range list {
		pair, ok := array(d)
		if !ok || len(pair) < 2 {
			continue
		}
		day, ok := str(pair[0])
		if !ok || !isDay(day) {
			continue
		}
		tokens, ok := safeInteger(pair[1])
		if !ok || tokens < 0 {
			continue
		}
		days = append(days, tokenDay{day, tokens})
	}
	if len(days) > 400 {
		days = days[len(days)-400:]
	}
	return days
}

// isDay is ^\d{4}-\d{2}-\d{2}$.
func isDay(s string) bool {
	if len(s) != 10 {
		return false
	}
	for i := 0; i < 10; i++ {
		c := s[i]
		if i == 4 || i == 7 {
			if c != '-' {
				return false
			}
		} else if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func isWindow(w any) bool {
	if !defined(w) {
		return false
	}
	if _, ok := finite(get(w, "percent")); !ok {
		return false
	}
	r := get(w, "resetsAt")
	if !defined(r) {
		return true
	}
	_, ok := finite(r)
	return ok
}

// isPlanUsage is whether a working server's plan usage has what the browsers read of it.
func isPlanUsage(u any) bool {
	if !defined(u) {
		return false
	}
	if _, ok := number(get(u, "at")); !ok {
		return false
	}
	if !isBool(get(u, "available")) {
		return false
	}
	for _, k := range []string{"fiveHour", "sevenDay", "sevenDaySonnet"} {
		if w := get(u, k); defined(w) && !isWindow(w) {
			return false
		}
	}
	if a := get(u, "account"); defined(a) {
		if _, ok := idOf(a, maxAccountID); !ok {
			return false
		}
	}
	list, ok := array(get(u, "models"))
	if !ok || len(list) > 20 {
		return false
	}
	for _, m := range list {
		n, ok := str(get(m, "name"))
		if !isWindow(m) || !ok || jsLen(n) < 1 || jsLen(n) > 40 {
			return false
		}
	}
	return true
}

func isMemory(m any) bool {
	total, ok1 := finite(get(m, "total"))
	used, ok2 := finite(get(m, "used"))
	return ok1 && ok2 && total > 0 && used >= 0 && used <= total
}

// sessionsOf is a working server's sessions without those that lack what the browsers read of every session, and how
// many it left out: a browser draws the whole sidebar from them, so one such session would stop it drawing anything
// (4rtofl/Gasho.Epic#46). ok is false when they are not a list (kept is then empty).
func sessionsOf(v any) (kept []any, leftOut int, ok bool) {
	list, ok := array(v)
	if !ok {
		return []any{}, 0, false
	}
	kept = make([]any, 0, len(list))
	for _, s := range list {
		if isSession(s) {
			kept = append(kept, s)
		}
	}
	return kept, len(list) - len(kept), true
}

// isSession is a session with its id and folder and, when it is in a worktree, the worktree's folder and repository.
// The other fields protocol requires are not checked: an older gasho-daemon may leave them out.
func isSession(s any) bool {
	_, ok1 := str(get(s, "sessionId"))
	_, ok2 := str(get(s, "cwd"))
	return isObject(s) && ok1 && ok2 && isSessionWorktree(get(s, "worktree"))
}

func isSessionWorktree(w any) bool {
	if w == nil || !defined(w) {
		return true
	}
	_, path := str(get(w, "path"))
	_, repo := str(get(w, "repo"))
	branch := get(w, "branch")
	_, named := str(branch)
	return isObject(w) && path && repo && (named || branch == nil || !defined(branch))
}

// transcriptEntriesOf is entries of a conversation without those that lack what the browsers read of every entry, and
// how many it left out: a browser reads every entry loaded to draw any of them. What is not a list is kept as it is.
func transcriptEntriesOf(v any) (any, int) {
	list, ok := array(v)
	if !ok {
		return v, 0
	}
	kept := make([]any, 0, len(list))
	for _, e := range list {
		if isTranscriptEntry(e) {
			kept = append(kept, e)
		}
	}
	return kept, len(list) - len(kept)
}

// isTranscriptEntry is an entry with its uuid, its role and its blocks, each block of a type (a text block with its
// text).
func isTranscriptEntry(e any) bool {
	_, uuid := str(get(e, "uuid"))
	_, role := str(get(e, "role"))
	blocks, ok := array(get(e, "blocks"))
	if !isObject(e) || !uuid || !role || !ok {
		return false
	}
	for _, b := range blocks {
		t, ok := str(get(b, "type"))
		if !isObject(b) || !ok {
			return false
		}
		if _, text := str(get(b, "text")); t == "text" && !text {
			return false
		}
	}
	return true
}

func isHookEvent(e any) bool {
	_, ok1 := str(get(e, "sessionId"))
	_, ok2 := str(get(e, "event"))
	_, ok3 := finite(get(e, "at"))
	return isObject(e) && ok1 && ok2 && ok3
}

// featuresOf is the features of an input a working server's gasho-daemon handles.
func featuresOf(v any) any {
	list, ok := array(v)
	if !ok {
		return undefined
	}
	seen := []any{}
	for _, f := range list {
		if oneOf(f, features) && !slices.Contains(seen, f) {
			seen = append(seen, f)
		}
	}
	return seen
}

// profilesOf is the profiles a gasho-daemon launches sessions with (capabilities' profiles), each once: the strings of
// the list, those this Gasho server does not know too (a browser may), or undefined for what is not a list.
func profilesOf(v any) any {
	list, ok := array(v)
	if !ok {
		return undefined
	}
	seen := []any{}
	for _, p := range list {
		if s, ok := str(p); ok && s != "" && jsLen(s) <= maxProfile && len(seen) < maxProfiles && !slices.Contains(seen, p) {
			seen = append(seen, s)
		}
	}
	return seen
}

// stringsOf is the strings of a list.
func stringsOf(v any) []string {
	list, _ := array(v)
	out := []string{}
	for _, x := range list {
		if s, ok := str(x); ok {
			out = append(out, s)
		}
	}
	return out
}

func viaError(cmd any) string {
	via := get(cmd, "via")
	if !defined(via) {
		return ""
	}
	if s, ok := str(via); ok && isPluginID(s) {
		return ""
	}
	return "送ったプラグインの指定が正しくありません。"
}

func isSHA(s string) bool {
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// startsWithCommand is /^\s*\/<word>(?=\s|$)/i.
func startsWithCommand(text, word string) bool {
	rest, ok := strings.CutPrefix(jsTrimStart(text), "/")
	if !ok || len(rest) < len(word) || !strings.EqualFold(rest[:len(word)], word) {
		return false
	}
	after := rest[len(word):]
	if after == "" {
		return true
	}
	for _, r := range after {
		return isJSSpace(r)
	}
	return true
}

// isEffortUltracode is /^\s*\/effort\s+ultracode\s+(on|off)\s*$/i.
func isEffortUltracode(text string) bool {
	words := strings.FieldsFunc(text, isJSSpace)
	if !strings.HasPrefix(jsTrimStart(text), "/") || len(words) != 3 {
		return false
	}
	w := func(i int) string { return strings.ToLower(words[i]) }
	return w(0) == "/effort" && w(1) == "ultracode" && (w(2) == "on" || w(2) == "off")
}

// absolute is an absolute path of a working server, at most max long.
func absolute(v any, max int) bool {
	s, ok := str(v)
	return ok && machinepath.IsAbs(s) && jsLen(s) <= max
}

// validateCommand checks a command from a browser: an error message, or "".
func validateCommand(cmd any) string {
	// "sessionId" in cmd: any command that names a session names it rightly.
	if sid := get(cmd, "sessionId"); defined(sid) {
		if s, ok := str(sid); !ok || s == "" || jsLen(s) > maxSessionID {
			return "セッションの指定が正しくありません。"
		}
	}
	v := func(k string) any { return get(cmd, k) }
	has := func(k string) bool { return defined(v(k)) }
	if isAccountCommand(strOr(v("type"))) {
		return validateAccountCommand(cmd)
	}
	if isAutomationCommand(strOr(v("type"))) {
		return validateAutomationCommand(cmd)
	}
	if isSetupCommand(strOr(v("type"))) {
		return validateSetupCommand(cmd)
	}
	switch strOr(v("type")) {
	case "screen.grant", "screen.revoke":
		if !has("sessionId") {
			return "セッションの指定が正しくありません。"
		}
		if d, ok := str(v("device")); !ok || d == "" || jsLen(d) > 100 {
			return "Senju の指定が正しくありません。"
		}
		if v("type") == "screen.grant" && !oneOf(v("level"), screenLevels) {
			return "段の指定が正しくありません（view か operate）。"
		}
		return ""
	case "session.launch":
		if !absolute(v("cwd"), 1024) {
			return "フォルダーを絶対パスで指定してください。"
		}
		if has("name") {
			if n, ok := str(v("name")); !ok || jsLen(n) > 60 {
				return "名前は60文字までです。"
			}
		}
		if has("trust") && !isBool(v("trust")) {
			return "信頼の指定が正しくありません。"
		}
		// Whether the agent is given the rules of the tables in replies (4rtofl/Gasho.Daemon#352): sent only to a
		// gasho-daemon that says canLaunchTables.
		if has("tables") && !isBool(v("tables")) {
			return "返答の表の指定が正しくありません。"
		}
		// Whether the agent is given the tools of G2RUSL (4rtofl/Gasho.Daemon#410): as tables, sent only to a
		// gasho-daemon that says canLaunchG2rusl.
		if has("g2rusl") && !isBool(v("g2rusl")) {
			return "G2RUSL の指定が正しくありません。"
		}
		// Whether the agent is given the tools of the browser (docs/browser.md).
		if has("browser") && !isBool(v("browser")) {
			return "ブラウザーの道具の指定が正しくありません。"
		}
		// Whether the session is given the tools that delegate to other agents (4rtofl/Gasho.Epic#1735): relayed only to
		// a gasho-daemon that says canLaunchOrchestration.
		if has("orchestration") && !isBool(v("orchestration")) {
			return "オーケストレーションの指定が正しくありません。"
		}
		// Whether the agent is told to decorate its replies with 🙏 only (docs/gassho-mode.md): relayed only to a
		// gasho-daemon and an agent that say gasshoMode.
		if has("gasshoMode") && !isBool(v("gasshoMode")) {
			return "合掌モードの指定が正しくありません。"
		}
		if has("agent") && !oneOf(v("agent"), agentKinds) {
			return "エージェントの指定が正しくありません。"
		}
		// Qwen Code also takes "none": thinking off (4rtofl/Gasho.Epic#793).
		if has("effort") && !isEffort(v("effort")) && !(strOr(v("agent")) == "qwen" && strOr(v("effort")) == "none") {
			return "Effort の指定が正しくありません。"
		}
		// Another agent's model is one of its own list (AgentInfo.models), or an alias, as before. Whether the agent has
		// it is gasho-daemon's to say.
		if has("model") {
			valid := isModel
			if isOtherAgent(v("agent")) {
				valid = isAgentModel
			}
			if !valid(v("model")) {
				return "モデルの指定が正しくありません。"
			}
		}
		if has("profile") && !oneOf(v("profile"), sessionProfiles) {
			return "起動の設定の指定が正しくありません。"
		}
		return sessionAccountError(cmd)
	case "folder.create":
		if e := folderError(v("parent")); e != "" {
			return e
		}
		return folderNameError(v("name"))
	case "repo.clone":
		repo, ok := str(v("repo"))
		if !ok || jsTrim(repo) == "" {
			return "clone するリポジトリを入れてください。"
		}
		if jsLen(repo) > maxRepo || hasSpace(repo) || hasControl(repo) || strings.HasPrefix(repo, "-") {
			return "リポジトリの指定が正しくありません。"
		}
		if e := folderError(v("parent")); e != "" {
			return e
		}
		if !has("name") {
			return ""
		}
		return folderNameError(v("name"))
	case "session.input":
		return validateInput(cmd)
	case "schedule.create":
		if !has("sessionId") {
			return "セッションの指定が正しくありません。"
		}
		text, ok := str(v("text"))
		if !ok {
			return "入力が正しくありません。"
		}
		if jsTrim(text) == "" {
			return "入力が空です。"
		}
		if jsLen(text) > maxInput {
			return inputTooLong
		}
		return sendAtError(v("sendAt"))
	case "schedule.edit":
		if _, ok := idOf(v("id"), maxScheduledID); !ok {
			return "予約の指定が正しくありません。"
		}
		return sendAtError(v("sendAt"))
	case "schedule.cancel":
		if _, ok := idOf(v("id"), maxScheduledID); !ok {
			return "予約の指定が正しくありません。"
		}
		return ""
	case "session.remove":
		return viaError(cmd)
	case "session.resume":
		return sessionAccountError(cmd)
	case "session.interrupt", "session.wake", "session.skills":
		return ""
	case "session.cancelInput":
		if id, ok := str(v("inputId")); !ok || id == "" || jsLen(id) > maxInputID {
			return "取り消す指示の指定が正しくありません。"
		}
		return ""
	case "session.end":
		ids, ok := array(v("sessionIds"))
		ok = ok && len(ids) > 0 && len(ids) <= maxEnds
		for _, id := range ids {
			if s, isString := str(id); !isString || s == "" || jsLen(s) > maxSessionID {
				ok = false
			}
		}
		if ok {
			return ""
		}
		return "会話の指定が正しくありません。"
	case "session.stopTask":
		if has("taskId") {
			if s, ok := str(v("taskId")); !ok || s == "" || jsLen(s) > maxTaskID {
				return "タスクの指定が正しくありません。"
			}
		}
		return ""
	case "session.history":
		if !absolute(v("cwd"), 1024) {
			return "フォルダーを絶対パスで指定してください。"
		}
		if has("subfolders") && !isBool(v("subfolders")) {
			return "中のフォルダーの指定が正しくありません。"
		}
		return ""
	case "repo.cloneable":
		return ""
	case "github.refs":
		return githubRefsError(v("refs"))
	case "github.refs.resolve":
		return githubRefsResolveError(cmd)
	case "repo.register", "repo.unregister":
		if absolute(v("path"), 1024) {
			return ""
		}
		return "フォルダーを絶対パスで指定してください。"
	case "session.rename":
		return nameError(v("name"), true)
	case "session.pin":
		if !has("sessionId") {
			return "セッションの指定が正しくありません。"
		}
		if !isBool(v("pinned")) {
			return "固定の指定が正しくありません。"
		}
		return ""
	case "session.switchAccount":
		if !has("sessionId") {
			return "セッションの指定が正しくありません。"
		}
		if _, ok := idOf(v("account"), maxAccountID); !ok {
			return "アカウントの指定が正しくありません。"
		}
		return ""
	case "session.setPermissions":
		if !has("sessionId") {
			return "セッションの指定が正しくありません。"
		}
		if !validPermissionID(v("permission")) {
			return "権限の指定が正しくありません。"
		}
		return ""
	case "session.handoff":
		return handoffError(cmd)
	case "session.trustFolder":
		return trustFolderError(cmd)
	case "session.fork":
		if e := nameError(v("name"), false); e != "" {
			return e
		}
		return sessionAccountError(cmd)
	case "permission.answer":
		if p, ok := str(v("permissionId")); !ok || p == "" || jsLen(p) > maxPermissionID {
			return "確認の指定が正しくありません。"
		}
		if !oneOf(v("decision"), []string{"allow", "always", "deny"}) {
			return "答えの指定が正しくありません。"
		}
		if has("answers") {
			if e := answersError(v("answers")); e != "" {
				return e
			}
		}
		if has("mode") && !oneOf(v("mode"), []string{"auto", "default"}) {
			return "計画を承認したあとの進め方の指定が正しくありません。"
		}
		if has("message") {
			if m, ok := str(v("message")); !ok || jsLen(m) > maxInput {
				return fmt.Sprintf("伝えることは%d文字までです。", maxInput)
			}
		}
		return ""
	case "daemon.update":
		if s, ok := str(v("version")); ok && isVersion(s) {
			return ""
		}
		return "版の指定が正しくありません。"
	case "worktree.remove":
		if !absolute(v("path"), maxPath) {
			return "worktree のフォルダーを絶対パスで指定してください。"
		}
		if has("branch") {
			b, ok := str(v("branch"))
			if !ok || b == "" || jsLen(b) > 250 || strings.HasPrefix(b, "-") || hasSpace(b) || hasControl(b) {
				return "ブランチの指定が正しくありません。"
			}
		}
		if has("force") && !isBool(v("force")) {
			return "force の指定が正しくありません。"
		}
		if has("pushed") {
			list, ok := array(v("pushed"))
			ok = ok && len(list) <= maxPushed
			for _, c := range list {
				if s, isString := str(c); !isString || !isSHA(s) {
					ok = false
				}
			}
			if !ok {
				return "push 済みとして数える commit の指定が正しくありません。"
			}
		}
		return viaError(cmd)
	case "worktree.check":
		paths, ok := array(v("paths"))
		ok = ok && len(paths) > 0 && len(paths) <= maxChecked
		for _, p := range paths {
			ok = ok && absolute(p, maxPath)
		}
		if ok {
			return ""
		}
		return "確かめる worktree の指定が正しくありません。"
	case "file.write":
		if e := filePathError(v("path"), true); e != "" {
			return e
		}
		content, ok := str(v("content"))
		if !ok {
			return "ファイルの中身が正しくありません。"
		}
		if len(content) > maxWriteBytes {
			return fmt.Sprintf("保存できるのは %dMB までです。", maxWriteBytes/1024/1024)
		}
		if has("baseHash") {
			h, ok := str(v("baseHash"))
			ok = ok && len(h) == 64
			for i := 0; ok && i < len(h); i++ {
				ok = h[i] >= '0' && h[i] <= '9' || h[i] >= 'a' && h[i] <= 'f'
			}
			if !ok {
				return "ファイルの版の指定が正しくありません。"
			}
		}
		if has("create") && !isBool(v("create")) {
			return "作成の指定が正しくありません。"
		}
		return ""
	}
	return "不明な命令です。"
}

// sendAtError checks when a scheduled message is sent (ms since the epoch). Whether it is still ahead is gasho-daemon's
// to say, by its own clock (4rtofl/Gasho.Epic#849).
func sendAtError(v any) string {
	if at, ok := safeInteger(v); !ok || at <= 0 {
		return "送る時刻の指定が正しくありません。"
	}
	return ""
}

func validateInput(cmd any) string {
	v := func(k string) any { return get(cmd, k) }
	has := func(k string) bool { return defined(v(k)) }
	var files any = []any{}
	if f := v("files"); f != nil && defined(f) {
		files = f
	}
	text, ok1 := str(v("text"))
	list, ok2 := array(files)
	if !ok1 || !ok2 {
		return "入力が正しくありません。"
	}
	if jsTrim(text) == "" && len(list) == 0 {
		return "入力が空です。"
	}
	if jsLen(text) > maxInput {
		return inputTooLong
	}
	if has("model") && !isModel(v("model")) {
		return "モデルの指定が正しくありません。"
	}
	if has("effort") && !isEffort(v("effort")) {
		return "Effort の指定が正しくありません。"
	}
	if has("ultracode") && !isBool(v("ultracode")) {
		return "Ultracode の指定が正しくありません。"
	}
	if has("fast") && !isBool(v("fast")) {
		return "Fast の指定が正しくありません。"
	}
	if has("simplify") && !isBool(v("simplify")) {
		return "回答を簡略化の指定が正しくありません。"
	}
	if has("gasshoMode") && !isBool(v("gasshoMode")) {
		return "合掌モードの指定が正しくありません。"
	}
	if has("plan") && !isBool(v("plan")) {
		return "Plan の指定が正しくありません。"
	}
	if has("goal") && !isBool(v("goal")) {
		return "ゴールの指定が正しくありません。"
	}
	if has("orchestration") && !isBool(v("orchestration")) {
		return "オーケストレーションの指定が正しくありません。"
	}
	if has("agentModel") && !isAgentModel(v("agentModel")) {
		return "モデルの指定が正しくありません。"
	}
	if has("agentEffort") && !isAgentEffort(v("agentEffort")) {
		return "Effort の指定が正しくありません。"
	}
	if has("via") {
		if s, ok := str(v("via")); !ok || !isPluginID(s) {
			return "送ったプラグインの指定が正しくありません。"
		}
	}
	// /model and /effort would change Claude Code's defaults for every new session, not only this one; /effort ultracode
	// on|off is for this session only, and is sent. The words are gasho-daemon's (refused_command): what happened and what
	// to do next, in two sentences at most, and nothing of how Claude Code works (4rtofl/Gasho.Epic#1749).
	if startsWithCommand(text, "model") {
		return "/model は Gasho から送れません。入力欄のモデルの選択で切り替えてください。"
	}
	if startsWithCommand(text, "effort") && !isEffortUltracode(text) {
		return "/effort は Gasho から送れません。入力欄の Effort のボタンで切り替えてください。"
	}
	// /fast is refused with or without on|off: Fast is switched by the tools button of the prompt input, for this session
	// only, and told when it could not be (as gasho-daemon's refused_command does, 4rtofl/Gasho.Epic#780).
	if startsWithCommand(text, "fast") {
		return "/fast は Gasho から送れません。入力欄のツールのボタンで切り替えてください。"
	}
	if rest, ok := strings.CutPrefix(jsTrimStart(text), "!"); ok {
		if jsTrim(rest) == "" {
			return "「!」のあとに、実行するコマンドを入れてください。"
		}
		if len(list) > 0 {
			return "シェルのコマンド（「!」で始まる入力）には、ファイルを添付できません。"
		}
	}
	if len(list) > maxFiles {
		return fmt.Sprintf("添付できるファイルは %d 個までです。", maxFiles)
	}
	total := 0
	for _, f := range list {
		if n, ok := str(get(f, "name")); !ok || n == "" || jsLen(n) > 255 {
			return "ファイル名が正しくありません。"
		}
		data, ok := str(get(f, "data"))
		if !ok || jsLen(data)%4 != 0 || !isBase64(data) {
			return "ファイルの中身が正しくありません。"
		}
		total += base64Bytes(data)
	}
	if total > maxFilesBytes {
		return fmt.Sprintf("添付できるのは、合わせて %dMB までです。", maxFilesBytes/1024/1024)
	}
	return ""
}

// maxGitHubRefs is how many Issues or PRs one github.refs reads at most (4rtofl/Gasho.Epic#1156).
const maxGitHubRefs = 20

// githubRefsError checks the Issues and PRs github.refs reads: 1 to 20 of { owner, repo, number }, the owner and the
// repository by GitHub's letters for names, and the number from 1 to the largest GraphQL's Int holds.
func githubRefsError(v any) string {
	const wrong = "Issue・PR の指定が正しくありません。"
	refs, ok := array(v)
	if !ok || len(refs) == 0 || len(refs) > maxGitHubRefs {
		return wrong
	}
	for _, ref := range refs {
		if !isObject(ref) || !isGitHubOwner(get(ref, "owner")) || !isGitHubRepo(get(ref, "repo")) {
			return wrong
		}
		if n, ok := safeInteger(get(ref, "number")); !ok || n < 1 || n > math.MaxInt32 {
			return wrong
		}
	}
	return ""
}

// isGitHubOwner is a GitHub user or organization's name: 1 to 39 letters, digits and hyphens, not starting with one.
func isGitHubOwner(v any) bool {
	s, ok := str(v)
	if !ok || s == "" || len(s) > 39 || s[0] == '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !isAlnum(c) && c != '-' {
			return false
		}
	}
	return true
}

// isGitHubRepo is a GitHub repository's name: 1 to 100 letters, digits, hyphens, underscores and dots, not . or ..
func isGitHubRepo(v any) bool {
	s, ok := str(v)
	if !ok || s == "" || len(s) > 100 || s == "." || s == ".." {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !isAlnum(c) && c != '-' && c != '_' && c != '.' {
			return false
		}
	}
	return true
}

const (
	maxResolveText         = 16_000
	maxResolveMessageKey   = 256
	maxResolveContextTurns = 10
	maxResolveContextText  = 4_000
	maxResolveRepos        = 100
)

// githubRefsResolveError checks github.refs.resolve (4rtofl/Gasho.Epic#2117, 4rtofl/Gasho.Hub#448): sessionId,
// messageKey, text, 1 to 20 positive issue/PR numbers, and optional defaultRepo, repos, and context turns.
func githubRefsResolveError(cmd any) string {
	const wrong = "文脈推定の指定が正しくありません。"
	if s, ok := str(get(cmd, "sessionId")); !ok || s == "" {
		return "セッションの指定が正しくありません。"
	}
	if mk, ok := str(get(cmd, "messageKey")); !ok || mk == "" || jsLen(mk) > maxResolveMessageKey {
		return wrong
	}
	if text, ok := str(get(cmd, "text")); !ok || jsLen(text) > maxResolveText {
		return wrong
	}
	numbers, ok := array(get(cmd, "numbers"))
	if !ok || len(numbers) == 0 || len(numbers) > maxGitHubRefs {
		return wrong
	}
	for _, n := range numbers {
		v, ok := safeInteger(n)
		if !ok || v < 1 || v > math.MaxInt32 {
			return wrong
		}
	}
	if raw := get(cmd, "defaultRepo"); defined(raw) {
		if !isObject(raw) || !isGitHubOwner(get(raw, "owner")) || !isGitHubRepo(get(raw, "repo")) {
			return wrong
		}
	}
	if raw := get(cmd, "repos"); defined(raw) {
		repos, ok := array(raw)
		if !ok || len(repos) > maxResolveRepos {
			return wrong
		}
		for _, r := range repos {
			if !isObject(r) || !isGitHubOwner(get(r, "owner")) || !isGitHubRepo(get(r, "repo")) {
				return wrong
			}
		}
	}
	if raw := get(cmd, "context"); defined(raw) {
		turns, ok := array(raw)
		if !ok || len(turns) > maxResolveContextTurns {
			return wrong
		}
		for _, turn := range turns {
			if !isObject(turn) {
				return wrong
			}
			role, ok := str(get(turn, "role"))
			if !ok || (role != "user" && role != "assistant") {
				return wrong
			}
			text, ok := str(get(turn, "text"))
			if !ok || jsLen(text) > maxResolveContextText {
				return wrong
			}
		}
	}
	return ""
}
