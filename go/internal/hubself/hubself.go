// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package hubself is how a Gasho server tells itself from another through the URL it is reached at (Gasho.Hub#36): a
// relay (Tailscale Serve and the like) between gasho-web's GASHO_HUB_URL and this Gasho server's port gives no port to
// compare. Each start has a random mark, kept in memory only; a request to /api/health carrying it in Header is
// answered "self": true by the Gasho server that has it. The mark itself is never answered: one who does not have it
// learns, from an answer, only that a guess of it was wrong.
package hubself

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
)

// Header carries the mark of this start in a request to /api/health.
const Header = "X-Gasho-Hub-Self"

// HealthPath is where a Gasho server is asked whether it is the one with the mark.
const HealthPath = "/api/health"

var mark = func() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand.Read does not fail (it ends the program when it cannot).
	return hex.EncodeToString(b)
}()

// Mark is this start's mark, for a request of this Gasho server to the URL it is reached at.
func Mark() string { return mark }

// Asks says whether r asks this Gasho server, with its mark, whether it is itself: GET HealthPath with Header equal to
// the mark (compared in constant time).
func Asks(r *http.Request) bool {
	if r.Method != http.MethodGet || r.URL.Path != HealthPath {
		return false
	}
	got := r.Header.Get(Header)
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(mark)) == 1
}
