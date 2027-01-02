// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Checks the files of a release that pack.ts built (or that were downloaded from one), as what reads them will:
//
//   - manifest.json has the version in the source, "gashoWeb": true (for the versions before that read it: pack.ts), and a
//     SHA-256 and size that match each tarball; with GASHO_NATIVE_REQUIRED, a tarball for each machine it says
//     (1: all of RELEASE_TARGETS), and what gasho-plugin-host was built from ("pluginHost": Gasho.Hub#398)
//   - each tarball has gasho-hub and gasho-plugin-host at its top, and nothing else (gasho-hub alone for one built by
//     hand without gasho-plugin-host; never with GASHO_NATIVE_REQUIRED); Windows's has the .exe of each, and what keeps
//     gasho-hub running
//   - the .exe that installs it on Windows is there, with the SHA-256 its .sha256 says; on Windows, it says the version
//   - install.sh has the version and the SHA-256 of each tarball of manifest.json, and is scripts/install.sh with them
//   - the tarball of this machine, unpacked, runs: `gasho-hub version` says the version
//   - on macOS, gasho-hub's designated requirement (`codesign -d -r-`) and flags are said; with GASHO_SIGNING_REQUIRED,
//     its signature must be as sign.ts signs it: trial (CI's: the identifier, a certificate and the hardened runtime)
//     or developer-id (the release's, with APPLE_TEAM_ID: Developer ID of that team, the identifier, the hardened
//     runtime and Apple's timestamp, the same in every version); gasho-plugin-host's too, with its identifier and the
//     entitlements allow-jit and allow-unsigned-executable-memory
//
//   node scripts/check-release.ts [dir]      dir: dist/release by default
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { designated, details, entitlementProblems, entitlementsOf, IDENTIFIER, SIGNED, signedProblems } from "./sign.ts";
import { BINARY, HERE, programFile, requiredPlatforms } from "./native.ts";
import { parseHostSource, PLUGIN_HOST } from "./plugin-host.ts";
import { contentsOf, hubVersion, INSTALL_SH, INSTALL_TEMPLATE, installScript, MANIFEST, OUT, readInstallScript, readManifest, setupFiles, sha256, tarballName } from "./pack.ts";

