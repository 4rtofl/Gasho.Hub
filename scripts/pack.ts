// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Builds the files of a release of gasho-hub (GitHub Releases of 4rtofl/Gasho.Hub) in dist/release, as Gasho.Daemon's
// scripts/pack.ts does for gasho-daemon:
//
//   gasho-hub-<platform>-<arch>.tar.gz   for each machine built in native/<platform>-<arch>/ (native.ts): gasho-hub, and
//                                        gasho-plugin-host beside it (plugin-host.ts, 4rtofl/Gasho.Hub#335), at the top
//                                        of the tarball (no folder above them).
//   manifest.json                        the version, the file, SHA-256 and size of each tarball, and "gashoWeb": true
//                                        (for the versions before that read it: Manifest). The update of gasho-hub
//                                        checks what it downloads with it.
//                                        "pluginHost" is the commit of Gasho.Daemon gasho-plugin-host was built from,
//                                        and the crates of it that went in: the plan of the next release compares with
//                                        it (release.ts, 4rtofl/Gasho.Hub#398).
//   install.sh                           scripts/install.sh with the version and the SHA-256 of each tarball written
//                                        into it (installScript): it checks what it downloads with them.
//
// The version is the one in the source (version.ts), the one gasho-hub says to `version`. With GASHO_NATIVE_REQUIRED=1
// (the release and CI), a program missing for one of RELEASE_TARGETS (gasho-hub or gasho-plugin-host, with what it was
// built from) fails the build;
// without it (by hand), a machine built without gasho-plugin-host has gasho-hub alone.
import { execFileSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { BINARY, NATIVE_DIR, RELEASE_TARGETS, ROOT, SOURCE_FILE, sourceHash } from "./native.ts";
import { HOST_SOURCE_FILE, type HostSource, parseHostSource, PLUGIN_HOST } from "./plugin-host.ts";
import { hubVersion as versionIn } from "./version.ts";
export const OUT = path.join(ROOT, "dist/release");
export const MANIFEST = "manifest.json";
export const INSTALL_SH = "install.sh";
/** The template of install.sh: "@VERSION@" and "@SHA256_<PLATFORM>@" (DARWIN_ARM64, LINUX_X64) are filled in. */
export const INSTALL_TEMPLATE = path.join(ROOT, "scripts", INSTALL_SH);
/** What a tarball of a release has at its top, and nothing else. */
export const CONTENTS = [BINARY, PLUGIN_HOST];

/** The programs of CONTENTS built in dir (native/<platform>): gasho-hub, and gasho-plugin-host, which required needs. */
export function programsOf(dir: string, platform: string, required: boolean): string[] {
  const there = CONTENTS.filter((name) => fs.existsSync(path.join(dir, name)));
  for (const name of CONTENTS) {
    if ((name === BINARY || required) && !there.includes(name)) throw new Error(`no ${name} built for ${platform} in native/`);
  }
  return there;
}

/** What the gasho-plugin-host in each of dirs (native/<platform>) was built from, the same in all; required needs it. */
export function hostSourceOf(dirs: string[], required: boolean): HostSource | undefined {
  const sources = dirs.map((dir) => {
    const file = path.join(dir, HOST_SOURCE_FILE);
    const source = fs.existsSync(file) ? parseHostSource(JSON.parse(fs.readFileSync(file, "utf8"))) : undefined;
    if (!source && required) throw new Error(`no ${HOST_SOURCE_FILE} in native/${path.basename(dir)}: what its ${PLUGIN_HOST} was built from is not known`);
    return source;
  });
  const there = sources.filter((s) => s !== undefined);
  if (new Set(there.map((s) => s.commit)).size > 1) throw new Error(`${PLUGIN_HOST} was not built from the same commit of Gasho.Daemon for every machine: ${there.map((s) => s.commit).join(", ")}`);
  if (there.length === 0) return undefined;
  return { commit: there[0].commit, crates: [...new Set(there.flatMap((s) => s.crates))].sort() };
}

export interface Manifest {
  version: string;
  /**
   * Always true, for the published gasho-hub 1.1.0 to 1.128.0: they read it as they update to this release, and take one
   * without it for a version that serves the screen itself, which they refuse for having none. This source does not read
   * it (docs/compatibility.md says when it can go).
   */
  gashoWeb?: boolean;
  /** What gasho-plugin-host was built from; none in a release from before it was recorded (Gasho.Hub#398). */
  pluginHost?: HostSource;
  platforms: Record<string, { file: string; sha256: string; size: number }>;
}

export function tarballName(platform: string): string {
  return `gasho-hub-${platform}.tar.gz`;
}

export function hubVersion(root = ROOT): string {
  return versionIn(root);
}

export function sha256(file: string): string {
  return crypto.createHash("sha256").update(fs.readFileSync(file)).digest("hex");
}

/** The files of the release in OUT, the manifest and install.sh last: what release.ts puts on the release. */
export function releaseFiles(manifest: Manifest): string[] {
  return [...Object.values(manifest.platforms).map((p) => p.file), MANIFEST, INSTALL_SH];
}

/** The placeholder of a platform's SHA-256 in install.sh: darwin-arm64 → @SHA256_DARWIN_ARM64@. */
export function shaPlaceholder(platform: string): string {
  return `@SHA256_${platform.toUpperCase().replace(/-/g, "_")}@`;
}

/** install.sh for the release `manifest` says: the version and each tarball's SHA-256, empty for one not built. */
export function installScript(template: string, manifest: Manifest): string {
  let text = template.replaceAll("@VERSION@", manifest.version);
  for (const platform of Object.keys(RELEASE_TARGETS)) text = text.replaceAll(shaPlaceholder(platform), manifest.platforms[platform]?.sha256 ?? "");
  const left = /@(VERSION|SHA256_[A-Z0-9_]+)@/.exec(text);
  if (left) throw new Error(`${INSTALL_SH}: ${left[0]} is left unfilled (a platform not in RELEASE_TARGETS?)`);
  return text;
}

/** What install.sh says it installs: its version and the SHA-256 of each platform (empty when it has none). */
export function readInstallScript(text: string): { version: string; sha256: Record<string, string> } {
  const value = (name: string) => new RegExp(`^${name}="([^"]*)"$`, "m").exec(text)?.[1];
  const sha256: Record<string, string> = {};
  for (const platform of Object.keys(RELEASE_TARGETS)) sha256[platform] = value(shaPlaceholder(platform).slice(1, -1)) ?? "";
  return { version: value("VERSION") ?? "", sha256 };
}

export function readManifest(dir = OUT): Manifest {
  return JSON.parse(fs.readFileSync(path.join(dir, MANIFEST), "utf8")) as Manifest;
}

/** The same bytes from the same files where GNU tar is there (the release and CI): no owner, no time, sorted. */
function tar(out: string, dir: string, names: string[]): void {
  const gnu = /GNU tar/.test(execFileSync("tar", ["--version"], { encoding: "utf8" }));
  const args = gnu ? ["--sort=name", "--owner=0", "--group=0", "--numeric-owner", "--mtime=@0", "--use-compress-program=gzip -n"] : ["-z"];
  execFileSync("tar", [...args, "-cf", out, "-C", dir, ...names], { stdio: "inherit" });
}

export function pack(): Manifest {
  const version = hubVersion();
  fs.rmSync(OUT, { recursive: true, force: true });
  fs.mkdirSync(OUT, { recursive: true });

  const source = sourceHash();
  const platforms = fs.existsSync(NATIVE_DIR) ? fs.readdirSync(NATIVE_DIR).filter((p) => fs.existsSync(path.join(NATIVE_DIR, p, BINARY))).sort() : [];
  if (platforms.length === 0) throw new Error("no gasho-hub built in native/: build it first (scripts/native.ts)");
  const missing = Object.keys(RELEASE_TARGETS).filter((p) => !platforms.includes(p));
  if (process.env.GASHO_NATIVE_REQUIRED === "1" && missing.length > 0) throw new Error(`no gasho-hub built for ${missing.join(", ")} in native/`);

  const pluginHost = hostSourceOf(platforms.map((p) => path.join(NATIVE_DIR, p)), process.env.GASHO_NATIVE_REQUIRED === "1");
  const manifest: Manifest = { version, gashoWeb: true, ...(pluginHost ? { pluginHost } : {}), platforms: {} };
  const stage = path.join(OUT, ".stage");
  for (const platform of platforms) {
    const stamp = path.join(NATIVE_DIR, platform, SOURCE_FILE);
    const built = fs.existsSync(stamp) ? fs.readFileSync(stamp, "utf8").trim() : undefined;
    if (built !== source) throw new Error(`native/${platform} was built from another source: build it again (scripts/native.ts)`);
    const dir = path.join(stage, platform);
    fs.mkdirSync(dir, { recursive: true });
    const names = programsOf(path.join(NATIVE_DIR, platform), platform, process.env.GASHO_NATIVE_REQUIRED === "1");
    for (const name of names) {
      fs.copyFileSync(path.join(NATIVE_DIR, platform, name), path.join(dir, name));
      // An artifact of GitHub Actions does not keep the mode.
      fs.chmodSync(path.join(dir, name), 0o755);
    }
    const file = tarballName(platform);
    tar(path.join(OUT, file), dir, names);
    manifest.platforms[platform] = { file, sha256: sha256(path.join(OUT, file)), size: fs.statSync(path.join(OUT, file)).size };
  }
  fs.rmSync(stage, { recursive: true, force: true });
  fs.writeFileSync(path.join(OUT, MANIFEST), `${JSON.stringify(manifest, null, 2)}\n`);
  fs.writeFileSync(path.join(OUT, INSTALL_SH), installScript(fs.readFileSync(INSTALL_TEMPLATE, "utf8"), manifest), { mode: 0o755 });
  for (const [platform, p] of Object.entries(manifest.platforms)) console.log(`${platform}: ${p.file} ${p.size} bytes, sha256 ${p.sha256}`);
  console.log(`built gasho-hub ${version} in ${path.relative(process.cwd(), OUT) || "."} (machines: ${platforms.join(", ")})`);
  return manifest;
}

if (import.meta.main) pack();
