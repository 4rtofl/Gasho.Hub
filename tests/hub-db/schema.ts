// Writes the tables and columns of a hub.db as JSON (tests/schema/<version>.json): what test 5 of Gasho.Hub#4
// (go/internal/hubdb) compares the next release's schema with. `migrations` (Laravel's record) and SQLite's own tables
// are left out.
//
//   node tests/hub-db/schema.ts <hub.db> <schema>     prints the JSON (schema: the user_version it was made at)
import { DatabaseSync } from "node:sqlite";

export function schemaOf(file: string): Record<string, { name: string; type: string; notnull: boolean; pk: number }[]> {
  const db = new DatabaseSync(file, { readOnly: true });
  try {
    const tables = (db.prepare("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'migrations' ORDER BY name").all() as { name: string }[]).map((r) => r.name);
    return Object.fromEntries(
      tables.map((t) => [
        t,
        (db.prepare(`PRAGMA table_info(${JSON.stringify(t)})`).all() as { name: string; type: string; notnull: number; pk: number }[]).map((c) => ({
          name: c.name,
          type: c.type,
          notnull: c.notnull === 1,
          pk: c.pk,
        })),
      ]),
    );
  } finally {
    db.close();
  }
}

if (import.meta.main) {
  const [file, schema] = process.argv.slice(2);
  if (!file || !schema) {
    console.error("usage: node tests/hub-db/schema.ts <hub.db> <schema>");
    process.exit(2);
  }
  console.log(JSON.stringify({ schema: Number(schema), tables: schemaOf(file) }, null, 2));
}
