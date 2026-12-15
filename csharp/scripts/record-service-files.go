// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the Go gasho-hub writes as the service's files (go/internal/service), recorded for the C# one's tests
// (csharp/tests/GashoHub.Tests/Service/testdata): record-service-files.sh puts this beside service.go with go test's
// -overlay, so that go/ itself is left as it is. For each case, <name>.service is SystemdUnitText's, <name>.plist
// LaunchdPlist's, and cases.json the inputs and what Argv reads back of each.
package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
)

func TestRecordServiceFiles(t *testing.T) {
	out := os.Getenv("GASHO_SERVICE_FILES_OUT")
	if out == "" {
		t.Skip("GASHO_SERVICE_FILES_OUT is not set")
	}
	mac := `/Users/u/Gasho & <co>'s "hub"`
	cases := []struct {
		Name  string   `json:"name"`
		Input Input    `json:"input"`
		Unit  []string `json:"unit"`
		Plist []string `json:"plist"`
	}{
		{Name: "managed", Input: Input{Argv: install.ManagedArgv("/usr/bin/node", install.LayoutIn("/home/u/.local/share/gasho/hub")), Cwd: "/home/u", Path: "/usr/bin:/bin", Home: "/home/u"}},
		{Name: "managed-macos", Input: Input{Argv: install.ManagedArgv("/opt/homebrew/opt/node/bin/node", install.LayoutIn("/Users/u/.local/share/gasho/hub")), Cwd: "/Users/u", Path: "/opt/homebrew/opt/node/bin:/usr/bin:/bin", Home: "/Users/u"}},
		{Name: "repo", Input: Input{Argv: []string{"/src/Gasho.Hub/go/bin/gasho-hub"}, Cwd: "/home/u", Path: "/usr/bin", Home: "/home/u"}},
		{Name: "escapes", Input: Input{Argv: []string{"/opt/node 24/bin/node", `say "hi" \ back 100% $1`}, Cwd: "/home/u/Gasho 100%", Path: "/opt/node 24/bin:/usr/bin", Home: "/home/u"}},
		{Name: "xml", Input: Input{Argv: []string{"/bin/sh", mac + "/x"}, Cwd: mac, Path: "/opt/node 24/bin:/usr/bin", Home: "/Users/u"}},
		{Name: "unicode", Input: Input{Argv: []string{"/home/ユーザー/作業/gasho-hub"}, Cwd: "/home/ユーザー", Path: "/home/ユーザー/bin:/usr/bin", Home: "/home/ユーザー"}},
		{Name: "empty", Input: Input{Argv: []string{}}},
	}
	for i, c := range cases {
		unit, plist := SystemdUnitText(c.Input), LaunchdPlist(c.Input)
		cases[i].Unit, _ = Argv(unit)
		cases[i].Plist, _ = Argv(plist)
		for name, text := range map[string]string{c.Name + ".service": unit, c.Name + ".plist": plist} {
			if err := os.WriteFile(filepath.Join(out, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	data, err := json.MarshalIndent(cases, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "cases.json"), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
