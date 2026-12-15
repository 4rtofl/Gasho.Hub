// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"
)

func TestTheHandlerWritesOnlyWhatGoesWrongInGashoHubsForm(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(NewHandler(&out)).With("timer", "prune")
	log.Info("timer ran")
	log.Warn("timer cut short", "error", errors.New("shutting down"))
	log.Error("timer failed", "error", errors.New("disk full"))
	want := "[gasho-hub] timer cut short timer=prune error=shutting down\n" +
		"[gasho-hub] timer failed timer=prune error=disk full\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}
