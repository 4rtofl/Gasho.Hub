// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the Senjus (the Beta feature senju, docs/senju.md, 4rtofl/Gasho.Epic#782): a gasho-senju registered as a
// device of its own, its connection (/ws/senju), the screen commands of a gasho-daemon checked and passed on, the
// policy of each Senju, and the person's leave the Gasho server recorded itself. From go/internal/relay/senju_test.go.
import { setup } from "../lib/fixtures.ts";
import type { Hub } from "../lib/hub.ts";
import { type Device, type Machine, type Peer, type Scene, scenario } from "../lib/scenario.ts";

interface Senju extends Device {
  token: string;
}

const serverResult = (c: Peer, requestId: string) => c.next((m) => m.type === "server.result" && m.requestId === requestId);
const commandResult = (c: Peer, requestId: string) => c.next((m) => m.type === "command.result" && m.requestId === requestId);

/** The gasho-daemon answers the command of `type` relayed to it, and the browser is given the answer of `requestId`. */
async function answered(d: Peer, c: Peer, type: string, requestId: string): Promise<void> {
  const relayed = await d.next(type);
  d.send({ type: "command.result", requestId: relayed.requestId, result: { ok: true } });
  await commandResult(c, requestId);
}

/** Registers a Senju with a code from the command line, recorded under `setup`. */
async function pairSenju(s: Scene, hub: Hub, name: string): Promise<Senju> {
  const r = await s.http(hub, "POST", "/api/pair", { body: { code: s.code(hub), kind: "senju", name }, as: "setup" });
  if (r.status !== 201) throw new Error(`pairing the Senju ${name}: ${r.status}`);
  s.secret(String(r.body.token), `<senju-token:${name}>`);
  return { id: String(r.body.deviceId), name, token: String(r.body.token) };
}

/** A gasho-senju of `x` connected, which says hello; welcome is not waited for. */
async function senjuSays(s: Scene, hub: Hub, x: Senju, opts: { name?: string; token?: string } = {}): Promise<Peer> {
  const p = await s.peer(opts.name ?? `senju:${x.name}`, `${hub.wsUrl}/ws/senju`);
  p.send({ type: "hello", deviceId: x.id, token: opts.token ?? x.token, senjuVersion: "0.1.0", platform: "x11" });
  return p;
}

const status = (stopped: boolean) => ({
  type: "status", stopped,
  screens: [{ id: "0", name: "Xvfb", primary: true, width: 1440, height: 900, junk: 1 }],
});

/** A gasho-senju said hello and welcomed, which tells its state: one screen, not stopped. */
async function connectSenju(s: Scene, hub: Hub, x: Senju, name?: string): Promise<Peer> {
  const p = await senjuSays(s, hub, x, { name });
  await p.next("welcome");
  p.send(status(false));
  return p;
}

/** The gasho-daemon of `m`, which knows the Beta feature senju, told it is enabled and the Senjus. */
async function senjuDaemon(s: Scene, hub: Hub, m: Machine, name?: string): Promise<Peer> {
  const d = await s.daemon(hub, m, { version: "1.91.0", name });
  d.send({ type: "capabilities", betaFeatures: ["senju"] });
  await d.next("beta");
  await d.next("senju");
  return d;
}

const screenRequest = (requestId: string, sessionId: string, device: string, command: Record<string, unknown>, permissionId?: string) =>
  ({ type: "screen.request", requestId, sessionId, device, command, ...(permissionId ? { permissionId } : {}) });
const screenshot = { type: "screenshot" };
const click = { type: "click", x: 10, y: 20 };
const screenResult = (d: Peer, requestId: string) => d.next((m) => m.type === "screen.result" && m.requestId === requestId);

/** The command reaches the Senju, which answers it, and the answer reaches the gasho-daemon. */
async function passes(d: Peer, x: Peer, requestId: string): Promise<void> {
  const got = await x.next("screen.request");
  x.send({ type: "screen.result", requestId: got.requestId, result: { text: "ok" } });
  await screenResult(d, requestId);
}

