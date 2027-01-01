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
	if len(examples) != 72 {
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
		// Of URLs with nothing between them, each has its user hidden, and the first query hides all after it.
		"[https://a/x](https://user:private-value@b/y)": "[https://a/x](https://…@b/y)",
		"https://a/x?next=https://u:p@b/":               "https://a/x?…",
		"https://a/x#y,HTTPS://u:p@b/ kept":             "https://a/x?… kept",
		"seehttps://u:p@a,wss://v:q@b:1/c":              "seehttps://…@a,wss://…@b:1/c",
		// A "/" of a password, which is to be encoded there: a port is digits.
		"https://u:pa/ss@host/x":        "https://…@host/x",
		"https://u:pa/s@s/@host/x":      "https://…@host/x",
		"https://u:/ss@host/x":          "https://…@host/x",
		"https://host:7742/@scope/name": "https://host:7742/@scope/name",
		// What nothing tells from an address and its path is left.
		"https://u:p@q/ss@host/x":    "https://…@q/ss@host/x",
		"https://u:12/ss@host/x":     "https://u:12/ss@host/x",
		"https://u:pa/ss?x@host/y":   "https://…/ss?…",
		"https://[::1]:7742/a?b":     "https://[::1]:7742/a?…",
		"at http://h:1, http://h:2;": "at http://h:1, http://h:2;",
		// A key is one wherever it is, and its value may be in the one before.
		"Basic password=private-value":                 "Basic …",
		`cookie=a; token="b c" kept`:                   `cookie=…`,
		"https://h/?cookie=a kept":                     "https://h/?… kept",
		"https://host/@scope/name?v=1":                 "https://host/@scope/name?…",
		`"Authorization: Basic eA==" was refused`:      `"Authorization: …" was refused`,
		`token: Bearer abc`:                            `token: …`,
		`sent Bearer abc.def`:                          `sent Bearer …`,
		`password="never closed`:                       `password="…`,
		`Get "http://a/b?c=d": EOF`:                    `Get "http://a/b?…": EOF`,
		`ya29.a0Af_x-y and AKIAIOSFODNN7EXAMPLE`:       `… and …`,
		`eyJhbGciOi.eyJzdWIi.SflKxw-_ ok`:              `… ok`,
		`api_key = abc, x`:                             `api_key = …, x`,
		"日本語の token=あいう です":                            "日本語の token=… です",
		"at /srv/AbCdEf0123456789AbCdEf0123456789AbCd": "at /srv/AbCdEf0123456789AbCdEf0123456789AbCd",
	} {
		if got := r.Redact(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		} else if again := r.Redact(got); again != got {
			t.Errorf("%q, again: %q", got, again)
		}
	}
}

const mark = "MARK0f0secret"

// inURL is a text with a URL that has the mark in its user ("user"), its query or its fragment, between a and b, with
// before and after around it; not ok when no rule could tell: what ends a URL is in it, or it is as a host or a path is.
func inURL(where, before, a, b, after string) (text string, ok bool) {
	secret := a + mark + b
	if strings.ContainsFunc(secret, endsURL) || strings.Contains(secret, "://") {
		return "", false
	}
	switch where {
	case "query":
		return before + "https://host/path?" + secret + after, true
	case "fragment":
		return before + "wss://host#" + secret + after, true
	}
	// What is before the "?" or "#", and the mark in it: after one, it is hidden in any case.
	url := secret + "@"
	if n := strings.IndexAny(url, "?#"); n >= 0 {
		url = url[:n]
	}
	at := strings.Index(url, mark)
	authority, _, _ := strings.Cut(url, "/")
	_, password, colon := strings.Cut(authority, ":")
	switch user := strings.LastIndexByte(authority, '@'); {
	case at < 0:
	case user >= 0:
		// Not user@host/MARK@x.
		ok = at < user
		if !ok {
			return "", false
		}
	case !colon || isPort(password):
		// host/MARK@x, host:7742/MARK@x and host/MARK?x.
		return "", false
	case !strings.Contains(url, "@") && (at >= len(authority) || strings.HasPrefix(authority, "[")):
		// u:p/MARK?x, which has no "@" before its "?", and [::1]/MARK?x.
		return "", false
	}
	return before + "http://" + secret + "@host" + after, true
}

// isPort says whether what is after the ":" of an address is a port, and what a line may have right after it.
func isPort(s string) bool {
	after := strings.TrimLeft(s, "0123456789")
	return after != s && strings.Trim(after, ":,.;)]}'") == ""
}

func hides(t *testing.T, text string) {
	t.Helper()
	r := NewRedactor()
	once := r.Redact(text)
	if strings.Contains(once, mark) {
		t.Errorf("%q: %q", text, once)
	}
	if again := r.Redact(once); again != once {
		t.Errorf("%q: %q, and then %q", text, once, again)
	}
}

// Wherever a secret is in the user, the query or the fragment of a URL, and whatever is around the URL, it is hidden.
func TestASecretIsHiddenAnywhereInAURL(t *testing.T) {
	around := []string{"", " ", "(", ")", "[", "](", ")[", "'", ",", ";", "x", "…", "/", "@", "/p@q", ":1/", "?q", "#f", "https://a/x", "](https://a/x)", ",ws://u:p@b/", "https://a?b=", "http://a:1", "あ"}
	within := []string{"", "u:", "u:1", "u:p/", "u:p?", "u:p#", "u:p@", ":", "a=b&c=", "u:1:", "(", "[x]", "'", "%40", "x/y", "あ"}
	tried := 0
	for _, where := range []string{"user", "query", "fragment"} {
		for _, before := range around {
			for _, after := range around {
				for _, a := range within {
					for _, b := range within {
						if text, ok := inURL(where, before, a, b, after); ok {
							tried++
							if hides(t, text); t.Failed() {
								return
							}
						}
					}
				}
			}
		}
	}
	if tried < 300_000 {
		t.Errorf("%d tried", tried)
	}
}

func FuzzASecretIsHiddenAnywhereInAURL(f *testing.F) {
	f.Add(byte(0), "[https://a/x](", "user:", "", "/y)")
	f.Add(byte(0), "", "u:pa/", "", "/x")
	f.Add(byte(1), "x,", "next=https:/", "&c", ",https://u:p@b/")
	f.Add(byte(2), "", "", "", "")
	f.Fuzz(func(t *testing.T, where byte, before, a, b, after string) {
		if text, ok := inURL([]string{"user", "query", "fragment"}[where%3], before, a, b, after); ok {
			hides(t, text)
		}
	})
}

// A secret is found in whatever else is hidden, and is told by its characters, not its bytes.
func TestSecretsToldAreHiddenWithWhatIsAroundThem(t *testing.T) {
	r := NewRedactor()
	r.AddSecret("ひみつ")
	r.AddSecret("aaaaaa")
	r.AddSecret("p%4a/rest")
	for in, want := range map[string]string{
		"ひみつ is short":                "ひみつ is short",
		"aaaaaaaaa b":                 "… b",
		"p%4A/rest p%4a/Rest":         "… p%4a/Rest",
		"p%254a%2frest p%254A%2Frest": "… p%254A%2Frest",
	} {
		if got := r.Redact(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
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
