// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// How a published release is taken for the checks (published.ts): node --test scripts/
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import fs from "node:fs";
import http from "node:http";
import type { AddressInfo } from "node:net";
import os from "node:os";
import path from "node:path";
import { test } from "node:test";
import { platform, put } from "./published.ts";

test("a published release is put as serve-releases.ts serves it, unless its files are not the ones it says", async (t) => {
  const tarball = Buffer.from("the tarball");
  const sha256 = createHash("sha256").update(tarball).digest("hex");
  const release = (version: string, asset: object, script: string) => ({
    [`/${version}/manifest.json`]: JSON.stringify({ version, platforms: { [platform()]: { file: "gasho-web.tar.gz", sha256, size: tarball.length, ...asset } } }),
    [`/${version}/install.sh`]: script,
    [`/${version}/gasho-web.tar.gz`]: tarball,
  });
  const files: Record<string, string | Buffer> = {
    ...release("1.0.0", {}, `SHA="${sha256}"\n`),
    ...release("1.0.1", { sha256: "0".repeat(64) }, `SHA="${sha256}"\n`),
    ...release("1.0.2", {}, `SHA="${"0".repeat(64)}"\n`),
  };
  const server = http.createServer((req, res) => {
    const body = files[req.url ?? ""];
    res.writeHead(body ? 200 : 404).end(body);
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  t.after(() => server.close());
  const out = fs.mkdtempSync(path.join(os.tmpdir(), "published-"));
  t.after(() => fs.rmSync(out, { recursive: true, force: true }));
  const releases = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;

  assert.equal(await put("gasho-web", "1.0.0", out, releases), path.join(out, "1.0.0"));
  assert.deepEqual(fs.readdirSync(path.join(out, "1.0.0")).sort(), ["gasho-web.tar.gz", "install.sh", "manifest.json"]);
  assert.deepEqual(fs.readFileSync(path.join(out, "1.0.0", "gasho-web.tar.gz")), tarball);
  await assert.rejects(put("gasho-web", "1.0.1", out, releases), /is not the release's/);
  await assert.rejects(put("gasho-web", "1.0.2", out, releases), /install\.sh of gasho-web 1\.0\.2 does not have the SHA-256/);
  await assert.rejects(put("gasho-web", "1.0.3", out, releases), /404/);
  assert.deepEqual(fs.readdirSync(out), ["1.0.0"]);
});
