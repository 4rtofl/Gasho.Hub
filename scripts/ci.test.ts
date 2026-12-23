// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the darwin-arm64 job of CI (.github/workflows/ci.yml) runs: node --test scripts/. A pull request runs every
// check of macOS; a push to main runs only the Go tests and vet and the scripts' tests, and saves the Go cache, with the
// native step's build in it (4rtofl/Gasho.Hub#329). Read from the workflow's text, as it has no YAML library.
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";

const ROOT = path.resolve(import.meta.dirname, "..");
const CI = fs.readFileSync(path.join(ROOT, ".github/workflows/ci.yml"), "utf8");
const PULL_REQUEST = "github.event_name == 'pull_request'";
const PUSH = "github.event_name == 'push'";
const PERF = fs.readFileSync(path.join(ROOT, ".github/workflows/perf.yml"), "utf8");
// Needed by the change, and not for a draft (github.event.pull_request is null, so not a draft, on a push).
const NEEDS_DARWIN = "    if: needs.changes.outputs.darwin == 'true' && !github.event.pull_request.draft";
const TYPES = "  pull_request:\n    types: [opened, synchronize, reopened, ready_for_review]\n";

/** The lines of one job of ci.yml (its key at two spaces, to the next job's). */
function job(key: string): string[] {
  const lines = CI.split("\n");
  const start = lines.indexOf(`  ${key}:`);
  assert.ok(start >= 0, `ci.yml has the ${key} job`);
  let end = start + 1;
  while (end < lines.length && !/^  [a-z][a-z0-9-]*:$/.test(lines[end])) end++;
  return lines.slice(start, end);
}

interface Step {
  /** The step's name, or what it uses or runs when it has none. */
  label: string;
  /** Its `if`, or "" for none. */
  if: string;
  text: string;
}

