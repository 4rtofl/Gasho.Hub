package relay_test

import (
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/beta"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// startBeta starts the relay with the list of Beta features of the tests.
func startBeta(t *testing.T) *hubT {
	t.Helper()
	l, err := beta.Parse([]byte(testList))
	if err != nil {
		t.Fatal(err)
	}
	return startWith(t, relay.Sources{Beta: &l})
}

const testList = `{
  "features": [
    {"id": "web-only", "name": "画面だけ", "description": "d", "epic": "4rtofl/Gasho.Epic#262", "status": "trial", "default": true,
     "requires": {"web": "1.43.0"}},
    {"id": "both", "name": "両方", "description": "d", "epic": "4rtofl/Gasho.Epic#262", "judge": "4rtofl/Gasho.Epic#300",
     "status": "iterate", "default": false, "requires": {"web": "1.43.0", "daemon": "1.30.0"}}
  ],
  "concluded": [
    {"id": "done", "name": "済み", "description": "d", "epic": "4rtofl/Gasho.Epic#200", "judge": "4rtofl/Gasho.Epic#201",
     "result": "plugin", "reason": "使う人が限られるため", "plugin": "done-plugin"}
  ]
}`

// featureIn is the state of the Beta feature id in what a browser was told (beta of a snapshot or of a beta message).
func featureIn(t *testing.T, m map[string]any, id string) map[string]any {
	t.Helper()
	for _, f := range m["beta"].(map[string]any)["features"].([]any) {
		if f.(map[string]any)["id"] == id {
			return f.(map[string]any)
		}
	}
	t.Fatalf("no %s: %v", id, m["beta"])
	return nil
}

// enabledOf is enabled of what a gasho-daemon was told.
func enabledOf(m map[string]any) []any { return m["enabled"].([]any) }

func reasonsOf(f map[string]any) []any {
	var out []any
	for _, m := range f["missing"].([]any) {
		out = append(out, m.(map[string]any)["part"].(string)+":"+m.(map[string]any)["reason"].(string))
	}
	return out
}

func (h *hubT) page(cookie, web string) (*peer, map[string]any) {
	h.t.Helper()
	p, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		h.t.Fatal(err)
	}
	snapshot := p.next("snapshot")
	p.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}, "web": web, "beta": []any{"web-only", "both"}})
	return p, snapshot
}

