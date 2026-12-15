// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The Gasho server under test as lib/hub.ts runs it: each of the two gasho-hubs (PARITY_RECORD_BIN and
// PARITY_HUB_BIN, the same one unless set) starts in a folder of its own on a free port, answers /api/health, and
// leaves nothing behind when it is stopped: no process, no port, no folder.
import assert from "node:assert/strict";
import fs from "node:fs";
import net from "node:net";
import path from "node:path";
import { test } from "node:test";
import { Hub, HUB_BIN, RECORD_BIN } from "./hub.ts";

/** Whether a process is there (kill with no signal only asks). */
function alive(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch (e) {
    if ((e as NodeJS.ErrnoException).code === "ESRCH") return false;
    throw e;
  }
}

/** A process and the ones it started, and theirs, as Linux's /proc says them; only `pid` elsewhere. */
function tree(pid: number): number[] {
  const out = [pid];
  for (let i = 0; i < out.length; i++) {
    const tasks = `/proc/${out[i]}/task`;
    if (!fs.existsSync(tasks)) continue;
    for (const t of fs.readdirSync(tasks)) {
      let children = "";
      try {
        children = fs.readFileSync(path.join(tasks, t, "children"), "utf8").trim();
      } catch {
        continue; // the thread ended meanwhile
      }
      if (children) out.push(...children.split(/\s+/).map(Number));
    }
  }
  return out;
}

/** Whether nothing listens on the port: it can be taken again. */
async function free(port: number): Promise<boolean> {
  const s = net.createServer();
  return new Promise((resolve) => {
    s.once("error", () => resolve(false));
    s.listen(port, "127.0.0.1", () => s.close(() => resolve(true)));
  });
}

for (const bin of [...new Set([RECORD_BIN, HUB_BIN])]) {
  test(`${bin}: starts in a folder of its own, answers /api/health, and leaves nothing when stopped`, { timeout: 60_000 }, async () => {
    const hub = await Hub.create({ bin });
    try {
      assert.equal(hub.bin, bin);
      assert.ok(hub.env.HOME?.startsWith(hub.dir), "HOME is in its folder");
      assert.ok(hub.env.GASHO_DB?.startsWith(hub.dir), "hub.db is in its folder");

      const version = hub.cli(["version"]);
      assert.equal(version.code, 0, version.stderr);
      const v = version.stdout.trim();
      assert.notEqual(v, "");

      await hub.start();
      const pid = hub.pid;
      assert.ok(pid, "start runs a process");
      assert.ok(hub.readyMs > 0);
      const res = await fetch(`${hub.url}/api/health`);
      assert.equal(res.status, 200);
      const health = (await res.json()) as { ok?: unknown; version?: unknown };
      assert.equal(health.ok, true);
      assert.equal(health.version, v, "/api/health says the version `version` prints");
      assert.ok(fs.existsSync(hub.env.GASHO_DB ?? ""), "hub.db is made in its folder");

      const processes = tree(pid);
      assert.equal(await hub.stop(), 0, "SIGTERM ends it with 0");
      assert.equal(hub.pid, undefined);
      assert.deepEqual(processes.filter(alive), [], "no process of it is left");
      assert.ok(await free(hub.port), "its port is free again");
      await assert.rejects(fetch(`${hub.url}/api/health`), "nothing answers on its port");

      // It starts again on the same folder and port.
      await hub.start();
      assert.equal((await fetch(`${hub.url}/api/health`)).status, 200);
    } finally {
      await hub.dispose();
    }
    assert.equal(hub.pid, undefined);
    assert.ok(!fs.existsSync(hub.dir), "its folder is removed");
    assert.ok(await free(hub.port), "its port is free again");
  });
}

test("two Gasho servers at once have folders and ports of their own", async () => {
  const [a, b] = await Promise.all([Hub.create({ bin: RECORD_BIN }), Hub.create({ bin: HUB_BIN })]);
  try {
    assert.notEqual(a.dir, b.dir);
    assert.notEqual(a.port, b.port);
    await Promise.all([a.start(), b.start()]);
    for (const h of [a, b]) assert.equal((await fetch(`${h.url}/api/health`)).status, 200);
  } finally {
    await Promise.all([a.dispose(), b.dispose()]);
  }
  assert.ok(!fs.existsSync(a.dir) && !fs.existsSync(b.dir));
});

test("a program that is not there is said before anything is made", async () => {
  await assert.rejects(Hub.create({ bin: "/nonexistent/gasho-hub" }), /\/nonexistent\/gasho-hub is not there/);
});

test("a program that ends while starting is said with what it printed", async () => {
  const hub = await Hub.create({ bin: "/usr/bin/false" });
  try {
    await assert.rejects(hub.start(), /ended with 1 while starting/);
  } finally {
    await hub.dispose();
  }
  assert.ok(!fs.existsSync(hub.dir));
});
