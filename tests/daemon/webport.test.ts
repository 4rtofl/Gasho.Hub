// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// gasho-hub on the port gasho-web had (7740; a free one here), with a gasho-daemon that was registered there
// (4rtofl/Gasho.Hub#411). As in daemon.test.ts: GASHO_E2E_HUB_BIN, GASHO_E2E_DAEMON_VERSION, GASHO_E2E_DAEMON_BIN.
import assert from "node:assert/strict";
import http from "node:http";
import { after, before, test } from "node:test";
import { freePort, Hub } from "../parity/lib/hub.ts";
import { type E2E, prepare } from "./programs.ts";
import { onStage, Stage, until } from "./stage.ts";

let e2e: E2E;
before(async () => {
  e2e = await prepare();
});
after(() => e2e?.dispose());

/** What a URL answers: its status (0: nothing answers there) and its body. */
async function ask(url: string): Promise<{ status: number; body: string }> {
  try {
    const res = await fetch(url, { signal: AbortSignal.timeout(2000), headers: { connection: "close" } });
    return { status: res.status, body: await res.text() };
  } catch {
    return { status: 0, body: "" };
  }
}

/** Another program (gasho-web) on the port. */
async function hold(port: number): Promise<() => Promise<void>> {
  const server = http.createServer((_, res) => res.end("another program"));
  await new Promise<void>((resolve, reject) => server.once("error", reject).listen(port, "127.0.0.1", resolve));
  return () =>
    new Promise((r) => {
      server.close(() => r());
      server.closeAllConnections();
    });
}

/** Asks until the port answers with what `want` says it does. */
async function untilAnswers(what: string, url: string, want: (a: { status: number; body: string }) => boolean): Promise<void> {
  let last = { status: 0, body: "" };
  let done = false;
  const asking = (async () => {
    while (!done) {
      last = await ask(url);
      if (want(last)) return true;
      await new Promise((r) => setTimeout(r, 200));
    }
    return false;
  })();
  const ended = asking.then((ok) => (done ||= ok));
  await until(what, () => done).finally(() => (done = true));
  await ended;
}

test("without gasho-web, a gasho-daemon registered on its port connects to gasho-hub", async () => {
  const webPort = await freePort();
  const stage = await Stage.open({ hub: e2e.hub, daemon: e2e.daemon, env: { GASHO_WEB_PORT: String(webPort) } });
  await onStage(stage, async () => {
    const screen = await stage.screen(await stage.register("e2e-app"));
    const daemon = await stage.startDaemon("e2e-machine", `http://127.0.0.1:${webPort}`);
    await until("the working server to connect", () => screen.machines.get(daemon.machineId)?.canLaunch);
    assert.equal(daemon.server, stage.hub.url, "it keeps gasho-hub's own URL");
  });
});

test("gasho-hub starts while another program has the port, takes it once it is free, and gives it back when it stops", async () => {
  const webPort = await freePort();
  const at = `http://127.0.0.1:${webPort}`;
  const release = await hold(webPort);
  const hub = await Hub.create({ bin: e2e.hub, env: { GASHO_WEB_PORT: String(webPort) } });
  await onStage({ logs: () => hub.log, dispose: () => hub.dispose() }, async () => {
    await hub.start();
    const pid = hub.pid;
    // Longer than it takes to look again (10 s).
    for (const end = Date.now() + 12_000; Date.now() < end; await new Promise((r) => setTimeout(r, 500))) {
      assert.equal((await ask(`${hub.url}/api/health`)).status, 200);
      assert.deepEqual(await ask(`${at}/`), { status: 200, body: "another program" });
    }
    await release();
    await untilAnswers("gasho-hub on the port", `${at}/.well-known/gasho-hub`, (a) => a.status === 200 && a.body.trim() === JSON.stringify({ hub: hub.url }));
    assert.equal(hub.pid, pid, "gasho-hub was not started again");
    assert.match((await ask(`${at}/`)).body, /Gasho Canary/);
    for (const path of ["/api/health", "/ws/daemon"]) assert.equal((await ask(`${at}${path}`)).status, 404, path);

    // The way back to gasho-web (docs/install.md): gasho-hub stopped, gasho-web started, gasho-hub started.
    await hub.stop();
    const stop = await hold(webPort);
    await hub.start();
    assert.equal((await ask(`${hub.url}/api/health`)).status, 200);
    assert.equal((await ask(`${at}/`)).body, "another program");
    await stop();
  });
});

// The staging stage is gone (4rtofl/Gasho.Epic#1021): its GASHO_STAGING changes nothing, and its GET /staging/idle is a
// path like any other.
test("GASHO_STAGING=1 changes nothing: gasho-web's port is taken, and /staging/idle is a path like any other", async () => {
  const webPort = await freePort();
  const at = `http://127.0.0.1:${webPort}`;
  const hub = await Hub.create({ bin: e2e.hub, env: { GASHO_WEB_PORT: String(webPort), GASHO_STAGING: "1" } });
  await onStage({ logs: () => hub.log, dispose: () => hub.dispose() }, async () => {
    await hub.start();
    await untilAnswers("gasho-hub on the port", `${at}/.well-known/gasho-hub`, (a) => a.status === 200 && a.body.trim() === JSON.stringify({ hub: hub.url }));
    for (const url of [hub.url, at]) {
      const other = await ask(`${url}/sessions/x`);
      assert.match(other.body, /Gasho Canary/);
      assert.deepEqual(await ask(`${url}/staging/idle`), other, url);
    }
  });
});
