// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
)

// The words an input to a session, or an answer to a permission or a question, is refused with before it reaches
// gasho-daemon (4rtofl/Gasho.Epic#1749). They are shown over the prompt box: what happened and what to do next, in two
// sentences at most, with 「端末」 for the registered devices only. gasho-daemon says the same in the same case
// (4rtofl/Gasho.Daemon#508).

const (
	modelRefused    = "/model は Gasho から送れません。入力欄のモデルの選択で切り替えてください。"
	effortRefused   = "/effort は Gasho から送れません。入力欄の Effort のボタンで切り替えてください。"
	fastRefused     = "/fast は Gasho から送れません。入力欄のツールのボタンで切り替えてください。"
	tooLong         = "入力が長すぎます。20,000 文字までにしてください。"
	questionGone    = "この質問は Gasho から答えられなくなりました。ターミナルで答えてください。"
	questionNotHere = "この質問は Gasho から答えられません。ターミナルか公式アプリで答えてください。"
	dialogNotHere   = "この確認は Gasho から答えられません。ターミナルか公式アプリで答えてください。"
	unpicked        = "答えが選ばれていません。画面を読み込み直してから、もう一度答えてください。"
	badScheduled    = "予約の指定が正しくありません。"
)

func shortWords(t *testing.T, name, said string) {
	t.Helper()
	if said == "" {
		return
	}
	if !strings.HasSuffix(said, "。") || strings.Count(said, "。") > 2 {
		t.Errorf("%s: not two sentences at most: %q", name, said)
	}
	if strings.Contains(said, "端末") {
		t.Errorf("%s: calls the terminal a device: %q", name, said)
	}
}

