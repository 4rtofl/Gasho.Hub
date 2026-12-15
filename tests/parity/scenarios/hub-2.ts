// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios from 4rtofl/Gasho.Legacy's apps/hub/test/hub.test.ts, lines 819 to the end (P in Gasho.Hub#4's list of
// scenes). The tests of validateCommand and agentsOf, functions of the TypeScript gasho-hub, are made into the messages
// that reach them: a command from a browser, the capabilities of a gasho-daemon. Where only what is not sent shows the
// outcome, the scenario sends and waits for the server to fall quiet (settle): what it sent meanwhile is recorded. Left
// out: 1204 and 1677 (R: unit tests of gasho-hub, go/), 1401 and 1437 (I: they need the updater of the Gasho server).
import { machineUpdate, result, serverResult, session, setup } from "../lib/fixtures.ts";
import { scenario } from "../lib/scenario.ts";

const quiet = { canLaunch: true, folders: [] };

scenario("hub.test.ts:819", "a worktree's name is kept by the Gasho server for every browser, from a browser or gasho-daemon, until it is taken away", async (s) => {
  const { hub, m, b } = await setup(s);
  const pc = await s.browser(hub, "PC");
  const a = await s.client(hub, b);
  const other = await s.client(hub, pc);
  const name = (requestId: string, path: string, n?: unknown, machine = m.id) =>
    a.send({ type: "worktree.name", requestId, machine, path, ...(n === undefined ? {} : { name: n }) });
  // Also while the working server is offline (it has connected once: one that never has is not among the machines yet).
  const first = await s.daemon(hub, m, { version: "0.37.0", name: "daemon-first" });
  // Closed once it has what its hello is sent, to the last (plugins): a close sent on the welcome may cut that short.
  await first.next("plugins");
  first.close();
  await machineUpdate(other, (x) => x.connected === false);
  name("r1", "/w/issue-254", "  #254 accordion ");
  await serverResult(a, "r1");
  await machineUpdate(other);
  const d = await s.daemon(hub, m, { version: "0.37.0" });
  d.send({ type: "worktree.name", requestId: "d1", path: "/w/issue-255", name: "#255 name" });
  await d.next("worktree.name.result");
  await machineUpdate(other, (x) => Object.keys((x.worktreeNames as object) ?? {}).length === 2);
  // Only spaces takes it away, as no name does: the branch shows again.
  name("r2", "/w/issue-254", "  ");
  await serverResult(a, "r2");
  d.send({ type: "worktree.name", requestId: "d2", path: "/w/issue-255" });
  await d.next("worktree.name.result");
  await machineUpdate(other, (x) => x.worktreeNames === undefined);
  name("r3", "relative", "x");
  await serverResult(a, "r3");
  name("r4", "/w/x", "x".repeat(61));
  await serverResult(a, "r4");
  name("r5", "/w/x", "x", "unknown");
  await serverResult(a, "r5");
  // Kept over a restart of the Gasho server.
  name("r6", "/w/issue-254", "#254 accordion");
  await serverResult(a, "r6");
  await hub.restart();
  await s.client(hub, b, { name: "after restart" });
});

scenario("hub.test.ts:861", "an agent Gasho does not know is refused", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m);
  const c = await s.client(hub, b);
  d.send({ type: "capabilities", ...quiet, agents: { codex: { status: "available", version: "0.170.0", canLaunch: true } } });
  await machineUpdate(c);
  c.send({ type: "session.launch", requestId: "gemini", machine: m.id, cwd: "/w", agent: "gemini" });
  await result(c, "gemini");
  c.send({ type: "session.launch", requestId: "codex", machine: m.id, cwd: "/w", agent: "codex" });
  await d.next("session.launch");
});

scenario("hub.test.ts:866", "what a gasho-daemon says about its agents is dropped when it is not what is expected", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m);
  const c = await s.client(hub, b);
  const told = [
    "codex",
    { codex: { status: "broken" } },
    { codex: null, other: { status: "available" } },
    { codex: { status: "available", version: "<b>1</b>", extra: "x" } },
    { codex: { status: "unknown", version: "0.171.0-alpha.2" } },
    { codex: { status: "available", canLaunch: true } },
    { codex: { status: "available", canLaunch: "yes" } },
    { claude: { status: "available", operations: ["model", "fork", "teleport", "model"] } },
    { codex: { status: "available", operations: [] } },
  ];
  for (const agents of told) {
    d.send({ type: "capabilities", ...quiet, agents });
    await machineUpdate(c);
  }
});

