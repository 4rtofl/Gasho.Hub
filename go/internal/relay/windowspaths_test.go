// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// Gasho.Epic#1565: a folder of a working server on Windows (C:\…, with a space and Japanese in its name) is taken as one
// of macOS and Linux is: a session starts in it, its files are read, its worktrees are named and put under a heading, and
// its name is the folder's in a notification.
func TestTheFoldersOfAWorkingServerOnWindowsAreTaken(t *testing.T) {
	h := start(t)
	machine, daemon, app, _ := h.registered(wasmVersion)
	const folder = `C:\Users\rg\作業 フォルダー`
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canRemoveWorktree": true})
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{map[string]any{"sessionId": "s1", "cwd": folder + `\src`, "status": "idle", "managed": true}}})

	for _, dir := range []string{folder, "C:/repos/a", `\\server\share\a`} {
		app.send(map[string]any{"type": "session.launch", "requestId": "l", "machine": machine, "cwd": dir})
		if got := daemon.next("session.launch"); got["cwd"] != dir {
			t.Fatalf("launch in %s: %v", dir, got)
		}
	}
	for _, dir := range []string{"C:repos", `repos\a`, `\repos\a`} {
		app.send(map[string]any{"type": "session.launch", "requestId": "wrong", "machine": machine, "cwd": dir})
		for {
			r := app.next("command.result")
			if r["requestId"] != "wrong" {
				continue
			}
			if e, _ := r["result"].(map[string]any)["error"].(string); e != "フォルダーを絶対パスで指定してください。" {
				t.Errorf("launch in %q: %v", dir, r)
			}
			break
		}
	}

	app.send(map[string]any{"type": "folder.create", "requestId": "f", "machine": machine, "parent": folder, "name": "新しい"})
	if s := event(t, app, "Gasho:folder.create")["summary"].(string); !strings.HasPrefix(s, folder+`\新しい`) {
		t.Errorf("folder.create is recorded as %s", s)
	}
	app.send(map[string]any{"type": "worktree.remove", "requestId": "w", "machine": machine, "path": folder})
	if s := event(t, app, "Gasho:worktree.remove")["summary"].(string); !strings.Contains(s, "[sessions: s1]") {
		t.Errorf("worktree.remove does not say the session inside: %s", s)
	}

	got := make(chan relay.MediaAnswer, 1)
	go func() { got <- h.hub.Media(machine, "s1", folder+`\a.png`, 0, 3) }()
	ask := daemon.next("media.get")
	if ask["path"] != folder+`\a.png` {
		t.Fatalf("asked: %v", ask)
	}
	daemon.send(map[string]any{"type": "media", "requestId": ask["requestId"], "media": map[string]any{"mime": "image/png", "size": 3, "mtime": 7, "offset": 0, "data": "AQID"}})
	if part := <-got; part.Failed() {
		t.Errorf("media: %+v", part)
	}
}
