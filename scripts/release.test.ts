// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What a release says, and what it is made from (release.ts): node --test scripts/
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { test } from "node:test";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";
import type { Compared, HostSource } from "./plugin-host.ts";
import { buildVersion, gitlinkSource, GITLINK_URL, makePlan, nextVersion, notesSection, parseGitlink, parseSeries, readGitlink, readSeries, releaseNotes, type PlanDeps } from "./release.ts";

test("the section under ## リリースの文 of a pull request's description is read up to the next heading", () => {
  assert.equal(notesSection(null), "");
  assert.equal(notesSection("## つくり\n\nなにか"), "");
  const body = "前置き\r\n\r\n## リリースの文\r\n\r\n- 7742 も開けてください\r\n\r\n```sh\r\n## not a heading\r\n```\r\n### 細かいこと\r\n\r\nそのまま\r\n\r\n## 確かめ\r\n\r\nここは入らない";
  assert.equal(notesSection(body), "- 7742 も開けてください\n\n```sh\n## not a heading\n```\n### 細かいこと\n\nそのまま");
});

test("a release says how its version went up, its pull requests, and what they tell those who update", () => {
  assert.equal(releaseNotes("1.0.0", undefined, []), "gasho-hub 1.0.0（最初の公開）\n");
  assert.equal(releaseNotes("1.0.5", "1.0.4", [{ number: 3, title: "直す", labels: [] }]), "gasho-hub 1.0.4 → 1.0.5（修正）\n\n## マージした PR\n\n- #3 直す\n");
  // The label enhancement does not make it a feature: only the series does.
  assert.equal(releaseNotes("1.2.4", "1.2.3", [{ number: 50, title: "足す", labels: ["enhancement"] }]), "gasho-hub 1.2.3 → 1.2.4（修正）\n\n## マージした PR\n\n- #50 足す\n");
  const one = releaseNotes("1.3.0", "1.2.3", [
    { number: 33, title: "足す", labels: ["enhancement"], body: "## リリースの文\n\n先に 1.2.3 に上げてください。" },
    { number: 34, title: "直す", labels: [], body: "## つくり\n\nなにか" },
  ], { series: "1.3", issue: 6 });
  assert.equal(one, "gasho-hub 1.2.3 → 1.3.0（系列 1.3。4rtofl/Gasho.Epic#6）\n\n## マージした PR\n\n- #33 足す\n- #34 直す\n\n## お知らせ\n\n先に 1.2.3 に上げてください。\n");
  // The series went up with no change here; versions.json already says a newer series: only the x.y.
  assert.equal(releaseNotes("1.3.0", "1.2.3", [], { series: "1.3", issue: 6 }), "gasho-hub 1.2.3 → 1.3.0（系列 1.3。4rtofl/Gasho.Epic#6）\n\n## マージした PR\n\nなし\n");
  assert.equal(releaseNotes("1.3.0", "1.2.3", [], { series: "1.4", issue: 9 }), "gasho-hub 1.2.3 → 1.3.0（系列 1.3）\n\n## マージした PR\n\nなし\n");
  const two = releaseNotes("1.3.1", "1.3.0", [
    { number: 40, title: "移る", labels: [], body: "## リリースの文\n\n7742 も開ける。" },
    { number: 41, title: "直す", labels: [], body: "## リリースの文\n\nもう一つ。" },
  ]);
  assert.match(two, /^gasho-hub 1.3.0 → 1.3.1（修正）/);
  assert.match(two, /## お知らせ\n\n### #40 移る\n\n7742 も開ける。\n\n### #41 直す\n\nもう一つ。\n$/);
});

test("a series newer than x.y of the last tag releases <series>.0, with or without a change", () => {
  assert.deepEqual(nextVersion("1.2.3", "1.3", true), { version: "1.3.0", bump: "series" });
  assert.deepEqual(nextVersion("1.2.3", "1.3", false), { version: "1.3.0", bump: "series" });
  assert.deepEqual(nextVersion("1.0.14", "1.3", false), { version: "1.3.0", bump: "series" });
  assert.deepEqual(nextVersion("1.2.9", "1.10", false), { version: "1.10.0", bump: "series" });
});

test("x going up is a newer series too: y and z go back to 0", () => {
  assert.deepEqual(nextVersion("0.1.3", "1.3", false), { version: "1.3.0", bump: "series" });
  assert.deepEqual(nextVersion("1.9.4", "2.0", false), { version: "2.0.0", bump: "series" });
  assert.deepEqual(nextVersion("1.9.4", "2.0", true), { version: "2.0.0", bump: "series" });
});

test("the same series releases z up only when something changed", () => {
  assert.deepEqual(nextVersion("1.3.0", "1.3", true), { version: "1.3.1", bump: "patch" });
  assert.deepEqual(nextVersion("1.3.7", "1.3", true), { version: "1.3.8", bump: "patch" });
  assert.equal(nextVersion("1.3.0", "1.3", false), undefined);
});

test("a series older than x.y of the last tag stops the release", () => {
  assert.throws(() => nextVersion("1.3.0", "1.2", true), /the series 1.2 is older than the last version 1.3.0/);
  assert.throws(() => nextVersion("2.0.1", "1.9", false), /older/);
  assert.throws(() => nextVersion("1.10.0", "1.9", true), /older/);
});

test("versions.json is read from a URL or a file, and one that cannot be read or is not a series stops the release", async () => {
  assert.deepEqual(parseSeries('{"series": "1.3", "issue": 6}'), { series: "1.3", issue: 6 });
  for (const bad of ["", "{", "null", '{"series": "1.3"}', '{"series": 1.3, "issue": 6}', '{"series": "1.3.0", "issue": 6}', '{"series": "1.3", "issue": "6"}', '{"series": "1.3", "issue": 0}']) {
    assert.throws(() => parseSeries(bad), /versions\.json/, bad);
  }
  const urls: string[] = [];
  const get = async (url: string) => {
    urls.push(url);
    return '{"series": "1.3", "issue": 6}';
  };
  assert.deepEqual(await readSeries("https://example.test/versions.json", get), { series: "1.3", issue: 6 });
  assert.deepEqual(urls, ["https://example.test/versions.json"]);
  await assert.rejects(readSeries("https://example.test/versions.json", async () => {
    throw new Error("404 Not Found");
  }), /404/);
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-series-"));
  const file = path.join(dir, "versions.json");
  fs.writeFileSync(file, '{"series": "2.0", "issue": 15}\n');
  assert.deepEqual(await readSeries(file), { series: "2.0", issue: 15 });
  await assert.rejects(readSeries(path.join(dir, "none.json")), /ENOENT/);
});

test("a release tells the pull request of Gasho.Epic that moved the gitlink, when it is known", () => {
  const epic = { number: 211, title: "submodule を進める" };
  assert.equal(releaseNotes("1.0.0", undefined, [], undefined, epic), "gasho-hub 1.0.0（最初の公開）\n\n4rtofl/Gasho.Epic#211 submodule を進める から出した。\n");
  assert.equal(
    releaseNotes("1.0.5", "1.0.4", [{ number: 3, title: "直す", labels: [] }], undefined, epic),
    "gasho-hub 1.0.4 → 1.0.5（修正）\n\n4rtofl/Gasho.Epic#211 submodule を進める から出した。\n\n## マージした PR\n\n- #3 直す\n",
  );
});

const SHA = "2715093b527c054625a5e3e92fc3d84d2c29eb87";

test("the gitlink is read from GASHO_GITLINK_URL (an http(s) URL with the token, or a file: URL), or from Gasho.Epic's main", async () => {
  const saved = { url: process.env.GASHO_GITLINK_URL, gh: process.env.GH_TOKEN, github: process.env.GITHUB_TOKEN };
  try {
    delete process.env.GASHO_GITLINK_URL;
    assert.equal(gitlinkSource(), GITLINK_URL);
    assert.equal(GITLINK_URL, "https://api.github.com/repos/4rtofl/Gasho.Epic/contents/Gasho.Hub");
    process.env.GASHO_GITLINK_URL = "file:///tmp/gitlink";
    assert.equal(gitlinkSource(), "file:///tmp/gitlink");

    assert.equal(parseGitlink(`${SHA}\n`), SHA);
    assert.equal(parseGitlink(JSON.stringify({ name: "Gasho.Hub", type: "submodule", sha: SHA })), SHA);
    for (const bad of ["", "main", "{", "{}", '{"sha": "abc"}', SHA.slice(1)]) assert.throws(() => parseGitlink(bad), /gitlink/, bad);

    const seen: [string, Record<string, string>][] = [];
    const get = async (url: string, headers: Record<string, string>) => {
      seen.push([url, headers]);
      return JSON.stringify({ sha: SHA });
    };
    delete process.env.GH_TOKEN;
    delete process.env.GITHUB_TOKEN;
    assert.equal(await readGitlink("https://example.test/contents/Gasho.Hub", get), SHA);
    assert.equal(seen[0]?.[1].Authorization, undefined);
    process.env.GITHUB_TOKEN = "t1";
    await readGitlink("https://example.test/contents/Gasho.Hub", get);
    assert.equal(seen[1]?.[1].Authorization, "Bearer t1");
    process.env.GH_TOKEN = "t0";
    await readGitlink("https://example.test/contents/Gasho.Hub", get);
    assert.equal(seen[2]?.[1].Authorization, "Bearer t0");
    await assert.rejects(readGitlink("https://example.test/x", async () => {
      throw new Error("404 Not Found");
    }), /404/);

    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-gitlink-"));
    const file = path.join(dir, "gitlink");
    fs.writeFileSync(file, `${SHA}\n`);
    assert.equal(await readGitlink(pathToFileURL(file).href), SHA);
    fs.writeFileSync(file, JSON.stringify({ sha: SHA }));
    assert.equal(await readGitlink(pathToFileURL(file).href), SHA);
    await assert.rejects(readGitlink(pathToFileURL(path.join(dir, "none")).href), /ENOENT/);
    await assert.rejects(readGitlink(file), /not an http\(s\) or file: URL/);
  } finally {
    for (const [k, v] of [["GASHO_GITLINK_URL", saved.url], ["GH_TOKEN", saved.gh], ["GITHUB_TOKEN", saved.github]] as const) {
      if (v === undefined) delete process.env[k];
      else process.env[k] = v;
    }
  }
});

/** A repository with gasho-hub's version file, where commits and tags are made as main and the release make them. */
function repo() {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-plan-"));
  const git = (...args: string[]) => execFileSync("git", ["-c", "user.name=t", "-c", "user.email=t@example.test", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false", ...args], { cwd: root, encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim();
  git("init", "--quiet", "--initial-branch=main");
  // The release.ts of these rules (it reads GASHO_GITLINK_URL), on every commit after the first.
  fs.mkdirSync(path.join(root, "scripts"));
  fs.writeFileSync(path.join(root, "scripts/release.ts"), "process.env.GASHO_GITLINK_URL;\n");
  // Its pack.ts, which records what gasho-plugin-host was built from in the release.
  fs.writeFileSync(path.join(root, "scripts/pack.ts"), "manifest.pluginHost = host;\n");
  const write = (file: string, text: string) => {
    fs.mkdirSync(path.dirname(path.join(root, file)), { recursive: true });
    fs.writeFileSync(path.join(root, file), text);
  };
  const commit = (file: string, text: string, message: string) => {
    write(file, text);
    git("add", "--all");
    git("commit", "--quiet", "-m", message);
    return git("rev-parse", "HEAD");
  };
  return { root, git, commit };
}

/** The commit of Gasho.Daemon the last release's gasho-plugin-host was built from, and one after it. */
const DAEMON = "d".repeat(40);
const DAEMON_NEXT = "e".repeat(40);
const CRATES = ["plugin-host", "protocol", "wasm-host"];

/** What the plan reads: Gasho.Daemon has not moved since the last release, unless `host` says otherwise. */
function deps(root: string, gitlink: string | (() => Promise<string>), published: string[], pulls: string[] = [], host: Partial<PlanDeps> = {}): PlanDeps {
  return {
    root,
    gitlink: typeof gitlink === "string" ? async () => gitlink : gitlink,
    series: async () => ({ series: "1.3", issue: 6 }),
    published: () => published,
    pulls: (range) => {
      pulls.push(range);
      return [{ number: 7, title: "直す", labels: [] }];
    },
    epic: () => ({ number: 211, title: "submodule を進める" }),
    daemon: async () => DAEMON,
    pluginHost: () => ({ commit: DAEMON, crates: CRATES }),
    compare: async () => assert.fail("nothing to compare"),
    ...host,
  };
}

/** Gasho.Daemon moved on from `last` (what the last release says of its gasho-plugin-host), with these files changed. */
function moved(files: string[], last: HostSource | undefined = { commit: DAEMON, crates: CRATES }, compared: Partial<Compared> = {}): Partial<PlanDeps> {
  return {
    daemon: async () => DAEMON_NEXT,
    pluginHost: () => last,
    compare: async (from, to) => {
      assert.deepEqual([from, to], [DAEMON, DAEMON_NEXT]);
      return { ahead: true, complete: true, files, ...compared };
    },
  };
}

test("the plan releases from the gitlink, not from the head of main", async () => {
  const { root, git, commit } = repo();
  const tagged = commit("go/internal/version/version.go", 'var Version = "1.3.0"\n', "1.3.0");
  git("tag", "hub-v1.3.0");
  const fixed = commit("go/internal/hub/hub.go", "package hub // fixed\n", "直す (#7)");
  const docs = commit("docs/a.md", "a\n", "書く");

  // A pull request merged into main, with the gitlink still on the tag: nothing.
  assert.deepEqual(await makePlan(deps(root, tagged, ["1.3.0"])), { base: tagged, ref: tagged });

  // The gitlink moved to a commit with a change: z goes up, from that commit (not main's head), with its range.
  const ranges: string[] = [];
  const plan = await makePlan(deps(root, fixed, ["1.3.0"], ranges));
  assert.deepEqual(plan, {
    base: fixed,
    ref: fixed,
    daemon: DAEMON,
    release: { from: "1.3.0", version: "1.3.1", tag: "hub-v1.3.1", bump: "patch", why: "修正", pulls: [7], series: { series: "1.3", issue: 6 }, epic: { number: 211, title: "submodule を進める" } },
  });
  assert.deepEqual(ranges, [`hub-v1.3.0..${fixed}`]);
  assert.notEqual(plan.base, docs);

  // Moved on past what goes into a release only: nothing.
  git("tag", "hub-v1.3.1", fixed);
  assert.deepEqual(await makePlan(deps(root, docs, ["1.3.0", "1.3.1"])), { base: docs, ref: docs });
});

test("a last tag that is not an ancestor of the gitlink releases nothing, and the plan ends well", async () => {
  const { root, git, commit } = repo();
  const old = commit("go/internal/version/version.go", 'var Version = "1.3.0"\n', "1.3.0");
  git("tag", "hub-v1.3.0");
  commit("go/internal/hub/hub.go", "package hub\n", "直す");
  git("tag", "hub-v1.3.1");
  // The gitlink is behind the last tag (as while moving to these rules).
  assert.deepEqual(await makePlan(deps(root, old, ["1.3.0", "1.3.1"])), { base: old, ref: old });
  // Off its line altogether.
  git("checkout", "--quiet", "-b", "other", old);
  const off = commit("go/cmd/x.go", "package main\n", "ほか");
  assert.deepEqual(await makePlan(deps(root, off, ["1.3.0", "1.3.1"])), { base: off, ref: off });
});

test("a tag without a published release is published first, alone, from the tag", async () => {
  const { root, git, commit } = repo();
  commit("go/internal/version/version.go", 'var Version = "1.3.0"\n', "1.3.0");
  git("tag", "hub-v1.3.0");
  const fixed = commit("go/internal/hub/hub.go", "package hub\n", "直す");
  git("tag", "hub-v1.3.1");
  const more = commit("go/internal/hub/more.go", "package hub\n", "足す");
  assert.deepEqual(await makePlan(deps(root, more, ["1.3.0"])), { base: more, ref: "hub-v1.3.1", daemon: DAEMON, pending: "hub-v1.3.1" });
  assert.notEqual(fixed, more);
});

test("without its first tag, the version in the gitlink's source is released", async () => {
  const { root, commit } = repo();
  const first = commit("go/internal/version/version.go", 'var Version = "1.3.0"\n', "1.3.0");
  commit("go/internal/version/version.go", 'var Version = "1.3.5"\n', "main の先");
  const plan = await makePlan(deps(root, first, []));
  assert.equal(plan.ref, first);
  assert.equal(plan.release?.version, "1.3.0");
  assert.equal(plan.release?.bump, "first");
  assert.equal(plan.daemon, DAEMON);
});

/** A repository released at 1.3.0, whose gitlink has nothing new since. */
function released() {
  const { root, git, commit } = repo();
  commit("go/internal/version/version.go", 'var Version = "1.3.0"\n', "1.3.0");
  git("tag", "hub-v1.3.0");
  return { root, git, commit, base: commit("docs/a.md", "a\n", "書く") };
}

// 4rtofl/Gasho.Hub#398: what builds, signs and packs gasho-plugin-host goes into a release too.
test("a change of plugin-host.ts or of the entitlements alone is released", async () => {
  for (const file of ["scripts/plugin-host.ts", "scripts/gasho-plugin-host.entitlements"]) {
    const { root, commit } = released();
    const changed = commit(file, "changed\n", "直す");
    const plan = await makePlan(deps(root, changed, ["1.3.0"]));
    assert.equal(plan.release?.version, "1.3.1", file);
    assert.equal(plan.release?.bump, "patch", file);
  }
});

test("a change of Gasho.Daemon that goes into gasho-plugin-host alone is released, built from that commit", async () => {
  const { root, base } = released();
  for (const file of ["wasm-host/src/limits.rs", "plugin-host/src/main.rs", "wasm-host/wit/world.wit", "plugin-host/build.rs", "protocol/src/lib.rs", "wasm-host/Cargo.toml", "Cargo.toml", "Cargo.lock", "rust-toolchain.toml"]) {
    const ranges: string[] = [];
    const plan = await makePlan(deps(root, base, ["1.3.0"], ranges, moved(["README.md", file])));
    assert.equal(plan.release?.version, "1.3.1", file);
    assert.equal(plan.release?.bump, "patch", file);
    assert.equal(plan.ref, base, file);
    assert.equal(plan.daemon, DAEMON_NEXT, file);
    // No pull request of this repository goes into it.
    assert.deepEqual([plan.release?.pulls, ranges], [[], []], file);
  }
});

test("the release tells the pull request of Gasho.Epic that moved what it is released for", async () => {
  const { root, commit, base } = released();
  const asked: string[] = [];
  const epic = (submodule: string) => {
    asked.push(submodule);
    return { number: 212, title: submodule };
  };
  const host = await makePlan(deps(root, base, ["1.3.0"], [], { ...moved(["wasm-host/src/lib.rs"]), epic }));
  assert.deepEqual(host.release?.epic, { number: 212, title: "Gasho.Daemon" });
  const fixed = commit("go/internal/hub/hub.go", "package hub\n", "直す");
  await makePlan(deps(root, fixed, ["1.3.0"], [], { epic }));
  assert.deepEqual(asked, ["Gasho.Daemon", "Gasho.Hub"]);
});

test("a change of Gasho.Daemon that does not go into gasho-plugin-host releases nothing", async () => {
  const { root, base } = released();
  const files = ["daemon/src/daemon.rs", "terminal-host/src/main.rs", "docs/plugin-host.md", "README.md", "scripts/release.ts", "wasm-host/tests/limits.rs", "wasm-host/probe/src/lib.rs", "wasm-host/README.md", "plugin-host/tests/hub.rs", "plugin-host/probe/Cargo.lock", "protocol/schema/protocol.ts"];
  assert.deepEqual(await makePlan(deps(root, base, ["1.3.0"], [], moved(files))), { base, ref: base });
  // Not moved at all: nothing is compared (deps fails on it).
  assert.deepEqual(await makePlan(deps(root, base, ["1.3.0"])), { base, ref: base });
});

test("when the change of Gasho.Daemon cannot be told, it is released", async () => {
  const { root, base } = released();
  const last = { commit: DAEMON, crates: CRATES };
  const cases: Record<string, Partial<PlanDeps>> = {
    "a commit that is gone": { ...moved([]), compare: async () => undefined },
    "a list of files cut short": moved(["README.md"], last, { complete: false }),
    "a commit that does not follow the last one": moved([], last, { ahead: false }),
  };
  for (const [name, host] of Object.entries(cases)) assert.equal((await makePlan(deps(root, base, ["1.3.0"], [], host))).release?.version, "1.3.1", name);
  // One that could not be asked (GitHub does not answer) is no answer: the plan stops, and the next run looks again.
  await assert.rejects(makePlan(deps(root, base, ["1.3.0"], [], { ...moved([]), compare: async () => {
    throw new Error("502 Bad Gateway");
  } })), /nothing is released: 502/);
});

test("a last release without the record is released from once, and the next runs compare with what that one says", async () => {
  const { root, git, base } = released();
  const first = await makePlan(deps(root, base, ["1.3.0"], [], { ...moved([]), pluginHost: () => undefined, compare: async () => assert.fail("nothing to compare with") }));
  assert.equal(first.release?.version, "1.3.1");
  assert.equal(first.daemon, DAEMON_NEXT);
  // It is released, on the same commit of this repository, with its record.
  git("tag", "hub-v1.3.1", base);
  const asked: string[] = [];
  const next = (host: Partial<PlanDeps>) =>
    deps(root, base, ["1.3.0", "1.3.1"], [], {
      ...host,
      pluginHost: (tag) => {
        asked.push(tag);
        return { commit: DAEMON, crates: CRATES };
      },
    });
  assert.deepEqual(await makePlan(next({})), { base, ref: base });
  assert.deepEqual(await makePlan(next(moved(["daemon/src/daemon.rs"]))), { base, ref: base });
  assert.equal((await makePlan(next(moved(["wasm-host/src/lib.rs"])))).release?.version, "1.3.2");
  assert.deepEqual(asked, ["hub-v1.3.1", "hub-v1.3.1", "hub-v1.3.1"]);
});

test("a gitlink whose scripts write no record is not released for the lack of one: every run would release it again", async () => {
  const { root, git, commit } = repo();
  commit("scripts/pack.ts", "// no record\n", "前のしくみ");
  commit("go/internal/version/version.go", 'var Version = "1.3.0"\n', "1.3.0");
  git("tag", "hub-v1.3.0");
  const docs = commit("docs/a.md", "a\n", "書く");
  const none = { ...moved([]), pluginHost: () => undefined };
  assert.deepEqual(await makePlan(deps(root, docs, ["1.3.0"], [], none)), { base: docs, ref: docs });
  // The gitlink moves on to scripts that write it: released, as any change of them is.
  const now = commit("scripts/pack.ts", "manifest.pluginHost = host;\n", "このしくみ");
  assert.equal((await makePlan(deps(root, now, ["1.3.0"], [], none))).release?.version, "1.3.1");
});

test("what this repository changed is released without looking at Gasho.Daemon's changes", async () => {
  const { root, commit } = released();
  const fixed = commit("go/internal/hub/hub.go", "package hub\n", "直す");
  const unread = { daemon: async () => DAEMON_NEXT, pluginHost: () => assert.fail("not read") };
  const plan = await makePlan(deps(root, fixed, ["1.3.0"], [], unread));
  assert.equal(plan.release?.version, "1.3.1");
  assert.equal(plan.daemon, DAEMON_NEXT);
});

test("a commit of Gasho.Daemon, or a last release, that cannot be read stops the plan", async () => {
  const { root, base } = released();
  const unread = async () => {
    throw new Error("503");
  };
  await assert.rejects(makePlan(deps(root, base, ["1.3.0"], [], { daemon: unread })), /Gasho\.Daemon could not be read.*nothing is released: 503/);
  await assert.rejects(makePlan(deps(root, base, ["1.3.0"], [], { pluginHost: () => {
    throw new Error("503");
  } })), /hub-v1\.3\.0.*nothing is released: 503/);
});

test("a release says the commit of Gasho.Daemon its gasho-plugin-host was built from", () => {
  const one = releaseNotes("1.0.5", "1.0.4", [{ number: 3, title: "直す", labels: [] }], undefined, undefined, { commit: DAEMON, only: false });
  assert.equal(one, `gasho-hub 1.0.4 → 1.0.5（修正）\n\ngasho-plugin-host は 4rtofl/Gasho.Daemon@${DAEMON} からビルドした。\n\n## マージした PR\n\n- #3 直す\n`);
  // Released for Gasho.Daemon's change alone: no pull request here, and none went into main directly either.
  const only = releaseNotes("1.0.5", "1.0.4", [], undefined, { number: 211, title: "submodule を進める" }, { commit: DAEMON, only: true });
  assert.equal(
    only,
    `gasho-hub 1.0.4 → 1.0.5（修正）\n\n4rtofl/Gasho.Epic#211 submodule を進める から出した。\n\ngasho-plugin-host は 4rtofl/Gasho.Daemon@${DAEMON} からビルドした。\n\n## マージした PR\n\nなし（gasho-plugin-host のビルドし直し）\n`,
  );
});

test("a gitlink that cannot be read, or is not a commit here, stops the plan", async () => {
  const { root, commit } = repo();
  commit("go/internal/version/version.go", 'var Version = "1.3.0"\n', "1.3.0");
  await assert.rejects(makePlan(deps(root, async () => {
    throw new Error("404 Not Found");
  }, [])), /gitlink of Gasho.Hub could not be read .*nothing is released: 404/);
  await assert.rejects(makePlan(deps(root, "0".repeat(40), [])), /is not a commit of this repository/);
});

test("a gitlink from before releases were made from it releases nothing, and the plan ends well", async () => {
  const { root, git, commit } = repo();
  const before = commit("scripts/release.ts", "// commits the version to main\n", "前のしくみ");
  commit("go/internal/version/version.go", 'var Version = "1.3.0"\n', "1.3.0");
  git("tag", "hub-v1.3.0");
  const changed = commit("go/internal/hub/hub.go", "package hub\n", "直す");
  // The release.ts of before is still there: nothing, even with a change.
  assert.deepEqual(await makePlan(deps(root, changed, ["1.3.0"])), { base: changed, ref: changed });
  assert.deepEqual(await makePlan(deps(root, before, [])), { base: before, ref: before });
  // None at all is not one of these rules either.
  fs.rmSync(path.join(root, "scripts/release.ts"));
  const none = commit("go/cmd/x.go", "package main\n", "消す");
  assert.deepEqual(await makePlan(deps(root, none, ["1.3.0"])), { base: none, ref: none });
  const now = commit("scripts/release.ts", "process.env.GASHO_GITLINK_URL;\n", "このしくみ");
  assert.equal((await makePlan(deps(root, now, ["1.3.0"]))).release?.version, "1.3.1");
});

test("a run builds the new release's version, or the version of the tag still to publish", () => {
  const series = { series: "1.64", issue: 6 };
  const release = { from: "1.63.0", version: "1.64.0", tag: "hub-v1.64.0", bump: "series" as const, why: "", pulls: [], series };
  assert.equal(buildVersion({ base: "b", ref: "b", release }), "1.64.0");
  assert.equal(buildVersion({ base: "b", ref: "hub-v1.64.0", pending: "hub-v1.64.0" }), "1.64.0");
  assert.equal(buildVersion({ base: "b", ref: "b" }), undefined);
});

interface Step {
  if?: string;
  run?: string;
}

/** The steps of a job of release.yml, with their `if` and `run` (a block `run: |` as its lines). */
function jobSteps(job: string): Step[] {
  const lines = fs.readFileSync(path.join(import.meta.dirname, "../.github/workflows/release.yml"), "utf8").split("\n");
  const start = lines.indexOf(`  ${job}:`);
  assert.notEqual(start, -1, `the job ${job} is in release.yml`);
  const end = lines.findIndex((l, i) => i > start && /^  \S/.test(l));
  const steps: Step[] = [];
  let step: Step | undefined;
  let block: string[] | undefined;
  for (const line of lines.slice(start + 1, end === -1 ? undefined : end)) {
    if (block && (line.startsWith("          ") || line === "")) {
      block.push(line.slice(10));
      continue;
    }
    if (block && step) step.run = block.join("\n").trim();
    block = undefined;
    const m = /^      (?:- |  )(if|run): (.*)$/.exec(line);
    if (line.startsWith("      - ")) steps.push((step = {}));
    if (!m || !step) continue;
    if (m[2] === "|") block = [];
    else step[m[1] as "if" | "run"] = m[2];
  }
  if (block && step) step.run = block.join("\n").trim();
  return steps;
}

test("a run that publishes a tag still to publish writes its version before building, in the native and release jobs", () => {
  for (const [job, build] of [["native", "node scripts/native.ts"], ["release", "node scripts/release.ts pack"]]) {
    const steps = jobSteps(job);
    const at = steps.findIndex((s) => s.run?.startsWith(build));
    assert.notEqual(at, -1, `${job} builds with ${build}`);
    const before = steps.slice(0, at);
    // apply, whatever the plan: the release.ts of these rules writes the pending tag's version too.
    const apply = before.find((s) => s.run === "node scripts/release.ts apply");
    assert.ok(apply && apply.if === undefined, `${job} runs release.ts apply for every plan`);
    // And for a tag from before them (its release.ts apply writes only a new release's version), with its version.ts.
    const pending = before.find((s) => s.if === "needs.plan.outputs.pending != ''");
    assert.ok(pending?.run, `${job} writes the version of a tag still to publish`);

    // Only what the version.ts of every tag has (hubVersion and writeVersion, as at hub-v1.64.0).
    const imported = /const \{ ([^}]*) \} = await import\("\.\/scripts\/version\.ts"\)/.exec(pending.run)?.[1];
    assert.deepEqual(imported?.split(",").map((s) => s.trim()).sort(), ["hubVersion", "writeVersion"]);

    // Run as GitHub Actions does (bash), on the source of a tag that says main's older version.
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-pending-"));
    fs.mkdirSync(path.join(root, "scripts"));
    fs.copyFileSync(path.join(import.meta.dirname, "version.ts"), path.join(root, "scripts/version.ts"));
    const file = path.join(root, "go/internal/version/version.go");
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, 'package version\n\nvar Version = "1.27.4"\n');
    const run = () => execFileSync("bash", ["-e", "-c", pending.run!], { cwd: root, encoding: "utf8", env: { ...process.env, PENDING: "hub-v1.64.0" } });
    assert.match(run(), /wrote 1\.64\.0/);
    assert.equal(fs.readFileSync(file, "utf8"), 'package version\n\nvar Version = "1.64.0"\n');
    // Written already (by apply): nothing more.
    assert.equal(run(), "");
    assert.equal(fs.readFileSync(file, "utf8"), 'package version\n\nvar Version = "1.64.0"\n');
  }
});

// gasho-plugin-host in a release (4rtofl/Gasho.Hub#335): a job of its own builds it with the release's profile from the
// commit Gasho.Epic's main points Gasho.Daemon at, with none of Apple's secrets (Gasho.Daemon's build runs code of its
// crates); the native job takes it and native.ts puts it beside gasho-hub and signs (and notarizes) both.
test("a release builds gasho-plugin-host from Gasho.Epic's gitlink of Gasho.Daemon in a job without Apple's secrets", () => {
  const release = fs.readFileSync(path.join(import.meta.dirname, "../.github/workflows/release.yml"), "utf8");
  const jobText = (key: string) => {
    const from = release.indexOf(`\n  ${key}:\n`);
    assert.notEqual(from, -1, `the job ${key} is in release.yml`);
    const rest = release.slice(from + 1);
    const next = rest.slice(1).search(/\n  [a-z][a-z0-9-]*:\n/);
    return next === -1 ? rest : rest.slice(0, next + 1);
  };
  const host = jobText("plugin-host");
  const steps = jobSteps("plugin-host");
  const at = (run: string) => steps.findIndex((s) => s.run?.startsWith(run));
  // The commit the plan chose, the same for both machines, and not read again as Gasho.Epic's main moves on.
  assert.equal(at("node scripts/plugin-host.ts ref"), -1);
  assert.match(jobText("plan"), /\n      daemon: \$\{\{ steps\.plan\.outputs\.daemon \}\}\n/);
  assert.equal(steps[at("node scripts/plugin-host.ts build")]?.run, "node scripts/plugin-host.ts build ${{ matrix.platform }} gasho-daemon dist/plugin-host");
  assert.ok(at("node scripts/plugin-host.ts probe") >= 0, "with the tests' hub part");
  // From Gasho.Epic's main: no pull request's title; with the release's profile.
  assert.ok(!/TITLE:/.test(host));
  assert.ok(!/GASHO_CARGO_PROFILE/.test(host), "with the release's profile");
  assert.match(host, /repository: 4rtofl\/Gasho\.Daemon\n\s+ref: \$\{\{ needs\.plan\.outputs\.daemon \}\}\n\s+path: gasho-daemon/);
  assert.match(host, /needs: \[plan, macos\]\n\s+(#.*\n\s+)*if: .*needs\.plan\.outputs\.todo == 'true'/);
  assert.match(host, /name: plugin-host-\$\{\{ matrix\.platform \}\}\n\s+path: dist\/plugin-host\//);
  assert.ok(!/APPLE_|secrets\.(?!GITHUB_TOKEN)/.test(host), "none of Apple's secrets where Gasho.Daemon is built");

  // The native job builds no Rust: it takes the job's, and signs it beside gasho-hub.
  const native = jobText("native");
  assert.match(native, /needs: \[plan, plugin-host\]/);
  assert.ok(!/cargo|rustup|plugin-host\.ts (ref|build|probe)|Gasho\.Daemon\n/.test(native), "the native job builds none of Gasho.Daemon");
  assert.match(native, /actions\/download-artifact@v4\n\s+with:\n\s+name: plugin-host-\$\{\{ matrix\.platform \}\}\n\s+path: dist\/plugin-host/);
  assert.match(native, /run: node scripts\/native\.ts \$\{\{ matrix\.platform \}\}\n\s+env:\n\s+GASHO_PLUGIN_HOST: \$\{\{ github\.workspace \}\}\/dist\/plugin-host\/gasho-plugin-host/);
  const nativeSteps = jobSteps("native");
  assert.ok(nativeSteps.findIndex((s) => s.run?.includes("chmod +x dist/plugin-host/gasho-plugin-host")) < nativeSteps.findIndex((s) => s.run?.startsWith("node scripts/native.ts")), "an artifact keeps no mode: it is made a program again");
  // darwin-arm64's, signed, runs the tests' hub part.
  assert.match(native, /native\/darwin-arm64\/gasho-plugin-host check dist\/plugin-host\/hub-probe\.wasm/);
});
