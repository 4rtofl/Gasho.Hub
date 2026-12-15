// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package files

import (
	"strings"
	"testing"
)

func TestThePageThatShowsTheWayToGashoWebEscapesItsLink(t *testing.T) {
	page := MovedPage(`http://x"><script>:7740/`)
	if strings.Contains(page, "<script>") || !strings.Contains(page, `href="http://x&#34;&gt;&lt;script&gt;:7740/"`) {
		t.Fatal(page)
	}
}
