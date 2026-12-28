// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// A published release of gasho-daemon, for the tests that run it (programs.ts): this machine's tarball, as
// gasho-daemon's install.sh and its update take it from gasho.4rtofl.org/daemon/ (scripts/published.ts), unpacked.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { published } from "../../scripts/published.ts";

export { platform } from "../../scripts/published.ts";

export interface DaemonRelease {
  version: string;
  /** Its gasho-daemon, with what a release has beside it. */
  bin: string;
}

/** Downloads the release `version` (the latest unless given) for this machine, and unpacks it in `<dir>/<version>`. */
export async function daemonRelease(o: { dir: string; version?: string; releases?: string }): Promise<DaemonRelease> {
  const { version, tarball } = await published("gasho-daemon", o);
  const dir = path.join(o.dir, version);
  fs.rmSync(dir, { recursive: true, force: true });
  fs.mkdirSync(dir, { recursive: true });
  execFileSync("tar", ["-xzf", "-", "-C", dir], { input: tarball });
  return { version, bin: path.join(dir, "gasho-daemon") };
}
