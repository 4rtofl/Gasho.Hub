// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Takes a release published at gasho.4rtofl.org (gasho-hub's /hub/, gasho-web's /web/, gasho-daemon's /daemon/) for the
// checks, which run what the machines have now: nothing is kept unless its size and SHA-256 are the ones its
// manifest.json says. For the checks of the update (scripts/check-update.sh, scripts/check-reinstall.sh), a release is
// put in <out>/<version>/ (manifest.json, install.sh and this machine's tarball), as scripts/serve-releases.ts serves it:
//
//   node scripts/published.ts gasho-hub|gasho-web VERSION OUT
import { createHash } from "node:crypto";
import fs from "node:fs";
import path from "node:path";

const VERSION_RE = /^\d{1,9}\.\d{1,9}\.\d{1,9}$/;
const FILE_RE = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;

/** Where each program's releases are. */
export const RELEASES: Record<string, string> = {
  "gasho-hub": "https://gasho.4rtofl.org/hub",
  "gasho-web": "https://gasho.4rtofl.org/web",
  "gasho-daemon": "https://gasho.4rtofl.org/daemon",
};

/** This machine, as a release names it. */
export function platform(): string {
  return `${process.platform}-${process.arch}`;
}

async function get(url: string): Promise<Buffer> {
  const res = await fetch(url, { signal: AbortSignal.timeout(120_000) });
  if (!res.ok) throw new Error(`${url}: ${res.status} ${res.statusText}`);
  return Buffer.from(await res.arrayBuffer());
}

export interface Published {
  version: string;
  manifest: Buffer;
  /** This machine's tarball: its name in the release, and the bytes. */
  file: string;
  sha256: string;
  tarball: Buffer;
}

/** Downloads the release `version` of `program` (the latest unless given) for this machine. */
export async function published(program: string, o: { version?: string; releases?: string } = {}): Promise<Published> {
  const releases = (o.releases ?? RELEASES[program]).replace(/\/+$/, "");
  if (o.version && !VERSION_RE.test(o.version)) throw new Error(`not a version of ${program} (x.y.z): ${o.version}`);
  const from = o.version ? `${releases}/${o.version}/manifest.json` : `${releases}/latest.json`;
  const manifest = await get(from);
  const { version, platforms } = JSON.parse(String(manifest)) as {
    version: string;
    platforms: Record<string, { file: string; sha256: string; size: number } | undefined>;
  };
  if (!VERSION_RE.test(version) || (o.version && version !== o.version)) throw new Error(`${from} is of the version ${version}`);
  const asset = platforms[platform()];
  if (!asset) throw new Error(`${program} ${version} has no release for ${platform()}`);
  if (!FILE_RE.test(asset.file)) throw new Error(`${from} names a file that is no file name: ${asset.file}`);
  const tarball = await get(`${releases}/${version}/${asset.file}`);
  const sha256 = createHash("sha256").update(tarball).digest("hex");
  if (tarball.length !== asset.size || sha256 !== asset.sha256) {
    throw new Error(`${asset.file} of ${program} ${version} is not the release's: ${tarball.length} bytes with SHA-256 ${sha256}, not ${asset.size} with ${asset.sha256}`);
  }
  return { version, manifest, file: asset.file, sha256, tarball };
}

/** Puts the release `version` of `program` in `<out>/<version>/`, with its install.sh; gives that folder. */
export async function put(program: string, version: string, out: string, releases = RELEASES[program]): Promise<string> {
  const release = await published(program, { version, releases });
  const script = await get(`${releases.replace(/\/+$/, "")}/${version}/install.sh`);
  if (!script.includes(release.sha256)) throw new Error(`install.sh of ${program} ${version} does not have the SHA-256 of ${release.file}`);
  const dir = path.join(out, version);
  fs.rmSync(dir, { recursive: true, force: true });
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, "manifest.json"), release.manifest);
  fs.writeFileSync(path.join(dir, "install.sh"), script);
  fs.writeFileSync(path.join(dir, release.file), release.tarball);
  return dir;
}

if (import.meta.main) {
  const [program, version, out, ...rest] = process.argv.slice(2);
  if (!["gasho-hub", "gasho-web"].includes(program) || !out || rest.length) {
    console.error("usage: node scripts/published.ts gasho-hub|gasho-web VERSION OUT");
    process.exit(2);
  }
  console.log(`${program} ${version} in ${await put(program, version, path.resolve(out))}`);
}
