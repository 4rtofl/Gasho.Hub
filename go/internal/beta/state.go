// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package beta

import (
	"context"
	"slices"

	"go.laravel.com/db"
)

// Choices are the On/Off the person chose, by id: those of ids the list does not have too.
func Choices(ctx context.Context) (map[string]bool, error) {
	rows, err := db.Select[struct {
		ID     string `db:"id"`
		Choice int64  `db:"choice"`
	}](ctx, "SELECT id, choice FROM beta_features")
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows))
	for _, r := range rows {
		out[r.ID] = r.Choice != 0
	}
	return out, nil
}

// Choose keeps the On/Off chosen for id; nil forgets it (back to the default).
func Choose(ctx context.Context, id string, on *bool) error {
	if on == nil {
		_, err := db.Exec(ctx, "DELETE FROM beta_features WHERE id = ?", id)
		return err
	}
	v := 0
	if *on {
		v = 1
	}
	_, err := db.Exec(ctx, "INSERT INTO beta_features (id, choice) VALUES (?, ?) ON CONFLICT(id) DO UPDATE SET choice = excluded.choice", id, v)
	return err
}

// Part is what a part (a page of the screen, a gasho-daemon) said of itself.
type Part struct {
	// Version is its version ("" when it did not say).
	Version string
	// Features are the ids of the Beta features it knows; nil when it did not say any (an older part).
	Features []string
}

// DaemonPart is a connected gasho-daemon.
type DaemonPart struct {
	Part
	Machine string
	Name    string
}

// Situation is what whether a feature is enabled depends on.
type Situation struct {
	Channel string
	Choices map[string]bool
	// Web is the page it is decided for; nil decides it without the screen (for the gasho-daemons).
	Web *Part
	// Daemons are the gasho-daemons connected.
	Daemons []DaemonPart
}

// Why a part is missing.
const (
	// TooOld: older than the version needed, or it did not say its version.
	TooOld = "version"
	// Undeclared: new enough, but it does not say it knows the feature.
	Undeclared = "undeclared"
	// Offline: no gasho-daemon is connected.
	Offline = "offline"
)

// Missing is a part a feature lacks.
type Missing struct {
	Part   string `json:"part"`
	Need   string `json:"need"`
	Reason string `json:"reason"`
	// Have is the version it has, when it said one.
	Have string `json:"have,omitempty"`
	// Machine and Name are the working server whose gasho-daemon it is.
	Machine string `json:"machine,omitempty"`
	Name    string `json:"name,omitempty"`
}

// State is a feature on trial as it is now.
type State struct {
	Feature
	// On is the person's choice, else the default; Chosen, whether the person chose.
	On     bool `json:"on"`
	Chosen bool `json:"chosen"`
	// Enabled: on the Beta channel, On, and nothing Missing.
	Enabled bool      `json:"enabled"`
	Missing []Missing `json:"missing"`
}

// Info is what the screens are told.
type Info struct {
	Channel   string      `json:"channel"`
	Features  []State     `json:"features"`
	Concluded []Concluded `json:"concluded"`
}

// States are the features of l as they are in s.
func (l List) States(s Situation) Info {
	info := Info{Channel: s.Channel, Features: make([]State, 0, len(l.Features)), Concluded: l.Concluded}
	for _, f := range l.Features {
		st := State{Feature: f, On: f.Default, Missing: missing(f, s)}
		if on, ok := s.Choices[f.ID]; ok {
			st.On, st.Chosen = on, true
		}
		st.Enabled = s.Channel == ChannelBeta && st.On && len(st.Missing) == 0
		info.Features = append(info.Features, st)
	}
	return info
}

// Enabled are the ids of the features enabled in s.
func (l List) Enabled(s Situation) []string {
	out := []string{}
	for _, st := range l.States(s).Features {
		if st.Enabled {
			out = append(out, st.ID)
		}
	}
	return out
}

func missing(f Feature, s Situation) []Missing {
	out := []Missing{}
	judge := func(part string, p Part, m Missing) {
		need := f.Requires[part]
		m.Part, m.Need, m.Have = part, need, p.Version
		switch {
		case !AtLeast(p.Version, need):
			m.Reason = TooOld
		case !slices.Contains(p.Features, f.ID):
			m.Reason = Undeclared
		default:
			return
		}
		out = append(out, m)
	}
	for _, part := range Parts {
		need, ok := f.Requires[part]
		if !ok {
			continue
		}
		switch part {
		case Web:
			if s.Web != nil {
				judge(Web, *s.Web, Missing{})
			}
		case Daemon:
			if len(s.Daemons) == 0 {
				out = append(out, Missing{Part: Daemon, Need: need, Reason: Offline})
			}
			for _, d := range s.Daemons {
				judge(Daemon, d.Part, Missing{Machine: d.Machine, Name: d.Name})
			}
		}
	}
	return out
}
