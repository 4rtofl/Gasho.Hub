// Measures two gasho-hubs under the same load, in turn on the same machine, so that they can be compared
// (4rtofl/Gasho.Epic#788: the Laravel Go gasho-hub and the C# one). Each is started as the parity tests start one
// (tests/parity/lib/hub.ts): a temporary folder, a free port of the loopback, the same environment.
//
//   node tests/perf/run.ts --a <gasho-hub> --b <gasho-hub> [--a-label go] [--b-label csharp] [--runs 5] [--out <file>]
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
//                 server writes each to hub.db): deliveries per second, until the last browser has the last one
// - connectP99Ms  100 more browsers connecting at once, each until it has its snapshot: the 99th percentile
// - apiReqPerSec  5000 GETs of /api/health and of a browser's /api/me in turn, 10 at a time on connections kept alive
//                 (after 200 to warm up): requests per second
// - bigP50Ms      a transcript.page of 15 MB (the largest message is 16 MB) through the same round trip, 30 in a row
// - peakRssKb     its largest memory over the run, which the 15 MB pages raise (30 of them: with 10, when the garbage
//                 collector ran moved it by 20 % from run to run)
// - cpuMs         the CPU time it spent (user and system, every thread) from the first round trip to the last 15 MB page
//
// and, once for each gasho-hub, its size (binaryKb) and that of the tarball a release would have of it (tarballKb, as
// scripts/pack.ts packs it). The amounts of the load are fixed, so cpuMs is the CPU each needs for the same work.
//
// Beside them each run keeps what could make it unfair: the load average as it starts, how many CPU cores the
// machine's other processes kept busy over the load (otherCores: the machine's busy time less the Gasho server's and
// this process's), on Linux the share of the run's time some task waited for I/O (ioWait: hub.db is written, and
// startMs waits for its migrations), and how this process, the measuring side, spent each part of the load (its CPU
// time, and its event loop's utilization: near 1, the measuring side and not the Gasho server may be what limits the
// number). Before the runs each gasho-hub is started once, so that no first run reads it from the disk.
//
// It prints each run, writes them to --out (by default tests/perf/.out/<time>.json), and prints compare.ts's table.
// Linux and macOS: memory and CPU time are read from /proc on Linux, and from ps on macOS, where the largest memory is
// the largest of samples every 100 ms (proc.ts).
import { execFileSync, spawnSync } from "node:child_process";
import fs from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";
import { performance } from "node:perf_hooks";
import { parseArgs } from "node:util";
import { WebSocket } from "ws";
import { BINARY } from "../../scripts/native.ts";
import { Hub } from "../parity/lib/hub.ts";
import { Scene } from "../parity/lib/scenario.ts";
import { compare, format, MEASURES, median, medians, percentile, type Driver, type Measures, type Phase, type Result, type Run, type Side } from "./compare.ts";
import { ioStallUs, machineBusyMs, Proc, SUPPORTED } from "./proc.ts";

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

