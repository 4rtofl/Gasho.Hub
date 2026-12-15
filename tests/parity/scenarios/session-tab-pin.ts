// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the pinned tabs of sessions (the Beta feature session-tab-pin, docs/session-tab-pin.md): a session's
// pinned reaches the browsers as gasho-daemon tells it, and pinning is relayed to a gasho-daemon that says it can, and
// recorded with the session's name. From go/internal/relay/relay_test.go.
import { result, setup } from "../lib/fixtures.ts";
import { scenario } from "../lib/scenario.ts";

scenario("relay/relay_test.go:1698", "pinning a session is relayed", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "1.90.0" });
  await c.next("machine");
  d.send({ type: "sessions", sessions: [{ sessionId: "s1", cwd: "/x", status: "idle", managed: true, name: "指示", pinned: true }] });
  await c.next("machine");

  // An older gasho-daemon, which does not say it can, is not sent it: it would not answer.
  const pin = { type: "session.pin", requestId: "a", machine: m.id, sessionId: "s1", pinned: false };
  c.send(pin);
  await result(c, "a");
  d.send({ type: "capabilities", canLaunch: true, canPinSessions: true });
  await c.next("machine");
  c.send({ ...pin, requestId: "b" });
  const relayed = await d.next("session.pin");
  d.send({ type: "command.result", requestId: relayed.requestId, result: { ok: true } });
  await result(c, "b");

  // What is wrong is answered without being relayed.
  c.send({ type: "session.pin", requestId: "c", machine: m.id, sessionId: "s1", pinned: "true" });
  await result(c, "c");
  c.send({ type: "session.pin", requestId: "d", machine: m.id, pinned: true });
  await result(c, "d");
});
