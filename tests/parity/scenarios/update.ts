// Scenarios from 4rtofl/Gasho's apps/hub/test/update.test.ts (P in Gasho.Hub#4's list of scenes): updating
// gasho-daemon from Gasho, as the Gasho server sees it: what each working server says about it, and the update command
// relayed only to one that can take it. The tests of updateInfoOf, updateInfoFor and versionAfter, functions of the
// TypeScript gasho-hub, are made into the capabilities that reach them. The latest versions (136) are asked of npm by
// the TypeScript gasho-hub and read from latest.json by the Laravel Go one (Gasho.Hub#4): both ask the same fake. Left
// out: 236, 246 and 255 (X: npm).
import fs from "node:fs";
import http from "node:http";
import type { AddressInfo } from "node:net";
import path from "node:path";
import { machineUpdate, result, setup } from "../lib/fixtures.ts";
import { type Scene, scenario } from "../lib/scenario.ts";

const caps = { type: "capabilities", canLaunch: true, folders: [] };

scenario("update.test.ts:41", "what a gasho-daemon says about updating it reaches browsers, kept to what is expected", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "0.22.0", ignore: ["plugins"] });
  await machineUpdate(c);
  const says = async (update: unknown) => {
    d.send({ ...caps, update });
    await machineUpdate(c);
  };
  await says({
    canUpdate: true,
    installed: ["0.14.0", "latest", "0.13.2"],
    previous: "0.14.0",
    progress: { version: "0.23.0", step: "check", at: 5 },
    failed: { version: "../x", error: "e", at: 1 },
  });
  // A version on trial after an update, and one that went back by itself.
  await says({ canUpdate: true, progress: { version: "0.22.0", step: "trial", at: 5 }, rolledBack: { from: "0.23.0", to: "0.22.0", error: "boom", at: 3 }, trialMs: 60_000 });
  await says({ canUpdate: true, rolledBack: { from: "../x", to: "0.22.0", at: 3 }, trialMs: 1e12 });
  await says({ canUpdate: true, failed: { version: "0.23.0", error: "x".repeat(600), at: 2 }, installed: Array.from({ length: 30 }, (_, i) => `0.${i}.0`) });
  await says("yes");
  await says({ canUpdate: "true" });
  await says({ canUpdate: true, progress: { version: "0.23.0", step: "reboot", at: 5 } });
  await says({ canUpdate: false, reason: "r".repeat(400), command: "c".repeat(400) });
});

scenario("update.test.ts:81", "the update goes only to a gasho-daemon that can take it, is checked, and is recorded from which version to which", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "0.22.0", ignore: ["plugins"] });
  await machineUpdate(c);
  const update = async (requestId: string, version: unknown) => {
    c.send({ type: "daemon.update", requestId, machine: m.id, version });
    return result(c, requestId);
  };
  // A gasho-daemon from before updates from Gasho says nothing about them.
  await update("u0", "0.23.0");
  // One that cannot says why.
  d.send({ ...caps, update: { canUpdate: false, reason: "常駐させずに動かしているので", command: "npx x" } });
  await machineUpdate(c, (x) => x.update !== undefined);
  await update("u1", "0.23.0");
  d.send({ ...caps, update: { canUpdate: true } });
  await machineUpdate(c, (x) => (x.update as { canUpdate?: boolean } | undefined)?.canUpdate === true);
  await update("u2", "latest");
  await update("u2b", "0.23.0; rm -rf ~");
  // Answered once the working server answers.
  c.send({ type: "daemon.update", requestId: "u3", machine: m.id, version: "0.23.0" });
  const sent = await d.next("daemon.update");
  d.send({ type: "command.result", requestId: sent.requestId, result: { ok: true } });
  await result(c, "u3");
  // Its steps come with the capabilities; the restart closes the connection, and the new version's hello ends it.
  d.send({ ...caps, update: { canUpdate: true, progress: { version: "0.23.0", step: "restart", at: 9 } } });
  d.close();
  await d.closed;
  await s.settle();
});

scenario("update.test.ts:119", "a new connection of the working server clears what the old one said about an update", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "0.15.0", name: "daemon:old", ignore: ["plugins"] });
  await machineUpdate(c);
  d.send({ ...caps, update: { canUpdate: true, progress: { version: "0.16.0", step: "restart", at: 9 } } });
  await machineUpdate(c, (x) => x.update !== undefined);
  d.close();
  await machineUpdate(c, (x) => x.connected === false);
  await s.daemon(hub, m, { version: "0.16.0", name: "daemon:new", ignore: ["plugins"] });
  await machineUpdate(c, (x) => x.connected === true);
});

