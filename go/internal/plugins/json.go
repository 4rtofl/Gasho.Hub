// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Object is a JSON object that keeps the order of its keys, as serde_json does in the Rust gasho-hub (its
// preserve_order): a manifest is checked key by key in the order it was written, and given to browsers in that
// order. A key written twice keeps its first place and its last value.
type Object struct {
	keys   []string
	values map[string]any
}

// NewObject is an empty object.
func NewObject() *Object { return &Object{values: map[string]any{}} }

// Get is the value of key, and whether it is there (a JSON null is there, as nil).
func (o *Object) Get(key string) (any, bool) {
	if o == nil {
		return nil, false
	}
	v, ok := o.values[key]
	return v, ok
}

// Has says whether key is there.
func (o *Object) Has(key string) bool {
	_, ok := o.Get(key)
	return ok
}

// Set puts value at key: at its place when it is there, last when it is not.
func (o *Object) Set(key string, value any) {
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value
}

// Keys is the keys, in their order.
func (o *Object) Keys() []string {
	if o == nil {
		return nil
	}
	return slices.Clone(o.keys)
}

// Len is how many keys there are.
func (o *Object) Len() int {
	if o == nil {
		return 0
	}
	return len(o.keys)
}

// MarshalJSON writes the object with its keys in their order.
func (o *Object) MarshalJSON() ([]byte, error) {
	if o == nil {
		return []byte("null"), nil
	}
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		key, _ := json.Marshal(k)
		b.Write(key)
		b.WriteByte(':')
		v, err := json.Marshal(o.values[k])
		if err != nil {
			return nil, err
		}
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// UnmarshalJSON reads an object, keeping the order of its keys.
func (o *Object) UnmarshalJSON(data []byte) error {
	v, err := Decode(data)
	if err != nil {
		return err
	}
	obj, ok := v.(*Object)
	if !ok {
		return errors.New("not a JSON object")
	}
	*o = *obj
	return nil
}

// Decode reads one JSON value: objects as *Object, arrays as []any, numbers as json.Number (written as they were
// read), strings, booleans and nil.
func Decode(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("trailing data after the JSON value")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch d := t.(type) {
	case json.Delim:
		switch d {
		case '{':
			o := NewObject()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				o.Set(kt.(string), v)
			}
			_, err := dec.Token()
			return o, err
		case '[':
			list := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			}
			_, err := dec.Token()
			return list, err
		}
		return nil, errors.New("unexpected delimiter")
	default:
		return t, nil
	}
}

// ---- values as JavaScript sees them ----

func asObject(v any) (*Object, bool) {
	o, ok := v.(*Object)
	return o, ok && o != nil
}

func asString(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

// asNumber is a JSON number's value (serde_json's as_f64).
func asNumber(v any) (float64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := strconv.ParseFloat(string(n), 64)
	return f, err == nil
}

// get is the value of key of an object (nothing for any other value, as serde_json's get).
func get(v any, key string) (any, bool) {
	o, ok := asObject(v)
	if !ok {
		return nil, false
	}
	return o.Get(key)
}

// jsLen is a string's length in JavaScript: its UTF-16 units.
func jsLen(s string) int { return len(utf16.Encode([]rune(s))) }

// jsTrim is JavaScript's trim(): white space and line ends at both ends.
func jsTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == 0xFEFF })
}

// jsSlice is JavaScript's slice(0, n): the first n UTF-16 units (a pair cut in two is dropped).
func jsSlice(s string, n int) string {
	units := 0
	for i, r := range s {
		units += len(utf16.Encode([]rune{r}))
		if units > n {
			return s[:i]
		}
	}
	return s
}

// jsNumber is a number as the Rust gasho-hub writes it in a message (js::number).
func jsNumber(n float64) string {
	if n == float64(int64(n)) && n < 1e21 && n > -1e21 {
		return strconv.FormatFloat(n, 'f', 0, 64)
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

// equal says whether two JSON values are the same (an object's keys in any order).
func equal(a, b any) bool {
	switch x := a.(type) {
	case *Object:
		y, ok := b.(*Object)
		if !ok || x.Len() != y.Len() {
			return false
		}
		for _, k := range x.keys {
			yv, ok := y.Get(k)
			if !ok || !equal(x.values[k], yv) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		return ok && slices.EqualFunc(x, y, equal)
	case json.Number:
		y, ok := b.(json.Number)
		if !ok {
			return false
		}
		// serde_json's numbers: integers equal as integers, others as floats; an integer is never a float.
		xi, xErr := strconv.ParseInt(string(x), 10, 64)
		yi, yErr := strconv.ParseInt(string(y), 10, 64)
		if xErr == nil || yErr == nil {
			return xErr == nil && yErr == nil && xi == yi
		}
		xf, _ := asNumber(x)
		yf, _ := asNumber(y)
		return xf == yf
	default:
		return a == b
	}
}

// encodeURIComponent is JavaScript's encodeURIComponent.
func encodeURIComponent(s string) string {
	const keep = "-_.!~*'()"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte(keep, c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteString("%" + strings.ToUpper(strconv.FormatUint(uint64(c)>>4, 16)) + strings.ToUpper(strconv.FormatUint(uint64(c)&15, 16)))
	}
	return b.String()
}
