// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// gasho-hub of this source with a published gasho-daemon (4rtofl/Gasho.Hub#410), driven by a client that connects as an
// app does (stage.ts), without a browser. CI runs it on every pull request (ci.yml, daemon-e2e):
//
//   GASHO_E2E_HUB_BIN=<gasho-hub> node --test tests/daemon/*.test.ts
//
// GASHO_E2E_DAEMON_VERSION picks another version of gasho-daemon than the latest, and GASHO_E2E_DAEMON_BIN a
// gasho-daemon of one's own.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { daemonRelease } from "./release.ts";
import { onStage, Stage, until } from "./stage.ts";

const ROOT = path.resolve(import.meta.dirname, "../..");
const HUB = path.resolve(process.env.GASHO_E2E_HUB_BIN || path.join(ROOT, "go/bin/e2e/gasho-hub"));
/** Where the release is unpacked: a folder of this run's own, as another run would replace a program that runs. */
const unpacked = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-daemon-"));
let daemon = "";
let version = "";

before(async () => {
  const own = process.env.GASHO_E2E_DAEMON_BIN;
  daemon = own ? path.resolve(own) : (await daemonRelease({ dir: unpacked, version: process.env.GASHO_E2E_DAEMON_VERSION || undefined })).bin;
  version = execFileSync(daemon, ["version"], { encoding: "utf8" }).trim();
  console.log(`gasho-daemon ${version} (${daemon})`);
});

after(() => fs.rmSync(unpacked, { recursive: true, force: true }));

const withStage = async (body: (stage: Stage) => Promise<void>) => {
  const stage = await Stage.open({ hub: HUB, daemon });
  await onStage(stage, () => body(stage));
};

/** A gasho-daemon and a screen, both registered with codes and connected. */
async function connected(stage: Stage) {
  const cookie = await stage.register("e2e-app");
  const screen = await stage.screen(cookie);
  const { machineId, pid } = await stage.startDaemon("e2e-machine");
  await until("the working server to connect", () => screen.machines.get(machineId)?.canLaunch);
  return { cookie, screen, machine: machineId, pid };
}

test("a gasho-daemon and a client register with codes, and the client sees the working server connected", () =>
  withStage(async (stage) => {
    const { screen, machine } = await connected(stage);
    const m = screen.machines.get(machine);
    assert.equal(m?.name, "e2e-machine");
    assert.equal(m?.connected, true);
    assert.equal(m?.daemonVersion, version);
    // A code is used once: another client does not get in with one that is used.
    const code = stage.pairingCode("browser");
    const pair = () =>
      fetch(`${stage.hub.url}/api/pair`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ code, kind: "browser", name: "again" }) });
    assert.equal((await pair()).status, 201);
    assert.equal((await pair()).status, 400);
  }));

test("a session started from the client answers the instruction it is sent, in its conversation", () =>
  withStage(async (stage) => {
    const { screen, machine } = await connected(stage);
    const session = await screen.launch(machine, stage.work);
    assert.equal(screen.session(machine, session)?.cwd, stage.work);
    await screen.command(machine, { type: "session.input", sessionId: session, text: "つながっているか確かめて" });
    await until("the instruction in the conversation", () => screen.texts(session, "user").some((t) => t.includes("つながっているか確かめて")));
    // The mock's plain reply quotes what it was sent.
    await until("the reply in the conversation", () => screen.texts(session, "assistant").some((t) => t.includes("つながっているか確かめて")));
    await until("the session to be idle", () => screen.session(machine, session)?.status === "idle");
  }));

test("a permission the session asks for reaches the client, and the session goes on once it is answered", () =>
  withStage(async (stage) => {
    const { screen, machine } = await connected(stage);
    const session = await screen.launch(machine, stage.work);
    const asked = () => screen.session(machine, session)?.permissionRequests?.[0];
    const results = () => (screen.transcripts.get(session) ?? []).flatMap((e) => e.blocks.filter((b) => b.type === "tool_result"));

    await screen.command(machine, { type: "session.input", sessionId: session, text: "/mock:ask" });
    const allowed = await until("the permission request", asked);
    assert.equal(allowed.toolName, "Bash");
    assert.match(allowed.input, /touch gasho-mock\.txt/);
    assert.equal(results().length, 0, "nothing runs before the answer");
    await screen.command(machine, { type: "permission.answer", sessionId: session, permissionId: allowed.id, decision: "allow" });
    await until("the session to go on", () => screen.texts(session, "assistant").some((t) => t.includes("gasho-mock.txt を作りました")));
    assert.equal(results().at(-1)?.isError, false);
    await until("the request to be gone", () => !asked());
    await until("the session to be idle", () => screen.session(machine, session)?.status === "idle");

    await screen.command(machine, { type: "session.input", sessionId: session, text: "/mock:ask" });
    const denied = await until("the second permission request", asked);
    assert.notEqual(denied.id, allowed.id);
    await screen.command(machine, { type: "permission.answer", sessionId: session, permissionId: denied.id, decision: "deny" });
    await until("the denied tool in the conversation", () => results().length === 2 && results()[1]?.isError);
    assert.equal(screen.texts(session, "assistant").filter((t) => t.includes("gasho-mock.txt を作りました")).length, 1);
  }));

test("when gasho-hub is started again, gasho-daemon connects to it by itself, and the session is still there", () =>
  withStage(async (stage) => {
    const { cookie, screen, machine, pid } = await connected(stage);
    const session = await screen.launch(machine, stage.work);
    await screen.command(machine, { type: "session.input", sessionId: session, text: "起動し直す前" });
    await until("the first reply", () => screen.texts(session, "assistant").some((t) => t.includes("起動し直す前")));

    await stage.hub.restart();
    const again = await stage.screen(cookie);
    await until("the working server to connect again", () => again.machines.get(machine)?.canLaunch);
    assert.equal(stage.daemons[0]?.pid, pid, "gasho-daemon is the same process");
    await until("the session in the list", () => again.session(machine, session));
    await again.openTranscript(machine, session);
    assert.ok(again.texts(session, "assistant").some((t) => t.includes("起動し直す前")), "the conversation is there");
    await again.command(machine, { type: "session.input", sessionId: session, text: "起動し直した後" });
    await until("a reply after the restart", () => again.texts(session, "assistant").some((t) => t.includes("起動し直した後")));
  }));