scenario("relay/senju_test.go:136", "a Senju is paired with its token and listed among the devices", async (s) => {
  const { hub, b } = await setup(s);
  await pairSenju(s, hub, "デスクトップ");
  await s.http(hub, "GET", "/api/devices", { headers: { cookie: b.cookie } });
  // A kind the Gasho server does not know is refused, with the kinds it knows.
  await s.http(hub, "POST", "/api/pair", { body: { code: s.code(hub), kind: "robot", name: "r" } });
});

scenario("relay/senju_test.go:165", "a screen command is relayed, and refused when it cannot go", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await senjuDaemon(s, hub, m);
  // Its hello and its capabilities.
  await c.next("machine");
  await c.next("machine");
  d.send({ type: "sessions", sessions: [{ sessionId: "s1", cwd: "/home/rg", name: "画面の確かめ", status: "busy", managed: true }] });
  await c.next("machine");
  const x = await pairSenju(s, hub, "desktop");

  // Not connected yet: unknown to the relay, then not told its state.
  d.send(screenRequest("r1", "s1", x.id, screenshot));
  await screenResult(d, "r1");
  const senju = await senjuSays(s, hub, x);
  await senju.next("welcome");
  await c.next("senju");
  await d.next("senju");
  d.send(screenRequest("r2", "s1", x.id, screenshot));
  await screenResult(d, "r2");
  senju.send(status(false));
  await c.next("senju");
  await d.next("senju");

  // Asked for every level (the default): nothing goes without the person's leave.
  d.send(screenRequest("r3", "s1", x.id, screenshot));
  await screenResult(d, "r3");

  // Viewing is not asked for: the screenshot goes, with the session, the fields gasho-senju knows only.
  c.send({ type: "senju.policy.set", requestId: "a", device: x.id, policy: "view" });
  await serverResult(c, "a");
  await d.next("senju");
  d.send(screenRequest("r4", "s1", x.id, { type: "screenshot", screen: "0", unknown: true }));
  const got = await senju.next("screen.request");
  senju.send({ type: "screen.result", requestId: got.requestId, result: {
    image: { mime: "image/png", data: "iVBORw0=", width: 1440, height: 900, screen: "0", extra: 1 },
    text: "撮りました", later: "a field gasho-daemon does not know",
  } });
  await screenResult(d, "r4");
  // Operating is still asked for; a command it cannot read is refused.
  d.send(screenRequest("r5", "s1", x.id, click));
  await screenResult(d, "r5");
  d.send(screenRequest("r6", "s1", x.id, { type: "zoom", x: 1 }));
  await screenResult(d, "r6");

  // Waiting for the person, stopped, set off: refused, each with its kind.
  senju.send({ type: "status", stopped: false, needsHuman: "ロック画面を解いてください", screens: [] });
  await c.next("senju");
  await d.next("senju");
  d.send(screenRequest("r7", "s1", x.id, screenshot));
  await screenResult(d, "r7");
  senju.send(status(true));
  await c.next("senju");
  await d.next("senju");
  d.send(screenRequest("r8", "s1", x.id, screenshot));
  await screenResult(d, "r8");
  senju.send(status(false));
  await c.next("senju");
  await d.next("senju");
  c.send({ type: "senju.policy.set", requestId: "b", device: x.id, policy: "off" });
  await serverResult(c, "b");
  await d.next("senju");
  d.send(screenRequest("r9", "s1", x.id, screenshot));
  await screenResult(d, "r9");
  c.send({ type: "senju.policy.set", requestId: "c", device: x.id, policy: "everything" });
  await serverResult(c, "c");

  // The policy is kept with the device: a browser connecting after a restart is told it.
  c.send({ type: "senju.policy.set", requestId: "d", device: x.id, policy: "operate" });
  await serverResult(c, "d");
  await d.next("senju");
  d.send(screenRequest("r10", "s1", x.id, click));
  await passes(d, senju, "r10");

  // A command under way when the Senju goes is refused; after that, it is offline.
  d.send(screenRequest("r11", "s1", x.id, screenshot));
  await senju.next("screen.request");
  senju.close();
  await screenResult(d, "r11");
  await c.next("senju");
  await d.next("senju");
  d.send(screenRequest("r12", "s1", x.id, screenshot));
  await screenResult(d, "r12");

  // Closed, their closing handshakes done, before the restart: the restart would otherwise end them on the way.
  c.close();
  await c.closed;
  d.close();
  await d.closed;
  await hub.restart();
  await s.client(hub, b, { name: "browser:after-restart" });

  // A wrong token is refused.
  const bad = await senjuSays(s, hub, x, { name: "senju:wrong-token", token: "wrong" });
  await bad.closed;
});

