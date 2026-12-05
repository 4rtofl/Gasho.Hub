// Measures a Gasho server under the same load, so that the gasho-hub that replaces the TypeScript one can be compared
// with it before it is tried for real (Gasho.Hub#13, "合格の線"): by default the TypeScript gasho-hub of
// tests/parity/ts-hub/COMMIT; with PARITY_IMPL=rust or go and PARITY_HUB_BIN, another program (the Rust gasho-hub, or
// the Laravel Go one). It is started as the parity tests start it (tests/parity/lib/hub.ts): a temporary folder, a free port of the
// loopback, the same environment.
//
//   node tests/perf/run.ts [--runs 5] [--out <file>]
//
// Each run starts a Gasho server of its own and measures, in this order:
//
// - startMs      how long `start` takes until /api/health answers
// - idleRssKb    its memory (VmRSS) with a working server and a browser connected, once it has settled
// - rttP50Ms     a browser's transcript.get through the Gasho server to the working server, and its transcript.page
//   rttP99Ms     back (3000 in a row after 300 to warm up, small pages): the median and the 99th percentile
// - eventsPerSec 2000 hooks of the working server to 10 browsers (each gets every one as an `event`, and the Gasho
//                server writes each to hub.db): deliveries per second, until the last browser has the last one
// - bigP50Ms     a transcript.page of 15 MB (the largest message is 16 MB) through the same round trip, 30 in a row
// - peakRssKb    its largest memory over the run (VmHWM), which the 15 MB pages raise (30 of them: with 10, when the
//                garbage collector ran moved it by 20 % from run to run)
//
// It prints each run, and writes them and the median of each measure to --out (by default
// tests/perf/.out/<impl>-<time>.json), which compare.ts compares. Linux only (the memory is read from /proc).
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { parseArgs } from "node:util";
import { WebSocket } from "ws";
import { Hub, IMPL } from "../parity/lib/hub.ts";
import { Scene } from "../parity/lib/scenario.ts";

export const MEASURES = ["startMs", "idleRssKb", "rttP50Ms", "rttP99Ms", "eventsPerSec", "bigP50Ms", "peakRssKb"] as const;
export type Measure = (typeof MEASURES)[number];
export type Run = Record<Measure, number>;
/** Which way is better: eventsPerSec higher, the others lower. */
export const HIGHER_IS_BETTER: ReadonlySet<Measure> = new Set(["eventsPerSec"]);
/**
 * The relay's delays, which count as worse only when they are also worse by more than FLOOR_MS: a round trip of a small
 * message takes about 0.2 ms, and the medians of 5 runs of one and the same Gasho server differ by 17–39 % (the CPU's
 * clock, the scheduler), more than the limit; nobody notices a difference under a millisecond.
 */
export const DELAYS: ReadonlySet<Measure> = new Set(["rttP50Ms", "rttP99Ms", "bigP50Ms"]);
export const FLOOR_MS = 0.5;

export interface Result {
  impl: string;
  bin?: string;
  at: string;
  machine: { cpu: string; cpus: number; memoryMb: number; node: string };
  runs: Run[];
  median: Run;
}

const RTT_COUNT = 3000;
const BROWSERS = 10;
const HOOKS = 2000;
const BIG_COUNT = 30;
const BIG_BYTES = 15 * 1024 * 1024;

type Message = Record<string, unknown> & { type?: string };

/** A WebSocket peer that keeps nothing (unlike the parity tests' Peer, which records every message). */
class Client {
  private ws: WebSocket;
  private waiters: { want: (m: Message) => boolean; resolve: (m: Message) => void }[] = [];
  /** Called with every message no waiter took. */
  onMessage: (m: Message) => void = () => undefined;

  private constructor(ws: WebSocket) {
    this.ws = ws;
    ws.on("message", (data) => {
      const m = JSON.parse(String(data)) as Message;
      const i = this.waiters.findIndex((w) => w.want(m));
      if (i >= 0) this.waiters.splice(i, 1)[0]?.resolve(m);
      else this.onMessage(m);
    });
  }

  static async open(url: string, headers: Record<string, string> = {}): Promise<Client> {
    const ws = new WebSocket(url, { headers, maxPayload: 64 * 1024 * 1024 });
    await new Promise((resolve, reject) => ws.once("open", resolve).once("error", reject));
    return new Client(ws);
  }

  send(m: unknown): void {
    this.ws.send(JSON.stringify(m));
  }

  next(type: string, ms = 30_000): Promise<Message> {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error(`no ${type} in ${ms} ms`)), ms);
      this.waiters.push({ want: (m) => m.type === type, resolve: (m) => (clearTimeout(timer), resolve(m)) });
    });
  }

  close(): void {
    this.ws.terminate();
  }
}

