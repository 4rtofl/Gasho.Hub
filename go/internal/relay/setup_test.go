// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"strings"
	"testing"
	"time"
)

// 4rtofl/Gasho.Hub#454, condition 4: what a screen asks about the tools is checked before it is relayed.
func TestTheCommandsAboutTheToolsAreChecked(t *testing.T) {
	const (
		tool  = "ソフトの指定が正しくありません。"
		terms = "termsAccepted の指定が正しくありません。"
		name  = "名前は 1〜200 文字で、改行と < > を入れずに書いてください。"
		email = "メールアドレスの書き方が正しくありません。"
		login = "ログインの指定が正しくありません。"
	)
	for _, c := range []struct{ cmd, want string }{
		{`{"type":"setup.get"}`, ""},
		{`{"type":"setup.install","tool":"claude","termsAccepted":true}`, ""},
		{`{"type":"setup.install","tool":"codex","termsAccepted":true}`, ""},
		{`{"type":"setup.install","tool":"antigravity","termsAccepted":true}`, ""},
		{`{"type":"setup.install","tool":"qwen","termsAccepted":true}`, ""},
		{`{"type":"setup.install","tool":"git","termsAccepted":true}`, ""},
		{`{"type":"setup.install","tool":"gh","termsAccepted":true}`, ""},
		// Without the agreement, gasho-daemon refuses it and says why.
		{`{"type":"setup.install","tool":"gh"}`, ""},
		{`{"type":"setup.install","tool":"gh","termsAccepted":false}`, ""},
		{`{"type":"setup.install","termsAccepted":true}`, tool},
		{`{"type":"setup.install","tool":"vim","termsAccepted":true}`, tool},
		{`{"type":"setup.install","tool":["gh"],"termsAccepted":true}`, tool},
		{`{"type":"setup.install","tool":"gh","termsAccepted":"yes"}`, terms},
		{`{"type":"setup.install","tool":"gh","termsAccepted":null}`, terms},
		{`{"type":"setup.git","name":"試験 太郎","email":"a@example.invalid"}`, ""},
		{`{"type":"setup.git","email":"a@example.invalid"}`, name},
		{`{"type":"setup.git","name":"  ","email":"a@example.invalid"}`, name},
		{`{"type":"setup.git","name":"a\nb","email":"a@example.invalid"}`, name},
		{`{"type":"setup.git","name":"a <b>","email":"a@example.invalid"}`, name},
		{`{"type":"setup.git","name":"` + strings.Repeat("a", 201) + `","email":"a@example.invalid"}`, name},
		{`{"type":"setup.git","name":"a"}`, email},
		{`{"type":"setup.git","name":"a","email":7}`, email},
		{`{"type":"setup.git","name":"a","email":"a"}`, email},
		{`{"type":"setup.git","name":"a","email":"@example.invalid"}`, email},
		{`{"type":"setup.git","name":"a","email":"a b@example.invalid"}`, email},
		{`{"type":"setup.git","name":"a","email":"a@` + strings.Repeat("b", 319) + `"}`, email},
		{`{"type":"setup.github.login"}`, ""},
		{`{"type":"setup.github.login.cancel","loginId":"l1"}`, ""},
		{`{"type":"setup.github.login.cancel"}`, login},
		{`{"type":"setup.github.login.cancel","loginId":"a\nb"}`, login},
	} {
		if got := validateCommand(js(t, c.cmd)); got != c.want {
			t.Errorf("%s: %q", c.cmd, got)
		}
	}
	// gasho-daemon looks at the tools for up to 35 seconds, and waits up to 30 for the GitHub CLI's code.
	for _, c := range []string{"setup.get", "setup.install", "setup.git", "setup.github.login"} {
		if got := commandTimeout(c); got != 45*time.Second {
			t.Errorf("%s: %v", c, got)
		}
	}
}
