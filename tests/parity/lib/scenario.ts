// A scenario of the parity tests: it drives a Gasho server from outside (HTTP, WebSocket, its command line) and
// records what each party saw, one list per party (an HTTP client, the command line, each WebSocket peer, and the facts
// the scenario derives). Lists are per party because the order between parties is not fixed; within one it is.
//
// PARITY_MODE=record (with the TypeScript gasho-hub) runs each scenario twice, checks that both runs recorded the same,
// and writes recordings/<file>/<name>.json. PARITY_MODE=check (the default) runs it once and compares with that file;
// on a difference it writes what it recorded to .out/ and fails with where they first differ.
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { WebSocket } from "ws";
import { Hub, IMPL, type HubOptions } from "./hub.ts";
import { canonical, firstDifference, Normalizer } from "./normalize.ts";

const ROOT = path.resolve(import.meta.dirname, "..");
const MODE = process.env.PARITY_MODE === "record" ? "record" : "check";

const WAIT_MS = 5_000;

type Entry = Record<string, unknown>;

export class Recording {
  parties = new Map<string, Entry[]>();
  add(party: string, e: Entry): void {
    let list = this.parties.get(party);
    if (!list) this.parties.set(party, (list = []));
    list.push(e);
  }
}

type Message = Record<string, unknown> & { type?: string };
type Match = string | ((m: Message) => boolean);
const matches = (m: Message, want?: Match) => !want || (typeof want === "string" ? m.type === want : want(m));

/** A WebSocket peer of the Gasho server: a fake gasho-daemon or a fake browser. */
export class Peer {
  private ws: WebSocket;
  private queue: Message[] = [];
  private waiters: { want?: Match; resolve: (m: Message) => void }[] = [];
  private ignored: Set<string>;
  lastMessageAt = Date.now();
  readonly opened: Promise<"open" | number>;
  readonly closed: Promise<number>;

  private rec: Recording;
  readonly name: string;

  constructor(rec: Recording, name: string, url: string, headers: Record<string, string>, ignore: string[] = []) {
    this.rec = rec;
    this.name = name;
    this.ignored = new Set(ignore);
    this.ws = new WebSocket(url, { headers, maxPayload: 64 * 1024 * 1024 });
    this.opened = new Promise((resolve) => {
      this.ws.once("open", () => resolve("open"));
      this.ws.once("unexpected-response", (_req, res) => {
        rec.add(name, { refused: res.statusCode });
        resolve(res.statusCode ?? 0);
      });
      this.ws.once("error", () => resolve(0));
    });
    this.closed = new Promise((resolve) => this.ws.once("close", (code) => {
      rec.add(name, { closed: code });
      resolve(code);
    }));
    this.ws.on("message", (data) => {
      this.lastMessageAt = Date.now();
      const m = JSON.parse(String(data)) as Message;
      if (m.type && this.ignored.has(m.type)) return;
      rec.add(name, { in: m });
      const i = this.waiters.findIndex((w) => matches(m, w.want));
      if (i >= 0) {
        const [w] = this.waiters.splice(i, 1);
        w?.resolve(m);
      } else this.queue.push(m);
    });
  }

  /**
   * Sends a message (a Buffer is sent as it is, as a text frame: one that is not UTF-8). `recorded`, when given, is
   * recorded in its place: what stands for a message too large to keep in a recording.
   */
  send(m: unknown, recorded?: unknown): void {
    this.rec.add(this.name, { out: recorded ?? (Buffer.isBuffer(m) ? { bytes: [...m] } : m) });
    this.ws.send(Buffer.isBuffer(m) ? m : JSON.stringify(m), { binary: false });
  }

  /** The next message not taken yet that matches (by type or a test), waiting for it. Others stay for later. */
  next(want?: Match, ms = WAIT_MS): Promise<Message> {
    const i = this.queue.findIndex((m) => matches(m, want));
    if (i >= 0) return Promise.resolve(this.queue.splice(i, 1)[0] as Message);
    return new Promise((resolve, reject) => {
      const w = { want, resolve: (m: Message) => (clearTimeout(timer), resolve(m)) };
      const timer = setTimeout(() => {
        this.waiters.splice(this.waiters.indexOf(w), 1);
        reject(new Error(`${this.name}: no ${typeof want === "string" ? want : "matching message"} in ${ms} ms`));
      }, ms);
      this.waiters.push(w);
    });
  }

