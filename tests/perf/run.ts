// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Measures two gasho-hubs under the same load, in turn on the same machine, so that they can be compared
// (4rtofl/Gasho.Epic#788: two builds of the Laravel Go gasho-hub, say). Each is started as the parity tests start one
// (tests/parity/lib/hub.ts): a temporary folder, a free port of the loopback, the same environment.
//
//   node tests/perf/run.ts --a <gasho-hub> --b <gasho-hub> [--a-label a] [--b-label b] [--runs 5]
//                          [--machines-per-sec 20] [--machines-sec 5] [--out <file>]
//
// The two must say the same version (`version`): /api/health and the snapshot carry it, so that a longer one would be
// more to send. They are measured a, b, a, b, … (--runs times each), so that what changes on the machine meanwhile (its
// clock, other work) falls on both alike. Each run starts a Gasho server of its own and measures, in this order:
//
// - startMs       how long `start` takes until /api/health answers
// - idleRssKb     its memory (resident) with a working server and a browser connected, once it has settled
// - rttP50Ms      a browser's transcript.get through the Gasho server to the working server, and its transcript.page
//   rttP99Ms      back (3000 in a row after 300 to warm up, small pages): the median and the 99th percentile
// - eventsPerSec  2000 hooks of the working server to 10 browsers (each gets every one as an `event`, and the Gasho
//                 server writes each to hub.db): deliveries per second, until the last browser has the last one. 9 of
//                 the browsers are in 2 worker threads of the measuring side (worker.ts)
// - connectP99Ms  100 more browsers connecting at once, each until it has its snapshot: the 99th percentile
// - apiReqPerSec  5000 GETs of /api/health and of a browser's /api/me in turn, 10 at a time on connections kept alive
//                 (after 200 to warm up), from 2 worker threads: requests per second
// - bigP50Ms      a transcript.page of 15 MB (the largest message is 16 MB) through the same round trip, 30 in a row
// - peakRssKb     its largest memory over the run, which the 15 MB pages raise (30 of them: with 10, when the garbage
//                 collector ran moved it by 20 % from run to run)
// - cpuMs         the CPU time it spent (user and system, every thread) from the first round trip to the last 15 MB page
// - machinesCpuPct the working server's list of 58 sessions (sessions.ts: the whole machine is about 72 KB) sent again
//   machineKb      20 times a second for 5 s (--machines-per-sec, --machines-sec), a session's tokens changed each
//                  time, as a gasho-daemon sends it while Claude works, to 10 more browsers that offer permessage-deflate as a browser does, each sent the whole
//                  machine every time: the share of a CPU core it spent meanwhile (100 is one core all the time), and the
//                  KiB that came over the connection of one of them for each machine (4rtofl/Gasho.Epic#924). The other
//                  browsers of the load do not offer permessage-deflate, so that what they measure is not changed by a
//                  Gasho server that compresses
//
// and, once for each gasho-hub, its size (binaryKb) and that of the tarball a release would have of it (tarballKb, as
// scripts/pack.ts packs it). The amounts of the load are fixed, so cpuMs is the CPU each needs for the same work.
//
// Beside them each run keeps what could make it unfair: the load average as it starts, how many CPU cores the
// machine's other processes kept busy over the load (otherCores: the machine's busy time less the Gasho server's and
// this process's), on Linux the share of the run's time some task waited for I/O (ioWait: hub.db is written, and
// startMs waits for its migrations), and how this process, the measuring side, spent each part of the load (its CPU
// time, and the utilization of its busiest thread's event loop: near 1, the measuring side and not the Gasho server
// may be what limits the number). Before the runs each gasho-hub is started once, so that no first run reads it from the disk.
//
// It prints each run, writes them to --out (by default tests/perf/.out/<time>.json), and prints compare.ts's table.
// Linux and macOS: memory and CPU time are read from /proc on Linux, and from ps on macOS, where the largest memory is
// the largest of samples every 100 ms (proc.ts).
import { execFileSync, spawnSync } from "node:child_process";
import fs from "node:fs";
import { once } from "node:events";
import os from "node:os";
import path from "node:path";
import { performance } from "node:perf_hooks";
import { parseArgs } from "node:util";
import { Worker } from "node:worker_threads";
import { BINARY } from "../../scripts/native.ts";
import { Hub } from "../parity/lib/hub.ts";
import { Scene } from "../parity/lib/scenario.ts";
import { compare, format, MEASURES, median, medians, percentile, type Driver, type Measures, type Phase, type Result, type Run, type Side } from "./compare.ts";
import { Client, countEvents, countOf, page, sleep } from "./client.ts";
import { ioStallUs, machineBusyMs, Proc, SUPPORTED } from "./proc.ts";
import { sessions } from "./sessions.ts";
import type { Job } from "./worker.ts";

