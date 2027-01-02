// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

// The gassho mode: the only emoji that decorates a reply is 🙏, when it asks something of the user
// (4rtofl/Gasho.Epic#2263, 4rtofl/Gasho.Hub#476, docs/gassho-mode.md).

import (
	"strings"
	"testing"
)

const gasshoTooOld = "この working server の gasho-daemon は古いため、"

// gasshoAgents are agents of a working server of which Claude Code takes the gassho mode and Codex does not.
func gasshoAgents() map[string]any {
	return map[string]any{
		"claude": map[string]any{"status": "available", "canLaunch": true, "operations": []any{"model", "gasshoMode"}},
		"codex":  map[string]any{"status": "available", "canLaunch": true, "operations": []any{"model"}},
	}
}

// gasshoHub is a hub with a working server whose Claude Code (session c1) takes the gassho mode, and whose Codex (x1)
// does not; machine is what the screens were told of it.
func gasshoHub(t *testing.T) (id string, daemon, browser *peer, machine map[string]any) {
	t.Helper()
	h := start(t)
	id, daemon, browser, _ = h.registered("1.150.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "features": []any{"model", "gasshoMode"}, "agents": gasshoAgents()})
	browser.next("machine")
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		map[string]any{"sessionId": "c1", "cwd": "/home/rg", "status": "idle", "managed": true},
		map[string]any{"sessionId": "x1", "cwd": "/home/rg", "status": "idle", "managed": true, "agent": "codex"},
	}})
	return id, daemon, browser, browser.next("machine")["machine"].(map[string]any)
}

// gasshoLaunch is a launch of an agent ("" for none named) with the gassho mode as given.
func gasshoLaunch(requestID, machine, agent string, mode any) map[string]any {
	cmd := map[string]any{"type": "session.launch", "requestId": requestID, "machine": machine, "cwd": "/home/rg", "gasshoMode": mode}
	if agent != "" {
		cmd["agent"] = agent
	}
	return cmd
}

// noLaunchRelayed checks that gasho-daemon heard of none of the launches refused before it.
func noLaunchRelayed(t *testing.T, machine string, daemon, browser *peer) {
	t.Helper()
	browser.send(map[string]any{"type": "session.launch", "requestId": "next", "machine": machine, "cwd": "/home/next"})
	if got := daemon.next("session.launch"); got["cwd"] != "/home/next" {
		t.Errorf("relayed though refused: %v", got)
	}
}

// That a gasho-daemon and its agents take the gassho mode is told to the screens, of those that say it only.
func TestTheGasshoModeOfAGashoDaemonAndItsAgentsIsTold(t *testing.T) {
	_, _, _, m := gasshoHub(t)
	if got := asJSON(m["features"]); got != `["model","gasshoMode"]` {
		t.Errorf("features: %s", got)
	}
	for agent, want := range map[string]string{"claude": `["model","gasshoMode"]`, "codex": `["model"]`} {
		if got := asJSON(m["agents"].(map[string]any)[agent].(map[string]any)["operations"]); got != want {
			t.Errorf("operations of %s: %s", agent, got)
		}
	}
}

// The gassho mode of an input, on or off, reaches gasho-daemon as it is. The app sends it with every message, so the
// record's summary says nothing of it.
func TestTheGasshoModeOfAnInputIsRelayedAndNotRecorded(t *testing.T) {
	machine, daemon, browser, _ := gasshoHub(t)
	for _, on := range []bool{true, false} {
		browser.send(toolInput("a", machine, "c1", map[string]any{"gasshoMode": on}))
		if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "直して (by ") {
			t.Errorf("audit of %v: %v", on, e["summary"])
		}
		if got := daemon.next("session.input"); got["gasshoMode"] != on || got["text"] != "直して" || got["sessionId"] != "c1" {
			t.Errorf("%v: %v", on, got)
		}
	}
}

// The gassho mode of a launch, on or off, reaches gasho-daemon as it is, whether Claude Code is named or not.
func TestTheGasshoModeOfALaunchIsRelayed(t *testing.T) {
	machine, daemon, browser, _ := gasshoHub(t)
	for _, agent := range []string{"", "claude"} {
		for _, on := range []bool{true, false} {
			browser.send(gasshoLaunch("a", machine, agent, on))
			if got := daemon.next("session.launch"); got["gasshoMode"] != on || got["cwd"] != "/home/rg" {
				t.Errorf("%q with %v: %v", agent, on, got)
			}
		}
	}
}