// The On/Off of a Beta feature is kept in hub.db and told to every page and gasho-daemon; one not chosen follows the
// list; on Stable none is enabled, and back on Beta each follows its choice again (4rtofl/Gasho.Hub#118).
func TestTheBetaFeaturesAreChosenKeptAndToldToEveryPartThatSaysWhatItIs(t *testing.T) {
	h := startBeta(t)
	machine, daemon, pc, cookie := h.registered("1.30.0")

	// A page that says what it is is told the Beta features; one not chosen follows its default.
	pc.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}, "web": "1.43.0", "beta": []any{"web-only", "both"}})
	told := pc.next("beta")
	if f := featureIn(t, told, "web-only"); f["enabled"] != true || f["on"] != true || f["chosen"] != false {
		t.Fatalf("web-only: %v", f)
	}
	both := featureIn(t, told, "both")
	if both["enabled"] != false || both["on"] != false || both["judge"] != "4rtofl/Gasho.Epic#300" || both["status"] != "iterate" {
		t.Fatalf("both: %v", both)
	}
	// The gasho-daemon has not said it knows it.
	want := []any{map[string]any{"part": "daemon", "need": "1.30.0", "have": "1.30.0", "reason": "undeclared", "machine": machine, "name": "ubuntu"}}
	if !reflect.DeepEqual(both["missing"], want) {
		t.Fatalf("missing: %v", both["missing"])
	}
	if told["beta"].(map[string]any)["channel"] != "beta" {
		t.Fatalf("channel: %v", told["beta"])
	}

	// Once it says it does, the page is told again, and the gasho-daemon is told what is enabled (the screen left out).
	daemon.send(map[string]any{"type": "capabilities", "betaFeatures": []any{"both", "Not an id"}})
	if got := enabledOf(daemon.next("beta")); !reflect.DeepEqual(got, []any{"web-only"}) {
		t.Fatalf("daemon: %v", got)
	}
	if f := featureIn(t, pc.next("beta"), "both"); len(f["missing"].([]any)) != 0 || f["enabled"] != false {
		t.Fatalf("both, said: %v", f)
	}

	// Turned On from one page, every page and the gasho-daemon are told, then the page is answered.
	phone, _ := h.page(cookie, "1.43.0")
	phone.next("beta")
	pc.send(map[string]any{"type": "beta.set", "requestId": "a", "id": "both", "on": true})
	for _, p := range []*peer{pc, phone} {
		if f := featureIn(t, p.next("beta"), "both"); f["enabled"] != true || f["on"] != true || f["chosen"] != true {
			t.Fatalf("on: %v", f)
		}
	}
	if got := enabledOf(daemon.next("beta")); !reflect.DeepEqual(got, []any{"web-only", "both"}) {
		t.Fatalf("daemon, on: %v", got)
	}
	if r := resultOf(t, pc, "a"); r["ok"] != true {
		t.Fatalf("set: %v", r)
	}
	pc.send(map[string]any{"type": "beta.set", "requestId": "b", "id": "web-only", "on": false})
	if f := featureIn(t, phone.next("beta"), "web-only"); f["enabled"] != false || f["on"] != false {
		t.Fatalf("off: %v", f)
	}
	daemon.next("beta")
	resultOf(t, pc, "b")

	// On Stable, no Beta feature is enabled, and each keeps its choice; back on Beta, each follows it again.
	pc.send(map[string]any{"type": "server.channel.set", "requestId": "s", "channel": "stable"})
	stable := phone.next("beta")
	if stable["beta"].(map[string]any)["channel"] != "stable" {
		t.Fatalf("stable: %v", stable)
	}
	if f := featureIn(t, stable, "both"); f["enabled"] != false || f["on"] != true {
		t.Fatalf("both, stable: %v", f)
	}
	if got := enabledOf(daemon.next("beta")); len(got) != 0 {
		t.Fatalf("daemon, stable: %v", got)
	}
	if r := resultOf(t, pc, "s"); r["ok"] != true {
		t.Fatalf("stable: %v", r)
	}
	pc.send(map[string]any{"type": "server.channel.set", "requestId": "t", "channel": "beta"})
	back := phone.next("beta")
	if featureIn(t, back, "both")["enabled"] != true || featureIn(t, back, "web-only")["enabled"] != false {
		t.Fatalf("back on beta: %v", back)
	}
	if got := enabledOf(daemon.next("beta")); !reflect.DeepEqual(got, []any{"both"}) {
		t.Fatalf("daemon, back on beta: %v", got)
	}
	if r := resultOf(t, pc, "t"); r["ok"] != true {
		t.Fatalf("beta: %v", r)
	}

	// What cannot be chosen is refused, and changes nothing.
	for rid, msg := range map[string]map[string]any{
		"c": {"type": "beta.set", "id": "gone", "on": true},
		"d": {"type": "beta.set", "id": "both", "on": "yes"},
		"e": {"type": "beta.set", "id": "both"},
	} {
		msg["requestId"] = rid
		pc.send(msg)
		if r := resultOf(t, pc, rid); r["ok"] != false || r["error"] == "" {
			t.Fatalf("%s: %v", rid, r)
		}
	}
	phone.notSent("beta")

	// A page too old for a feature, or that does not say it knows it, does not have it enabled; told why.
	old, _ := h.page(cookie, "1.42.0")
	if f := featureIn(t, old.next("beta"), "both"); f["enabled"] != false || !reflect.DeepEqual(reasonsOf(f), []any{"web:version"}) {
		t.Fatalf("old page: %v", f)
	}

	// The gasho-daemon gone, the feature that needs one is not enabled.
	daemon.c.CloseNow()
	if f := featureIn(t, phone.next("beta"), "both"); f["enabled"] != false || !reflect.DeepEqual(reasonsOf(f), []any{"daemon:offline"}) {
		t.Fatalf("offline: %v", f)
	}

	// Kept over a restart, the choices of ids the list does not have too.
	if err := beta.Choose(h.ctx, "gone", new(true)); err != nil {
		t.Fatal(err)
	}
	h.restart()
	_, snapshot := h.page(cookie, "1.43.0")
	if f := featureIn(t, snapshot, "both"); f["on"] != true || f["chosen"] != true {
		t.Fatalf("both, restarted: %v", f)
	}
	if f := featureIn(t, snapshot, "web-only"); f["on"] != false || f["chosen"] != true {
		t.Fatalf("web-only, restarted: %v", f)
	}
	choices, err := beta.Choices(h.ctx)
	if err != nil || !reflect.DeepEqual(choices, map[string]bool{"both": true, "web-only": false, "gone": true}) {
		t.Fatalf("choices: %v %v", choices, err)
	}
}

