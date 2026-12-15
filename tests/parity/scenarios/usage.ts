// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the plan usage of the working servers' accounts (go/internal/relay/usage.go, docs/accounts.md,
// 4rtofl/Gasho.Epic#500): read when a browser asks and what is known is too old, kept apart by working server, agent
// and account; that of Claude Code's default account told to every browser and in the snapshot, the others only to
// the browsers that asked for them. From go/internal/relay/accounts_relay_test.go. The usage of the default account
// alone, as before the accounts, is in hub-2.ts (hub.test.ts:1572 and 1614).
import { setup } from "../lib/fixtures.ts";
import { scenario } from "../lib/scenario.ts";

scenario("relay/accounts_relay_test.go:317", "the usage of each account is read and kept apart; the default account's goes to every browser", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "1.24.0" });
  await c.next("machine");
  const usage = () => c.next("machine.usage");
  d.send({ type: "capabilities", canLaunch: true, canReadUsage: true });
  await c.next("machine");

  // A gasho-daemon that cannot read an account's usage is not asked to: the browser is told why.
  c.send({ type: "usage.get", machine: m.id, maxAgeMs: 0, agent: "claude", account: "u2" });
  await usage();
  d.send({ type: "capabilities", canLaunch: true, canReadUsage: true, canReadAccountUsage: true });
  await c.next("machine");
  // A browser that never asked for an account's usage is told only the default account's.
  const older = await s.client(hub, b, { name: "browser:older" });

  // Claude Code's account: asked for with the agent and the account, answered with the account the limits were read with.
  c.send({ type: "usage.get", machine: m.id, maxAgeMs: 0, agent: "claude", account: "u2" });
  await usage();
  await d.next("usage.get");
  d.send({ type: "usage", agent: "claude", account: "u2", usage: { at: 5, available: true, fiveHour: { percent: 30 }, models: [], account: "u2" } });
  await usage();

  // Codex's default account: its limits are in codex.
  c.send({ type: "usage.get", machine: m.id, maxAgeMs: 0, agent: "codex" });
  await usage();
  await d.next("usage.get");
  d.send({ type: "usage", agent: "codex", codex: { at: 6, primary: { percent: 40, minutes: 300 } } });
  await usage();

  // Without agent and account, as before: to every browser, in the old shape.
  c.send({ type: "usage.get", machine: m.id, maxAgeMs: 0 });
  await usage();
  await d.next("usage.get");
  d.send({ type: "usage", usage: { at: 7, available: true, models: [] } });
  await usage();
  await older.next("machine.usage");
  await older.next("machine.usage");

  // What is known and young enough is told to the browser that asks, without reading it again; the default account
  // of Claude Code stays apart from u2.
  c.send({ type: "usage.get", machine: m.id, maxAgeMs: 60_000, agent: "claude", account: "u2" });
  await usage();
  await s.client(hub, b, { name: "browser:later" });

  // An agent without accounts to read is not asked for.
  c.send({ type: "usage.get", machine: m.id, maxAgeMs: 0, agent: "antigravity" });
  c.send({ type: "usage.get", machine: m.id, maxAgeMs: 0, agent: "codex", account: "x1" });
  await d.next("usage.get");
});
