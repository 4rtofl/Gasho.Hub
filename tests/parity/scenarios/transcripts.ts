// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of where a conversation's appends go (docs/transcripts.md, 4rtofl/Gasho.Epic#43): to the pages that show
// the conversation (transcript.watch), and to every page that never said what it shows. From
// go/internal/relay/relay_test.go.
import { setup } from "../lib/fixtures.ts";
import { type Peer, scenario } from "../lib/scenario.ts";

/** Whatever `c` is sent up to the answer to a ping: what the relay has sent it is all there by then. */
const upToNow = async (c: Peer) => {
  c.send({ type: "ping" });
  await c.next("pong");
};

scenario("relay/relay_test.go:1674", "transcript appends go to the pages that show the conversation, and to the older screens", async (s) => {
  const { hub, m, b } = await setup(s);
  const a = await s.client(hub, b, { name: "browser:a", ignore: ["machine"] });
  const d = await s.daemon(hub, m, { version: "1.0.0" });
  const bb = await s.client(hub, b, { name: "browser:b", ignore: ["machine"] });
  const old = await s.client(hub, b, { name: "browser:old", ignore: ["machine"] });
  const watch = (p: Peer, ...sessions: string[]) => p.send({ type: "transcript.watch", sessions: sessions.map((sessionId) => ({ machine: m.id, sessionId })) });
  const added = (sessionId: string) => d.send({ type: "transcript.append", sessionId, entries: [{ uuid: "u", role: "assistant", blocks: [] }] });
  const append = (p: Peer) => p.next("transcript.append");

  // A shows x, B the home screen.
  watch(a, "x");
  watch(bb);
  await upToNow(a);
  await upToNow(bb);
  added("x");
  await append(a);
  await append(old);
  await upToNow(bb);
  // What no page shows reaches the older screen only.
  added("y");
  await append(old);
  await upToNow(a);
  await upToNow(bb);

  // A list that is not one is not taken.
  a.send({ type: "transcript.watch", sessions: "x" });
  a.send({ type: "transcript.watch", sessions: [{ machine: m.id }] });
  await upToNow(a);
  added("x");
  await append(a);
  await append(old);

  // A closed x.
  watch(a);
  await upToNow(a);
  added("x");
  await append(old);
  await upToNow(a);

  // Connected again, as after gasho-hub restarted: everything, until the page says again what it shows.
  a.terminate();
  await a.closed;
  const again = await s.client(hub, b, { name: "browser:again", ignore: ["machine"] });
  added("y");
  await append(again);
  await append(old);
  watch(again, "x");
  await upToNow(again);
  added("y");
  await append(old);
  await upToNow(again);
  added("x");
  await append(again);
});
