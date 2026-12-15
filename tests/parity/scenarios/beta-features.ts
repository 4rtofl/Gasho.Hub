// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the Beta features (docs/beta-features.md, 4rtofl/Gasho.Hub#118): their On/Off, kept in hub.db and told
// to every page and gasho-daemon that says what it is; none enabled on Stable. From go/internal/relay/beta_test.go, with
// the list this Gasho server is built with (go/internal/beta/features.json at the COMMIT) in place of the tests' own:
// sidebar-items needs the screen only (as web-only does there), unified-accounts the screen and gasho-daemon (as both
// does), and both are On by default. When that list changes, these recordings change with it.
import path from "node:path";
import { DatabaseSync } from "node:sqlite";
import { setup } from "../lib/fixtures.ts";
import type { Hub } from "../lib/hub.ts";
import { type Browser, type Peer, type Scene, scenario } from "../lib/scenario.ts";

const WEB_ONLY = "sidebar-items";
const BOTH = "unified-accounts";
const serverResult = (c: Peer, requestId: string) => c.next((m) => m.type === "server.result" && m.requestId === requestId);

/** A page that says what it is: the screen of `web`, which knows both features. */
async function page(s: Scene, hub: Hub, b: Browser, name: string, web = "1.89.0"): Promise<Peer> {
  const p = await s.client(hub, b, { name, ignore: ["machine", "machine.sessions"] });
  p.send({ type: "features", features: ["machine.sessions"], web, beta: [WEB_ONLY, BOTH] });
  await p.next("beta");
  return p;
}

/** What hub.db keeps of the choices. */
function choices(hub: Hub): unknown {
  const db = new DatabaseSync(path.join(hub.dir, "hub.db"), { readOnly: true });
  try {
    return db.prepare("SELECT id, choice FROM beta_features ORDER BY id").all();
  } finally {
    db.close();
  }
}

scenario("relay/beta_test.go:72", "the Beta features are chosen, kept, and told to every page and gasho-daemon that says what it is", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "1.89.0" });
  // A page that says what it is is told the Beta features; the gasho-daemon has not said it knows the one it needs.
  const pc = await page(s, hub, b, "browser:pc");

  // Once it says it does, the page is told again, and the gasho-daemon is told what is enabled (the screen left out).
  d.send({ type: "capabilities", betaFeatures: [BOTH, "Not an id"] });
  await d.next("beta");
  await pc.next("beta");

  // Turned Off from one page, every page and the gasho-daemon are told, then the page is answered.
  const phone = await page(s, hub, b, "browser:phone");
  pc.send({ type: "beta.set", requestId: "a", id: BOTH, on: false });
  await serverResult(pc, "a");
  await phone.next("beta");
  await d.next("beta");
  pc.send({ type: "beta.set", requestId: "b", id: WEB_ONLY, on: false });
  await serverResult(pc, "b");
  await phone.next("beta");
  pc.send({ type: "beta.set", requestId: "a2", id: BOTH, on: true });
  await serverResult(pc, "a2");
  await d.next("beta");

  // On Stable, no Beta feature is enabled, and each keeps its choice; back on Beta, each follows it again.
  pc.send({ type: "server.channel.set", requestId: "s", channel: "stable" });
  await serverResult(pc, "s");
  await d.next("beta");
  pc.send({ type: "server.channel.set", requestId: "t", channel: "beta" });
  await serverResult(pc, "t");
  await d.next("beta");

  // What cannot be chosen is refused, and changes nothing.
  for (const [rid, msg] of [["c", { id: "gone", on: true }], ["d", { id: BOTH, on: "yes" }], ["e", { id: BOTH }]] as const) {
    pc.send({ type: "beta.set", requestId: rid, ...msg });
    await serverResult(pc, rid);
  }
  pc.send({ type: "ping" });
  await pc.next("pong");

  // A page too old for a feature does not have it enabled; told why.
  await page(s, hub, b, "browser:old", "1.88.0");
  // The gasho-daemon gone, the feature that needs one is not enabled.
  d.terminate();
  await phone.next("beta");
  await s.settle();

  // Kept over a restart, the choices of ids the list does not have too.
  await hub.stop();
  const db = new DatabaseSync(path.join(hub.dir, "hub.db"));
  db.prepare("INSERT INTO beta_features (id, choice) VALUES ('gone', 1)").run();
  db.close();
  await hub.start();
  await page(s, hub, b, "browser:after-restart");
  s.fact("choices", choices(hub));
});

scenario("relay/beta_test.go:198", "a Beta feature goes back to its default, and the choice is forgotten", async (s) => {
  const { hub, b } = await setup(s);
  const pc = await page(s, hub, b, "browser:pc");
  const phone = await page(s, hub, b, "browser:phone");
  pc.send({ type: "beta.set", requestId: "a", id: WEB_ONLY, on: false });
  await serverResult(pc, "a");
  await phone.next("beta");
  pc.send({ type: "beta.set", requestId: "b", id: WEB_ONLY, on: null });
  await serverResult(pc, "b");
  await phone.next("beta");
  s.fact("choices", choices(hub));
});

scenario("relay/beta_test.go:232", "a page or a gasho-daemon that does not say what it is is sent no beta message; the snapshot has it all the same", async (s) => {
  const { hub, m, b } = await setup(s);
  const pc = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "1.89.0" });
  // The machine its hello made, then the one its capabilities make: beta.set waits for both, as it comes on another
  // connection than the capabilities, and the Gasho server may take the two in either order.
  await pc.next("machine");
  pc.send({ type: "features", features: ["machine.sessions"] });
  d.send({ type: "capabilities" });
  await pc.next("machine");
  pc.send({ type: "beta.set", requestId: "a", id: BOTH, on: true });
  await serverResult(pc, "a");
  // What the gasho-daemon was sent before the answer to a message of its own holds no beta.
  d.send({ type: "worktree.name", requestId: "z", path: "/w/a", name: "a" });
  await d.next("worktree.name.result");
});

scenario("relay/beta_test.go:253", "a choice of a feature taken out of the list is ignored, and left in hub.db as it is", async (s) => {
  const hub = await s.hub({ start: false });
  // hub.db, made as the Gasho server makes it, with the On of hello (not in the list).
  s.cli(hub, ["devices"]);
  const db = new DatabaseSync(path.join(hub.dir, "hub.db"));
  db.prepare("INSERT INTO beta_features (id, choice) VALUES ('hello', 1)").run();
  db.close();
  await hub.start();
  const m = await s.machine(hub, "ubuntu");
  const b = await s.browser(hub, "iPhone");
  const pc = await s.client(hub, b, { ignore: ["machine", "machine.sessions"] });
  const d = await s.daemon(hub, m, { version: "1.89.0" });
  pc.send({ type: "features", features: ["machine.sessions"], web: "1.89.0", beta: ["hello"] });
  await pc.next("beta");
  d.send({ type: "capabilities", betaFeatures: ["hello"] });
  await d.next("beta");
  for (const [rid, on] of [["a", false], ["b", null]] as const) {
    pc.send({ type: "beta.set", requestId: rid, id: "hello", on });
    await serverResult(pc, rid);
  }
  pc.send({ type: "ping" });
  await pc.next("pong");
  s.fact("choices", choices(hub));
});