/** A line of /proc/<pid>/status, in kB. */
function status(pid: number, field: "VmRSS" | "VmHWM"): number {
  const m = new RegExp(`^${field}:\\s+(\\d+) kB`, "m").exec(fs.readFileSync(`/proc/${pid}/status`, "utf8"));
  if (!m?.[1]) throw new Error(`no ${field} for ${pid}`);
  return Number(m[1]);
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

function percentile(sorted: number[], p: number): number {
  return sorted[Math.min(sorted.length - 1, Math.ceil((p / 100) * sorted.length) - 1)] ?? NaN;
}

export function median(xs: number[]): number {
  const s = [...xs].sort((a, b) => a - b);
  const mid = Math.floor(s.length / 2);
  return s.length % 2 ? (s[mid] ?? NaN) : ((s[mid - 1] ?? NaN) + (s[mid] ?? NaN)) / 2;
}

/** Round trips of transcript.get and transcript.page; the working server answers each with `entries`. */
async function roundTrips(browser: Client, daemon: Client, machine: string, count: number, entries: unknown[]): Promise<number[]> {
  daemon.onMessage = (m) => {
    if (m.type === "transcript.get") daemon.send({ type: "transcript.page", requestId: m.requestId, sessionId: "s1", entries, start: 0, total: entries.length });
  };
  const took: number[] = [];
  for (let i = 0; i < count; i++) {
    const t = performance.now();
    browser.send({ type: "transcript.get", machine, sessionId: "s1", limit: 50 });
    const page = await browser.next("transcript.page");
    if (page.error) throw new Error(`transcript.page: ${String(page.error)}`);
    took.push(performance.now() - t);
  }
  daemon.onMessage = () => undefined;
  return took;
}

async function once(): Promise<Run> {
  const scene = new Scene();
  const clients: Client[] = [];
  try {
    const hub = await Hub.create();
    scene.hubs.push(hub);
    await hub.start(5);
    const pid = hub.pid;
    if (!pid) throw new Error("no process");
    const startMs = hub.readyMs;
    const m = await scene.machine(hub, "ubuntu");
    const b = await scene.browser(hub, "iPhone");

    const daemon = await Client.open(`${hub.wsUrl}/ws/daemon`);
    clients.push(daemon);
    daemon.send({ type: "hello", machineId: m.id, token: m.token, daemonVersion: "0.41.0" });
    await daemon.next("welcome");
    daemon.send({ type: "sessions", sessions: [{ sessionId: "s1", cwd: "/home/rg/repos/Bobert", title: "測る", status: "idle", rcMode: "server", prLinks: [], managed: true }] });
    const browser = await Client.open(`${hub.wsUrl}/ws/client`, { cookie: b.cookie });
    clients.push(browser);
    await browser.next("snapshot");
    await sleep(2000);
    const idleRssKb = status(pid, "VmRSS");

    const small = [{ uuid: "u1", role: "user", blocks: [{ type: "text", text: "テストを流して" }] }];
    await roundTrips(browser, daemon, m.id, 300, small); // warm up
    const rtt = (await roundTrips(browser, daemon, m.id, RTT_COUNT, small)).sort((a, b) => a - b);

    const browsers = [browser];
    for (let i = 1; i < BROWSERS; i++) {
      const c = await Client.open(`${hub.wsUrl}/ws/client`, { cookie: b.cookie });
      clients.push(c);
      await c.next("snapshot");
      browsers.push(c);
    }
    const all = Promise.all(
      browsers.map(
        (c) =>
          new Promise<void>((resolve) => {
            let n = 0;
            c.onMessage = (x) => {
              if (x.type === "event" && ++n === HOOKS) resolve();
            };
          }),
      ),
    );
    const t = performance.now();
    for (let i = 0; i < HOOKS; i++) daemon.send({ type: "hook", event: { sessionId: "s1", event: i % 2 ? "PostToolUse" : "PreToolUse", at: Date.now(), toolName: "Bash" } });
    await Promise.race([all, sleep(60_000).then(() => Promise.reject(new Error(`not every browser had ${HOOKS} events in 60 s`)))]);
    const eventsPerSec = (HOOKS * BROWSERS) / ((performance.now() - t) / 1000);
    for (const c of browsers) c.onMessage = () => undefined;

    const big = [{ uuid: "u1", role: "assistant", blocks: [{ type: "text", text: "a".repeat(BIG_BYTES) }] }];
    const bigTook = await roundTrips(browser, daemon, m.id, BIG_COUNT, big);

    return {
      startMs,
      idleRssKb,
      rttP50Ms: percentile(rtt, 50),
      rttP99Ms: percentile(rtt, 99),
      eventsPerSec,
      bigP50Ms: median(bigTook),
      peakRssKb: status(pid, "VmHWM"),
    };
  } finally {
    for (const c of clients) c.close();
    await scene.dispose();
  }
}

if (import.meta.main) {
  const { values } = parseArgs({ options: { runs: { type: "string", default: "5" }, out: { type: "string" } } });
  const runs: Run[] = [];
  const count = Number(values.runs);
  for (let i = 1; i <= count; i++) {
    const r = await once();
    runs.push(r);
    console.log(`${IMPL} run ${i}/${count}: ${MEASURES.map((k) => `${k}=${r[k].toFixed(k.endsWith("Kb") ? 0 : 2)}`).join(" ")}`);
  }
  const result: Result = {
    impl: IMPL,
    bin: IMPL === "ts" ? undefined : process.env.PARITY_HUB_BIN,
    at: new Date().toISOString(),
    machine: { cpu: os.cpus()[0]?.model ?? "", cpus: os.cpus().length, memoryMb: Math.round(os.totalmem() / 1024 / 1024), node: process.version },
    runs,
    median: Object.fromEntries(MEASURES.map((k) => [k, median(runs.map((r) => r[k]))])) as Run,
  };
  const out = values.out ?? path.join(import.meta.dirname, ".out", `${IMPL}-${result.at.replace(/[:.]/g, "-")}.json`);
  fs.mkdirSync(path.dirname(out), { recursive: true });
  fs.writeFileSync(out, `${JSON.stringify(result, null, 2)}\n`);
  console.log(`median: ${MEASURES.map((k) => `${k}=${result.median[k].toFixed(k.endsWith("Kb") ? 0 : 2)}`).join(" ")}`);
  console.log(out);
}
