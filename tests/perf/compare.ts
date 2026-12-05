// Compares two results of run.ts against the line of Gasho.Hub#13 (合格の線): the median of each measure of the new
// Gasho server is not more than 10 % worse than the TypeScript gasho-hub's, measured on the same machine. The relay's
// delays (DELAYS of run.ts) count as worse only when they are also more than 0.5 ms (FLOOR_MS) worse.
//
//   node tests/perf/compare.ts <base.json> <other.json> [--limit 10]
//
// It prints a table (Markdown), and ends with 1 when a measure is worse than the limit, or when the two were measured
// on different machines.
import fs from "node:fs";
import { parseArgs } from "node:util";
import { DELAYS, FLOOR_MS, HIGHER_IS_BETTER, MEASURES, type Measure, type Result } from "./run.ts";

/** How much worse `other` is than `base`, in percent (negative when it is better). */
export function worse(measure: Measure, base: number, other: number): number {
  const ratio = HIGHER_IS_BETTER.has(measure) ? base / other : other / base;
  return (ratio - 1) * 100;
}

export function compare(base: Result, other: Result, limit: number): { table: string; failed: Measure[]; sameMachine: boolean } {
  const failed: Measure[] = [];
  const rows = MEASURES.map((k) => {
    const w = worse(k, base.median[k], other.median[k]);
    // 110 / 100 is a little over 1.1 in floating point: exactly the limit passes.
    const ok = w <= limit + 1e-9 || (DELAYS.has(k) && other.median[k] - base.median[k] <= FLOOR_MS);
    if (!ok) failed.push(k);
    const fmt = (n: number) => n.toFixed(k.endsWith("Kb") ? 0 : 2);
    return `| ${k} | ${fmt(base.median[k])} | ${fmt(other.median[k])} | ${w >= 0 ? "+" : ""}${w.toFixed(1)} % | ${ok ? "ok" : "worse"} |`;
  });
  const sameMachine = base.machine.cpu === other.machine.cpu && base.machine.cpus === other.machine.cpus && base.machine.memoryMb === other.machine.memoryMb;
  const table = [
    `${base.impl}（${base.runs.length} 回）と ${other.impl}（${other.runs.length} 回）の中央値。悪くなった割合が ${limit} % を超えたら worse（中継の遅延は、${FLOOR_MS} ms を超えて悪いときだけ）。`,
    "",
    `| measure | ${base.impl} | ${other.impl} | worse by | |`,
    "|---|---:|---:|---:|---|",
    ...rows,
  ].join("\n");
  return { table, failed, sameMachine };
}

if (import.meta.main) {
  const { values, positionals } = parseArgs({ allowPositionals: true, options: { limit: { type: "string", default: "10" } } });
  const [basePath, otherPath] = positionals;
  if (!basePath || !otherPath) {
    console.error("usage: node tests/perf/compare.ts <base.json> <other.json> [--limit 10]");
    process.exit(2);
  }
  const read = (p: string) => JSON.parse(fs.readFileSync(p, "utf8")) as Result;
  const { table, failed, sameMachine } = compare(read(basePath), read(otherPath), Number(values.limit));
  console.log(table);
  if (!sameMachine) console.log("\nThe two were measured on different machines: not comparable.");
  if (failed.length) console.log(`\nWorse than the limit: ${failed.join(", ")}`);
  process.exit(failed.length || !sameMachine ? 1 : 0);
}
