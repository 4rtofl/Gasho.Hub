// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios of the accounts of a working server (docs/accounts.md, 4rtofl/Gasho.Epic#498, #499, #715 and #777): the
// commands about them, checked and relayed to a gasho-daemon that handles them; the accounts, kept to what is expected;
// a session launched with one; an API connection added from a screen, its key reaching the working server only. From
// go/internal/relay/accounts_relay_test.go and accounts_api_test.go. What they do while hub.db cannot be written is left
// out (R: it needs the store of the relay in its process).
import fs from "node:fs";
import path from "node:path";
import { setup } from "../lib/fixtures.ts";
import type { Hub } from "../lib/hub.ts";
import { type Browser, type Peer, type Scene, scenario } from "../lib/scenario.ts";

const resultOf = (c: Peer, requestId: string) => c.next((m) => m.type === "command.result" && m.requestId === requestId);

/** A working server "ubuntu" (gasho-daemon 1.24.0) and a browser "iPhone", connected. */
async function connected(s: Scene): Promise<{ hub: Hub; machine: string; c: Peer; d: Peer; b: Browser }> {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "1.24.0" });
  await c.next("machine");
  return { hub, machine: m.id, c, d, b };
}

/** Whether the files of hub.db (the database, its journal and its write-ahead log) hold `text`. */
function dbHolds(hub: Hub, text: string): boolean {
  return fs.readdirSync(hub.dir).filter((f) => f.startsWith("hub.db")).some((f) => fs.readFileSync(path.join(hub.dir, f)).includes(text));
}

scenario("relay/accounts_relay_test.go:14", "commands about accounts are relayed, and their accounts reach browsers kept to what is expected", async (s) => {
  const { machine, c, d } = await connected(s);

  // A gasho-daemon that does not say it manages accounts is not asked to.
  c.send({ type: "account.login.start", requestId: "a", machine, agent: "claude" });
  await resultOf(c, "a");

  // Its accounts reach browsers, kept to what is expected.
  d.send({
    type: "capabilities", canLaunch: true, canManageAccounts: true, claudeSubscriptionType: "max",
    accounts: { claude: { accounts: [
      { id: "home", status: "available", email: "a@example.com", plan: "max", default: true, token: "secret" },
      { id: "u2", status: "available", email: "b@example.com", default: false },
    ] } },
  });
  await c.next("machine");

  // Checked, relayed, recorded and answered: the answer kept to what is expected.
  c.send({ type: "account.logout", requestId: "b", machine, agent: "claude" });
  await resultOf(c, "b");
  c.send({ type: "account.login.start", requestId: "c", machine, agent: "claude" });
  const start = await d.next("account.login.start");
  const login = { loginId: "l1", url: "https://claude.ai/oauth/authorize?x=1", needsCode: true, startedAt: 5, codeVerifier: "secret" };
  d.send({ type: "command.result", requestId: start.requestId, result: { ok: true, login, token: "secret" } });
  await resultOf(c, "c");

  // The code is relayed, but not written in the operations log.
  c.send({ type: "account.login.code", requestId: "d", machine, loginId: "l1", code: "abc#def" });
  await d.next("account.login.code");

  // The operations log names the account by its e-mail address.
  c.send({ type: "account.default.set", requestId: "e", machine, agent: "claude", account: "u2" });
  const set = await d.next("account.default.set");
  d.send({ type: "command.result", requestId: set.requestId, result: { ok: true, stoppedTurns: 0 } });
  await resultOf(c, "e");
});

scenario("relay/accounts_relay_test.go:81", "an API connection reaches browsers by its name and model, and is never the default", async (s) => {
  const { machine, c, d } = await connected(s);
  d.send({
    type: "capabilities", canLaunch: true, canManageAccounts: true, canPickAccount: true,
    accounts: { claude: { accounts: [
      { id: "home", status: "available", email: "a@example.com", default: true },
      { id: "local", status: "available", default: false, api: { name: "手元のモデル", model: "qwen3-coder", url: "https://api.example.com", apiKey: "sk-fake" } },
    ] } },
  });
  await c.next("machine");
  c.send({ type: "account.default.set", requestId: "a", machine, agent: "claude", account: "local" });
  await resultOf(c, "a");
  c.send({ type: "session.launch", requestId: "b", machine, cwd: "/home/rg", account: "local" });
  await d.next("session.launch");
  c.send({ type: "account.logout", requestId: "c", machine, agent: "claude", account: "local" });
  await d.next("account.logout");
  // The default account is set as before.
  c.send({ type: "account.default.set", requestId: "d", machine, agent: "claude", account: "home" });
  await d.next("account.default.set");
});

