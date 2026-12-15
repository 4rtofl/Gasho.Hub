// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the automations of a working server (docs/automations.md, 4rtofl/Gasho.Hub#114): its gasho-daemon's
// list reaches the browsers, a browser pauses one and reads what they started through the gasho-daemon that has them,
// and a gasho-daemon that does not say it answers them is not asked; the Reactions (4rtofl/Gasho.Epic#823) are made,
// changed, removed and run through one that says canReactions. From go/internal/relay/relay_test.go.
import { setup } from "../lib/fixtures.ts";
import { scenario } from "../lib/scenario.ts";

scenario("relay/relay_test.go:1845", "the automations of a working server are listed, paused, and their runs read", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "1.51.0" });
  await c.next("machine");
  const result = (requestId: string) => c.next((x) => x.type === "command.result" && x.requestId === requestId);

  c.send({ type: "automation.set", requestId: "a", machine: m.id, id: "a1", enabled: false });
  await result("a");
  d.send({ type: "capabilities", canLaunch: true, canAutomations: true });
  await c.next("machine");
  const review = {
    id: "a1", name: "triage", enabled: true, createdAt: 1, activeSince: 1, prompt: "/auto-review-triage {number}",
    trigger: { type: "review", repo: "o/r", body: "判定: ❌ Reject" }, folder: { type: "worktree" },
  };
  // What is not an automation is left out.
  d.send({ type: "automations", automations: [review, "not one", { name: "no id" }] });
  await c.next("machine");
  // A browser that connects later has them in its snapshot.
  await s.client(hub, b, { name: "browser:later", ignore: ["machine"] });

  // Pausing is checked, recorded with the automation's name, relayed and answered; the new list follows.
  c.send({ type: "automation.set", requestId: "b", machine: m.id, id: "a1" });
  await result("b");
  c.send({ type: "automation.set", requestId: "c", machine: m.id, id: "a1", enabled: false });
  const set = await d.next("automation.set");
  d.send({ type: "automations", automations: [{ ...review, enabled: false }] });
  await c.next("machine");
  d.send({ type: "command.result", requestId: set.requestId, result: { ok: true } });
  await result("c");

  // The runs are read through the gasho-daemon, and not written in the operations log.
  c.send({ type: "automation.runs", requestId: "d", machine: m.id, id: "a1", limit: 501 });
  await result("d");
  c.send({ type: "automation.runs", requestId: "e", machine: m.id, id: "a1", limit: 20 });
  const runs = await d.next("automation.runs");
  const run = { id: "r1", automationId: "a1", name: "triage", at: 5, sessionId: "s1", event: { kind: "review", at: 4, repo: "o/r", number: 12, state: "commented" } };
  d.send({ type: "command.result", requestId: runs.requestId, result: { ok: true, automationRuns: [run] } });
  await result("e");
  c.send({ type: "ping" });
  await c.next("pong");
});

scenario("relay/relay_test.go:2022", "Reactions are made, changed, removed, run, and their runs told", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "1.51.0" });
  await c.next("machine");
  const result = (requestId: string) => c.next((x) => x.type === "command.result" && x.requestId === requestId);

  // A gasho-daemon that answers only automation.set and automation.runs is not sent the others.
  d.send({ type: "capabilities", canLaunch: true, canAutomations: true });
  await c.next("machine");
  const olds = [
    { type: "automation.create", name: "old" }, { type: "automation.edit", id: "old", name: "old" },
    { type: "automation.remove", id: "old" }, { type: "automation.run", id: "old" }, { type: "automation.chat", id: "old" },
  ];
  for (const [i, cmd] of olds.entries()) {
    c.send({ ...cmd, requestId: `old${i}`, machine: m.id });
    await result(`old${i}`);
  }
  d.send({ type: "capabilities", canLaunch: true, canAutomations: true, canReactions: true });
  await c.next("machine");

  // Made: a wrong name or emoji is answered at once; a right one is recorded and relayed, and the gasho-daemon answers
  // with the Reaction and its conversation's session.
  c.send({ type: "automation.create", requestId: "a", machine: m.id, name: " ", emoji: "🔧" });
  await result("a");
  c.send({ type: "automation.create", requestId: "b", machine: m.id, name: "ci-fix", emoji: "🔧🔧" });
  await result("b");
  c.send({ type: "automation.create", requestId: "c", machine: m.id, name: "ci-fix", emoji: "🔧" });
  const create = await d.next("automation.create");
  const draft = { id: "a2", name: "ci-fix", emoji: "🔧", draft: true, enabled: false, createdAt: 1, activeSince: 1, chatSessionId: "s9" };
  d.send({ type: "automations", automations: [draft] });
  await c.next("machine");
  d.send({ type: "command.result", requestId: create.requestId, result: { ok: true, automationId: "a2", sessionId: "s9" } });
  await result("c");
  // Its conversation's session says the Reaction it is of.
  d.send({ type: "sessions", sessions: [{ sessionId: "s9", cwd: "/home/rg", status: "idle", managed: true, automationId: "a2" }] });
  await c.next("machine");

  // Renamed, and the emoji taken away with null: recorded with the name it had.
  c.send({ type: "automation.edit", requestId: "d", machine: m.id, id: "a2", name: "ci", emoji: null });
  const edit = await d.next("automation.edit");
  d.send({ type: "command.result", requestId: edit.requestId, result: { ok: true } });
  await result("d");

  // Run now, its conversation started again and removed: each recorded and relayed, and the answer comes back.
  for (const type of ["automation.run", "automation.chat", "automation.remove"]) {
    c.send({ type, requestId: type, machine: m.id });
    await result(type);
    c.send({ type, requestId: type, machine: m.id, id: "a2" });
    const relayed = await d.next(type);
    d.send({ type: "command.result", requestId: relayed.requestId, result: type === "automation.remove" ? { ok: true } : { ok: true, sessionId: "s10" } });
    await result(type);
  }

  // A run told as it is added or filled in goes to every browser with its working server, not kept; a summary longer
  // than 4000 is cut there, and what is not a run is not told.
  d.send({ type: "automationRun", run: { id: "r1", automationId: "a2", name: "ci-fix", at: 5, sessionId: "s1", finishedAt: 9,
    summary: "あ".repeat(4001), event: { kind: "manual", at: 5 } } });
  await c.next("automationRun");
  d.send({ type: "automationRun", run: { id: "r2" } });
  d.send({ type: "automationRun", run: "r3" });
  c.send({ type: "ping" });
  await c.next("pong");
});
