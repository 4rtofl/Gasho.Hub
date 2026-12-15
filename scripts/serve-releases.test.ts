// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The local stand-in for gasho.4rtofl.org/hub/ (serve-releases.ts) and the version next-release.ts builds:
// node --test scripts/
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, test } from "node:test";
import { nextVersion } from "./next-release.ts";
import { withVersion } from "./version.ts";
import { route, serve } from "./serve-releases.ts";

const dir = fs.mkdtempSync(path.join(os.tmpdir(), "serve-releases-"));
after(() => fs.rmSync(dir, { recursive: true, force: true }));
for (const v of ["1.0.1", "1.0.2"]) {
  fs.mkdirSync(path.join(dir, v));
  fs.writeFileSync(path.join(dir, v, "manifest.json"), `{"version":"${v}"}\n`);
  fs.writeFileSync(path.join(dir, v, "install.sh"), `VERSION="${v}"\n`);
  fs.writeFileSync(path.join(dir, v, "gasho-hub-linux-x64.tar.gz"), `tarball ${v}`);
}

test("each path is answered as gasho.4rtofl.org/hub/ answers it, the tarballs through two redirects", () => {
  const o = { dir };
  assert.deepEqual(route(o, "/hub/1.0.1/manifest.json"), { file: path.join(dir, "1.0.1", "manifest.json") });
  assert.deepEqual(route(o, "/hub/1.0.2/install.sh"), { file: path.join(dir, "1.0.2", "install.sh") });
  assert.deepEqual(route(o, "/hub/1.0.1/gasho-hub-linux-x64.tar.gz"), { redirect: "/github/1.0.1/gasho-hub-linux-x64.tar.gz" });
  assert.deepEqual(route(o, "/github/1.0.1/gasho-hub-linux-x64.tar.gz"), { redirect: "/assets/1.0.1/gasho-hub-linux-x64.tar.gz" });
  assert.deepEqual(route(o, "/assets/1.0.1/gasho-hub-linux-x64.tar.gz"), { file: path.join(dir, "1.0.1", "gasho-hub-linux-x64.tar.gz") });
  // Pre-releases only: no latest.
  assert.deepEqual(route(o, "/hub/latest.json"), { status: 404 });
  assert.deepEqual(route(o, "/hub/install.sh"), { status: 404 });
  const latest = { dir, latest: "1.0.2" };
  assert.deepEqual(route(latest, "/hub/latest.json"), { file: path.join(dir, "1.0.2", "manifest.json") });
  assert.deepEqual(route(latest, "/hub/install.sh"), { file: path.join(dir, "1.0.2", "install.sh") });
  for (const missing of ["/hub/1.0.3/manifest.json", "/hub/1.0.1/nothing", "/hub/1.0.1/../../etc/passwd", "/hub/..%2f/x", "/", "/hub/1.0.1"]) {
    assert.deepEqual(route(o, missing), { status: 404 }, missing);
  }
});

test("it serves over HTTP, and the redirects lead to the bytes", async () => {
  const server = await serve({ dir, latest: "1.0.2" }, 0, "127.0.0.1");
  try {
    const at = server.address();
    assert.ok(at && typeof at === "object");
    const base = `http://127.0.0.1:${at.port}/hub`;
    const tarball = await fetch(`${base}/1.0.2/gasho-hub-linux-x64.tar.gz`);
    assert.equal(tarball.status, 200);
    assert.equal(tarball.redirected, true);
    assert.equal(await tarball.text(), "tarball 1.0.2");
    assert.deepEqual(await (await fetch(`${base}/latest.json`)).json(), { version: "1.0.2" });
    assert.equal((await fetch(`${base}/1.0.9/manifest.json`)).status, 404);
  } finally {
    server.close();
  }
});

test("next-release.ts builds the version after this one unless told another", () => {
  assert.equal(nextVersion("1.0.1"), "1.0.2");
  assert.equal(nextVersion("1.9.9"), "1.9.10");
  const go = 'x\nvar Version = "1.0.1"\ny\n';
  assert.equal(withVersion(go, "1.0.2"), 'x\nvar Version = "1.0.2"\ny\n');
  assert.throws(() => withVersion("nothing", "1.0.2"), /is not in go\/internal\/version\/version.go/);
});

test("gasho-web's releases are served under /web/, its latest the newest one unless told another", () => {
  const web = fs.mkdtempSync(path.join(os.tmpdir(), "serve-releases-web-"));
  after(() => fs.rmSync(web, { recursive: true, force: true }));
  for (const v of ["0.9.0", "0.10.0"]) {
    fs.mkdirSync(path.join(web, v));
    fs.writeFileSync(path.join(web, v, "manifest.json"), `{"version":"${v}"}\n`);
    fs.writeFileSync(path.join(web, v, "install.sh"), `VERSION="${v}"\n`);
    fs.writeFileSync(path.join(web, v, "gasho-web-linux-x64.tar.gz"), `tarball ${v}`);
  }
  const o = { dir, web };
  assert.deepEqual(route(o, "/web/latest.json"), { file: path.join(web, "0.10.0", "manifest.json") });
  assert.deepEqual(route(o, "/web/install.sh"), { file: path.join(web, "0.10.0", "install.sh") });
  assert.deepEqual(route(o, "/web/0.9.0/gasho-web-linux-x64.tar.gz"), { file: path.join(web, "0.9.0", "gasho-web-linux-x64.tar.gz") });
  assert.deepEqual(route({ ...o, webLatest: "0.9.0" }, "/web/latest.json"), { file: path.join(web, "0.9.0", "manifest.json") });
  assert.deepEqual(route(o, "/web/1.0.0/manifest.json"), { status: 404 });
  assert.deepEqual(route(o, "/web/0.9.0/../x"), { status: 404 });
  // Without --web, nothing is there.
  assert.deepEqual(route({ dir }, "/web/latest.json"), { status: 404 });
});
