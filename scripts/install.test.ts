// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// install.sh and how a release fills it in (pack.ts): node --test scripts/
//
// install.sh runs here against a release made up in a temporary folder (GASHO_HUB_RELEASES=file://…), whose
// gasho-hub only prints what it was given, and gasho-web's install.sh (GASHO_WEB_RELEASES=file://…), which only says it
// ran: nothing is installed. uname is faked through PATH for other machines.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, test } from "node:test";
import { INSTALL_TEMPLATE, installScript, type Manifest, readInstallScript, shaPlaceholder } from "./pack.ts";

const template = fs.readFileSync(INSTALL_TEMPLATE, "utf8");
const here = `${process.platform}-${process.arch}`;
const made: string[] = [];
after(() => {
  for (const dir of made) fs.rmSync(dir, { recursive: true, force: true });
});

test("a release writes its version and the SHA-256 of each tarball into install.sh", () => {
  assert.equal(shaPlaceholder("darwin-arm64"), "@SHA256_DARWIN_ARM64@");
  const manifest: Manifest = {
    version: "1.2.3",
    platforms: { "linux-x64": { file: "gasho-hub-linux-x64.tar.gz", sha256: "a".repeat(64), size: 1 } },
  };
  const text = installScript(template, manifest);
  assert.deepEqual(readInstallScript(text), { version: "1.2.3", sha256: { "darwin-arm64": "", "linux-x64": "a".repeat(64) } });
  assert.doesNotMatch(text, /@(VERSION|SHA256_[A-Z0-9_]+)@/);
  // The rest of it as it is.
  assert.equal(text.split("\n").length, template.split("\n").length);
  assert.throws(() => installScript(`${template}\nX="@SHA256_PLAN9_MIPS@"\n`, manifest), /@SHA256_PLAN9_MIPS@ is left unfilled/);
});

interface Made {
  dir: string;
  releases: string;
  script: string;
  log: string;
  /** What gasho-web's install.sh wrote when it ran. */
  webLog: string;
  /** The GASHO_HUB_CHANNEL gasho-hub install was run with ("unset" without one). */
  channelLog: string;
}

/** A release of `version` for this machine in <dir>/releases/<version>/, and its install.sh. */
function makeRelease(version: string, o: { exit?: number; badSha?: boolean; webExit?: number } = {}): Made {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-install-test-"));
  made.push(dir);
  const log = path.join(dir, "ran.log");
  const unpacked = path.join(dir, "unpacked");
  fs.mkdirSync(unpacked, { recursive: true });
  const channelLog = path.join(dir, "channel.log");
  // Says how it was run.
  fs.writeFileSync(
    path.join(unpacked, "gasho-hub"),
    `#!/bin/sh\nprintf '%s\\n' "$@" > "${log}"\nprintf '%s\\n' "\${GASHO_HUB_CHANNEL-unset}" > "${channelLog}"\nexit ${o.exit ?? 0}\n`,
    { mode: 0o755 },
  );
  const releases = path.join(dir, "releases");
  fs.mkdirSync(path.join(releases, version), { recursive: true });
  const file = `gasho-hub-${here}.tar.gz`;
  const tarball = path.join(releases, version, file);
  const tar = spawnSync("tar", ["-czf", tarball, "-C", unpacked, "gasho-hub"]);
  assert.equal(tar.status, 0, String(tar.stderr));
  const sha = o.badSha ? "0".repeat(64) : crypto.createHash("sha256").update(fs.readFileSync(tarball)).digest("hex");
  const script = path.join(dir, "install.sh");
  fs.writeFileSync(script, installScript(template, { version, gashoWeb: true, platforms: { [here]: { file, sha256: sha, size: 0 } } }));
  const webLog = path.join(dir, "web.log");
  fs.mkdirSync(path.join(dir, "web"));
  fs.writeFileSync(path.join(dir, "web", "install.sh"), `printf '%s\n' "$GASHO_WEB_RELEASES" > "${webLog}"\nexit ${o.webExit ?? 0}\n`);
  return { dir, releases, script, log, webLog, channelLog };
}

