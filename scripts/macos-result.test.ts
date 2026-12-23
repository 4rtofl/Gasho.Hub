// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { test } from "node:test";
import { CONTEXT, macosResult, outcomeOf, readMacosResult, type Job, type Run, type Status } from "./macos-result.ts";

const SHA = "a".repeat(40);
const REPO = "4rtofl/Gasho.Hub";
const job = (conclusion: string | null, at = "2026-12-23T01:00:00Z", over: Partial<Job> = {}): Job => ({ name: "darwin-arm64", conclusion, runner_id: 7, completed_at: at, html_url: `job-${conclusion}`, ...over });
const linux: Job = { name: "linux", conclusion: "success", runner_id: 3, completed_at: "2026-12-23T00:10:00Z", html_url: "linux" };
const run = (...jobs: Job[]): Run => ({ id: 1, status: "completed", html_url: "run", jobs: [linux, ...jobs] });
const status = (state: string, at = "2026-12-23T02:00:00Z", context = CONTEXT): Status => ({ context, state, updated_at: at, target_url: `status-${state}` });

test("a job of macOS says passed or failed, and nothing when it was cancelled, skipped or had no runner", () => {
  assert.equal(outcomeOf(job("success")), "passed");
  assert.equal(outcomeOf(job("failure")), "failed");
  assert.equal(outcomeOf(job("timed_out")), "failed");
  for (const conclusion of ["cancelled", "skipped", null]) assert.equal(outcomeOf(job(conclusion)), undefined, String(conclusion));
  // No runner took it: GitHub gives it up as cancelled, or as failed.
  for (const runner_id of [0, null]) assert.equal(outcomeOf(job("failure", undefined, { runner_id })), undefined);
});

test("the result of a commit is its macOS job's: a run cancelled for the next push, or without a runner, has none", () => {
  assert.deepEqual(macosResult([run(job("success"))], []), { result: "passed", url: "job-success" });
  assert.deepEqual(macosResult([run(job("failure"))], []), { result: "failed", url: "job-failure" });
  assert.equal(macosResult([], []).result, "missing");
  assert.equal(macosResult([{ id: 1, status: "completed", html_url: "run", jobs: [] }], []).result, "missing");
  assert.equal(macosResult([run(job("cancelled", undefined, { runner_id: 0 }))], []).result, "missing");
  // Linux's part failed: macOS did not run.
  assert.equal(macosResult([run(job("skipped"))], []).result, "missing");
});

test("a commit whose check waits or runs is looked at again later, unless it passed already", () => {
  for (const s of ["queued", "in_progress", "pending", "waiting", "requested"]) {
    const waiting: Run = { id: 2, status: s, html_url: "waiting", jobs: [] };
    assert.deepEqual(macosResult([waiting], []), { result: "running", url: "waiting" }, s);
    // Run again after it failed.
    assert.equal(macosResult([run(job("failure")), waiting], []).result, "running");
    assert.equal(macosResult([run(job("success")), waiting], []).result, "passed");
  }
});

test("the check in a release counts by its status on the commit, and the newest result wins", () => {
  assert.deepEqual(macosResult([], [status("success")]), { result: "passed", url: "status-success" });
  assert.deepEqual(macosResult([], [status("failure")]), { result: "failed", url: "status-failure" });
  assert.equal(macosResult([], [status("success", undefined, "epic-approved")]).result, "missing");
  assert.equal(macosResult([], [status("pending")]).result, "missing");
  const early = "2026-12-23T01:00:00Z";
  const late = "2026-12-23T03:00:00Z";
  assert.equal(macosResult([run(job("failure", early))], [status("success", late)]).result, "passed");
  assert.equal(macosResult([run(job("failure", late))], [status("success", early)]).result, "failed");
  assert.equal(macosResult([run(job("failure", early)), run(job("success", late))], []).result, "passed");
});

test("it is read for the commit: the runs of macos.yml for it, the jobs of those that ended, and its statuses", async () => {
  const answers: Record<string, unknown> = {
    [`repos/${REPO}/actions/workflows/macos.yml/runs?head_sha=${SHA}&per_page=100`]: { workflow_runs: [{ id: 5, status: "completed", html_url: "run" }, { id: 6, status: "queued", html_url: "waiting" }] },
    [`repos/${REPO}/actions/runs/5/jobs?filter=latest&per_page=100`]: { jobs: [linux, job("failure")] },
    [`repos/${REPO}/commits/${SHA}/status?per_page=100`]: { statuses: [] },
  };
  const asked: string[] = [];
  const get = async (url: string) => (asked.push(url), answers[url]);
  assert.deepEqual(await readMacosResult(REPO, SHA, get), { result: "running", url: "waiting" });
  assert.deepEqual(asked.sort(), Object.keys(answers).sort());
});

