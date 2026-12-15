// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios from 4rtofl/Gasho.Legacy's apps/hub/test/plugins.test.ts (P in Gasho.Hub#4's list of scenes): the installed
// plugins as browsers and gasho-daemons see them, their files, calls, settings, shared values and events. The plugins
// are folders written into the Gasho server's plugins folder (GASHO_PLUGINS_DIR), before it starts or while it runs (it
// watches the folder). Left out: 55 and 109 (R: checkManifest and settingProblem are unit tests of gasho-hub, go/), 427
// (I: it needs the updater of the Gasho server).
import { createHash } from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import type { Hub } from "../lib/hub.ts";
import { type Browser, type Machine, type Peer, type Scene, scenario } from "../lib/scenario.ts";

const manifest = {
  id: "hello",
  name: "Hello",
  version: "1.0.0",
  api: "1.2",
  web: { js: "web.js", css: "web.css" },
  daemon: { js: "daemon.js" },
  methods: { greet: { kind: "read" }, save: { kind: "write", timeoutSeconds: 30 } },
  settings: {
    interval: { type: "number", scope: "server", label: "間隔", default: 60, min: 0, max: 3600 },
    compact: { type: "boolean", scope: "browser", label: "詰めて出す" },
  },
};

function writePlugin(dir: string, m: object = manifest, files: Record<string, string> = {}): string {
  const folder = path.join(dir, (m as { id: string }).id);
  fs.mkdirSync(folder, { recursive: true });
  const all = { "web.js": "export default {}", "web.css": ".x{}", "daemon.js": "export default { methods: {} }", ...files };
  for (const [name, text] of Object.entries(all)) fs.writeFileSync(path.join(folder, name), text);
  // Last, as gasho-plugin build writes it: a linked folder with a file newer than its manifest is a build under way.
  fs.writeFileSync(path.join(folder, "gasho-plugin.json"), JSON.stringify(m));
  return folder;
}

/** The version of a plugin folder as the Gasho server names it (docs/plugins.md): its files' SHA-256, 16 hex digits. */
function hashOf(folder: string): string {
  const h = createHash("sha256");
  for (const rel of fs.readdirSync(folder, { recursive: true, encoding: "utf8" }).sort()) {
    const file = path.join(folder, rel);
    if (!fs.statSync(file).isFile()) continue;
    const data = fs.readFileSync(file);
    h.update(rel).update("\0").update(String(data.length)).update("\0").update(data);
  }
  return h.digest("hex").slice(0, 16);
}

const pluginsDir = (hub: Hub) => path.join(hub.dir, "plugins");

interface World {
  hub: Hub;
  m: Machine;
  b: Browser;
  c: Peer;
  d: Peer;
}

/** plugins.test.ts's setup: the plugin hello (and `more`), a working server "ubuntu" and a browser "iPhone", connected. */
async function setup(s: Scene, ...more: object[]): Promise<World> {
  const hub = await s.hub({ start: false });
  writePlugin(pluginsDir(hub));
  for (const m of more) writePlugin(pluginsDir(hub), m);
  await hub.start();
  const m = await s.machine(hub, "ubuntu");
  const b = await s.browser(hub, "iPhone");
  const c = await s.client(hub, b, { ignore: ["machine"] });
  const d = await s.daemon(hub, m, { version: "0.12.0" });
  await d.next("plugins");
  await c.next("plugins");
  return { hub, m, b, c, d };
}

type Info = Record<string, unknown>;
const pluginsMsg = (c: Peer, test: (plugins: Info[]) => boolean = () => true) => c.next((m) => m.type === "plugins" && test(m.plugins as Info[]));
const response = (c: Peer, requestId: string) => c.next((m) => m.type === "plugin.response" && m.requestId === requestId);
const result = (c: Peer, requestId: string) => c.next((m) => m.type === "plugin.result" && m.requestId === requestId);