function runScript(m: Made, args: string[], env: Record<string, string> = {}) {
  const tmp = path.join(m.dir, "tmp");
  fs.mkdirSync(tmp, { recursive: true });
  // As `curl … | sh -s -- …` runs it: the script on stdin.
  return spawnSync("sh", ["-s", "--", ...args], {
    input: fs.readFileSync(m.script),
    encoding: "utf8",
    env: { ...process.env, GASHO_HUB_RELEASES: `file://${m.releases}`, GASHO_WEB_RELEASES: `file://${m.dir}/web`, TMPDIR: tmp, ...env },
  });
}

const supported = here === "linux-x64" || here === "darwin-arm64";

test("install.sh downloads the release of this machine, checks it, and runs its gasho-hub install with the arguments", { skip: !supported }, () => {
  const m = makeRelease("1.0.0");
  const r = runScript(m, ["--flag", "a b"]);
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.stdout, new RegExp(`downloading gasho-hub 1.0.0 for ${here} from file://.*/1.0.0/gasho-hub-${here}.tar.gz`));
  assert.match(r.stdout, /checked its SHA-256/);
  assert.deepEqual(fs.readFileSync(m.log, "utf8").split("\n"), ["install", "--flag", "a b", ""]);
  // Then gasho-web's install.sh, from the same place it downloads from.
  assert.equal(fs.readFileSync(m.webLog, "utf8"), `file://${m.dir}/web\n`);
  assert.match(r.stdout, /installing gasho-web \(the screen\) with file:\/\/.*\/web\/install.sh/);
  // The temporary folder is gone.
  assert.deepEqual(fs.readdirSync(path.join(m.dir, "tmp")), []);
});

test("install.sh ends as gasho-hub install ends, and cleans up; gasho-web is not installed then", { skip: !supported }, () => {
  const m = makeRelease("1.0.0", { exit: 2 });
  const r = runScript(m, []);
  assert.equal(r.status, 2);
  assert.deepEqual(fs.readFileSync(m.log, "utf8").split("\n"), ["install", ""]);
  assert.equal(fs.existsSync(m.webLog), false);
  assert.deepEqual(fs.readdirSync(path.join(m.dir, "tmp")), []);
});

test("gasho-hub stays installed when gasho-web is not, and install.sh says how to install it", { skip: !supported }, () => {
  const failing = makeRelease("1.0.0", { webExit: 1 });
  // Not released yet: gasho-web's install.sh is not there.
  const missing = makeRelease("1.0.0");
  fs.rmSync(path.join(missing.dir, "web", "install.sh"));
  for (const m of [failing, missing]) {
    const r = runScript(m, []);
    assert.equal(r.status, 1);
    assert.deepEqual(fs.readFileSync(m.log, "utf8").split("\n"), ["install", ""]);
    assert.match(r.stderr, /gasho-hub 1\.0\.0 は入りましたが、画面はまだ入っていません。curl -fsSL file:\/\/.*\/web\/install\.sh \| sh で入れてください。/);
    assert.deepEqual(fs.readdirSync(path.join(m.dir, "tmp")), []);
  }
});

test("a tarball whose SHA-256 does not match is not unpacked nor run", { skip: !supported }, () => {
  const m = makeRelease("1.0.0", { badSha: true });
  const r = runScript(m, []);
  assert.equal(r.status, 1);
  assert.match(r.stderr, /has SHA-256 [0-9a-f]{64}, not 0{64}: it is not the release of gasho-hub 1.0.0, so nothing was changed/);
  assert.equal(fs.existsSync(m.log), false);
  assert.deepEqual(fs.readdirSync(path.join(m.dir, "tmp")), []);
});