  /** The messages received and not taken yet; they are recorded either way. */
  pending(): Message[] {
    return [...this.queue];
  }

  close(): void {
    this.ws.close();
  }

  terminate(): void {
    this.ws.terminate();
  }
}

export interface Device {
  id: string;
  name: string;
}
export interface Browser extends Device {
  cookie: string;
}
export interface Machine extends Device {
  token: string;
}

/** What a scenario is given. */
export class Scene {
  readonly rec = new Recording();
  readonly hubs: Hub[] = [];
  private peers: Peer[] = [];
  private literals: Record<string, string> = {};

  /** A Gasho server of its own, started unless told not to. */
  async hub(opts: HubOptions & { start?: boolean } = {}): Promise<Hub> {
    const hub = await Hub.create(opts);
    this.hubs.push(hub);
    const n = this.hubs.length;
    this.literals[hub.dir] = `<dir-${n}>`;
    this.literals[`127.0.0.1:${hub.port}`] = `<host-${n}>`;
    this.literals[`localhost:${hub.port}`] = `<host-${n}>`;
    const version = hub.cli(["version"]).stdout.trim();
    if (version) this.literals[version] = "<hub-version>";
    if (opts.start !== false) await hub.start();
    return hub;
  }

  /** Something the scenario worked out, recorded as it is (after placeholders). */
  fact(name: string, value: unknown): void {
    this.rec.add("facts", { [name]: value });
  }

  /** An HTTP request, recorded with its answer. A JSON body is sent as JSON. */
  async http(hub: Hub, method: string, p: string, opts: { headers?: Record<string, string>; body?: unknown; json?: boolean; as?: string } = {}) {
    const headers: Record<string, string> = { ...opts.headers };
    let body: string | undefined;
    if (opts.body !== undefined) {
      body = typeof opts.body === "string" ? opts.body : JSON.stringify(opts.body);
      if (opts.json !== false && !Object.keys(headers).some((k) => k.toLowerCase() === "content-type")) headers["content-type"] = "application/json";
    }
    const res = await fetch(`${hub.url}${p}`, { method, headers, body, redirect: "manual" });
    const buf = Buffer.from(await res.arrayBuffer());
    const type = res.headers.get("content-type") ?? "";
    let resBody: unknown;
    if (type.includes("json")) {
      try {
        resBody = JSON.parse(buf.toString("utf8"));
      } catch {
        resBody = { text: buf.toString("utf8") };
      }
    } else resBody = buf.length > 2000 ? { bytes: buf.length } : buf.toString("utf8");
    const kept: Record<string, string> = {};
    for (const h of ["content-type", "cache-control", "set-cookie", "x-content-type-options", "content-range", "accept-ranges", "content-security-policy", "location"]) {
      const v = res.headers.get(h);
      if (v !== null) kept[h] = v;
    }
    this.rec.add(opts.as ?? "http", { req: { method, path: p, headers: opts.headers ?? {}, body: opts.body }, res: { status: res.status, headers: kept, body: resBody } });
    return { status: res.status, headers: res.headers, body: resBody as Record<string, unknown> & unknown[] };
  }

  /** A command of the server's command line, recorded with what it printed and how it ended. */
  cli(hub: Hub, args: string[], env: Record<string, string> = {}) {
    const r = hub.cli(args, env);
    // The usage is written for people, and names the command as it was run: only that it was shown is compared
    // (differences.md).
    const stderr = r.stderr.startsWith("usage:") ? "<usage>" : r.stderr;
    this.rec.add("cli", { args, code: r.code, stdout: r.stdout, stderr });
    return r;
  }

  private codes = 0;