scenario("plugins.test.ts:119", "the registry reads plugin folders, copies each version into the cache, and keeps the last good one on errors", async (s) => {
  const hub = await s.hub({ start: false });
  const folder = writePlugin(pluginsDir(hub));
  const first = hashOf(folder);
  await hub.start();
  const b = await s.browser(hub, "iPhone");
  const c = await s.client(hub, b);
  // The files of a version, to registered browsers only; nothing outside the plugin's folder.
  const file = (hash: string, rel: string, headers: Record<string, string> = { cookie: b.cookie }) => s.http(hub, "GET", `/plugins/hello/${hash}/${rel}`, { headers });
  await file(first, "web.js");
  await file(first, "web.css");
  await file(first, "gasho-plugin.json");
  await file(first, "..%2Fhello%2Fweb.js");
  await file(first, "%E0%A4%A");
  await file(first, "nope.js");
  await file("0123456789abcdef", "web.js");
  await file(first, "web.js", {});

  // A new build is a new version; the old one stays in the cache (browsers may still read its files).
  fs.writeFileSync(path.join(folder, "web.js"), "export default { sidebar: [] }");
  const second = hashOf(folder);
  await pluginsMsg(c, (p) => p[0]?.hash === second);
  await file(first, "web.js");
  await file(second, "web.js");

  // A broken build keeps the version in use, with the error.
  fs.writeFileSync(path.join(folder, "gasho-plugin.json"), "{");
  await pluginsMsg(c, (p) => p[0]?.error !== undefined);
  // So does a file that cannot be read, as one gone while the folder is replaced (root reads any file).
  if (process.getuid?.() !== 0) {
    fs.writeFileSync(path.join(folder, "gasho-plugin.json"), JSON.stringify(manifest));
    fs.chmodSync(path.join(folder, "web.js"), 0);
    await pluginsMsg(c, (p) => !String(p[0]?.error).includes("JSON"));
    fs.chmodSync(path.join(folder, "web.js"), 0o644);
  }

  // A link is a plugin being developed.
  fs.rmSync(folder, { recursive: true });
  const devDir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-parity-dev-"));
  s.onDispose(async () => fs.rmSync(devDir, { recursive: true, force: true }));
  s.secret(devDir, "<dev-dir>");
  const dev = writePlugin(devDir);
  fs.symlinkSync(dev, path.join(pluginsDir(hub), "hello"));
  await pluginsMsg(c, (p) => p[0]?.dev === true);
  // A broken link is shown, so that it can be removed.
  fs.symlinkSync(path.join(hub.dir, "nowhere"), path.join(pluginsDir(hub), "gone"));
  await pluginsMsg(c, (p) => p.length === 2);
});

scenario("plugins.test.ts:184", "a method's timeoutSeconds with a fraction goes to gasho-daemon as whole milliseconds", async (s) => {
  const odd = { ...manifest, id: "odd", methods: { slow: { kind: "read", timeoutSeconds: 1.005 } } };
  const { c, d, m } = await setup(s, odd);
  d.send({ type: "plugin.status", api: "1.2", plugins: [{ id: "odd", state: "running" }] });
  await pluginsMsg(c);
  c.send({ type: "plugin.request", requestId: "r1", plugin: "odd", machine: m.id, method: "slow", params: {} });
  await d.next("plugin.request");
});

scenario("plugins.test.ts:204", "browsers get the plugins with their files' URLs, and the daemon part's state per working server", async (s) => {
  const { hub, c, d } = await setup(s);
  const hash = hashOf(path.join(pluginsDir(hub), "hello"));
  // A gasho-daemon that says nothing about plugins is too old, and so is one of API 1.0 or 1.1 for this 1.2 plugin;
  // once it runs 1.2, its state shows.
  for (const api of ["1.0", "1.1", "1.2"]) d.send({ type: "plugin.status", api, plugins: [{ id: "hello", hash, state: "running" }] });
  await pluginsMsg(c, (p) => (p[0]?.daemon as Record<string, { state: string }>)[Object.keys(p[0]?.daemon as object)[0] ?? ""]?.state === "running");
  // It gets the code it asks for; a version that is gone is said so, and what is not asked right is left.
  d.send({ type: "plugin.code.get", plugin: "hello", hash });
  await d.next("plugin.code");
  d.send({ type: "plugin.code.get", plugin: "hello", hash: "0123456789abcdef" });
  await d.next("plugin.code");
  d.send({ type: "plugin.code.get", plugin: "hello" });
  d.send({ type: "plugin.code.get", plugin: "../x", hash });
  await d.next("plugin.code");
  // A browser that connects later sees the same.
  const later = await s.client(hub, await s.browser(hub, "Mac"), { name: "browser:later", ignore: ["machine"] });
  later.close();
  await s.settle();
});

