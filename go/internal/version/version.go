// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package version holds the version of gasho-hub.
package version

// Version is the version of this gasho-hub: x.y.z, x fixed at 1 (the TypeScript one is npm's 0.x). `version` says it,
// /api/health answers it, and an update checks it. Pull requests do not touch it: the release writes it into this line
// as it builds (scripts/version.ts) and tags the commit it built from, without committing it (on main it stays older).
// It is a variable so that a build can set it otherwise (-ldflags "-X
// github.com/4rtofl/Gasho.Hub/go/internal/version.Version=1.0.0-dev").
var Version = "1.27.4"

// Protocol is the number of what gasho-hub offers the screens (its API and the messages of /ws/client), answered by
// /api/health: a screen (gasho-web) holds the range it can use and compares it as it opens (4rtofl/Gasho.Epic#4). It
// goes up when a change breaks a screen built for the one before. How it is numbered and shared is for now, until
// 4rtofl/Gasho.Hub#1 decides it again.
const Protocol = 1
