// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// gasho-plugin-host in a release of gasho-hub (4rtofl/Gasho.Epic#1176, 4rtofl/Gasho.Hub#335): which commit of
// Gasho.Daemon it is built from, how, and that the tarball of each machine has it beside gasho-hub.
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { test } from "node:test";
import { CONTENTS, hostSourceOf, programsOf } from "./pack.ts";
import { cargoArgs, compareDaemon, cratesOf, DAEMON_REPO, daemonRef, HOST_SOURCE_FILE, hostInputs, parentOf, parseHostSource, PLUGIN_HOST, PLUGIN_HOST_IDENTIFIER, PROBE, RUST_TARGETS } from "./plugin-host.ts";

const EPIC = "https://api.github.com/repos/4rtofl/Gasho.Epic/contents/Gasho.Daemon";
const PULLS = `https://api.github.com/repos/${DAEMON_REPO}/pulls?state=open&per_page=100`;

/** A GitHub API that answers urls from answers, and refuses (404) the others. */
function api(answers: Record<string, unknown>) {
  const asked: string[] = [];
  const get = async (url: string) => {
    asked.push(url);
    if (!(url in answers)) throw new Error(`${url}: 404 Not Found`);
    return JSON.stringify(answers[url]);
  };
  return { get, asked };
}

test("gasho-plugin-host is Gasho.Daemon's, signed with an identifier of its own", () => {
  assert.equal(PLUGIN_HOST, "gasho-plugin-host");
  assert.equal(PLUGIN_HOST_IDENTIFIER, "org.4rtofl.gasho-plugin-host");
  assert.equal(DAEMON_REPO, "4rtofl/Gasho.Daemon");
  // Static on Linux (musl), as gasho-daemon is; on Windows with the C runtime in it, which a new machine has not.
  assert.deepEqual(RUST_TARGETS, { "darwin-arm64": "aarch64-apple-darwin", "linux-x64": "x86_64-unknown-linux-musl", "windows-x64": "x86_64-pc-windows-msvc" });
});

test("the parent of a pull request is the Epic its title ends with", () => {
  assert.equal(parentOf("hub の part を動かす（4rtofl/Gasho.Epic#1176）"), 1176);
  assert.equal(parentOf("hub の part を動かす（4rtofl/Gasho.Epic#1176） "), 1176);
  assert.equal(parentOf("Beta 機能を足す (#303)"), undefined);
  assert.equal(parentOf(""), undefined);
});

test("a release builds it from the commit Gasho.Epic's main points Gasho.Daemon at", async () => {
  const { get, asked } = api({ [`${EPIC}?ref=main`]: { sha: "d".repeat(40) } });
  assert.deepEqual(await daemonRef({ get }), { ref: "d".repeat(40), from: "Gasho.Epic main" });
  assert.deepEqual(asked, [`${EPIC}?ref=main`]);
});

test("a pull request builds it from Gasho.Daemon's pull request of the same Epic while there is one", async () => {
  const { get } = api({
    [`${EPIC}?ref=main`]: { sha: "d".repeat(40) },
    [`${EPIC}?ref=epic/1176`]: { sha: "e".repeat(40) },
    [PULLS]: [
      { number: 360, title: "ほかの Epic（4rtofl/Gasho.Epic#1177）", head: { sha: "1".repeat(40), repo: { full_name: DAEMON_REPO } } },
      { number: 362, title: "gasho-plugin-host を作る（4rtofl/Gasho.Epic#1176）", head: { sha: "2".repeat(40), repo: { full_name: DAEMON_REPO } } },
    ],
  });
  assert.deepEqual(await daemonRef({ get, title: "hub の part を動かす（4rtofl/Gasho.Epic#1176）" }), { ref: "2".repeat(40), from: "4rtofl/Gasho.Daemon#362" });
});