scenario("hub.test.ts:881", "a gasho-daemon that does not list its features gets no effort or ultracode switch, with a clear error", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const input = (requestId: string, x: Record<string, unknown>) =>
    c.send({ type: "session.input", requestId, machine: m.id, sessionId: "s1", text: "見て", ...x });
  const d = await s.daemon(hub, m, { version: "0.5.0", name: "daemon-0.5.0" });
  d.send({ type: "capabilities", ...quiet });
  await machineUpdate(c, (x) => x.canLaunch === true);
  input("old", { text: "考えて", effort: "high", ultracode: true });
  await result(c, "old");
  // What 0.5.0 could do still goes through.
  input("ok", { model: "opus" });
  await d.next("session.input");
  // Older ones only type the text; a version that is not one counts as the oldest.
  for (const version of ["0.4.0", "1.0.0", "x"]) {
    const older = await s.daemon(hub, m, { version, name: `daemon-${version}` });
    await machineUpdate(c, (x) => x.connected === true);
    input(`model ${version}`, { model: "opus", files: [{ name: "a.txt", data: "YQ==" }] });
    await s.settle(300);
    older.close();
    await older.closed;
    await machineUpdate(c, (x) => x.connected === false);
  }
});

scenario("hub.test.ts:904", "a session started elsewhere gets no notification; one not known yet still does", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "0.7.0" });
  d.send({ type: "sessions", sessions: [{ ...session, sessionId: "rc", managed: false }] });
  d.send({ type: "hook", event: { sessionId: "rc", event: "Stop", at: 1000 } });
  d.send({ type: "hook", event: { sessionId: "new", event: "Stop", at: 1001 } });
  await c.next("notification");
});

scenario("hub.test.ts:917", "a session already reported waiting gets no idle_prompt notification (#91)", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "0.21.0" });
  d.send({ type: "sessions", sessions: [session] });
  const hook = (event: string, at: number, extra: Record<string, unknown> = {}, sessionId = "s1") =>
    d.send({ type: "hook", event: { sessionId, event, at, ...extra } });
  const idle = { notificationType: "idle_prompt" };
  // A reply, then idle_prompt 60 s later: only the reply is notified.
  hook("UserPromptSubmit", 1000, { summary: "こんにちは" });
  hook("Stop", 2000);
  hook("Notification", 62_000, idle);
  // /compact or /context sends no hook, but makes Claude Code send idle_prompt again.
  hook("Notification", 200_000, idle);
  // A session that did something since is told again.
  hook("PreToolUse", 300_000, { toolName: "Bash" });
  hook("Notification", 360_000, idle);
  hook("Notification", 500_000, idle);
  // A failure ends a reply as a Stop does.
  hook("UserPromptSubmit", 600_000, { summary: "続けて" });
  hook("StopFailure", 601_000);
  hook("Notification", 661_000, idle);
  // Without a reply before it (a session Gasho has not heard from), idle_prompt is notified.
  hook("Notification", 700_000, idle, "s2");
  for (let i = 0; i < 4; i++) await c.next("notification");
});

scenario("hub.test.ts:953", "a turn Claude Code began by itself is notified only once the last notification has been read (#91)", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "0.21.0" });
  d.send({ type: "sessions", sessions: [session] });
  const hook = (event: string, at: number, extra: Record<string, unknown> = {}) =>
    d.send({ type: "hook", event: { sessionId: "s1", event, at, ...extra } });
  const task = { summary: "<task-notification> <task-id>b1</task-id>", automatic: true };
  hook("UserPromptSubmit", 1000, { summary: "裏でテストを流して" });
  hook("Stop", 2000, { summary: "started" });
  const first = await c.next("notification");
  // The background task ends while the first notification is unread: its turn is not notified.
  hook("UserPromptSubmit", 20_000, task);
  hook("Stop", 21_000, { summary: "finished" });
  hook("Notification", 81_000, { notificationType: "idle_prompt" });
  await c.next((x) => x.type === "event" && (x.event as { at?: number }).at === 81_000);
  // Once it is read, the next turn of its own is.
  c.send({ type: "notification.read", ids: [(first.notification as { id: string }).id] });
  await c.next("notification.read");
  hook("UserPromptSubmit", 100_000, task);
  hook("Stop", 101_000, { summary: "finished again" });
  await c.next("notification");
  // A turn of the user's own is always notified, read or not; so is one that fails.
  hook("UserPromptSubmit", 200_000, { summary: "次へ" });
  hook("Stop", 201_000, { summary: "next" });
  hook("UserPromptSubmit", 300_000, task);
  hook("StopFailure", 301_000, { summary: "overloaded" });
  await c.next("notification");
  await c.next("notification");
  // A `!` command runs a turn with no UserPromptSubmit: it is not taken for one of Claude Code's own.
  hook("UserPromptSubmit", 400_000, task);
  hook("Stop", 401_000);
  hook("Stop", 500_000, { summary: "after !ls" });
  await c.next("notification");
});