/** gasho-web's port (7740) is not taken: two gasho-hubs are measured, and a Gasho may run on this machine. */
const LEAVES_7740 = { GASHO_WEB_PORT: "0" };

const RTT_WARM = 300;
const RTT_COUNT = 3000;
const BROWSERS = 10;
const HOOKS = 2000;
const CONNECTS = 100;
const API_WARM = 200;
const API_COUNT = 5000;
const API_AT_ONCE = 10;
const BIG_COUNT = 30;
const BIG_BYTES = 15 * 1024 * 1024;
const MACHINE_PAGES = 10;
/** How often the working server sends its list in machines, and for how long: --machines-per-sec, --machines-sec. */
const machineLoad = { perSec: 20, seconds: 5 };
/** The worker threads the browsers of the events and the requests of the API are split over (worker.ts). */
const THREADS = 2;

/** A worker thread of the measuring side, doing one job of worker.ts. */
class Thread {
  private worker: Worker;
  private readonly exited: Promise<void>;

  constructor(job: Job) {
    this.worker = new Worker(new URL("./worker.ts", import.meta.url), { workerData: job });
    this.exited = new Promise((resolve) => this.worker.once("exit", () => resolve()));
  }

  /** Its next message; an error it says, or its ending first, throws. */
  private async next(what: string): Promise<string | { done: number }> {
    const stop = new AbortController();
    try {
      const [m] = (await Promise.race([
        once(this.worker, "message", { signal: stop.signal }),
        this.exited.then(() => {
          throw new Error(`a thread of the measuring side ended before it said ${what}`);
        }),
      ])) as [string | { done: number } | { error: string }];
      if (typeof m === "object" && "error" in m) throw new Error(`a thread of the measuring side: ${m.error}`);
      return m;
    } finally {
      stop.abort();
    }
  }

  /** Waits until it says it is ready. */
  async ready(): Promise<void> {
    const m = await this.next("ready");
    if (m !== "ready") throw new Error(`a thread of the measuring side said ${JSON.stringify(m)}, not ready`);
  }

  /** Waits until it says it has done its work: its event loop's utilization over the work. */
  async done(): Promise<number> {
    const m = await this.next("done");
    if (typeof m !== "object") throw new Error(`a thread of the measuring side said ${m}, not done`);
    return m.done;
  }

  post(m: string): void {
    this.worker.postMessage(m);
  }

