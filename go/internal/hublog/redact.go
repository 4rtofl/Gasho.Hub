// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"cmp"
	"iter"
	"slices"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

const (
	// hidden is written in the place of a secret, and hiddenQuery in that of the query and the fragment of a URL.
	hidden      = "…"
	hiddenQuery = "?" + hidden
	// redactPasses is how often a text is gone over at most. Once is enough but where what was hidden has made a word of
	// its rest.
	redactPasses = 8
)

// Redactor hides the secrets of a text, the same way as gasho-log of Gasho.Daemon does (testdata/redact.json has the
// examples of both): the values it was told of; of a URL, the user and what follows "?" or "#"; the values of keys that
// name a secret (token=…, "password": "…", Authorization: …); what follows Bearer and Basic; and words of the form of a
// key or a token. Each is looked for in the text as it is, and what they find is hidden at once, parts that overlap as
// one: so none keeps another from finding its own. Of a path, which a log is of little use without, only the values told
// and what begins as a key does (ghp_…) are hidden. What is hidden once is not changed when it is hidden again.
type Redactor struct {
	// secrets is the values told, each as it is and percent-encoded. It is replaced, never changed, so that reading it
	// waits for nothing.
	secrets atomic.Pointer[[]string]
}

// NewRedactor is a Redactor that was told of no value.
func NewRedactor() *Redactor { return &Redactor{} }

// AddSecret has a value hidden wherever it is. One of fewer than 6 characters is not taken: it would hide common words.
func (r *Redactor) AddSecret(value string) {
	if utf8.RuneCountInString(value) < 6 {
		return
	}
	for {
		before := r.secrets.Load()
		var all []string
		if before != nil {
			all = slices.Clone(*before)
		}
		known := len(all)
		for _, form := range []string{value, percentEncoded(value)} {
			if !slices.Contains(all, form) {
				all = append(all, form)
			}
		}
		if len(all) == known {
			// The list stays the same one (pageWithout).
			return
		}
		if r.secrets.CompareAndSwap(before, &all) {
			return
		}
	}
}

// percentEncoded is s as a URL has it.
func percentEncoded(s string) string {
	const digits = "0123456789ABCDEF"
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
	var secrets []string
	if all := r.secrets.Load(); all != nil {
		secrets = *all
	}
	for range redactPasses {
		before := text
		if text = hideOnce(text, secrets); text == before {
			break
		}
	}
	return text
}

// part is a part of a text that is to be hidden, and what is put in its place.
type part struct {
	from, to int
	with     string
}

// parts is what is to be hidden.
type parts []part

func (p *parts) hide(from, to int) {
	if to > from {
		*p = append(*p, part{from, to, hidden})
	}
}

func hideOnce(text string, secrets []string) string {
	var found parts
	findInURLs(text, &found)
	// Before the others are among them.
	var queries []part
	for _, p := range found {
		if p.with == hiddenQuery {
			queries = append(queries, p)
		}
	}
	for _, s := range secrets {
		findSecret(text, s, &found)
	}
	findAfterSchemes(text, &found)
	findValues(text, queries, &found)
	findForms(text, &found)
	if len(found) == 0 {
		return text
	}
	// Of those that start at the same place, the one found first says what is put there.
	slices.SortStableFunc(found, func(a, b part) int { return cmp.Compare(a.from, b.from) })
	var out strings.Builder
	copied := 0
	for i := 0; i < len(found); {
		p := found[i]
		for i++; i < len(found) && found[i].from < p.to; i++ {
			p.to = max(p.to, found[i].to)
		}
		out.WriteString(text[copied:p.from])
		out.WriteString(p.with)
		copied = p.to
	}
	out.WriteString(text[copied:])
	return out.String()
}

// findSecret finds a value told.
func findSecret(text, secret string, found *parts) {
	// As far as it is the same in any case.
	start := secret
	if n := strings.IndexByte(secret, '%'); n >= 0 {
		start = secret[:n+1]
	}
	for at := 0; ; at++ {
		n := strings.Index(text[at:], start)
		if n < 0 {
			return
		}
		at += n
		if startsWith(text[at:], secret) {
			found.hide(at, at+len(secret))
		}
	}
}

// startsWith says whether text starts with secret, the two digits after a "%" in any case: a URL may have them in either.
func startsWith(text, secret string) bool {
	if len(text) < len(secret) {
		return false
	}
	digits := 0
	for i := range len(secret) {
		s, c := secret[i], text[i]
		if digits > 0 {
			digits--
			s, c = lower(s), lower(c)
		} else if s == '%' {
			digits = 2
		}
		if s != c {
			return false
		}
	}
	return true
}