scenario("hub.test.ts:992", "what a browser asked a working server to do reaches the browsers at once (the home screen's latest operations)", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.8.0" });
  const c = await s.client(hub, b);
  c.send({ type: "session.input", requestId: "x", machine: m.id, sessionId: "s1", text: "テストを流して" });
  await d.next("session.input");
  await c.next("event");
});

scenario("hub.test.ts:1003", "renaming, forking and removing go to a gasho-daemon 0.9.0 or later; older ones are refused with a clear error", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const old = await s.daemon(hub, m, { version: "0.8.0", name: "daemon-0.8.0" });
  c.send({ type: "session.rename", requestId: "r0", machine: m.id, sessionId: "s1", name: "新しい名前" });
  await result(c, "r0");
  const d = await s.daemon(hub, m, { version: "0.9.0", name: "daemon-0.9.0" });
  await old.closed;
  d.send({ type: "sessions", sessions: [{ ...session, name: "Bobert-gasho" }] });
  await machineUpdate(c, (x) => (x.sessions as unknown[]).length === 1);
  c.send({ type: "session.rename", requestId: "r1", machine: m.id, sessionId: "s1", name: "  新しい名前 " });
  await d.next("session.rename");
  c.send({ type: "session.fork", requestId: "f1", machine: m.id, sessionId: "s1" });
  const fork = await d.next("session.fork");
  d.send({ type: "command.result", requestId: fork.requestId, result: { ok: true, sessionId: "s2" } });
  await result(c, "f1");
  c.send({ type: "session.remove", requestId: "x1", machine: m.id, sessionId: "s1" });
  await d.next("session.remove");
  // A plugin that removes a session is named in the operations log.
  c.send({ type: "session.remove", requestId: "x2", machine: m.id, sessionId: "s1", via: "github-review" });
  await d.next("session.remove");
});

scenario("hub.test.ts:1042", "a session's name must be one line of 1 to 60 characters; a fork may leave it out", async (s) => {
  const { hub, m, b } = await setup(s);
  await s.daemon(hub, m);
  const c = await s.client(hub, b);
  const send = (requestId: string, x: Record<string, unknown>) => c.send({ machine: m.id, sessionId: "s1", requestId, ...x });
  for (const [i, name] of ["調査", `  ${"x".repeat(60)}  `, "   ", "x".repeat(61), "一行目\n/model opus", 42].entries()) {
    send(`rename ${i}`, { type: "session.rename", name });
  }
  send("fork", { type: "session.fork" });
  send("fork bell", { type: "session.fork", name: "\u0007" });
  send("remove empty", { type: "session.remove", sessionId: "" });
  send("remove 7", { type: "session.remove", sessionId: 7 });
  send("remove via", { type: "session.remove", via: "github-review" });
  send("remove bad via", { type: "session.remove", via: "Not A Plugin" });
  await s.settle(500);
});

