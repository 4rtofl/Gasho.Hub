// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// What the TypeScript gasho-hub's checks mean, for JSON values decoded into any (map[string]any, []any, float64,
// string, bool, nil): JavaScript's typeof, truthiness, Number.isSafeInteger, string lengths in UTF-16 units, \p{Cc},
// String(v). The relay keeps to them so that it takes and refuses what it took and refused (src/js.rs of the Rust
// gasho-hub).

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
)

// undefinedValue is JavaScript's undefined: a property that is not there.
type undefinedValue struct{}

// MarshalJSON writes it as JSON.stringify writes undefined in an array. An object made with obj or set never holds it.
func (undefinedValue) MarshalJSON() ([]byte, error) { return []byte("null"), nil }

// undefined is what get gives for a property that is not there.
var undefined any = undefinedValue{}

// get is a property of a value as JavaScript reads it: undefined for what is not an object, or has no such key.
func get(v any, key string) any {
	if m, ok := v.(map[string]any); ok {
		if x, ok := m[key]; ok {
			return x
		}
	}
	return undefined
}

// defined is v !== undefined.
func defined(v any) bool {
	_, absent := v.(undefinedValue)
	return !absent
}

// str is typeof v === "string".
func str(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

// strOr is the string, or "" for what is not one.
func strOr(v any) string {
	s, _ := v.(string)
	return s
}

// number is typeof v === "number" (the numbers the relay makes itself too).
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	}
	return 0, false
}

// finite is typeof v === "number" && Number.isFinite(v).
func finite(v any) (float64, bool) {
	f, ok := number(v)
	if !ok || math.IsInf(f, 0) || math.IsNaN(f) {
		return 0, false
	}
	return f, true
}

// safeInteger is Number.isSafeInteger(v).
func safeInteger(v any) (int64, bool) {
	f, ok := finite(v)
	if !ok || f != math.Trunc(f) || math.Abs(f) > 9007199254740991 {
		return 0, false
	}
	return int64(f), true
}

// isBool is typeof v === "boolean".
func isBool(v any) bool {
	_, ok := v.(bool)
	return ok
}

// isTrue is v === true.
func isTrue(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

// isObject is a JSON object (not an array, not null).
func isObject(v any) bool {
	_, ok := v.(map[string]any)
	return ok
}

// array is Array.isArray(v), with its items.
func array(v any) ([]any, bool) {
	a, ok := v.([]any)
	return a, ok
}

// truthy is JavaScript's truthiness.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil, undefinedValue:
		return false
	case bool:
		return x
	case float64:
		return x != 0 && !math.IsNaN(x)
	case int64:
		return x != 0
	case int:
		return x != 0
	case string:
		return x != ""
	}
	return true
}

// jsEq is a === b for what JSON holds: objects and arrays are never the same one.
func jsEq(a, b any) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case undefinedValue:
		return !defined(b)
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	}
	if x, ok := number(a); ok {
		y, ok := number(b)
		return ok && x == y
	}
	return false
}

// jsLen is a string's length as JavaScript counts it (UTF-16 units).
func jsLen(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// jsSlice is s.slice(0, n): the first n UTF-16 units (a pair cut in two is dropped).
func jsSlice(s string, n int) string {
	units := 0
	for i, r := range s {
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		if units+w > n {
			return s[:i]
		}
		units += w
	}
	return s
}

// isJSSpace is what JavaScript's \s and trim() take as white space or a line end.
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// jsTrim is s.trim().
func jsTrim(s string) string { return strings.TrimFunc(s, isJSSpace) }

// jsTrimStart is s.trimStart().
func jsTrimStart(s string) string { return strings.TrimLeftFunc(s, isJSSpace) }

// hasControl is /\p{Cc}/u.test(s).
func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return true
		}
	}
	return false
}

// hasSpace is /\s/.test(s).
func hasSpace(s string) bool { return strings.ContainsFunc(s, isJSSpace) }

// jsString is String(v), for what can be shown in a message.
func jsString(v any) string {
	switch x := v.(type) {
	case undefinedValue:
		return "undefined"
	case nil:
		return "null"
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case map[string]any:
		return "[object Object]"
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			if item != nil && defined(item) {
				parts[i] = jsString(item)
			}
		}
		return strings.Join(parts, ",")
	}
	if f, ok := number(v); ok {
		return jsNumber(f)
	}
	return ""
}

// jsNumber is String(n). encoding/json writes a float64 as JavaScript does (ES6's number to string).
func jsNumber(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	b, _ := json.Marshal(f)
	return string(b)
}

// obj is a JSON object from its keys and values, leaving out the values that are undefined (as JSON.stringify does).
func obj(pairs ...any) map[string]any {
	m := make(map[string]any, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		if v := pairs[i+1]; defined(v) {
			m[pairs[i].(string)] = v
		}
	}
	return m
}

// set sets a key, or takes it away for undefined (assigning undefined).
func set(m map[string]any, key string, v any) {
	if defined(v) {
		m[key] = v
	} else {
		delete(m, key)
	}
}

// orNull is the value, or null for undefined.
func orNull(v any) any {
	if !defined(v) {
		return nil
	}
	return v
}

// clone is a copy of an object, one level deep: what is kept of it can change without changing the copy.
func clone(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// encode is JSON.stringify(v): no escaping of <, > and & (encoding/json escapes them by default).
func encode(v any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return []byte("null")
	}
	out := b.Bytes()
	return out[:len(out)-1]
}

// decode is JSON.parse of a value: what is not JSON is undefined.
func decode(raw []byte) any {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return undefined
	}
	return v
}