func quoted(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAnInputOrAnAnswerIsRefusedInTwoSentencesAtMost(t *testing.T) {
	long := quoted(t, strings.Repeat("あ", maxInput+1))
	full := quoted(t, strings.Repeat("あ", maxInput))
	file := `{"name":"a.txt","data":"YQ=="}`
	big := `{"name":"a.bin","data":"` + strings.Repeat("AAAA", maxFilesBytes/3+1) + `"}`
	input := func(rest string) string { return `{"type":"session.input","sessionId":"s",` + rest + `}` }
	answer := func(rest string) string { return `{"type":"permission.answer","sessionId":"s",` + rest + `}` }
	schedule := func(rest string) string { return `{"type":"schedule.create",` + rest + `}` }
	for _, c := range []struct{ name, cmd, want string }{
		// Passed on, as before.
		{"text", input(`"text":"直して"`), ""},
		{"the longest text", input(`"text":` + full), ""},
		{"effort ultracode on", input(`"text":"/effort ultracode on"`), ""},
		{"effort ultracode off", input(`"text":"/effort ultracode off"`), ""},
		{"another command", input(`"text":"/rewind"`), ""},
		{"a word that starts as one", input(`"text":"/models /efforts /faster"`), ""},
		{"a command later in the text", input(`"text":"次に /model opus"`), ""},
		{"shell", input(`"text":"!ls"`), ""},
		{"files", input(`"text":"","files":[` + file + `]`), ""},
		{"allow", answer(`"permissionId":"p","decision":"allow"`), ""},
		{"answers", answer(`"permissionId":"p","decision":"allow","answers":[{"picked":[0],"text":"はい"}]`), ""},
		{"schedule", schedule(`"sessionId":"s","text":"直して","sendAt":1`), ""},

		// Refused.
		{"no session", `{"type":"session.input","sessionId":"","text":"x"}`, "セッションの指定が正しくありません。"},
		{"/model", input(`"text":" /model opus"`), modelRefused},
		{"/MODEL", input(`"text":"/MODEL"`), modelRefused},
		{"/effort", input(`"text":"/effort"`), effortRefused},
		{"/effort high", input(`"text":"/effort high"`), effortRefused},
		{"/effort ultracode", input(`"text":"/effort ultracode"`), effortRefused},
		{"/fast", input(`"text":"/fast"`), fastRefused},
		{"/fast on", input(`"text":"/fast on"`), fastRefused},
		{"too long", input(`"text":` + long), tooLong},
		{"empty", input(`"text":" "`), "入力が空です。"},
		{"not a text", input(`"text":1`), "入力が正しくありません。"},
		{"model", input(`"text":"x","model":"-"`), "モデルの指定が正しくありません。"},
		{"agentModel", input(`"text":"x","agentModel":1`), "モデルの指定が正しくありません。"},
		{"effort", input(`"text":"x","effort":"most"`), "Effort の指定が正しくありません。"},
		{"agentEffort", input(`"text":"x","agentEffort":1`), "Effort の指定が正しくありません。"},
		{"ultracode", input(`"text":"x","ultracode":"on"`), "Ultracode の指定が正しくありません。"},
		{"fast", input(`"text":"x","fast":"on"`), "Fast の指定が正しくありません。"},
		{"via", input(`"text":"x","via":"../"`), "送ったプラグインの指定が正しくありません。"},
		{"an empty shell command", input(`"text":" ! "`), "「!」のあとに、実行するコマンドを入れてください。"},
		{"a shell command with files", input(`"text":"!ls","files":[` + file + `]`), "シェルのコマンド（「!」で始まる入力）には、ファイルを添付できません。"},
		{"too many files", input(`"text":"x","files":[` + strings.TrimSuffix(strings.Repeat(file+",", maxFiles+1), ",") + `]`), "添付できるファイルは 5 個までです。"},
		{"too large files", input(`"text":"x","files":[` + big + `]`), "添付できるのは、合わせて 10MB までです。"},
		{"a file without a name", input(`"text":"x","files":[{"name":"","data":""}]`), "ファイル名が正しくありません。"},
		{"a file that is not base64", input(`"text":"x","files":[{"name":"a","data":"?"}]`), "ファイルの中身が正しくありません。"},
		{"no permission", answer(`"decision":"allow"`), "確認の指定が正しくありません。"},
		{"decision", answer(`"permissionId":"p","decision":"maybe"`), "答えの指定が正しくありません。"},
		{"no answers", answer(`"permissionId":"p","decision":"allow","answers":[]`), "質問への答えが正しくありません。"},
		{"a long answer", answer(`"permissionId":"p","decision":"allow","answers":[{"picked":[],"text":` + quoted(t, strings.Repeat("あ", maxAnswer+1)) + `}]`), "答えは4000文字までです。"},
		{"mode", answer(`"permissionId":"p","decision":"allow","mode":"x"`), "計画を承認したあとの進め方の指定が正しくありません。"},
		{"a long message", answer(`"permissionId":"p","decision":"deny","message":` + long), "伝えることは20000文字までです。"},
		{"schedule too long", schedule(`"sessionId":"s","sendAt":1,"text":` + long), tooLong},
		{"schedule empty", schedule(`"sessionId":"s","sendAt":1,"text":""`), "入力が空です。"},
		{"schedule time", schedule(`"sessionId":"s","sendAt":0,"text":"x"`), "送る時刻の指定が正しくありません。"},
		{"schedule edit", `{"type":"schedule.edit","id":""}`, badScheduled},
		{"schedule cancel", `{"type":"schedule.cancel","id":""}`, badScheduled},
		{"cancel", `{"type":"session.cancelInput","sessionId":"s","inputId":""}`, "取り消す指示の指定が正しくありません。"},
	} {
		got := validateCommand(js(t, c.cmd))
		if got != c.want {
			t.Errorf("%s: %q, not %q", c.name, got, c.want)
		}
		shortWords(t, c.name, got)
	}
}

func TestAnInputOrAnAnswerAGashoDaemonCannotTakeIsRefusedInTwoSentencesAtMost(t *testing.T) {
	requests := []any{
		map[string]any{"id": "asked", "toolName": "AskUserQuestion", "questions": []any{map[string]any{"question": "どれ"}}},
		map[string]any{"id": "unread", "toolName": "AskUserQuestion"},
		map[string]any{"id": "expired", "toolName": "AskUserQuestion", "unanswerable": "expired"},
		map[string]any{"id": "plan", "toolName": "ExitPlanMode", "plan": "直す"},
		map[string]any{"id": "noplan", "toolName": "ExitPlanMode"},
		map[string]any{"id": "bash", "toolName": "Bash"},
	}
	h := &Hub{machines: map[string]map[string]any{"m": {
		"daemonVersion": "1.0.0", "features": []any{},
		"sessions": []any{map[string]any{"sessionId": "s", "permissionRequests": requests}},
	}}}
	const old = "この working server の gasho-daemon は古いため、"
	answer := func(id, decision string, more map[string]any) map[string]any {
		cmd := map[string]any{"type": "permission.answer", "sessionId": "s", "permissionId": id, "decision": decision}
		maps.Copy(cmd, more)
		return cmd
	}
	input := func(more map[string]any) map[string]any {
		cmd := map[string]any{"type": "session.input", "sessionId": "s", "text": "直して"}
		maps.Copy(cmd, more)
		return cmd
	}
	picked := map[string]any{"answers": []any{map[string]any{"picked": []any{0.0}}}}
	for _, c := range []struct {
		name string
		cmd  map[string]any
		want string
	}{
		// Passed on, as before.
		{"a permission", answer("bash", "allow", nil), ""},
		{"a question", answer("asked", "allow", picked), ""},
		{"a plan", answer("plan", "allow", nil), ""},
		{"a question denied", answer("unread", "deny", nil), ""},
		{"a plan denied", answer("noplan", "deny", nil), ""},
		{"a text", input(nil), ""},

		// Refused.
		{"a question asked in the terminal now", answer("expired", "allow", picked), questionGone},
		{"the same, denied", answer("expired", "deny", nil), questionGone},
		{"a question without its options", answer("unread", "allow", picked), questionNotHere},
		{"a question answered without a choice", answer("asked", "allow", nil), unpicked},
		{"a plan not told", answer("noplan", "allow", nil), dialogNotHere},
		{"files and Fast", input(map[string]any{"fast": true, "files": []any{map[string]any{}}}),
			old + "次のものを扱えません：Fast、ファイルの添付。gasho-daemon を更新してください。"},
		{"a model of the list", input(map[string]any{"model": "claude-x"}),
			old + "Claude Code の一覧のモデルを扱えません。gasho-daemon を更新してください。"},
		{"a scheduled message", map[string]any{"type": "schedule.create", "sessionId": "s"},
			old + "メッセージを予約できません。gasho-daemon を更新してください。"},
		{"taking an input back", map[string]any{"type": "session.cancelInput", "sessionId": "s"},
			old + "送った指示を取り消せません。gasho-daemon を更新してください。"},
	} {
		got := h.unsupported("m", true, c.cmd)
		if got != c.want {
			t.Errorf("%s: %q, not %q", c.name, got, c.want)
		}
		shortWords(t, c.name, got)
	}
	// Said of any command, an input and an answer too.
	for _, said := range []string{Updating, noAnswer} {
		shortWords(t, said, said)
	}
}
