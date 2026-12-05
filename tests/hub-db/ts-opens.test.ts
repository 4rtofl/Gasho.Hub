// Gasho.Hub#4, "hub.db の版を守るテスト（CI）": the TypeScript gasho-hub must still open a hub.db that gasho-hub (1.x)
// has used, so that going back to it keeps the registered devices, plugins and Web Push subscriptions.
//
// The files the tests of gasho-hub leave (go/internal/hubdb; HUB_DB_DIR: each <name>.db with its manifest
// <name>.db.json) are checked; besides, the same is checked on files made here the way Laravel Rust 0.1.5 touches a
// database (as tried by hand on 2026-12-03; gasho-hub 1.0.0 and 1.0.1 were built on it): its `migrations` table,
// tables and columns added, user_version raised, min_schema raised.
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { DatabaseSync } from "node:sqlite";
import { after, describe, test } from "node:test";
import { Store } from "../ts-hub/store.ts";
import { check, checkOpens, checkRefuses } from "./open.ts";
import { emptyManifest, type Manifest, seed } from "./seed.ts";

const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-db-"));
after(() => fs.rmSync(dir, { recursive: true, force: true }));

/** The `migrations` table as Laravel Rust 0.1.5 makes it, with a migration of its own and one no one else knows. */
const LARAVEL_MIGRATIONS = `
  CREATE TABLE IF NOT EXISTS migrations (id INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL, migration VARCHAR NOT NULL, batch INTEGER NOT NULL);
  INSERT INTO migrations (migration, batch) VALUES ('0001_01_01_000000_gasho_schema_7', 1), ('2027_01_01_000000_add_future_table', 2);`;

function touched(name: string, sql: string): { file: string; m: Manifest } {
  const file = path.join(dir, `${name}.db`);
  const m = seed(file);
  const db = new DatabaseSync(file);
  db.exec(sql);
  db.close();
  return { file, m };
}

describe("a hub.db the Laravel Rust gasho-hub touched", () => {
  test("with its migrations table, it opens with everything in it", () => {
    const { file, m } = touched("migrations", LARAVEL_MIGRATIONS);
    checkOpens(file, m);
  });

  test("with a table and a column that may be NULL added, it opens", () => {
    const { file, m } = touched("added", `${LARAVEL_MIGRATIONS}
      CREATE TABLE future_things (id INTEGER PRIMARY KEY, v TEXT);
      ALTER TABLE devices ADD COLUMN future_col TEXT;`);
    checkOpens(file, m);
  });

  test("with user_version raised for what was only added, it opens and keeps the version", () => {
    const { file, m } = touched("raised", `${LARAVEL_MIGRATIONS} CREATE TABLE future_things (id INTEGER PRIMARY KEY); PRAGMA user_version = 8;`);
    checkOpens(file, { ...m, userVersion: 8 });
  });

  test("with min_schema above schema 7, it is refused and left as it is", () => {
    const { file } = touched("min-schema", `${LARAVEL_MIGRATIONS} PRAGMA user_version = 8; INSERT OR REPLACE INTO meta (key, value) VALUES ('min_schema', '8');`);
    checkRefuses(file);
  });

  test("made new by it (the schema 7 tables, user_version 7, no rows), it opens", () => {
    const template = path.join(dir, "template.db");
    new Store(template).close();
    const t = new DatabaseSync(template);
    const ddl = (t.prepare("SELECT sql FROM sqlite_master WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite_%'").all() as { sql: string }[]).map((r) => r.sql);
    t.close();
    const file = path.join(dir, "fresh.db");
    const db = new DatabaseSync(file);
    db.exec(`${ddl.join(";\n")}; ${LARAVEL_MIGRATIONS} PRAGMA user_version = 7;`);
    db.close();
    checkOpens(file, emptyManifest());
  });

  // Why user_version must stay at 7 or above: below 2, the TypeScript gasho-hub takes the file for schema 1 and drops
  // the machines, the events and the notifications without a word.
  test("with user_version left at 0, the check stops it before the TypeScript gasho-hub would lose its machines", () => {
    const { file, m } = touched("version-0", `${LARAVEL_MIGRATIONS} PRAGMA user_version = 0;`);
    assert.throws(() => checkOpens(file, m), /below 7/);
    const s = new Store(file);
    const machines = s.loadMachines().filter((x) => x.lastSeen > 0).length;
    s.close();
    assert.equal(machines, 0, "the TypeScript gasho-hub kept the machines of a user_version 0 file: the rule may be relaxed");
  });
});

// The files gasho-hub's own tests left (go/internal/hubdb).
const fromHub = process.env.HUB_DB_DIR;
describe("the hub.db files gasho-hub's tests left (HUB_DB_DIR)", { skip: !fromHub && "HUB_DB_DIR is not set" }, () => {
  const files = fromHub ? fs.readdirSync(fromHub).filter((f) => f.endsWith(".db") && fs.existsSync(path.join(fromHub, `${f}.json`))) : [];
  test("there are some", () => assert.ok(files.length > 0, `no <name>.db with <name>.db.json in ${fromHub}`));
  for (const f of files) {
    test(f, () => {
      // Checked on a copy: gasho-hub's tests may look at them again.
      const copy = path.join(dir, `hub-${f}`);
      for (const ext of ["", "-wal", "-shm", ".json"]) {
        const from = path.join(fromHub as string, f + ext);
        if (fs.existsSync(from)) fs.copyFileSync(from, copy + ext);
      }
      check(copy);
    });
  }
});
