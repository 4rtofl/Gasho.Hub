// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package beta is the Beta features of Gasho (4rtofl/Gasho.Epic#262): the list of them (features.json, the one place
// they are defined), the On/Off the person chose for each (hub.db, beta_features: the same on every device), and
// whether each is enabled, as the Gasho server decides it and tells the screens and the gasho-daemons (package relay,
// docs/beta-features.md).
//
// A feature is enabled only on the Beta channel, when it is On (its default while the person has not chosen), and when
// every part it requires is there: the part is at least the version the list asks for, and says it knows the feature's
// id. The screen (web) is judged page by page, with what each page said; gasho-daemon, over every gasho-daemon
// connected (and one at least must be).
//
// The choices of ids the list does not have are kept: a newer or an older Gasho server, run on the same hub.db, may
// have them.
package beta

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The parts of Gasho a feature may require.
const (
	Web    = "web"
	Daemon = "daemon"
)

// Parts are the parts, in the order the missing ones are told.
var Parts = []string{Web, Daemon}

// The states of a feature on trial, and the results of one concluded, as the labels of 4rtofl/Gasho.Epic#263 tell them:
// trial is the label beta (on the Feature issue), iterate is beta:iterate; and beta:ga, beta:plugin, beta:drop.
const (
	Trial   = "trial"
	Iterate = "iterate"

	GA     = "ga"
	Plugin = "plugin"
	Drop   = "drop"
)

// The channels (4rtofl/Gasho.Epic#261): Beta features are enabled on Beta only.
const (
	ChannelBeta   = "beta"
	ChannelStable = "stable"
)

// Feature is a Beta feature on trial.
type Feature struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Epic is the Issue of Gasho.Epic it came from ("4rtofl/Gasho.Epic#262").
	Epic string `json:"epic"`
	// Judge is the Issue where it is judged (4rtofl/Gasho.Epic#263's flow makes it once Epic is closed): absent until
	// then.
	Judge  string `json:"judge,omitempty"`
	Status string `json:"status"`
	// Default is whether it is On while the person has not chosen.
	Default bool `json:"default"`
	// Requires is the least version of each part it needs (Web, Daemon); a part not there is not needed.
	Requires map[string]string `json:"requires"`
}

// Concluded is a Beta feature whose trial is over: what became of it, and why.
type Concluded struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Epic        string `json:"epic"`
	Judge       string `json:"judge,omitempty"`
	Result      string `json:"result"`
	Reason      string `json:"reason"`
	// Plugin is the id of the plugin it became (Result Plugin).
	Plugin string `json:"plugin,omitempty"`
}

// List is the list of features.json.
type List struct {
	Features  []Feature   `json:"features"`
	Concluded []Concluded `json:"concluded"`
}

//go:embed features.json
var listJSON []byte

// Defined is the list this Gasho server was built with.
var Defined = mustParse(listJSON)

func mustParse(data []byte) List {
	l, err := Parse(data)
	if err != nil {
		panic("beta: features.json: " + err.Error())
	}
	return l
}

var (
	idPattern      = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	issuePattern   = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#[1-9][0-9]*$`)
	versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
)

// IsID is whether s may be the id of a feature: a-z first, then a-z, 0-9 and -, up to 64.
func IsID(s string) bool { return idPattern.MatchString(s) }

// Parse reads a list, and refuses one that is not right: unknown fields, an id twice (on trial or concluded), a state,
// result, part or version it does not know.
func Parse(data []byte) (List, error) {
	var l List
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&l); err != nil {
		return List{}, err
	}
	seen := map[string]bool{}
	common := func(id, name, description, epic, judge string) error {
		switch {
		case !IsID(id):
			return fmt.Errorf("id %q: a-z で始め、a-z・0-9・- の 64 文字まで", id)
		case seen[id]:
			return fmt.Errorf("id %q が 2 つある", id)
		case strings.TrimSpace(name) == "" || strings.TrimSpace(description) == "":
			return fmt.Errorf("%s: name と description が要る", id)
		case !issuePattern.MatchString(epic):
			return fmt.Errorf("%s: epic %q は owner/repo#番号 の形", id, epic)
		case judge != "" && !issuePattern.MatchString(judge):
			return fmt.Errorf("%s: judge %q は owner/repo#番号 の形", id, judge)
		}
		seen[id] = true
		return nil
	}
	for i, f := range l.Features {
		if f.Requires == nil {
			l.Features[i].Requires = map[string]string{}
		}
		if err := common(f.ID, f.Name, f.Description, f.Epic, f.Judge); err != nil {
			return List{}, err
		}
		if f.Status != Trial && f.Status != Iterate {
			return List{}, fmt.Errorf("%s: status %q は trial か iterate", f.ID, f.Status)
		}
		for part, v := range f.Requires {
			if !slices.Contains(Parts, part) {
				return List{}, fmt.Errorf("%s: 部品 %q は web か daemon", f.ID, part)
			}
			if !versionPattern.MatchString(v) {
				return List{}, fmt.Errorf("%s: %s の版 %q は x.y.z の形", f.ID, part, v)
			}
		}
	}
	for _, c := range l.Concluded {
		if err := common(c.ID, c.Name, c.Description, c.Epic, c.Judge); err != nil {
			return List{}, err
		}
		switch {
		case c.Result != GA && c.Result != Plugin && c.Result != Drop:
			return List{}, fmt.Errorf("%s: result %q は ga・plugin・drop", c.ID, c.Result)
		case strings.TrimSpace(c.Reason) == "":
			return List{}, fmt.Errorf("%s: reason が要る", c.ID)
		case (c.Result == Plugin) != (c.Plugin != ""):
			return List{}, fmt.Errorf("%s: plugin は result が plugin のときだけ、必ず書く", c.ID)
		}
	}
	if l.Features == nil {
		l.Features = []Feature{}
	}
	if l.Concluded == nil {
		l.Concluded = []Concluded{}
	}
	return l, nil
}

// Find is the feature on trial with this id.
func (l List) Find(id string) (Feature, bool) {
	i := slices.IndexFunc(l.Features, func(f Feature) bool { return f.ID == id })
	if i < 0 {
		return Feature{}, false
	}
	return l.Features[i], true
}

// AtLeast is whether version (x.y.z; anything after a - or a + is not looked at) is want or newer. A version that is
// not x.y.z is not.
func AtLeast(version, want string) bool {
	a, ok1 := numbers(version)
	b, ok2 := numbers(want)
	if !ok1 || !ok2 {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return true
}

func numbers(v string) ([3]uint64, bool) {
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	var out [3]uint64
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}
