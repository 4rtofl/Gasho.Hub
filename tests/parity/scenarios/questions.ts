// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the questions that can no longer be answered from Gasho (docs/questions.md, 4rtofl/Gasho.Epic#228):
// marked by gasho-daemon (unanswerable), told to the browsers as they are, and their answers refused. From
// go/internal/relay/relay_test.go.
import { setup } from "../lib/fixtures.ts";
import { scenario } from "../lib/scenario.ts";

scenario("relay/relay_test.go:574", "a question that can no longer be answered from Gasho is told, and its answers are refused", async (s) => {
  const { hub, m, b } = await setup(s);
  const whole = await s.client(hub, b, { name: "browser:whole" });
  const d = await s.daemon(hub, m, { version: "1.27.2" });
  await whole.next("machine");
  const c = await s.client(hub, b, { name: "browser:differ" });
  c.send({ type: "features", features: ["machine.sessions"] });
  c.send({ type: "ping" });
  await c.next("pong");
  const asking = (unanswerable?: string) => {
    const q = {
      id: "p1", toolName: "AskUserQuestion", input: "{}", at: 1000, summary: "どちら？",
      questions: [{ question: "どちら？", options: [{ label: "赤" }, { label: "青" }] }],
      ...(unanswerable === undefined ? {} : { unanswerable }),
    };
    d.send({ type: "sessions", sessions: [{ sessionId: "s1", cwd: "/x", status: "waiting", managed: true, terminal: "Bobert-s1", permissionRequests: [q] }] });
  };
  const answer = (requestId: string, decision: string) =>
    c.send({ type: "permission.answer", requestId, machine: m.id, sessionId: "s1", permissionId: "p1", decision, answers: [{ picked: [0] }] });
  const result = (requestId: string) => c.next((x) => x.type === "command.result" && x.requestId === requestId);

  // Without the mark (an older gasho-daemon), an answer goes to gasho-daemon as before.
  asking();
  await whole.next("machine");
  await c.next("machine.sessions");
  answer("a", "allow");
  const relayed = await d.next("permission.answer");
  d.send({ type: "command.result", requestId: relayed.requestId, result: { ok: true } });
  await result("a");

  // Marked: told as it is, to the browsers that take the whole machine and to those that take what changed, with the
  // name of the session's terminal. Any answer, a deny too, is refused and not relayed or recorded.
  asking("expired");
  await whole.next("machine");
  await c.next("machine.sessions");
  for (const [i, decision] of ["allow", "always", "deny"].entries()) {
    answer(`b${i}`, decision);
    await result(`b${i}`);
  }

  // A reason this gasho-hub does not know refuses it too; an empty one does not.
  asking("later");
  await c.next("machine.sessions");
  answer("c", "allow");
  await result("c");
  asking("");
  await c.next("machine.sessions");
  c.send({ type: "permission.answer", requestId: "d", machine: m.id, sessionId: "s1", permissionId: "p1", decision: "deny", message: "やめて" });
  // The first answer gasho-daemon gets since the one answered before: none of those refused reached it.
  await d.next("permission.answer");
});