scenario("relay/senju_test.go:308", "only what the person allowed reaches the Senju", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await senjuDaemon(s, hub, m);
  // Its hello and its capabilities.
  await c.next("machine");
  await c.next("machine");
  const x = await pairSenju(s, hub, "desktop");
  const senju = await connectSenju(s, hub, x);
  await c.next("senju");
  await c.next("senju");
  await d.next("senju");
  await d.next("senju");
  const ask = (id: string, level: string, holder = false) => ({
    id, toolName: "mcp__gasho__screen", input: "{}", at: 1,
    screen: { device: x.id, deviceName: "desktop", level, ...(holder ? { holder: { machine: "m", sessionId: "s2" } } : {}) },
  });
  const sessions = async (...s1Asks: unknown[]) => {
    d.send({ type: "sessions", sessions: [
      // gasho-daemon says s1 may operate: the Gasho server does not take it as leave.
      { sessionId: "s1", cwd: "/home/rg", status: "waiting", managed: true, permissionRequests: s1Asks,
        screenGrants: [{ device: x.id, deviceName: "desktop", level: "operate" }] },
      { sessionId: "s2", cwd: "/home/rg", status: "busy", managed: true },
    ] });
    await c.next("machine");
  };
  const answer = async (requestId: string, sessionId: string, permissionId: string, decision: string) => {
    c.send({ type: "permission.answer", requestId, machine: m.id, sessionId, permissionId, decision });
    await answered(d, c, "permission.answer", requestId);
  };
  await sessions(ask("p1", "view"));
  d.send(screenRequest("r1", "s1", x.id, screenshot));
  await screenResult(d, "r1");

  // "allow": that question's command, once, of that session only.
  await answer("a", "s1", "p1", "allow");
  d.send(screenRequest("r2", "s2", x.id, screenshot, "p1"));
  await screenResult(d, "r2");
  d.send(screenRequest("r3", "s1", x.id, screenshot, "p1"));
  await passes(d, senju, "r3");
  d.send(screenRequest("r4", "s1", x.id, screenshot, "p1"));
  await screenResult(d, "r4");

  // "always" to operate: s1 operates for the rest of the session, and is the operator; the gasho-daemon is told the new
  // operator before the answer.
  await sessions(ask("p2", "operate"));
  c.send({ type: "permission.answer", requestId: "b", machine: m.id, sessionId: "s1", permissionId: "p2", decision: "always" });
  await c.next("senju");
  await d.next("senju");
  await answered(d, c, "permission.answer", "b");
  for (const rid of ["r5", "r6"]) {
    d.send(screenRequest(rid, "s1", x.id, click));
    await passes(d, senju, rid);
  }

  // screen.grant moves operating to s2; s1 keeps viewing.
  c.send({ type: "screen.grant", requestId: "c", machine: m.id, sessionId: "s2", device: x.id, level: "operate" });
  await c.next("senju");
  await d.next("senju");
  await answered(d, c, "screen.grant", "c");
  d.send(screenRequest("r7", "s1", x.id, click));
  await screenResult(d, "r7");
  d.send(screenRequest("r8", "s1", x.id, screenshot));
  await passes(d, senju, "r8");
  d.send(screenRequest("r9", "s2", x.id, click));
  await passes(d, senju, "r9");

  // Operating once while s2 operates: held. With a holder, "allow" is not offered: one answered anyway lets nothing go.
  await sessions(ask("p3", "operate"));
  await answer("d", "s1", "p3", "allow");
  d.send(screenRequest("r10", "s1", x.id, click, "p3"));
  await screenResult(d, "r10");
  await sessions(ask("p4", "operate", true));
  await answer("e", "s1", "p4", "allow");
  d.send(screenRequest("r11", "s1", x.id, click, "p4"));
  await screenResult(d, "r11");

  // screen.revoke takes s2's grant and its operating back.
  c.send({ type: "screen.revoke", requestId: "f", machine: m.id, sessionId: "s2", device: x.id });
  await c.next("senju");
  await d.next("senju");
  await answered(d, c, "screen.revoke", "f");
  d.send(screenRequest("r12", "s2", x.id, click));
  await screenResult(d, "r12");

  // The Senju stopping forgets every grant of it: s1's viewing too.
  senju.send(status(true));
  await c.next("senju");
  await d.next("senju");
  senju.send(status(false));
  await c.next("senju");
  await d.next("senju");
  d.send(screenRequest("r13", "s1", x.id, screenshot));
  await screenResult(d, "r13");

  // The session's end forgets its grants.
  c.send({ type: "screen.grant", requestId: "g", machine: m.id, sessionId: "s2", device: x.id, level: "operate" });
  await c.next("senju");
  await d.next("senju");
  await answered(d, c, "screen.grant", "g");
  d.send(screenRequest("r14", "s2", x.id, click));
  await passes(d, senju, "r14");
  d.send({ type: "sessions", sessions: [] });
  await c.next("senju");
  await d.next("senju");
  d.send(screenRequest("r15", "s2", x.id, click));
  await screenResult(d, "r15");

  // A grant for a Senju the Gasho server does not know is refused without being relayed.
  c.send({ type: "screen.grant", requestId: "h", machine: m.id, sessionId: "s2", device: "nobody", level: "view" });
  await commandResult(c, "h");
});

