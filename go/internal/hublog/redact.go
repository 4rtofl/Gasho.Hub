// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"cmp"
	"slices"
	"strings"
	"sync/atomic"
)

// hidden is written in the place of a secret.
const hidden = "…"

// Redactor hides the secrets of a text, the same way as gasho-log of Gasho.Daemon does (testdata/redact.json has the
// examples of both). In this order: the values it was told of; of a URL, the user and what follows "?" or "#"; the
// values of keys that name a secret (token=…, "password": "…", Authorization: …), and what follows Bearer and Basic; and
// words of the form of a key or a token. Of a path, which a log is of little use without, only the values told and what
// begins as a key does (ghp_…) are hidden. What is hidden once is not changed when it is hidden again.
type Redactor struct {
	// secrets is the values told, each as it is and percent-encoded, the longest first. It is replaced, never changed, so
	// that reading it waits for nothing.
	secrets atomic.Pointer[[]string]
}

// NewRedactor is a Redactor that was told of no value.
func NewRedactor() *Redactor { return &Redactor{} }

// AddSecret has a value hidden wherever it is. One of fewer than 6 bytes is not taken: it would hide common words.
func (r *Redactor) AddSecret(value string) {
	if len(value) < 6 {
		return
	}
	forms := []string{value, percentEncoded(value, "0123456789ABCDEF"), percentEncoded(value, "0123456789abcdef")}
	for {
		before := r.secrets.Load()
		var all []string
		if before != nil {
			all = append(all, *before...)
		}
		all = append(all, forms...)
		slices.SortFunc(all, func(a, b string) int { return cmp.Or(cmp.Compare(len(b), len(a)), strings.Compare(a, b)) })
		all = slices.Compact(all)
		if r.secrets.CompareAndSwap(before, &all) {
			return
		}
	}
}

func percentEncoded(s, digits string) string {
	var b strings.Builder
	for i := range len(s) {
		if c := s[i]; isWord(c) || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			b.Write([]byte{'%', digits[c>>4], digits[c&15]})
		}
	}
	return b.String()
}

// Redact is text with its secrets hidden.
func (r *Redactor) Redact(text string) string {
	if secrets := r.secrets.Load(); secrets != nil {
		for _, s := range *secrets {
			text = strings.ReplaceAll(text, s, hidden)
		}
	}
	return hideForms(hideValues(hideInURLs(text)))
}

// isWord is a character of a key or a token.
func isWord(c byte) bool { return isAlnum(c) || c == '_' || c == '-' }

func isAlnum(c byte) bool { return isLetter(c) || c >= '0' && c <= '9' }

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func isSpace(c byte) bool { return c <= ' ' }

// wordEnd is the end of the word at i.
func wordEnd(s string, i int) int {
	for i < len(s) && isWord(s[i]) {
		i++
	}
	return i
}

// until is the first place from i of a white space or one of stops.
func until(s string, i int, stops string) int {
	for i < len(s) && !isSpace(s[i]) && strings.IndexByte(stops, s[i]) < 0 {
		i++
	}
	return i
}

// ---- URLs ----

var schemes = []string{"https://", "http://", "wss://", "ws://"}

// hideInURLs hides the user and the query of each URL.
func hideInURLs(s string) string {
	var b strings.Builder
	done := 0
	for i := 0; i < len(s); i++ {
		if i > 0 && isAlnum(s[i-1]) {
			continue
		}
		n := 0
		for _, scheme := range schemes {
			if len(s)-i >= len(scheme) && strings.EqualFold(s[i:i+len(scheme)], scheme) {
				n = len(scheme)
			}
		}
		if n == 0 {
			continue
		}
		stops := "\"<>`"
		if i > 0 && s[i-1] == '\'' {
			stops += "'"
		}
		end := until(s, i+n, stops)
		url := s[i+n : end]
		b.WriteString(s[done : i+n])
		rest := strings.IndexAny(url, "?#")
		if rest < 0 {
			rest = len(url)
		}
		host := strings.IndexByte(url[:rest], '/')
		if host < 0 {
			host = rest
		}
		if at := strings.LastIndexByte(url[:host], '@'); at >= 0 {
			b.WriteString(hidden)
			url, rest = url[at:], rest-at
		}
		b.WriteString(url[:rest])
		if rest < len(url) {
			b.WriteString("?" + hidden)
		}
		done, i = end, end-1
	}
	if done == 0 {
		return s
	}
	b.WriteString(s[done:])
	return b.String()
}

// ---- the values of keys ----

var (
	// lineKeys end the names of what is a secret to the end of its line.
	lineKeys = []string{"authorization", "cookie"}
	// valueKeys end the names of what is a secret as one value.
	valueKeys = []string{"token", "secret", "password", "passwd", "apikey", "api-key", "api_key", "gasho_device"}
)

// hideValues hides the values of the keys that name a secret, and the word after Bearer and Basic.
func hideValues(s string) string {
	var b strings.Builder
	done := 0
	for i := 0; i < len(s); {
		if !isWord(s[i]) {
			i++
			continue
		}
		end := wordEnd(s, i)
		from, to, ok := secretAfter(s, i, end)
		if !ok {
			i = end
			continue
		}
		b.WriteString(s[done:from])
		b.WriteString(hidden)
		done, i = to, to
	}
	if done == 0 {
		return s
	}
	b.WriteString(s[done:])
	return b.String()
}

