// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the clone palette (docs/clone-palette.md): the repositories a working server's gh can clone, asked of a
// gasho-daemon that says it can and not of an older one, and not recorded as an operation. From
// go/internal/relay/relay_test.go.
import { setup } from "../lib/fixtures.ts";
import { scenario } from "../lib/scenario.ts";

scenario("relay/relay_test.go:1642", "the repositories gh can clone are asked of a working server that can, and not recorded", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "1.52.0" });
  await c.next("machine");

  // An older gasho-daemon, which does not say it can, is not sent it: it would not answer.
  c.send({ type: "repo.cloneable", requestId: "a", machine: m.id });
  await c.next("command.result");
  d.send({ type: "capabilities", canLaunch: true, canListCloneable: true });
  await c.next("machine");

  // Had the first been relayed, it would come first, and its answer would go back as "a".
  c.send({ type: "repo.cloneable", requestId: "b", machine: m.id });
  const relayed = await d.next("repo.cloneable");
  d.send({ type: "command.result", requestId: relayed.requestId, result: { ok: true, cloneable: [{ owner: "4rtofl", name: "Gasho.Web", language: "TypeScript" }] } });
  await c.next("command.result");
  // Only a read: no operation is recorded (the pong is the next thing it is sent).
  c.send({ type: "ping" });
  await c.next("pong");
});
