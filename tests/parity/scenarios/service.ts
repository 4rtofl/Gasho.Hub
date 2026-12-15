// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios from 4rtofl/Gasho.Legacy's apps/hub/test/service.test.ts (P in Gasho.Hub#4's list of scenes): hub.env, the
// Gasho server's own settings. Left out: 186 (R), 141 (X), and the service's files (I: they come with step 5).
import fs from "node:fs";
import path from "node:path";
import { scenario } from "../lib/scenario.ts";

scenario("service.test.ts:162", "hub.env is read into the environment, a value set in the shell wins, and only a file that is there but unreadable is reported", async (s) => {
  const hub = await s.hub({ start: false });
  const file = path.join(hub.dir, "hub.env");
  // GASHO_DB is set by the test (the shell): the file's is not taken.
  fs.writeFileSync(file, `# the Gasho server's settings\nGASHO_PLUGIN_REPO="o/from-file" # a comment\nexport GASHO_DB=${path.join(hub.dir, "other.db")}\n`);
  Object.assign(hub.env, { GASHO_HUB_ENV: file });
  s.cli(hub, ["devices"]);
  s.fact("the file's GASHO_DB is not taken", fs.existsSync(path.join(hub.dir, "other.db")));
  await hub.start();
  // The catalog (of the file's repository) is read as the Gasho server starts: over before the browser connects.
  await new Promise((r) => setTimeout(r, 500));
  const b = await s.browser(hub);
  const c = await s.client(hub, b);
  c.close();
  await c.closed;
  // A file that is not there says nothing; one that cannot be read says so, and the command goes on.
  s.cli(hub, ["version"], { GASHO_HUB_ENV: path.join(hub.dir, "none.env") });
  s.cli(hub, ["version"], { GASHO_HUB_ENV: hub.dir });
  if (process.getuid?.() !== 0) {
    // Said nothing of either (Node.js takes a file it may not read for one that is not there).
    fs.chmodSync(file, 0);
    s.cli(hub, ["version"]);
    fs.chmodSync(file, 0o644);
  }
  s.cli(hub, ["version"], { GASHO_HUB_ENV: "off" });
});
