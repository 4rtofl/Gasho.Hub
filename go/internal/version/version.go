// Package version holds the version of gasho-hub.
package version

// Version is the version of this gasho-hub: x.y.z, x fixed at 1 (the TypeScript one is npm's 0.x). `version` says it,
// /api/health answers it, and an update checks it. Pull requests do not touch it: the release writes it into this line
// (scripts/version.ts) and tags the commit. It is a variable so that a build can set it otherwise (-ldflags "-X
// github.com/4rtofl/Gasho.Hub/go/internal/version.Version=1.0.0-dev", as the parity tests build it).
var Version = "1.0.1"
