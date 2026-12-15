// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// A stand-in for `systemctl --user` for the checks of install.sh and the update on Linux (scripts/check-install.sh,
// scripts/check-update.sh), where a runner (or a container, or a machine whose own Gasho must not be touched) has no
// user systemd to use: scripts/fake-systemd/systemctl, first on PATH, runs it. It reads the unit as systemd does
// (ExecStart and Environment quoted, `$$` and `%%`), and runs its command as the service does: with INVOCATION_ID set,
// in WorkingDirectory, its output in <FAKE_SYSTEMD_DIR>/<unit>.log, started again RestartSec after it fails
// (Restart=on-failure), and not after it ends with 0.
//
//   systemctl --user daemon-reload | enable U | disable U | start U | restart U | stop U | is-active [--quiet] U
//
// FAKE_SYSTEMD_DIR (required) keeps the pid of each unit's supervisor and the log.
import { spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";

const state = process.env.FAKE_SYSTEMD_DIR;

/** The words of a line of a unit, as systemd splits them: quotes, C escapes, `$$` and `%%`. */
export function words(line: string): string[] {
  const out: string[] = [];
  let i = 0;
  const escapes: Record<string, string> = { n: "\n", t: "\t", r: "\r", "\\": "\\", '"': '"', "'": "'", s: " " };
  while (i < line.length) {
    while (line[i] === " " || line[i] === "\t") i++;
    if (i >= line.length) break;
    let w = "";
    const q = line[i] === '"' || line[i] === "'" ? line[i++] : undefined;
    for (; i < line.length; i++) {
      const c = line[i];
      if (q ? c === q : c === " " || c === "\t") {
        if (q) i++;
        break;
      }
      if (c === "\\" && i + 1 < line.length) {
        const e = line[++i];
        w += escapes[e] ?? e;
      } else {
        w += c;
      }
    }
    out.push(w.replaceAll("$$", "$").replaceAll("%%", "%"));
  }
  return out;
}

export interface Unit {
  exec: string[];
  env: Record<string, string>;
  cwd?: string;
  restartSec: number;
  restartOnFailure: boolean;
}

export function parseUnit(text: string): Unit {
  const unit: Unit = { exec: [], env: {}, restartSec: 0.1, restartOnFailure: false };
  for (const raw of text.split("\n")) {
    const m = /^([A-Za-z]+)=(.*)$/.exec(raw.trim());
    if (!m) continue;
    const [, key, value] = m;
    if (key === "ExecStart") unit.exec = words(value);
    if (key === "Environment") {
      for (const w of words(value)) {
        const eq = w.indexOf("=");
        if (eq > 0) unit.env[w.slice(0, eq)] = w.slice(eq + 1);
      }
    }
    if (key === "WorkingDirectory") unit.cwd = value.replaceAll("%%", "%");
    if (key === "RestartSec") unit.restartSec = Number(value);
    if (key === "Restart") unit.restartOnFailure = value === "on-failure" || value === "always";
  }
  return unit;
}

function unitFile(name: string): string {
  const config = process.env.XDG_CONFIG_HOME || path.join(process.env.HOME ?? "", ".config");
  return path.join(config, "systemd", "user", `${name.replace(/\.service$/, "")}.service`);
}

const pidFile = (name: string) => path.join(state!, `${name}.pid`);

function alive(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

function running(name: string): number | undefined {
  const pid = Number(fs.readFileSync(pidFile(name), { encoding: "utf8", flag: "a+" }).trim());
  return pid > 0 && alive(pid) ? pid : undefined;
}

async function stop(name: string): Promise<void> {
  const pid = running(name);
  if (pid === undefined) return;
  process.kill(pid, "SIGTERM");
  for (let i = 0; i < 200 && alive(pid); i++) await new Promise((r) => setTimeout(r, 50));
  if (alive(pid)) process.kill(pid, "SIGKILL");
  fs.rmSync(pidFile(name), { force: true });
}

function start(name: string): void {
  if (running(name) !== undefined) return;
  if (!fs.existsSync(unitFile(name))) {
    console.error(`Unit ${name}.service not found.`);
    process.exit(5);
  }
  const log = fs.openSync(path.join(state!, `${name}.log`), "a");
  const child = spawn(process.execPath, [import.meta.filename, "supervise", name], { detached: true, stdio: ["ignore", log, log] });
  fs.writeFileSync(pidFile(name), `${child.pid}\n`);
  child.unref();
}

/** Runs the unit's command until it ends with 0 or the supervisor is stopped, starting it again after a failure. */
async function supervise(name: string): Promise<void> {
  let child: ReturnType<typeof spawn> | undefined;
  let stopping = false;
  process.on("SIGTERM", () => {
    stopping = true;
    if (child?.exitCode === null) child.kill("SIGTERM");
    else process.exit(0);
  });
  for (;;) {
    // Read again each time, as systemd does after daemon-reload.
    const unit = parseUnit(fs.readFileSync(unitFile(name), "utf8"));
    const env = { ...process.env, ...unit.env, INVOCATION_ID: `fake-${Date.now()}` };
    console.log(`[fake-systemd] starting ${unit.exec.join(" ")}`);
    child = spawn(unit.exec[0], unit.exec.slice(1), { cwd: unit.cwd, env, stdio: "inherit" });
    const [code, signal] = await new Promise<[number | null, string | null]>((r) => child!.on("exit", (c, s) => r([c, s])));
    console.log(`[fake-systemd] ${name} ended (${signal ?? code})`);
    if (stopping || code === 0 || !unit.restartOnFailure) break;
    await new Promise((r) => setTimeout(r, unit.restartSec * 1000));
  }
  fs.rmSync(pidFile(name), { force: true });
  process.exit(0);
}

async function main(argv: string[]): Promise<number> {
  if (!state) {
    console.error("FAKE_SYSTEMD_DIR is not set");
    return 1;
  }
  fs.mkdirSync(state, { recursive: true });
  if (argv[0] === "supervise") {
    await supervise(argv[1]);
    return 0;
  }
  const args = argv.filter((a) => a !== "--user" && a !== "--quiet" && a !== "--no-pager");
  const [command, name] = args;
  switch (command) {
    case "daemon-reload":
    case "enable":
    case "disable":
      return 0;
    case "start":
      start(name);
      return 0;
    case "restart":
      await stop(name);
      start(name);
      return 0;
    case "stop":
      await stop(name);
      return 0;
    case "is-active":
      return running(name) === undefined ? 3 : 0;
    default:
      console.error(`fake systemctl: ${argv.join(" ")} is not supported`);
      return 1;
  }
}

if (import.meta.main) process.exitCode = await main(process.argv.slice(2));