scenario("relay/accounts_relay_test.go:123", "the code of a login reaches neither the log nor the operations log", async (s) => {
  const { hub, machine, c, d } = await connected(s);
  d.send({ type: "capabilities", canLaunch: true, canManageAccounts: true });
  await c.next("machine");
  const code = "Zq7-login-code#K3";
  for (const rid of ["a", "b"]) {
    c.send({ type: "account.login.code", requestId: rid, machine, loginId: "l1", code });
    const relayed = await d.next("account.login.code");
    d.send({ type: "command.result", requestId: relayed.requestId, result: { ok: false, error: "コードが違います。" } });
    await resultOf(c, rid);
  }
  await hub.stop();
  s.fact("the operations log is kept", dbHolds(hub, "Gasho:account.login.code"));
  s.fact("the code is kept nowhere", { hubDb: dbHolds(hub, code), log: hub.log.includes(code) });
});

scenario("relay/accounts_relay_test.go:167", "a session with an account is launched only on a gasho-daemon that can pick one for its agent", async (s) => {
  const { machine, c, d } = await connected(s);
  const agents = { claude: { status: "available", canLaunch: true }, codex: { status: "available", canLaunch: true }, antigravity: { status: "available", canLaunch: true } };
  const accounts = { claude: { accounts: [
    { id: "home", status: "available", email: "a@example.com", default: true },
    { id: "u2", status: "available", email: "b@example.com", default: false },
  ] } };
  const capabilities = async (more: object = {}) => {
    d.send({ type: "capabilities", canLaunch: true, canResume: true, canManageAccounts: true, agents, accounts, ...more });
    await c.next("machine");
  };
  const refused = async (cmds: [string, object][]) => {
    for (const [rid, cmd] of cmds) {
      c.send({ ...cmd, requestId: rid, machine });
      await resultOf(c, rid);
    }
  };
  const sessions = async (...more: object[]) => {
    d.send({ type: "sessions", sessions: [{ sessionId: "s1", cwd: "/home/rg", status: "idle" }, { sessionId: "x1", cwd: "/home/rg", status: "idle", agent: "codex" }, ...more] });
    await c.next("machine");
  };

  // Without canPickAccount, a launch, fork or resume with an account is refused; without one, it goes as before.
  await capabilities();
  await sessions();
  await refused([
    ["a", { type: "session.launch", cwd: "/home/rg", account: "u2" }],
    ["b", { type: "session.fork", sessionId: "s1", account: "u2" }],
    ["c", { type: "session.resume", sessionId: "p1", account: "u2" }],
  ]);
  c.send({ type: "session.launch", requestId: "d", machine, cwd: "/home/rg" });
  await d.next("session.launch");

  // With it, the account reaches gasho-daemon as it was asked, and the operations log names it by its e-mail address.
  await capabilities({ canPickAccount: true });
  c.send({ type: "session.launch", requestId: "e", machine, cwd: "/home/rg", account: "u2" });
  await d.next("session.launch");
  c.send({ type: "session.fork", requestId: "f", machine, sessionId: "s1", name: "copy", account: "home" });
  await d.next("session.fork");
  c.send({ type: "session.resume", requestId: "g", machine, sessionId: "p1", account: "u3" });
  await d.next("session.resume");

  // Codex's sessions need canPickCodexAccount: a launch of Codex, and a fork of a session of Codex.
  await refused([
    ["h", { type: "session.launch", cwd: "/home/rg", agent: "codex", account: "home" }],
    ["i", { type: "session.fork", sessionId: "x1", account: "home" }],
  ]);
  await capabilities({ canPickAccount: true, canPickCodexAccount: true });
  c.send({ type: "session.fork", requestId: "j", machine, sessionId: "x1", account: "home" });
  await d.next("session.fork");

  // Antigravity's sessions need canPickAntigravityAccount: a launch, and a fork of a session of Antigravity.
  await sessions({ sessionId: "g1", cwd: "/home/rg", status: "idle", agent: "antigravity" });
  await refused([
    ["k1", { type: "session.launch", cwd: "/home/rg", agent: "antigravity", account: "home" }],
    ["k2", { type: "session.fork", sessionId: "g1", account: "home" }],
  ]);
  await capabilities({ canPickAccount: true, canPickCodexAccount: true, canPickAntigravityAccount: true });
  c.send({ type: "session.launch", requestId: "k3", machine, cwd: "/home/rg", agent: "antigravity", account: "g2" });
  await d.next("session.launch");
  c.send({ type: "session.fork", requestId: "k4", machine, sessionId: "g1", account: "g2" });
  await d.next("session.fork");

  // A logout goes with force, and the sessions that keep one without it reach the browser.
  c.send({ type: "account.logout", requestId: "l", machine, agent: "claude", account: "u2", force: true });
  await d.next("account.logout");
  c.send({ type: "account.logout", requestId: "m", machine, agent: "claude", account: "u2" });
  const logout = await d.next("account.logout");
  d.send({ type: "command.result", requestId: logout.requestId, result: { ok: false, error: "使っています。", inUse: ["s1"] } });
  await resultOf(c, "m");
});

