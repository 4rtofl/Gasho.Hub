import assert from "node:assert/strict";
import { test } from "node:test";
import { compare, worse } from "./compare.ts";
import { MEASURES, median, type Result, type Run } from "./run.ts";

const run = (over: Partial<Run> = {}): Run => ({ ...(Object.fromEntries(MEASURES.map((k) => [k, 100])) as Run), ...over });
const result = (impl: string, median: Run, cpu = "cpu"): Result => ({
  impl,
  at: "2026-12-04T00:00:00.000Z",
  machine: { cpu, cpus: 8, memoryMb: 16000, node: "v24" },
  runs: [median],
  median,
});

test("worse: lower is better, but for eventsPerSec", () => {
  const near = (a: number, b: number) => assert.ok(Math.abs(a - b) < 1e-9, `${a} is not ${b}`);
  near(worse("rttP50Ms", 100, 110), 10);
  near(worse("rttP50Ms", 100, 90), -10);
  near(worse("eventsPerSec", 100, 50), 100);
  assert.ok(worse("eventsPerSec", 100, 200) < 0);
});

test("compare: a measure more than the limit worse fails, at the limit passes", () => {
  const base = result("ts", run());
  assert.deepEqual(compare(base, result("go", run({ peakRssKb: 110 })), 10).failed, []);
  assert.deepEqual(compare(base, result("go", run({ peakRssKb: 111, eventsPerSec: 80 })), 10).failed, ["eventsPerSec", "peakRssKb"]);
  assert.equal(compare(base, result("go", run(), "other cpu"), 10).sameMachine, false);
});

test("compare: a delay counts as worse only when it is also more than 0.5 ms worse", () => {
  const base = result("ts", run({ rttP50Ms: 0.2, rttP99Ms: 2, bigP50Ms: 180 }));
  // +50 % but +0.1 ms; +25 % and +0.5 ms: both within.
  assert.deepEqual(compare(base, result("go", run({ rttP50Ms: 0.3, rttP99Ms: 2.5, bigP50Ms: 180 })), 10).failed, []);
  // +0.6 ms is +300 %; 200 ms is +11 % and 20 ms; startMs has no floor.
  assert.deepEqual(compare(base, result("go", run({ rttP50Ms: 0.8, rttP99Ms: 2, bigP50Ms: 200, startMs: 111 })), 10).failed, ["startMs", "rttP50Ms", "bigP50Ms"]);
});

test("median of an odd and an even count", () => {
  assert.equal(median([3, 1, 2]), 2);
  assert.equal(median([4, 1, 2, 3]), 2.5);
});
