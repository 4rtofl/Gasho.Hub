// Checks the prototype for the four questions of Gasho.Hub#4, "2. 試作". Build it first (cargo build in this folder),
// then, from the repository's root:
//
//   node spikes/laravel-rust/check.ts
//
// 1. A WebSocket route of plain axum in front of into_router() works, and the Laravel Rust routes still answer.
// 2. Binary frames and messages up to 16 MB go through, both ways.
// 3. A RequestGuard checks the browser's device cookie against a hub.db that the TypeScript gasho-hub wrote.
// 4. Laravel Rust's own `migrate` on that hub.db keeps the two rules of "版の決まり", and the TypeScript gasho-hub still
//    opens the result (tests/hub-db with HUB_DB_DIR).
import assert from "node:assert/strict";
import { execFileSync, spawn, spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { DatabaseSync } from "node:sqlite";
import { test } from "node:test";
import { WebSocket } from "ws";
import { seed, type Manifest } from "../../tests/hub-db/seed.ts";

const ROOT = path.resolve(import.meta.dirname, "..", "..");
const BIN = process.env.SPIKE_BIN ?? path.join(import.meta.dirname, "target", "debug", "gasho-hub-spike");
const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-spike-"));
const db = path.join(dir, "hub.db");
const env = (file: string) => ({ ...process.env, DB_CONNECTION: "sqlite", DATABASE_URL: `sqlite://${file}?mode=rwc` });
/** Runs Laravel Rust's `migrate`, which writes what it did to stderr. */
function migrate(file: string): string {
  const r = spawnSync(BIN, ["migrate", "--force"], { env: env(file), encoding: "utf8" });
  assert.equal(r.status, 0, `migrate failed: ${r.stdout}${r.stderr}`);
  return r.stdout + r.stderr;
}

function read(file: string) {
  const d = new DatabaseSync(file, { readOnly: true });
  try {
    return {
      userVersion: Number((d.prepare("PRAGMA user_version").get() as { user_version: number }).user_version),
      tables: (d.prepare("SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name").all() as { name: string }[]).map((r) => r.name),
      migrations: d.prepare("SELECT migration, batch FROM migrations ORDER BY id").all().map((r) => ({ ...r })),
      counts: Object.fromEntries(
        ["devices", "machines", "events", "notifications", "plugins", "plugin_settings", "plugin_shared", "push_subscriptions", "token_days", "worktree_names", "meta"].map(
          (t) => [t, Number((d.prepare(`SELECT count(*) AS n FROM ${t}`).get() as { n: number }).n)],
        ),
      ),
    };
  } finally {
    d.close();
  }
}

let manifest: Manifest;

test("4. migrate on a hub.db of the TypeScript gasho-hub keeps its rows and user_version, and runs once", () => {
  manifest = seed(db);
  const out = migrate(db);
  assert.match(out, /1 migration ran/);
  const after = read(db);
  assert.equal(after.userVersion, 7);
  assert.deepEqual(after.migrations, [{ migration: "0001_01_01_000000_gasho_schema_7", batch: 1 }]);
  // Again: nothing to run, nothing changed.
  assert.match(migrate(db), /No pending migrations/);
  assert.deepEqual(read(db), after);
  fs.writeFileSync(`${db}.json`, JSON.stringify(manifest));
  // The TypeScript gasho-hub opens what Laravel Rust left.
  const hubDb = path.join(dir, "for-ts");
  fs.mkdirSync(hubDb);
  for (const ext of ["", ".json"]) fs.copyFileSync(db + ext, path.join(hubDb, `seeded.db${ext}`));
  const empty = path.join(hubDb, "empty.db");
  migrate(empty);
  fs.writeFileSync(`${empty}.json`, JSON.stringify({ expect: "opens", userVersion: 7, devices: [], machines: [], events: 0, notifications: [], plugins: [], push: [], tokenDays: {}, meta: {} }));
  execFileSync(process.execPath, ["--test", ...fs.readdirSync(path.join(ROOT, "tests", "hub-db")).filter((f) => f.endsWith(".test.ts")).map((f) => path.join(ROOT, "tests", "hub-db", f))], {
    env: { ...process.env, HUB_DB_DIR: hubDb },
    stdio: "inherit",
  });
});

test("1–3. the server: WebSocket in front of into_router(), 16 MB messages, the device cookie", async (t) => {
  const server = spawn(BIN, ["serve"], { env: { ...env(db), SPIKE_ADDR: "127.0.0.1:0" }, stdio: ["ignore", "pipe", "inherit"] });
  t.after(() => server.kill());
  const address = await new Promise<string>((resolve, reject) => {
    server.stdout.on("data", (b: Buffer) => {
      const m = /listening on (\S+)/.exec(String(b));
      if (m?.[1]) resolve(m[1]);
    });
    server.on("exit", (code) => reject(new Error(`the server ended (${code})`)));
  });

  await t.test("3. the device cookie", async () => {
    const me = (cookie?: string) => fetch(`http://${address}/api/me`, { headers: { accept: "application/json", ...(cookie ? { cookie } : {}) } });
    const live = manifest.devices.find((d) => d.kind === "browser" && !d.revoked);
    const revoked = manifest.devices.find((d) => d.kind === "browser" && d.revoked);
    const machine = manifest.devices.find((d) => d.kind === "machine" && !d.revoked);
    assert.ok(live && revoked && machine);
    const ok = await me(`a=1; b = 2; gasho_device=${live.id}.${live.token}`);
    assert.equal(ok.status, 200);
    assert.deepEqual(await ok.json(), { id: live.id, kind: "browser", name: "iPhone" });
    for (const cookie of [undefined, "gasho_device=nodot", `gasho_device=${live.id}.${live.token}x`, `gasho_device=${revoked.id}.${revoked.token}`, `gasho_device=${machine.id}.${machine.token}`]) {
      assert.equal((await me(cookie)).status, 401, String(cookie));
    }
  });

  await t.test("1–2. WebSocket in front of into_router(): text, binary, and 16 MB", async () => {
    const ws = new WebSocket(`ws://${address}/ws/echo`, { maxPayload: 64 * 1024 * 1024 });
    await new Promise((resolve, reject) => ws.once("open", resolve).once("error", reject));
    const echo = (data: string | Buffer) =>
      new Promise<{ data: Buffer; binary: boolean }>((resolve) => {
        ws.once("message", (d: Buffer, binary: boolean) => resolve({ data: d, binary }));
        ws.send(data, { binary: Buffer.isBuffer(data) });
      });
    const text = await echo("こんにちは");
    assert.equal(text.binary, false);
    assert.equal(String(text.data), "こんにちは");
    const bytes = Buffer.from([0, 1, 2, 255]);
    const binary = await echo(bytes);
    assert.equal(binary.binary, true);
    assert.ok(binary.data.equals(bytes));
    const big = Buffer.alloc(16 * 1024 * 1024, 7);
    const bigBack = await echo(big);
    assert.ok(bigBack.binary && bigBack.data.equals(big), "16 MB binary");
    const bigText = "あ".repeat(Math.floor((16 * 1024 * 1024) / 3));
    const bigTextBack = await echo(bigText);
    assert.ok(!bigTextBack.binary && String(bigTextBack.data) === bigText, "16 MB text");
    ws.close();
    // The Laravel Rust routes still answer next to it, and what neither knows is a 404.
    assert.equal((await fetch(`http://${address}/api/me`, { headers: { accept: "application/json" } })).status, 401);
    assert.equal((await fetch(`http://${address}/nothing-here`)).status, 404);
  });
});

test.after(() => fs.rmSync(dir, { recursive: true, force: true }));
