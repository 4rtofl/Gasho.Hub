// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the terminal (docs/terminal.md, 4rtofl/Gasho.Epic#84), from go/internal/relay/terminal_test.go: a shell
// of a session's folder, opened from a plugin's screen, relayed between the browser that opened it and gasho-daemon
// only. Left out: TestATerminalsOutputHoldsUpNothingElse (R: what is dropped for a browser that reads slowly depends
// on how fast it reads), and the 15 s a terminal.open waits for its answer (R).
import fs from "node:fs";
import path from "node:path";
import { DatabaseSync } from "node:sqlite";
import type { Hub } from "../lib/hub.ts";
import { type Peer, type Scene, scenario } from "../lib/scenario.ts";

/** The two plugins of terminal_test.go: shell, with the permission terminal (API 1.22), and plain, without it. */
function writePlugins(hub: Hub): void {
  for (const [id, extra] of [["shell", { permissions: ["terminal"] }], ["plain", {}]] as const) {
    const folder = path.join(hub.dir, "plugins", id);
    fs.mkdirSync(folder, { recursive: true });
    fs.writeFileSync(path.join(folder, "web.js"), "export default {}");
    const name = id[0]?.toUpperCase() + id.slice(1);
    fs.writeFileSync(path.join(folder, "gasho-plugin.json"), JSON.stringify({ id, name, version: "1.0.0", api: "1.22", web: { js: "web.js" }, ...extra }));
  }
}

const open = (machine: string, requestId: string, plugin = "shell", size = { cols: 80, rows: 24 }) =>
  ({ type: "terminal.open", requestId, plugin, machine, sessionId: "s1", ...size });

/** Opens a terminal of s1 from `c`, through to the working server: its id. */
async function opened(s: Scene, machine: string, c: Peer, d: Peer, requestId: string): Promise<string> {
  c.send(open(machine, requestId));
  const o = await d.next("terminal.open");
  const id = String(o.terminal);
  d.send({ type: "terminal.opened", terminal: id });
  await c.next((m) => m.type === "terminal.opened" && m.requestId === requestId);
  s.fact(`${requestId} opened`, id);
  return id;
}

/** Whatever `c` is sent up to the answer to a ping: what the relay has sent it is all there by then. */
const upToNow = async (c: Peer) => {
  c.send({ type: "ping" });
  await c.next("pong");
};

scenario("relay/terminal_test.go:105", "terminals go only to the browsers that opened them, and close with their page, plugin or working server", async (s) => {
  const hub = await s.hub({ start: false });
  writePlugins(hub);
  await hub.start();
  const m = await s.machine(hub, "ubuntu");
  const b = await s.browser(hub, "iPhone");
  const a = await s.client(hub, b, { name: "browser:a" });
  const d = await s.daemon(hub, m, { version: "1.0.0" });
  d.send({ type: "sessions", sessions: [{ sessionId: "s1", cwd: "/home/rg/repos/Bobert", status: "idle", managed: true }] });
  await a.next((x) => x.type === "machine" && ((x.machine as { sessions?: unknown[] }).sessions?.length ?? 0) > 0);

  // A gasho-daemon that does not say it has terminals is to be updated.
  a.send(open(m.id, "old"));
  await a.next("terminal.opened");
  d.send({ type: "capabilities", canLaunch: true, canTerminal: true });
  await a.next((x) => x.type === "machine" && (x.machine as { canTerminal?: boolean }).canTerminal === true);
  // A plugin without the permission terminal, or none, cannot open one; nor can a size out of range.
  for (const [rid, plugin] of [["plain", "plain"], ["none", "nope"]] as const) {
    a.send(open(m.id, rid, plugin));
    await a.next("terminal.opened");
  }
  a.send(open(m.id, "big", "shell", { cols: 80, rows: 1000 }));
  await a.next("terminal.opened");

  // Opened: recorded, and relayed with an id of the relay's; two browsers have one each, a third none.
  const bb = await s.client(hub, b, { name: "browser:b" });
  const cc = await s.client(hub, b, { name: "browser:c" });
  const ta = await opened(s, m.id, a, d, "a1");
  const tb = await opened(s, m.id, bb, d, "b1");
  s.fact("one id each", ta !== tb);
  d.send({ type: "terminal.output", terminal: tb, data: "\x1b[2Jb", reset: true });
  d.send({ type: "terminal.output", terminal: ta, data: "\x1b[2Ja", reset: true });
  await a.next("terminal.output");
  await bb.next("terminal.output");
  await upToNow(cc);
  await upToNow(a);

  // Keys and sizes go to the working server from the browser that opened the terminal only; keys are not recorded.
  bb.send({ type: "terminal.input", terminal: ta, data: "not b's" });
  a.send({ type: "terminal.input", terminal: ta, data: "secret-password\r" });
  await d.next("terminal.input");
  bb.send({ type: "terminal.input", terminal: tb, data: "ls\t" });
  await d.next("terminal.input");
  a.send({ type: "terminal.resize", terminal: ta, cols: 0, rows: 24 });
  a.send({ type: "terminal.resize", terminal: ta, cols: 100, rows: 30 });
  await d.next("terminal.resize");
  const db = new DatabaseSync(path.join(hub.dir, "hub.db"), { readOnly: true });
  s.fact("keys recorded", db.prepare("SELECT COUNT(*) AS n FROM events WHERE data LIKE '%secret%' OR data LIKE '%ls\t%'").get());
  db.close();

  // Closed: recorded; the shell goes on, and nothing more comes to the browser.
  a.send({ type: "terminal.close", terminal: ta });
  await d.next("terminal.close");
  d.send({ type: "terminal.output", terminal: ta, data: "late" });
  await upToNow(a);

  // Ended: recorded; gasho-daemon says it exited.
  bb.send({ type: "terminal.end", terminal: tb });
  await d.next("terminal.end");
  d.send({ type: "terminal.exit", terminal: tb, code: 0 });
  await bb.next("terminal.exit");

  // A plugin disabled can open none, and its terminals close.
  await opened(s, m.id, cc, d, "c1");
  a.send({ type: "plugin.enable", requestId: "off", plugin: "shell", enabled: false });
  await cc.next("terminal.exit");
  await d.next("terminal.close");
  cc.send(open(m.id, "c2"));
  await cc.next("terminal.opened");
  a.send({ type: "plugin.enable", requestId: "on", plugin: "shell", enabled: true });
  await a.next((x) => x.type === "plugin.result" && x.requestId === "on");

  // A page that goes closes its terminals; a working server that goes ends them.
  await opened(s, m.id, cc, d, "c3");
  cc.close();
  await d.next("terminal.close");
  await opened(s, m.id, a, d, "a2");
  d.close();
  await a.next("terminal.exit");
});
