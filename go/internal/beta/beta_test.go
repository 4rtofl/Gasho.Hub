// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package beta_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/beta"
)

// The list this Gasho server is built with is right (Defined would not be read otherwise), and an empty list is told
// as empty lists, not as null (4rtofl/Gasho.Hub#126).
func TestTheListIsRightAndAnEmptyOneIsToldAsEmptyLists(t *testing.T) {
	if beta.Defined.Features == nil || beta.Defined.Concluded == nil {
		t.Fatalf("defined: %+v", beta.Defined)
	}
	empty, err := beta.Parse([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	s := beta.Situation{Channel: beta.ChannelBeta, Choices: map[string]bool{"gone": true}, Web: &beta.Part{Version: "1.43.0", Features: []string{"gone"}}}
	text, err := json.Marshal(empty.States(s))
	if err != nil || string(text) != `{"channel":"beta","features":[],"concluded":[]}` {
		t.Fatalf("%s %v", text, err)
	}
	if got := empty.Enabled(s); got == nil || len(got) != 0 {
		t.Fatalf("enabled: %#v", got)
	}
}

func TestAListThatIsNotRightIsRefused(t *testing.T) {
	feature := `{"id": "x", "name": "X", "description": "d", "epic": "4rtofl/Gasho.Epic#1", "status": "trial", "default": true`
	concluded := `{"id": "y", "name": "Y", "description": "d", "epic": "4rtofl/Gasho.Epic#1", "judge": "4rtofl/Gasho.Epic#2"`
	for name, c := range map[string]struct{ json, why string }{
		"an id twice":                  {`{"features": [` + feature + `}, ` + feature + `}]}`, "2 つ"},
		"an id on trial and concluded": {`{"features": [` + feature + `}], "concluded": [` + strings.Replace(concluded, `"y"`, `"x"`, 1) + `, "result": "drop", "reason": "r"}]}`, "2 つ"},
		"an id not a-z":                {`{"features": [` + strings.Replace(feature, `"x"`, `"X"`, 1) + `}]}`, "id"},
		"a status unknown":             {`{"features": [` + strings.Replace(feature, `"trial"`, `"testing"`, 1) + `}]}`, "status"},
		"a part unknown":               {`{"features": [` + feature + `, "requires": {"gpui": "1.0.0"}}]}`, "部品"},
		"a version not x.y.z":          {`{"features": [` + feature + `, "requires": {"web": "1.43"}}]}`, "版"},
		"an epic not an Issue":         {`{"features": [` + strings.Replace(feature, "#1", "", 1) + `}]}`, "epic"},
		"a field unknown":              {`{"features": [` + feature + `, "owner": "me"}]}`, "unknown field"},
		"a result unknown":             {`{"concluded": [` + concluded + `, "result": "adopted", "reason": "r"}]}`, "result"},
		"no reason":                    {`{"concluded": [` + concluded + `, "result": "ga", "reason": " "}]}`, "reason"},
		"a plugin without its id":      {`{"concluded": [` + concluded + `, "result": "plugin", "reason": "r"}]}`, "plugin"},
		"an id of a plugin not one":    {`{"concluded": [` + concluded + `, "result": "ga", "reason": "r", "plugin": "p"}]}`, "plugin"},
	} {
		if _, err := beta.Parse([]byte(c.json)); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %v", name, err)
		}
	}
	l, err := beta.Parse([]byte(`{"features": [` + feature + `}], "concluded": [` + concluded + `, "result": "plugin", "reason": "r", "plugin": "p"}]}`))
	if err != nil || l.Features[0].Requires == nil || l.Concluded[0].Plugin != "p" {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestVersionsAreComparedByTheirNumbers(t *testing.T) {
	for _, c := range []struct {
		have, want string
		ok         bool
	}{
		{"1.43.0", "1.43.0", true},
		{"1.43.1", "1.43.0", true},
		{"1.100.0", "1.43.0", true},
		{"2.0.0", "1.43.0", true},
		{"1.42.9", "1.43.0", false},
		{"1.43.0-dev", "1.43.0", true},
		{"", "1.43.0", false},
		{"1.43", "1.43.0", false},
	} {
		if got := beta.AtLeast(c.have, c.want); got != c.ok {
			t.Errorf("%s ≥ %s: %v", c.have, c.want, got)
		}
	}
}

func TestAFeatureIsEnabledOnBetaWhenOnAndEveryPartItRequiresIsThere(t *testing.T) {
	l, err := beta.Parse([]byte(`{"features": [
{"id": "both", "name": "B", "description": "d", "epic": "o/r#1", "status": "trial", "default": true, "requires": {"web": "1.43.0", "daemon": "1.30.0"}},
{"id": "off", "name": "O", "description": "d", "epic": "o/r#1", "status": "iterate", "default": false}]}`))
	if err != nil {
		t.Fatal(err)
	}
	web := &beta.Part{Version: "1.43.0", Features: []string{"both"}}
	daemon := func(machine, version string, ids ...string) beta.DaemonPart {
		return beta.DaemonPart{Part: beta.Part{Version: version, Features: ids}, Machine: machine, Name: "name-" + machine}
	}
	s := beta.Situation{Channel: beta.ChannelBeta, Web: web, Daemons: []beta.DaemonPart{daemon("a", "1.30.0", "both")}}
	if got := l.Enabled(s); !reflect.DeepEqual(got, []string{"both"}) {
		t.Fatalf("enabled: %v", got)
	}
	// Chosen, a feature follows the choice; on Stable, none is enabled, and each keeps its choice.
	s.Choices = map[string]bool{"both": false, "off": true, "gone": true}
	if got := l.Enabled(s); !reflect.DeepEqual(got, []string{"off"}) {
		t.Fatalf("chosen: %v", got)
	}
	s.Channel = beta.ChannelStable
	info := l.States(s)
	if got := l.Enabled(s); len(got) != 0 || !info.Features[1].On || !info.Features[1].Chosen || info.Channel != "stable" {
		t.Fatalf("stable: %v %+v", got, info)
	}

	// The parts missing, each with why: a page too old, a gasho-daemon that does not know it, one too old.
	s = beta.Situation{Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.42.0", Features: []string{"both"}},
		Daemons: []beta.DaemonPart{daemon("a", "1.30.0"), daemon("b", "1.29.9", "both"), daemon("c", "1.31.0", "both")}}
	want := []beta.Missing{
		{Part: "web", Need: "1.43.0", Have: "1.42.0", Reason: beta.TooOld},
		{Part: "daemon", Need: "1.30.0", Have: "1.30.0", Reason: beta.Undeclared, Machine: "a", Name: "name-a"},
		{Part: "daemon", Need: "1.30.0", Have: "1.29.9", Reason: beta.TooOld, Machine: "b", Name: "name-b"},
	}
	if got := l.States(s).Features[0]; got.Enabled || !reflect.DeepEqual(got.Missing, want) {
		t.Fatalf("missing: %+v", got)
	}
	// No gasho-daemon connected: it is missing. For the gasho-daemons (no page), the screen is not looked at.
	s = beta.Situation{Channel: beta.ChannelBeta}
	if got := l.States(s).Features[0].Missing; !reflect.DeepEqual(got, []beta.Missing{{Part: "daemon", Need: "1.30.0", Reason: beta.Offline}}) {
		t.Fatalf("offline: %+v", got)
	}
	s.Daemons = []beta.DaemonPart{daemon("a", "1.30.0", "both")}
	if got := l.Enabled(s); !reflect.DeepEqual(got, []string{"both"}) {
		t.Fatalf("for the gasho-daemons: %v", got)
	}
}

// The 23 features of the list became regular ones on 2026-12-14 (4rtofl/Gasho.Epic#750, 4rtofl/Gasho.Hub#194): the list
// this Gasho server is built with has each of them concluded as ga, so none is enabled or told as a feature, on any
// channel.
func TestTheFeaturesOfTheListAreConcludedAsGA(t *testing.T) {
	ga := []string{"session-paging", "plugin-page-popout", "skill-tags", "attachment-thumbnails", "settings-sidebar",
		"plugins-card-grid", "ai-response-cards", "github-automations", "kanban-plugin-chat", "notification-read-all",
		"clone-palette", "devices-cards", "session-accounts", "codex-account-servers", "account-usage",
		"activity-while-working", "reply-images", "reply-visuals", "just-chat-pickers", "beta-screen-columns",
		"work-steps", "api-accounts", "review-request-automations"}
	var concluded []string
	for _, c := range beta.Defined.Concluded {
		if c.Result == beta.GA && strings.Contains(c.Reason, "4rtofl/Gasho.Epic#750") {
			concluded = append(concluded, c.ID)
		}
	}
	if !reflect.DeepEqual(concluded, ga) {
		t.Fatalf("concluded as ga: %v", concluded)
	}
	web := &beta.Part{Version: "1.83.0", Features: ga}
	s := beta.Situation{Channel: beta.ChannelBeta, Web: web, Daemons: []beta.DaemonPart{{Part: beta.Part{Version: "1.83.0", Features: ga}, Machine: "a", Name: "name-a"}}}
	if got := beta.Defined.Enabled(s); slices.ContainsFunc(got, func(id string) bool { return slices.Contains(ga, id) }) {
		t.Fatalf("enabled: %v", got)
	}
	for _, id := range ga {
		if _, ok := beta.Defined.Find(id); ok {
			t.Errorf("%s: still a feature", id)
		}
	}
}

// The sidebar's items, put in order and hidden in 「その他のツール」 (4rtofl/Gasho.Epic#768, 4rtofl/Gasho.Hub#198), are
// a feature on trial of the screens only: told in the list, and enabled on the Beta channel for a page of gasho-web
// 1.89.0 or later that knows it, with no gasho-daemon needed; never on Stable.
func TestTheSidebarItemsAreAFeatureOfTheScreens(t *testing.T) {
	f, ok := beta.Defined.Find("sidebar-items")
	if !ok || f.Name != "サイドバーの項目の並べ替えとその他のツール" || f.Epic != "4rtofl/Gasho.Epic#768" || f.Status != beta.Trial ||
		!f.Default || !reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.89.0"}) {
		t.Fatalf("sidebar-items: %+v (%v)", f, ok)
	}
	web := &beta.Part{Version: "1.89.0", Features: []string{"sidebar-items"}}
	s := beta.Situation{Channel: beta.ChannelBeta, Web: web}
	if got := beta.Defined.Enabled(s); !slices.Contains(got, "sidebar-items") {
		t.Fatalf("on Beta: %v", got)
	}
	listed := false
	for _, st := range beta.Defined.States(s).Features {
		listed = listed || (st.ID == "sidebar-items" && st.Enabled)
	}
	if !listed {
		t.Fatalf("not told: %+v", beta.Defined.States(s))
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":            {Channel: beta.ChannelStable, Web: web},
		"for an older page":    {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.88.0", Features: []string{"sidebar-items"}}},
		"for a page unknowing": {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.89.0", Features: []string{}}},
		"when Off":             {Channel: beta.ChannelBeta, Web: web, Choices: map[string]bool{"sidebar-items": false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, "sidebar-items") {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// The accounts of a machine in one list, added from ＋ (4rtofl/Gasho.Epic#777, 4rtofl/Gasho.Hub#201), are a feature on
// trial of the screens and gasho-daemon: enabled on the Beta channel only for a page and every gasho-daemon of 1.89.0
// or later that know it; never on Stable.
func TestTheUnifiedAccountsAreAFeatureOfTheScreensAndGashoDaemon(t *testing.T) {
	f, ok := beta.Defined.Find("unified-accounts")
	if !ok || f.Epic != "4rtofl/Gasho.Epic#777" || f.Status != beta.Trial || !f.Default ||
		!strings.HasPrefix(f.Description, "アカウントを機械ごとの 1 つの一覧にし、＋からプロバイダを選んで登録します。") ||
		!reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.89.0", beta.Daemon: "1.89.0"}) {
		t.Fatalf("unified-accounts: %+v (%v)", f, ok)
	}
	web := &beta.Part{Version: "1.89.0", Features: []string{"unified-accounts"}}
	daemon := func(version string, ids ...string) []beta.DaemonPart {
		return []beta.DaemonPart{{Part: beta.Part{Version: version, Features: ids}, Machine: "m", Name: "m"}}
	}
	s := beta.Situation{Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.89.0", "unified-accounts")}
	if got := beta.Defined.Enabled(s); !slices.Contains(got, "unified-accounts") {
		t.Fatalf("on Beta: %v", got)
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":                {Channel: beta.ChannelStable, Web: web, Daemons: daemon("1.89.0", "unified-accounts")},
		"for an older page":        {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.88.0", Features: []string{"unified-accounts"}}, Daemons: daemon("1.89.0", "unified-accounts")},
		"with an older daemon":     {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.88.0", "unified-accounts")},
		"with a daemon unknowing":  {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.89.0")},
		"with no daemon connected": {Channel: beta.ChannelBeta, Web: web},
		"when Off":                 {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.89.0", "unified-accounts"), Choices: map[string]bool{"unified-accounts": false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, "unified-accounts") {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// The tools button of the prompt input, with Ultracode and Fast (4rtofl/Gasho.Epic#780, 4rtofl/Gasho.Hub#202), is a
// feature on trial of the screens only: told in the list, and enabled on the Beta channel for a page of gasho-web
// 1.89.0 or later that knows it, with no gasho-daemon needed (whether a working server can is told by its features and
// operations); never on Stable.
func TestThePromptToolsAreAFeatureOfTheScreens(t *testing.T) {
	f, ok := beta.Defined.Find("prompt-tools")
	if !ok || f.Name != "入力欄のツールのボタン（Ultracode と Fast）" || f.Epic != "4rtofl/Gasho.Epic#780" || f.Status != beta.Trial ||
		!f.Default || !reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.89.0"}) {
		t.Fatalf("prompt-tools: %+v (%v)", f, ok)
	}
	web := &beta.Part{Version: "1.89.0", Features: []string{"prompt-tools"}}
	s := beta.Situation{Channel: beta.ChannelBeta, Web: web}
	if got := beta.Defined.Enabled(s); !slices.Contains(got, "prompt-tools") {
		t.Fatalf("on Beta: %v", got)
	}
	listed := false
	for _, st := range beta.Defined.States(s).Features {
		listed = listed || (st.ID == "prompt-tools" && st.Enabled)
	}
	if !listed {
		t.Fatalf("not told: %+v", beta.Defined.States(s))
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":            {Channel: beta.ChannelStable, Web: web},
		"for an older page":    {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.88.0", Features: []string{"prompt-tools"}}},
		"for a page unknowing": {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.89.0", Features: []string{"sidebar-items"}}},
		"when Off":             {Channel: beta.ChannelBeta, Web: web, Choices: map[string]bool{"prompt-tools": false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, "prompt-tools") {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Removing a worktree in the background (4rtofl/Gasho.Epic#804, 4rtofl/Gasho.Hub#232) is a feature on trial of the
// screen only: gasho-daemon already removes it in the background, so it is enabled on the Beta channel for a page of
// gasho-web 1.90.0 or later that knows it; never on Stable.
func TestRemovingAWorktreeInTheBackgroundIsAFeatureOfTheScreen(t *testing.T) {
	f, ok := beta.Defined.Find("worktree-remove-background")
	if !ok || f.Name != "worktree の削除を裏で進める" || f.Epic != "4rtofl/Gasho.Epic#804" || f.Status != beta.Trial ||
		!f.Default || !reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.90.0"}) {
		t.Fatalf("worktree-remove-background: %+v (%v)", f, ok)
	}
	web := &beta.Part{Version: "1.90.0", Features: []string{"worktree-remove-background"}}
	if got := beta.Defined.Enabled(beta.Situation{Channel: beta.ChannelBeta, Web: web}); !slices.Contains(got, "worktree-remove-background") {
		t.Fatalf("on Beta: %v", got)
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":            {Channel: beta.ChannelStable, Web: web},
		"for an older page":    {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.89.0", Features: []string{"worktree-remove-background"}}},
		"for a page unknowing": {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.90.0", Features: []string{"prompt-tools"}}},
		"when Off":             {Channel: beta.ChannelBeta, Web: web, Choices: map[string]bool{"worktree-remove-background": false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, "worktree-remove-background") {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Pinning a session's tab (4rtofl/Gasho.Epic#800, 4rtofl/Gasho.Hub#318) is a feature on trial of the screens and
// gasho-daemon, enabled on the Beta channel only for a page and every gasho-daemon of 1.90.1 or later that know it: the
// first versions that have it. Those of 1.90.0 are told as too old.
func TestPinningASessionsTabIsAFeatureOfTheScreensAndGashoDaemonFrom1901(t *testing.T) {
	const id = "session-tab-pin"
	f, ok := beta.Defined.Find(id)
	if !ok || f.Epic != "4rtofl/Gasho.Epic#800" || f.Status != beta.Trial || !f.Default ||
		!reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.90.1", beta.Daemon: "1.90.1"}) {
		t.Fatalf("%s: %+v (%v)", id, f, ok)
	}
	part := func(version string) beta.Part { return beta.Part{Version: version, Features: []string{id}} }
	daemon := func(version string) []beta.DaemonPart {
		return []beta.DaemonPart{{Part: part(version), Machine: "m", Name: "m"}}
	}
	web := part("1.90.1")
	if got := beta.Defined.Enabled(beta.Situation{Channel: beta.ChannelBeta, Web: &web, Daemons: daemon("1.90.1")}); !slices.Contains(got, id) {
		t.Fatalf("on Beta: %v", got)
	}
	old := part("1.90.0")
	s := beta.Situation{Channel: beta.ChannelBeta, Web: &old, Daemons: daemon("1.90.0")}
	want := []beta.Missing{
		{Part: "web", Need: "1.90.1", Have: "1.90.0", Reason: beta.TooOld},
		{Part: "daemon", Need: "1.90.1", Have: "1.90.0", Reason: beta.TooOld, Machine: "m", Name: "m"},
	}
	states := beta.Defined.States(s).Features
	at := slices.IndexFunc(states, func(st beta.State) bool { return st.ID == id })
	if at < 0 || states[at].Enabled || !reflect.DeepEqual(states[at].Missing, want) {
		t.Fatalf("1.90.0: %+v", states)
	}
}

// The Reactions (4rtofl/Gasho.Epic#823, 4rtofl/Gasho.Hub#248) are a feature on trial of the screens and gasho-daemon:
// enabled on the Beta channel only for a page and every gasho-daemon of 1.91.0 or later that know it; never on Stable.
// The relay passes their messages whether it is enabled or not (docs/automations.md).
func TestTheReactionsAreAFeatureOfTheScreensAndGashoDaemon(t *testing.T) {
	f, ok := beta.Defined.Find("reactions")
	if !ok || f.Name != "Reactions" || f.Epic != "4rtofl/Gasho.Epic#823" || f.Status != beta.Trial || !f.Default ||
		!reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.91.0", beta.Daemon: "1.91.0"}) {
		t.Fatalf("reactions: %+v (%v)", f, ok)
	}
	web := &beta.Part{Version: "1.91.0", Features: []string{"reactions"}}
	daemon := func(version string, ids ...string) []beta.DaemonPart {
		return []beta.DaemonPart{{Part: beta.Part{Version: version, Features: ids}, Machine: "m", Name: "m"}}
	}
	s := beta.Situation{Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.91.0", "reactions")}
	if got := beta.Defined.Enabled(s); !slices.Contains(got, "reactions") {
		t.Fatalf("on Beta: %v", got)
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":                {Channel: beta.ChannelStable, Web: web, Daemons: daemon("1.91.0", "reactions")},
		"for an older page":        {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.90.0", Features: []string{"reactions"}}, Daemons: daemon("1.91.0", "reactions")},
		"for a page unknowing":     {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.91.0", Features: []string{}}, Daemons: daemon("1.91.0", "reactions")},
		"with an older daemon":     {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.90.0", "reactions")},
		"with a daemon unknowing":  {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.91.0")},
		"with no daemon connected": {Channel: beta.ChannelBeta, Web: web},
		"when Off":                 {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.91.0", "reactions"), Choices: map[string]bool{"reactions": false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, "reactions") {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// The table in a reply (4rtofl/Gasho.Epic#851, 4rtofl/Gasho.Hub#261) is a feature on trial of the screens and
// gasho-daemon: the screen draws the table, gasho-daemon tells the agents to use it and checks it. It is enabled on the
// Beta channel only for a page and every gasho-daemon of 1.91.0 or later that know it; never on Stable.
func TestTheTableInAReplyIsAFeatureOfTheScreensAndGashoDaemon(t *testing.T) {
	f, ok := beta.Defined.Find("reply-data-table")
	if !ok || f.Name != "返答の中の表" || f.Epic != "4rtofl/Gasho.Epic#851" || f.Status != beta.Trial || !f.Default ||
		!reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.91.0", beta.Daemon: "1.91.0"}) {
		t.Fatalf("reply-data-table: %+v (%v)", f, ok)
	}
	web := &beta.Part{Version: "1.91.0", Features: []string{"reply-data-table"}}
	daemon := func(version string, ids ...string) []beta.DaemonPart {
		return []beta.DaemonPart{{Part: beta.Part{Version: version, Features: ids}, Machine: "m", Name: "m"}}
	}
	s := beta.Situation{Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.91.0", "reply-data-table")}
	if got := beta.Defined.Enabled(s); !slices.Contains(got, "reply-data-table") {
		t.Fatalf("on Beta: %v", got)
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":                {Channel: beta.ChannelStable, Web: web, Daemons: daemon("1.91.0", "reply-data-table")},
		"for an older page":        {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.90.0", Features: []string{"reply-data-table"}}, Daemons: daemon("1.91.0", "reply-data-table")},
		"for a page unknowing":     {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.91.0", Features: []string{}}, Daemons: daemon("1.91.0", "reply-data-table")},
		"with an older daemon":     {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.90.0", "reply-data-table")},
		"with a daemon unknowing":  {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.91.0")},
		"with no daemon connected": {Channel: beta.ChannelBeta, Web: web},
		"when Off":                 {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.91.0", "reply-data-table"), Choices: map[string]bool{"reply-data-table": false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, "reply-data-table") {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Sending with Ctrl+Enter (4rtofl/Gasho.Epic#1035, 4rtofl/Gasho.Hub#302) is a feature on trial of the screens only:
// the switch is a setting of each device, so it is enabled on the Beta channel for a page of gasho-web 1.99.0 or later
// that knows it, with no gasho-daemon needed; never on Stable.
func TestSendingWithCtrlEnterIsAFeatureOfTheScreens(t *testing.T) {
	f, ok := beta.Defined.Find("ctrl-enter-send")
	if !ok || f.Name != "Ctrl+Enter で送信する設定" || f.Epic != "4rtofl/Gasho.Epic#1035" || f.Status != beta.Trial ||
		!f.Default || !reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.99.0"}) {
		t.Fatalf("ctrl-enter-send: %+v (%v)", f, ok)
	}
	web := &beta.Part{Version: "1.99.0", Features: []string{"ctrl-enter-send"}}
	if got := beta.Defined.Enabled(beta.Situation{Channel: beta.ChannelBeta, Web: web}); !slices.Contains(got, "ctrl-enter-send") {
		t.Fatalf("on Beta: %v", got)
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":            {Channel: beta.ChannelStable, Web: web},
		"for an older page":    {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.98.5", Features: []string{"ctrl-enter-send"}}},
		"for a page unknowing": {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.99.0", Features: []string{"prompt-tools"}}},
		"when Off":             {Channel: beta.ChannelBeta, Web: web, Choices: map[string]bool{"ctrl-enter-send": false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, "ctrl-enter-send") {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Running an agent in the environment of a session from a plugin (4rtofl/Gasho.Epic#1043, 4rtofl/Gasho.Hub#304) is a
// feature on trial of gasho-daemon only: gasho-daemon gives plugins ctx.session.run, and no screen says the id. It is
// enabled on the Beta channel when every gasho-daemon is 1.101.0 or later and knows it, whatever the page; never on
// Stable.
func TestRunningAnAgentInTheEnvironmentOfASessionIsAFeatureOfGashoDaemon(t *testing.T) {
	f, ok := beta.Defined.Find("plugin-session-run")
	if !ok || f.Name != "プラグインがセッションの環境でエージェントを動かす" || f.Epic != "4rtofl/Gasho.Epic#1043" ||
		f.Status != beta.Trial || !f.Default || !reflect.DeepEqual(f.Requires, map[string]string{beta.Daemon: "1.101.0"}) {
		t.Fatalf("plugin-session-run: %+v (%v)", f, ok)
	}
	daemon := func(version string, ids ...string) []beta.DaemonPart {
		return []beta.DaemonPart{{Part: beta.Part{Version: version, Features: ids}, Machine: "m", Name: "m"}}
	}
	page := &beta.Part{Version: "1.100.0", Features: []string{}}
	for name, s := range map[string]beta.Situation{
		"with no page":            {Channel: beta.ChannelBeta, Daemons: daemon("1.101.0", "plugin-session-run")},
		"for a page unknowing it": {Channel: beta.ChannelBeta, Web: page, Daemons: daemon("1.101.0", "plugin-session-run")},
	} {
		if got := beta.Defined.Enabled(s); !slices.Contains(got, "plugin-session-run") {
			t.Errorf("on Beta %s: %v", name, got)
		}
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":                {Channel: beta.ChannelStable, Daemons: daemon("1.101.0", "plugin-session-run")},
		"with an older daemon":     {Channel: beta.ChannelBeta, Daemons: daemon("1.100.0", "plugin-session-run")},
		"with a daemon unknowing":  {Channel: beta.ChannelBeta, Daemons: daemon("1.101.0")},
		"with no daemon connected": {Channel: beta.ChannelBeta, Web: page},
		"when Off":                 {Channel: beta.ChannelBeta, Daemons: daemon("1.101.0", "plugin-session-run"), Choices: map[string]bool{"plugin-session-run": false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, "plugin-session-run") {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Attaching files in a plugin's Chat (4rtofl/Gasho.Epic#1002, 4rtofl/Gasho.Hub#308) is a feature on trial of the screens
// and gasho-daemon: the screen sends the files, gasho-daemon lets the chat's agent read them. It is enabled on the Beta
// channel only for a page and every gasho-daemon of 1.102.0 or later that know it; never on Stable.
func TestAttachingInAPluginsChatIsAFeatureOfTheScreensAndGashoDaemon(t *testing.T) {
	const id = "chat-attachments"
	f, ok := beta.Defined.Find(id)
	if !ok || f.Name != "プラグインの Chat からの添付" || f.Epic != "4rtofl/Gasho.Epic#1002" || f.Status != beta.Trial || !f.Default ||
		!reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.102.0", beta.Daemon: "1.102.0"}) {
		t.Fatalf("%s: %+v (%v)", id, f, ok)
	}
	web := &beta.Part{Version: "1.102.0", Features: []string{id}}
	daemon := func(version string, ids ...string) []beta.DaemonPart {
		return []beta.DaemonPart{{Part: beta.Part{Version: version, Features: ids}, Machine: "m", Name: "m"}}
	}
	s := beta.Situation{Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.102.0", id)}
	if got := beta.Defined.Enabled(s); !slices.Contains(got, id) {
		t.Fatalf("on Beta: %v", got)
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":                {Channel: beta.ChannelStable, Web: web, Daemons: daemon("1.102.0", id)},
		"for an older page":        {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.101.1", Features: []string{id}}, Daemons: daemon("1.102.0", id)},
		"for a page unknowing":     {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.102.0", Features: []string{}}, Daemons: daemon("1.102.0", id)},
		"with an older daemon":     {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.101.1", id)},
		"with a daemon unknowing":  {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.102.0")},
		"with no daemon connected": {Channel: beta.ChannelBeta, Web: web},
		"when Off":                 {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.102.0", id), Choices: map[string]bool{id: false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, id) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Switching a running session to another account (4rtofl/Gasho.Epic#994, 4rtofl/Gasho.Hub#295) is a feature on trial of
// the screens and gasho-daemon, apart from session-accounts (a feature of all): the screen offers it in the prompt's
// "＋", gasho-daemon hibernates the session and wakes it with the account. It is enabled on the Beta channel only for a
// page and every gasho-daemon of 1.99.0 or later that know it; never on Stable.
func TestSwitchingASessionsAccountIsAFeatureOfTheScreensAndGashoDaemon(t *testing.T) {
	const id = "session-account-switch"
	f, ok := beta.Defined.Find(id)
	if !ok || f.Name != "セッションのアカウントの切り替え" || f.Epic != "4rtofl/Gasho.Epic#994" || f.Status != beta.Trial || !f.Default ||
		!reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.99.0", beta.Daemon: "1.99.0"}) {
		t.Fatalf("%s: %+v (%v)", id, f, ok)
	}
	if _, ga := beta.Defined.Find("session-accounts"); ga {
		t.Fatal("session-accounts is a feature of all, not on trial")
	}
	web := &beta.Part{Version: "1.99.0", Features: []string{id}}
	daemon := func(version string, ids ...string) []beta.DaemonPart {
		return []beta.DaemonPart{{Part: beta.Part{Version: version, Features: ids}, Machine: "m", Name: "m"}}
	}
	s := beta.Situation{Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.99.0", id)}
	if got := beta.Defined.Enabled(s); !slices.Contains(got, id) {
		t.Fatalf("on Beta: %v", got)
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":                {Channel: beta.ChannelStable, Web: web, Daemons: daemon("1.99.0", id)},
		"for an older page":        {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.98.1", Features: []string{id}}, Daemons: daemon("1.99.0", id)},
		"for a page unknowing":     {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.99.0", Features: []string{}}, Daemons: daemon("1.99.0", id)},
		"with an older daemon":     {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.98.1", id)},
		"with a daemon unknowing":  {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.99.0")},
		"with no daemon connected": {Channel: beta.ChannelBeta, Web: web},
		"when Off":                 {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.99.0", id), Choices: map[string]bool{id: false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, id) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Messages sent at a time (4rtofl/Gasho.Epic#849, 4rtofl/Gasho.Hub#298) is a feature on trial of the screens and
// gasho-daemon: the screen offers it in the prompt's "＋", gasho-daemon keeps the messages and sends them. It is enabled
// on the Beta channel only for a page and every gasho-daemon of 1.99.0 or later that know it; never on Stable.
func TestScheduledMessagesIsAFeatureOfTheScreensAndGashoDaemon(t *testing.T) {
	const id = "scheduled-messages"
	f, ok := beta.Defined.Find(id)
	if !ok || f.Name != "メッセージの予約" || f.Epic != "4rtofl/Gasho.Epic#849" || f.Status != beta.Trial || !f.Default ||
		!reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.99.0", beta.Daemon: "1.99.0"}) {
		t.Fatalf("%s: %+v (%v)", id, f, ok)
	}
	web := &beta.Part{Version: "1.99.0", Features: []string{id}}
	daemon := func(version string, ids ...string) []beta.DaemonPart {
		return []beta.DaemonPart{{Part: beta.Part{Version: version, Features: ids}, Machine: "m", Name: "m"}}
	}
	s := beta.Situation{Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.99.0", id)}
	if got := beta.Defined.Enabled(s); !slices.Contains(got, id) {
		t.Fatalf("on Beta: %v", got)
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":                {Channel: beta.ChannelStable, Web: web, Daemons: daemon("1.99.0", id)},
		"for an older page":        {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.98.1", Features: []string{id}}, Daemons: daemon("1.99.0", id)},
		"for a page unknowing":     {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.99.0", Features: []string{}}, Daemons: daemon("1.99.0", id)},
		"with an older daemon":     {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.98.1", id)},
		"with a daemon unknowing":  {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.99.0")},
		"with no daemon connected": {Channel: beta.ChannelBeta, Web: web},
		"when Off":                 {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.99.0", id), Choices: map[string]bool{id: false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, id) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// The bubble from the tab of a session waiting for an answer (4rtofl/Gasho.Epic#958, 4rtofl/Gasho.Hub#286) is a feature
// on trial of the screen only: it reads the state of the sessions the screen is already told, so it is enabled on the
// Beta channel for a page of gasho-web 1.93.0 or later that knows it; never on Stable.
func TestTheBubbleFromTheTabWaitingForAnAnswerIsAFeatureOfTheScreen(t *testing.T) {
	f, ok := beta.Defined.Find("tab-question-bubble")
	if !ok || f.Name != "回答待ちのタブの吹き出し" || f.Epic != "4rtofl/Gasho.Epic#958" || f.Status != beta.Trial ||
		!f.Default || !reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.93.0"}) {
		t.Fatalf("tab-question-bubble: %+v (%v)", f, ok)
	}
	web := &beta.Part{Version: "1.93.0", Features: []string{"tab-question-bubble"}}
	if got := beta.Defined.Enabled(beta.Situation{Channel: beta.ChannelBeta, Web: web}); !slices.Contains(got, "tab-question-bubble") {
		t.Fatalf("on Beta: %v", got)
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":            {Channel: beta.ChannelStable, Web: web},
		"for an older page":    {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.92.0", Features: []string{"tab-question-bubble"}}},
		"for a page unknowing": {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.93.0", Features: []string{"prompt-tools"}}},
		"when Off":             {Channel: beta.ChannelBeta, Web: web, Choices: map[string]bool{"tab-question-bubble": false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, "tab-question-bubble") {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// The CVP (Cyber Verification Program) after the model's name (4rtofl/Gasho.Epic#1069, 4rtofl/Gasho.Hub#315) is a
// feature on trial of the screens and gasho-daemon: the screen sets an account's CVP and shows it after the model's
// name, gasho-daemon keeps it and tells each session's. It is enabled on the Beta channel only for a page and every
// gasho-daemon of 1.102.0 or later that know it; never on Stable.
func TestTheCVPAfterTheModelsNameIsAFeatureOfTheScreensAndGashoDaemon(t *testing.T) {
	const id = "cvp-model-label"
	f, ok := beta.Defined.Find(id)
	if !ok || f.Name != "CVP のアカウントのモデル名に CVP と出す" || f.Epic != "4rtofl/Gasho.Epic#1069" || f.Status != beta.Trial ||
		!f.Default || !reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.102.0", beta.Daemon: "1.102.0"}) {
		t.Fatalf("%s: %+v (%v)", id, f, ok)
	}
	web := &beta.Part{Version: "1.102.0", Features: []string{id}}
	daemon := func(version string, ids ...string) []beta.DaemonPart {
		return []beta.DaemonPart{{Part: beta.Part{Version: version, Features: ids}, Machine: "m", Name: "m"}}
	}
	s := beta.Situation{Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.102.0", id)}
	if got := beta.Defined.Enabled(s); !slices.Contains(got, id) {
		t.Fatalf("on Beta: %v", got)
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":                {Channel: beta.ChannelStable, Web: web, Daemons: daemon("1.102.0", id)},
		"for an older page":        {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.101.1", Features: []string{id}}, Daemons: daemon("1.102.0", id)},
		"for a page unknowing":     {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.102.0", Features: []string{}}, Daemons: daemon("1.102.0", id)},
		"with an older daemon":     {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.101.0", id)},
		"with a daemon unknowing":  {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.102.0")},
		"with no daemon connected": {Channel: beta.ChannelBeta, Web: web},
		"when Off":                 {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.102.0", id), Choices: map[string]bool{id: false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, id) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// The keys that go over the tabs and open the launch form and the settings (4rtofl/Gasho.Epic#1097, 4rtofl/Gasho.Hub#317)
// are a feature on trial of Gasho.GPUI only, which is not a part: it requires none, so it is enabled on the Beta channel
// whatever page and gasho-daemon there are, and with none; never on Stable, nor when Off.
func TestTheTabShortcutsAreAFeatureOfGashoGPUIOnly(t *testing.T) {
	const id = "tab-shortcuts"
	f, ok := beta.Defined.Find(id)
	if !ok || f.Epic != "4rtofl/Gasho.Epic#1097" || f.Status != beta.Trial || !f.Default || len(f.Requires) != 0 {
		t.Fatalf("%s: %+v (%v)", id, f, ok)
	}
	old := &beta.Part{Version: "1.0.0", Features: []string{}}
	daemons := []beta.DaemonPart{{Part: *old, Machine: "m", Name: "m"}}
	for name, s := range map[string]beta.Situation{
		"with no page nor daemon":            {Channel: beta.ChannelBeta},
		"for a page and daemon unknowing it": {Channel: beta.ChannelBeta, Web: old, Daemons: daemons},
	} {
		if got := beta.Defined.Enabled(s); !slices.Contains(got, id) {
			t.Errorf("on Beta %s: %v", name, got)
		}
	}
	for name, s := range map[string]beta.Situation{
		"on Stable": {Channel: beta.ChannelStable},
		"when Off":  {Channel: beta.ChannelBeta, Choices: map[string]bool{id: false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, id) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Offering every model Claude Code offers (4rtofl/Gasho.Epic#1159, 4rtofl/Gasho.Hub#327) is a feature on trial of the
// screens and gasho-daemon: gasho-daemon reads each account's list of models, and the screen lists them and sends a
// model that is not an alias, which an older gasho-daemon does not take. It is enabled on the Beta channel only for a
// page and every gasho-daemon of 1.109.0 or later that know it; never on Stable.
func TestTheModelCatalogIsAFeatureOfTheScreensAndGashoDaemon(t *testing.T) {
	const id = "model-catalog"
	f, ok := beta.Defined.Find(id)
	if !ok || f.Name != "Claude Code が選べるモデルをすべて出す" || f.Epic != "4rtofl/Gasho.Epic#1159" || f.Status != beta.Trial || !f.Default ||
		!reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.109.0", beta.Daemon: "1.109.0"}) {
		t.Fatalf("%s: %+v (%v)", id, f, ok)
	}
	web := &beta.Part{Version: "1.109.0", Features: []string{id}}
	daemon := func(version string, ids ...string) []beta.DaemonPart {
		return []beta.DaemonPart{{Part: beta.Part{Version: version, Features: ids}, Machine: "m", Name: "m"}}
	}
	s := beta.Situation{Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.109.0", id)}
	if got := beta.Defined.Enabled(s); !slices.Contains(got, id) {
		t.Fatalf("on Beta: %v", got)
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":                {Channel: beta.ChannelStable, Web: web, Daemons: daemon("1.109.0", id)},
		"for an older page":        {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.108.0", Features: []string{id}}, Daemons: daemon("1.109.0", id)},
		"for a page unknowing":     {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.109.0", Features: []string{}}, Daemons: daemon("1.109.0", id)},
		"with an older daemon":     {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.108.0", id)},
		"with a daemon unknowing":  {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.109.0")},
		"with no daemon connected": {Channel: beta.ChannelBeta, Web: web},
		"when Off":                 {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.109.0", id), Choices: map[string]bool{id: false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, id) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// The plugins' 2.x part (4rtofl/Gasho.Epic#1175, 4rtofl/Gasho.Hub#334) is a feature on trial of the screens and
// gasho-daemon: gasho-daemon runs a plugin's daemon.wasm in place of its daemon.js, the screen draws the trees of its
// views. It is enabled on the Beta channel only for a page and every gasho-daemon of 1.110.0 or later that know it;
// never on Stable.
func TestWasmPluginsIsAFeatureOfTheScreensAndGashoDaemon(t *testing.T) {
	const id = "wasm-plugins"
	f, ok := beta.Defined.Find(id)
	if !ok || f.Name != "wasm のプラグイン" || f.Epic != "4rtofl/Gasho.Epic#1175" || f.Status != beta.Trial || !f.Default ||
		!reflect.DeepEqual(f.Requires, map[string]string{beta.Web: "1.110.0", beta.Daemon: "1.110.0"}) {
		t.Fatalf("%s: %+v (%v)", id, f, ok)
	}
	web := &beta.Part{Version: "1.110.0", Features: []string{id}}
	daemon := func(version string, ids ...string) []beta.DaemonPart {
		return []beta.DaemonPart{{Part: beta.Part{Version: version, Features: ids}, Machine: "m", Name: "m"}}
	}
	s := beta.Situation{Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.110.0", id)}
	if got := beta.Defined.Enabled(s); !slices.Contains(got, id) {
		t.Fatalf("on Beta: %v", got)
	}
	for name, s := range map[string]beta.Situation{
		"on Stable":                {Channel: beta.ChannelStable, Web: web, Daemons: daemon("1.110.0", id)},
		"for an older page":        {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.109.2", Features: []string{id}}, Daemons: daemon("1.110.0", id)},
		"for a page unknowing":     {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.110.0", Features: []string{}}, Daemons: daemon("1.110.0", id)},
		"with an older daemon":     {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.109.2", id)},
		"with a daemon unknowing":  {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.110.0")},
		"with no daemon connected": {Channel: beta.ChannelBeta, Web: web},
		"when Off":                 {Channel: beta.ChannelBeta, Web: web, Daemons: daemon("1.110.0", id), Choices: map[string]bool{id: false}},
	} {
		if got := beta.Defined.Enabled(s); slices.Contains(got, id) {
			t.Errorf("%s: %v", name, got)
		}
	}
}