test("a pull request of a fork, which anyone can open with the same title, is not built", async () => {
  // Its head would run in this repository's CI: only a branch of Gasho.Daemon itself is taken.
  const { get } = api({
    [`${EPIC}?ref=main`]: { sha: "d".repeat(40) },
    [`${EPIC}?ref=epic/1176`]: { sha: "e".repeat(40) },
    [PULLS]: [
      { number: 370, title: "gasho-plugin-host を作る（4rtofl/Gasho.Epic#1176）", head: { sha: "6".repeat(40), repo: { full_name: "someone/Gasho.Daemon" } } },
      { number: 371, title: "gasho-plugin-host を作る（4rtofl/Gasho.Epic#1176）", head: { sha: "7".repeat(40), repo: null } },
      { number: 372, title: "gasho-plugin-host を作る（4rtofl/Gasho.Epic#1176）", head: { sha: "8".repeat(40) } },
    ],
  });
  const title = "hub の part を動かす（4rtofl/Gasho.Epic#1176）";
  assert.deepEqual(await daemonRef({ get, title }), { ref: "e".repeat(40), from: "Gasho.Epic epic/1176" });
  // Gasho.Daemon's own after them is.
  const own = api({
    [`${EPIC}?ref=main`]: { sha: "d".repeat(40) },
    [PULLS]: [
      { number: 370, title: "gasho-plugin-host を作る（4rtofl/Gasho.Epic#1176）", head: { sha: "6".repeat(40), repo: { full_name: "someone/Gasho.Daemon" } } },
      { number: 362, title: "gasho-plugin-host を作る（4rtofl/Gasho.Epic#1176）", head: { sha: "2".repeat(40), repo: { full_name: DAEMON_REPO } } },
    ],
  });
  assert.deepEqual(await daemonRef({ get: own.get, title }), { ref: "2".repeat(40), from: "4rtofl/Gasho.Daemon#362" });
});

test("without one, from the Epic's branch when it moved Gasho.Daemon, else from main's", async () => {
  const title = "hub の part を動かす（4rtofl/Gasho.Epic#1176）";
  const moved = api({ [`${EPIC}?ref=main`]: { sha: "d".repeat(40) }, [`${EPIC}?ref=epic/1176`]: { sha: "e".repeat(40) }, [PULLS]: [] });
  assert.deepEqual(await daemonRef({ get: moved.get, title }), { ref: "e".repeat(40), from: "Gasho.Epic epic/1176" });
  // The Epic's branch not made yet, or not moving it.
  const none = api({ [`${EPIC}?ref=main`]: { sha: "d".repeat(40) }, [PULLS]: [] });
  assert.deepEqual(await daemonRef({ get: none.get, title }), { ref: "d".repeat(40), from: "Gasho.Epic main" });
  const same = api({ [`${EPIC}?ref=main`]: { sha: "d".repeat(40) }, [`${EPIC}?ref=epic/1176`]: { sha: "d".repeat(40) }, [PULLS]: [] });
  assert.deepEqual(await daemonRef({ get: same.get, title }), { ref: "d".repeat(40), from: "Gasho.Epic main" });
  // A title without an Epic: main's.
  assert.deepEqual(await daemonRef({ get: none.get, title: "Beta 機能を足す" }), { ref: "d".repeat(40), from: "Gasho.Epic main" });
});

test("a gitlink that cannot be read stops the build", async () => {
  const { get } = api({});
  await assert.rejects(daemonRef({ get }), /404/);
  const bad = api({ [`${EPIC}?ref=main`]: { sha: "not a commit" } });
  await assert.rejects(daemonRef({ get: bad.get }), /not a commit/);
});

test("cargo builds it for the machine with the release's profile, or CI's", () => {
  assert.deepEqual(cargoArgs("darwin-arm64", {}), ["build", "--release", "--locked", "-p", "gasho-plugin-host", "--target", "aarch64-apple-darwin"]);
  assert.deepEqual(cargoArgs("linux-x64", { GASHO_CARGO_PROFILE: "ci" }), ["build", "--profile", "ci", "--locked", "-p", "gasho-plugin-host", "--target", "x86_64-unknown-linux-musl"]);
  assert.throws(() => cargoArgs("linux-arm64", {}), /linux-arm64/);
  assert.throws(() => cargoArgs("linux-x64", { GASHO_CARGO_PROFILE: "debug" }), /GASHO_CARGO_PROFILE/);
  // The hub part `gasho-plugin-host check` runs (plugin-host/probe of Gasho.Daemon).
  assert.equal(PROBE, "hub-probe.wasm");
});

