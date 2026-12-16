// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

import assert from "node:assert/strict";
import { test } from "node:test";
import { beyond, compare, format, MEASURES, median, medians, percentile, PHASES, type Driver, type Measures, type Phase, type Result, type Run } from "./compare.ts";

const measures = (over: Partial<Measures> = {}): Measures => ({ ...(Object.fromEntries(MEASURES.map((k) => [k, 100])) as Measures), ...over });
const run = (over: Partial<Measures> = {}, elu = 0.5): Run => ({
  measures: measures(over),
  loadavg: [1.5, 1.2, 1],
  otherCores: 0.25,
  driver: Object.fromEntries(PHASES.map((p) => [p, { ms: 1000, cpuMs: 400, elu } satisfies Driver])) as Record<Phase, Driver>,
});
const result = (a: Run[], b: Run[], labels = ["a", "b"]): Result => ({
  at: "2026-12-15T00:00:00.000Z",
  version: "1.27.4",
  machine: { platform: "linux", arch: "x64", cpu: "cpu", cpus: 8, memoryMb: 23000, node: "v24.22.2" },
  a: { label: labels[0] ?? "a", bin: "/a/gasho-hub", runs: a, median: medians(a) },
  b: { label: labels[1] ?? "b", bin: "/b/gasho-hub", runs: b, median: medians(b) },
});
/** The table's row of a measure. */
const row = (table: string, k: string) => table.split("\n").find((l) => l.startsWith(`| ${k} |`)) ?? "";

test("median of an odd and an even count, and the 99th percentile of 100", () => {
  assert.equal(median([3, 1, 2]), 2);
  assert.equal(median([4, 1, 2, 3]), 2.5);
  const hundred = Array.from({ length: 100 }, (_, i) => i + 1);
  assert.equal(percentile(hundred, 99), 99);
  assert.equal(percentile(hundred, 50), 50);
});

test("beyond: only ranges that do not overlap are a difference, the better side by the measure's way", () => {
  assert.equal(beyond("rttP50Ms", [1, 2, 3], [3, 4, 5]), undefined); // they touch at 3
  assert.equal(beyond("rttP50Ms", [1, 2, 3], [3.1, 4, 5]), "a");
  assert.equal(beyond("peakRssKb", [500, 600], [100, 200]), "b");
  assert.equal(beyond("eventsPerSec", [5000, 5500], [4000, 4900]), "a");
  assert.equal(beyond("apiReqPerSec", [5000, 5500], [5600, 6000]), "b");
  // The sizes are the same in every run.
  assert.equal(beyond("binaryKb", [100, 100], [100, 100]), undefined);
  assert.equal(beyond("binaryKb", [100, 100], [90, 90]), "b");
});

test("format: delays to the 100th of a ms, shares of a core to the 10th, the others whole", () => {
  assert.equal(format("rttP50Ms", 0.1749), "0.17");
  assert.equal(format("cpuMs", 1234.5), "1235");
  assert.equal(format("eventsPerSec", 5946.4), "5946");
  assert.equal(format("peakRssKb", 113168.2), "113168");
  assert.equal(format("machinesCpuPct", 12.345), "12.3");
});

test("compare: every measure with both medians and ranges, and a mark only beyond the spread", () => {
  const a = [run({ eventsPerSec: 5000, rttP50Ms: 0.2 }), run({ eventsPerSec: 5400, rttP50Ms: 0.3 }), run({ eventsPerSec: 5200, rttP50Ms: 0.25 })];
  const b = [run({ eventsPerSec: 4000, rttP50Ms: 0.22 }), run({ eventsPerSec: 4500, rttP50Ms: 0.28 }), run({ eventsPerSec: 4300, rttP50Ms: 0.2 })];
  const table = compare(result(a, b));
  for (const k of MEASURES) assert.ok(row(table, k), `no row of ${k}`);
  assert.equal(row(table, "eventsPerSec"), "| eventsPerSec | 5200 | 5000–5400 | 4300 | 4000–4500 | −17.3 % | **a が良い** |");
  assert.equal(row(table, "rttP50Ms"), "| rttP50Ms | 0.25 | 0.20–0.30 | 0.22 | 0.20–0.28 | −12.0 % |  |");
  assert.equal(row(table, "startMs"), "| startMs | 100.00 | 100.00–100.00 | 100.00 | 100.00–100.00 | +0.0 % |  |");
  assert.match(table, /\| a 1 \|.*\n\| b 1 \|.*\n\| a 2 \|/);
  assert.doesNotMatch(table, /詰まっていた/);
});

test("compare: the same label twice is told apart, and a busy measuring side is called out", () => {
  const table = compare(result([run(), run({}, 0.95)], [run(), run()], ["go", "go"]));
  assert.match(table, /\| 項目 \| go \(a\) \| 幅 \| go \(b\) \|/);
  assert.match(table, /\| events \| eventsPerSec \| 95 % \| 50 % \| 40 % \| 40 % \|/);
  assert.match(table, /\*\*負荷をかける側が詰まっていた回がある\*\*：rtt（rttP50Ms・rttP99Ms）、events（eventsPerSec）/);
});
