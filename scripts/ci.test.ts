// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What CI runs (.github/workflows/ci.yml, on Linux, for every pull request and push to main) and what checks macOS
// (.github/workflows/macos.yml, for a push to main, by hand, and in a release whose commit has no result:
// 4rtofl/Gasho.Epic#1549): node --test scripts/. Read from the workflows' text, as it has no YAML library.
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { CONTEXT, macosResult } from "./macos-result.ts";

const ROOT = path.resolve(import.meta.dirname, "..");
const WORKFLOWS = path.join(ROOT, ".github/workflows");
const read = (file: string) => (fs.existsSync(path.join(WORKFLOWS, file)) ? fs.readFileSync(path.join(WORKFLOWS, file), "utf8") : "");
const CI = read("ci.yml");
const MACOS = read("macos.yml");
const RELEASE = read("release.yml");
const PERF = read("perf.yml");

/** The keys of a workflow's jobs, in order. */
function jobs(workflow: string): string[] {
  return [...workflow.slice(workflow.indexOf("\njobs:\n")).matchAll(/^  ([a-z][a-z0-9-]*):$/gm)].map((m) => m[1]);
}

/** The lines of one job of a workflow (its key at two spaces, to the next job's). */
function job(workflow: string, key: string): string[] {
  const lines = workflow.split("\n");
  const start = lines.indexOf(`  ${key}:`, lines.indexOf("jobs:"));
  assert.ok(start >= 0, `the workflow has the ${key} job`);
  let end = start + 1;
  while (end < lines.length && !/^  [a-z][a-z0-9-]*:$/.test(lines[end])) end++;
  return lines.slice(start, end);
}

/** A field of a job on one line (`name`, `if`, `runs-on`, `needs`), or "". */
function field(workflow: string, key: string, name: string): string {
  return job(workflow, key).find((l) => l.startsWith(`    ${name}: `))?.slice(`    ${name}: `.length) ?? "";
}