test("a release that is not there stops install.sh", { skip: !supported }, () => {
  const m = makeRelease("1.0.0");
  fs.rmSync(path.join(m.releases, "1.0.0"), { recursive: true });
  const r = runScript(m, []);
  assert.equal(r.status, 1);
  assert.match(r.stderr, /could not download file:\/\//);
  assert.equal(fs.existsSync(m.log), false);
});

test("GASHO_HUB_VERSION runs the install.sh of that version in its place, with the arguments", { skip: !supported }, () => {
  const m = makeRelease("1.2.0");
  const old = makeRelease("1.1.0");
  // The release 1.1.0 beside 1.2.0, with its own install.sh.
  fs.cpSync(path.join(old.releases, "1.1.0"), path.join(m.releases, "1.1.0"), { recursive: true });
  fs.copyFileSync(old.script, path.join(m.releases, "1.1.0", "install.sh"));
  const r = runScript(m, ["--flag"], { GASHO_HUB_VERSION: "1.1.0" });
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.stdout, /downloading install.sh of gasho-hub 1.1.0 from file:\/\/.*\/1.1.0\/install.sh/);
  assert.match(r.stdout, new RegExp(`downloading gasho-hub 1.1.0 for ${here} from file://.*/1.1.0/gasho-hub-${here}.tar.gz`));
  assert.deepEqual(fs.readFileSync(old.log, "utf8").split("\n"), ["install", "--flag", ""]);
  assert.equal(fs.readFileSync(m.webLog, "utf8"), `file://${m.dir}/web\n`);
  assert.equal(fs.existsSync(m.log), false);
  assert.deepEqual(fs.readdirSync(path.join(m.dir, "tmp")), []);

  // Its own version: as without it.
  const same = runScript(m, [], { GASHO_HUB_VERSION: "1.2.0" });
  assert.equal(same.status, 0, same.stderr);
  assert.deepEqual(fs.readFileSync(m.log, "utf8").split("\n"), ["install", ""]);

  // Not a version, or not released.
  for (const v of ["1.1", "1.1.0.0", "latest", "1..0", "../x"]) {
    const bad = runScript(m, [], { GASHO_HUB_VERSION: v });
    assert.equal(bad.status, 1, v);
    assert.match(bad.stderr, /GASHO_HUB_VERSION is not a version \(x\.y\.z\)/, v);
  }
  const missing = runScript(m, [], { GASHO_HUB_VERSION: "1.0.9" });
  assert.equal(missing.status, 1);
  assert.match(missing.stderr, /could not download file:\/\/.*\/1.0.9\/install.sh: is gasho-hub 1.0.9 released\?/);
});

test("on another machine install.sh says which it runs on, and the template refuses to run", () => {
  const m = makeRelease("1.0.0");
  const bin = path.join(m.dir, "bin");
  fs.mkdirSync(bin);
  fs.writeFileSync(path.join(bin, "uname"), '#!/bin/sh\ncase "$1" in -s) echo Linux ;; -m) echo aarch64 ;; esac\n', { mode: 0o755 });
  const r = runScript(m, [], { PATH: `${bin}:${process.env.PATH}` });
  assert.equal(r.status, 1);
  assert.match(r.stderr, /no release for this machine \(Linux aarch64\); it runs on macOS \(Apple silicon\) and Linux \(x86_64\)/);
  assert.equal(fs.existsSync(m.log), false);

  // A release without the tarball of a supported machine.
  const other = here === "linux-x64" ? "darwin-arm64" : "linux-x64";
  fs.writeFileSync(path.join(bin, "uname"), other === "linux-x64" ? '#!/bin/sh\ncase "$1" in -s) echo Linux ;; -m) echo x86_64 ;; esac\n' : '#!/bin/sh\ncase "$1" in -s) echo Darwin ;; -m) echo arm64 ;; esac\n');
  const none = runScript(m, [], { PATH: `${bin}:${process.env.PATH}` });
  assert.equal(none.status, 1);
  assert.match(none.stderr, new RegExp(`gasho-hub 1.0.0 has no release for ${other}`));

  fs.writeFileSync(m.script, template);
  const t = runScript(m, []);
  assert.equal(t.status, 1);
  assert.match(t.stderr, /this is the template of install.sh/);
});

