// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the sessions of a working server (docs/sessions.md, 4rtofl/Gasho.Epic#42 and #220): the sessions that
// changed, told to the browsers that take them (machine.sessions) with a sequence number, and the work of a session
// at work (when it started, and the tokens it had written then). From go/internal/relay/relay_test.go.
import path from "node:path";
import { DatabaseSync } from "node:sqlite";
import { setup } from "../lib/fixtures.ts";
import type { Hub } from "../lib/hub.ts";
import { type Peer, scenario } from "../lib/scenario.ts";

/** What hub.db keeps of the machine's sessions. */
function kept(hub: Hub, machine: string): unknown {
  const db = new DatabaseSync(path.join(hub.dir, "hub.db"), { readOnly: true });
  try {
    const row = db.prepare("SELECT sessions FROM machines WHERE id = ?").get(machine) as { sessions?: string } | undefined;
    return row?.sessions ? JSON.parse(row.sessions) : null;
  } finally {
    db.close();
  }
}

/** Whatever `c` is sent up to the answer to a ping: what the relay has sent it is all there by then. */
const upToNow = async (c: Peer) => {
  c.send({ type: "ping" });
  await c.next("pong");
};

scenario("relay/relay_test.go:1448", "browsers that take them are told only the sessions that changed, numbered; hub.db is not written for tokens alone", async (s) => {
  const { hub, m, b } = await setup(s);
  const whole = await s.client(hub, b, { name: "browser:whole" });
  const d = await s.daemon(hub, m, { version: "1.10.0" });
  await whole.next("machine");
  const c = await s.client(hub, b, { name: "browser:differ" });
  c.send({ type: "features", features: ["machine.sessions", "later"] });
  await upToNow(c);
  const session = (id: string, status: string, tokens: number) => ({ sessionId: id, cwd: "/x", status, tokens: { input: tokens }, tokenHours: [[0, { input: tokens }]] });
  const told = async (...sessions: object[]) => {
    d.send({ type: "sessions", sessions });
    await c.next("machine.sessions");
    await whole.next("machine");
  };

  await told(session("s1", "busy", 1), session("s2", "idle", 5));
  s.fact("kept", kept(hub, m.id));
  // Only the tokens: the session that changed, and nothing written.
  await told(session("s1", "busy", 2), session("s2", "idle", 5));
  s.fact("kept for tokens alone", kept(hub, m.id));
  // The same list again is no change; a state, and a session gone, are written at once with the latest tokens.
  d.send({ type: "sessions", sessions: [session("s1", "busy", 2), session("s2", "idle", 5)] });
  await told(session("s1", "idle", 3));
  s.fact("kept for a state", kept(hub, m.id));
  // A list in another order is told by its ids alone.
  await told(session("s2", "idle", 5), session("s1", "idle", 3));
  await told(session("s1", "idle", 3), session("s2", "idle", 5));

  // Asked for again (a browser that missed one), the whole machine; a page that connects later gets it in its snapshot.
  c.send({ type: "machine.get", machine: m.id });
  await c.next("machine");
  await s.client(hub, b, { name: "browser:later" });
});

scenario("relay/relay_test.go:1742", "a session at work is told when its work started and its tokens then, through waiting and a restart, until it ends", async (s) => {
  const hub = await s.hub();
  const m = await s.machine(hub, "ubuntu");
  const b = await s.browser(hub, "iPhone");
  let c!: Peer;
  let d!: Peer;
  let round = 0;
  const connect = async () => {
    round += 1;
    c = await s.client(hub, b, { name: `browser:${round}` });
    d = await s.daemon(hub, m, { name: `daemon:${round}`, version: "1.10.0" });
    await c.next("machine");
  };
  await connect();
  const session = (id: string, status: string, output?: number, agent?: string) => ({
    sessionId: id, cwd: "/x", status,
    ...(output === undefined ? {} : { tokens: { input: 1, output, cacheWrite: 0, cacheRead: 0 } }),
    ...(agent ? { agent } : {}),
  });
  type Work = { startedAt?: number; outputTokens?: number } | undefined;
  const workOf = (machine: Record<string, unknown>) =>
    Object.fromEntries((machine.sessions as { sessionId: string; work?: Work }[]).map((x) => [x.sessionId, x.work]));
  const send = async (...sessions: object[]) => {
    d.send({ type: "sessions", sessions });
    return workOf((await c.next("machine")).machine as Record<string, unknown>);
  };
  const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

  // Out of work: no work. Into it: from now, with the tokens written so far; without tokens (Claude Code's not
  // counted yet) none, and Codex's (none reported yet) from none.
  await send(session("s1", "idle", 100), session("s2", "idle"), session("s3", "idle", undefined, "codex"));
  const before = Date.now();
  let work = await send(session("s1", "busy", 100), session("s2", "busy"), session("s3", "busy", undefined, "codex"));
  const started = work.s1?.startedAt;
  s.fact("started from now", typeof started === "number" && started >= before);

  // The tokens and the waiting are the same work; tokens that come later are not its count's start. A browser that
  // connects then is told the same.
  await sleep(5);
  await send(session("s1", "busy", 180), session("s2", "busy", 20), session("s3", "busy", 7, "codex"));
  work = await send(session("s1", "waiting", 200), session("s2", "busy", 30), session("s3", "busy", 9, "codex"));
  s.fact("the same work while waiting", work.s1?.startedAt === started);
  const later = await s.client(hub, b, { name: "browser:later" });
  // Closed, its closing handshake done, before the restart: the restart would otherwise end it on the way (1006, not
  // 1005).
  later.close();
  await later.closed;

  // Through a restart of gasho-hub, from the list kept in hub.db, and on as the working server tells it again.
  await hub.restart();
  await connect();
  work = await send(session("s1", "busy", 250), session("s2", "idle", 40), session("s3", "busy", 12, "codex"));
  s.fact("the same work after a restart", work.s1?.startedAt === started);

  // Its end takes it away; the next work starts anew.
  await send(session("s1", "idle", 260), session("s2", "busy", 40), session("s3", "busy", 12, "codex"));
  await sleep(5);
  work = await send(session("s1", "busy", 260), session("s2", "busy", 40), session("s3", "busy", 12, "codex"));
  s.fact("the next work starts anew", typeof work.s1?.startedAt === "number" && work.s1.startedAt !== started);
});
