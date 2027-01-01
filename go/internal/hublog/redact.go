// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"cmp"
	"slices"
	"strings"
	"sync/atomic"
	"unicode"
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

func isAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// wordEnd is the end of the word at i.
func wordEnd(s string, i int) int {
	for i < len(s) && isWord(s[i]) {
		i++
	}
	return i
}

func pastBlanks(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

// next is the first place from i on of a character that is one; the end when there is none.
func next(s string, i int, is func(rune) bool) int {
	if n := strings.IndexFunc(s[i:], is); n >= 0 {
		return i + n
	}
	return len(s)
}

// endsWith says whether s ends with one of ends, which are in lower case, in any case.
func endsWith(s string, ends []string) bool {
	return slices.ContainsFunc(ends, func(end string) bool {
		return len(s) >= len(end) && strings.EqualFold(s[len(s)-len(end):], end)
	})
}

// hiding is a text of which some parts, from the first to the last, are replaced.
type hiding struct {
	text string
	out  strings.Builder
	// copied is how far text is in out.
	copied int
}

func (h *hiding) replace(from, to int, with string) {
	h.out.WriteString(h.text[h.copied:from])
	h.out.WriteString(with)
	h.copied = to
}

func (h *hiding) done() string {
	if h.copied == 0 {
		return h.text
	}
	return h.out.String() + h.text[h.copied:]
}

// ---- URLs ----

var schemes = []string{"http", "https", "ws", "wss"}

// endsURL is what no URL goes on past.
func endsURL(c rune) bool {
	return unicode.IsSpace(c) || unicode.IsControl(c) || strings.ContainsRune("\"'<>`\\(){}[]", c)
}

// hostEnd is the end of the host (with the user before it, and the port after) at i.
func hostEnd(s string, i int) int {
	host, inIPv6 := i, false
	for n, c := range s[i:] {
		at := i + n
		switch {
		case c == '[' && at == host:
			inIPv6 = true
		case c == ']' && inIPv6:
			inIPv6 = false
		case c == '@':
			host = at + 1
		case c == '/' || c == '?' || c == '#' || endsURL(c):
			return at
		}
	}
	return len(s)
}

// hideInURLs hides the user and the query of each URL.
func hideInURLs(s string) string {
	h := hiding{text: s}
	for at := 0; ; {
		n := strings.Index(s[at:], "://")
		if n < 0 {
			return h.done()
		}
		colon := at + n
		at = colon + 3
		if !endsWith(s[:colon], schemes) {
			continue
		}
		host := hostEnd(s, at)
		if user := strings.LastIndexByte(s[at:host], '@'); user >= 0 {
			h.replace(at, at+user, hidden)
		}
		// The path, and then the query or the fragment: it may hold brackets, which are hidden with it.
		at = next(s, host, func(c rune) bool { return c == '?' || c == '#' || endsURL(c) })
		if at < len(s) && (s[at] == '?' || s[at] == '#') {
			query := at
			at = next(s, query, func(c rune) bool { return endsURL(c) && !strings.ContainsRune("(){}[]", c) })
			h.replace(query, at, "?"+hidden)
		}
	}
}

// ---- the values of keys ----

var (
	// lineKeys end the names of what is a secret to the end of its line.
	lineKeys = []string{"authorization", "cookie"}
	// valueKeys end the names of what is a secret as one value.
	valueKeys = []string{"token", "secret", "password", "passwd", "apikey", "api-key", "api_key", "gasho_device"}
)

// quote is a quote with the backslashes before it: within a string within a string, it is written \".
type quote struct {
	mark    byte
	slashes int
}

// quoteAt is the quote at i, and where it ends.
func quoteAt(s string, i int) (q quote, past int, ok bool) {
	for i+q.slashes < len(s) && s[i+q.slashes] == '\\' {
		q.slashes++
	}
	past = i + q.slashes + 1
	if past > len(s) || s[past-1] != '"' && s[past-1] != '\'' {
		return quote{}, i, false
	}
	q.mark = s[past-1]
	return q, past, true
}

// quoteBefore is the quote that ends right before end.
func quoteBefore(s string, end int) (q quote, ok bool) {
	if end == 0 || s[end-1] != '"' && s[end-1] != '\'' {
		return quote{}, false
	}
	q.mark = s[end-1]
	for i := end - 2; i >= 0 && s[i] == '\\'; i-- {
		q.slashes++
	}
	return q, true
}

// closing is where the quote that closes q starts, from i on: one within what is quoted has more backslashes.
func (q quote) closing(s string, i int) (at int, ok bool) {
	slashes := 0
	for ; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			slashes++
			continue
		case s[i] == q.mark && slashes%(2*(q.slashes+1)) == q.slashes:
			return i - q.slashes, true
		}
		slashes = 0
	}
	return 0, false
}