scenario("plugins.test.ts:238", "calls of a plugin are relayed to the working server and the answer goes back to the asking browser", async (s) => {
  const { c, d, m } = await setup(s);
  const call = (method: unknown, extra: object = {}) =>
    c.send({ type: "plugin.request", requestId: `r-${String(method)}`, plugin: "hello", machine: m.id, method, params: { a: 1 }, ...extra });

  call("greet");
  await response(c, "r-greet");

  d.send({ type: "plugin.status", api: "1.2", plugins: [{ id: "hello", state: "running" }] });
  await pluginsMsg(c);
  call("greet", { requestId: "r2", sessionId: "s1" });
  const relayed = await d.next("plugin.request");
  d.send({ type: "plugin.response", requestId: relayed.requestId, result: { hello: "world" } });
  await response(c, "r2");
  // An answer from another working server, or to no call, is left; an error goes back, cut to 2000 characters.
  call("greet", { requestId: "r3" });
  const third = await d.next("plugin.request");
  d.send({ type: "plugin.response", requestId: "nope", result: 1 });
  d.send({ type: "plugin.response", requestId: third.requestId, error: "x".repeat(3000) });
  await response(c, "r3");

  // Refused: a method, plugin, session, machine or arguments that are not right.
  call("nope");
  await response(c, "r-nope");
  call(42, { requestId: "r-42" });
  await response(c, "r-42");
  call("greet", { requestId: "r-big", params: "x".repeat(70_000) });
  await response(c, "r-big");
  call("greet", { requestId: "r-plugin", plugin: "nope" });
  await response(c, "r-plugin");
  call("greet", { requestId: "r-session", sessionId: "" });
  await response(c, "r-session");
  call("greet", { requestId: "r-machine", machine: "nope" });
  await response(c, "r-machine");
  c.send({ type: "plugin.request", requestId: "", plugin: "hello", machine: m.id, method: "greet" });
  // A daemon part that its gasho-daemon does not run (GASHO_PLUGINS=off).
  d.send({ type: "plugin.status", api: "1.2", plugins: [{ id: "hello", state: "off" }] });
  await pluginsMsg(c);
  call("greet", { requestId: "r-off-daemon" });
  await response(c, "r-off-daemon");
  d.send({ type: "plugin.status", api: "1.2", plugins: [{ id: "hello", state: "running" }] });
  await pluginsMsg(c);

  // A write is recorded in the operations log, and gasho-daemon is told it is one: only it may change GitHub.
  call("save", { summary: "  メモを保存  " });
  await c.next("event");
  const save = await d.next("plugin.request");
  d.send({ type: "plugin.response", requestId: save.requestId, result: null });
  await response(c, "r-save");

  // Disabled; enabled again.
  c.send({ type: "plugin.enable", requestId: "e1", plugin: "hello", enabled: false });
  await result(c, "e1");
  await d.next("plugins");
  call("greet", { requestId: "r-off" });
  await response(c, "r-off");
  c.send({ type: "plugin.enable", requestId: "e2", plugin: "hello", enabled: true });
  await result(c, "e2");
  await d.next("plugins");
  c.send({ type: "plugin.enable", requestId: "e3", plugin: "hello", enabled: "yes" });
  await result(c, "e3");
  c.send({ type: "plugin.enable", requestId: "e4", plugin: "nope", enabled: true });
  await result(c, "e4");
  call("greet", { requestId: "r-on" });
  const on = await d.next("plugin.request");
  // The working server goes: the call under way is told.
  d.close();
  await response(c, "r-on");
  void on;
  await s.settle();
});

scenario("plugins.test.ts:286", "the daemon part of an enabled plugin runs on every working server, those registered later too", async (s) => {
  const { hub, c, d } = await setup(s);
  const later = await s.machine(hub, "mac");
  const other = await s.daemon(hub, later, { version: "0.12.0", name: "daemon:mac" });
  await other.next("plugins");
  other.send({ type: "plugin.status", api: "1.2", plugins: [{ id: "hello", state: "running" }] });
  await pluginsMsg(c, (p) => JSON.stringify(p).includes("running"));
  // Disabled: on none of them.
  c.send({ type: "plugin.enable", requestId: "e1", plugin: "hello", enabled: false });
  await result(c, "e1");
  await d.next("plugins");
  await other.next("plugins");
  await s.settle();
});

scenario("plugins.test.ts:309", "only one theme is enabled at a time: enabling one disables the others, recorded in the operations log", async (s) => {
  const theme = (id: string) => ({ id, name: id, version: "1.0.0", api: "1.6", theme: { background: "#000" } });
  const { c } = await setup(s, theme("ayu-dark"), theme("vscode-dark"));
  const enable = async (plugin: string, on = true) => {
    c.send({ type: "plugin.enable", requestId: `e-${plugin}-${on}`, plugin, enabled: on });
    await result(c, `e-${plugin}-${on}`);
  };
  await enable("ayu-dark");
  await enable("vscode-dark");
  // Turning a theme off turns no other on; a plugin that is no theme leaves the themes as they are.
  await enable("vscode-dark", false);
  await enable("hello");
  await s.settle();
});

