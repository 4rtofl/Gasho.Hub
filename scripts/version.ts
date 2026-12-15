// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The version of gasho-hub in its source: the line `var Version = "x.y.z"` of go/internal/version/version.go, the one
// gasho-hub says to `version`, /api/health answers and an update checks. Pull requests do not touch it: the release
// writes it as it builds (release.ts apply) without committing it, so on main it stays at an older version (the tag
// wins), and next-release.ts writes the next one into a copy of the source.
import fs from "node:fs";
import path from "node:path";

export const VERSION_FILE = "go/internal/version/version.go";
export const VERSION_RE = /^var Version = "([^"]*)"$/m;

export function hubVersion(root: string): string {
  return versionOf(fs.readFileSync(path.join(root, VERSION_FILE), "utf8"));
}

/** The version in a text of VERSION_FILE (one of a commit's, say). */
export function versionOf(text: string): string {
  const version = VERSION_RE.exec(text)?.[1];
  if (!version) throw new Error(`the version (var Version = "x.y.z") is not in ${VERSION_FILE}`);
  return version;
}

/** The text of VERSION_FILE with its version set to `version`. */
export function withVersion(text: string, version: string): string {
  if (!VERSION_RE.test(text)) throw new Error(`the version (var Version = "x.y.z") is not in ${VERSION_FILE}`);
  return text.replace(VERSION_RE, `var Version = "${version}"`);
}

/** Writes version into the source at root. */
export function writeVersion(root: string, version: string): void {
  const file = path.join(root, VERSION_FILE);
  fs.writeFileSync(file, withVersion(fs.readFileSync(file, "utf8"), version));
}