/** The steps of a job, in order. */
function steps(key: string): Step[] {
  const lines = job(key);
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

const darwin = () => steps("darwin");
const named = (label: string) => {
  const found = darwin().filter((s) => s.label === label);
  assert.equal(found.length, 1, `darwin-arm64 has one step ${label}`);
  return found[0];
};

test("a push to main runs the darwin-arm64 job, with the Go tests and vet, the scripts' tests and the Go cache", () => {
  assert.ok(job("darwin").includes(NEEDS_DARWIN));
  // The changes job needs darwin-arm64 for every event but a pull request.
  const changes = job("changes").join("\n");
  assert.match(changes, /if \[ "\$EVENT" != pull_request \]; then\n\s+echo darwin=true >>"\$GITHUB_OUTPUT"\n\s+exit 0/);
  for (const label of ["actions/checkout@v4", "actions/setup-node@v4", "npm ci", "actions/setup-go@v5", "go vet", "go test", "scripts"]) {
    assert.equal(named(label).if, "", `${label} runs on every event`);
  }
  assert.match(named("go vet").text, /run: go vet \.\/\.\.\./);
  assert.match(named("go test").text, /run: go test -count=1 -race \.\/\.\.\./);
  assert.match(named("scripts").text, /run: node --test scripts\/\*\.test\.ts scripts\/\*\/\*\.test\.ts/);
  const cache = darwin().filter((s) => s.label === "./.github/actions/go-cache");
  assert.deepEqual(cache.map((s) => [s.if, /mode: (\w+)/.exec(s.text)?.[1]]), [["", "restore"], ["", "save"]], "the Go cache is restored and saved on every event");
});

// macOS runners are few, so a draft does not take one (4rtofl/Gasho.Hub#358). GitHub counts a skipped job as passed, and
// the auto-merge merges at once when a draft whose required checks passed is made ready: no skipped job may have the
// required check's name. GitHub does not evaluate the name of a skipped job, and shows the expression itself.
test("the darwin-arm64 check: none for a draft, macOS's when the change needs it, Linux's when it does not", () => {
  assert.ok(CI.includes(TYPES));
  const keys = [...CI.slice(CI.indexOf("\njobs:\n")).matchAll(/^  ([a-z][a-z0-9-]*):$/gm)].map((m) => m[1]);
  /** The jobs of a run: the name of each one's check, and its runner ("" when skipped). */
  const run = (draft: boolean, darwin: boolean) => {
    const evaluate = (expression: string): unknown => new Function("github", "needs", `return ${expression}`)(
      { event_name: "pull_request", event: { pull_request: { draft } } },
      { changes: { outputs: { darwin: String(darwin) } } },
    );
    return keys.map((key) => {
      const field = (name: string) => job(key).find((l) => l.startsWith(`    ${name}: `))?.slice(`    ${name}: `.length) ?? "";
      const skipped = field("if") !== "" && !evaluate(field("if"));
      const expression = /^\$\{\{ (.*) \}\}$/.exec(field("name"))?.[1];
      // One that is a string alone may be read as the string, and not as an expression.
      if (expression) assert.match(expression, /^github\./, `${key}'s name reads a context`);
      return { name: expression && !skipped ? evaluate(expression) : (expression ?? field("name")), runner: skipped ? "" : field("runs-on") };
    });
  };
  const checks = (jobs: ReturnType<typeof run>) => jobs.filter((j) => j.name === "darwin-arm64").map((j) => j.runner);
  const macos = (jobs: ReturnType<typeof run>) => jobs.filter((j) => j.runner.startsWith("macos")).map((j) => j.name);
  const linux = (jobs: ReturnType<typeof run>) => jobs.filter((j) => j.runner === "ubuntu-latest" && j.name !== "darwin-arm64").map((j) => j.name);
  for (const darwin of [true, false]) {
    assert.deepEqual(checks(run(true, darwin)), [], "a draft has no darwin-arm64 check, not even a skipped one");
    assert.deepEqual(macos(run(true, darwin)), []);
    assert.deepEqual(linux(run(true, darwin)), linux(run(false, true)), "a draft runs every job of Linux");
  }
  assert.equal(linux(run(true, true)).length, 11);
  assert.deepEqual(checks(run(false, true)), ["macos-15"]);
  assert.deepEqual(macos(run(false, true)), ["gasho-plugin-host (darwin-arm64)", "darwin-arm64"]);
  assert.deepEqual(checks(run(false, false)), ["ubuntu-latest"]);
  assert.deepEqual(macos(run(false, false)), []);
});

test("a draft measures (perf.yml) on linux-x64 alone, and any other run on darwin-arm64 too", () => {
  assert.ok(PERF.includes(TYPES));
  const include = /^        include: \$\{\{ fromJSON\(github\.event\.pull_request\.draft && '(.*)' \|\| '(.*)'\) \}\}$/m.exec(PERF);
  assert.ok(include, "perf.yml chooses its machines by whether the pull request is a draft");
  const linux = { machine: "linux-x64", runner: "ubuntu-latest" };
  assert.deepEqual(JSON.parse(include[1]), [linux]);
  assert.deepEqual(JSON.parse(include[2]), [linux, { machine: "darwin-arm64", runner: "macos-15" }]);
});

test("a push to main builds gasho-hub as the native step does, for the Go cache that pull requests read", () => {
  const warm = named("the native build's Go cache");
  assert.equal(warm.if, PUSH);
  assert.match(warm.text, /run: go build -trimpath -ldflags "-s -w" -o \/dev\/null \.\/cmd\/gasho-hub/);
  assert.match(warm.text, /working-directory: go/);
  assert.match(warm.text, /CGO_ENABLED: "0"/);
  assert.match(warm.text, /GOOS: darwin/);
  assert.match(warm.text, /GOARCH: arm64/);
  // The same flags as native.ts's build, so that the same packages are cached.
  const native = fs.readFileSync(path.join(ROOT, "scripts/native.ts"), "utf8");
  assert.match(native, /\["build", "-trimpath", "-ldflags", "-s -w", "-o", path\.join\(dir, BINARY\), "\.\/cmd\/gasho-hub"\]/);
  assert.match(native, /CGO_ENABLED: "0"/);
  // Before the cache is saved.
  const labels = darwin().map((s) => s.label);
  assert.ok(labels.indexOf("the native build's Go cache") < labels.lastIndexOf("./.github/actions/go-cache"));
});

test("only a pull request runs native, package, tarball, install.sh and the update on macOS", () => {
  const heavy = ["native", "the signed gasho-plugin-host runs a hub part", "package", "tarball", "install.sh", "a machine without gasho-hub again", "1.1.0 and this source", "update"];
  for (const label of heavy) assert.equal(named(label).if, PULL_REQUEST, `${label} runs on a pull request alone`);
  const downloads = darwin().filter((s) => s.label === "actions/download-artifact@v4");
  assert.deepEqual(downloads.map((s) => [s.if, /name: ([\w-]+)/.exec(s.text)?.[1]]), [[PULL_REQUEST, "plugin-host-darwin-arm64"], [PULL_REQUEST, "native-linux-x64"], [PULL_REQUEST, "web-releases"]]);
  assert.equal(named("the services and their logs").if, `always() && ${PULL_REQUEST}`);
  // A pull request still checks them all, in the same order, with the trial's signing.
  const labels = darwin().map((s) => s.label);
  const order = ["go vet", "go test", "scripts", ...heavy];
  assert.deepEqual(labels.filter((l) => order.includes(l)), order);
  assert.match(named("native").text, /run: node scripts\/native\.ts darwin-arm64\n\s+env:\n\s+GASHO_SIGNING: trial/);
  assert.match(named("package").text, /run: node scripts\/pack\.ts\n\s+env:\n\s+GASHO_NATIVE_REQUIRED: "1"/);
  assert.match(named("tarball").text, /run: node scripts\/check-release\.ts\n[\s\S]*GASHO_SIGNING_REQUIRED: trial/);
  assert.match(named("install.sh").text, /run: sh scripts\/check-install\.sh dist\/release dist\/web-releases/);
  assert.match(named("update").text, /run: sh scripts\/check-update\.sh dist\/releases 1\.1\.0 1\.2\.0 dist\/web-releases/);
});

// gasho-plugin-host (4rtofl/Gasho.Epic#1176, 4rtofl/Gasho.Hub#335): built once for each machine from Gasho.Daemon, at the
// commit plugin-host.ts says for the pull request, and put beside gasho-hub by native.ts, which signs both.
test("gasho-plugin-host is built from Gasho.Daemon for each machine, and runs the tests' hub part", () => {
  for (const [key, platform] of [["plugin-host-linux", "linux-x64"], ["plugin-host-darwin", "darwin-arm64"]]) {
    const all = steps(key);
    const text = all.map((s) => s.text).join("\n");
    assert.match(text, /run: node scripts\/plugin-host\.ts ref\n\s+env:\n(\s+\w+: .*\n)*\s+TITLE: \$\{\{ github\.event\.pull_request\.title \}\}/, `${key} reads the commit for the pull request's Epic`);
    assert.match(text, /repository: 4rtofl\/Gasho\.Daemon\n\s+ref: \$\{\{ steps\.daemon\.outputs\.ref \}\}\n\s+path: gasho-daemon/);
    assert.match(text, new RegExp(`run: node scripts/plugin-host\\.ts build ${platform} gasho-daemon dist/plugin-host\\n\\s+env:\\n\\s+GASHO_CARGO_PROFILE: ci`));
    assert.match(text, /run: node scripts\/plugin-host\.ts probe gasho-daemon dist\/plugin-host/);
    assert.match(text, new RegExp(`name: plugin-host-${platform}\\n\\s+path: dist/plugin-host/`));
  }
  assert.ok(job("plugin-host-darwin").includes(NEEDS_DARWIN));
  // Unsigned on Linux, it runs there; darwin's runs once signed (below).
  assert.ok(steps("plugin-host-linux").some((s) => /dist\/plugin-host\/gasho-plugin-host check dist\/plugin-host\/hub-probe\.wasm/.test(s.text)));
  assert.ok(job("native").some((l) => /needs: \[plugin-host-linux\]/.test(l)));
  assert.match(steps("native").map((s) => s.text).join("\n"), /run: node scripts\/native\.ts linux-x64\n\s+env:\n\s+GASHO_PLUGIN_HOST: \$\{\{ github\.workspace \}\}\/dist\/plugin-host\/gasho-plugin-host/);
  // The version the update goes to has it too.
  assert.match(steps("update").map((s) => s.text).join("\n"), /GASHO_PLUGIN_HOST: \$\{\{ github\.workspace \}\}\/dist\/plugin-host\/gasho-plugin-host/);
  // darwin-arm64: signed by native.ts beside gasho-hub, it runs wasmtime's code with the entitlements allow-jit and
  // allow-unsigned-executable-memory.
  assert.match(named("native").text, /GASHO_PLUGIN_HOST: \$\{\{ github\.workspace \}\}\/dist\/plugin-host\/gasho-plugin-host/);
  const check = named("the signed gasho-plugin-host runs a hub part").text;
  assert.match(check, /codesign -d --entitlements - native\/darwin-arm64\/gasho-plugin-host/);
  assert.match(check, /native\/darwin-arm64\/gasho-plugin-host check dist\/plugin-host\/hub-probe\.wasm/);
  assert.match(named("1.1.0 and this source").text, /GASHO_PLUGIN_HOST: \$\{\{ github\.workspace \}\}\/dist\/plugin-host\/gasho-plugin-host/);
});

// Every pull request's native and update wait for gasho-plugin-host (linux-x64): one built for a commit of Gasho.Daemon
// is kept (actions/cache, by the commit, the machine and plugin-host.ts) and not built again. A push to main builds and
// keeps main's gitlink's, which every pull request without a change of Gasho.Daemon reads.
test("a gasho-plugin-host built for a commit of Gasho.Daemon is kept, and not built again", () => {
  for (const [key, platform] of [["plugin-host-linux", "linux-x64"], ["plugin-host-darwin", "darwin-arm64"]]) {
    const all = steps(key);
    const cacheKey = `gasho-plugin-host-${platform}-ci-\${{ steps.daemon.outputs.ref }}-\${{ hashFiles('scripts/plugin-host.ts') }}`;
    const restore = all.findIndex((s) => s.label === "actions/cache/restore@v4");
    const save = all.findIndex((s) => s.label === "actions/cache/save@v4");
    assert.ok(restore > all.findIndex((s) => s.label === "node scripts/plugin-host.ts ref"), `${key} looks for one built after it reads the commit`);
    for (const at of [restore, save]) {
      assert.match(all[at].text, /path: dist\/plugin-host\n/);
      assert.ok(all[at].text.includes(`key: ${cacheKey}`), `${key}: ${all[at].text}`);
    }
    assert.match(all[restore].text, /id: built/);
    const notBuilt = "steps.built.outputs.cache-hit != 'true'";
    // Gasho.Daemon's checkout, Rust, its cache, the build, the probe and the save: only when none was kept.
    const building = all.slice(restore + 1, save + 1).filter((s) => !/gasho-plugin-host check/.test(s.text));
    assert.ok(building.length >= 5, `${key} has its steps to build`);
    for (const s of building) assert.equal(s.if, notBuilt, `${key}: ${s.label} runs only when none was kept`);
    // What runs it (linux) and the upload, always.
    for (const s of all.slice(save + 1)) assert.equal(s.if, "", `${key}: ${s.label}`);
  }
});
