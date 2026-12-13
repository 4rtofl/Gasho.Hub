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

// reply-images is a feature of the screen only: in the list this Gasho server is built with, it is enabled by a page
// of gasho-web 1.71.0 or later that declares it, whether or not a gasho-daemon is connected or declares it
// (4rtofl/Gasho.Hub#189).
func TestReplyImagesIsEnabledByTheScreenAloneInTheList(t *testing.T) {
	f, ok := beta.Defined.Find("reply-images")
	if !ok || !reflect.DeepEqual(f.Requires, map[string]string{"web": "1.71.0"}) {
		t.Fatalf("reply-images: %+v %v", f, ok)
	}
	enabled := func(s beta.Situation) bool { return slices.Contains(beta.Defined.Enabled(s), "reply-images") }
	web := &beta.Part{Version: "1.71.0", Features: []string{"reply-images"}}
	old := beta.DaemonPart{Part: beta.Part{Version: "1.0.0"}, Machine: "a", Name: "name-a"}
	for name, daemons := range map[string][]beta.DaemonPart{"no gasho-daemon": nil, "one that does not declare it": {old}} {
		if !enabled(beta.Situation{Channel: beta.ChannelBeta, Web: web, Daemons: daemons}) {
			t.Errorf("%s: not enabled", name)
		}
	}
	for name, s := range map[string]beta.Situation{
		"a page too old":           {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.70.9", Features: []string{"reply-images"}}},
		"a page that does not ask": {Channel: beta.ChannelBeta, Web: &beta.Part{Version: "1.71.0"}},
		"stable":                   {Channel: beta.ChannelStable, Web: web},
		"off":                      {Channel: beta.ChannelBeta, Web: web, Choices: map[string]bool{"reply-images": false}},
	} {
		if enabled(s) {
			t.Errorf("%s: enabled", name)
		}
	}
}