scenario("hub.test.ts:1058", "a folder to make and a repository to clone are checked before they reach the working server", async (s) => {
  const { hub, m, b } = await setup(s);
  await s.daemon(hub, m);
  const c = await s.client(hub, b);
  const cases: Record<string, unknown>[] = [
    { type: "folder.create", parent: "/home/rg/repos", name: "ws" },
    { type: "folder.create", parent: "repos", name: "ws" },
    { type: "folder.create", parent: "/home/rg", name: "" },
    { type: "folder.create", parent: "/home/rg", name: " ws" },
    ...["..", "a/b", "-x", "a\nb"].map((name) => ({ type: "folder.create", parent: "/home/rg", name })),
    { type: "folder.create", parent: "/home/rg", name: "x".repeat(256) },
    { type: "repo.clone", parent: "/home/rg/repos", repo: "https://github.com/cli/cli.git", name: "gh" },
    { type: "repo.clone", parent: "/home/rg/repos", repo: "cli/cli" },
    { type: "repo.clone", parent: "/home/rg/repos", repo: " " },
    { type: "repo.clone", parent: "/home/rg/repos", repo: "--upload-pack=x" },
    { type: "repo.clone", parent: "/home/rg/repos", repo: "cli/cli extra" },
    { type: "repo.clone", parent: "/home/rg/repos", repo: "cli/cli", name: "../x" },
    { type: "repo.clone", parent: "~/repos", repo: "cli/cli" },
    { type: "session.launch", cwd: "/home/rg/repos/cli", trust: true },
    { type: "session.launch", cwd: "/home/rg/repos/cli", trust: "yes" },
  ];
  for (const [i, x] of cases.entries()) c.send({ requestId: `c${i}`, machine: m.id, ...x });
  await s.settle(500);
});

scenario("hub.test.ts:1077", "making folders, cloning and trusting go to a gasho-daemon 0.10.0 or later, and are recorded", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const old = await s.daemon(hub, m, { version: "0.9.0", name: "daemon-0.9.0" });
  c.send({ type: "folder.create", requestId: "f0", machine: m.id, parent: "/home/rg/repos", name: "ws" });
  await result(c, "f0");
  c.send({ type: "session.launch", requestId: "l0", machine: m.id, cwd: "/home/rg/repos/ws", trust: true });
  await result(c, "l0");
  // A launch that does not ask to trust still goes to an older daemon.
  c.send({ type: "session.launch", requestId: "l1", machine: m.id, cwd: "/home/rg/repos/zen" });
  await old.next("session.launch");

  const d = await s.daemon(hub, m, { version: "0.10.0", name: "daemon-0.10.0" });
  await old.closed;
  c.send({ type: "folder.create", requestId: "f1", machine: m.id, parent: "/home/rg/repos", name: "ws" });
  const mk = await d.next("folder.create");
  d.send({ type: "command.result", requestId: mk.requestId, result: { ok: true, path: "/home/rg/repos/ws" } });
  await result(c, "f1");
  c.send({ type: "repo.clone", requestId: "c1", machine: m.id, parent: "/home/rg/repos/ws", repo: "cli/cli" });
  await d.next("repo.clone");
  // A launch that stopped at Claude Code's question comes back with what Claude Code pointed out.
  c.send({ type: "session.launch", requestId: "l2", machine: m.id, cwd: "/home/rg/repos/ws/cli" });
  const asked = await d.next("session.launch");
  const stopped = { ok: false, error: "このフォルダーは、まだ Claude Code に信頼されていません。", needsTrust: true, trustWarnings: ["⚠ This folder …"] };
  d.send({ type: "command.result", requestId: asked.requestId, result: stopped });
  await result(c, "l2");
  c.send({ type: "session.launch", requestId: "l3", machine: m.id, cwd: "/home/rg/repos/ws/cli", trust: true });
  await d.next("session.launch");
});

scenario("hub.test.ts:1129", "registering a repository goes to a gasho-daemon that sends its repositories, which reach browsers; older ones are refused", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const old = await s.daemon(hub, m, { version: "0.14.0", name: "daemon-0.14.0" });
  c.send({ type: "repo.register", requestId: "r0", machine: m.id, path: "/home/rg/repos/app" });
  await result(c, "r0");
  c.send({ type: "repo.register", requestId: "r1", machine: m.id, path: "app" });
  await result(c, "r1");
  const d = await s.daemon(hub, m, { version: "0.15.0", name: "daemon-0.15.0" });
  await old.closed;
  const repos = [{ path: "/home/rg/repos/app", worktrees: [{ path: "/home/rg/repos/app", branch: "main" }, { path: "/home/rg/repos/app-x" }] }];
  d.send({ type: "repos", repos });
  await machineUpdate(c, (x) => Array.isArray(x.repos));
  c.send({ type: "repo.unregister", requestId: "r2", machine: m.id, path: "/home/rg/repos/app" });
  await d.next("repo.unregister");
});