type Message = Record<string, unknown> & { type?: string };

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** A WebSocket peer that keeps nothing (unlike the parity tests' Peer, which records every message). */
class Client {
  private ws: WebSocket;
  private waiters: { want: (m: Message) => boolean; resolve: (m: Message) => void }[] = [];
  /** Called with every message no waiter took. */
  onMessage: (m: Message) => void = () => undefined;
  /** Called first with every message as it came: when it says true, the message is not read any further. */
  onRaw?: (data: Buffer) => boolean;
  readonly opened: Promise<void>;
  private readonly closed: Promise<void>;

  constructor(url: string, headers: Record<string, string> = {}) {
    // The measuring side's own work per message is kept small, so that it is not what limits the numbers: no check
    // that a text is UTF-8 (the parity tests check what the Gasho servers send).
    this.ws = new WebSocket(url, { headers, maxPayload: 64 * 1024 * 1024, skipUTF8Validation: true });
    // Listening from the start: a Gasho server sends a browser its snapshot as soon as it is open.
    this.ws.on("message", (data: Buffer) => {
      if (this.onRaw?.(data)) return;
      const m = JSON.parse(String(data)) as Message;
      const i = this.waiters.findIndex((w) => w.want(m));
      if (i >= 0) this.waiters.splice(i, 1)[0]?.resolve(m);
      else this.onMessage(m);
    });
    this.opened = new Promise((resolve, reject) => this.ws.once("open", () => resolve()).once("error", reject));
    // Once open, an error ends the connection, which is all that is wanted of it.
    this.ws.on("error", () => undefined);
    this.closed = new Promise((resolve) => this.ws.once("close", () => resolve()));
  }

  static async open(url: string, headers: Record<string, string> = {}): Promise<Client> {
    const c = new Client(url, headers);
    await c.opened;
    return c;
  }

  send(m: unknown): void {
    this.ws.send(JSON.stringify(m));
  }

  next(type: string, ms = 30_000): Promise<Message> {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error(`no ${type} in ${ms} ms`)), ms);
      timer.unref();
      this.waiters.push({ want: (m) => m.type === type, resolve: (m) => (clearTimeout(timer), resolve(m)) });
    });
  }

  /** Closes it as a page that is closed does, and waits until it is closed (or, after `ms`, drops it). */
  async end(ms = 5000): Promise<void> {
    this.ws.close();
    await Promise.race([this.closed, sleep(ms)]);
    this.ws.terminate();
  }

  close(): void {
    this.ws.terminate();
  }
}

