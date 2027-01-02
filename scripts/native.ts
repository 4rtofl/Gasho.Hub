// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Builds gasho-hub (the Laravel Go one, go/) into native/<platform>-<arch>/ (the platform and the CPU as Node.js names
// them), where pack.ts takes it into the tarball of each machine, as Gasho.Daemon's scripts/native.ts does. Needs go
// (the version in go/go.mod). It is built statically (CGO_ENABLED=0), so any machine can build it for any other. For
// darwin, it is then signed as GASHO_SIGNING says (sign.ts): with Developer ID and notarized when the Actions secrets
// of Apple are given (the release), with a certificate made for the run (trial: CI), or left as the linker signed it
// (ad hoc), with a warning when the secrets are missing. With GASHO_PLUGIN_HOST (the file of a gasho-plugin-host built
// for the machine: plugin-host.ts), it is put beside gasho-hub first, and signed with it (4rtofl/Gasho.Hub#335); what it
// was built from (HOST_SOURCE_FILE beside it) comes with it, for pack.ts.
//
// For Windows (4rtofl/Gasho.Hub#469), what keeps gasho-hub running (KEEPER) is built beside it, and the .exe that
// installs them all (SETUP, with the three in it: go/cmd/gasho-hub-setup).
//
//   node scripts/native.ts                       for this machine
//   node scripts/native.ts <platform>-<arch>     for one of RELEASE_TARGETS (the release builds each on a runner of its
//                                                own: .github/workflows/release.yml)
import { execFileSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { HOST_SOURCE_FILE, PLUGIN_HOST } from "./plugin-host.ts";
import { signRelease } from "./sign.ts";
import { hubVersion } from "./version.ts";

export const ROOT = path.resolve(import.meta.dirname, "..");
export const NATIVE_DIR = path.join(ROOT, "native");
/** The program of a release, in each folder of native/ (and at the top of each tarball, beside web/). */
export const BINARY = "gasho-hub";
/** What keeps it running on Windows, beside it there (go/cmd/gasho-hub-service). */
export const KEEPER = "gasho-hub-service";
/** What installs a release on Windows (go/cmd/gasho-hub-setup): a file of the release of its own. */
export const SETUP = "gasho-hub-setup";
/** Beside the program: the sourceHash it was built from. */
export const SOURCE_FILE = "source";
/** The machines a release has a tarball for (as Node.js names them), and Go's GOOS and GOARCH for each. */
export const RELEASE_TARGETS: Record<string, [string, string]> = {
  "darwin-arm64": ["darwin", "arm64"],
  "linux-x64": ["linux", "amd64"],
  "windows-x64": ["windows", "amd64"],
};
/** The machines gasho-hub can be built for: those of a release, and the others Go builds for (by hand). */
const TARGETS: Record<string, [string, string]> = {
  ...RELEASE_TARGETS,
  "darwin-x64": ["darwin", "amd64"],
  "linux-arm64": ["linux", "arm64"],
};
export const onWindows = (platform: string): boolean => platform.startsWith("windows-");

/** The file of a program on a machine: gasho-hub, or gasho-hub.exe on Windows. */
export const programFile = (name: string, platform: string): string => (onWindows(platform) ? `${name}.exe` : name);

/** This machine, as a release names it (Node.js says win32 for Windows). */
export const HERE = `${process.platform === "win32" ? "windows" : process.platform}-${process.arch}`;

/**
 * The machines a build cannot do without, as GASHO_NATIVE_REQUIRED says: none when it is not set, all of a release for 1
 * (the release), or those it names, with spaces between (CI, which packs the machines it built).
 */
export function requiredPlatforms(said = process.env.GASHO_NATIVE_REQUIRED): string[] {
  if (!said) return [];
  const all = Object.keys(RELEASE_TARGETS);
  const named = said === "1" ? all : said.split(" ").filter(Boolean);
  const unknown = named.filter((p) => !all.includes(p));
  if (unknown.length > 0) throw new Error(`GASHO_NATIVE_REQUIRED has ${unknown.join(", ")}: it is 1, or some of ${all.join(" ")}`);
  return named;
}

/** What the program is built from (files under the folders included); go/bin is what go builds, not its source. */
const SOURCES = ["go/go.mod", "go/go.sum", "go/cmd", "go/internal"];

/** A hash of the program's source, so that no program built from another source gets into a release. */
export function sourceHash(root = ROOT): string {
  const h = crypto.createHash("sha256");
  const walk = (rel: string) => {
    const full = path.join(root, rel);
    if (fs.statSync(full).isDirectory()) {
      for (const e of fs.readdirSync(full).sort()) walk(path.posix.join(rel, e));
    } else {
      h.update(`${rel}\0`).update(fs.readFileSync(full)).update("\0");
    }
  };
  for (const s of SOURCES) walk(s);
  return h.digest("hex");
}

/**
 * The files names of dir in a tarball: the same bytes from the same files where GNU tar is there (the release and CI): no
 * owner, no time, sorted. It is written from tar's output: to GNU tar, the C: of a file's name on Windows is a machine.
 */
export function tarGz(out: string, dir: string, names: string[]): void {
  const gnu = /GNU tar/.test(execFileSync("tar", ["--version"], { encoding: "utf8" }));
  const args = gnu ? ["--sort=name", "--owner=0", "--group=0", "--numeric-owner", "--mtime=@0", "--use-compress-program=gzip -n"] : ["-z"];
  const fd = fs.openSync(out, "w");
  try {
    execFileSync("tar", [...args, "-cf", "-", ...names], { cwd: dir, stdio: ["ignore", fd, "inherit"] });
  } finally {
    fs.closeSync(fd);
  }
}

/** Builds gasho-hub for platform from the source at root into native/<platform>/ of root. */
export function build(platform: string, root = ROOT): void {
  const target = TARGETS[platform];
  if (!target) throw new Error(`gasho-hub is not built for ${platform}`);
  const dir = path.join(root, "native", platform);
  fs.mkdirSync(dir, { recursive: true });
  const go = (name: string, ldflags: string, ...flags: string[]) => {
    const out = path.join(dir, programFile(name, platform));
    execFileSync("go", ["build", "-trimpath", ...flags, "-ldflags", ldflags, "-o", out, `./cmd/${name}`], {
      stdio: "inherit",
      cwd: path.join(root, "go"),
      env: { ...process.env, CGO_ENABLED: "0", GOOS: target[0], GOARCH: target[1] },
    });
    fs.chmodSync(out, 0o755);
  };
  go(BINARY, "-s -w");
  // gasho-plugin-host, built from Gasho.Daemon apart: what was built before is not left behind.
  const host = path.join(dir, programFile(PLUGIN_HOST, platform));
  const hostSource = path.join(dir, HOST_SOURCE_FILE);
  for (const f of [host, hostSource]) fs.rmSync(f, { force: true });
  if (process.env.GASHO_PLUGIN_HOST) {
    const from = path.resolve(process.env.GASHO_PLUGIN_HOST);
    fs.copyFileSync(from, host);
    fs.chmodSync(host, 0o755);
    const source = path.join(path.dirname(from), HOST_SOURCE_FILE);
    if (fs.existsSync(source)) fs.copyFileSync(source, hostSource);
  }
  // Signed before it is run: what is checked is what is released (with the hardened runtime).
  if (target[0] === "darwin") signRelease(dir);
  if (onWindows(platform)) {
    // No window: it runs for as long as the user is signed in.
    go(KEEPER, "-s -w -H windowsgui");
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-setup-"));
    try {
      const payload = path.join(tmp, "payload.tar.gz");
      const names = [BINARY, KEEPER, PLUGIN_HOST].map((name) => programFile(name, platform)).filter((name) => fs.existsSync(path.join(dir, name)));
      tarGz(payload, dir, names);
      // In the place where the program embeds it, without a file in the source (sourceHash).
      const overlay = path.join(tmp, "overlay.json");
      fs.writeFileSync(overlay, JSON.stringify({ Replace: { [path.join(root, "go", "cmd", SETUP, "payload.tar.gz")]: payload } }));
      go(SETUP, "-s -w", "-tags", "setup", "-overlay", overlay);
    } finally {
      fs.rmSync(tmp, { recursive: true, force: true });
    }
  }
  // What they say is the version of their source.
  if (platform === HERE) {
    for (const name of onWindows(platform) ? [BINARY, SETUP] : [BINARY]) {
      const said = execFileSync(path.join(dir, programFile(name, platform)), ["version"], { encoding: "utf8" }).trim();
      const want = hubVersion(root);
      if (said !== want) throw new Error(`the ${name} built says ${said}, not ${want}`);
    }
  }
  fs.writeFileSync(path.join(dir, SOURCE_FILE), `${sourceHash(root)}\n`);
  console.log(`built ${path.relative(process.cwd(), path.join(dir, programFile(BINARY, platform)))}`);
}

if (import.meta.main) {
  const platform = process.argv[2] ?? HERE;
  if (!TARGETS[platform]) {
    console.error(`usage: node scripts/native.ts [${Object.keys(TARGETS).join(" | ")}]`);
    process.exit(2);
  }
  build(platform);
}
