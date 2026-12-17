// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What run.ts measures, and how the two gasho-hubs of one of its results compare: the median of each measure and the
// range of its runs side by side, with a mark where the difference is beyond the runs' spread, that is, where the worst
// run of one is better than the best run of the other (their ranges do not overlap). A difference of the medians within
// the spread is not read as a difference (4rtofl/Gasho.Epic#788, 確かめ方).
//
//   node tests/perf/compare.ts <result.json>
//
// It prints Markdown: the table, what the machine was doing meanwhile (the load average, the other processes' CPU), how
// busy the measuring side was in each part of the load, and every run.
import fs from "node:fs";

export const MEASURES = [
  "startMs",
  "idleRssKb",
  "rttP50Ms",
  "rttP99Ms",
  "eventsPerSec",
  "bigP50Ms",
  "peakRssKb",
  "cpuMs",
  "connectP99Ms",
  "apiReqPerSec",
  "machinesCpuPct",
  "machineKb",
  "binaryKb",
  "tarballKb",
] as const;
export type Measure = (typeof MEASURES)[number];
export type Measures = Record<Measure, number>;
/** Which way is better: these higher, the others lower. */
export const HIGHER_IS_BETTER: ReadonlySet<Measure> = new Set(["eventsPerSec", "apiReqPerSec"]);

/** The parts of a run's load, in their order, and the measures each gives. */
export const PHASES = ["rtt", "events", "connect", "api", "big", "machines"] as const;
export type Phase = (typeof PHASES)[number];
export const PHASE_MEASURES: Record<Phase, Measure[]> = {
  rtt: ["rttP50Ms", "rttP99Ms"],
  events: ["eventsPerSec"],
  connect: ["connectP99Ms"],
  api: ["apiReqPerSec"],
  big: ["bigP50Ms"],
  machines: ["machinesCpuPct", "machineKb"],
};

/** How the measuring side (the Node process of run.ts) spent a part of the load. */
export interface Driver {
  /** How long the part took. */
  ms: number;
  /** Its CPU time meanwhile (every thread of it). */
  cpuMs: number;
  /** The utilization of its busiest thread's event loop meanwhile: near 1, that thread never waited for the Gasho server. */
  elu: number;
}

/** An event loop's utilization from which the measuring side may be what limits a part's number. */
export const DRIVER_BUSY = 0.9;

export interface Run {
  measures: Measures;
  /** os.loadavg() as the run starts: the last 1, 5 and 15 minutes. */
  loadavg: number[];
  /** How many CPU cores the machine's other processes kept busy on average over the load. */
  otherCores: number;
  /** The share of the run's time some task of the machine waited for I/O (Linux's pressure stall information; not on macOS). */
  ioWait?: number;
  driver: Record<Phase, Driver>;
}

export interface Side {
  label: string;
  bin: string;
  runs: Run[];
  median: Measures;
}

export interface Result {
  at: string;
  /** What both said to `version`. */
  version: string;
  machine: { platform: string; arch: string; cpu: string; cpus: number; memoryMb: number; node: string };
  a: Side;
  b: Side;
}

export function median(xs: number[]): number {
  const s = [...xs].sort((a, b) => a - b);
  const mid = Math.floor(s.length / 2);
  return s.length % 2 ? (s[mid] ?? NaN) : ((s[mid - 1] ?? NaN) + (s[mid] ?? NaN)) / 2;
}

export function percentile(sorted: number[], p: number): number {
  return sorted[Math.min(sorted.length - 1, Math.ceil((p / 100) * sorted.length) - 1)] ?? NaN;
}

export function medians(runs: Run[]): Measures {
  return Object.fromEntries(MEASURES.map((k) => [k, median(runs.map((r) => r.measures[k]))])) as Measures;
}

/** Which side is better by more than the spread of the runs (its worst run better than the other's best), if one is. */
export function beyond(measure: Measure, a: number[], b: number[]): "a" | "b" | undefined {
  const higher = HIGHER_IS_BETTER.has(measure);
  const worst = (xs: number[]) => (higher ? Math.min(...xs) : Math.max(...xs));
  const best = (xs: number[]) => (higher ? Math.max(...xs) : Math.min(...xs));
  const better = (x: number, y: number) => (higher ? x > y : x < y);
  if (better(worst(a), best(b))) return "a";
  if (better(worst(b), best(a))) return "b";
  return undefined;
}

/** A measure's number as the table shows it: delays to the 100th of a ms, shares of a core to the 10th, the others whole. */
export function format(measure: Measure, n: number): string {
  return n.toFixed(measure.endsWith("Ms") && measure !== "cpuMs" ? 2 : measure.endsWith("Pct") ? 1 : 0);
}

const range = (xs: number[], f: (n: number) => string) => `${f(Math.min(...xs))}–${f(Math.max(...xs))}`;
const percent = (n: number) => `${n >= 0 ? "+" : "−"}${Math.abs(n).toFixed(1)} %`;

