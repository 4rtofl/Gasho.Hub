// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the sidebar's items (docs/sidebar-items.md, 4rtofl/Gasho.Hub#198): their order and those hidden, the
// Gasho server's, told to every browser and kept in hub.db. From go/internal/relay/sidebaritems_test.go.
import { setup } from "../lib/fixtures.ts";
import { type Peer, scenario } from "../lib/scenario.ts";

const serverResult = (c: Peer, requestId: string) => c.next((m) => m.type === "server.result" && m.requestId === requestId);

/** `n` ids of plugins' items. */
const ids = (n: number) => Array.from({ length: n }, (_, i) => `plugin:p:${i}`);

scenario("relay/sidebaritems_test.go:31", "the sidebar's items are told to every browser and kept, ids it does not know too, each once", async (s) => {
  const { hub, b } = await setup(s);
  const pc = await s.client(hub, b, { name: "browser:pc" });
  const phone = await s.client(hub, b, { name: "browser:phone" });
  pc.send({
    type: "sidebarItems.set", requestId: "a",
    order: ["plugin:just-chat:chat", "home", "devices", "home", "plugin:gone:x", "beta"],
    hidden: ["plugin:kanban:board", "plugin:kanban:board", "plugin:gone:x"],
  });
  await serverResult(pc, "a");
  await phone.next("server");
  await s.settle();
  await hub.restart();
  await s.client(hub, b, { name: "browser:after-restart" });
});

scenario("relay/sidebaritems_test.go:60", "empty lists go back to the default, after a restart too; only one of the two empty is kept as it is", async (s) => {
  const { hub, b } = await setup(s);
  const pc = await s.client(hub, b, { name: "browser:pc" });
  pc.send({ type: "sidebarItems.set", requestId: "a", order: [], hidden: ["plugin:p:x"] });
  await serverResult(pc, "a");
  pc.send({ type: "sidebarItems.set", requestId: "b", order: [], hidden: [] });
  await serverResult(pc, "b");
  await s.settle();
  await hub.restart();
  await s.client(hub, b, { name: "browser:after-restart" });
});

scenario("relay/sidebaritems_test.go:85", "sidebar items that cannot be kept fail with why and change nothing; at the limits they are kept", async (s) => {
  const { hub, b } = await setup(s);
  const pc = await s.client(hub, b, { name: "browser:pc" });
  const phone = await s.client(hub, b, { name: "browser:phone" });
  pc.send({ type: "sidebarItems.set", requestId: "kept", order: ["devices", "home"], hidden: ["plugin:p:x"] });
  await serverResult(pc, "kept");
  await phone.next("server");
  const long = `plugin:p:${"a".repeat(200 - "plugin:p:".length)}`;
  const wrong: [string, object][] = [
    ["order too many", { order: ids(201), hidden: [] }],
    ["hidden too many", { order: [], hidden: ids(201) }],
    ["too many, repeated", { order: [...ids(200), "plugin:p:0"], hidden: [] }],
    ["an empty id", { order: ["home", ""], hidden: [] }],
    ["an empty hidden", { order: [], hidden: [""] }],
    ["an id too long", { order: [`${long}b`], hidden: [] }],
    ["a hidden too long", { order: [], hidden: [`${long}b`] }],
    ["not a string", { order: ["home", 1], hidden: [] }],
    ["hidden of Gasho", { order: [], hidden: ["devices"] }],
    ["hidden 'plugin'", { order: [], hidden: ["plugins"] }],
    ["no order", { hidden: [] }],
    ["no hidden", { order: [] }],
    ["order not a list", { order: "home", hidden: [] }],
    ["hidden null", { order: [], hidden: null }],
  ];
  for (const [rid, msg] of wrong) {
    pc.send({ type: "sidebarItems.set", requestId: rid, ...msg });
    await serverResult(pc, rid);
  }
  // What was kept stays, as a page that connects now is told.
  await s.client(hub, b, { name: "browser:later" });
  // At the limits, it is kept: 200 ids of 200 characters.
  const at = Array.from({ length: 200 }, (_, i) => `${long.slice(0, 197)}${String(i).padStart(3, "0")}`);
  pc.send({ type: "sidebarItems.set", requestId: "limits", order: at, hidden: at });
  await serverResult(pc, "limits");
  await phone.next("server");
});
