// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the release channel (docs/release-channel.md): Beta until a browser sets it, kept in hub.db, and told
// to the browsers and the gasho-daemons. From go/internal/relay/channel_test.go; /api/health tells it too
// (go/internal/app).
import { scenario } from "../lib/scenario.ts";

scenario("relay/channel_test.go:12", "the release channel is Beta until set, and every browser and gasho-daemon is told of it", async (s) => {
  const hub = await s.hub();
  const m = await s.machine(hub, "ubuntu");
  const b = await s.browser(hub, "iPhone");
  // Nothing set: Beta, in the snapshot, in /api/health and to a gasho-daemon as it connects.
  const c = await s.client(hub, b);
  await s.http(hub, "GET", "/api/health");
  const d = await s.daemon(hub, m, { version: "1.40.0" });
  await d.next("release.channel");
  await c.next("machine");
  const result = (requestId: string) => c.next((x) => x.type === "server.result" && x.requestId === requestId);

  // Set to Stable: kept, and told to the browsers and the gasho-daemons.
  c.send({ type: "server.channel.set", requestId: "a", channel: "stable" });
  await result("a");
  await d.next("release.channel");
  await s.http(hub, "GET", "/api/health");
  // The same again: answered, nothing to tell.
  c.send({ type: "server.channel.set", requestId: "b", channel: "stable" });
  await result("b");
  // Not a channel.
  for (const [i, bad] of ["nightly", "", 1, null].entries()) {
    c.send({ type: "server.channel.set", requestId: `c${i}`, channel: bad });
    await result(`c${i}`);
  }
  await s.settle();

  // Kept across a restart: a gasho-daemon that connects again is told Stable, and a browser has it in its snapshot.
  await hub.restart();
  const again = await s.daemon(hub, m, { name: "daemon:again", version: "1.40.0" });
  await again.next("release.channel");
  const other = await s.client(hub, b, { name: "browser:again" });
  // Back to Beta.
  other.send({ type: "server.channel.set", requestId: "z", channel: "beta" });
  await again.next("release.channel");
});
