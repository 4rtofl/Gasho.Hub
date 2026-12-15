// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the chat (docs/chat.md, 4rtofl/Gasho.Epic#176): a session launched with the profile "chat", only on a
// gasho-daemon that says it knows it, and marked for the browsers; and a session resumed and woken as a plugin's
// useResumeSession asks (plugin API 1.24); and a Qwen Code session (4rtofl/Gasho.Epic#793), launched only on a
// gasho-daemon that says it can. From go/internal/relay/relay_test.go.
import { setup } from "../lib/fixtures.ts";
import { type Peer, scenario } from "../lib/scenario.ts";

/** The command.result of `requestId` on `c`. */
const resultOf = (c: Peer, requestId: string) => c.next((m) => m.type === "command.result" && m.requestId === requestId);

scenario("relay/relay_test.go:773", "a chat is launched only by a gasho-daemon that knows its profile, and is marked for the browsers", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "1.24.0" });
  await c.next("machine");
  // A page that takes the sessions that changed (machine.sessions) beside one that takes the whole machine.
  const differ = await s.client(hub, b, { name: "browser:differ" });
  differ.send({ type: "features", features: ["machine.sessions"] });
  differ.send({ type: "ping" });
  await differ.next("pong");
  const answer = async (requestId: string) => {
    const launch = await d.next("session.launch");
    d.send({ type: "command.result", requestId: launch.requestId, result: { ok: true } });
    await resultOf(c, requestId);
  };
  c.send({ type: "defaultEffort.set", requestId: "d", effort: "high" });
  await c.next("server.result");
  await d.next("launch.defaults");
  await differ.next("server");
  const chat = { type: "session.launch", machine: m.id, cwd: "/home/rg/.gasho/chats/c1", profile: "chat" };

  // A gasho-daemon that does not tell its profiles would start an ordinary session: the chat is not relayed.
  c.send({ ...chat, requestId: "a" });
  await resultOf(c, "a");

  // The profiles it tells reach the browsers, those this Gasho server does not know too, each once.
  d.send({ type: "capabilities", canLaunch: true, profiles: ["chat", "later", 3, "", "chat"] });
  await c.next("machine");
  await differ.next("machine");

  // A profile that is not one is refused before anything else.
  c.send({ ...chat, requestId: "b", profile: "later" });
  await resultOf(c, "b");

  // A chat goes to gasho-daemon with its profile and, as every launch does, the default effort; the audit log names it.
  c.send({ ...chat, requestId: "c" });
  await differ.next("event");
  await answer("c");
  // What the browser chose is kept.
  c.send({ ...chat, requestId: "d", effort: "low", model: "sonnet" });
  await differ.next("event");
  await answer("d");
  // A launch without a profile goes as it did.
  c.send({ type: "session.launch", requestId: "e", machine: m.id, cwd: "/home/rg" });
  await differ.next("event");
  await answer("e");

  // The mark gasho-daemon puts on a chat's session reaches every browser, in the whole machine and in a diff.
  d.send({
    type: "sessions",
    sessions: [
      { sessionId: "s1", cwd: "/home/rg/.gasho/chats/c1", status: "idle", managed: true, profile: "chat" },
      { sessionId: "s2", cwd: "/home/rg", status: "idle", managed: true },
    ],
  });
  await c.next((x) => x.type === "machine" && ((x.machine as { sessions?: unknown[] }).sessions?.length ?? 0) === 2);
  await differ.next("machine.sessions");
});

scenario("relay/relay_test.go:874", "a session is resumed and woken through the relay, and a failure comes back as gasho-daemon says it", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "1.24.0" });
  await c.next("machine");

  // A gasho-daemon that does not say it can resume is not sent session.resume.
  d.send({ type: "capabilities", canLaunch: true });
  await c.next("machine");
  c.send({ type: "session.resume", requestId: "a", machine: m.id, sessionId: "old" });
  await resultOf(c, "a");

  // session.resume reaches gasho-daemon, and the session it opened again comes back to the browser.
  d.send({ type: "capabilities", canLaunch: true, canResume: true });
  await c.next("machine");
  const relayed = async (requestId: string, type: string, sessionId: string, result: object) => {
    c.send({ type, requestId, machine: m.id, sessionId });
    const r = await d.next(type);
    d.send({ type: "command.result", requestId: r.requestId, result });
    await resultOf(c, requestId);
  };
  await relayed("b", "session.resume", "old", { ok: true, sessionId: "new" });
  // A failure comes back as gasho-daemon says it.
  await relayed("c", "session.resume", "gone", { ok: false, error: "会話が見つかりません。" });
  // session.wake reaches gasho-daemon too.
  await relayed("d", "session.wake", "new", { ok: true });
});

scenario("relay/relay_test.go:1028", "a Qwen Code session is launched only on a gasho-daemon that knows it", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "1.24.0" });
  await c.next("machine");
  const launch = { type: "session.launch", machine: m.id, cwd: "/home/rg", agent: "qwen", effort: "none" };

  d.send({ type: "capabilities", canLaunch: true, agents: { claude: { status: "available", canLaunch: true } } });
  await c.next("machine");
  c.send({ ...launch, requestId: "a" });
  await resultOf(c, "a");

  d.send({ type: "capabilities", canLaunch: true, agents: { qwen: { status: "loginRequired", version: "0.30.0", canLaunch: true, operations: ["effort", "files", "skills"] } } });
  await c.next("machine");
  c.send({ ...launch, requestId: "b" });
  const relayed = await d.next("session.launch");
  d.send({ type: "command.result", requestId: relayed.requestId, result: { ok: true, sessionId: "q1" } });
  await resultOf(c, "b");

  // "none" is Qwen Code's alone; and Qwen Code has no accounts.
  c.send({ type: "session.launch", requestId: "c", machine: m.id, cwd: "/home/rg", effort: "none" });
  await resultOf(c, "c");
  c.send({ ...launch, requestId: "d", account: "home" });
  await resultOf(c, "d");

  c.send({ type: "agentDefault.set", requestId: "e", agent: "qwen", field: "effort", value: "none" });
  await c.next((x) => x.type === "server.result" && x.requestId === "e");
  await d.next("agent.defaults");
});