test("a tarball has gasho-hub and gasho-plugin-host, and a release needs both", () => {
  assert.deepEqual(CONTENTS, ["gasho-hub", "gasho-plugin-host"]);
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-pack-"));
  try {
    fs.writeFileSync(path.join(dir, "gasho-hub"), "");
    // By hand, without it: gasho-hub alone.
    assert.deepEqual(programsOf(dir, "darwin-arm64", false), ["gasho-hub"]);
    assert.throws(() => programsOf(dir, "darwin-arm64", true), /no gasho-plugin-host built for darwin-arm64/);
    fs.writeFileSync(path.join(dir, "gasho-plugin-host"), "");
    assert.deepEqual(programsOf(dir, "darwin-arm64", true), ["gasho-hub", "gasho-plugin-host"]);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

// Which commit of Gasho.Daemon a release's gasho-plugin-host was built from, and what of it goes in
// (4rtofl/Gasho.Hub#398): a release is made when that changed (release.ts).
const FROM = "a".repeat(40);
const TO = "b".repeat(40);
const COMPARE = `https://api.github.com/repos/${DAEMON_REPO}/compare/${FROM}...${TO}?per_page=1`;

test("the crates that go in are those of the path dependencies cargo resolves, without those of the tests", () => {
  const root = "/x/gasho-daemon";
  const pkg = (name: string, dir: string) => ({ id: `path+file://${root}/${dir}#${name}@0.1.0`, name, source: null, manifest_path: `${root}/${dir}/Cargo.toml` });
  const host = pkg("gasho-plugin-host", "plugin-host");
  const wasm = pkg("gasho-wasm-host", "wasm-host");
  const protocol = pkg("gasho-protocol", "protocol");
  const codegen = pkg("gasho-codegen", "crates/codegen");
  const testing = pkg("gasho-testing", "testing");
  const daemon = pkg("gasho-daemon", "daemon");
  const serde = { id: "registry+https://github.com/rust-lang/crates.io-index#serde@1.0.0", name: "serde", source: "registry+https://github.com/rust-lang/crates.io-index", manifest_path: "/home/x/.cargo/registry/src/serde-1.0.0/Cargo.toml" };
  const dep = (p: { id: string }, ...kinds: (string | null)[]) => ({ pkg: p.id, dep_kinds: kinds.map((kind) => ({ kind, target: null })) });
  const metadata = {
    workspace_root: root,
    packages: [daemon, host, wasm, protocol, codegen, testing, serde],
    resolve: {
      nodes: [
        { id: daemon.id, deps: [dep(wasm, null)] },
        { id: host.id, deps: [dep(wasm, null), dep(serde, null), dep(testing, "dev")] },
        { id: wasm.id, deps: [dep(protocol, "dev", null), dep(codegen, "build")] },
        { id: protocol.id, deps: [dep(serde, null)] },
        { id: codegen.id, deps: [] },
        { id: testing.id, deps: [] },
        { id: serde.id, deps: [] },
      ],
    },
  };
  assert.deepEqual(cratesOf(metadata), ["crates/codegen", "plugin-host", "protocol", "wasm-host"]);
  assert.throws(() => cratesOf({ ...metadata, packages: [serde] }), /no gasho-plugin-host/);
});

test("of the files that changed, those of the crates and of the build go in; their tests and documents do not", () => {
  const crates = ["plugin-host", "wasm-host"];
  const into = ["Cargo.lock", "Cargo.toml", ".cargo/config.toml", "plugin-host/build.rs", "plugin-host/src/main.rs", "rust-toolchain.toml", "wasm-host/Cargo.toml", "wasm-host/src/README.md", "wasm-host/wit/world.wit"];
  const not = ["README.md", "daemon/Cargo.toml", "daemon/src/main.rs", "plugin-host/probe/src/lib.rs", "plugin-host/tests/hub.rs", "protocol/src/lib.rs", "wasm-host-extra/src/lib.rs", "wasm-host/README.md", "scripts/Cargo.toml"];
  assert.deepEqual(hostInputs([...not, ...into], crates).sort(), [...into].sort());
  // A crate that was not in the last release is one of plugin-host's when its Cargo.toml says so, which is a change.
  assert.deepEqual(hostInputs(["protocol/src/lib.rs"], [...crates, "protocol"]), ["protocol/src/lib.rs"]);
});

test("the files that changed between two commits of Gasho.Daemon are read in one request", async () => {
  const { get, asked } = api({ [COMPARE]: { status: "ahead", files: [{ filename: "README.md" }, { filename: "docs/limits.rs", previous_filename: "wasm-host/src/limits.rs" }] } });
  // A file moved away is gone from where it was.
  assert.deepEqual(await compareDaemon(FROM, TO, get), { ahead: true, complete: true, files: ["README.md", "docs/limits.rs", "wasm-host/src/limits.rs"] });
  assert.deepEqual(asked, [COMPARE]);
  // GitHub gives 300 files at most, and says nothing of the others.
  const many = api({ [COMPARE]: { status: "ahead", files: Array.from({ length: 300 }, (_, i) => ({ filename: `docs/${i}.md` })) } });
  assert.equal((await compareDaemon(FROM, TO, many.get))?.complete, false);
  // Without the list, it is not known whole either.
  assert.equal((await compareDaemon(FROM, TO, api({ [COMPARE]: { status: "ahead" } }).get))?.complete, false);
  // From the commit where the two parted, not from the last release's: what that had is not told.
  for (const status of ["behind", "diverged"]) assert.equal((await compareDaemon(FROM, TO, api({ [COMPARE]: { status, files: [] } }).get))?.ahead, false, status);
  // A commit that is gone (a force push).
  assert.equal(await compareDaemon(FROM, TO, api({}).get), undefined);
  await assert.rejects(compareDaemon(FROM, TO, async (url) => {
    throw new Error(`${url}: 502 Bad Gateway`);
  }), /502/);
});

test("a release has the commit and the crates gasho-plugin-host was built from, the same for every machine", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-host-source-"));
  const [mac, linux] = ["darwin-arm64", "linux-x64"].map((p) => path.join(dir, p));
  const source = { commit: FROM, crates: ["plugin-host", "wasm-host"] };
  const put = (at: string, value: unknown) => fs.writeFileSync(path.join(at, HOST_SOURCE_FILE), JSON.stringify(value));
  try {
    for (const d of [mac, linux]) fs.mkdirSync(d);
    // By hand, without gasho-plugin-host: nothing to say. A release needs it.
    assert.equal(hostSourceOf([mac, linux], false), undefined);
    assert.throws(() => hostSourceOf([mac, linux], true), /gasho-plugin-host\.json/);
    put(mac, source);
    assert.throws(() => hostSourceOf([mac, linux], true), /gasho-plugin-host\.json/);
    put(linux, source);
    assert.deepEqual(hostSourceOf([mac, linux], true), source);
    put(linux, { ...source, commit: TO });
    assert.throws(() => hostSourceOf([mac, linux], false), /not built from the same commit/);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
  // What a release says is read as it is written, and anything else is no record.
  assert.deepEqual(parseHostSource(JSON.parse(JSON.stringify(source))), source);
  for (const bad of [undefined, null, {}, FROM, { commit: "main", crates: ["plugin-host"] }, { commit: FROM }, { commit: FROM, crates: [] }, { commit: FROM, crates: [1] }]) assert.equal(parseHostSource(bad), undefined, JSON.stringify(bad));
});
