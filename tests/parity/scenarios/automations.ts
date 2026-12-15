// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the automations of a working server (docs/automations.md, 4rtofl/Gasho.Hub#114): its gasho-daemon's
// list reaches the browsers, a browser pauses one and reads what they started through the gasho-daemon that has them,
// and a gasho-daemon that does not say it answers them is not asked. From go/internal/relay/relay_test.go.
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