  /** Waits until it has ended (when it has done its job it ends by itself), or stops it after `ms`. */
  async end(ms = 10_000): Promise<void> {
    await Promise.race([this.exited, sleep(ms)]);
    await this.worker.terminate();
  }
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

/**
 * HOOKS hooks of the working server to BROWSERS browsers, until each has had every one: deliveries per second. One is
 * `browser`; the others are split over THREADS worker threads. `threads` is given each one's event loop utilization.
 */
async function events(hub: Hub, cookie: string, daemon: Client, browser: Client, threads: number[]): Promise<number> {
  const others = BROWSERS - 1;
  const workers = Array.from(
    { length: THREADS },
    (_, i) => new Thread({ job: "events", wsUrl: hub.wsUrl, cookie, pages: Math.floor(others / THREADS) + (i < others % THREADS ? 1 : 0), hooks: HOOKS }),
  );
  try {
    await Promise.all(workers.map((w) => w.ready()));
    const mine = countEvents(browser, HOOKS);
    const t = performance.now();
    const elus = Promise.all(workers.map((w) => w.done()));
    const done = Promise.all([mine, elus]);
    for (let i = 0; i < HOOKS; i++) daemon.send({ type: "hook", event: { sessionId: "s1", event: i % 2 ? "PostToolUse" : "PreToolUse", at: Date.now(), toolName: "Bash" } });
    let timer: NodeJS.Timeout | undefined;
    const late = new Promise<never>((_, reject) => (timer = setTimeout(() => reject(new Error(`not every browser had ${HOOKS} events in 60 s`)), 60_000)));
    await Promise.race([done, late]).finally(() => clearTimeout(timer));
    const perSec = (HOOKS * BROWSERS) / ((performance.now() - t) / 1000);
    threads.push(...(await elus));
    return perSec;
  } finally {
    browser.onRaw = undefined;
    await Promise.all(workers.map((w) => w.end()));
  }
}

/** CONNECTS pages of `cookie` opened at once: how long each took until it had its snapshot. They are closed after. */
async function connects(hub: Hub, cookie: string): Promise<number[]> {
  const pages: Client[] = [];
  try {
    return await Promise.all(
      Array.from({ length: CONNECTS }, async () => {
        const t = performance.now();
        const c = new Client(`${hub.wsUrl}/ws/client`, { cookie });
        pages.push(c);
        await Promise.all([c.opened, c.next("snapshot")]);
        return performance.now() - t;
      }),
    );
  } finally {
    await Promise.all(pages.map((c) => c.end()));
  }
}

/**
 * API_COUNT GETs of /api/health and /api/me in turn, API_AT_ONCE at a time on connections kept alive, split over
 * THREADS worker threads (after API_WARM to warm up): requests per second. `threads` is given each one's event loop
 * utilization.
 */
async function api(hub: Hub, cookie: string, threads: number[]): Promise<number> {
  const workers = Array.from(
    { length: THREADS },
    () => new Thread({ job: "api", port: hub.port, cookie, warm: API_WARM / THREADS, count: API_COUNT / THREADS, atOnce: API_AT_ONCE / THREADS }),
  );
  try {
    await Promise.all(workers.map((w) => w.ready()));
    const t = performance.now();
    const done = Promise.all(workers.map((w) => w.done()));
    for (const w of workers) w.post("go");
    const elus = await done;
    const perSec = API_COUNT / ((performance.now() - t) / 1000);
    threads.push(...elus);
    return perSec;
  } finally {
    await Promise.all(workers.map((w) => w.end()));
  }
}

/**
 * The working server's list of sessions, machineLoad.perSec a second for machineLoad.seconds, to MACHINE_PAGES browsers that offer
 * permessage-deflate, until each has had the whole machine every time: the share of a CPU core the Gasho server spent
 * meanwhile, and the KiB of one browser's connection for each machine.
 */
async function machines(hub: Hub, cookie: string, daemon: Client, proc: Proc): Promise<Pick<Measures, "machinesCpuPct" | "machineKb">> {
  // The list the browsers connect to, so that each machine they are sent is one session's tokens away from the last.
  daemon.send({ type: "sessions", sessions: sessions() });
  await sleep(500);
  const pages = await Promise.all(Array.from({ length: MACHINE_PAGES }, () => page(hub.wsUrl, cookie, { compress: true })));
  const count = machineLoad.perSec * machineLoad.seconds;
  try {
    const all = Promise.all(pages.map((c) => countOf(c, "machine", count)));
    const first = pages[0] as Client;
    const read = first.bytesRead();
    const t = performance.now();
    const cpu = proc.cpuMs();
    let sent = 0;
    const timer = setInterval(() => {
      if (sent < count) daemon.send({ type: "sessions", sessions: sessions(++sent) });
    }, 1000 / machineLoad.perSec);
    let late: NodeJS.Timeout | undefined;
    try {
      await Promise.race([
        all,
        new Promise<never>(
          (_, reject) => (late = setTimeout(() => reject(new Error(`not every browser had ${count} machines in ${machineLoad.seconds + 60} s`)), (machineLoad.seconds + 60) * 1000)),
        ),
      ]);
    } finally {
      clearInterval(timer);
      clearTimeout(late);
    }
    return { machinesCpuPct: ((proc.cpuMs() - cpu) / (performance.now() - t)) * 100, machineKb: (first.bytesRead() - read) / count / 1024 };
  } finally {
    await Promise.all(pages.map((c) => c.end()));
  }
}

const cpuOf = (u: NodeJS.CpuUsage) => (u.user + u.system) / 1000;

/** One run of the gasho-hub at `bin`; `sizes` are its own, measured once. */
async function measure(bin: string, sizes: Pick<Measures, "binaryKb" | "tarballKb">): Promise<Run> {
  const loadavg = os.loadavg();
  const began = performance.now();
  const io0 = ioStallUs();
  const scene = new Scene();
  const clients: Client[] = [];
  let proc: Proc | undefined;
  try {
    const hub = await Hub.create({ bin, env: LEAVES_7740 });
    scene.hubs.push(hub);
    await hub.start(5);
    if (!hub.pid) throw new Error("no process");
    proc = new Proc(hub.pid);
    const startMs = hub.readyMs;
    const m = await scene.machine(hub, "ubuntu");
    const b = await scene.browser(hub, "iPhone");

    const daemon = await Client.open(`${hub.wsUrl}/ws/daemon`);
    clients.push(daemon);
    daemon.send({ type: "hello", machineId: m.id, token: m.token, daemonVersion: "0.41.0" });
    await daemon.next("welcome");
    daemon.send({ type: "sessions", sessions: [{ sessionId: "s1", cwd: "/home/rg/repos/Bobert", title: "測る", status: "idle", rcMode: "server", prLinks: [], managed: true }] });
    const browser = await page(hub.wsUrl, b.cookie);
    clients.push(browser);
    await sleep(2000);
    const idleRssKb = proc.rssKb();

    const driver = {} as Record<Phase, Driver>;
    /** A part of the load; `fn` is given where to put the event loop utilization of the worker threads it uses. */
    const part = async <T>(phase: Phase, fn: (threads: number[]) => Promise<T>): Promise<T> => {
      const t = performance.now();
      const cpu = process.cpuUsage();
      const elu = performance.eventLoopUtilization();
      const threads: number[] = [];
      const r = await fn(threads);
      const ms = performance.now() - t;
      driver[phase] = { ms, cpuMs: cpuOf(process.cpuUsage(cpu)), elu: Math.min(1, Math.max(performance.eventLoopUtilization(elu).utilization, ...threads)) };
      return r;
    };
    const t0 = performance.now();
    const cpu0 = proc.cpuMs();
    const busy0 = machineBusyMs();
    const node0 = process.cpuUsage();

    const small = [{ uuid: "u1", role: "user", blocks: [{ type: "text", text: "テストを流して" }] }];
    const rtt = await part("rtt", async () => {
      await roundTrips(browser, daemon, m.id, RTT_WARM, small);
      return (await roundTrips(browser, daemon, m.id, RTT_COUNT, small)).sort((x, y) => x - y);
    });
    const eventsPerSec = await part("events", (threads) => events(hub, b.cookie, daemon, browser, threads));
    const connect = (await part("connect", () => connects(hub, b.cookie))).sort((x, y) => x - y);
    const apiReqPerSec = await part("api", (threads) => api(hub, b.cookie, threads));
    const big = [{ uuid: "u1", role: "assistant", blocks: [{ type: "text", text: "a".repeat(BIG_BYTES) }] }];
    const bigTook = await part("big", () => roundTrips(browser, daemon, m.id, BIG_COUNT, big));

    const cpuMs = proc.cpuMs() - cpu0;
    const others = machineBusyMs() - busy0 - cpuMs - cpuOf(process.cpuUsage(node0));
    const io1 = ioStallUs();
    const t1 = performance.now();
    const peakRssKb = proc.peakKb();
    // Last, as it makes the list of the working server, and so every snapshot, as large as a real one.
    const machine = await part("machines", () => machines(hub, b.cookie, daemon, proc as Proc));
    return {
      measures: {
        startMs,
        idleRssKb,
        rttP50Ms: percentile(rtt, 50),
        rttP99Ms: percentile(rtt, 99),
        eventsPerSec,
        bigP50Ms: median(bigTook),
        peakRssKb,
        cpuMs,
        connectP99Ms: percentile(connect, 99),
        apiReqPerSec,
        ...machine,
        ...sizes,
      },
      loadavg,
      otherCores: Math.max(0, others / (t1 - t0)),
      ioWait: io0 === undefined || io1 === undefined ? undefined : (io1 - io0) / ((t1 - began) * 1000),
      driver,
    };
  } finally {
    proc?.stop();
    for (const c of clients) c.close();
    await scene.dispose();
  }
}

/** What a gasho-hub says to `version`. */
function versionOf(bin: string): string {
  const r = spawnSync(bin, ["version"], { encoding: "utf8", timeout: 30_000 });
  if (r.status !== 0) throw new Error(`${bin} version ended with ${r.status}: ${r.stderr}${r.error ?? ""}`);
  return r.stdout.trim();
}

/** The size of a gasho-hub, and of the tarball of a release with it (made as scripts/pack.ts makes it), in KiB. */
function sizesOf(bin: string): Pick<Measures, "binaryKb" | "tarballKb"> {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-perf-"));
  try {
    const stage = path.join(dir, "stage");
    fs.mkdirSync(stage);
    fs.copyFileSync(bin, path.join(stage, BINARY));
    fs.chmodSync(path.join(stage, BINARY), 0o755);
    const out = path.join(dir, "gasho-hub.tar.gz");
    const gnu = /GNU tar/.test(execFileSync("tar", ["--version"], { encoding: "utf8" }));
    const args = gnu ? ["--sort=name", "--owner=0", "--group=0", "--numeric-owner", "--mtime=@0", "--use-compress-program=gzip -n"] : ["-z"];
    execFileSync("tar", [...args, "-cf", out, "-C", stage, BINARY], { stdio: "inherit" });
    return { binaryKb: fs.statSync(bin).size / 1024, tarballKb: fs.statSync(out).size / 1024 };
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

function line(label: string, i: number, count: number, r: Run): string {
  const measures = MEASURES.map((k) => `${k}=${format(k, r.measures[k])}`);
  const elu = Math.max(...Object.values(r.driver).map((d) => d.elu));
  const io = r.ioWait === undefined ? "" : ` ioWait=${r.ioWait.toFixed(2)}`;
  return `${label} run ${i}/${count}: ${measures.join(" ")} load=${r.loadavg[0]?.toFixed(2)} otherCores=${r.otherCores.toFixed(2)}${io} driverElu=${elu.toFixed(2)}`;
}

if (import.meta.main) {
  const usage = "usage: node tests/perf/run.ts --a <gasho-hub> --b <gasho-hub> [--a-label <name>] [--b-label <name>] [--runs 5] [--machines-per-sec 20] [--machines-sec 5] [--out <file>]";
  const { values } = parseArgs({
    options: {
      a: { type: "string" },
      b: { type: "string" },
      "a-label": { type: "string", default: "a" },
      "b-label": { type: "string", default: "b" },
      runs: { type: "string", default: "5" },
      "machines-per-sec": { type: "string", default: "20" },
      "machines-sec": { type: "string", default: "5" },
      out: { type: "string" },
    },
  });
  const count = Number(values.runs);
  machineLoad.perSec = Number(values["machines-per-sec"]);
  machineLoad.seconds = Number(values["machines-sec"]);
  const positive = (n: number) => Number.isInteger(n) && n >= 1;
  if (!values.a || !values.b || !positive(count) || !positive(machineLoad.perSec) || !positive(machineLoad.seconds)) {
    console.error(usage);
    process.exit(2);
  }
  if (!SUPPORTED) {
    console.error(`tests/perf measures on Linux and macOS, not ${process.platform}`);
    process.exit(2);
  }
  const sides: Side[] = [
    { label: values["a-label"], bin: path.resolve(values.a), runs: [], median: {} as Measures },
    { label: values["b-label"], bin: path.resolve(values.b), runs: [], median: {} as Measures },
  ];
  const [version, other] = sides.map((s) => versionOf(s.bin));
  if (version !== other) {
    console.error(`${sides[0]?.bin} says ${version} and ${sides[1]?.bin} says ${other}: build the two with the same version`);
    process.exit(2);
  }
  const sizes = sides.map((s) => sizesOf(s.bin));
  // Each is started once before the runs, so that the first run is not the one that reads it from the disk.
  for (const s of sides) {
    const hub = await Hub.create({ bin: s.bin, env: LEAVES_7740 });
    try {
      await hub.start();
    } finally {
      await hub.dispose();
    }
  }
  for (let i = 1; i <= count; i++) {
    for (const [j, s] of sides.entries()) {
      const r = await measure(s.bin, sizes[j] as Pick<Measures, "binaryKb" | "tarballKb">);
      s.runs.push(r);
      console.log(line(s.label, i, count, r));
    }
  }
  for (const s of sides) s.median = medians(s.runs);
  const [a, b] = sides as [Side, Side];
  const result: Result = {
    at: new Date().toISOString(),
    version: version ?? "",
    machine: {
      platform: process.platform,
      arch: process.arch,
      cpu: os.cpus()[0]?.model ?? "",
      cpus: os.cpus().length,
      memoryMb: Math.round(os.totalmem() / 1024 / 1024),
      node: process.version,
    },
    a,
    b,
  };
  const out = values.out ?? path.join(import.meta.dirname, ".out", `${result.at.replace(/[:.]/g, "-")}.json`);
  fs.mkdirSync(path.dirname(out), { recursive: true });
  fs.writeFileSync(out, `${JSON.stringify(result, null, 2)}\n`);
  console.log(`\n${compare(result)}\n`);
  console.log(out);
}
