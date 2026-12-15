// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The memory and CPU time of a process (a Gasho server being measured), and of the whole machine, as Linux's /proc or
// macOS's ps report them. Every number of a process covers all of its threads.
import { execFile, execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";

const LINUX = process.platform === "linux";
/** ps in the C locale, so that its decimal point is a point. */
const PS_ENV = { ...process.env, LC_ALL: "C" };
/** How often the memory of a process is sampled on macOS, which keeps no largest memory of it. */
export const SAMPLE_MS = 100;
/** The clock ticks of a second, the unit of /proc/<pid>/stat's CPU times. */
const TICKS = LINUX ? Number(execFileSync("getconf", ["CLK_TCK"], { encoding: "utf8" }).trim()) || 100 : 100;

/** utime + stime of a /proc/<pid>/stat, in clock ticks. Its second field, the command, is in parentheses and may hold anything. */
export function statTicks(text: string): number {
  // The fields from the third (state) on: utime and stime are the 14th and the 15th.
  const fields = text.slice(text.lastIndexOf(")") + 2).split(" ");
  const ticks = Number(fields[11]) + Number(fields[12]);
  if (!Number.isFinite(ticks)) throw new Error(`no utime and stime in ${JSON.stringify(text)}`);
  return ticks;
}

/** ps's TIME, [dd-][hh:]mm:ss[.cc], in ms. */
export function psTimeMs(text: string): number {
  const t = text.trim();
  const dash = t.indexOf("-");
  const days = dash >= 0 ? Number(t.slice(0, dash)) : 0;
  let seconds = 0;
  for (const part of t.slice(dash + 1).split(":")) seconds = seconds * 60 + Number(part);
  const ms = (days * 86400 + seconds) * 1000;
  if (!t || !Number.isFinite(ms)) throw new Error(`not a TIME of ps: ${JSON.stringify(text)}`);
  return Math.round(ms);
}

/** A line of /proc/<pid>/status, in kB. */
function status(pid: number, field: "VmRSS" | "VmHWM"): number {
  const m = new RegExp(`^${field}:\\s+(\\d+) kB`, "m").exec(fs.readFileSync(`/proc/${pid}/status`, "utf8"));
  if (!m?.[1]) throw new Error(`no ${field} for ${pid}`);
  return Number(m[1]);
}

function ps(pid: number, field: "rss" | "time"): string {
  const out = execFileSync("ps", ["-o", `${field}=`, "-p", String(pid)], { encoding: "utf8", env: PS_ENV }).trim();
  if (!out) throw new Error(`ps has no ${field} for ${pid}`);
  return out;
}

/** A running process. On macOS it samples its memory every SAMPLE_MS until stopped. */
export class Proc {
  readonly pid: number;
  private sampled = 0;
  private timer?: NodeJS.Timeout;

  constructor(pid: number) {
    this.pid = pid;
    if (LINUX) return;
    let asking = false;
    this.timer = setInterval(() => {
      if (asking) return;
      asking = true;
      // Not execFileSync: the measuring side must not stop while it asks.
      execFile("ps", ["-o", "rss=", "-p", String(pid)], { env: PS_ENV }, (err, out) => {
        asking = false;
        if (!err) this.sampled = Math.max(this.sampled, Number(out.trim()) || 0);
      });
    }, SAMPLE_MS);
  }

  /** Its memory now (resident), in kB. */
  rssKb(): number {
    return LINUX ? status(this.pid, "VmRSS") : Number(ps(this.pid, "rss"));
  }

  /** Its largest memory so far, in kB: VmHWM on Linux, the largest sample (and now) on macOS. */
  peakKb(): number {
    return LINUX ? status(this.pid, "VmHWM") : Math.max(this.sampled, this.rssKb());
  }

  /** The CPU time it has used (user and system), in ms. */
  cpuMs(): number {
    return LINUX ? (statTicks(fs.readFileSync(`/proc/${this.pid}/stat`, "utf8")) * 1000) / TICKS : psTimeMs(ps(this.pid, "time"));
  }

  stop(): void {
    clearInterval(this.timer);
  }
}

/** The CPU time every core of the machine has spent on anything but idling, in ms. */
export function machineBusyMs(): number {
  return os.cpus().reduce((ms, c) => ms + c.times.user + c.times.nice + c.times.sys + c.times.irq, 0);
}

/**
 * How long, in µs since the machine started, some of its tasks have waited for I/O (Linux's pressure stall
 * information), or undefined where it does not say (macOS).
 */
export function ioStallUs(): number | undefined {
  try {
    const m = /^some .*total=(\d+)/m.exec(fs.readFileSync("/proc/pressure/io", "utf8"));
    return m?.[1] ? Number(m[1]) : undefined;
  } catch {
    return undefined;
  }
}

/** Whether ps and /proc can be read here (Linux and macOS). */
export const SUPPORTED = LINUX || process.platform === "darwin";
