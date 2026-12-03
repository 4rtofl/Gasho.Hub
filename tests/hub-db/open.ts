// Opens a hub.db with the TypeScript gasho-hub's Store (copied in tests/ts-hub/) and checks it against the manifest that
// seed.ts wrote: the rows are there, the tokens of the devices still verify, user_version did not go down, and the
// Store's own writes (prune, setMeta, a new device) and `check-db` (opening a copy) still work. A file whose min_schema
// is above the TypeScript gasho-hub's schema must be refused, and left as it was.
import assert from "node:assert/strict";
import fs from "node:fs";
import { DatabaseSync } from "node:sqlite";
import { SCHEMA_VERSION, Store } from "../ts-hub/store.ts";
import type { Manifest } from "./seed.ts";

export function userVersion(file: string): number {
  const db = new DatabaseSync(file, { readOnly: true });
  try {
    return Number((db.prepare("PRAGMA user_version").get() as { user_version: number }).user_version);
  } finally {
    db.close();
  }
}

function integrity(file: string): string {
  const db = new DatabaseSync(file, { readOnly: true });
  try {
    return String((db.prepare("PRAGMA integrity_check").get() as { integrity_check: string }).integrity_check);
  } finally {
    db.close();
  }
}

/** What `gasho-hub check-db <copy>` does: the TypeScript gasho-hub opens (and migrates) a copy. */
function checkDb(file: string): void {
  const copy = `${file}.check`;
  for (const ext of ["", "-wal", "-shm"]) if (fs.existsSync(file + ext)) fs.copyFileSync(file + ext, copy + ext);
  try {
    new Store(copy).close();
  } finally {
    for (const ext of ["", "-wal", "-shm"]) fs.rmSync(copy + ext, { force: true });
  }
}

export function checkOpens(file: string, m: Manifest): void {
  const before = userVersion(file);
  assert.ok(before >= 7, `user_version is ${before}: below 7, the TypeScript gasho-hub would drop the machines, events and notifications`);
  assert.ok(before >= m.userVersion, `user_version went down from ${m.userVersion} to ${before}`);
  checkDb(file);

  const s = new Store(file);
  try {
    for (const d of m.devices) {
      const verified = s.verifyDevice(d.id, d.token, d.kind);
      if (d.revoked) assert.equal(verified, undefined, `the revoked ${d.kind} ${d.id} verifies`);
      else assert.ok(verified, `the token of the ${d.kind} ${d.id} does not verify`);
    }
    const live = m.devices.filter((d) => !d.revoked);
    assert.deepEqual(new Set(s.listDevices().filter((d) => !d.revokedAt).map((d) => d.id)), new Set(live.map((d) => d.id)));

    const machines = new Map(s.loadMachines().map((x) => [x.id, x]));
    assert.equal(machines.size, m.machines.length, "machines");
    for (const want of m.machines) {
      const got = machines.get(want.id);
      assert.ok(got, `machine ${want.id}`);
      assert.equal(got.daemonVersion, want.daemonVersion, `daemonVersion of ${want.id}`);
      assert.equal(got.sessions.length, want.sessions, `sessions of ${want.id}`);
      assert.deepEqual(got.worktreeNames, want.worktreeNames, `worktreeNames of ${want.id}`);
    }
    assert.equal(s.recentEvents().length, m.events, "events");
    assert.deepEqual(
      s.recentNotifications().map((n) => ({ id: n.id, read: n.read })).sort((a, b) => a.id.localeCompare(b.id)),
      [...m.notifications].sort((a, b) => a.id.localeCompare(b.id)),
      "notifications",
    );
    for (const p of m.plugins) {
      assert.deepEqual(s.pluginState(p.id), { enabled: p.enabled }, `state of ${p.id}`);
      assert.deepEqual(s.pluginSettings(p.id), p.settings, `settings of ${p.id}`);
      assert.deepEqual(s.pluginShared(p.id), p.shared, `shared values of ${p.id}`);
    }
    assert.deepEqual(s.pushSubscriptions().map((p) => ({ endpoint: p.endpoint, deviceId: p.deviceId })), m.push, "Web Push subscriptions");
    assert.deepEqual(s.tokenDays(), m.tokenDays, "tokens per day");
    for (const [k, v] of Object.entries(m.meta)) assert.equal(s.getMeta(k), v, `meta ${k}`);

    // What the TypeScript gasho-hub writes as it runs.
    s.prune();
    s.setMeta("hub-db-test", "written");
    const { device, token } = s.createDevice("browser", "hub-db test");
    assert.ok(s.verifyDevice(device.id, token, "browser"), "a device made now does not verify");
    s.revokeDevice(device.id);
  } finally {
    s.close();
  }
  assert.ok(userVersion(file) >= before, "the TypeScript gasho-hub lowered user_version");
  assert.equal(integrity(file), "ok");
}

export function checkRefuses(file: string): void {
  const bytes = fs.readFileSync(file);
  assert.throws(() => new Store(file), /schema \d+ 以上の新しい Gasho サーバーでしか開けません/, `the TypeScript gasho-hub (schema ${SCHEMA_VERSION}) opened it`);
  assert.throws(() => checkDb(file), /以上の新しい Gasho サーバー/, "check-db took it");
  assert.ok(fs.readFileSync(file).equals(bytes), "refusing it changed the file");
}

/** Checks a file as its manifest (<file>.json) says. */
export function check(file: string): void {
  const m = JSON.parse(fs.readFileSync(`${file}.json`, "utf8")) as Manifest;
  if (m.expect === "refuses") checkRefuses(file);
  else checkOpens(file, m);
}