scenario("hub.test.ts:1156", "ending sessions opened outside Gasho goes to a gasho-daemon that can, and the record keeps their names", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "0.16.0" });
  const outside = (sessionId: string, name: string) => ({ sessionId, cwd: "/w", name, status: "idle", rcMode: "none", prLinks: [] });
  d.send({ type: "sessions", sessions: [outside("o1", "orca-a"), outside("o2", "orca-b")] });
  await machineUpdate(c, (x) => (x.sessions as unknown[]).length === 2);
  c.send({ type: "session.end", requestId: "r0", machine: m.id, sessionIds: ["o1", "o2"] });
  await result(c, "r0");
  d.send({ type: "capabilities", ...quiet, canResume: true, canEnd: true });
  await machineUpdate(c, (x) => x.canEnd === true);
  c.send({ type: "session.end", requestId: "r1", machine: m.id, sessionIds: [] });
  await result(c, "r1");
  c.send({ type: "session.end", requestId: "r2", machine: m.id, sessionIds: ["o1", "o2"] });
  await d.next("session.end");
});

scenario("hub.test.ts:1182", "a session's skills are asked of a gasho-daemon that lists them, and are not recorded", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "0.19.0" });
  c.send({ type: "session.skills", requestId: "r0", machine: m.id, sessionId: "s1" });
  await result(c, "r0");
  d.send({ type: "capabilities", ...quiet, canListSkills: true });
  await machineUpdate(c, (x) => x.canListSkills === true);
  // "Even while an update holds commands" needs the updater: an I test.
  c.send({ type: "session.skills", requestId: "r1", machine: m.id, sessionId: "s1" });
  const asked = await d.next("session.skills");
  d.send({ type: "command.result", requestId: asked.requestId, result: { ok: true, skills: [{ name: "impl-review", description: "セルフレビューする" }] } });
  await result(c, "r1");
});

scenario("hub.test.ts:1226", "answers to Claude's questions and plans go to the working server, are recorded as such, and need the answers", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "0.11.0" });
  const question = {
    id: "q1",
    toolName: "AskUserQuestion",
    input: "{}",
    summary: "Which color do you like?",
    at: 1,
    questions: [
      { question: "Which color do you like?", header: "Color", options: [{ label: "Red" }, { label: "Blue" }] },
      { question: "Which fruits?", options: [{ label: "Apple" }, { label: "Cherry" }], multiSelect: true },
    ],
  };
  const plan = { id: "p1", toolName: "ExitPlanMode", input: "{}", summary: "Plan: hello", at: 2, plan: "# Plan: hello" };
  // As a gasho-daemon too old for either sends them: no questions, no plan.
  const oldQuestion = { id: "q0", toolName: "AskUserQuestion", input: '{"questions":[]}', summary: '{"questions":[]}', at: 3 };
  const oldPlan = { id: "p0", toolName: "ExitPlanMode", input: "{}", summary: "{}", at: 4 };
  d.send({ type: "sessions", sessions: [{ ...session, status: "waiting", permissionRequests: [question, plan, oldQuestion, oldPlan] }] });
  await machineUpdate(c, (x) => (x.sessions as unknown[]).length === 1);
  const answer = (requestId: string, permissionId: string, rest: Record<string, unknown>) =>
    c.send({ type: "permission.answer", requestId, machine: m.id, sessionId: "s1", permissionId, decision: "allow", ...rest });
  // "allow" alone would spend the request and leave Claude Code's dialog open.
  answer("a0", "q1", {});
  await result(c, "a0");
  answer("a1", "q0", { answers: [{ picked: [0] }] });
  await result(c, "a1");
  answer("a2", "p0", { mode: "auto" });
  await result(c, "a2");
  // Denying still reaches the working server: Claude stops.
  answer("a3", "q0", { decision: "deny" });
  await d.next("permission.answer");
  answer("a4", "q1", { answers: [{ picked: [1] }, { picked: [0, 1], text: " and plums " }] });
  await d.next("permission.answer");
  answer("a5", "p1", { mode: "auto" });
  await d.next("permission.answer");
  answer("a6", "p1", { decision: "deny", message: "ファイル名は farewell.txt に" });
  await d.next("permission.answer");
});

