// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { test } from "node:test";
import { machineBusyMs, Proc, psTimeMs, SAMPLE_MS, statTicks } from "./proc.ts";

test("statTicks: utime and stime, after a command with spaces and parentheses", () => {
  const stat = "4242 (gasho hub (x)) S 1 4242 4242 0 -1 4194560 2200 0 0 0 731 89 0 0 20 0 9 0 123456 1234567 4321 18446744073709551615";
  assert.equal(statTicks(stat), 731 + 89);
  assert.throws(() => statTicks("4242 (gasho-hub)"), /no utime and stime/);
});

test("psTimeMs: the TIME of macOS's ps and of procps", () => {
  assert.equal(psTimeMs("0:00.12"), 120);
  assert.equal(psTimeMs("  1:02.50\n"), 62_500);
  assert.equal(psTimeMs("01:00:00"), 3_600_000);
  assert.equal(psTimeMs("2-01:00:00"), 2 * 86_400_000 + 3_600_000);
  assert.throws(() => psTimeMs(""), /not a TIME/);
});

test("Proc: the memory and CPU time of a running process", async () => {
  // A child that holds some memory and uses 300 ms of CPU (however busy the machine is), then says so and waits.
  const script = "const b = Buffer.alloc(64 * 1024 * 1024, 1); while (process.cpuUsage().user < 300_000); console.log('busy'); setTimeout(() => b, 30_000)";
  const child = spawn(process.execPath, ["-e", script], { stdio: ["ignore", "pipe", "inherit"] });
  const busy0 = machineBusyMs();
  try {
    await new Promise((r) => child.stdout.once("data", r));
    const proc = new Proc(child.pid ?? 0);
    await new Promise((r) => setTimeout(r, 2 * SAMPLE_MS));
    proc.stop();
    assert.ok(proc.rssKb() > 64 * 1024, `rss ${proc.rssKb()} kB`);
    assert.ok(proc.peakKb() >= proc.rssKb() * 0.9, `peak ${proc.peakKb()} kB, rss ${proc.rssKb()} kB`);
    assert.ok(proc.cpuMs() >= 300, `cpu ${proc.cpuMs()} ms`);
    assert.ok(machineBusyMs() - busy0 >= 300);
  } finally {
    child.kill("SIGKILL");
  }
});