function check(dir: string): void {
  const manifest = readManifest(dir);
  const want = hubVersion();
  const problems: string[] = [];
  const needed = requiredPlatforms();
  const required = process.env.GASHO_SIGNING_REQUIRED ?? "";
  if (required !== "" && required !== "trial" && required !== "developer-id") problems.push(`GASHO_SIGNING_REQUIRED is ${required}: it is trial, developer-id or not set`);
  if (required === "developer-id" && !process.env.APPLE_TEAM_ID?.trim()) problems.push("GASHO_SIGNING_REQUIRED=developer-id needs APPLE_TEAM_ID");
  if (required !== "" && process.platform !== "darwin") problems.push(`GASHO_SIGNING_REQUIRED is checked on macOS only, not on ${process.platform}`);
  if (manifest.version !== want) problems.push(`${MANIFEST} says ${manifest.version}, not ${want}`);
  if (manifest.gashoWeb !== true) problems.push(`${MANIFEST} does not say "gashoWeb": true`);
  const host = parseHostSource(manifest.pluginHost);
  if (host) console.log(`${PLUGIN_HOST}: from Gasho.Daemon ${host.commit} (${host.crates.join(", ")})`);
  else if (needed.length > 0) problems.push(`${MANIFEST} does not say what ${PLUGIN_HOST} was built from`);
  const platforms = Object.keys(manifest.platforms).sort();
  const missing = needed.filter((p) => !platforms.includes(p));
  if (missing.length > 0) problems.push(`no tarball for ${missing.join(", ")}`);

  for (const platform of platforms) {
    const p = manifest.platforms[platform];
    const file = path.join(dir, p.file);
    if (p.file !== tarballName(platform)) problems.push(`${platform}: the file is ${p.file}, not ${tarballName(platform)}`);
    if (!fs.existsSync(file)) {
      problems.push(`${platform}: ${p.file} is not there`);
      continue;
    }
    const size = fs.statSync(file).size;
    const hash = sha256(file);
    if (size !== p.size) problems.push(`${platform}: ${p.file} is ${size} bytes, ${MANIFEST} says ${p.size}`);
    if (hash !== p.sha256) problems.push(`${platform}: ${p.file} has sha256 ${hash}, ${MANIFEST} says ${p.sha256}`);
    const tops = [...new Set(execFileSync("tar", ["-tzf", "-"], { encoding: "utf8", input: fs.readFileSync(file) }).split("\n").filter(Boolean).map((e) => e.replace(/^\.\//, "").split("/")[0]))].sort();
    // gasho-hub, and gasho-plugin-host beside it: both in a release (GASHO_NATIVE_REQUIRED).
    const host = programFile(PLUGIN_HOST, platform);
    const want = contentsOf(platform).filter((name) => name !== host || needed.includes(platform) || tops.includes(host));
    if (tops.join(" ") !== [...want].sort().join(" ")) problems.push(`${platform}: ${p.file} has ${tops.join(", ")} at its top, not ${want.join(", ")}`);
    console.log(`${platform}: ${p.file} ${size} bytes, sha256 ${hash}`);
    const [setup, sum] = setupFiles(platform);
    if (!setup) continue;
    if (!fs.existsSync(path.join(dir, setup)) || !fs.existsSync(path.join(dir, sum))) {
      problems.push(`${platform}: ${setup} or ${sum} is not there`);
      continue;
    }
    const said = `${sha256(path.join(dir, setup))}  ${setup}\n`;
    if (fs.readFileSync(path.join(dir, sum), "utf8") !== said) problems.push(`${platform}: ${sum} does not say ${said.trim()}`);
    console.log(`${platform}: ${setup} ${fs.statSync(path.join(dir, setup)).size} bytes, sha256 ${said.slice(0, 64)}`);
    if (platform === HERE) {
      const version = execFileSync(path.join(dir, setup), ["version"], { encoding: "utf8" }).trim();
      if (version !== manifest.version) problems.push(`${platform}: ${setup} is of ${version}, not ${manifest.version}`);
    }
  }

  const script = path.join(dir, INSTALL_SH);
  if (!fs.existsSync(script)) {
    problems.push(`${INSTALL_SH} is not there`);
  } else {
    const text = fs.readFileSync(script, "utf8");
    const said = readInstallScript(text);
    if (said.version !== want) problems.push(`${INSTALL_SH} says ${said.version || "no version"}, not ${want}`);
    for (const [platform, hash] of Object.entries(said.sha256)) {
      const p = manifest.platforms[platform];
      if (hash !== (p?.sha256 ?? "")) problems.push(`${INSTALL_SH} has sha256 ${hash || "(none)"} for ${platform}, ${MANIFEST} ${p?.sha256 ?? "(none)"}`);
    }
    if (text !== installScript(fs.readFileSync(INSTALL_TEMPLATE, "utf8"), manifest)) problems.push(`${INSTALL_SH} is not scripts/${INSTALL_SH} with the version and the SHA-256 written into it`);
    console.log(`${INSTALL_SH}: ${said.version}, ${Object.entries(said.sha256).filter(([, h]) => h).map(([p]) => p).join(", ")}`);
  }

  const here = HERE;
  const mine = manifest.platforms[here];
  if (mine && fs.existsSync(path.join(dir, mine.file))) {
    const into = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-release-"));
    try {
      execFileSync("tar", ["-xzf", "-"], { cwd: into, input: fs.readFileSync(path.join(dir, mine.file)) });
      const said = execFileSync(path.join(into, programFile(BINARY, here)), ["version"], { encoding: "utf8" }).trim();
      console.log(`${here}: gasho-hub version: ${said}`);
      const pluginHost = path.join(into, programFile(PLUGIN_HOST, here));
      if (fs.existsSync(pluginHost)) console.log(`${here}: ${PLUGIN_HOST} --version: ${execFileSync(pluginHost, ["--version"], { encoding: "utf8" }).trim()}`);
      if (said !== want) problems.push(`${here}: gasho-hub version says ${said}, not ${want}`);
      if (process.platform === "darwin") {
        const program = path.join(into, "gasho-hub");
        console.log(`${here}: gasho-hub ${designated(program) ?? "has no designated requirement"}`);
        console.log(`${here}: gasho-hub ${details(program).split("\n").filter((l) => /^(CodeDirectory|Authority|Timestamp|TeamIdentifier)/.test(l)).join("; ")}`);
        if (required === "trial" || required === "developer-id") {
          for (const p of signedProblems(program, IDENTIFIER, required, { team: process.env.APPLE_TEAM_ID?.trim() })) problems.push(`${here}: gasho-hub is not signed as ${required}: ${p}`);
          // gasho-plugin-host too, with the entitlements allow-jit and allow-unsigned-executable-memory (4rtofl/Gasho.Hub#335,
          // 4rtofl/Gasho.Epic#1319).
          const host = path.join(into, PLUGIN_HOST);
          if (fs.existsSync(host)) {
            for (const p of signedProblems(host, SIGNED[PLUGIN_HOST], required, { team: process.env.APPLE_TEAM_ID?.trim() })) problems.push(`${here}: ${PLUGIN_HOST} is not signed as ${required}: ${p}`);
            for (const p of entitlementProblems(entitlementsOf(host))) problems.push(`${here}: ${PLUGIN_HOST}: ${p}`);
          }
        }
      }
    } finally {
      fs.rmSync(into, { recursive: true, force: true });
    }
  } else {
    problems.push(`no tarball for this machine (${here}) to run`);
  }

  if (problems.length > 0) {
    for (const p of problems) console.error(`✗ ${p}`);
    process.exit(1);
  }
  console.log(`✓ gasho-hub ${want}: ${platforms.join(", ")}`);
}

if (import.meta.main) check(path.resolve(process.argv[2] ?? OUT));
