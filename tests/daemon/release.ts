// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// A published release of gasho-daemon, for the tests that run it (daemon.test.ts): this machine's tarball, as
// gasho-daemon's install.sh and its update take it from gasho.4rtofl.org/daemon/. Nothing is unpacked unless its size
// and SHA-256 are the ones the release says.
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import fs from "node:fs";
import path from "node:path";

export const RELEASES = "https://gasho.4rtofl.org/daemon";

export interface DaemonRelease {
  version: string;
  /** Its gasho-daemon, with what a release has beside it. */
  bin: string;
}

/** This machine, as a release names it. */
export function platform(): string {
  return `${process.platform}-${process.arch}`;
}

async function get(url: string): Promise<Buffer> {
  const res = await fetch(url, { signal: AbortSignal.timeout(120_000) });
  if (!res.ok) throw new Error(`${url}: ${res.status} ${res.statusText}`);
  return Buffer.from(await res.arrayBuffer());
}

/** Downloads the release `version` (the latest unless given) for this machine, and unpacks it in `<dir>/<version>`. */
export async function daemonRelease(o: { dir: string; version?: string; releases?: string }): Promise<DaemonRelease> {
  const releases = (o.releases ?? RELEASES).replace(/\/+$/, "");
  if (o.version && !/^\d+\.\d+\.\d+$/.test(o.version)) throw new Error(`not a version of gasho-daemon (x.y.z): ${o.version}`);
  const from = o.version ? `${releases}/${o.version}/manifest.json` : `${releases}/latest.json`;
  const manifest = JSON.parse(String(await get(from))) as {
    version: string;
    platforms: Record<string, { file: string; sha256: string; size: number } | undefined>;
  };
  const { version } = manifest;
  if (!/^\d+\.\d+\.\d+$/.test(version) || (o.version && version !== o.version)) throw new Error(`${from} is of the version ${version}`);
  const asset = manifest.platforms[platform()];
  if (!asset) throw new Error(`gasho-daemon ${version} has no release for ${platform()}`);
  if (!/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(asset.file)) throw new Error(`${from} names a file that is no file name: ${asset.file}`);
  const tarball = await get(`${releases}/${version}/${asset.file}`);
  const sha256 = createHash("sha256").update(tarball).digest("hex");
  if (tarball.length !== asset.size || sha256 !== asset.sha256) {
    throw new Error(`${asset.file} of gasho-daemon ${version} is not the release's: ${tarball.length} bytes with SHA-256 ${sha256}, not ${asset.size} with ${asset.sha256}`);
  }
  const dir = path.join(o.dir, version);
  fs.rmSync(dir, { recursive: true, force: true });
  fs.mkdirSync(dir, { recursive: true });
  execFileSync("tar", ["-xzf", "-", "-C", dir], { input: tarball });
  return { version, bin: path.join(dir, "gasho-daemon") };
}
