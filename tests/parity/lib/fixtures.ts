// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the scenarios made from hub.test.ts share: its session, its setup (a working server "ubuntu" and a browser
// "iPhone", registered in that order), and small waits.
import type { Machine, Browser, Peer, Scene } from "./scenario.ts";
import type { Hub, HubOptions } from "./hub.ts";

/** The session of hub.test.ts. */
export const session = {
  sessionId: "s1",
  cwd: "/home/rg/repos/Bobert",
  title: "プラグインの整理",
  status: "idle",
  rcMode: "server",
  prLinks: [],
  managed: true,
};

export async function setup(s: Scene, opts: HubOptions = {}): Promise<{ hub: Hub; m: Machine; b: Browser }> {
  const hub = await s.hub(opts);
  const m = await s.machine(hub, "ubuntu");
  const b = await s.browser(hub, "iPhone");
  return { hub, m, b };
}

/** The command.result of `requestId`. */
export const result = (c: Peer, requestId: string) => c.next((m) => m.type === "command.result" && m.requestId === requestId);
/** The server.result of `requestId`. */
export const serverResult = (c: Peer, requestId: string) => c.next((m) => m.type === "server.result" && m.requestId === requestId);
/** The next update of a machine that `test` accepts. */
export const machineUpdate = (c: Peer, test: (machine: Record<string, unknown>) => boolean = () => true, ms?: number) =>
  c.next((m) => m.type === "machine" && test(m.machine as Record<string, unknown>), ms);
export const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));
/** Waits for a promise at most `ms`. */
export function within<T>(p: Promise<T>, ms: number, what: string): Promise<T> {
  return Promise.race([p, new Promise<T>((_, reject) => setTimeout(() => reject(new Error(`no ${what} in ${ms} ms`)), ms))]);
}