test("GASHO_HUB_CHANNEL=stable is passed to gasho-hub install, and gasho-web's Stable release is installed", { skip: !supported }, () => {
  const m = makeRelease("1.0.0");
  fs.mkdirSync(path.join(m.dir, "web", "stable"));
  fs.writeFileSync(path.join(m.dir, "web", "stable", "install.sh"), `printf 'stable %s\\n' "$GASHO_WEB_RELEASES" > "${m.webLog}"\n`);
  const r = runScript(m, [], { GASHO_HUB_CHANNEL: "stable" });
  assert.equal(r.status, 0, r.stderr);
  assert.equal(fs.readFileSync(m.channelLog, "utf8"), "stable\n");
  assert.equal(fs.readFileSync(m.webLog, "utf8"), `stable file://${m.dir}/web\n`);
  assert.match(r.stdout, /installing gasho-web \(the screen\) with file:\/\/.*\/web\/stable\/install.sh/);
  assert.deepEqual(fs.readdirSync(path.join(m.dir, "tmp")), []);
});

test("on the Stable channel, gasho-web's latest (Beta) release is installed while it has no Stable one, said as such", { skip: !supported }, () => {
  const m = makeRelease("1.0.0");
  const r = runScript(m, [], { GASHO_HUB_CHANNEL: "stable" });
  assert.equal(r.status, 0, r.stderr);
  assert.equal(fs.readFileSync(m.channelLog, "utf8"), "stable\n");
  assert.match(r.stdout, /gasho-web has no Stable release at file:\/\/.*\/web\/stable\/install.sh yet: installing its latest \(Beta\) release in its place/);
  assert.equal(fs.readFileSync(m.webLog, "utf8"), `file://${m.dir}/web\n`);
  assert.deepEqual(fs.readdirSync(path.join(m.dir, "tmp")), []);
});

test("without GASHO_HUB_CHANNEL gasho-hub install is given none (it keeps the channel it has); another value stops install.sh", { skip: !supported }, () => {
  const m = makeRelease("1.0.0");
  const r = runScript(m, []);
  assert.equal(r.status, 0, r.stderr);
  assert.equal(fs.readFileSync(m.channelLog, "utf8"), "\n");
  const beta = runScript(m, [], { GASHO_HUB_CHANNEL: "beta" });
  assert.equal(beta.status, 0, beta.stderr);
  assert.equal(fs.readFileSync(m.channelLog, "utf8"), "beta\n");
  fs.rmSync(m.log);
  const bad = runScript(m, [], { GASHO_HUB_CHANNEL: "nightly" });
  assert.equal(bad.status, 1);
  assert.match(bad.stderr, /GASHO_HUB_CHANNEL is neither beta nor stable: nightly/);
  assert.equal(fs.existsSync(m.log), false);
});

test("GASHO_HUB_CHANNEL, whatever it says, is not passed on: gasho-web's latest release is installed (4rtofl/Gasho.Hub#333)", { skip: !supported }, () => {
  const m = makeRelease("1.0.0");
  fs.mkdirSync(path.join(m.dir, "web", "stable"));
  fs.writeFileSync(path.join(m.dir, "web", "stable", "install.sh"), `printf 'stable %s\\n' "$GASHO_WEB_RELEASES" > "${m.webLog}"\n`);
  for (const value of ["stable", "beta", "nightly"]) {
    const r = runScript(m, [], { GASHO_HUB_CHANNEL: value });
    assert.equal(r.status, 0, r.stderr);
    assert.equal(fs.readFileSync(m.channelLog, "utf8"), "unset\n", value);
    assert.equal(fs.readFileSync(m.webLog, "utf8"), `file://${m.dir}/web\n`, value);
    assert.doesNotMatch(r.stdout, /stable/, value);
  }
});
