// A Gasho server under test, in a temporary folder of its own (its database, plugins, caches, HOME), on a free port of
// the loopback. Which one is chosen by PARITY_IMPL: "go" (the default when checking) runs the Laravel Go gasho-hub,
// the program PARITY_HUB_BIN (go/bin/parity/gasho-hub by default: docs/development.md builds it); "ts" (always when
// recording) runs the TypeScript gasho-hub fetched by ts-hub/prepare.ts. Both are driven only from outside: HTTP,
// WebSocket and their command line, with the same environment.
import { spawn, spawnSync, type ChildProcess } from "node:child_process";
import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { prepare, TS_HUB_CLI } from "../ts-hub/prepare.ts";

export type Impl = "ts" | "go";
export const IMPL: Impl = process.env.PARITY_IMPL === "ts" || process.env.PARITY_MODE === "record" ? "ts" : "go";
/** The Laravel Go gasho-hub to run, built with the version 1.0.0-dev (docs/development.md). */
export const HUB_BIN = process.env.PARITY_HUB_BIN || path.resolve(import.meta.dirname, "../../../go/bin/parity/gasho-hub");

function command(): string[] {
  if (IMPL === "go") {
    if (!fs.existsSync(HUB_BIN)) throw new Error(`${HUB_BIN} is not there: build the Laravel Go gasho-hub (docs/development.md), or set PARITY_HUB_BIN`);
    return [HUB_BIN];
  }
  prepare();
  return [process.execPath, "--disable-warning=ExperimentalWarning", TS_HUB_CLI];
}

export async function freePort(): Promise<number> {
  const s = net.createServer();
  await new Promise<void>((r) => s.listen(0, "127.0.0.1", () => r()));
  const { port } = s.address() as net.AddressInfo;
  await new Promise<void>((r) => s.close(() => r()));
  return port;
}

export interface HubOptions {
  /** More environment (GASHO_ALLOW_NETS, GASHO_WEB_DIST, …) over the defaults below. */
  env?: Record<string, string>;
}

export interface CliResult {
  code: number | null;
  stdout: string;
  stderr: string;
}

export class Hub {
  readonly dir: string;
  readonly port: number;
  readonly env: Record<string, string>;
  private proc?: ChildProcess;
  private exited?: Promise<number | null>;
  /** What the server printed, for reading when a scenario fails; never compared. */
  log = "";
  /** How long the last `start` took until /api/health answered (tests/perf measures it; never compared). */
  readyMs = 0;

  private constructor(dir: string, port: number, env: Record<string, string>) {
    this.dir = dir;
    this.port = port;
    this.env = env;
  }

  static async create(opts: HubOptions = {}): Promise<Hub> {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-parity-"));
    const port = await freePort();
    const home = path.join(dir, "home");
    fs.mkdirSync(home);
    fs.mkdirSync(path.join(dir, "web"));
    const env: Record<string, string> = {
      PATH: process.env.PATH ?? "/usr/bin:/bin",
      HOME: home,
      TZ: "UTC",
      LANG: "C.UTF-8",
      XDG_CACHE_HOME: path.join(dir, "cache"),
      XDG_DATA_HOME: path.join(dir, "data"),
      XDG_CONFIG_HOME: path.join(dir, "config"),
      GASHO_HUB_ENV: "off",
      GASHO_HUB_HOST: "127.0.0.1",
      GASHO_HUB_PORT: String(port),
      GASHO_HUB_HOME: path.join(dir, "layout"),
      GASHO_DB: path.join(dir, "hub.db"),
      GASHO_PLUGINS_DIR: path.join(dir, "plugins"),
      GASHO_PLUGIN_CACHE: path.join(dir, "plugin-cache"),
      GASHO_WEB_DIST: path.join(dir, "web"),
      GASHO_LATEST_CHECK: "off",
      GASHO_GH_BIN: "/bin/false",
      ...opts.env,
    };
    return new Hub(dir, port, env);
  }

  get url(): string {
    return `http://127.0.0.1:${this.port}`;
  }

  get wsUrl(): string {
    return `ws://127.0.0.1:${this.port}`;
  }

  /** Runs a command of its command line (pair, devices, revoke, plugin, version, …) against its folder. */
  cli(args: string[], env: Record<string, string> = {}): CliResult {
    const [bin = "", ...pre] = command();
    const r = spawnSync(bin, [...pre, ...args], { env: { ...this.env, ...env }, encoding: "utf8", timeout: 30_000 });
    return { code: r.status, stdout: r.stdout, stderr: r.stderr };
  }

  /** The process of `start`, while it runs (tests/perf reads its memory). */
  get pid(): number | undefined {
    return this.proc?.pid;
  }

  /** Starts `start` and waits until it answers HTTP, asking every `pollMs`. */
  async start(pollMs = 100): Promise<void> {
    const [bin = "", ...pre] = command();
    const started = performance.now();
    const proc = spawn(bin, [...pre, "start"], { env: this.env, stdio: ["ignore", "pipe", "pipe"] });
    this.proc = proc;
    proc.stdout?.on("data", (d) => (this.log += String(d)));
    proc.stderr?.on("data", (d) => (this.log += String(d)));
    this.exited = new Promise((r) => proc.on("exit", (code) => r(code)));
    const until = Date.now() + 20_000;
    for (;;) {
      if (proc.exitCode !== null) throw new Error(`the Gasho server ended with ${proc.exitCode} while starting:\n${this.log}`);
      try {
        await fetch(`${this.url}/api/health`, { signal: AbortSignal.timeout(1000) });
        this.readyMs = performance.now() - started;
        // The catalog is read as it starts (with a gh that fails at once, unless a scenario says otherwise): over
        // before a browser connects, so that its snapshot does not depend on how fast that was.
        await new Promise((r) => setTimeout(r, 300));
        return;
      } catch {
        if (Date.now() > until) throw new Error(`the Gasho server did not answer in 20 s:\n${this.log}`);
        await new Promise((r) => setTimeout(r, pollMs));
      }
    }
  }

  /** Stops it (SIGTERM unless told otherwise) and gives its exit code. */
  async stop(signal: NodeJS.Signals = "SIGTERM"): Promise<number | null> {
    if (!this.proc || !this.exited) return null;
    if (this.proc.exitCode === null) this.proc.kill(signal);
    const code = await this.exited;
    this.proc = undefined;
    return code;
  }

  async restart(): Promise<void> {
    await this.stop();
    await this.start();
  }

  async dispose(): Promise<void> {
    await this.stop("SIGKILL").catch(() => undefined);
    fs.rmSync(this.dir, { recursive: true, force: true });
  }
}
