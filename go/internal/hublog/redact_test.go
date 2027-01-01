// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	_ "embed"
	"encoding/json"
	"strings"
	"testing"
)

// redactJSON is the examples that gasho-log of Gasho.Daemon (log/testdata/redact.json) hides the same way.
//
//go:embed testdata/redact.json
var redactJSON []byte

func TestSecretsAreHiddenAsGashoLogHidesThem(t *testing.T) {
	var examples []struct {
		Name    string
		Secrets []string
		In, Out string
	}
	if err := json.Unmarshal(redactJSON, &examples); err != nil {
		t.Fatal(err)
	}
	if len(examples) < 15 {
		t.Fatalf("%d examples", len(examples))
	}
	for _, e := range examples {
		t.Run(e.Name, func(t *testing.T) {
			r := NewRedactor()
			for _, s := range e.Secrets {
				r.AddSecret(s)
			}
			if got := r.Redact(e.In); got != e.Out {
				t.Errorf("%q:\n got %q\nwant %q", e.In, got, e.Out)
			}
			if got := r.Redact(e.Out); got != e.Out {
				t.Errorf("again, %q:\n got %q", e.Out, got)
			}
		})
	}
}

// What the shared examples do not say.
func TestSecretsAreHiddenInOtherForms(t *testing.T) {
	r := NewRedactor()
	r.AddSecret("short")
	for in, want := range map[string]string{
		"a short word":                    "a short word",
		"":                                "",
		`{\"token\":\"abc def\",\"n\":1}`: `{\"token\":\"…\",\"n\":1}`,
		`Cookie: a="x"; session=y`:        `Cookie: …`,
		// A header goes on past a quote to the end of its line; what is given with "=", or a key in quotes, does not.
		`Cookie: "a"; session=private-value`:                    `Cookie: …`,
		"Set-Cookie: \"a\"; b=private-value\nkept":              "Set-Cookie: …\nkept",
		`{"cookie":"a=private-value; b","n":1}`:                 `{"cookie":"…","n":1}`,
		`cookie="a" n=1`:                                        `cookie="…" n=1`,
		"password=\"two\nlines\" n=1":                           "password=\"…\" n=1",
		`"{\"a\":\"{\\\"token\\\":\\\"b c\\\",\\\"n\\\":1}\"}"`: `"{\"a\":\"{\\\"token\\\":\\\"…\\\",\\\"n\\\":1}\"}"`,
		"token::Kind is not a key":                              "token::Kind is not a key",
		// Brackets and single quotes may be of a URL: what closes around one is hidden with its query.
		"GET https://example.com/a(b)/x?session=private-value":    "GET https://example.com/a(b)/x?…",
		"https://user:p(w)@example.com/":                          "https://…@example.com/",
		"wss://u:a[b]'c{d}@h:1/x'y[z]?k=(v)'w kept":               "wss://…@h:1/x'y[z]?… kept",
		"see (https://a/b?c=d) 'https://u:p@h/x#y' and [ws://h]":  "see (https://a/b?… 'https://…@h/x?… and [ws://h]",
		"at https://u:p@[::1]:7742/a?b <https://h/?c>`ws://h/?d`": "at https://…@[::1]:7742/a?… <https://h/?…>`ws://h/?…`",
		`"Authorization: Basic eA==" was refused`:                 `"Authorization: …" was refused`,
		`token: Bearer abc`:                                       `token: …`,
		`sent Bearer abc.def`:                                     `sent Bearer …`,
		`password="never closed`:                                  `password="…`,
		`Get "http://a/b?c=d": EOF`:                               `Get "http://a/b?…": EOF`,
		`ya29.a0Af_x-y and AKIAIOSFODNN7EXAMPLE`:                  `… and …`,
		`eyJhbGciOi.eyJzdWIi.SflKxw-_ ok`:                         `… ok`,
		`api_key = abc, x`:                                        `api_key = …, x`,
		"日本語の token=あいう です":                                       "日本語の token=… です",
		"at /srv/AbCdEf0123456789AbCdEf0123456789AbCd":            "at /srv/AbCdEf0123456789AbCdEf0123456789AbCd",
	} {
		if got := r.Redact(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		} else if again := r.Redact(got); again != got {
			t.Errorf("%q, again: %q", got, again)
		}
	}
}

func FuzzRedactingAgainChangesNothing(f *testing.F) {
	f.Add(`x token="a\"b`, "secret")
	f.Add("https://a:b@c/d?e#f Bearer x", "c/d?e#")
	f.Fuzz(func(t *testing.T, text, secret string) {
		r := NewRedactor()
		// What hides may itself make one that ends as it writes ("?…").
		if !strings.ContainsAny(secret, "…?") {
			r.AddSecret(secret)
		}
		once := r.Redact(text)
		if again := r.Redact(once); again != once {
			t.Errorf("%q with %q: %q, and then %q", text, secret, once, again)
		}
	})
}
