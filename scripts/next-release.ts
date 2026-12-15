// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Builds a release of this source under another version, for the checks of the update (scripts/check-update.sh) and for
// a trial Gasho: a copy of the source with its version changed (version.ts) (nothing here is changed or committed) is
// built for this machine (native.ts) and packed (pack.ts) into <out>/<version>/, the form serve-releases.ts serves.
//
//   node scripts/next-release.ts [VERSION] [--out DIR] [--platform PLATFORM] [--from-ref REF]
//
// VERSION is the source's version with z + 1 by default; DIR is dist/releases. With PLATFORM (one of RELEASE_TARGETS),
// it is built for that machine instead of this one. With REF (a commit or tag of this repository, such as hub-v1.1.0),
// the source is that commit's (git archive), with its own scripts: a version from before the screen moved to gasho-web
// is packed with a stand-in for the screen (stubScreen) beside it. The copy is in
// target/next-release. With GASHO_HUB_IMPL=csharp, the C# gasho-hub of the source is built instead (native.ts), with
// what it is built from copied too.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { implFromEnv, ROOT } from "./native.ts";
import { hubVersion } from "./pack.ts";
import { writeVersion } from "./version.ts";

const VERSION_ARG_RE = /^\d{1,9}\.\d{1,9}\.\d{1,9}$/;
const COPIED = ["go", "scripts"];
/** And what the C# gasho-hub is built from (GASHO_HUB_IMPL=csharp). */
const COPIED_CSHARP = ["csharp", "global.json"];

/** A stand-in for the screen in web/ (its index.html is titled Gasho), with the build it says it is. */
function stubScreen(web: string, build: string): void {
  fs.mkdirSync(web, { recursive: true });
  fs.writeFileSync(path.join(web, "index.html"), "<!doctype html><title>Gasho</title>\n");
  fs.writeFileSync(path.join(web, "build.json"), `${JSON.stringify({ build })}\n`);
}

/** The version after `v`: z + 1. */
export function nextVersion(v: string): string {
  const [x, y, z] = v.split(".").map(Number);
  return `${x}.${y}.${z + 1}`;
}

function main(): void {
  const args = process.argv.slice(2);
  const opt = (name: string) => {
    const i = args.indexOf(name);
    return i >= 0 ? args.splice(i, 2)[1] : undefined;
  };
  const out = path.resolve(opt("--out") ?? path.join(ROOT, "dist/releases"));
  const platform = opt("--platform");
  const ref = opt("--from-ref");
  const version = args[0] ?? nextVersion(hubVersion());
  if (args.length > 1 || !VERSION_ARG_RE.test(version)) {
    console.error("usage: node scripts/next-release.ts [VERSION] [--out DIR] [--platform PLATFORM] [--from-ref REF]");
    process.exit(2);
  }
  const copy = path.join(ROOT, "target", "next-release");
  fs.rmSync(copy, { recursive: true, force: true });
  // What the build and pack.ts read: the Go source and the scripts (and the C# source).
  const copied = implFromEnv() === "csharp" ? [...COPIED, ...COPIED_CSHARP] : COPIED;
  if (ref) {
    fs.mkdirSync(copy, { recursive: true });
    const archive = execFileSync("git", ["archive", "--format=tar", ref, ...copied], { cwd: ROOT, maxBuffer: 1 << 30 });
    execFileSync("tar", ["-xf", "-", "-C", copy], { input: archive });
  } else {
    for (const f of copied) {
      fs.cpSync(path.join(ROOT, f), path.join(copy, f), {
        recursive: true,
        filter: (from) => !/[/\\](target|node_modules)$/.test(from) && !/[/\\]go[/\\]bin$/.test(from) && !/[/\\]csharp([/\\].*)?[/\\](bin|obj)$/.test(from),
      });
    }
  }
  writeVersion(copy, version);
  // Its screen, read by the pack.ts of a version that has one (GASHO_WEB_DIR); left alone by the others.
  const web = path.join(copy, "stub-web");
  stubScreen(web, `hub-${version}`);
  const env = { ...process.env, GASHO_WEB_DIR: web };
  execFileSync(process.execPath, ["scripts/native.ts", ...(platform ? [platform] : [])], { cwd: copy, stdio: "inherit", env });
  execFileSync(process.execPath, ["scripts/pack.ts"], { cwd: copy, stdio: "inherit", env });
  const to = path.join(out, version);
  fs.rmSync(to, { recursive: true, force: true });
  fs.mkdirSync(out, { recursive: true });
  fs.cpSync(path.join(copy, "dist/release"), to, { recursive: true });
  console.log(`release ${version} in ${path.relative(process.cwd(), to) || "."}`);
}

if (import.meta.main) main();