scenario("hub.test.ts:1283", "a shell command (an input that starts with \"!\") needs a command and cannot carry files", async (s) => {
  const { hub, m, b } = await setup(s);
  await s.daemon(hub, m);
  const c = await s.client(hub, b);
  const file = [{ name: "a.txt", data: "YQ==" }];
  const cases: [string, typeof file?][] = [["!ls -la"], ["!npm test 2>&1 | tail -20"], ["!"], ["  !   "], ["!cat", file], ["これを見て!"], ["見て", file]];
  for (const [i, [text, files]] of cases.entries()) {
    c.send({ type: "session.input", requestId: `i${i}`, machine: m.id, sessionId: "s1", text, ...(files ? { files } : {}) });
  }
  await s.settle(500);
});

scenario("hub.test.ts:1296", "a folder and a file of a session go to a gasho-daemon 0.11.0 or later, and back to the browser that asked", async (s) => {
  const { hub, m, b } = await setup(s);
  const asking = await s.client(hub, b, { name: "asking" });
  const other = await s.client(hub, b, { name: "other", ignore: ["machine", "event"] });
  const old = await s.daemon(hub, m, { version: "0.10.0", name: "daemon-0.10.0" });
  asking.send({ type: "dir.get", machine: m.id, sessionId: "s1", path: "" });
  await asking.next("dir");

  const d = await s.daemon(hub, m, { version: "0.11.0", name: "daemon-0.11.0" });
  await old.closed;
  asking.send({ type: "dir.get", machine: m.id, sessionId: "s1", path: "src" });
  const askedDir = await d.next("dir.get");
  // An answer of the other kind is not taken for it.
  d.send({ type: "file", requestId: askedDir.requestId, sessionId: "s1", path: "src", error: "x" });
  const dir = { path: "src", entries: [{ name: "app.ts", kind: "file", size: 10, mtime: 1 }], truncated: false };
  d.send({ type: "dir", requestId: askedDir.requestId, sessionId: "s1", path: "src", dir });
  await asking.next("dir");
  asking.send({ type: "file.get", machine: m.id, sessionId: "s1", path: "src/app.ts" });
  const askedFile = await d.next("file.get");
  const file = { path: "src/app.ts", size: 10, mtime: 1, hash: "a".repeat(64), text: "const a=1;", writable: true };
  d.send({ type: "file", requestId: askedFile.requestId, sessionId: "s1", path: "src/app.ts", file });
  await asking.next("file");

  // Paths that leave the folder never reach the working server; a file needs a path.
  for (const path of ["../x", "/etc/passwd", "a//b", "a/./b", "a\0b"]) {
    asking.send({ type: "dir.get", machine: m.id, sessionId: "s1", path });
    await asking.next("dir");
  }
  asking.send({ type: "file.get", machine: m.id, sessionId: "s1", path: "" });
  await asking.next("file");

  // Waiting requests fail when the working server goes away.
  asking.send({ type: "file.get", machine: m.id, sessionId: "s1", path: "README.md" });
  await d.next("file.get");
  d.close();
  await asking.next("file");
  await machineUpdate(asking, (x) => x.connected === false);
  asking.send({ type: "dir.get", machine: m.id, sessionId: "s1", path: "" });
  await asking.next("dir");
});

scenario("hub.test.ts:1352", "writing a file is checked, goes to a gasho-daemon 0.11.0 or later, and the audit log keeps its path and size, never its text", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const ok = { type: "file.write", machine: m.id, sessionId: "s1", path: "notes/a.md", content: "メモ" };
  const old = await s.daemon(hub, m, { version: "0.10.0", name: "daemon-0.10.0" });
  c.send({ ...ok, requestId: "w0" });
  await result(c, "w0");

  const d = await s.daemon(hub, m, { version: "0.11.0", name: "daemon-0.11.0" });
  await old.closed;
  const secret = "これは秘密の本文";
  c.send({ ...ok, content: secret, create: true, requestId: "w1" });
  const made = await d.next("file.write");
  const written = { hash: "b".repeat(64), size: 24, mtime: 5 };
  d.send({ type: "command.result", requestId: made.requestId, result: { ok: true, written } });
  await result(c, "w1");
  c.send({ ...ok, content: "新しい本文", baseHash: written.hash, requestId: "w2" });
  const save = await d.next("file.write");
  d.send({ type: "command.result", requestId: save.requestId, result: { ok: false, error: "このファイルは、開いたあとで変更されています。", conflict: true } });
  await result(c, "w2");

  // What is checked before it reaches the working server.
  const MAX_WRITE_BYTES = 1024 * 1024;
  const cases: Record<string, unknown>[] = [
    { content: "", create: true },
    { baseHash: "0123456789abcdef".repeat(4) },
    { path: "" },
    { path: "../a.md" },
    { path: "/home/rg/a.md" },
    { content: 3 },
    { content: "あ".repeat(Math.floor(MAX_WRITE_BYTES / 3) + 1) },
    { baseHash: "abc" },
    { create: "yes" },
  ];
  for (const [i, x] of cases.entries()) c.send({ ...ok, ...x, requestId: `v${i}` });
  await s.settle(500);
});