func lower(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		c += 'a' - 'A'
	}
	return c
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

// pastBlanks is past the blanks at i, and past line breaks, if lines says so.
func pastBlanks(s string, i int, lines bool) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || lines && (s[i] == '\r' || s[i] == '\n')) {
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

// ---- URLs ----

var schemes = []string{"http", "https", "ws", "wss"}

// endsURL is what no URL goes on past. Brackets and single quotes may be of a URL, and may close around one: they are taken
// for its own, and hidden with its query, rather than that some of it is left.
func endsURL(c rune) bool {
	return unicode.IsSpace(c) || unicode.IsControl(c) || strings.ContainsRune("\"<>`", c)
}

// nextURL is the first URL at from or after it: where its scheme starts, and where what is after its "://" does.
func nextURL(s string, from int) (start, rest int, ok bool) {
	for at := from; ; {
		n := strings.Index(s[at:], "://")
		if n < 0 {
			return 0, 0, false
		}
		colon := at + n
		at = colon + 3
		for _, scheme := range schemes {
			if start := colon - len(scheme); start >= from && strings.EqualFold(s[start:colon], scheme) {
				return start, at, true
			}
		}
	}
}

// findInURLs finds the user of each URL, and its query with all that is after it up to what ends a URL: other URLs too,
// which may be of the query. Without a query, a URL ends where the next one starts.
func findInURLs(s string, found *parts) {
	_, at, ok := nextURL(s, 0)
	// What ends a URL, at or after at.
	stop := 0
	for ok {
		if stop < at {
			stop = next(s, at, endsURL)
		}
		start, rest, more := nextURL(s, at)
		end := stop
		if more {
			end = min(end, start)
		}
		query := end
		if n := strings.IndexAny(s[at:end], "?#"); n >= 0 {
			query = at + n
		}
		if user := userEnd(s[at:query]); user >= 0 {
			*found = append(*found, part{at, at + user, hidden})
		}
		if query < end {
			*found = append(*found, part{query, stop, hiddenQuery})
			_, rest, more = nextURL(s, stop)
		}
		at, ok = rest, more
	}
}

// userEnd is where the user and the password of a URL end, of what it is from after "://" to its query; -1 when it has
// none that can be told.
func userEnd(s string) int {
	authority, _, _ := strings.Cut(s, "/")
	if user := strings.LastIndexByte(authority, '@'); user >= 0 {
		return user
	}
	_, port, colon := strings.Cut(authority, ":")
	if !colon {
		return -1
	}
	// What comes right after a port may be the line's: "not handed over to http://host:7740: why".
	after := strings.TrimLeft(port, "0123456789")
	if after != port && strings.Trim(after, ":,.;)]}'") == "" {
		return -1
	}
	// After the ":" is no port, but a password with a "/" or a "?" that should have been encoded. With a "?", the "@" is
	// after it, and nothing tells what the host is; but an address of IPv6 has such a ":" itself.
	if user := strings.LastIndexByte(s, '@'); user >= 0 || strings.HasPrefix(authority, "[") {
		return user
	}
	return len(authority)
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

// closing is where the quote that closes q starts, from i on: one within what is quoted has more backslashes. Without
// one, it is where the text ends, or the line, if it may not go on past that.
func (q quote) closing(s string, i int, inLine bool) (at int, ok bool) {
	slashes := 0
	for ; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			slashes++
			continue
		case inLine && (s[i] == '\r' || s[i] == '\n'):
			return i, false
		case s[i] == q.mark && slashes%(2*(q.slashes+1)) == q.slashes:
			return i - q.slashes, true
		}
		slashes = 0
	}
	return len(s), false
}

// valueOf is where the value of the key that ends at end starts, whether the key was in quotes, and what is between them
// (":" or "="). Not ok when it is no key. JSON may have a line break on either side of its ":".
func valueOf(s string, end int) (at int, quoted bool, between byte, ok bool) {
	_, at, quoted = quoteAt(s, end)
	at = pastBlanks(s, at, quoted)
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
	return pastBlanks(s, at, quoted), quoted, between, true
}

// ends finds where what starts at a place ends. For each place up to there it is the same, and not looked for again: so
// many keys within one value take no longer than one.
type ends struct {
	is func(rune) bool
	// from and to are the place looked from last, and the end found.
	from, to int
	looked   bool
}