/** What starts a workflow: its `on:` block, without comments. */
function on(workflow: string): string {
  return /^on:\n((?:(?: .*)?\n)+)/m.exec(workflow)?.[1].replace(/^ *#.*\n/gm, "").trimEnd() ?? "";
}

/** The value of an expression of GitHub Actions that JavaScript reads the same way. */
function evaluate(expression: string, context: Record<string, unknown>): unknown {
  const text = /^\$\{\{ (.*) \}\}$/.exec(expression)?.[1] ?? expression;
  return new Function(...Object.keys(context), `return ${text}`)(...Object.values(context));
}

interface Step {
  /** The step's name, or what it uses or runs when it has none. */
  label: string;
  /** Its `if`, or "" for none. */
  if: string;
  text: string;
}

/** The steps of a job, in order. */
function steps(workflow: string, key: string): Step[] {
  const lines = job(workflow, key);
  const from = lines.indexOf("    steps:");
  assert.ok(from >= 0, `the ${key} job has steps`);
  const out: string[][] = [];
  for (const line of lines.slice(from + 1)) {
    if (line.startsWith("      - ")) out.push([line.replace("      - ", "        ")]);
    else if (out.length && (line.startsWith("        ") || line.trim() === "")) out[out.length - 1].push(line);
    else if (line.startsWith("      #") || line.trim() === "") continue;
    else break;
  }
  return out.map((s) => {
    const field = (name: string) => s.find((l) => l.startsWith(`        ${name}: `))?.slice(`        ${name}: `.length) ?? "";
    return { label: field("name") || field("uses") || field("run"), if: field("if"), text: s.join("\n") };
  });
}

const darwin = () => steps(MACOS, "darwin");
const named = (label: string) => {
  const found = darwin().filter((s) => s.label === label);
  assert.equal(found.length, 1, `darwin-arm64 has one step ${label}`);
  return found[0];
};

// GitHub counts a skipped job as passed, so macOS's are in a workflow that a pull request does not start, and not
// skipped in one that it does: no check of macOS is on a pull request, not even a skipped one.
test("a pull request runs no job of macOS in CI, not even a skipped one, and the jobs of Linux and Windows without a condition", () => {
  assert.equal(on(CI), "  pull_request:\n  push:\n    branches: [main]");
  const names = jobs(CI).map((key) => field(CI, key, "name"));
  assert.deepEqual(names.sort(), [
    "daemon-e2e (linux-x64)",
    "gasho-plugin-host (linux-x64)",
    "go",
    "install-worker",
    "install.sh (linux-x64)",
    "native (linux-x64)",
    "package",
    "scripts (linux-x64)",
    "tarball (linux-x64)",
    "update (linux-x64)",
    "windows-x64",
    "gasho-plugin-host (windows-x64)",
    "install (windows-x64)",
  ].sort());
  for (const key of jobs(CI)) {
    assert.equal(field(CI, key, "runs-on"), /windows/.test(field(CI, key, "name")) ? "windows-latest" : "ubuntu-latest", key);
    assert.equal(field(CI, key, "if"), "", `${key} runs on every pull request and push to main`);
    // None waits for macOS.
    const needs = field(CI, key, "needs").replace(/[[\]]/g, "").split(",").map((n) => n.trim()).filter(Boolean);
    for (const n of needs) assert.ok(jobs(CI).includes(n), `${key} needs ${n}`);
  }
  // Only the measurement (perf.yml) takes a macOS runner for a pull request.
  for (const file of fs.readdirSync(WORKFLOWS)) {
    const text = read(file);
    if (/^  pull_request/m.test(on(text)) && file !== "perf.yml") assert.ok(!/macos-\d/.test(text), `${file} has no macOS runner`);
  }
});

// 4rtofl/Gasho.Hub#469: a test that hangs on Windows, which this repository's developers cannot run, is named in the log.
test("windows-x64 tests Go with a limit of time, and says which test runs", () => {
  const all = steps(CI, "windows");
  const tests = all.find((s) => s.label === "go test")!;
  assert.match(tests.text, /run: go test -count=1 -v -timeout \d+m \.\/\.\.\./);
  assert.match(tests.text, /timeout-minutes: \d+/);
  for (const key of ["windows", "plugin-host-windows", "windows-release"]) assert.match(job(CI, key).join("\n"), /^    timeout-minutes: \d+$/m, key);
  // The user that is refused what is this one's (go/internal/sys), and the files as they are in the repository.
  assert.match(all.map((s) => s.text).join("\n"), /GASHO_OTHER_USER=/);
  assert.match(all[0].text, /git config --global core\.autocrlf false/);
});

// 4rtofl/Gasho.Hub#410: tests/daemon shows what both said when it fails (stage.test.ts).
test("daemon-e2e runs the gasho-hub that CI built with a published gasho-daemon", () => {
  assert.equal(field(CI, "daemon-e2e", "needs"), "[native]");
  const text = steps(CI, "daemon-e2e").map((s) => s.text).join("\n");
  assert.match(text, /name: native-linux-x64\n\s+path: native\n/);
  assert.match(text, /run: node --test tests\/daemon\/\*\.test\.ts\n\s+env:\n\s+GASHO_E2E_HUB_BIN: native\/linux-x64\/gasho-hub/);
  // The latest one, as its release has it: neither built here nor given.
  assert.ok(!/GASHO_E2E_DAEMON|cargo|Gasho\.Daemon/.test(text));
});

test("CI keeps a result for every commit of main, and only a pull request's newer push cancels its older run", () => {
  const group = /^concurrency:\n  group: ci-(.*)\n  cancel-in-progress: (.*)$/m.exec(CI);
  assert.ok(group);
  const of = (event_name: string, ref: string, sha: string) => evaluate(group[1], { github: { event_name, ref, sha } });
  // A run waiting in a group is cancelled by the next one: each commit of main has its own.
  assert.notEqual(of("push", "refs/heads/main", "a"), of("push", "refs/heads/main", "b"));
  assert.equal(of("pull_request", "refs/pull/1/merge", "a"), of("pull_request", "refs/pull/1/merge", "b"));
  assert.equal(group[2], "${{ github.event_name == 'pull_request' }}");
});

test("macOS is checked for a push to main, by hand for a branch, and for a commit that a release gives", () => {
  const text = on(MACOS);
  assert.match(text, /^  push:\n    branches: \[main\]$/m);
  assert.match(text, /^  workflow_dispatch:$/m);
  assert.match(text, /^  workflow_call:\n    inputs:\n      ref:\n/m);
  assert.ok(!/pull_request/.test(text));
  // One job of macOS, so that a run takes a runner once.
  assert.deepEqual(jobs(MACOS).filter((key) => field(MACOS, key, "runs-on").startsWith("macos")), ["darwin"]);
  assert.equal(field(MACOS, "darwin", "name"), "darwin-arm64");
  // Every checkout is the commit's: the release's, or the event's.
  const checkouts = jobs(MACOS).flatMap((key) => steps(MACOS, key)).filter((s) => s.label === "actions/checkout@v4" && !/repository:/.test(s.text));
  assert.equal(checkouts.length, 2);
  for (const s of checkouts) assert.match(s.text, /ref: \$\{\{ inputs\.ref \|\| github\.sha \}\}/);
});

// A run that waits for a runner has its group too: at most it and the newest commit's wait (4rtofl/Gasho.Hub#376).
test("a branch's macOS has one run at a time and the newest commit's next, and a release's run is in no branch's group", () => {
  const group = /^concurrency:\n  group: macos-(.*)\n  cancel-in-progress: (.*)$/m.exec(MACOS);
  assert.ok(group);
  const format = (text: string, ...values: unknown[]) => text.replace(/\{(\d)\}/g, (_, i) => String(values[Number(i)]));
  const of = (ref: string, run_id: number, input?: string) => evaluate(group[1], { format, github: { ref, run_id }, inputs: { ref: input } });
  assert.equal(of("refs/heads/main", 1), of("refs/heads/main", 2));
  assert.notEqual(of("refs/heads/main", 1), of("refs/heads/feat/1-a", 2));
  assert.notEqual(of("refs/heads/main", 1, "a"), of("refs/heads/main", 1));
  assert.notEqual(of("refs/heads/main", 1, "a"), of("refs/heads/main", 2, "a"));
  assert.equal(group[2], "false");
  assert.ok(!/group: macos/.test(CI + RELEASE));
});

test("darwin-arm64 runs everything on every event: Go, the scripts, the signed build, the tarball, install.sh and the update", () => {
  const order = [
    "go vet",
    "go test",
    "scripts",
    "native",
    "the signed gasho-plugin-host runs a hub part",
    "package",
    "tarball",
    "install.sh",
    "a machine without gasho-hub again",
    "the published versions",
    "this source",
    "update",
    "a machine without gasho-hub once more",
    "a version that serves the screen itself",
  ];
  const labels = darwin().map((s) => s.label);
  assert.deepEqual(labels.filter((l) => order.includes(l)), order);
  assert.equal(field(MACOS, "darwin", "if"), "");
  // The only conditions: gasho-plugin-host is built when none was kept, and the logs are shown whatever happened.
  for (const s of darwin()) {
    const expected = s.label === "the services and their logs" ? "always()" : s.if === NOT_KEPT ? NOT_KEPT : "";
    assert.equal(s.if, expected, s.label);
  }
  for (const label of order) assert.equal(named(label).if, "", label);
  assert.match(named("go vet").text, /run: go vet \.\/\.\.\./);
  assert.match(named("go test").text, /run: go test -count=1 -race \.\/\.\.\./);
  assert.match(named("scripts").text, /run: node --test scripts\/\*\.test\.ts scripts\/\*\/\*\.test\.ts/);
  assert.match(named("native").text, /run: node scripts\/native\.ts darwin-arm64\n\s+env:\n\s+GASHO_SIGNING: trial/);
  assert.match(named("package").text, /run: node scripts\/pack\.ts\n\s+env:\n\s+GASHO_NATIVE_REQUIRED: "darwin-arm64 linux-x64"/);
  assert.match(named("tarball").text, /run: node scripts\/check-release\.ts\n[\s\S]*GASHO_SIGNING_REQUIRED: trial/);
  assert.match(named("install.sh").text, /run: sh scripts\/check-install\.sh dist\/release$/m);
  const cache = darwin().filter((s) => s.label === "./.github/actions/go-cache");
  assert.deepEqual(cache.map((s) => /mode: (\w+)/.exec(s.text)?.[1]), ["restore", "save"]);
});

// 4rtofl/Gasho.Hub#411: the update starts from what the machines have, and not from a build of this repository.
test("the update starts from published versions of gasho-hub and gasho-web, and nothing builds or installs gasho-web", () => {
  const env = (workflow: string) => /^env:\n((?:  .*\n)+)/m.exec(workflow)?.[1];
  assert.match(env(CI) ?? "", /^  UPDATE_FROM: 1\.\d+\.\d+\n  SERVES_SCREEN: 1\.1\.0\n$/);
  assert.equal(env(MACOS), env(CI));
  for (const [workflow, key] of [[CI, "update"], [MACOS, "darwin"]] as const) {
    const text = steps(workflow, key).map((s) => s.text).join("\n");
    assert.deepEqual([...text.matchAll(/node scripts\/published\.ts (.*)/g)].map((m) => m[1]), [
      'gasho-hub "$UPDATE_FROM" dist/releases',
      'gasho-hub "$SERVES_SCREEN" dist/releases',
      'gasho-web "$UPDATE_FROM" dist/web-releases',
    ]);
    assert.match(text, /node scripts\/next-release\.ts 1\.999\.0 --platform/);
    assert.match(text, /sh scripts\/check-update\.sh dist\/releases "\$UPDATE_FROM" 1\.999\.0 dist\/web-releases/);
    assert.match(text, /sh scripts\/check-reinstall\.sh dist\/releases "\$SERVES_SCREEN" 1\.999\.0 dist\/web-releases/);
  }
  assert.ok(!/scripts\/gasho-web\.ts|Gasho\.Web/.test(CI + MACOS));
});

test("darwin-arm64 packs Linux's gasho-hub, which a job of Linux builds in the same run", () => {
  assert.equal(field(MACOS, "darwin", "needs"), "[linux]");
  assert.equal(field(MACOS, "linux", "runs-on"), "ubuntu-latest");
  const linux = steps(MACOS, "linux");
  const text = linux.map((s) => s.text).join("\n");
  assert.match(text, /run: node scripts\/native\.ts linux-x64\n\s+env:\n\s+GASHO_PLUGIN_HOST: /);
  const upload = linux.find((s) => s.label === "actions/upload-artifact@v4")!.text;
  assert.match(upload, /path: native\/\n/);
  // A release has artifacts of its own in the same run, which its last job takes by the pattern native-*.
  const name = /name: (\S+)/.exec(upload)?.[1] ?? "";
  assert.match(name, /^macos-/);
  assert.match(named("actions/download-artifact@v4").text, new RegExp(`name: ${name}\\b`));
});

// gasho-plugin-host (4rtofl/Gasho.Epic#1176, 4rtofl/Gasho.Hub#335): built once for each machine from Gasho.Daemon, at the
// commit plugin-host.ts says for the pull request, and put beside gasho-hub by native.ts, which signs both.
const NOT_KEPT = "steps.built.outputs.cache-hit != 'true'";
const PLUGIN_HOSTS: [string, string, string, string][] = [
  [CI, "plugin-host-linux", "linux-x64", "steps.daemon.outputs.ref"],
  [CI, "plugin-host-windows", "windows-x64", "steps.daemon.outputs.ref"],
  [MACOS, "linux", "linux-x64", "steps.daemon.outputs.ref"],
  [MACOS, "darwin", "darwin-arm64", "needs.linux.outputs.daemon"],
];

test("gasho-plugin-host is built from Gasho.Daemon for each machine, and runs the tests' hub part", () => {
  for (const [workflow, key, platform, ref] of PLUGIN_HOSTS) {
    const text = steps(workflow, key).map((s) => s.text).join("\n");
    assert.ok(text.includes(`repository: 4rtofl/Gasho.Daemon\n          ref: \${{ ${ref} }}\n          path: gasho-daemon`), `${key} takes Gasho.Daemon at ${ref}`);
    assert.match(text, new RegExp(`run: node scripts/plugin-host\\.ts build ${platform} gasho-daemon dist/plugin-host\\n\\s+env:\\n\\s+GASHO_CARGO_PROFILE: ci`));
  }
  const host = steps(CI, "plugin-host-linux").map((s) => s.text).join("\n");
  assert.match(host, /run: node scripts\/plugin-host\.ts ref\n\s+env:\n(\s+\w+: .*\n)*\s+TITLE: \$\{\{ github\.event\.pull_request\.title \}\}/, "CI reads the commit for the pull request's Epic");
  assert.match(host, /run: node scripts\/plugin-host\.ts probe gasho-daemon dist\/plugin-host/);
  assert.match(host, /name: plugin-host-linux-x64\n\s+path: dist\/plugin-host\//);
  // Both machines of a run of macos.yml have the same commit's; by hand, the one for the branch's pull request.
  assert.match(job(MACOS, "linux").join("\n"), /outputs:\n\s+daemon: \$\{\{ steps\.daemon\.outputs\.ref \}\}/);
  const ref = steps(MACOS, "linux").find((s) => /id: daemon/.test(s.text))!.text;
  assert.match(ref, /pulls\?state=open&head=\$GITHUB_REPOSITORY_OWNER:\$GITHUB_REF_NAME/);
  assert.match(ref, /node scripts\/plugin-host\.ts ref/);
  // Unsigned on Linux, it runs there; darwin's runs once signed (below).
  assert.ok(steps(CI, "plugin-host-linux").some((s) => /dist\/plugin-host\/gasho-plugin-host check dist\/plugin-host\/hub-probe\.wasm/.test(s.text)));
  assert.equal(field(CI, "native", "needs"), "[plugin-host-linux]");
  assert.match(steps(CI, "native").map((s) => s.text).join("\n"), /run: node scripts\/native\.ts linux-x64\n\s+env:\n\s+GASHO_PLUGIN_HOST: \$\{\{ github\.workspace \}\}\/dist\/plugin-host\/gasho-plugin-host/);
  // The version the update goes to has it too.
  assert.match(steps(CI, "update").map((s) => s.text).join("\n"), /GASHO_PLUGIN_HOST: \$\{\{ github\.workspace \}\}\/dist\/plugin-host\/gasho-plugin-host/);
  // darwin-arm64: signed by native.ts beside gasho-hub, it runs wasmtime's code with the entitlements allow-jit and
  // allow-unsigned-executable-memory.
  assert.match(named("native").text, /GASHO_PLUGIN_HOST: \$\{\{ github\.workspace \}\}\/dist\/plugin-host\/gasho-plugin-host/);
  const check = named("the signed gasho-plugin-host runs a hub part").text;
  assert.match(check, /codesign -d --entitlements - native\/darwin-arm64\/gasho-plugin-host/);
  assert.match(check, /native\/darwin-arm64\/gasho-plugin-host check dist\/plugin-host\/hub-probe\.wasm/);
  assert.match(named("this source").text, /GASHO_PLUGIN_HOST: \$\{\{ github\.workspace \}\}\/dist\/plugin-host\/gasho-plugin-host/);
});

// Every pull request's native and update wait for gasho-plugin-host (linux-x64): one built for a commit of Gasho.Daemon
// is kept (actions/cache, by the commit, the machine and plugin-host.ts) and not built again. A push to main builds and
// keeps main's gitlink's, which every pull request without a change of Gasho.Daemon reads.
test("a gasho-plugin-host built for a commit of Gasho.Daemon is kept, and not built again", () => {
  for (const [workflow, key, platform, ref] of PLUGIN_HOSTS) {
    const all = steps(workflow, key);
    const cacheKey = `gasho-plugin-host-${platform}-ci-\${{ ${ref} }}-\${{ hashFiles('scripts/plugin-host.ts') }}`;
    const restore = all.findIndex((s) => s.label === "actions/cache/restore@v4");
    const save = all.findIndex((s) => s.label === "actions/cache/save@v4");
    if (ref.startsWith("steps.")) assert.ok(restore > all.findIndex((s) => /id: daemon/.test(s.text)), `${key} looks for one built after it reads the commit`);
    for (const at of [restore, save]) {
      assert.match(all[at].text, /path: dist\/plugin-host\n/);
      assert.ok(all[at].text.includes(`key: ${cacheKey}`), `${key}: ${all[at].text}`);
    }
    assert.match(all[restore].text, /id: built/);
    // Gasho.Daemon's checkout, Rust, its cache, the build, the probe and the save: only when none was kept.
    const building = all.slice(restore + 1, save + 1);
    assert.ok(building.length >= 5, `${key} has its steps to build`);
    for (const s of building) assert.equal(s.if, NOT_KEPT, `${key}: ${s.label} runs only when none was kept`);
    // What runs it (linux) and the upload, always.
    for (const s of all.slice(save + 1).filter((s) => s.label !== "the services and their logs")) assert.equal(s.if, "", `${key}: ${s.label}`);
  }
});

// A release publishes only a commit whose check of macOS passed (scripts/macos-result.ts reads its result).
test("the result of the check in a release is left on the commit, by a job that runs none of the commit's code", () => {
  const key = "macos-result";
  assert.equal(field(RELEASE, key, "needs"), "[plan, macos]");
  const runs = (result: string) => evaluate(field(RELEASE, key, "if"), { cancelled: () => false, needs: { macos: { result } } });
  for (const result of ["success", "failure", "cancelled"]) assert.equal(runs(result), true, result);
  assert.equal(runs("skipped"), false);
  const all = steps(RELEASE, key);
  assert.deepEqual(all.map((s) => s.label), ["actions/checkout@v4", "actions/setup-node@v4", 'node scripts/macos-result.ts record "$SHA"']);
  // This workflow's own scripts, and not the released commit's; no npm install.
  assert.ok(!/ref:/.test(all[0].text));
  assert.match(job(RELEASE, key).join("\n"), /permissions:\n      contents: read\n      actions: read\n      statuses: write\n/);
  // No other job can write a status.
  assert.equal((CI + MACOS + RELEASE).match(/statuses: write/g)?.length, 1);
});

test("a release publishes only when macOS passed, on main or in the release, which checks it only without a result", () => {
  const plan = job(RELEASE, "plan").join("\n");
  assert.match(plan, /if: steps\.plan\.outputs\.todo == 'true'\n\s+run: node scripts\/macos-result\.ts read "\$REF"/);
  const todo = /^      todo: (.*)$/m.exec(plan)?.[1] ?? "";
  const outputs = (todoOfPlan: string, macos: string) => ({ todo: String(evaluate(todo, { steps: { plan: { outputs: { todo: todoOfPlan } }, macos: { outputs: { macos } } } })), macos });
  const checks = (todoOfPlan: string, macos: string) => evaluate(field(RELEASE, "macos", "if"), { needs: { plan: { outputs: outputs(todoOfPlan, macos) } } });
  assert.equal(checks("true", "missing"), true);
  assert.equal(checks("true", "passed"), false);
  // Being checked on main: this run builds and publishes nothing.
  assert.equal(outputs("true", "running").todo, "false");
  assert.equal(checks("true", "running"), false);
  assert.equal(checks("false", ""), false);

  assert.equal(field(RELEASE, "macos", "uses"), "./.github/workflows/macos.yml");
  const call = job(RELEASE, "macos").join("\n");
  assert.match(call, /ref: \$\{\{ needs\.plan\.outputs\.sha \}\}/);
  assert.ok(!/secrets/.test(call.replace(/^ *#.*$/gm, "")), "none of the release's secrets");

  assert.match(field(RELEASE, "release", "needs"), /\bmacos\b/);
  const publishes = (macos: string, result: string, native = "success") =>
    evaluate(field(RELEASE, "release", "if"), { cancelled: () => false, needs: { plan: { outputs: outputs("true", macos) }, native: { result: native }, macos: { result } } });
  assert.equal(publishes("passed", "skipped"), true);
  assert.equal(publishes("missing", "success"), true);
  for (const result of ["failure", "cancelled", "skipped"]) assert.equal(publishes("missing", result), false, result);
  assert.equal(publishes("running", "skipped"), false);
  assert.equal(publishes("", "skipped"), false);
  assert.equal(publishes("passed", "skipped", "failure"), false);
});

/**
 * The jobs of release.yml that a run makes, with what the plan said of macOS and how each job ends when it runs (success
 * unless said). As GitHub decides it: a job whose `if` has no status function is skipped unless every job before it, also
 * the ones its needs need, succeeded; a skipped one is not a success.
 */
function released(plan: { todo?: string; macos: string }, ends: Record<string, string> = {}): string[] {
  const results: Record<string, string> = {};
  const outputs = { todo: "true", ...plan };
  const needsOf = (key: string) => (/^\[?([^\]]*)\]?$/.exec(field(RELEASE, key, "needs"))?.[1] ?? "").split(",").map((n) => n.trim()).filter(Boolean);
  const before = (key: string): string[] => needsOf(key).flatMap((n) => [n, ...before(n)]);
  for (const key of jobs(RELEASE)) {
    const condition = field(RELEASE, key, "if");
    const needs = Object.fromEntries(needsOf(key).map((n) => {
      assert.ok(n in results, `${key} is after ${n}, which it needs`);
      return [n, { result: results[n], outputs: n === "plan" ? outputs : {} }];
    }));
    const succeeded = before(key).every((n) => results[n] === "success");
    const runs = (/\b(cancelled|always|failure|success)\(\)/.test(condition) || succeeded) && (condition === "" || evaluate(condition, { cancelled: () => false, needs }) === true);
    results[key] = runs ? (ends[key] ?? "success") : "skipped";
  }
  return Object.keys(results).filter((key) => results[key] !== "skipped");
}

// macOS runners often do not come: beside the check, the builds of macOS were made and thrown away (4rtofl/Gasho.Hub#380).
test("without a result, a release builds nothing until its check of macOS passed", () => {
  assert.deepEqual(released({ macos: "missing" }), ["plan", "macos", "macos-result", "plugin-host", "native", "release"]);
  // Failed, or no runner came (cancelled): no build, and nothing is published.
  for (const end of ["failure", "cancelled"]) assert.deepEqual(released({ macos: "missing" }, { macos: end }), ["plan", "macos", "macos-result"], end);
  // The builds are after the check, and not only in the end.
  assert.match(field(RELEASE, "plugin-host", "needs"), /\bmacos\b/);
});

test("with a result that passed, a release builds and publishes without the check, and with none to make it does nothing", () => {
  assert.deepEqual(released({ macos: "passed" }), ["plan", "plugin-host", "native", "release"]);
  assert.deepEqual(released({ macos: "passed" }, { "plugin-host": "cancelled" }), ["plan", "plugin-host"]);
  assert.deepEqual(released({ macos: "passed" }, { native: "failure" }), ["plan", "plugin-host", "native"]);
  // Nothing to release, or main's check still waits or runs.
  assert.deepEqual(released({ todo: "false", macos: "" }), ["plan"]);
  assert.deepEqual(released({ todo: "false", macos: "running" }), ["plan"]);
  // The plan stopped, as when macOS failed.
  assert.deepEqual(released({ todo: "", macos: "failed" }, { plan: "failure" }), ["plan"]);
});

test("a build that got no runner after the check passed is made again by the next release, without the check", () => {
  // The check's result is left on the commit whatever becomes of the builds: it waits for the check alone.
  for (const build of ["plugin-host", "native"]) {
    const run = released({ macos: "missing" }, { [build]: "cancelled" });
    assert.ok(run.includes("macos-result"), build);
    assert.ok(!run.includes("release"), build);
  }
  assert.equal(field(RELEASE, "macos-result", "needs"), "[plan, macos]");
  // The next run reads that status, and finds the commit passed.
  const status = { context: CONTEXT, state: "success", updated_at: "2026-12-23T10:00:00Z", target_url: null };
  const macos = macosResult([], [status]).result;
  assert.equal(macos, "passed");
  assert.deepEqual(released({ macos }), ["plan", "plugin-host", "native", "release"]);
});

test("a draft measures (perf.yml) on linux-x64 alone, and any other run on darwin-arm64 too", () => {
  assert.equal(on(PERF).includes("    types: [opened, synchronize, reopened, ready_for_review]"), true);
  const include = /^        include: \$\{\{ fromJSON\(github\.event\.pull_request\.draft && '(.*)' \|\| '(.*)'\) \}\}$/m.exec(PERF);
  assert.ok(include, "perf.yml chooses its machines by whether the pull request is a draft");
  const linux = { machine: "linux-x64", runner: "ubuntu-latest" };
  assert.deepEqual(JSON.parse(include[1]), [linux]);
  assert.deepEqual(JSON.parse(include[2]), [linux, { machine: "darwin-arm64", runner: "macos-15" }]);
});
