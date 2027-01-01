// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The files of a release for Windows (4rtofl/Gasho.Epic#1565, Gasho.Hub#469), beside those of macOS and Linux, which
// stay as they are: node --test scripts/
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { KEEPER, programFile, RELEASE_TARGETS, requiredPlatforms, SETUP } from "./native.ts";
import { contentsOf, INSTALL_SH, INSTALL_TEMPLATE, installScript, type Manifest, releaseFiles, setupFiles, tarballName } from "./pack.ts";

const ROOT = path.resolve(import.meta.dirname, "..");
const asset = (platform: string) => ({ file: tarballName(platform), sha256: platform.length.toString(16).padStart(64, "0"), size: 1 });
const manifest: Manifest = { version: "1.2.3", gashoWeb: true, platforms: Object.fromEntries(Object.keys(RELEASE_TARGETS).sort().map((p) => [p, asset(p)])) };

// Gasho.Hub#469 7.
test("a release has windows-x64's files and its SHA-256, and macOS's and Linux's are named and made up as before", () => {
  assert.deepEqual(RELEASE_TARGETS, { "darwin-arm64": ["darwin", "arm64"], "linux-x64": ["linux", "amd64"], "windows-x64": ["windows", "amd64"] });
  assert.deepEqual(releaseFiles(manifest), [
    "gasho-hub-darwin-arm64.tar.gz",
    "gasho-hub-linux-x64.tar.gz",
    "gasho-hub-windows-x64.tar.gz",
    "gasho-hub-windows-x64.exe",
    "gasho-hub-windows-x64.exe.sha256",
    "manifest.json",
    "install.sh",
  ]);
  for (const platform of ["darwin-arm64", "linux-x64"]) {
    assert.deepEqual(contentsOf(platform), ["gasho-hub", "gasho-plugin-host"]);
    assert.deepEqual(setupFiles(platform), []);
  }
  assert.deepEqual(contentsOf("windows-x64"), ["gasho-hub.exe", "gasho-hub-service.exe", "gasho-plugin-host.exe"]);
  // manifest.json has the tarball alone, in the form of the others.
  assert.deepEqual(Object.keys(manifest.platforms["windows-x64"]), ["file", "sha256", "size"]);
});

test("install.sh, which Windows does not run, has nothing of Windows", () => {
  const template = fs.readFileSync(INSTALL_TEMPLATE, "utf8");
  const text = installScript(template, manifest);
  assert.ok(!text.includes(manifest.platforms["windows-x64"].sha256), INSTALL_SH);
  assert.ok(text.includes(manifest.platforms["linux-x64"].sha256));
});

test("a program of Windows is an .exe", () => {
  assert.equal(programFile(KEEPER, "windows-x64"), "gasho-hub-service.exe");
  assert.equal(programFile(SETUP, "windows-x64"), "gasho-hub-setup.exe");
  assert.equal(programFile("gasho-hub", "linux-x64"), "gasho-hub");
});

test("the machines a release cannot do without are all of them, or those named", () => {
  assert.deepEqual(requiredPlatforms(undefined), []);
  assert.deepEqual(requiredPlatforms(""), []);
  assert.deepEqual(requiredPlatforms("1"), ["darwin-arm64", "linux-x64", "windows-x64"]);
  assert.deepEqual(requiredPlatforms("darwin-arm64 linux-x64"), ["darwin-arm64", "linux-x64"]);
  assert.throws(() => requiredPlatforms("darwin-arm64,plan9"), /GASHO_NATIVE_REQUIRED/);
});

test("the release builds Windows' on Windows, and its provenance covers the .exe", () => {
  const release = fs.readFileSync(path.join(ROOT, ".github/workflows/release.yml"), "utf8");
  assert.equal(release.match(/- platform: windows-x64\n\s+runner: windows-latest\n/g)?.length, 2, "in plugin-host and native");
  assert.match(release, /subject-path: \|\n\s+dist\/release\/\*\.tar\.gz\n\s+dist\/release\/\*\.exe\n/);
  // The source is hashed (native.ts) and compared on Linux: the same bytes on every machine.
  assert.equal(release.match(/git config --global core\.autocrlf false/g)?.length, 2);
});

// Gasho.Hub#469 1-6, as a user without the rights of an administrator: what check-windows.ps1 says it checks.
test("CI installs, updates and uninstalls the release on Windows, as another user", () => {
  const ci = fs.readFileSync(path.join(ROOT, ".github/workflows/ci.yml"), "utf8");
  const job = ci.slice(ci.indexOf("\n  windows-release:\n"));
  assert.match(job, /run: \.\/scripts\/check-windows-as\.ps1/);
  const as = fs.readFileSync(path.join(ROOT, "scripts/check-windows-as.ps1"), "utf8");
  assert.match(as, /check-windows\.ps1/);
  assert.match(as, /S-1-5-32-544/, "it stops when the user is an administrator");
});
