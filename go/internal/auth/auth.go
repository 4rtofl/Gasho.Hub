// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package auth is the secrets for registering devices: pairing codes, device tokens and the browser's cookie (auth.ts
// of the TypeScript gasho-hub, 4rtofl/Gasho.Legacy 3cbef57; src/auth.rs of the Rust one). It does not depend
// on Laravel Go.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// codeAlphabet has no I, L, O, 0 or 1, which are easy to misread.
const codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// PairingCodeTTL is how long a pairing code may be used: 10 minutes.
const PairingCodeTTL = 10 * time.Minute

// DeviceCookie is the browser's cookie: "<device id>.<token>".
const DeviceCookie = "gasho_device"

// cookieMaxAge is the longest lifetime browsers keep, in seconds.
const cookieMaxAge = 400 * 24 * 3600

// NewToken is 32 random bytes, base64url without padding.
func NewToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashSecret is the SHA-256 of a secret, in hex: what hub.db keeps of tokens and codes.
func HashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// SameHash compares two hashes in hex in constant time; empty or malformed ones never match.
func SameHash(a, b string) bool {
	x, err1 := hex.DecodeString(a)
	y, err2 := hex.DecodeString(b)
	return err1 == nil && err2 == nil && len(x) > 0 && len(x) == len(y) && subtle.ConstantTimeCompare(x, y) == 1
}

// NewPairingCode is "ABCD-EF23": 8 characters from a 31-letter alphabet.
func NewPairingCode() string {
	var s strings.Builder
	for range 8 {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(codeAlphabet))))
		s.WriteByte(codeAlphabet[n.Int64()])
	}
	c := s.String()
	return c[:4] + "-" + c[4:]
}

// NormalizeCode takes lower case, spaces and missing hyphens.
func NormalizeCode(input string) string {
	var s strings.Builder
	for _, c := range strings.ToUpper(input) {
		if c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			s.WriteRune(c)
		}
	}
	out := s.String()
	if len(out) == 8 {
		return out[:4] + "-" + out[4:]
	}
	return out
}

// Cookie is the Set-Cookie of a registered browser.
func Cookie(deviceID, token string, secure bool) string {
	c := fmt.Sprintf("%s=%s.%s; Path=/; HttpOnly; SameSite=Strict; Max-Age=%d", DeviceCookie, deviceID, token, cookieMaxAge)
	if secure {
		c += "; Secure"
	}
	return c
}

// ParseCookies reads a Cookie header. A value that is not URI-encoded (set by another app on the same host name) is kept
// as it is.
func ParseCookies(header string) map[string]string {
	out := map[string]string{}
	for part := range strings.SplitSeq(header, ";") {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		key = strings.TrimFunc(key, unicode.IsSpace)
		if key == "" {
			continue
		}
		value = strings.TrimFunc(value, unicode.IsSpace)
		if decoded, ok := DecodeURIComponent(value); ok {
			value = decoded
		}
		out[key] = value
	}
	return out
}

// ParseDeviceCookie is the device id and token of the browser's cookie.
func ParseDeviceCookie(header string) (id, token string, ok bool) {
	value, found := ParseCookies(header)[DeviceCookie]
	if !found {
		return "", "", false
	}
	i := strings.IndexByte(value, '.')
	if i <= 0 || i == len(value)-1 {
		return "", "", false
	}
	return value[:i], value[i+1:], true
}

// RateLimiter counts failures per key in a fixed window; it slows down guessing pairing codes.
type RateLimiter struct {
	limit  int
	window int64
	mu     sync.Mutex
	hits   map[string][2]int64 // count, reset at
}

// NewRateLimiter blocks a key after limit failures within windowMs.
func NewRateLimiter(limit int, windowMs int64) *RateLimiter {
	return &RateLimiter{limit: limit, window: windowMs, hits: map[string][2]int64{}}
}

// Blocked says whether key has failed too often.
func (r *RateLimiter) Blocked(key string, now int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.hits[key]
	return ok && h[1] > now && h[0] >= int64(r.limit)
}

// Fail counts a failure of key.
func (r *RateLimiter) Fail(key string, now int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if h, ok := r.hits[key]; ok && h[1] > now {
		r.hits[key] = [2]int64{h[0] + 1, h[1]}
		return
	}
	r.hits[key] = [2]int64{1, now + r.window}
}

// NowMs is milliseconds since 1970, as Date.now().
func NowMs() int64 { return time.Now().UnixMilli() }

// DecodeURIComponent decodes %XX as JavaScript's decodeURIComponent does; false where it would throw.
func DecodeURIComponent(s string) (string, bool) {
	if !strings.Contains(s, "%") {
		return s, true
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			out = append(out, s[i])
			continue
		}
		if i+2 >= len(s) {
			return "", false
		}
		b, err := hex.DecodeString(s[i+1 : i+3])
		if err != nil {
			return "", false
		}
		out = append(out, b[0])
		i += 2
	}
	if !utf8.Valid(out) {
		return "", false
	}
	return string(out), true
}

// ClearCookie is the Set-Cookie that takes the browser's cookie away.
func ClearCookie() string {
	return DeviceCookie + "=; Path=/; HttpOnly; SameSite=Strict; Max-Age=0"
}
