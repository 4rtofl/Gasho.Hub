// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The result of the check of macOS (.github/workflows/macos.yml) for a commit, which decides whether a release of it is
// published (.github/workflows/release.yml, 4rtofl/Gasho.Epic#1549). Pull requests do not run it: main does, for the
// newest commit only when pushes come faster than macOS runners, so a commit may have none.
//
//   node scripts/macos-result.ts read <ref>     what the release does with the commit, as macos=<result> and
//                                               sha=<commit> into $GITHUB_OUTPUT:
//                                                 passed   it goes on
//                                                 missing  it runs the check itself, and publishes when that passes
//                                                 running  main's check waits or runs: nothing now, the next run looks
//                                                          again
//                                               and it exits 1 when the check failed: nothing is released
//   node scripts/macos-result.ts record <sha>   leaves the result of the check this release ran (the macos job) on the
//                                               commit, as the status CONTEXT: the releases started every 15 minutes
//                                               do not take a macOS runner for it again
//
// A run that was cancelled (the next push took its place) and a job that no runner took have no result.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { ROOT } from "./native.ts";

const WORKFLOW = "macos.yml";
/** The macOS job of WORKFLOW, and its name in a release, whose job macos calls WORKFLOW. */
const JOB = "darwin-arm64";
const RELEASE_JOB = `macos / ${JOB}`;
/** The status a release leaves on the commit it checked. */
export const CONTEXT = "macos (release)";

export interface Job {
  name: string;
  conclusion: string | null;
  runner_id: number | null;
  completed_at: string | null;
  html_url: string;
}

export interface Run {
  id: number;
  status: string;
  html_url: string;
  /** Read for a run that ended. */
  jobs: Job[];
}

export interface Status {
  context: string;
  state: string;
  updated_at: string;
  target_url: string | null;
}

export interface Result {
  result: "passed" | "failed" | "running" | "missing";
  url?: string;
}

/** What a job of macOS says of its commit; undefined when it did not run to an end on a runner. */
export function outcomeOf(job: Job): "passed" | "failed" | undefined {
  if (!job.runner_id) return undefined;
  if (job.conclusion === "success") return "passed";
  if (job.conclusion === "failure" || job.conclusion === "timed_out") return "failed";
  return undefined;
}

/** The newest result of the commit, unless a check that may still change a failure waits or runs. */
export function macosResult(runs: Run[], statuses: Status[]): Result {
  const found: { result: "passed" | "failed"; at: number; url?: string }[] = [];
  for (const run of runs) {
    if (run.status !== "completed") continue;
    for (const job of run.jobs) {
      const result = job.name === JOB ? outcomeOf(job) : undefined;
      if (result) found.push({ result, at: Date.parse(job.completed_at ?? "") || 0, url: job.html_url });
    }
  }
  for (const s of statuses) {
    if (s.context !== CONTEXT || (s.state !== "success" && s.state !== "failure")) continue;
    found.push({ result: s.state === "success" ? "passed" : "failed", at: Date.parse(s.updated_at) || 0, url: s.target_url ?? undefined });
  }
  const newest = found.sort((a, b) => b.at - a.at)[0];
  if (newest?.result === "passed") return { result: "passed", url: newest.url };
  const waiting = runs.find((run) => run.status !== "completed");
  if (waiting) return { result: "running", url: waiting.html_url };
  return newest ? { result: newest.result, url: newest.url } : { result: "missing" };
}

type Get = (path: string) => Promise<unknown>;

/** GitHub's API, with gh and its GH_TOKEN. */
async function api(url: string): Promise<unknown> {
  return JSON.parse(execFileSync("gh", ["api", url], { encoding: "utf8", maxBuffer: 1 << 28 }));
}

/** The list an answer has under key. One without it is not an empty list: a release must not go on from it. */
async function list<T>(get: Get, url: string, key: string): Promise<T[]> {
  const value = ((await get(url)) as Record<string, unknown> | null)?.[key];
  if (!Array.isArray(value)) throw new Error(`could not read ${key} of ${url}`);
  return value as T[];
}

const jobsOf = (repo: string, run: number, get: Get) => list<Job>(get, `repos/${repo}/actions/runs/${run}/jobs?filter=latest&per_page=100`, "jobs");

export async function readMacosResult(repo: string, sha: string, get: Get = api): Promise<Result> {
  const runs = await list<Omit<Run, "jobs">>(get, `repos/${repo}/actions/workflows/${WORKFLOW}/runs?head_sha=${sha}&per_page=100`, "workflow_runs");
  const statuses = await list<Status>(get, `repos/${repo}/commits/${sha}/status?per_page=100`, "statuses");
  const read: Run[] = [];
  for (const run of runs) read.push({ ...run, jobs: run.status === "completed" ? await jobsOf(repo, run.id, get) : [] });
  return macosResult(read, statuses);
}

function env(name: string): string {
  const value = process.env[name];
  if (!value) throw new Error(`${name} is not set`);
  return value;
}

async function read(ref: string): Promise<void> {
  const sha = execFileSync("git", ["rev-parse", "--verify", `${ref}^{commit}`], { cwd: ROOT, encoding: "utf8" }).trim();
  const { result, url } = await readMacosResult(env("GITHUB_REPOSITORY"), sha);
  const says = {
    passed: "passed",
    failed: "failed: nothing is released from it",
    running: "waits or runs on main: nothing is released now, and the next run looks again",
    missing: "has no result: this release checks it, and publishes when it passes",
  }[result];
  console.log(`${result === "failed" ? "::error::" : ""}macOS for ${sha.slice(0, 7)} ${says}${url ? ` (${url})` : ""}`);
  if (process.env.GITHUB_OUTPUT) fs.appendFileSync(process.env.GITHUB_OUTPUT, `macos=${result}\nsha=${sha}\n`);
  if (result === "failed") process.exitCode = 1;
}

async function record(sha: string): Promise<void> {
  const repo = env("GITHUB_REPOSITORY");
  const job = (await jobsOf(repo, Number(env("GITHUB_RUN_ID")), api)).find((j) => j.name === RELEASE_JOB);
  const outcome = job && outcomeOf(job);
  if (!outcome) {
    console.log(`macOS for ${sha.slice(0, 7)} has no result in this release (${job ? `${job.conclusion}, runner ${job.runner_id || "none"}` : `no job ${RELEASE_JOB}`}): nothing is recorded`);
    return;
  }
  const state = outcome === "passed" ? "success" : "failure";
  const fields = { state, context: CONTEXT, description: `macOS ${outcome} in a release`, target_url: job.html_url };
  execFileSync("gh", ["api", `repos/${repo}/statuses/${sha}`, "--silent", ...Object.entries(fields).flatMap(([k, v]) => ["-f", `${k}=${v}`])], { stdio: "inherit" });
  console.log(`macOS for ${sha.slice(0, 7)} ${outcome} (${job.html_url})`);
}

if (import.meta.main) {
  const [step, commit] = process.argv.slice(2);
  if (step === "read" && commit) await read(commit);
  else if (step === "record" && commit) await record(commit);
  else {
    console.error("usage: node scripts/macos-result.ts read <ref> | record <sha>");
    process.exit(2);
  }
}
