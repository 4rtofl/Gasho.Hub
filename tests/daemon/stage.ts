// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// A Gasho server of this source (tests/parity/lib/hub.ts), a published gasho-daemon with its mock agents
// (GASHO_MOCK_AGENTS=1: Gasho.Daemon's docs/mock-agents.md; no AI and no login), and a screen: a client that registers
// and connects as an app does (/api/pair, /ws/client). All of it is in one temporary folder, on free ports of the
// loopback: the gasho-hub and gasho-daemon of the machine it runs on are neither read nor stopped.
import { spawn, spawnSync, type ChildProcess } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { freePort, Hub } from "../parity/lib/hub.ts";
import { Client, type Message, sleep } from "../perf/client.ts";

/** Generous: a runner may be busy. */
const WAIT_MS = 60_000;

export interface Session {
  sessionId: string;
  cwd: string;
  status: string;
  permissionRequests?: { id: string; toolName: string; input: string; summary?: string }[];
}

export interface Machine {
  id: string;
  name: string;
  connected: boolean;
  daemonVersion?: string;
  canLaunch?: boolean;
  sessions: Session[];
}

export interface Entry {
  uuid: string;
  role: string;
  blocks: { type: string; text?: string; content?: string; isError?: boolean }[];
}

interface CommandResult {
  ok: boolean;
  error?: string;
  sessionId?: string;
}

/** Waits until `get` gives something, or fails with what it waited for. */
export async function until<T>(what: string, get: () => T | undefined | false, ms = WAIT_MS): Promise<T> {
  const end = Date.now() + ms;
  for (;;) {
    const got = get();
    if (got) return got;
    if (Date.now() > end) throw new Error(`waited ${ms / 1000} s for ${what}`);
    await sleep(50);
  }
}

/** What an app shows: the working servers and the conversations, as the Gasho server tells them. */
export class Screen {
  readonly machines = new Map<string, Machine>();
  readonly transcripts = new Map<string, Entry[]>();
  private results = new Map<string, CommandResult>();
  private snapshot = false;
  private asked = 0;
  private client: Client;

  private constructor(client: Client) {
    this.client = client;
    client.onMessage = (m) => this.take(m);
  }

  static async open(hub: Hub, cookie: string): Promise<Screen> {
    const screen = new Screen(new Client(`${hub.wsUrl}/ws/client`, { cookie }));
    await screen.client.opened;
    await until("the snapshot", () => screen.snapshot);
    // Told to the gasho-daemon (app.features), which may be one of before it.
    screen.client.send({ type: "features", features: ["session.trustFolder"] });
    return screen;
  }

  private take(m: Message): void {
    switch (m.type) {
      case "snapshot":
        for (const machine of m.machines as Machine[]) this.machines.set(machine.id, machine);
        this.snapshot = true;
        break;
      case "machine":
        this.machines.set((m.machine as Machine).id, m.machine as Machine);
        break;
      case "transcript.page":
        this.transcripts.set(m.sessionId as string, m.entries as Entry[]);
        break;
      case "transcript.append": {
        // An entry sent again (a reply being written) takes the place of the one before.
        const entries = this.transcripts.get(m.sessionId as string) ?? [];
        for (const e of m.entries as Entry[]) {
          const at = entries.findIndex((old) => old.uuid === e.uuid);
          if (at >= 0) entries[at] = e;
          else entries.push(e);
        }
        this.transcripts.set(m.sessionId as string, entries);
        break;
      }
      case "command.result":
        this.results.set(m.requestId as string, m.result as CommandResult);
        break;
    }
  }

  session(machine: string, sessionId: string): Session | undefined {
    return this.machines.get(machine)?.sessions.find((s) => s.sessionId === sessionId);
  }

  /** The texts of a conversation by `role`, the oldest first. */
  texts(sessionId: string, role: string): string[] {
    return (this.transcripts.get(sessionId) ?? []).filter((e) => e.role === role).flatMap((e) => e.blocks.flatMap((b) => b.text ?? []));
  }