test("an answer that cannot be read stops the release, and is not taken for a missing result", async () => {
  await assert.rejects(readMacosResult(REPO, SHA, async () => ({})), /could not read/);
  await assert.rejects(readMacosResult(REPO, SHA, async () => { throw new Error("502"); }), /502/);
});

/** Runs the script as release.yml does, with a stand-in for gh that answers from files and keeps what it was asked. */
function runScript(args: string[], answers: Record<string, unknown>): { status: number | null; stdout: string; output: string; asked: string[][] } {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-macos-"));
  try {
    fs.writeFileSync(path.join(dir, "answers.json"), JSON.stringify(answers));
    const gh = `#!${process.execPath}
const fs = require("node:fs");
const args = process.argv.slice(2);
fs.appendFileSync(${JSON.stringify(path.join(dir, "asked"))}, JSON.stringify(args) + "\\n");
const answer = JSON.parse(fs.readFileSync(${JSON.stringify(path.join(dir, "answers.json"))}, "utf8"))[args[1]];
if (answer === undefined) process.exit(1);
process.stdout.write(JSON.stringify(answer));
`;
    fs.writeFileSync(path.join(dir, "gh"), gh, { mode: 0o755 });
    const output = path.join(dir, "output");
    fs.writeFileSync(output, "");
    const env = { ...process.env, PATH: `${dir}${path.delimiter}${process.env.PATH}`, GITHUB_REPOSITORY: REPO, GITHUB_RUN_ID: "9", GITHUB_OUTPUT: output };
    const r = spawnSync(process.execPath, [path.join(import.meta.dirname, "macos-result.ts"), ...args], { encoding: "utf8", env });
    const asked = fs.existsSync(path.join(dir, "asked")) ? fs.readFileSync(path.join(dir, "asked"), "utf8").trim().split("\n").map((l) => JSON.parse(l) as string[]) : [];
    return { status: r.status, stdout: r.stdout, output: fs.readFileSync(output, "utf8"), asked };
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

test("read tells the release what to do with the commit, and stops it when macOS failed or cannot be read", () => {
  const head = execFileSync("git", ["rev-parse", "HEAD"], { cwd: import.meta.dirname, encoding: "utf8" }).trim();
  const answers = (statuses: Status[]) => ({
    [`repos/${REPO}/actions/workflows/macos.yml/runs?head_sha=${head}&per_page=100`]: { workflow_runs: [] },
    [`repos/${REPO}/commits/${head}/status?per_page=100`]: { statuses },
  });
  const missing = runScript(["read", "HEAD"], answers([]));
  assert.deepEqual([missing.status, missing.output], [0, `macos=missing\nsha=${head}\n`]);
  const passed = runScript(["read", "HEAD"], answers([status("success")]));
  assert.deepEqual([passed.status, passed.output], [0, `macos=passed\nsha=${head}\n`]);
  const failed = runScript(["read", "HEAD"], answers([status("failure")]));
  assert.equal(failed.status, 1);
  assert.match(failed.stdout, /^::error::macOS for [0-9a-f]{7} failed/);
  const unread = runScript(["read", "HEAD"], {});
  assert.deepEqual([unread.status, unread.output], [1, ""]);
});

test("record leaves the result of the release's own check on the commit, and nothing when it has none", () => {
  const jobs = `repos/${REPO}/actions/runs/9/jobs?filter=latest&per_page=100`;
  const statuses = `repos/${REPO}/statuses/${SHA}`;
  const name = "macos / darwin-arm64";
  for (const [conclusion, state] of [["success", "success"], ["failure", "failure"]]) {
    const r = runScript(["record", SHA], { [jobs]: { jobs: [linux, job(conclusion, undefined, { name })] }, [statuses]: {} });
    assert.equal(r.status, 0);
    const post = r.asked.find((a) => a[1] === statuses);
    assert.ok(post?.includes(`state=${state}`) && post.includes(`context=${CONTEXT}`) && post.includes(`target_url=job-${conclusion}`), JSON.stringify(post));
  }
  for (const none of [[], [job("cancelled", undefined, { name, runner_id: 0 })], [job("skipped", undefined, { name, runner_id: null })]]) {
    const r = runScript(["record", SHA], { [jobs]: { jobs: [linux, ...none] } });
    assert.equal(r.status, 0);
    assert.deepEqual(r.asked.map((a) => a[1]), [jobs]);
  }
});