  /**
   * A pairing code from the command line (`pair`), not recorded: a scenario's setup. The code and the sloppy ways of
   * writing it that the Gasho server takes (lower case, spaces, no hyphen) become `<pair-N…>` in the recording.
   */
  code(hub: Hub): string {
    const r = hub.cli(["pair"]);
    const m = /registration code: (\S+)/.exec(r.stdout);
    if (!m?.[1]) throw new Error(`pair printed no code: ${r.stdout}${r.stderr}`);
    const code = m[1];
    const n = ++this.codes;
    const bare = code.replace("-", "");
    this.secret(code, `<pair-${n}>`);
    this.secret(bare, `<pair-${n}:no-hyphen>`);
    this.secret(code.toLowerCase(), `<pair-${n}:lower>`);
    this.secret(bare.toLowerCase(), `<pair-${n}:lower-no-hyphen>`);
    this.secret(code.toLowerCase().replace("-", " "), `<pair-${n}:lower-spaced>`);
    return code;
  }

  /** A value to write as `name` wherever it appears in the recording (a token, a code). */
  secret(value: string, name: string): void {
    this.literals[value] = name;
  }

  /** Registers a browser with a code from the command line, recorded under `setup`. */
  async browser(hub: Hub, name = "iPhone"): Promise<Browser> {
    const r = await this.http(hub, "POST", "/api/pair", { body: { code: this.code(hub), kind: "browser", name }, as: "setup" });
    assert.equal(r.status, 201, `pairing ${name}`);
    const cookie = (r.headers.get("set-cookie") ?? "").split(";")[0] ?? "";
    this.secret(cookie.slice(cookie.indexOf(".") + 1), `<browser-token:${name}>`);
    return { id: String(r.body.deviceId), name, cookie };
  }

  /** Registers a working server with a code from the command line, recorded under `setup`. */
  async machine(hub: Hub, name = "ubuntu"): Promise<Machine> {
    const r = await this.http(hub, "POST", "/api/pair", { body: { code: this.code(hub), kind: "machine", name }, as: "setup" });
    assert.equal(r.status, 201, `pairing ${name}`);
    this.secret(String(r.body.token), `<machine-token:${name}>`);
    return { id: String(r.body.deviceId), name, token: String(r.body.token) };
  }

  /** A WebSocket peer, as `name` in the recording. */
  async peer(name: string, url: string, headers: Record<string, string> = {}, ignore: string[] = []): Promise<Peer> {
    const p = new Peer(this.rec, name, url, headers, ignore);
    this.peers.push(p);
    await p.opened;
    return p;
  }

  /** A fake gasho-daemon of `m`, connected and welcomed (hello with `version`). */
  async daemon(hub: Hub, m: Machine, opts: { name?: string; version?: string; ignore?: string[] } = {}): Promise<Peer> {
    const d = await this.peer(opts.name ?? `daemon:${m.name}`, `${hub.wsUrl}/ws/daemon`, {}, opts.ignore);
    d.send({ type: "hello", machineId: m.id, token: m.token, daemonVersion: opts.version ?? "0.41.0" });
    await d.next("welcome");
    return d;
  }

  /** A fake browser page of `b`, connected and given its snapshot. */
  async client(hub: Hub, b: Browser, opts: { name?: string; ignore?: string[] } = {}): Promise<Peer> {
    const c = await this.peer(opts.name ?? `browser:${b.name}`, `${hub.wsUrl}/ws/client`, { cookie: b.cookie }, opts.ignore);
    await c.next("snapshot");
    return c;
  }

  /** Waits until no peer has received anything for `ms`, so that what the server still sends is recorded. */
  async settle(ms = 300): Promise<void> {
    for (;;) {
      const last = Math.max(0, ...this.peers.map((p) => p.lastMessageAt));
      const wait = last + ms - Date.now();
      if (wait <= 0) return;
      await new Promise((r) => setTimeout(r, wait));
    }
  }

  normalized(): Record<string, unknown> {
    const n = new Normalizer({ literals: this.literals });
    const out: Record<string, unknown> = {};
    for (const [party, list] of [...this.rec.parties.entries()].sort((a, b) => a[0].localeCompare(b[0]))) out[party] = n.value(list);
    return out;
  }

  private disposers: (() => Promise<void>)[] = [];

  /** Something of the scenario's own (a fake service) to close when it ends, after its Gasho servers. */
  onDispose(close: () => Promise<void>): void {
    this.disposers.push(close);
  }

  async dispose(): Promise<void> {
    for (const p of this.peers) p.terminate();
    for (const h of this.hubs) await h.dispose();
    for (const close of this.disposers) await close();
  }
}