  /** Sends a command to a working server, and gives its result; one that is not ok fails. */
  async command(machine: string, command: Record<string, unknown> & { type: string }): Promise<CommandResult> {
    const requestId = `e2e-${++this.asked}`;
    this.client.send({ ...command, requestId, machine });
    const result = await until(`the result of ${command.type}`, () => this.results.get(requestId));
    if (!result.ok) throw new Error(`${command.type}: ${JSON.stringify(result)}`);
    return result;
  }

  /** Opens a conversation, as a screen that shows it does: its latest page, then what is added to it. */
  async openTranscript(machine: string, sessionId: string): Promise<void> {
    this.transcripts.delete(sessionId);
    this.client.send({ type: "transcript.get", machine, sessionId, limit: 80, turns: true });
    await until(`the conversation of ${sessionId}`, () => this.transcripts.has(sessionId));
  }

  /** Starts a session in `cwd` and opens its conversation. */
  async launch(machine: string, cwd: string): Promise<string> {
    const { sessionId } = await this.command(machine, { type: "session.launch", cwd, trust: true });
    if (!sessionId) throw new Error("session.launch gave no session");
    await until(`the session ${sessionId} in the list`, () => this.session(machine, sessionId));
    await this.openTranscript(machine, sessionId);
    return sessionId;
  }

  close(): void {
    this.client.close();
  }
}

/** A gasho-daemon, registered with a code and running. */
export class Daemon {
  readonly machineId: string;
  /** Its daemon.json. */
  readonly file: string;
  log = "";
  private readonly proc: ChildProcess;
  private readonly exited: Promise<void>;

  constructor(bin: string, env: Record<string, string>, machineId: string) {
    this.machineId = machineId;
    this.file = env.GASHO_DAEMON_CONFIG;
    this.proc = spawn(bin, ["run"], { env, stdio: ["ignore", "pipe", "pipe"] });
    this.proc.stdout?.on("data", (d) => (this.log += String(d)));
    this.proc.stderr?.on("data", (d) => (this.log += String(d)));
    this.exited = new Promise((r) => this.proc.once("close", () => r()));
  }

  /** The URL of the Gasho server it keeps. */
  get server(): string {
    return (JSON.parse(fs.readFileSync(this.file, "utf8")) as { server: string }).server;
  }

  get pid(): number | undefined {
    return this.proc.exitCode === null && this.proc.signalCode === null ? this.proc.pid : undefined;
  }

  async stop(): Promise<void> {
    this.proc.kill("SIGTERM");
    const killed = setTimeout(() => this.proc.kill("SIGKILL"), 10_000);
    await this.exited;
    clearTimeout(killed);
  }
}

export class Stage {
  readonly hub: Hub;
  readonly daemons: Daemon[] = [];
  private readonly daemonBin: string;
  private readonly screens: Screen[] = [];

  private constructor(hub: Hub, daemonBin: string) {
    this.hub = hub;
    this.daemonBin = daemonBin;
  }

  static async open(o: { hub: string; daemon: string; env?: Record<string, string> }): Promise<Stage> {
    // gasho-web's port (7740) is left alone unless a test gives another: a Gasho may run on this machine.
    const hub = await Hub.create({ bin: o.hub, env: { GASHO_WEB_PORT: "0", ...o.env } });
    const stage = new Stage(hub, o.daemon);
    try {
      await hub.start();
    } catch (e) {
      await stage.dispose();
      throw e;
    }
    return stage;
  }

  /** The folder the sessions start in. */
  get work(): string {
    return path.join(this.hub.dir, "home", "work");
  }

  /** A registration code, as `gasho-hub pair` prints it. */
  pairingCode(kind: "browser" | "machine"): string {
    const { stdout, stderr } = this.hub.cli(["pair", "--kind", kind]);
    const code = /^registration code: (\S+)$/m.exec(stdout)?.[1];
    if (!code) throw new Error(`gasho-hub pair printed no code: ${stdout}${stderr}`);
    return code;
  }

