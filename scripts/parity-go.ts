// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Builds the Laravel Go gasho-hub that the parity tests (tests/parity) play back and record with: go/ at the commit in
// tests/parity/recordings/COMMIT, the one the recordings were made with, not the go/ of this checkout. The recordings
// follow that commit: a change of go/ changes what they hold only once they are recorded again with a newer commit
// (4rtofl/Gasho.Hub#206). Its go/ is taken from git (fetched from origin when this clone does not have the commit)
// into target/parity-go/<commit>/, and built into go/bin/parity/gasho-hub with the version 1.0.0-dev (as the parity
// tests want it: docs/development.md). Needs git and go. What the C# gasho-hub takes from go/ as it is built (the list
// of Beta features, go/internal/beta/features.json) is that commit's too: parityCommit and haveCommit give it, for git
// show.
//
//   node scripts/parity-go.ts
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { ROOT } from "./native.ts";

export const COMMIT_FILE = path.join(ROOT, "tests", "parity", "recordings", "COMMIT");
/** Where tests/parity/lib/hub.ts looks for the Laravel Go gasho-hub. */
export const PARITY_BIN = path.join(ROOT, "go", "bin", "parity", "gasho-hub");

const git = (...a: string[]) => execFileSync("git", a, { cwd: ROOT, encoding: "utf8", stdio: ["ignore", "pipe", "inherit"] });

/** The commit in tests/parity/recordings/COMMIT: the one whose go/ the recordings were made with. */
export function parityCommit(): string {
  const commit = fs.readFileSync(COMMIT_FILE, "utf8").trim();
  if (!/^[0-9a-f]{40}$/.test(commit)) throw new Error(`tests/parity/recordings/COMMIT is not a commit: ${commit}`);
  return commit;
}

/** Makes sure this clone has `commit`, fetching it from origin when it has not. */
export function haveCommit(commit: string): void {
  try {
    execFileSync("git", ["cat-file", "-e", `${commit}^{commit}`], { cwd: ROOT, stdio: "ignore" });
  } catch {
    // A shallow clone (CI's) is given that commit alone; a whole one stays whole.
    const shallow = git("rev-parse", "--is-shallow-repository").trim() === "true";
    git("fetch", "-q", "--no-tags", ...(shallow ? ["--depth", "1"] : []), "origin", commit);
  }
}

function main(): void {
  if (process.argv.length > 2) {
    console.error("usage: node scripts/parity-go.ts");
    process.exit(2);
  }
  const commit = parityCommit();
  const src = path.join(ROOT, "target", "parity-go", commit);
  if (!fs.existsSync(path.join(src, ".ready"))) {
    haveCommit(commit);
    fs.rmSync(src, { recursive: true, force: true });
    fs.mkdirSync(src, { recursive: true });
    const tar = path.join(src, "go.tar");
    git("archive", "--format=tar", "-o", tar, commit, "go");
    execFileSync("tar", ["-xf", tar, "-C", src], { stdio: "inherit" });
    fs.rmSync(tar);
    fs.writeFileSync(path.join(src, ".ready"), `${commit}\n`);
  }
  execFileSync(
    "go",
    ["-C", path.join(src, "go"), "build", "-trimpath", "-ldflags", "-X github.com/4rtofl/Gasho.Hub/go/internal/version.Version=1.0.0-dev", "-o", PARITY_BIN, "./cmd/gasho-hub"],
    { stdio: "inherit" },
  );
  console.log(`${path.relative(ROOT, PARITY_BIN)}: go/ at ${commit.slice(0, 7)}`);
}

if (import.meta.main) main();