// secretAfter is where the secret that the word at start (to end) names is, if it names one.
func secretAfter(s string, start, end int) (from, to int, ok bool) {
	word := strings.ToLower(s[start:end])
	if isScheme(word) {
		from = skipBlanks(s, end)
		to = until(s, from, "\"',;)")
		return from, to, from > end && to > from
	}
	ends := func(names []string) bool {
		return slices.ContainsFunc(names, func(name string) bool { return strings.HasSuffix(word, name) })
	}
	line := ends(lineKeys)
	if !line && !ends(valueKeys) {
		return 0, 0, false
	}
	// "key": the quote that ends it, then ":" or "=".
	i := end + len(quoteAt(s, end))
	i = skipBlanks(s, i)
	if i >= len(s) || s[i] != ':' && s[i] != '=' {
		return 0, 0, false
	}
	from = skipBlanks(s, i+1)
	if quote := quoteAt(s, from); quote != "" {
		from += len(quote)
		to = closing(s, from, quote)
		return from, to, to > from
	}
	if line {
		to = len(s)
		if n := strings.IndexByte(s[from:], '\n'); n >= 0 {
			to = from + n
		}
		// The key is itself in quotes ("Authorization: Basic x"): they end it, as single ones do right before it.
		lineStart := strings.LastIndexByte(s[:start], '\n') + 1
		if quotes := strings.Count(s[lineStart:start], `"`) - strings.Count(s[lineStart:start], `\"`); quotes%2 == 1 {
			to = min(to, closing(s, from, `"`))
		} else if start > 0 && s[start-1] == '\'' {
			to = min(to, closing(s, from, "'"))
		}
		return from, to, to > from
	}
	to = until(s, from, "&,;\"')")
	if isScheme(strings.ToLower(s[from:to])) {
		if next := skipBlanks(s, to); next > to {
			to = until(s, next, "&,;\"')")
		}
	}
	return from, to, to > from
}

func isScheme(word string) bool { return word == "bearer" || word == "basic" }

func skipBlanks(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

// quoteAt is the quote at i, one that is escaped (\") with its escape; "" when there is none.
func quoteAt(s string, i int) string {
	for _, quote := range []string{`"`, `'`, `\"`} {
		if strings.HasPrefix(s[min(i, len(s)):], quote) {
			return quote
		}
	}
	return ""
}

// closing is where quote closes what begins at i: not where it is escaped. What is never closed ends with its line.
func closing(s string, i int, quote string) int {
	for i < len(s) && s[i] != '\n' {
		if strings.HasPrefix(s[i:], quote) {
			return i
		}
		if s[i] == '\\' && i+1 < len(s) && s[i+1] != '\n' {
			i++
		}
		i++
	}
	return i
}

// ---- the forms of keys and tokens ----

var prefixes = []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_"}

// hideForms hides the words that have the form of a key or a token.
func hideForms(s string) string {
	var b strings.Builder
	done := 0
	for i := 0; i < len(s); {
		if !isWord(s[i]) {
			i++
			continue
		}
		end := wordEnd(s, i)
		to := secretWord(s, i, end)
		if to > i {
			b.WriteString(s[done:i])
			b.WriteString(hidden)
			done, end = to, to
		}
		i = end
	}
	if done == 0 {
		return s
	}
	b.WriteString(s[done:])
	return b.String()
}

// secretWord is the end of the secret that the word at start (to end) is or begins; start when it is none.
func secretWord(s string, start, end int) int {
	word := s[start:end]
	switch {
	case strings.HasPrefix(word, "sk-") && len(word) >= 20,
		slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(word, p) && len(word) > len(p) }),
		len(word) > 5 && word[:3] == "xox" && word[4] == '-',
		strings.HasPrefix(word, "AKIA") && len(word) == 20,
		strings.HasPrefix(word, "AIza") && len(word) == 39:
		return end
	case word == "ya29" && end+1 < len(s) && s[end] == '.' && isWord(s[end+1]):
		for end < len(s) && (isWord(s[end]) || s[end] == '.') {
			end++
		}
		return end
	case strings.HasPrefix(word, "eyJ") && strings.HasPrefix(s[end:], ".eyJ"):
		// A JWT: three words, a "." between them.
		second := wordEnd(s, end+1)
		if second < len(s) && s[second] == '.' {
			return wordEnd(s, second+1)
		}
		return second
	}
	// A folder or a file of a path may have a name of any form.
	slash := func(i int) bool { return i >= 0 && i < len(s) && (s[i] == '/' || s[i] == '\\') }
	if slash(start-1) || slash(end) {
		return start
	}
	if isRegistrationCode(word) || isToken(word) {
		return end
	}
	return start
}

// isRegistrationCode is the form of auth.NewPairingCode: ABCD-EF23.
func isRegistrationCode(word string) bool {
	if len(word) != 9 || word[4] != '-' {
		return false
	}
	for i := range len(word) {
		if c := word[i]; i != 4 && !(c >= 'A' && c <= 'Z' || c >= '2' && c <= '9') {
			return false
		}
	}
	return true
}

// isToken is the form of a token in base64url: 32 characters or more with upper case, lower case and digits, or the 43
// of one of gasho-hub's (auth.NewToken), which may have no digit. The id of a session and a commit have no upper case.
func isToken(word string) bool {
	if len(word) < 32 {
		return false
	}
	var upper, lower, digit bool
	for i := range len(word) {
		c := word[i]
		upper = upper || c >= 'A' && c <= 'Z'
		lower = lower || c >= 'a' && c <= 'z'
		digit = digit || c >= '0' && c <= '9'
	}
	return upper && lower && (digit || len(word) == 43)
}