/** A browser's page of `cookie`, connected and given its snapshot. */
async function page(hub: Hub, cookie: string): Promise<Client> {
  const c = new Client(`${hub.wsUrl}/ws/client`, { cookie });
  await Promise.all([c.opened, c.next("snapshot")]);
  return c;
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

/** What only an `event` has, whichever order a Gasho server writes its keys in. */
const EVENT = Buffer.from('"type":"event"');

/**
 * HOOKS hooks of the working server to `browsers`, until each has had every one: deliveries per second. The browsers
 * count the events without reading them, as there are ten times as many as the Gasho server reads.
 */
async function events(daemon: Client, browsers: Client[]): Promise<number> {
  const all = Promise.all(
    browsers.map(
      (c) =>
        new Promise<void>((resolve) => {
          let n = 0;
          c.onRaw = (data) => {
            if (!data.includes(EVENT)) return false;
            if (++n === HOOKS) resolve();
            return true;
          };
        }),
    ),
  );
  const t = performance.now();
  for (let i = 0; i < HOOKS; i++) daemon.send({ type: "hook", event: { sessionId: "s1", event: i % 2 ? "PostToolUse" : "PreToolUse", at: Date.now(), toolName: "Bash" } });
  let timer: NodeJS.Timeout | undefined;
  const late = new Promise<never>((_, reject) => (timer = setTimeout(() => reject(new Error(`not every browser had ${HOOKS} events in 60 s`)), 60_000)));
  await Promise.race([all, late]).finally(() => clearTimeout(timer));
  const perSec = (HOOKS * browsers.length) / ((performance.now() - t) / 1000);
  for (const c of browsers) c.onRaw = undefined;
  return perSec;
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

/** GETs of /api/health and /api/me in turn, API_AT_ONCE at a time on connections kept alive: requests per second. */
async function api(hub: Hub, cookie: string): Promise<number> {
  const agent = new http.Agent({ keepAlive: true, maxSockets: API_AT_ONCE });
  const get = (p: string) =>
    new Promise<void>((resolve, reject) => {
      const req = http.get({ host: "127.0.0.1", port: hub.port, path: p, agent, headers: p === "/api/me" ? { cookie } : {} }, (res) => {
        res.resume();
        if (res.statusCode !== 200) reject(new Error(`${p} answered ${res.statusCode}`));
        res.once("end", resolve).once("error", reject);
      });
      req.once("error", reject);
    });
  const many = async (count: number) => {
    let next = 0;
    const one = async () => {
      while (next < count) await get(next++ % 2 ? "/api/me" : "/api/health");
    };
    await Promise.all(Array.from({ length: API_AT_ONCE }, one));
  };
  try {
    await many(API_WARM);
    const t = performance.now();
    await many(API_COUNT);
    return API_COUNT / ((performance.now() - t) / 1000);
  } finally {
    agent.destroy();
  }
}

const cpuOf = (u: NodeJS.CpuUsage) => (u.user + u.system) / 1000;

/** One run of the gasho-hub at `bin`; `sizes` are its own, measured once. */
async function once(bin: string, sizes: Pick<Measures, "binaryKb" | "tarballKb">): Promise<Run> {
  const loadavg = os.loadavg();
  const began = performance.now();
  const io0 = ioStallUs();
  const scene = new Scene();
  const clients: Client[] = [];
  let proc: Proc | undefined;
  try {
    const hub = await Hub.create({ bin });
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
    const browser = await page(hub, b.cookie);
    clients.push(browser);
    await sleep(2000);
    const idleRssKb = proc.rssKb();

    const driver = {} as Record<Phase, Driver>;
    const part = async <T>(phase: Phase, fn: () => Promise<T>): Promise<T> => {
      const t = performance.now();
      const cpu = process.cpuUsage();
      const elu = performance.eventLoopUtilization();
      const r = await fn();
      driver[phase] = { ms: performance.now() - t, cpuMs: cpuOf(process.cpuUsage(cpu)), elu: performance.eventLoopUtilization(elu).utilization };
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
    const browsers = [browser];
    for (let i = 1; i < BROWSERS; i++) {
      const c = await page(hub, b.cookie);
      clients.push(c);
      browsers.push(c);
    }
    const eventsPerSec = await part("events", () => events(daemon, browsers));
    const connect = (await part("connect", () => connects(hub, b.cookie))).sort((x, y) => x - y);
    const apiReqPerSec = await part("api", () => api(hub, b.cookie));
    const big = [{ uuid: "u1", role: "assistant", blocks: [{ type: "text", text: "a".repeat(BIG_BYTES) }] }];
    const bigTook = await part("big", () => roundTrips(browser, daemon, m.id, BIG_COUNT, big));

    const cpuMs = proc.cpuMs() - cpu0;
    const others = machineBusyMs() - busy0 - cpuMs - cpuOf(process.cpuUsage(node0));
    const io1 = ioStallUs();
    return {
      measures: {
        startMs,
        idleRssKb,
        rttP50Ms: percentile(rtt, 50),
        rttP99Ms: percentile(rtt, 99),
        eventsPerSec,
        bigP50Ms: median(bigTook),
        peakRssKb: proc.peakKb(),
        cpuMs,
        connectP99Ms: percentile(connect, 99),
        apiReqPerSec,
        ...sizes,
      },
      loadavg,
      otherCores: Math.max(0, others / (performance.now() - t0)),
      ioWait: io0 === undefined || io1 === undefined ? undefined : (io1 - io0) / ((performance.now() - began) * 1000),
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
  const usage = "usage: node tests/perf/run.ts --a <gasho-hub> --b <gasho-hub> [--a-label <name>] [--b-label <name>] [--runs 5] [--out <file>]";
  const { values } = parseArgs({
    options: {
      a: { type: "string" },
      b: { type: "string" },
      "a-label": { type: "string", default: "a" },
      "b-label": { type: "string", default: "b" },
      runs: { type: "string", default: "5" },
      out: { type: "string" },
    },
  });
  const count = Number(values.runs);
  if (!values.a || !values.b || !Number.isInteger(count) || count < 1) {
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
    const hub = await Hub.create({ bin: s.bin });
    try {
      await hub.start();
    } finally {
      await hub.dispose();
    }
  }
  for (let i = 1; i <= count; i++) {
    for (const [j, s] of sides.entries()) {
      const r = await once(s.bin, sizes[j] as Pick<Measures, "binaryKb" | "tarballKb">);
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
