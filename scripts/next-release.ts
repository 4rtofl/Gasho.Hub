// Builds a release of this source under another version, for the checks of the update (scripts/check-update.sh) and for
// a trial Gasho: a copy of the source with its version changed (version.ts) (nothing here is changed or committed) is
// built for this machine (native.ts) and packed (pack.ts) with the screen of dist/web (scripts/web.ts) into
// <out>/<version>/, the form serve-releases.ts serves.
//
//   node scripts/next-release.ts [VERSION] [--out DIR] [--platform PLATFORM]
//
// VERSION is the source's version with z + 1 by default; DIR is dist/releases. With PLATFORM (one of RELEASE_TARGETS),
// it is built for that machine instead of this one. The copy is in target/next-release.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { ROOT } from "./native.ts";
import { hubVersion, WEB_DIR } from "./pack.ts";
import { writeVersion } from "./version.ts";

const VERSION_ARG_RE = /^\d{1,9}\.\d{1,9}\.\d{1,9}$/;
const COPIED = ["go", "scripts", "web"];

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
  const version = args[0] ?? nextVersion(hubVersion());
  if (args.length > 1 || !VERSION_ARG_RE.test(version)) {
    console.error("usage: node scripts/next-release.ts [VERSION] [--out DIR] [--platform PLATFORM]");
    process.exit(2);
  }
  const copy = path.join(ROOT, "target", "next-release");
  fs.rmSync(copy, { recursive: true, force: true });
  // What the build and pack.ts read: the Go source and the scripts.
  for (const f of COPIED) {
    fs.cpSync(path.join(ROOT, f), path.join(copy, f), { recursive: true, filter: (from) => !/[/\\](target|node_modules)$/.test(from) && !/[/\\]go[/\\]bin$/.test(from) });
  }
  writeVersion(copy, version);
  // The screen of this checkout (dist/web, built by scripts/web.ts).
  const env = { ...process.env, GASHO_WEB_DIR: WEB_DIR };
  execFileSync(process.execPath, ["scripts/native.ts", ...(platform ? [platform] : [])], { cwd: copy, stdio: "inherit", env });
  execFileSync(process.execPath, ["scripts/pack.ts"], { cwd: copy, stdio: "inherit", env });
  const to = path.join(out, version);
  fs.rmSync(to, { recursive: true, force: true });
  fs.mkdirSync(out, { recursive: true });
  fs.cpSync(path.join(copy, "dist/release"), to, { recursive: true });
  console.log(`release ${version} in ${path.relative(process.cwd(), to) || "."}`);
}

if (import.meta.main) main();
