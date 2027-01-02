// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package files

import (
	"strings"
	"testing"
)

func TestTheGuideSaysHowToGetTheAppAndHowToStopGashoWeb(t *testing.T) {
	page := GuidePage("http://gasho.example:7742")
	for _, want := range []string{
		"Gasho Canary", `href="https://gasho.app/download/"`, "SmartScreen", "Gasho サーバーを構築済み？", "gasho-hub pair --kind browser", "<code>http://gasho.example:7742</code>",
		"systemctl --user disable --now gasho-web", "launchctl bootout gui/$(id -u)/local.gasho.web", "launchctl disable gui/$(id -u)/local.gasho.web", "GASHO_HUB_URL",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("no %s", want)
		}
	}
}

// Gasho.Installer is given up (4rtofl/Gasho.Epic#2170).
func TestTheGuideDoesNotNameGashoInstaller(t *testing.T) {
	page := GuidePage("http://gasho.example:7742")
	for _, gone := range []string{"Gasho Installer", "Gasho.Installer"} {
		if strings.Contains(page, gone) {
			t.Errorf("%s is there", gone)
		}
	}
}

func TestTheGuideEscapesTheURL(t *testing.T) {
	page := GuidePage(`http://x"><script>:7742`)
	if strings.Contains(page, "<script>") || !strings.Contains(page, `http://x&#34;&gt;&lt;script&gt;:7742`) {
		t.Fatal(page)
	}
}