// Going back to the default forgets the choice; another page is told, and the list's default stands.
func TestABetaFeatureGoesBackToItsDefault(t *testing.T) {
	h := startBeta(t)
	_, _, pc, cookie := h.registered("1.30.0")
	phone, _ := h.page(cookie, "1.43.0")
	phone.next("beta")
	pc.send(map[string]any{"type": "beta.set", "requestId": "a", "id": "web-only", "on": false})
	if f := featureIn(t, phone.next("beta"), "web-only"); f["on"] != false || f["chosen"] != true {
		t.Fatalf("off: %v", f)
	}
	pc.send(map[string]any{"type": "beta.set", "requestId": "b", "id": "web-only", "on": nil})
	if f := featureIn(t, phone.next("beta"), "web-only"); f["on"] != true || f["chosen"] != false || f["enabled"] != true {
		t.Fatalf("default: %v", f)
	}
	if choices, err := beta.Choices(h.ctx); err != nil || len(choices) != 0 {
		t.Fatalf("choices: %v %v", choices, err)
	}
}

// The features whose trial is over are told with what became of them, and why.
func TestTheConcludedBetaFeaturesAreToldWithTheirResultAndReason(t *testing.T) {
	h := startBeta(t)
	_, _, _, cookie := h.registered("1.30.0")
	_, snapshot := h.page(cookie, "1.43.0")
	want := []any{map[string]any{
		"id": "done", "name": "済み", "description": "d", "epic": "4rtofl/Gasho.Epic#200", "judge": "4rtofl/Gasho.Epic#201",
		"result": "plugin", "reason": "使う人が限られるため", "plugin": "done-plugin",
	}}
	if got := snapshot["beta"].(map[string]any)["concluded"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("concluded: %v", got)
	}
}

// A page or a gasho-daemon that does not say what it is is sent no beta message (an older one may not know it); the
// snapshot has it all the same.
func TestPartsThatDoNotSayWhatTheyAreAreSentNoBeta(t *testing.T) {
	h := startBeta(t)
	_, daemon, pc, _ := h.registered("1.30.0")
	pc.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}})
	daemon.send(map[string]any{"type": "capabilities"})
	pc.next("machine")
	pc.send(map[string]any{"type": "beta.set", "requestId": "a", "id": "both", "on": true})
	resultOf(t, pc, "a")
	pc.notSent("beta")
	// What the gasho-daemon was sent before the answer to a message of its own holds no beta.
	daemon.send(map[string]any{"type": "worktree.name", "requestId": "z", "path": "/w/a", "name": "a"})
	for m := daemon.next(""); m["type"] != "worktree.name.result"; m = daemon.next("") {
		if m["type"] == "beta" {
			t.Fatalf("sent: %v", m)
		}
	}
}

// With the list this Gasho server is built with, which does not have hello, and the On/Off of hello (taken out of the
// list) left in hub.db, gasho-hub starts, tells the screens and the gasho-daemons the list without it, and refuses to
// choose it; the row is left as it is (4rtofl/Gasho.Hub#126).
func TestAChoiceOfAFeatureTakenOutOfTheListIsIgnored(t *testing.T) {
	h := start(t)
	if err := beta.Choose(h.ctx, "hello", new(true)); err != nil {
		t.Fatal(err)
	}
	h.restart()
	_, daemon, pc, cookie := h.registered("1.30.0")
	ids := make([]any, 0, len(beta.Defined.Features))
	for _, f := range beta.Defined.Features {
		ids = append(ids, f.ID)
	}
	idsOf := func(b any) []any {
		t.Helper()
		m := b.(map[string]any)
		got := []any{}
		for _, f := range m["features"].([]any) {
			got = append(got, f.(map[string]any)["id"])
		}
		if m["channel"] != "beta" || len(m["concluded"].([]any)) != len(beta.Defined.Concluded) {
			t.Fatalf("beta: %v", b)
		}
		return got
	}

	p, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	if got := idsOf(p.next("snapshot")["beta"]); !reflect.DeepEqual(got, ids) {
		t.Fatalf("snapshot: %v", got)
	}
	pc.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}, "web": "1.43.0", "beta": []any{"hello"}})
	if got := idsOf(pc.next("beta")["beta"]); !reflect.DeepEqual(got, ids) {
		t.Fatalf("beta: %v", got)
	}
	daemon.send(map[string]any{"type": "capabilities", "betaFeatures": []any{"hello"}})
	// A feature of the screen alone (no requires.daemon) is told to gasho-daemon as enabled: only hello must not be.
	if got := enabledOf(daemon.next("beta")); slices.Contains(got, any("hello")) {
		t.Fatalf("daemon: %v", got)
	}

	for rid, on := range map[string]any{"a": false, "b": nil} {
		pc.send(map[string]any{"type": "beta.set", "requestId": rid, "id": "hello", "on": on})
		if r := resultOf(t, pc, rid); r["ok"] != false || r["error"] == "" {
			t.Fatalf("%s: %v", rid, r)
		}
	}
	pc.notSent("beta")
	if choices, err := beta.Choices(h.ctx); err != nil || !reflect.DeepEqual(choices, map[string]bool{"hello": true}) {
		t.Fatalf("choices: %v %v", choices, err)
	}
}