export function compare(result: Result): string {
  const { a, b } = result;
  const [na, nb] = a.label === b.label ? [`${a.label} (a)`, `${b.label} (b)`] : [a.label, b.label];
  const name = { a: na, b: nb };
  const rows = MEASURES.map((k) => {
    const xa = a.runs.map((r) => r.measures[k]);
    const xb = b.runs.map((r) => r.measures[k]);
    const f = (n: number) => format(k, n);
    const diff = a.median[k] === 0 ? "" : percent((b.median[k] / a.median[k] - 1) * 100);
    const who = beyond(k, xa, xb);
    return `| ${k} | ${f(a.median[k])} | ${range(xa, f)} | ${f(b.median[k])} | ${range(xb, f)} | ${diff} | ${who ? `**${name[who]} が良い**` : ""} |`;
  });

  const both = (pick: (r: Run) => number, f: (n: number) => string) =>
    `${na} ${f(median(a.runs.map(pick)))}（${range(a.runs.map(pick), f)}）、${nb} ${f(median(b.runs.map(pick)))}（${range(b.runs.map(pick), f)}）`;
  const busiest = (side: Side, phase: Phase) => Math.max(...side.runs.map((r) => r.driver[phase].elu));
  const share = (side: Side, phase: Phase) => Math.max(...side.runs.map((r) => r.driver[phase].cpuMs / r.driver[phase].ms));
  const pct = (n: number) => `${Math.round(n * 100)} %`;
  const io = [...a.runs, ...b.runs].every((r) => r.ioWait !== undefined);
  const driverRows = PHASES.map(
    (p) => `| ${p} | ${PHASE_MEASURES[p].join("・")} | ${pct(busiest(a, p))} | ${pct(busiest(b, p))} | ${pct(share(a, p))} | ${pct(share(b, p))} |`,
  );
  const busy = PHASES.filter((p) => busiest(a, p) >= DRIVER_BUSY || busiest(b, p) >= DRIVER_BUSY);

  const m = result.machine;
  const runRows: string[] = [];
  for (let i = 0; i < Math.max(a.runs.length, b.runs.length); i++) {
    for (const [side, n] of [
      [a, na],
      [b, nb],
    ] as const) {
      const r = side.runs[i];
      if (r) runRows.push(`| ${n} ${i + 1} | ${MEASURES.map((k) => format(k, r.measures[k])).join(" | ")} | ${r.loadavg[0]?.toFixed(2)} | ${r.otherCores.toFixed(2)} | ${r.ioWait === undefined ? "—" : pct(r.ioWait)} |`);
    }
  }

  return [
    `${na}：\`${a.bin}\`、${nb}：\`${b.bin}\`（どちらも ${result.version}）。交互に ${a.runs.length} 回ずつ測った中央値と幅（いちばん小さい回〜大きい回）。${m.platform}-${m.arch}、${m.cpu}（${m.cpus} コア）、${m.memoryMb} MB、Node ${m.node}、${result.at}。`,
    "",
    `| 項目 | ${na} | 幅 | ${nb} | 幅 | 差（${nb} − ${na}） | 揺れを越える差 |`,
    "|---|---:|---:|---:|---:|---:|---|",
    ...rows,
    "",
    `差は ${na} の中央値に対する割合。\`eventsPerSec\`・\`apiReqPerSec\` は多いほど、ほかは少ないほど良い。「揺れを越える差」は、片方のいちばん悪い回が、もう片方のいちばん良い回より良いとき。`,
    "",
    "測っているあいだのマシン（中央値、かっこは幅）：",
    "",
    `- load average（各回の始めの 1 分）：${both((r) => r.loadavg[0] ?? NaN, (n) => n.toFixed(2))}`,
    `- ほかのプロセスが使っていた CPU（コアの数）：${both((r) => r.otherCores, (n) => n.toFixed(2))}`,
    ...(io ? [`- どれかのタスクが I/O を待っていた時間の割合（Linux の PSI）：${both((r) => r.ioWait ?? NaN, pct)}`] : []),
    "",
    "負荷をかける側（Node）の、各回でいちばん高かった値：",
    "",
    `| 負荷 | 項目 | event loop（${na}） | event loop（${nb}） | CPU（${na}） | CPU（${nb}） |`,
    "|---|---|---:|---:|---:|---:|",
    ...driverRows,
    "",
    `event loop は、その負荷のあいだ、Node のいちばん忙しかった thread（events と api は worker thread も）の event loop が働いていた割合（${pct(DRIVER_BUSY)} を超えると、Gasho サーバーを待たずに詰まっている）。CPU は、Node のすべての thread の CPU 時間を、かかった時間で割ったもの。`,
    ...(busy.length
      ? ["", `**負荷をかける側が詰まっていた回がある**：${busy.map((p) => `${p}（${PHASE_MEASURES[p].join("・")}）`).join("、")}。この数は、Gasho サーバーではなく負荷をかける側の限りかもしれない。`]
      : []),
    "",
    "<details><summary>各回</summary>",
    "",
    `| 回 | ${MEASURES.join(" | ")} | load | other | io |`,
    `|---|${MEASURES.map(() => "---:").join("|")}|---:|---:|---:|`,
    ...runRows,
    "",
    "</details>",
  ].join("\n");
}

if (import.meta.main) {
  const [file] = process.argv.slice(2);
  if (!file) {
    console.error("usage: node tests/perf/compare.ts <result.json>");
    process.exit(2);
  }
  console.log(compare(JSON.parse(fs.readFileSync(file, "utf8")) as Result));
}