scenario("update.test.ts:186", "a gasho-daemon from before the package was renamed is told to be moved by hand, not updated", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const says = { canUpdate: true, installed: ["0.20.0"], previous: "0.20.0", failed: { version: "0.22.0", error: "E404", at: 1 } };
  // 0.21.1 is from before; 0.21.2 is after.
  for (const version of ["0.21.0", "0.21.1", "0.21.2", "0.9.30", "1.0.0"]) {
    const d = await s.daemon(hub, m, { version, name: `daemon:${version}`, ignore: ["plugins"] });
    d.send({ ...caps, update: says });
    await machineUpdate(c, (x) => x.daemonVersion === version && x.update !== undefined);
    c.send({ type: "daemon.update", requestId: `r-${version}`, machine: m.id, version: "0.22.0" });
    if (version === "0.21.2" || version === "1.0.0") {
      const sent = await d.next("daemon.update");
      d.send({ type: "command.result", requestId: sent.requestId, result: { ok: true } });
    }
    await result(c, `r-${version}`);
    d.close();
    await d.closed;
    await machineUpdate(c, (x) => x.connected === false);
  }
  await s.settle();
});

/**
 * Where the latest versions are found, for both Gasho servers: the TypeScript one asks npm (GASHO_NPM_BIN, a script
 * that asks this server), the Laravel Go one reads latest.json (GASHO_DAEMON_RELEASES, GASHO_HUB_RELEASES). Each
 * look-up takes the next answer of its program: a version, "404" (none published yet) or "fail".
 */
async function releases(s: Scene, dir: string, answers: Record<"daemon" | "hub", string[]>) {
  const asked = { daemon: 0, hub: 0 };
  const next = (which: "daemon" | "hub") => {
    asked[which] += 1;
    return answers[which].shift() ?? "fail";
  };
  const server = http.createServer((req, res) => {
    const url = req.url ?? "";
    const npm = /^\/npm\/@4rtofl\/gasho-(daemon|hub)$/.exec(url);
    const json = /^\/(daemon|hub)\/latest\.json$/.exec(url);
    const which = (npm?.[1] ?? json?.[1]) as "daemon" | "hub" | undefined;
    if (!which) return res.writeHead(400).end();
    const a = next(which);
    if (npm) return res.end(a);
    if (a === "404") return res.writeHead(404).end("Not Found");
    if (a === "fail") return res.writeHead(500).end("boom");
    res.setHeader("content-type", "application/json");
    res.end(JSON.stringify({ version: a, platforms: {} }));
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  s.onDispose(() => new Promise<void>((r) => { server.closeAllConnections(); server.close(() => r()); }));
  const base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  const npm = path.join(dir, "npm");
  fs.writeFileSync(
    npm,
    `#!${process.execPath}
const name = process.argv[3];
const a = await (await fetch(${JSON.stringify(base)} + "/npm/" + name)).text();
if (a === "404") { console.error("npm error code E404\\nnpm error 404 Not Found - GET " + name); process.exit(1); }
if (a === "fail") { console.error("npm error code E500"); process.exit(1); }
console.log(JSON.stringify(a));
`,
  );
  fs.chmodSync(npm, 0o755);
  // Why a look-up failed is said in each Gasho server's words: one placeholder for both.
  s.secret("npm error code E500", "<look-up failed>");
  for (const which of ["daemon", "hub"]) s.secret(`${base}/${which}/latest.json を読めませんでした：HTTP 500`, "<look-up failed>");
  return {
    env: { GASHO_LATEST_CHECK: "on", GASHO_NPM_BIN: npm, GASHO_DAEMON_RELEASES: `${base}/daemon`, GASHO_HUB_RELEASES: `${base}/hub` },
    asked,
  };
}

scenario("update.test.ts:136", "the latest versions are in the snapshot, looked up again when a browser asks, and kept when a look-up fails", async (s) => {
  const hub = await s.hub({ start: false });
  const r = await releases(s, hub.dir, { daemon: ["1.0.0", "fail"], hub: ["404", "1.1.0"] });
  Object.assign(hub.env, r.env);
  await hub.start();
  // Looked up as the Gasho server starts.
  while (r.asked.daemon + r.asked.hub < 2) await new Promise((t) => setTimeout(t, 50));
  await new Promise((t) => setTimeout(t, 300));
  const b = await s.browser(hub);
  const c = await s.client(hub, b);
  // Just looked up: a browser's "check now" is answered with what is known.
  c.send({ type: "latest.check" });
  await c.next("latest");
  s.fact("asked", { ...r.asked });
  // Later, it is looked up again: a failed look-up keeps the version known before, and says why.
  await new Promise((t) => setTimeout(t, 15_500));
  c.send({ type: "latest.check" });
  const checking = (m: Record<string, unknown>) => (m.latest as { checking?: boolean } | undefined)?.checking;
  await c.next((m) => m.type === "latest" && checking(m) === true);
  await c.next((m) => m.type === "latest" && checking(m) === undefined);
  s.fact("asked again", { ...r.asked });
});