scenario("relay/senju_test.go:439", "a gasho-daemon connecting again starts with no grant", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b, { ignore: ["senju"] });
  const d = await senjuDaemon(s, hub, m);
  // Its hello and its capabilities.
  await c.next("machine");
  await c.next("machine");
  const x = await pairSenju(s, hub, "desktop");
  const senju = await connectSenju(s, hub, x);
  await d.next("senju");
  await d.next("senju");
  d.send({ type: "sessions", sessions: [{ sessionId: "s1", cwd: "/home/rg", status: "busy", managed: true }] });
  await c.next("machine");
  c.send({ type: "screen.grant", requestId: "a", machine: m.id, sessionId: "s1", device: x.id, level: "view" });
  await answered(d, c, "screen.grant", "a");
  d.send(screenRequest("r1", "s1", x.id, screenshot));
  await passes(d, senju, "r1");

  // Its connection is cut and it says hello again: the grant is gone (gasho-daemon asks the person again).
  d.close();
  await c.next("machine");
  const again = await senjuDaemon(s, hub, m, "daemon:again");
  again.send(screenRequest("r2", "s1", x.id, screenshot));
  await screenResult(again, "r2");
});

scenario("relay/senju_test.go:488", "nothing is done while the Beta feature senju is Off", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await senjuDaemon(s, hub, m);
  // Its hello and its capabilities.
  await c.next("machine");
  await c.next("machine");
  const x = await pairSenju(s, hub, "desktop");
  const senju = await connectSenju(s, hub, x);
  await c.next("senju");
  await c.next("senju");
  await d.next("senju");
  await d.next("senju");

  c.send({ type: "beta.set", requestId: "a", id: "senju", on: false });
  await serverResult(c, "a");
  await senju.closed;
  await d.next("beta");
  const refused = await senjuSays(s, hub, x, { name: "senju:while-off" });
  await refused.closed;
  d.send(screenRequest("r1", "s1", x.id, screenshot));
  d.send({ type: "worktree.name", requestId: "w", path: "/home/rg/x", name: "x" });
  await d.next("worktree.name.result");
  c.send({ type: "senju.policy.set", requestId: "b", device: x.id, policy: "operate" });
  await serverResult(c, "b");
  await s.client(hub, b, { name: "browser:while-off", ignore: ["machine", "senju"] });

  // On again: Senjus are taken, and everyone is told them.
  c.send({ type: "beta.set", requestId: "c", id: "senju", on: null });
  await serverResult(c, "c");
  await c.next("senju");
  await d.next("senju");
  await connectSenju(s, hub, x, "senju:again");
  await c.next("senju");
  await c.next("senju");
  await d.next("senju");
  await d.next("senju");
});
