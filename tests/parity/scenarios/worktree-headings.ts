// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the headings of the worktrees and the heading each worktree is in (docs/worktree-headings.md,
// 4rtofl/Gasho.Hub#99): kept in hub.db and told to every browser; and what the plugin Worktree Status writes, moved to
// them until they are changed. From go/internal/relay/headings_test.go. Left out: TestNoWorktreeIsForgottenPast300 (R:
// 320 worktrees, each told to every browser with the whole machine, would make a recording of tens of thousands of
// entries).
import fs from "node:fs";
import path from "node:path";
import { setup } from "../lib/fixtures.ts";
import { type Peer, scenario } from "../lib/scenario.ts";

const serverResult = (c: Peer, requestId: string) => c.next((m) => m.type === "server.result" && m.requestId === requestId);
/** The machine told offline: the close of its gasho-daemon heard by the Gasho server. */
const offline = (c: Peer) => c.next((m) => m.type === "machine" && (m.machine as { connected?: boolean }).connected === false);

scenario("relay/headings_test.go:57", "the headings of the worktrees are told to every browser and kept over a restart", async (s) => {
  const { hub, m, b } = await setup(s);
  const pc = await s.client(hub, b, { name: "browser:pc" });
  const d = await s.daemon(hub, m, { version: "1.24.0" });
  await pc.next("machine");
  const phone = await s.client(hub, b, { name: "browser:phone" });

  // A heading added comes last, with an id of its own.
  pc.send({ type: "heading.add", requestId: "a", title: "  完了  " });
  const added = String(((await serverResult(pc, "a")).result as { headingId?: string }).headingId);
  await phone.next("server");

  // Renamed, the heading keeps its id; moved up, it changes places with the one before it. Moved past the end,
  // nothing changes.
  pc.send({ type: "heading.rename", requestId: "b", id: "in-review", title: "レビュー中" });
  pc.send({ type: "heading.move", requestId: "c", id: added, delta: -1 });
  pc.send({ type: "heading.move", requestId: "d", id: "in-progress", delta: -1 });
  for (const rid of ["b", "c", "d"]) await serverResult(pc, rid);

  // A worktree put in a heading is told with its working server, to every browser.
  pc.send({ type: "worktree.place", requestId: "e", machine: m.id, path: "/w/a", heading: added });
  pc.send({ type: "worktree.place", requestId: "f", machine: m.id, path: "/w/b", heading: "in-progress" });
  for (const rid of ["e", "f"]) await serverResult(pc, rid);

  // What cannot be done changes nothing, and says why.
  const wrong: [string, object][] = [
    ["g", { type: "heading.add", title: " " }],
    ["h", { type: "heading.add", title: "改\n行" }],
    ["i", { type: "heading.rename", id: "none", title: "x" }],
    ["j", { type: "heading.move", id: added, delta: 2 }],
    ["k", { type: "heading.remove", id: "none" }],
    ["l", { type: "worktree.place", machine: m.id, path: "/w/a", heading: "none" }],
    ["m", { type: "worktree.place", machine: "none", path: "/w/a", heading: added }],
    ["n", { type: "worktree.place", machine: m.id, path: "w/a", heading: added }],
  ];
  for (const [rid, msg] of wrong) {
    pc.send({ ...msg, requestId: rid });
    await serverResult(pc, rid);
  }
  await s.settle();
  d.close();
  await d.closed;
  // The browsers hear that the working server went offline before the Gasho server restarts.
  for (const c of [pc, phone]) await offline(c);

  await hub.restart();
  await s.client(hub, b, { name: "browser:after-restart" });
});

scenario("relay/headings_test.go:147", "a worktree of a heading removed is in none, and none is kept as none", async (s) => {
  const { hub, m, b } = await setup(s);
  const pc = await s.client(hub, b, { name: "browser:pc" });
  const d = await s.daemon(hub, m, { version: "1.24.0" });
  await pc.next("machine");
  const phone = await s.client(hub, b, { name: "browser:phone" });
  for (const [path, into] of [["/w/a", "in-progress"], ["/w/b", "in-progress"], ["/w/c", "in-review"]]) {
    pc.send({ type: "worktree.place", requestId: path, machine: m.id, path, heading: into });
    await serverResult(pc, String(path));
  }
  pc.send({ type: "worktree.place", requestId: "out", machine: m.id, path: "/w/b", heading: null });
  await serverResult(pc, "out");

  pc.send({ type: "heading.remove", requestId: "r", id: "in-progress" });
  await serverResult(pc, "r");
  pc.send({ type: "heading.remove", requestId: "s", id: "in-review" });
  await serverResult(pc, "s");
  await phone.next((x) => x.type === "machine" && !(x.machine as { worktreeHeadings?: object }).worktreeHeadings);
  await s.settle();
  d.close();
  await d.closed;
  for (const c of [pc, phone]) await offline(c);

  // None is kept as none, not taken for never changed.
  await hub.restart();
  await s.client(hub, b, { name: "browser:after-restart" });
});

scenario("relay/headings_test.go:229", "what the plugin Worktree Status writes is moved to the headings until they are changed", async (s) => {
  const hub = await s.hub({ start: false });
  const folder = path.join(hub.dir, "plugins", "worktree-status");
  fs.mkdirSync(folder, { recursive: true });
  fs.writeFileSync(path.join(folder, "web.js"), "export default {}");
  fs.writeFileSync(path.join(folder, "gasho-plugin.json"), JSON.stringify({ id: "worktree-status", name: "Worktree Status", version: "1.0.0", api: "1.9", web: { js: "web.js" } }));
  await hub.start();
  const m = await s.machine(hub, "ubuntu");
  const b = await s.browser(hub, "iPhone");
  const pc = await s.client(hub, b, { name: "browser:pc" });
  await s.daemon(hub, m, { version: "1.24.0" });
  await pc.next("machine");
  const phone = await s.client(hub, b, { name: "browser:phone" });
  const shared = async (rid: string, key: string, value: unknown) => {
    pc.send({ type: "plugin.shared", requestId: rid, plugin: "worktree-status", key, value });
    await pc.next((x) => x.type === "plugin.result" && x.requestId === rid);
  };
  const placedKey = `${m.id}\u001f/w/a`;
  await shared("a", "headings", [{ id: "in-progress", title: "進行中" }, { id: "h-x", title: "完了" }]);
  await phone.next("server");
  await shared("b", "placed", { [placedKey]: "h-x" });
  await phone.next("machine");
  // The plugin reads its own values back, as before.
  await s.client(hub, b, { name: "browser:later" });

  // Changed here, the plugin's values are its own from then on.
  pc.send({ type: "heading.rename", requestId: "c", id: "h-x", title: "済み" });
  await serverResult(pc, "c");
  await shared("d", "placed", {});
  await shared("e", "headings", []);
  await s.client(hub, b, { name: "browser:last" });
});