  /** Registers an app with a code, and gives its cookie. */
  async register(name: string): Promise<string> {
    const res = await fetch(`${this.hub.url}/api/pair`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ code: this.pairingCode("browser"), kind: "browser", name }),
    });
    if (res.status !== 201) throw new Error(`POST /api/pair: ${res.status} ${await res.text()}`);
    return (res.headers.get("set-cookie") ?? "").split(";")[0] ?? "";
  }

  async screen(cookie: string): Promise<Screen> {
    const screen = await Screen.open(this.hub, cookie);
    this.screens.push(screen);
    return screen;
  }

  /**
   * Registers a gasho-daemon with a code (`gasho-daemon register`) and runs it. `server`: the URL it was registered with
   * and keeps (daemon.json), when that is not the Gasho server's own any more.
   */
  async startDaemon(name: string, server?: string): Promise<Daemon> {
    const home = path.join(this.hub.dir, "home");
    // Short: the socket of a session's terminal is in it, and a socket's path has a limit.
    const state = path.join(this.hub.dir, `d${this.daemons.length + 1}`);
    fs.mkdirSync(state);
    fs.mkdirSync(this.work, { recursive: true });
    const env: Record<string, string> = {
      PATH: "/usr/local/bin:/usr/bin:/bin",
      HOME: home,
      SHELL: "/bin/sh",
      LANG: "C.UTF-8",
      TZ: "UTC",
      XDG_CONFIG_HOME: path.join(state, "config"),
      XDG_DATA_HOME: path.join(state, "data"),
      XDG_CACHE_HOME: path.join(state, "cache"),
      GASHO_DAEMON_CONFIG: path.join(state, "daemon.json"),
      GASHO_HOOK_PORT: String(await freePort()),
      GASHO_POLL_MS: "500",
      GASHO_PLUGINS: "none",
      GASHO_GH_BIN: "/bin/false",
      GASHO_MOCK_AGENTS: "1",
      GASHO_MOCK_AGENTS_FOLDER: this.work,
      GASHO_MOCK_AGENTS_DELAY_MS: "10",
    };
    const r = spawnSync(this.daemonBin, ["register", "--server", this.hub.url, "--code", this.pairingCode("machine"), "--name", name], { env, encoding: "utf8", timeout: 30_000 });
    if (r.status !== 0) throw new Error(`gasho-daemon register ended with ${r.status}: ${r.stdout}${r.stderr}`);
    const file = path.join(state, "daemon.json");
    const kept = JSON.parse(fs.readFileSync(file, "utf8")) as { machineId: string; server: string };
    const { machineId } = kept;
    if (server) fs.writeFileSync(file, JSON.stringify({ ...kept, server }));
    const daemon = new Daemon(this.daemonBin, env, machineId);
    this.daemons.push(daemon);
    return daemon;
  }

  /** What both said. */
  logs(): string {
    return [`--- gasho-hub\n${this.hub.log}`, ...this.daemons.map((d, i) => `--- gasho-daemon ${i + 1}\n${d.log}`)].join("\n");
  }

  async dispose(): Promise<void> {
    for (const s of this.screens) s.close();
    for (const d of this.daemons) await d.stop();
    // The terminals of the sessions outlive gasho-daemon: theirs are the ones with this folder in their command line.
    spawnSync("pkill", ["-KILL", "-f", `${this.hub.dir}/`]);
    await this.hub.dispose();
  }
}

/** Runs `body` with a stage. When it fails, what gasho-hub and gasho-daemon said is shown (`say`) before it is gone. */
export async function onStage(stage: Pick<Stage, "logs" | "dispose">, body: () => Promise<void>, say: (text: string) => void = (text) => console.error(text)): Promise<void> {
  try {
    await body();
  } catch (e) {
    say(stage.logs());
    throw e;
  } finally {
    await stage.dispose();
  }
}