// valueOf is where the value of the key that ends at end starts, whether the key was in quotes, and what is between them
// (":" or "="). Not ok when it is no key.
func valueOf(s string, end int) (at int, quoted bool, between byte, ok bool) {
	_, at, quoted = quoteAt(s, end)
	at = pastBlanks(s, at)
	if at >= len(s) || s[at] != ':' && s[at] != '=' {
		return 0, false, 0, false
	}
	between = s[at]
	// A path of Rust or C++: token::Kind.
	if between == ':' && strings.HasPrefix(s[at:], "::") {
		return 0, false, 0, false
	}
	// == and =>, too.
	for at++; at < len(s) && (s[at] == '=' || s[at] == '>'); at++ {
	}
	return pastBlanks(s, at), quoted, between, true
}

// valueEnd is the end of the word at i that a value is, with its scheme (Bearer x).
func valueEnd(s string, i int) int {
	ends := func(c rune) bool { return unicode.IsSpace(c) || strings.ContainsRune("&,;\"')", c) }
	end := next(s, i, ends)
	if isScheme(s[i:end]) {
		return next(s, pastBlanks(s, end), ends)
	}
	return end
}

func isScheme(word string) bool {
	return strings.EqualFold(word, "bearer") || strings.EqualFold(word, "basic")
}

// hideValues hides the values of the keys that name a secret, and the word after Bearer and Basic.
func hideValues(s string) string {
	h := hiding{text: s}
	hide := func(from, to int) int {
		if to > from {
			h.replace(from, to, hidden)
		}
		return to
	}
	for at := 0; at < len(s); {
		if !isWord(s[at]) {
			at++
			continue
		}
		from := at
		at = wordEnd(s, from)
		word := s[from:at]
		if isScheme(word) {
			if value := pastBlanks(s, at); value > at {
				at = hide(value, valueEnd(s, value))
			}
			continue
		}
		line := endsWith(word, lineKeys)
		if !line && !endsWith(word, valueKeys) {
			continue
		}
		value, keyQuoted, between, ok := valueOf(s, at)
		if !ok {
			continue
		}
		// `Cookie: "a"; b` goes on to the end of the line; `"cookie":"a"` and `cookie="a"` do not.
		if q, inner, quoted := quoteAt(s, value); quoted && (!line || keyQuoted || between == '=') {
			end, closed := q.closing(s, inner)
			if !closed {
				end = len(s)
			}
			at = hide(inner, end)
			continue
		}
		end := 0
		if line {
			end = next(s, value, func(c rune) bool { return c == '\r' || c == '\n' })
			// 'Cookie: a': to the quote that closes what the header is in.
			if q, quoted := quoteBefore(s, from); quoted && !keyQuoted {
				if closed, ok := q.closing(s[:end], value); ok {
					end = closed
				}
			}
		} else {
			end = valueEnd(s, value)
		}
		at = max(at, hide(value, end))
	}
	return h.done()
}

// ---- the forms of keys and tokens ----

// hideForms hides the words that have the form of a key or a token.
func hideForms(s string) string {
	h := hiding{text: s}
	slash := func(i int) bool { return i >= 0 && i < len(s) && (s[i] == '/' || s[i] == '\\') }
	for at := 0; at < len(s); {
		if !isWord(s[at]) {
			at++
			continue
		}
		from := at
		at = wordEnd(s, from)
		if end, ok := dotted(s, from, at); ok {
			at = end
		} else if word := s[from:at]; !beginsAsKey(word) && (slash(from-1) || slash(at) || !isRegistrationCode(word) && !isToken(word)) {
			// A folder may have any name: within a path, only what begins as a key does is hidden.
			continue
		}
		h.replace(from, at, hidden)
	}
	return h.done()
}

// dotted is the end of a JWT (eyJ….eyJ….…) or of a token of Google (ya29.…) whose first word is from from to end.
func dotted(s string, from, end int) (past int, ok bool) {
	more := func(end int) (int, bool) {
		if end < len(s) && s[end] == '.' {
			return wordEnd(s, end+1), true
		}
		return end, false
	}
	if strings.HasPrefix(s[from:end], "eyJ") {
		second, ok := more(end)
		if !ok || !strings.HasPrefix(s[end+1:second], "eyJ") {
			return 0, false
		}
		return more(second)
	}
	if s[from:end] != "ya29" {
		return 0, false
	}
	for past = end; ; ok = true {
		n, there := more(past)
		if !there || n == past+1 {
			return past, ok
		}
		past = n
	}
}

// beginsAsKey says whether a word is an API key, by how it begins.
func beginsAsKey(word string) bool {
	return len(word) >= 20 && strings.HasPrefix(word, "sk-") ||
		slices.ContainsFunc([]string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_"}, func(start string) bool {
			return len(word) > len(start) && strings.HasPrefix(word, start)
		}) ||
		len(word) > 5 && strings.HasPrefix(word, "xox") && isAlnum(word[3]) && word[4] == '-' ||
		len(word) == 20 && strings.HasPrefix(word, "AKIA") && !strings.ContainsFunc(word, func(c rune) bool {
			return (c < 'A' || c > 'Z') && (c < '0' || c > '9')
		}) ||
		len(word) == 39 && strings.HasPrefix(word, "AIza")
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
