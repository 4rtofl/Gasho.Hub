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
import { CONTENTS, programsOf } from "./pack.ts";
import { cargoArgs, DAEMON_REPO, daemonRef, parentOf, PLUGIN_HOST, PLUGIN_HOST_IDENTIFIER, PROBE, RUST_TARGETS } from "./plugin-host.ts";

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
  // Static on Linux (musl), as gasho-daemon is.
  assert.deepEqual(RUST_TARGETS, { "darwin-arm64": "aarch64-apple-darwin", "linux-x64": "x86_64-unknown-linux-musl" });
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