scenario("relay/accounts_api_test.go:53", "the key of an API connection added from a screen reaches the working server only", async (s) => {
  const { hub, machine, c, d, b } = await connected(s);
  const other = await s.client(hub, b, { name: "browser:other" });
  const key = "sk-fake-Zq7K3-api-key";
  const add = (requestId: string, more: object = {}) =>
    c.send({ type: "account.api.add", requestId, machine, name: "手元のモデル", url: "http://192.168.1.10:8080/v1", model: "qwen3-coder", key, ...more });

  // A gasho-daemon that does not say it can add one is not sent it.
  d.send({ type: "capabilities", canLaunch: true, canManageAccounts: true });
  await c.next("machine");
  add("a");
  await resultOf(c, "a");
  // One that is not as gasho-daemon account add-api takes is refused, without its key in the error.
  d.send({ type: "capabilities", canLaunch: true, canManageAccounts: true, canAddApiAccount: true });
  await c.next("machine");
  add("b", { url: "http://api.example.com/v1" });
  await resultOf(c, "b");
  add("c", { key: `${key} ${key}` });
  await resultOf(c, "c");

  // Relayed with what the protocol names; written in the operations log by its name and model, without its URL or key.
  add("d", { contextTokens: 32768, apiKey: "sk-other" });
  let relayed = await d.next("account.api.add");
  // An answer that tells the key back reaches the browser without it.
  d.send({ type: "command.result", requestId: relayed.requestId, result: { ok: false, error: `キー ${key} で接続できません。` } });
  await resultOf(c, "d");
  add("f");
  relayed = await d.next("account.api.add");
  d.send({ type: "command.result", requestId: relayed.requestId, result: { ok: true, account: "api-1", key } });
  await resultOf(c, "f");
  // The API connection added reaches the browsers with its name and model, whatever gasho-daemon sends.
  d.send({
    type: "capabilities", canLaunch: true, canManageAccounts: true, canAddApiAccount: true,
    accounts: { claude: { accounts: [
      { id: "home", status: "available", email: "a@example.com", default: true },
      { id: "api-1", status: "available", default: false, api: { name: "手元のモデル", model: "qwen3-coder", url: "http://192.168.1.10:8080/v1", key } },
    ] } },
  });
  await c.next("machine");
  await other.next((x) => x.type === "machine" && JSON.stringify(x).includes("api-1"));

  // Nowhere: hub.db and the log (what the browsers were sent is recorded, and compared).
  await s.settle();
  await hub.stop();
  s.fact("the operations log is kept", dbHolds(hub, "Gasho:account.api.add"));
  s.fact("the key and the URL are kept nowhere", {
    hubDb: dbHolds(hub, key) || dbHolds(hub, "192.168.1.10"),
    log: hub.log.includes(key),
  });
});

scenario("relay/accounts_api_test.go:165", "Antigravity's accounts reach only a gasho-daemon that handles them", async (s) => {
  const { machine, c, d } = await connected(s);
  const commands: [string, object][] = [
    ["a", { type: "account.login.start", agent: "antigravity" }],
    ["b", { type: "account.logout", agent: "antigravity", account: "g2" }],
    ["c", { type: "account.default.set", agent: "antigravity", account: "g2" }],
  ];

  // A gasho-daemon that handles Claude's and Codex's accounts only is not sent Antigravity's; Claude's still go.
  d.send({ type: "capabilities", canLaunch: true, canManageAccounts: true });
  await c.next("machine");
  for (const [rid, cmd] of commands) {
    c.send({ ...cmd, requestId: rid, machine });
    await resultOf(c, rid);
  }
  c.send({ type: "account.login.start", requestId: "x", machine, agent: "claude" });
  await d.next("account.login.start");

  // One that handles them: its accounts and its login reach the browsers, and its commands go to it.
  d.send({
    type: "capabilities", canLaunch: true, canManageAccounts: true, canManageAntigravityAccounts: true,
    accounts: { antigravity: { accounts: [
      { id: "home", status: "available", email: "g@example.com", default: true, token: "secret" },
      { id: "g2", status: "available", email: "h@example.com", default: false },
    ] } },
  });
  await c.next("machine");
  c.send({ type: "account.login.start", requestId: "s", machine, agent: "antigravity" });
  const start = await d.next("account.login.start");
  d.send({ type: "command.result", requestId: start.requestId, result: { ok: true, login: { loginId: "l1", url: "https://accounts.google.com/o/oauth2/auth?x=1", needsCode: true, startedAt: 5 } } });
  await resultOf(c, "s");
  c.send({ type: "account.default.set", requestId: "t", machine, agent: "antigravity", account: "g2" });
  await d.next("account.default.set");
  c.send({ type: "account.logout", requestId: "u", machine, agent: "antigravity", account: "g2" });
  await d.next("account.logout");
});