scenario("hub.test.ts:1483", "removing a worktree goes to a gasho-daemon that can, checked, and the record keeps its sessions' names", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "0.19.0" });
  const one = (sessionId: string, cwd: string, name: string) => ({ sessionId, cwd, name, status: "idle", rcMode: "none", prLinks: [] });
  d.send({ type: "sessions", sessions: [one("s1", "/r/app-x", "fix"), one("s2", "/r/app-x/web", "web"), one("s3", "/r/app-xy", "other")] });
  await machineUpdate(c, (x) => (x.sessions as unknown[]).length === 3);
  const cmd = { type: "worktree.remove", machine: m.id, path: "/r/app-x", branch: "feat/x" };
  c.send({ ...cmd, requestId: "r0" });
  await result(c, "r0");
  d.send({ type: "capabilities", ...quiet, canRemoveWorktree: true });
  await machineUpdate(c, (x) => x.canRemoveWorktree === true);
  for (const [i, wrong] of [{ path: "app-x" }, { branch: "-D" }, { branch: "a b" }, { force: "yes" }, { pushed: ["xyz"] }, { pushed: "abcdef0" }, { via: "Bad" }].entries()) {
    c.send({ ...cmd, ...wrong, requestId: `w${i}` });
    await result(c, `w${i}`);
  }
  c.send({ ...cmd, force: true, pushed: ["abcdef0"], via: "github-almighty", requestId: "r1" });
  const sent = await d.next("worktree.remove");
  d.send({ type: "command.result", requestId: sent.requestId, result: { ok: false, error: "x", changes: { uncommitted: 1, unpushed: 2 } } });
  await result(c, "r1");
});

scenario("hub.test.ts:1516", "a working server's memory reaches the browsers, is kept for those that connect later, and is never saved", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.25.0" });
  const c = await s.client(hub, b);
  d.send({ type: "memory", memory: { total: 16, used: 4 } });
  await c.next("machine.memory");
  await s.client(hub, b, { name: "later" });
  // Never saved: not there after a restart.
  await hub.restart();
  await s.client(hub, b, { name: "after restart" });
});

scenario("hub.test.ts:1542", "a working server's memory is forgotten when it goes offline, cannot read it, or tells something wrong", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.25.0" });
  const c = await s.client(hub, b);
  const memory = { total: 16, used: 4 };
  let n = 0;
  const later = () => s.client(hub, b, { name: `later-${++n}` });
  d.send({ type: "memory", memory });
  await c.next("machine.memory");
  d.send({ type: "memory" });
  await c.next("machine.memory");
  await later();
  d.send({ type: "memory", memory });
  await c.next("machine.memory");
  d.send({ type: "memory", memory: { total: 0, used: 0 } });
  await s.settle(300);
  await later();
  d.send({ type: "memory", memory });
  await c.next("machine.memory");
  d.close();
  await c.next("machine.memory");
  // The machine.memory above may be that of the memory sent before the close (that of the memory it could not read was
  // not waited for): the close is heard once the machine is told offline.
  await c.next((x) => x.type === "machine" && (x.machine as { connected?: boolean }).connected === false);
  await later();
});

