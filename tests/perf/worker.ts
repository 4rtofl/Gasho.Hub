// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The measuring side's work that one thread cannot keep up with, which run.ts splits over worker threads (Thread): the
// browsers that count the events of the working server's hooks, and the requests of the API. A Gasho server delivers
// an event to every browser, so that the browsers receive ten times as many messages as it reads; and it answers a
// request with little work. In one thread, either kept the event loop of the measuring side busy all the time, so that
// the number was the measuring side's.
//
// Each job says "ready" when it is set up, and { done } when its work is, with its event loop's utilization over the
// work (measured here: once done, a thread ends, and an ended thread's is not there to read). The events job counts
// from when it says ready, the API job starts when told "go". An error is said as { error }.
import { performance } from "node:perf_hooks";
import { parentPort, workerData, type MessagePort } from "node:worker_threads";
import { countEvents, HttpConn, page } from "./client.ts";

export type Job =
  | { job: "events"; wsUrl: string; cookie: string; pages: number; hooks: number }
  | { job: "api"; port: number; cookie: string; warm: number; count: number; atOnce: number };

/** `pages` browsers, each until it has had `hooks` events. They are closed after. */
async function events(port: MessagePort, job: Extract<Job, { job: "events" }>): Promise<void> {
  const pages = await Promise.all(Array.from({ length: job.pages }, () => page(job.wsUrl, job.cookie)));
  try {
    const all = Promise.all(pages.map((c) => countEvents(c, job.hooks)));
    port.postMessage("ready");
    const elu = performance.eventLoopUtilization();
    let timer: NodeJS.Timeout | undefined;
    const late = new Promise<never>((_, reject) => (timer = setTimeout(() => reject(new Error(`not every browser had ${job.hooks} events in 60 s`)), 60_000)));
    await Promise.race([all, late]).finally(() => clearTimeout(timer));
    port.postMessage({ done: performance.eventLoopUtilization(elu).utilization });
  } finally {
    await Promise.all(pages.map((c) => c.end()));
  }
}

/** GETs of /api/health and /api/me in turn on `atOnce` connections kept alive: `warm` of them, then `count`. */
async function api(port: MessagePort, job: Extract<Job, { job: "api" }>): Promise<void> {
  const conns = Array.from({ length: job.atOnce }, () => new HttpConn(job.port));
  try {
    await Promise.all(conns.map((c) => c.opened));
    const asks = conns.map((c) => [c.request("/api/health"), c.request("/api/me", { Cookie: job.cookie })] as const);
    const many = async (count: number) => {
      let next = 0;
      const one = async (i: number) => {
        const [health, me] = asks[i] ?? [];
        while (next < count) await (conns[i] as HttpConn).get((next++ % 2 ? me : health) as Buffer);
      };
      await Promise.all(conns.map((_, i) => one(i)));
    };
    await many(job.warm);
    const go = new Promise((r) => port.once("message", r));
    port.postMessage("ready");
    await go;
    const elu = performance.eventLoopUtilization();
    await many(job.count);
    port.postMessage({ done: performance.eventLoopUtilization(elu).utilization });
  } finally {
    for (const c of conns) c.close();
  }
}

if (parentPort) {
  const port = parentPort;
  const job = workerData as Job;
  (job.job === "events" ? events(port, job) : api(port, job)).catch((e: unknown) => port.postMessage({ error: e instanceof Error ? (e.stack ?? e.message) : String(e) }));
}