/** A failing scenario shows what the server printed. */
function withLogs(scene: Scene, e: unknown): Error {
  const logs = scene.hubs.map((h, i) => `--- Gasho server ${i + 1} ---\n${h.log.slice(-4000)}`).join("\n");
  return new Error(`${e instanceof Error ? e.stack : String(e)}\n${logs}`);
}

/**
 * What the Laravel Go gasho-hub says differently on purpose (differences.md) is set aside before comparing, in both the
 * recording and what was seen: the update of the Gasho server itself in its ServerInfo (the object with `pluginApi`).
 */
function allowDifferences(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(allowDifferences);
  if (!v || typeof v !== "object") return v;
  const o = v as Record<string, unknown>;
  const out: Record<string, unknown> = {};
  for (const [k, x] of Object.entries(o)) out[k] = allowDifferences(x);
  if ("pluginApi" in o && "version" in o && "update" in o) out.update = "<the Gasho server's own update: differences.md>";
  // /api/health's protocol (Gasho.Hub#28): the TypeScript gasho-hub has none. differences.md.
  if ("ok" in o && "version" in o && Object.keys(o).length <= 3) delete out.protocol;
  if (IMPL === "go" && unreadableByGo(o)) {
    out.res = { ...(out.res as Record<string, unknown>), body: GO_UNREADABLE };
  }
  return out;
}

const GO_UNREADABLE = "<a request line Go's net/http cannot read: differences.md>";

/**
 * Whether an HTTP exchange's request line has a URL that Go's url.ParseRequestURI cannot read (a "%" in its path not
 * followed by two hex digits): the Go gasho-hub's net/http answers it 400 before any handler, whatever the recording
 * has. Decided by the request alone, whatever the path.
 */
function unreadableByGo(o: Record<string, unknown>): boolean {
  const req = o.req as { path?: unknown } | undefined;
  return typeof req?.path === "string" && "res" in o && /%(?![0-9A-Fa-f]{2})/.test(req.path.split("?")[0] ?? "");
}

/**
 * How to put gasho-daemon in by hand, as the TypeScript gasho-hub says it (npm), for what the Laravel Go one says
 * (install.sh, Gasho.Hub#39): the command a working server is told to run, and the reasons that name it. differences.md.
 */
const DAEMON_INSTALL_AS_GO = new Map<string, string>([
  ["npx @4rtofl/gasho-daemon@latest service install", "curl -fsSL https://gasho.4rtofl.org/daemon/install.sh | sh"],
  ["この working server の gasho-daemon は古いため、Gasho からは更新できません。working server で npx @4rtofl/gasho-daemon@latest service install を実行してください。",
    "この working server の gasho-daemon は古いため、Gasho からは更新できません。working server で curl -fsSL https://gasho.4rtofl.org/daemon/install.sh | sh を実行してください。"],
  ["この working server の gasho-daemon は、パッケージの名前が変わる前の版のため、Gasho からは更新できません。working server の npm の設定に @4rtofl:registry=https://npm.pkg.github.com を足してから、このコマンドを一度実行してください。これからは Gasho から更新できます。",
    "この working server の gasho-daemon は、パッケージの名前が変わる前の版のため、Gasho からは更新できません。working server でこのコマンドを一度実行してください。これからは Gasho から更新できます。"],
]);

/**
 * The recording as the Go gasho-hub is to answer it (PARITY_IMPL=go only): to a request whose request line Go cannot
 * read (unreadableByGo), whatever was recorded (a 400 "bad request" or a 404 "not found", as the path goes), it answers
 * 400 with a line of text. What the Go gasho-hub answered is compared as it is: its status and its headers
 * must be these (its body is let go by allowDifferences). And it tells how to put gasho-daemon in by install.sh, not npm
 * (DAEMON_INSTALL_AS_GO). differences.md.
 */
