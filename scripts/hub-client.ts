// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// A browser of a Gasho server for the checks of the update (scripts/check-update.sh): it registers with a code from
// `gasho-hub pair`, reads what the server says of itself (the snapshot's `server`), and asks it to update (hub.update),
// as the screen does.
//
//   node scripts/hub-client.ts pair <url>                    registers; prints the cookie (GASHO_HUB_BIN: gasho-hub)
//   node scripts/hub-client.ts server <url> <cookie>         prints the server's ServerInfo as JSON
//   node scripts/hub-client.ts update <url> <cookie> <ver>   asks for the update; prints the result, fails unless ok
//   node scripts/hub-client.ts wait <url> <cookie> <ver> [s] waits until the server says it is <ver>, not on trial
//   node scripts/hub-client.ts events <url> <cookie>         prints the operations log (the snapshot's events)
//   node scripts/hub-client.ts call <url> <cookie> <plugin> <method> <params>
//                                                            calls a method of a plugin's hub part, once it runs (waits
//                                                            60 s for it): prints the result
import { execFileSync } from "node:child_process";
import { WebSocket } from "ws";

async function pair(url: string): Promise<string> {
  const bin = process.env.GASHO_HUB_BIN || "gasho-hub";
  const out = execFileSync(bin, ["pair"], { encoding: "utf8" });
  const code = /registration code: (\S+)/.exec(out)?.[1];
  if (!code) throw new Error(`gasho-hub pair printed no code: ${out}`);
  const r = await fetch(`${url}/api/pair`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ code, kind: "browser", name: "check-update" }),
  });
  if (r.status !== 201) throw new Error(`POST /api/pair answered ${r.status}: ${await r.text()}`);
  const cookie = (r.headers.get("set-cookie") ?? "").split(";")[0];
  if (!cookie) throw new Error("POST /api/pair set no cookie");
  return cookie;
}

/** Connects as the browser, and gives each message to `on` until it says it is done (true). */
function session(url: string, cookie: string, on: (msg: Record<string, unknown>, ws: WebSocket) => boolean, ms = 30_000): Promise<void> {
  return new Promise((resolve, reject) => {
    const ws = new WebSocket(`${url.replace(/^http/, "ws")}/ws/client`, { headers: { cookie } });
    const timer = setTimeout(() => {
      ws.terminate();
      reject(new Error(`no answer from ${url} in ${ms / 1000} s`));
    }, ms);
    ws.on("message", (data) => {
      let done = false;
      try {
        done = on(JSON.parse(String(data)) as Record<string, unknown>, ws);
      } catch (e) {
        clearTimeout(timer);
        ws.terminate();
        reject(e);
        return;
      }
      if (done) {
        clearTimeout(timer);
        ws.close();
        resolve();
      }
    });
    ws.on("error", (e) => {
      clearTimeout(timer);
      reject(e);
    });
    ws.on("close", (code) => {
      clearTimeout(timer);
      reject(new Error(`closed (${code})`));
    });
  });
}

async function snapshot(url: string, cookie: string): Promise<Record<string, unknown>> {
  let snap: Record<string, unknown> = {};
  await session(url, cookie, (msg) => {
    if (msg.type !== "snapshot") return false;
    snap = msg;
    return true;
  });
  return snap;
}

async function server(url: string, cookie: string): Promise<Record<string, unknown>> {
  let info: Record<string, unknown> = {};
  await session(url, cookie, (msg) => {
    if (msg.type !== "snapshot") return false;
    info = msg.server as Record<string, unknown>;
    return true;
  });
  return info;
}

async function update(url: string, cookie: string, version: string): Promise<Record<string, unknown>> {
  let result: Record<string, unknown> = {};
  await session(url, cookie, (msg, ws) => {
    if (msg.type === "snapshot") ws.send(JSON.stringify({ type: "hub.update", requestId: "check-update", version }));
    if (msg.type !== "server.result" || msg.requestId !== "check-update") return false;
    result = msg.result as Record<string, unknown>;
    return true;
  });
  return result;
}

async function wait(url: string, cookie: string, version: string, seconds: number): Promise<Record<string, unknown>> {
  const until = Date.now() + seconds * 1000;
  let last: unknown;
  for (;;) {
    try {
      const info = await server(url, cookie);
      last = info;
      const u = info.update as Record<string, unknown> | undefined;
      if (info.version === version && !u?.progress) return info;
    } catch (e) {
      last = String(e);
    }
    if (Date.now() > until) throw new Error(`the server did not become ${version} (not on trial) in ${seconds} s: ${JSON.stringify(last)}`);
    await new Promise((r) => setTimeout(r, 1000));
  }
}

async function call(url: string, cookie: string, plugin: string, method: string, params: unknown): Promise<unknown> {
  const until = Date.now() + 60_000;
  for (;;) {
    let answer: Record<string, unknown> = {};
    await session(url, cookie, (msg, ws) => {
      if (msg.type === "snapshot") ws.send(JSON.stringify({ type: "plugin.request", requestId: "check", plugin, method, params }));
      if (msg.type !== "plugin.response" || msg.requestId !== "check") return false;
      answer = msg;
      return true;
    });
    if (answer.error === undefined) return answer.result;
    if (Date.now() > until) throw new Error(`${plugin}'s ${method}: ${JSON.stringify(answer.error)}`);
    await new Promise((r) => setTimeout(r, 1000));
  }
}

const [command, url, cookie, version, seconds, params] = process.argv.slice(2);
switch (command) {
  case "pair":
    console.log(await pair(url));
    break;
  case "server":
    console.log(JSON.stringify(await server(url, cookie)));
    break;
  case "update": {
    const r = await update(url, cookie, version);
    console.log(JSON.stringify(r));
    if (r.ok !== true) process.exitCode = 1;
    break;
  }
  case "events":
    console.log(JSON.stringify((await snapshot(url, cookie)).events));
    break;
  case "call":
    console.log(JSON.stringify(await call(url, cookie, version, seconds, JSON.parse(params ?? "null"))));
    break;
  case "wait":
    console.log(JSON.stringify(await wait(url, cookie, version, Number(seconds ?? 120))));
    break;
  default:
    console.error("usage: node scripts/hub-client.ts pair|server|update|wait|events|call …");
    process.exitCode = 2;
}
