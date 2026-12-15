// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the session paging (docs/session-paging.md): the inputs waiting in a session, one taken back
// (session.cancelInput) only on a gasho-daemon that says it can, and the turns of a conversation, asked for with its
// page and sent to the pages that show it. From go/internal/relay/relay_test.go.
import { setup } from "../lib/fixtures.ts";
import { type Peer, scenario } from "../lib/scenario.ts";

/** Whatever `c` is sent up to the answer to a ping: what the relay has sent it is all there by then. */
const upToNow = async (c: Peer) => {
  c.send({ type: "ping" });
  await c.next("pong");
};

scenario("relay/relay_test.go:1571", "the waiting inputs, their cancel and the turns of a conversation are relayed", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "1.51.0" });
  await c.next("machine");
  d.send({ type: "sessions", sessions: [{ sessionId: "s1", cwd: "/x", status: "busy", managed: true, pendingInputs: 1, queuedInputs: [{ id: "r7", text: "/compact", next: true }] }] });
  await c.next("machine");
  const result = (requestId: string) => c.next((x) => x.type === "command.result" && x.requestId === requestId);

  // An older gasho-daemon, which does not say it can, is not sent it.
  const cancel = { type: "session.cancelInput", machine: m.id, sessionId: "s1", inputId: "r7" };
  c.send({ ...cancel, requestId: "a" });
  await result("a");
  d.send({ type: "capabilities", canLaunch: true, canCancelInput: true });
  await c.next("machine");
  c.send({ ...cancel, requestId: "b" });
  const relayed = await d.next("session.cancelInput");
  d.send({ type: "command.result", requestId: relayed.requestId, result: { ok: true } });
  await result("b");

  // The turns are asked for only by a page that wants them, and come back with the page.
  c.send({ type: "transcript.get", machine: m.id, sessionId: "s1", limit: 80 });
  const plain = await d.next("transcript.get");
  d.send({ type: "transcript.page", requestId: plain.requestId, sessionId: "s1", entries: [], start: 0, total: 0 });
  await c.next("transcript.page");
  c.send({ type: "transcript.get", machine: m.id, sessionId: "s1", limit: 80, turns: true });
  const get = await d.next("transcript.get");
  const turn = { index: 0, uuid: "u1", prompt: "直して", title: { text: "直して commit", state: "done", by: "haiku" } };
  d.send({ type: "transcript.page", requestId: get.requestId, sessionId: "s1", entries: [], start: 0, total: 0, turns: [turn] });
  await c.next("transcript.page");

  // A turn goes where the conversation's appends go: to the pages that show it. One without its turn is not relayed.
  const other = await s.client(hub, b, { name: "browser:other" });
  c.send({ type: "transcript.watch", sessions: [{ machine: m.id, sessionId: "s1" }] });
  other.send({ type: "transcript.watch", sessions: [] });
  await upToNow(c);
  await upToNow(other);
  d.send({ type: "transcript.turn", sessionId: "s1", turn });
  await c.next("transcript.turn");
  await upToNow(other);
  // The next turn it is sent is the one after it.
  d.send({ type: "transcript.turn", sessionId: "s1" });
  d.send({ type: "transcript.turn", sessionId: "s1", turn: { ...turn, index: 1, uuid: "u2" } });
  await c.next("transcript.turn");
});
