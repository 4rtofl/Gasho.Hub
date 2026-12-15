// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the staging stage (docs/staging.md, 4rtofl/Gasho.Epic#614): with GASHO_STAGING=1, GET /staging/idle
// tells when a person last did something on a screen, and how many sessions an agent is taking a turn in; without it,
// there is no such path. From go/internal/relay/staging_test.go and go/internal/serve/staging_test.go.
import { setup } from "../lib/fixtures.ts";
import type { Hub } from "../lib/hub.ts";
import { type Peer, type Scene, scenario } from "../lib/scenario.ts";

const upToNow = async (c: Peer) => {
  c.send({ type: "ping" });
  await c.next("pong");
};

/** GET /staging/idle, recorded; its lastUserInputAt as milliseconds (0 for null). */
async function idle(s: Scene, hub: Hub): Promise<number> {
  const r = await s.http(hub, "GET", "/staging/idle");
  const at = (r.body as { lastUserInputAt?: string | null }).lastUserInputAt;
  return at ? Date.parse(at) : 0;
}

scenario("relay/staging_test.go:24", "the staging stage is told when a person last did something, and how many sessions are at work", async (s) => {
  const { hub, m, b } = await setup(s, { env: { GASHO_STAGING: "1" } });
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "1.10.0" });
  await c.next("machine");
  await idle(s, hub);

  // What a page sends by itself: not a person.
  for (const msg of [
    { type: "presence", visible: true },
    { type: "features", features: ["machine.sessions"] },
    { type: "transcript.watch", sessions: [{ machine: m.id, sessionId: "s1" }] },
    { type: "machine.get", machine: m.id },
    { type: "token.days.get" },
    { type: "notification.read", ids: [] },
    { type: "plugin.catalog.get" },
    { type: "session.history", requestId: "h", machine: m.id },
  ]) c.send(msg);
  await upToNow(c);
  await idle(s, hub);

  // Busy sessions count; one waiting for an answer, or idle, does not.
  d.send({
    type: "sessions",
    sessions: ["busy", "waiting", "idle", "busy"].map((status, i) => ({ sessionId: `s${i + 1}`, cwd: "/x", status, managed: true })),
  });
  await c.next("machine.sessions");
  await idle(s, hub);

  // A message sent to a session is a person's; it stays as it was while the page goes on by itself.
  const before = Date.now();
  c.send({ type: "session.input", requestId: "c", machine: m.id, sessionId: "s3", text: "直して" });
  await d.next("session.input");
  const at = await idle(s, hub);
  s.fact("a person's, now", at >= before - 1 && at <= Date.now());
  c.send({ type: "presence", visible: true });
  await upToNow(c);
  s.fact("the page does not move it", (await idle(s, hub)) === at);

  // The sessions of a working server gone are not at work here.
  d.close();
  await c.next((x) => x.type === "machine" && (x.machine as { connected?: boolean }).connected === false);
  await idle(s, hub);
  await s.http(hub, "HEAD", "/staging/idle");
});

scenario("serve/staging_test.go:29", "/staging/idle is there only in the staging stage: null before anyone did something, and GET and HEAD only", async (s) => {
  const on = await s.hub({ env: { GASHO_STAGING: "1" } });
  await s.http(on, "GET", "/staging/idle");
  await s.http(on, "POST", "/staging/idle");
  await s.http(on, "GET", "/staging/other");
  // GASHO_STAGING other than 1 is off.
  for (const env of [{}, { GASHO_STAGING: "true" }]) {
    const off = await s.hub({ env });
    await s.http(off, "GET", "/staging/idle");
  }
});