scenario("plugins.test.ts:328", "server settings are checked against the manifest, kept, and sent to browsers and gasho-daemon", async (s) => {
  const { c, d } = await setup(s);
  const set = async (requestId: string, key: unknown, value?: unknown) => {
    c.send({ type: "plugin.setting", requestId, plugin: "hello", key, ...(value === undefined ? {} : { value }) });
    await result(c, requestId);
  };
  await set("s1", "interval", 9999);
  await set("s1b", "interval", -1);
  await set("s1c", "interval", "1");
  await set("s1d", "interval");
  await set("s2", "compact", true);
  await set("s2b", "nope", 1);
  await set("s2c", 42, 1);
  await set("s2d", "toString", 1);
  await set("s3", "interval", 120);
  await d.next("plugins");
  await s.settle();
});

scenario("plugins.test.ts:343", "a web part's shared values are kept, reach every browser before the answer, and go with the plugin", async (s) => {
  const { hub, c, d } = await setup(s);
  const share = async (requestId: string, key: unknown, value?: unknown) => {
    c.send({ type: "plugin.shared", requestId, plugin: "hello", key, ...(value === undefined ? {} : { value }) });
    await result(c, requestId);
  };
  await share("v1", "placed", { "m\u001f/src/app": "doing" });
  // A browser that connects later gets them with the plugins; gasho-daemon is not told.
  const later = await s.client(hub, await s.browser(hub, "Mac"), { name: "browser:later", ignore: ["machine"] });
  later.close();
  // Refused, and nothing kept: a key that is not right, a value that is no JSON, one too large, all too large together.
  await share("v2", "", 1);
  await share("v3", "x".repeat(101), 1);
  await share("v4", "none");
  await share("v5", "big", "a".repeat(65 * 1024));
  for (let i = 0; i < 5; i++) await share(`f${i}`, `fill${i}`, "a".repeat(60 * 1024));
  await s.settle();
  void d;
});

scenario("plugins.test.ts:380", "events of a daemon part go to every browser, and those to keep (retain) reach browsers that connect later", async (s) => {
  const { hub, c, d } = await setup(s);
  const event = (m: object) => d.send({ type: "plugin.event", plugin: "hello", topic: "state", data: { n: 1 }, ...m });
  let n = 0;
  const later = async () => {
    const p = await s.client(hub, await s.browser(hub, `later-${++n}`), { ignore: ["machine"] });
    // Closed before the next event is sent: what is sent at once on two connections may be taken in either order.
    p.close();
    await p.closed;
  };
  event({ topic: "progress", data: 40 });
  await c.next("plugin.event");
  await later();
  event({ retain: true });
  event({ retain: true, topic: "other", data: null });
  await c.next("plugin.event");
  await c.next("plugin.event");
  await later();
  // The newest of a topic replaces the one kept.
  event({ retain: true, data: { n: 2 } });
  await c.next("plugin.event");
  await later();

  // Not passed on: a topic or data that is not right, a plugin that is not there.
  event({ topic: "" });
  event({ topic: "x".repeat(101) });
  event({ topic: "a\nb" });
  event({ data: "a".repeat(300 * 1024) });
  d.send({ type: "plugin.event", plugin: "nope", topic: "state", data: 1 });
  // Disabled: nothing goes on, and what was kept is dropped.
  c.send({ type: "plugin.enable", requestId: "e1", plugin: "hello", enabled: false });
  await result(c, "e1");
  await later();
  event({ retain: true });
  // Taken before the plugin is enabled again. Sent at once on two connections, the order they are read in is not
  // set (nor is it for a real working server and browser); what the Gasho server answers on the daemon's own
  // connection comes after it has taken the event.
  d.send({ type: "plugin.code.get", plugin: "hello", hash: hashOf(path.join(pluginsDir(hub), "hello")) });
  await d.next("plugin.code");
  c.send({ type: "plugin.enable", requestId: "e2", plugin: "hello", enabled: true });
  await result(c, "e2");

  // A new version of the plugin sends its own from its start: the old version's are dropped.
  event({ retain: true });
  await c.next("plugin.event");
  await later();
  const before = hashOf(path.join(pluginsDir(hub), "hello"));
  fs.writeFileSync(path.join(pluginsDir(hub), "hello", "daemon.js"), "export default { methods: { v2: () => 2 } }");
  // The new version's: the plugins sent as the plugin was enabled are still waiting to be read.
  await d.next((m) => m.type === "plugins" && (m.plugins as Info[])[0]?.hash !== before);
  await later();
  await s.settle();
});