scenario("hub.test.ts:1572", "a working server's plan usage is read when a browser asks and what is known is too old, and told to every browser", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.37.0" });
  const c = await s.client(hub, b);
  const get = (maxAgeMs: number) => c.send({ type: "usage.get", machine: m.id, maxAgeMs });
  // A gasho-daemon that does not say it reads them is not asked.
  get(300_000);
  await s.settle(300);
  d.send({ type: "capabilities", ...quiet, canReadUsage: true });
  await machineUpdate(c, (x) => x.canReadUsage === true);
  get(300_000);
  await d.next("usage.get");
  await c.next("machine.usage");
  // Asked once while a read is under way.
  get(0);
  await s.settle(300);
  const usage = { at: Date.now(), available: true, sevenDay: { percent: 41, resetsAt: Date.now() + 1000 }, models: [{ name: "Fable", percent: 12 }] };
  d.send({ type: "usage", usage });
  await c.next("machine.usage");
  // Young enough: not read again.
  get(60_000);
  await s.settle(300);
  get(0);
  await d.next("usage.get");
  // A failure keeps what was read; something malformed counts as one.
  d.send({ type: "usage", usage: { ...usage, models: "x" }, error: "読めませんでした。" });
  await c.next("machine.usage");
  // Kept while offline, for browsers that connect later too.
  d.close();
  await machineUpdate(c, (x) => x.connected === false);
  await s.client(hub, b, { name: "later" });
});

scenario("hub.test.ts:1614", "a read of the plan usage that the working server leaves unanswered is over when it goes offline", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.37.0" });
  const c = await s.client(hub, b);
  d.send({ type: "capabilities", ...quiet, canReadUsage: true });
  await machineUpdate(c, (x) => x.canReadUsage === true);
  c.send({ type: "usage.get", machine: m.id, maxAgeMs: 300_000 });
  await d.next("usage.get");
  await c.next("machine.usage");
  d.close();
  await c.next("machine.usage");
});

scenario("hub.test.ts:1626", "a gasho-daemon that does not tell its memory replaces one that did without leaving the old value", async (s) => {
  const { hub, m, b } = await setup(s);
  const watcher = await s.client(hub, b, { name: "watcher" });
  const newer = await s.daemon(hub, m, { version: "0.25.0", name: "daemon-0.25.0" });
  newer.send({ type: "memory", memory: { total: 16, used: 4 } });
  await watcher.next("machine.memory");
  await s.daemon(hub, m, { version: "0.24.0", name: "daemon-0.24.0" });
  await newer.closed;
  await s.client(hub, b, { name: "later" });
});

/** Today in Japan, as gasho-daemon counts its days. */
const today = () => new Date(Date.now() + 9 * 3600_000).toISOString().slice(0, 10);

scenario("hub.test.ts:1639", "the tokens per day are kept per working server and day, and a day told again replaces its total", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.30.0" });
  const c = await s.client(hub, b);
  const day = today();
  s.secret(day, "<today>");
  d.send({ type: "token.days", days: [[day, 100]] });
  d.send({ type: "token.days", days: [[day, 100]] });
  d.send({ type: "token.days", days: [[day, 120]] });
  await c.next((x) => x.type === "token.days.update" && JSON.stringify(x.days) === JSON.stringify([[day, 120]]));
  // Still there while the working server is offline, and after a restart.
  d.close();
  await machineUpdate(c, (x) => x.connected === false);
  c.send({ type: "token.days.get" });
  await c.next("token.days");
  await hub.restart();
  const again = await s.client(hub, b, { name: "after restart" });
  again.send({ type: "token.days.get" });
  await again.next("token.days");
});

scenario("hub.test.ts:1661", "what cannot be a day is not kept, and a working server with no use yet counts as telling its days", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  c.send({ type: "token.days.get" });
  await c.next("token.days");
  const d = await s.daemon(hub, m, { version: "0.30.0" });
  d.send({ type: "token.days", days: [["2026-13", 5], ["2026-11-18", -1], ["2026-11-18", 1.5]] });
  await s.settle(300);
  c.send({ type: "token.days.get" });
  await c.next("token.days");
});

scenario("hub.test.ts:1686", "a working server is told the default model and effort level, for its own launches", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "0.38.1", name: "daemon-1" });
  await s.settle(300);
  c.send({ type: "defaultModel.set", requestId: "r1", model: "opus" });
  await d.next("launch.defaults");
  c.send({ type: "defaultEffort.set", requestId: "r2", effort: "high" });
  await d.next("launch.defaults");
  // Told again on each connection, which gasho-daemon starts without them.
  const again = await s.daemon(hub, m, { version: "0.38.1", name: "daemon-2" });
  await again.next("launch.defaults");
  // Back to Claude Code's own defaults.
  c.send({ type: "defaultModel.set", requestId: "r3", model: "default" });
  await again.next("launch.defaults");
  c.send({ type: "defaultEffort.set", requestId: "r4" });
  await again.next("launch.defaults");
});