// One that is not a boolean is refused, and does not reach gasho-daemon.
func TestAGasshoModeThatIsNotABooleanIsRefused(t *testing.T) {
	machine, daemon, browser, _ := gasshoHub(t)
	const want = "合掌モードの指定が正しくありません。"
	for _, wrong := range []any{"on", 1, nil, []any{true}} {
		browser.send(toolInput("a", machine, "c1", map[string]any{"gasshoMode": wrong}))
		if e := refusal(t, browser, "a"); e != want {
			t.Errorf("an input with %#v: %v", wrong, e)
		}
		browser.send(gasshoLaunch("b", machine, "claude", wrong))
		if e := refusal(t, browser, "b"); e != want {
			t.Errorf("a launch with %#v: %v", wrong, e)
		}
	}
	nothingRelayed(t, machine, daemon, browser)
	noLaunchRelayed(t, machine, daemon, browser)
}

// One for an agent that does not take it is refused, on or off, with why.
func TestAGasshoModeTheAgentCannotTakeIsRefused(t *testing.T) {
	machine, daemon, browser, _ := gasshoHub(t)
	for _, on := range []bool{true, false} {
		browser.send(toolInput("a", machine, "x1", map[string]any{"gasshoMode": on}))
		if e := refusal(t, browser, "a"); e != "このセッションのエージェントでは、合掌モードを使えません。" {
			t.Errorf("an input with %v: %v", on, e)
		}
		browser.send(gasshoLaunch("b", machine, "codex", on))
		if e := refusal(t, browser, "b"); e != "このエージェントでは、合掌モードを使えません。" {
			t.Errorf("a launch with %v: %v", on, e)
		}
	}
	nothingRelayed(t, machine, daemon, browser)
	noLaunchRelayed(t, machine, daemon, browser)
}

// One for a gasho-daemon that does not say it takes it, which could drop the whole command without an answer, is
// refused, whatever its agents are.
func TestAGasshoModeAnOlderGashoDaemonCannotTakeIsRefused(t *testing.T) {
	machine, daemon, browser, _ := gasshoHub(t)
	for _, older := range []map[string]any{
		{"type": "capabilities", "canLaunch": true, "features": []any{"model", "simplify"}, "agents": gasshoAgents()},
		{"type": "capabilities", "canLaunch": true},
	} {
		daemon.send(older)
		browser.next("machine")
		for _, on := range []bool{true, false} {
			browser.send(toolInput("a", machine, "c1", map[string]any{"gasshoMode": on}))
			if e := refusal(t, browser, "a"); e != gasshoTooOld+"次のものを扱えません：合掌モード。gasho-daemon を更新してください。" {
				t.Errorf("an input with %v: %v", on, e)
			}
			browser.send(gasshoLaunch("b", machine, "claude", on))
			if e := refusal(t, browser, "b"); e != gasshoTooOld+"合掌モードを指定してセッションを起動できません。gasho-daemon を更新してください。" {
				t.Errorf("a launch with %v: %v", on, e)
			}
		}
	}
	nothingRelayed(t, machine, daemon, browser)
	noLaunchRelayed(t, machine, daemon, browser)
}

// An input and a launch without it are relayed as before, with no gassho mode added, by a gasho-daemon that takes it
// and by an older one.
func TestWithoutTheGasshoModeNothingIsAdded(t *testing.T) {
	machine, daemon, browser, _ := gasshoHub(t)
	relayed := func() {
		t.Helper()
		for _, session := range []string{"c1", "x1"} {
			browser.send(toolInput("a", machine, session, nil))
			got := daemon.next("session.input")
			if _, has := got["gasshoMode"]; has || got["sessionId"] != session {
				t.Errorf("an input to %s: %v", session, got)
			}
		}
		for _, agent := range []string{"claude", "codex"} {
			browser.send(map[string]any{"type": "session.launch", "requestId": "b", "machine": machine, "cwd": "/home/rg", "agent": agent})
			got := daemon.next("session.launch")
			if _, has := got["gasshoMode"]; has || got["agent"] != agent {
				t.Errorf("a launch of %s: %v", agent, got)
			}
		}
	}
	relayed()
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "features": []any{"model"}, "agents": allAgents()})
	browser.next("machine")
	relayed()
}