function asGoAnswers(v: unknown): unknown {
  if (IMPL !== "go") return v;
  if (typeof v === "string") return DAEMON_INSTALL_AS_GO.get(v) ?? v;
  if (Array.isArray(v)) return v.map(asGoAnswers);
  if (!v || typeof v !== "object") return v;
  const o = v as Record<string, unknown>;
  const out: Record<string, unknown> = {};
  for (const [k, x] of Object.entries(o)) out[k] = asGoAnswers(x);
  if (unreadableByGo(o)) out.res = { status: 400, headers: { "content-type": "text/plain; charset=utf-8" }, body: GO_UNREADABLE };
  return out;
}

/**
 * A peer's messages as two lists, what it received (`in`, with how it closed) and what it sent (`out`), each in its
 * order. Whether a message the scenario did not wait for came before or after the scenario's next message is timing in
 * the test's own process, not something the Gasho server decides: two Gasho servers that send the same messages in the
 * same order can be recorded in different interleavings. (A recording keeps them interleaved, as they were seen.)
 */
function byDirection(parties: unknown): unknown {
  if (!parties || typeof parties !== "object") return parties;
  const out: Record<string, unknown> = {};
  for (const [party, list] of Object.entries(parties as Record<string, unknown>)) {
    if (!Array.isArray(list) || !list.some((e) => e && typeof e === "object" && ("in" in e || "out" in e))) {
      out[party] = list;
      continue;
    }
    const sent = list.filter((e) => e && typeof e === "object" && "out" in e);
    const received = list.filter((e) => !(e && typeof e === "object" && "out" in e));
    out[party] = { received, sent };
  }
  return out;
}

/** What the Gasho servers of the last run printed, shown when its recording differs. */
let lastLogs = "";

async function runOnce(fn: (s: Scene) => Promise<void>): Promise<Record<string, unknown>> {
  const scene = new Scene();
  try {
    await fn(scene);
    await scene.settle();
    return scene.normalized();
  } catch (e) {
    throw withLogs(scene, e);
  } finally {
    await scene.dispose();
    lastLogs = scene.hubs.map((h, i) => `--- Gasho server ${i + 1} ---\n${h.log.slice(-4000)}`).join("\n");
  }
}

/**
 * A scenario made from one test of 4rtofl/Gasho's apps/hub/test (`source` is "<file>:<line>" at the commit in
 * ts-hub/COMMIT), recorded as recordings/<file>/<line>.json.
 */
export function scenario(
  source: string,
  title: string,
  fn: (s: Scene) => Promise<void>,
  opts: { timeout?: number; notInGo?: string } = {},
): void {
  const [file = "", line = ""] = source.split(":");
  const out = path.join(ROOT, "recordings", file.replace(/\.test\.ts$/, ""), `${line}.json`);
  // What the Laravel Go gasho-hub does not do on purpose (notInGo says why: differences.md) is recorded, not compared.
  const skip = IMPL === "go" && MODE !== "record" && opts.notInGo ? `not in the Laravel Go gasho-hub: ${opts.notInGo}` : false;
  test(`${source} ${title}`, { timeout: opts.timeout ?? 120_000, skip }, async () => {
    if (MODE === "record") {
      assert.equal(IMPL, "ts", "recordings are made with the TypeScript gasho-hub");
      const a = await runOnce(fn);
      const b = await runOnce(fn);
      const d = firstDifference(a, b);
      if (d) assert.fail(`two runs recorded differently at ${d.at}: ${canonical(d.expected)} / ${canonical(d.actual)}`);
      fs.mkdirSync(path.dirname(out), { recursive: true });
      fs.writeFileSync(out, `${canonical({ source, title, parties: a })}\n`);
      return;
    }
    const got = await runOnce(fn);
    const want = (JSON.parse(fs.readFileSync(out, "utf8")) as { parties: unknown }).parties;
    const d = firstDifference(byDirection(allowDifferences(asGoAnswers(want))), byDirection(allowDifferences(got)));
    if (d) {
      const actual = path.join(ROOT, ".out", IMPL, path.relative(path.join(ROOT, "recordings"), out));
      fs.mkdirSync(path.dirname(actual), { recursive: true });
      fs.writeFileSync(actual, `${canonical({ source, title, parties: got })}\n`);
      assert.fail(`differs from the recording at ${d.at}: expected ${canonical(d.expected)}, got ${canonical(d.actual)} (all of it: ${actual})\n${lastLogs}`);
    }
  });
}
