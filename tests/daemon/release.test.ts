// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import fs from "node:fs";
import http from "node:http";
import type { AddressInfo } from "node:net";
import os from "node:os";
import path from "node:path";
import { test, type TestContext } from "node:test";
import { daemonRelease, platform } from "./release.ts";

/** Serves releases of gasho-daemon (1.2.0, the latest, and 1.1.0) as gasho.4rtofl.org/daemon/ does. */
async function served(t: TestContext, change: (asset: { sha256: string; size: number }) => void = () => undefined) {
  const work = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-release-"));
  t.after(() => fs.rmSync(work, { recursive: true, force: true }));
  const files: Record<string, Buffer> = {};
  for (const version of ["1.1.0", "1.2.0"]) {
    fs.writeFileSync(path.join(work, "gasho-daemon"), `#!/bin/sh\necho ${version}\n`, { mode: 0o755 });
    const tarball = execFileSync("tar", ["-czf", "-", "-C", work, "gasho-daemon"]);
    const asset = { file: "gasho-daemon.tar.gz", sha256: createHash("sha256").update(tarball).digest("hex"), size: tarball.length };
    change(asset);
    const manifest = Buffer.from(JSON.stringify({ version, platforms: { [platform()]: asset } }));
    files[`/${version}/manifest.json`] = files["/latest.json"] = manifest;
    files[`/${version}/${asset.file}`] = tarball;
  }
  const server = http.createServer((req, res) => {
    const body = files[req.url ?? ""];
    res.writeHead(body ? 200 : 404).end(body);
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  t.after(() => server.close());
  return { releases: `http://127.0.0.1:${(server.address() as AddressInfo).port}`, dir: path.join(work, "out") };
}

test("the latest release of gasho-daemon is taken, or the version asked for", async (t) => {
  const { releases, dir } = await served(t);
  for (const [asked, version] of [[undefined, "1.2.0"], ["1.1.0", "1.1.0"]] as const) {
    const release = await daemonRelease({ releases, dir, version: asked });
    assert.equal(release.version, version);
    assert.equal(execFileSync(release.bin, { encoding: "utf8" }).trim(), version);
  }
  await assert.rejects(daemonRelease({ releases, dir, version: "1.3.0" }), /404/);
  await assert.rejects(daemonRelease({ releases, dir, version: "../1.1.0" }), /not a version/);
});

test("a tarball that is not the release's is not unpacked", async (t) => {
  for (const change of [(a: { sha256: string }) => (a.sha256 = "0".repeat(64)), (a: { size: number }) => a.size++]) {
    const { releases, dir } = await served(t, change);
    await assert.rejects(daemonRelease({ releases, dir }), /is not the release's/);
    assert.equal(fs.existsSync(dir), false);
  }
});
