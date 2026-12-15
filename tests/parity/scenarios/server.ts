// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios from 4rtofl/Gasho.Legacy's apps/hub/test/server.test.ts (P in Gasho.Hub#4's list of scenes).
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { scenario } from "../lib/scenario.ts";

const json = { "content-type": "application/json" };

scenario("server.test.ts:71", "a browser registers with a code, gets a cookie, and can then use the API", async (s) => {
  const hub = await s.hub();
  await s.http(hub, "GET", "/api/me");
  await s.http(hub, "POST", "/api/pair", { body: { code: "WRNG-CODE", kind: "browser", name: "iPhone" } });
  const res = await s.http(hub, "POST", "/api/pair", { body: { code: s.code(hub), kind: "browser", name: "iPhone" } });
  const cookie = (res.headers.get("set-cookie") ?? "").split(";")[0] ?? "";
  await s.http(hub, "GET", "/api/me", { headers: { cookie } });
  // State changes must be JSON from the same origin.
  await s.http(hub, "POST", "/api/pairing-codes", { headers: { cookie } });
  await s.http(hub, "POST", "/api/pairing-codes", { headers: { cookie, ...json, origin: "http://evil.example" }, body: "{}" });
  const code = await s.http(hub, "POST", "/api/pairing-codes", { headers: { cookie, ...json }, body: "{}" });
  s.fact("code looks like a pairing code", /^[A-HJKMNP-Z2-9]{4}-[A-HJKMNP-Z2-9]{4}$/.test(String(code.body.code)));
  await s.http(hub, "GET", "/api/devices", { headers: { cookie } });
  // The browser WebSocket needs the cookie.
  const anonymous = await s.peer("anonymous", `${hub.wsUrl}/ws/client`);
  await anonymous.closed;
  const authed = await s.peer("browser", `${hub.wsUrl}/ws/client`, { cookie });
  await authed.next("snapshot");
  authed.close();
  await authed.closed;
  // Unregistering this browser clears the cookie and the registration.
  await s.http(hub, "POST", "/api/logout", { headers: { cookie, ...json }, body: "{}" });
  await s.http(hub, "GET", "/api/me", { headers: { cookie } });
});

scenario("server.test.ts:117", "a working server registers with a code, gets a token, and its hello is accepted", async (s) => {
  const hub = await s.hub();
  const res = await s.http(hub, "POST", "/api/pair", { body: { code: s.code(hub), kind: "machine", name: "ubuntu" } });
  const d = await s.peer("daemon", `${hub.wsUrl}/ws/daemon`);
  d.send({ type: "hello", machineId: res.body.deviceId, token: res.body.token, daemonVersion: "test" });
  await d.next("welcome");
});

scenario("server.test.ts:137", "guessing codes is slowed down", async (s) => {
  const hub = await s.hub();
  for (let i = 0; i < 10; i++) await s.http(hub, "POST", "/api/pair", { body: { code: "AAAA-AAAA", kind: "browser", name: "x" } });
  await s.http(hub, "POST", "/api/pair", { body: { code: s.code(hub), kind: "browser", name: "x" } });
});

scenario("server.test.ts:143", "malformed requests and messages are answered or left, and the Gasho server keeps running (#97)", async (s) => {
  const hub = await s.hub();
  await s.http(hub, "GET", "/%E0%A4%A");
  // Another app on the same host name may set a cookie that is not URI-encoded.
  const browser = await s.browser(hub, "Mac");
  const cookie = `other=%E0%A4%A; ${browser.cookie}`;
  await s.http(hub, "GET", "/plugins/x/0123456789abcdef/web.js", { headers: { cookie } });
  const client = await s.peer("browser", `${hub.wsUrl}/ws/client`, { cookie });
  await client.next("snapshot");
  client.send({ type: "notification.read" });
  client.send({ type: "ping" });
  await client.next("pong");
  // Text that is not UTF-8: the connection is closed.
  client.send(Buffer.from([0xff]));
  await client.closed;

  const stranger = await s.peer("stranger", `${hub.wsUrl}/ws/daemon`);
  stranger.send({ type: "hello", token: "x" });
  await stranger.closed;

  const machine = await s.machine(hub, "mac");
  const daemon = await s.daemon(hub, machine, { version: "0.21.4" });
  daemon.send({ type: "sessions" });
  daemon.send({ type: "hook", event: { sessionId: "s1", event: "Stop" } });
  daemon.send(Buffer.from([0xff]));
  await daemon.closed;

  await s.http(hub, "GET", "/api/health");
});

scenario("server.test.ts:176", "addresses outside the allow list are refused", async (s) => {
  const hub = await s.hub({ env: { GASHO_ALLOW_NETS: "10.0.0.0/8" } });
  await s.http(hub, "GET", "/api/health");
  await s.http(hub, "GET", "/");
  await s.peer("browser", `${hub.wsUrl}/ws/client`);
});

// The Laravel Go gasho-hub serves no screen (gasho-web does, Gasho.Hub#29): the paths that served it are answered with
// a link to gasho-web, and a file the screen asked for with 404.
scenario("server.test.ts:190", "the screen is gasho-web's: a path of the app gets a link to it, and a file of the screen 404", async (s) => {
  const hub = await s.hub();
  await s.http(hub, "GET", "/");
  // A path the app routes itself.
  await s.http(hub, "GET", "/sessions/x");
  for (const file of ["/assets/index-AbCd1234.js", "/manifest.webmanifest", "/sw.js", "/index.html"]) await s.http(hub, "GET", file);
});

scenario("server.test.ts:235", "settings left empty in hub.env take their defaults", async (s) => {
  const hub = await s.hub({ start: false });
  // A gh on PATH that writes down what it is asked and fails: the catalog's repository is what it is asked about.
  const bin = path.join(hub.dir, "bin");
  fs.mkdirSync(bin);
  const asked = path.join(hub.dir, "gh-args");
  fs.writeFileSync(path.join(bin, "gh"), `#!/bin/sh\necho "$@" >> '${asked}'\necho 'not logged in' >&2\nexit 1\n`, { mode: 0o755 });
  const envFile = path.join(hub.dir, "hub.env");
  fs.writeFileSync(envFile, "GASHO_PLUGIN_REPO=\nGASHO_GH_BIN=\nGASHO_VAPID_SUBJECT=\nGASHO_ALLOW_NETS=\n");
  delete (hub.env as Record<string, string>).GASHO_GH_BIN;
  Object.assign(hub.env, { GASHO_HUB_ENV: envFile, PATH: `${bin}:${hub.env.PATH}` });
  await hub.start();
  // The default allow list serves the loopback.
  await s.http(hub, "GET", "/api/health");
  const b = await s.browser(hub);
  const c = await s.client(hub, b);
  // Read again now (a browser's "read again"): the read at start may be over or not.
  c.send({ type: "plugin.catalog.get", refresh: true });
  await c.next((m) => m.type === "plugin.catalog" && !(m.catalog as { loading?: boolean }).loading);
  const args = fs.existsSync(asked) ? fs.readFileSync(asked, "utf8") : "";
  s.fact("gh asked about the default repository", args.includes("4rtofl/GashoPlugins"));
  assert.ok(args.length > 0, "gh was not run");
});