// endsOfWord finds the end of a value that is not in quotes.
func endsOfWord() *ends {
	return &ends{is: func(c rune) bool { return unicode.IsSpace(c) || strings.ContainsRune("&,;\"')", c) }}
}

func endsOfLine() *ends { return &ends{is: func(c rune) bool { return c == '\r' || c == '\n' }} }

func (e *ends) after(s string, at int) int {
	if !e.looked || at < e.from || at > e.to {
		e.from, e.to, e.looked = at, next(s, at, e.is), true
	}
	return e.to
}

// around is the quote, if there is one, that what a value is in starts with: it is not one of the value's.
type around struct {
	quote
	is bool
}

func aroundOf(s string, from int) around {
	q, ok := quoteBefore(s, from)
	return around{q, ok}
}

// valueEnd is the end of the word at i that a value is, with its scheme (Bearer x, Bearer "x").
func valueEnd(s string, i int, in around, words *ends) int {
	end := words.after(s, i)
	if !isScheme(s[i:end]) {
		return end
	}
	value := pastBlanks(s, end, false)
	if q, inner, ok := quotedValue(s, end, value, in); ok {
		at, closed := q.closing(s, inner, false)
		if closed {
			at += q.slashes + 1
		}
		return at
	}
	return words.after(s, value)
}

// quotedValue is the quote that the value at value of a scheme that ends at end is in, and where what it quotes starts.
func quotedValue(s string, end, value int, in around) (q quote, inner int, ok bool) {
	q, inner, ok = quoteAt(s, value)
	return q, inner, ok && value > end && !(in.is && in.quote == q)
}

func isScheme(word string) bool {
	return strings.EqualFold(word, "bearer") || strings.EqualFold(word, "basic")
}

// words goes through the words of a text: where each starts and ends.
func words(s string) iter.Seq2[int, int] {
	return func(yield func(int, int) bool) {
		for at := 0; at < len(s); at++ {
			if !isWord(s[at]) {
				continue
			}
			from := at
			if at = wordEnd(s, from); !yield(from, at) {
				return
			}
		}
	}
}

// findAfterSchemes finds what follows Bearer and Basic.
func findAfterSchemes(s string, found *parts) {
	ofWord := endsOfWord()
	for from, end := range words(s) {
		if !isScheme(s[from:end]) {
			continue
		}
		value := pastBlanks(s, end, false)
		if value == end {
			continue
		}
		in := aroundOf(s, from)
		if q, inner, ok := quotedValue(s, end, value, in); ok {
			to, _ := q.closing(s, inner, false)
			found.hide(inner, to)
		} else {
			found.hide(value, valueEnd(s, value, in, ofWord))
		}
	}
}

// findValues finds the values of the keys that name a secret, each by itself: what is of one value may be the name of
// another key, whose value follows. queries are those of the URLs.
func findValues(s string, queries []part, found *parts) {
	ofWord, ofLine := endsOfWord(), endsOfLine()
	for from, end := range words(s) {
		word := s[from:end]
		line := endsWith(word, lineKeys)
		if !line && !endsWith(word, valueKeys) {
			continue
		}
		value, keyQuoted, between, ok := valueOf(s, end)
		if !ok {
			continue
		}
		// Within the query of a URL, cookie=x has the line go on after it.
		for len(queries) > 0 && queries[0].to <= from {
			queries = queries[1:]
		}
		if len(queries) > 0 && from >= queries[0].from {
			line = false
		}
		in := aroundOf(s, from)
		in.is = in.is && !keyQuoted
		// `Cookie: "a"; b` goes on to the end of the line; `"cookie":"a"` and `cookie="a"` do not.
		if q, inner, quoted := quoteAt(s, value); quoted && (!line || keyQuoted || between == '=') {
			to, _ := q.closing(s, inner, false)
			found.hide(inner, to)
			continue
		}
		switch {
		case line && in.is:
			// 'Cookie: a': to the quote that closes what the header is in.
			to, _ := in.closing(s, value, true)
			found.hide(value, to)
		case line:
			found.hide(value, ofLine.after(s, value))
		default:
			found.hide(value, valueEnd(s, value, in, ofWord))
		}
	}
}

// ---- the forms of keys and tokens ----

// findForms finds the words that have the form of a key or a token.
func findForms(s string, found *parts) {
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
		found.hide(from, at)
	}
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
