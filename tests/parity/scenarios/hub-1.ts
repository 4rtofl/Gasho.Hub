// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios from 4rtofl/Gasho.Legacy's apps/hub/test/hub.test.ts, lines 53 to 747 (P in Gasho.Hub#4's list of scenes).
// That file drives the Hub class in its process; these drive a running Gasho server from outside, with the same
// messages. What it did with the store or the Hub directly is done the way a person does it: HTTP (/api/devices), the
// command line (revoke), or starting the server again.
import { machineUpdate, result, serverResult, session, setup, within } from "../lib/fixtures.ts";
import { scenario } from "../lib/scenario.ts";

scenario("hub.test.ts:53", "a daemon with a wrong token, or with a browser's id, is closed", async (s) => {
  const { hub, m, b } = await setup(s);
  const other = await s.browser(hub, "x");
  const d1 = await s.peer("daemon:wrong-token", `${hub.wsUrl}/ws/daemon`);
  d1.send({ type: "hello", machineId: m.id, token: "wrong", daemonVersion: "0.1.0" });
  await d1.closed;
  const d2 = await s.peer("daemon:browser-id", `${hub.wsUrl}/ws/daemon`);
  d2.send({ type: "hello", machineId: b.id, token: other.cookie.split(".")[1], daemonVersion: "0.1.0" });
  await d2.closed;
});

scenario("hub.test.ts:65", "sessions and hooks reach the browser, and Stop becomes a notification", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "0.1.0" });
  d.send({ type: "sessions", sessions: [session] });
  d.send({ type: "hook", event: { sessionId: "s1", event: "Stop", at: 1000, summary: "終わりました" } });
  await c.next("notification");
  d.close();
  await machineUpdate(c, (x) => x.connected === false);
});

scenario("hub.test.ts:95", "the snapshot sends the operations apart from the hooks of tools, which outnumber them", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.2.0" });
  const asking = await s.client(hub, b, { name: "asking" });
  asking.send({ type: "session.input", requestId: "a", machine: m.id, sessionId: "s1", text: "直して" });
  await d.next("session.input");
  for (let i = 0; i < 300; i++) {
    d.send({ type: "hook", event: { sessionId: "s1", event: i % 2 ? "PostToolUse" : "PreToolUse", at: Date.now(), toolName: "Bash" } });
  }
  // All 300 have reached the Gasho server once the browser has them.
  for (let i = 0; i < 300; i++) await asking.next((x) => x.type === "event" && (x.event as { event: string }).event.endsWith("ToolUse"));
  await s.client(hub, b, { name: "later" });
  // Which operations of the last 48 hours are sent (the latest 20 when fewer) depends on the clock: an R test.
});

scenario("hub.test.ts:128", "transcript.get is relayed to the daemon and the page goes back to the asking browser", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.1.0" });
  const asking = await s.client(hub, b, { name: "asking" });
  await s.client(hub, b, { name: "other" });
  asking.send({ type: "transcript.get", machine: m.id, sessionId: "s1", limit: 50 });
  const req = await d.next("transcript.get");
  d.send({ type: "transcript.page", requestId: req.requestId, sessionId: "s1", entries: [{ uuid: "u1", role: "user", blocks: [{ type: "text", text: "hi" }] }], start: 0, total: 1 });
  await asking.next("transcript.page");
});

scenario("hub.test.ts:154", "transcript.get with a start or a count that is not a whole number is refused, not relayed", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.1.0" });
  const c = await s.client(hub, b);
  // NaN goes over the wire as null.
  const bad = [{ limit: 2.5 }, { limit: "80" }, { limit: null }, { before: 10.5, limit: 80 }, { before: "10", limit: 80 }, { before: -1, limit: 80 }, { before: null, limit: 80 }];
  for (const x of bad) {
    c.send({ type: "transcript.get", machine: m.id, sessionId: "s1", ...x });
    await c.next("transcript.page");
  }
  // Whole numbers go on as before: the count within 1 to 500.
  c.send({ type: "transcript.get", machine: m.id, sessionId: "s1", before: 160, limit: 80 });
  await d.next("transcript.get");
  c.send({ type: "transcript.get", machine: m.id, sessionId: "s1", limit: 1000 });
  await d.next("transcript.get");
  c.send({ type: "transcript.get", machine: m.id, sessionId: "s1", before: 0, limit: 0 });
  await d.next("transcript.get");
});

scenario("hub.test.ts:191", "transcript.get for an offline machine answers with an error", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  c.send({ type: "transcript.get", machine: m.id, sessionId: "s1", limit: 50 });
  await c.next("transcript.page");
});

scenario("hub.test.ts:201", "revoking a machine disconnects it, fails the commands under way on it, and removes it from browsers", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.1.0" });
  const c = await s.client(hub, b);
  c.send({ type: "session.input", requestId: "a", machine: m.id, sessionId: "s1", text: "テスト" });
  await d.next("session.input");
  c.send({ type: "git.graph.get", machine: m.id, sessionId: "s1" });
  await d.next("git.graph.get");
  const json = { cookie: b.cookie, "content-type": "application/json" };
  await s.http(hub, "DELETE", `/api/devices/${m.id}`, { headers: json });
  await d.closed;
  await c.next("machine.removed");
  await s.http(hub, "DELETE", `/api/devices/${m.id}`, { headers: json });
});

scenario("hub.test.ts:227", "renaming a machine is broadcast", async (s) => {
  const { hub, m, b } = await setup(s);
  await s.daemon(hub, m, { version: "0.1.0" });
  const c = await s.client(hub, b);
  await s.http(hub, "PATCH", `/api/devices/${m.id}`, { headers: { cookie: b.cookie }, body: { name: "Ubuntu Server" } });
  await machineUpdate(c, (x) => x.name === "Ubuntu Server");
});

scenario("hub.test.ts:237", "browsers revoked from the command line are disconnected by checkRevocations", async (s) => {
  const { hub, b } = await setup(s);
  const c = await s.client(hub, b);
  s.cli(hub, ["revoke", b.id]);
  // Checked with the heartbeat, every 30 s.
  await within(c.closed, 40_000, "close");
}, { timeout: 90_000 });

scenario("hub.test.ts:246", "an offline machine revoked from the command line is taken off browsers by checkRevocations", async (s) => {
  const { hub, m, b } = await setup(s);
  // A working server that has connected once and is offline now.
  const d = await s.daemon(hub, m, { version: "0.1.0" });
  // Closed once it has what its hello is sent, to the last (plugins): a close sent on the welcome may cut that short.
  await d.next("plugins");
  d.close();
  await d.closed;
  const c = await s.client(hub, b);
  s.cli(hub, ["revoke", m.id]);
  await c.next("machine.removed", 40_000);
  await s.client(hub, b, { name: "later" });
}, { timeout: 90_000 });

scenario("hub.test.ts:262", "machines are restored from the store as disconnected; revoked ones are not", async (s) => {
  const { hub, m, b } = await setup(s);
  const gone = await s.machine(hub, "old-mac");
  const d = await s.daemon(hub, m, { version: "0.1.0" });
  const watcher = await s.client(hub, b, { name: "watcher" });
  d.send({ type: "sessions", sessions: [session] });
  await machineUpdate(watcher, (x) => (x.sessions as unknown[]).length === 1);
  s.cli(hub, ["revoke", gone.id]);
  await hub.restart();
  await s.client(hub, b, { name: "after restart" });
});

scenario("hub.test.ts:280", "messages of the wrong shape are left and change nothing; a hello of the wrong shape is refused (#97)", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  for (const [i, hello] of [{ type: "hello" }, { type: "hello", machineId: m.id, token: 1 }].entries()) {
    const bad = await s.peer(`daemon:bad-hello-${i}`, `${hub.wsUrl}/ws/daemon`);
    bad.send(hello);
    await bad.closed;
  }
  const d = await s.peer("daemon", `${hub.wsUrl}/ws/daemon`);
  d.send({ type: "hello", machineId: m.id, token: m.token, daemonVersion: {} });
  await d.next("welcome");
  d.send({ type: "sessions", sessions: [session] });
  await machineUpdate(c, (x) => (x.sessions as unknown[]).length === 1);
  d.send({ type: "sessions" });
  d.send({ type: "sessions", sessions: [null] });
  d.send({ type: "hook" });
  d.send({ type: "hook", event: { sessionId: "s1", event: "Stop" } });
  c.send({ type: "notification.read" });
  c.send({ type: "notification.read", ids: [{}] });
  await s.settle(500);
  // What a new browser is sent: the sessions as they were, no version, no events.
  await s.client(hub, b, { name: "later" });
});

scenario("hub.test.ts:321", "what a plugin says of a Stop replaces Gasho's notification, and is not dropped in a turn of its own (API 1.15)", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m);
  const notified = () => c.next("notification");
  // What a plugin says, cut to what shows; an empty title leaves Gasho's own.
  d.send({ type: "hook", event: { sessionId: "s2", event: "Stop", at: 1, summary: "会話の中身", notification: { plugin: "github-review", title: " #5 のレビューが終わりました ", body: "o/r" } } });
  await notified();
  d.send({ type: "hook", event: { sessionId: "s3", event: "Stop", at: 1, summary: "会話の中身", notification: { plugin: "p", title: "  " } } });
  await notified();
  // A turn Claude Code began by itself: told once, not again while unread, but a plugin's word still is.
  d.send({ type: "hook", event: { sessionId: "s1", event: "UserPromptSubmit", at: 1, automatic: true } });
  d.send({ type: "hook", event: { sessionId: "s1", event: "Stop", at: 2 } });
  await notified();
  d.send({ type: "hook", event: { sessionId: "s1", event: "UserPromptSubmit", at: 3, automatic: true } });
  d.send({ type: "hook", event: { sessionId: "s1", event: "Stop", at: 4 } });
  d.send({ type: "hook", event: { sessionId: "s1", event: "UserPromptSubmit", at: 5, automatic: true } });
  d.send({ type: "hook", event: { sessionId: "s1", event: "Stop", at: 6, summary: "会話の中身", notification: { plugin: "github-review", title: "#5 のレビューが終わりました", body: "o/r" } } });
  await notified();
});

scenario("hub.test.ts:342", "what a plugin says of a Stop is kept and shown only as long as a notification holds it", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "0.1.0" });
  d.send({ type: "sessions", sessions: [session] });
  const shown = () => c.next((x) => x.type === "event");
  d.send({ type: "hook", event: { sessionId: "s1", event: "Stop", at: 1, notification: { plugin: "p".repeat(100), title: "長".repeat(1000), body: "本".repeat(1000) } } });
  await shown();
  // What cannot be shown is not kept.
  d.send({ type: "hook", event: { sessionId: "s1", event: "Stop", at: 2, notification: { plugin: "p", title: " ".repeat(1000), body: "本".repeat(1000) } } });
  await shown();
  d.send({ type: "hook", event: { sessionId: "s1", event: "PreToolUse", at: 3, notification: "長".repeat(1000) } });
  await shown();
  // As a browser that connects later is sent them.
  await s.client(hub, b, { name: "later" });
});

scenario("hub.test.ts:365", "a permission prompt for Claude's question or plan is notified as such", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m);
  const waiting = (sessionId: string, r: Record<string, unknown>) => ({
    ...session,
    sessionId,
    permissionRequests: [{ id: "b", toolName: "Bash", input: "{}", at: 0 }, { id: "r", input: "{}", at: 1, ...r }],
  });
  const cases: [string, Record<string, unknown>][] = [
    ["q", { toolName: "AskUserQuestion", summary: "Which color?", questions: [] }],
    ["plan", { toolName: "ExitPlanMode", summary: "Plan: hello", plan: "# Plan: hello" }],
    // From a gasho-daemon too old to send the questions, the summary is raw JSON: no body then.
    ["old", { toolName: "AskUserQuestion", summary: '{"questions":[' }],
    ["other", { toolName: "Bash", summary: "npm test" }],
  ];
  d.send({ type: "sessions", sessions: cases.map(([id, r]) => waiting(id, r)) });
  await machineUpdate(c, (x) => (x.sessions as unknown[]).length === 4);
  for (const [id] of cases) {
    d.send({ type: "hook", event: { sessionId: id, at: 1, event: "Notification", notificationType: "permission_prompt", summary: "Claude needs your permission" } });
    await c.next("notification");
  }
});

scenario("hub.test.ts:380", "session commands are relayed to the working server and the result goes back to the asking browser only", async (s) => {
  const { hub, m, b } = await setup(s);
  const watcher = await s.client(hub, b, { name: "watcher" });
  const d = await s.daemon(hub, m, { version: "0.2.0" });
  const folderRepos = [{ path: "/home/rg/repos/Gasho", worktreeCount: 2 }];
  d.send({ type: "capabilities", canLaunch: true, folders: ["/home/rg/repos/Gasho"], folderRepos });
  await machineUpdate(watcher, (x) => Array.isArray(x.folders) && x.folders.length === 1);
  const asking = await s.client(hub, b, { name: "asking" });
  await s.client(hub, b, { name: "other" });
  asking.send({ type: "session.input", requestId: "c1", machine: m.id, sessionId: "s1", text: "テスト" });
  const relayed = await d.next("session.input");
  s.fact("the hub uses its own ids towards working servers", relayed.requestId !== "c1");
  d.send({ type: "command.result", requestId: relayed.requestId, result: { ok: true, queued: true } });
  await result(asking, "c1");
});

scenario("hub.test.ts:406", "session commands are refused when invalid or when the working server is offline, and fail when it disconnects", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  c.send({ type: "session.input", requestId: "a", machine: m.id, sessionId: "s1", text: "hi" });
  await result(c, "a");
  const d = await s.daemon(hub, m, { version: "0.2.0" });
  await machineUpdate(c, (x) => x.connected === true);
  c.send({ type: "session.input", requestId: "b", machine: m.id, sessionId: "s1", text: "   " });
  await result(c, "b");
  c.send({ type: "session.launch", requestId: "c", machine: m.id, cwd: "relative/path" });
  await result(c, "c");
  c.send({ type: "session.interrupt", requestId: "d", machine: m.id, sessionId: "s1" });
  await d.next("session.interrupt");
  d.close();
  await result(c, "d");
});

scenario("hub.test.ts:430", "session.stopTask is checked, relayed with its task, and logged with what it stops", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  const d = await s.daemon(hub, m, { version: "0.15.0" });
  d.send({
    type: "sessions",
    sessions: [{ sessionId: "s1", cwd: "/w", status: "idle", rcMode: "none", prLinks: [], managed: true, background: [{ id: "b1", kind: "shell", title: "dev server", command: "npm run dev", startedAt: 1 }] }],
  });
  await machineUpdate(c, (x) => (x.sessions as unknown[]).length === 1);
  c.send({ type: "session.stopTask", requestId: "a", machine: m.id, sessionId: "s1", taskId: "" });
  await result(c, "a");
  c.send({ type: "session.stopTask", requestId: "b", machine: m.id, sessionId: "s1", taskId: "b1" });
  await d.next("session.stopTask");
  await c.next("event");
  c.send({ type: "session.stopTask", requestId: "c", machine: m.id, sessionId: "s1" });
  await d.next("session.stopTask");
  await c.next("event");
});

scenario("hub.test.ts:467", "git.graph.get is relayed to the working server and the graph goes back to the asking browser only", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.3.0" });
  const asking = await s.client(hub, b, { name: "asking" });
  await s.client(hub, b, { name: "other" });
  asking.send({ type: "git.graph.get", machine: m.id, sessionId: "s1" });
  const req = await d.next("git.graph.get");
  // An answer of the wrong kind for this request is ignored.
  d.send({ type: "transcript.page", requestId: req.requestId, sessionId: "s1", entries: [], start: 0, total: 0 });
  const graph = { root: "/home/rg/repos/Bobert", head: "main", branches: [], commits: [], truncated: false };
  d.send({ type: "git.graph", requestId: req.requestId, sessionId: "s1", graph });
  await asking.next("git.graph");
});

scenario("hub.test.ts:491", "git.graph.get fails when the working server is offline or disconnects", async (s) => {
  const { hub, m, b } = await setup(s);
  const c = await s.client(hub, b);
  c.send({ type: "git.graph.get", machine: m.id, sessionId: "s1" });
  await c.next("git.graph");
  const d = await s.daemon(hub, m, { version: "0.3.0" });
  await machineUpdate(c, (x) => x.connected === true);
  c.send({ type: "git.graph.get", machine: m.id, sessionId: "s1" });
  await d.next("git.graph.get");
  d.close();
  await c.next("git.graph");
});

scenario("hub.test.ts:508", "git.graph.get passes the chosen repository through and echoes it with the graph", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.3.0" });
  const c = await s.client(hub, b);
  c.send({ type: "git.graph.get", machine: m.id, sessionId: "s1", repo: "org/web" });
  const req = await d.next("git.graph.get");
  d.send({ type: "git.graph", requestId: req.requestId, sessionId: "s1", error: "このリポジトリは見つかりません。" });
  await c.next("git.graph");
  // An empty or oversized repository name never reaches the working server.
  c.send({ type: "git.graph.get", machine: m.id, sessionId: "s1", repo: "" });
  c.send({ type: "git.graph.get", machine: m.id, sessionId: "s1", repo: "x".repeat(501) });
});

const file = (bytes: number, name = "a.png") => ({ name, data: Buffer.alloc(bytes, 7).toString("base64") });
const MB10 = 10 * 1024 * 1024;

scenario("hub.test.ts:531", "inputs with a model and files are checked: allowed models, at most 5 files and 10 MB, base64 only", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m);
  const c = await s.client(hub, b);
  const input = (requestId: string, x: Record<string, unknown>) =>
    c.send({ type: "session.input", requestId, machine: m.id, sessionId: "s1", text: "見て", ...x });
  input("ok", { model: "sonnet", files: [file(10)] });
  await d.next("session.input");
  // Files alone are an input too.
  input("files only", { text: "", files: [file(10)] });
  await d.next("session.input");
  const refused: [string, Record<string, unknown>][] = [
    ["empty", { text: "" }],
    ["model", { model: "gpt" }],
    ["6 files", { files: Array.from({ length: 6 }, () => file(1)) }],
    ["over 10 MB", { files: [file(MB10 / 2), file(MB10 / 2 + 1)] }],
    ["not base64", { files: [{ name: "a", data: "not base64!" }] }],
    ["no name", { files: [{ name: "", data: "" }] }],
  ];
  for (const [id, x] of refused) {
    input(id, x);
    await result(c, id);
  }
  input("10 MB", { files: [file(MB10 / 2), file(MB10 / 2)] });
  await d.next("session.input", 20_000);
});

scenario("hub.test.ts:546", "the audit log records file names and sizes, never their contents", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.5.0" });
  const c = await s.client(hub, b);
  const data = Buffer.from("秘密の中身").toString("base64");
  c.send({ type: "session.input", requestId: "f", machine: m.id, sessionId: "s1", text: "読んで", model: "haiku", files: [{ name: "memo.txt", data }] });
  await d.next("session.input");
  const logged = await c.next("event");
  s.fact("the log leaves out the contents", !JSON.stringify(logged).includes(data));
});

scenario("hub.test.ts:561", "effort and ultracode of inputs are checked, and machines carry the model names their daemon read", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.6.0" });
  const c = await s.client(hub, b);
  d.send({
    type: "capabilities",
    canLaunch: true,
    folders: [],
    models: [{ id: "default", name: "Sonnet 5.5" }, { id: "opus", name: "Opus 5.5" }, { id: "gpt", name: "x" }, { id: "haiku", name: "" }],
    modelsAt: 1_700_000_000_000,
    features: ["model", "effort", "ultracode", "files", "teleport", "effort"],
  });
  await machineUpdate(c, (x) => Array.isArray(x.models));
  const input = (requestId: string, x: Record<string, unknown>) =>
    c.send({ type: "session.input", requestId, machine: m.id, sessionId: "s1", text: "考えて", ...x });
  const cases: [string, Record<string, unknown>, boolean][] = [
    ["xhigh", { effort: "xhigh", ultracode: true }, true],
    ["huge", { effort: "huge" }, false],
    ["ultracode yes", { ultracode: "yes" }, false],
    // Typed commands that would change the defaults of every new session are refused; the session-only one is not.
    ["/model sonnet", { text: "/model sonnet" }, false],
    ["/effort high", { text: " /effort high" }, false],
    ["/effort ultracode on", { text: "/effort ultracode on" }, true],
    ["/models", { text: "/models について教えて" }, true],
    ["/model-review", { text: "/model-review を実行して" }, true],
    ["/effort-estimate", { text: "/effort-estimate この課題" }, true],
    ["/model", { text: "/model" }, false],
    ["high", { effort: "high", ultracode: false }, true],
  ];
  for (const [id, x, relayed] of cases) {
    input(id, x);
    if (relayed) await d.next("session.input");
    else await result(c, id);
  }
});

scenario("hub.test.ts:607", "the agents a gasho-daemon found reach the browsers, kept to what is expected", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.30.0" });
  const c = await s.client(hub, b);
  d.send({ type: "capabilities", canLaunch: true, folders: [], agents: { codex: { status: "loginRequired", version: "0.170.0" } } });
  await machineUpdate(c);
  // One that no longer finds it, and one that does not look for it.
  d.send({ type: "capabilities", canLaunch: true, folders: [], agents: {} });
  await machineUpdate(c);
  d.send({ type: "capabilities", canLaunch: true, folders: [] });
  await machineUpdate(c);
});

scenario("hub.test.ts:627", "Codex is started only where gasho-daemon found it: another gasho-daemon would start Claude Code instead", async (s) => {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.30.0" });
  const c = await s.client(hub, b);
  const launch = (requestId: string, agent?: string) => c.send({ type: "session.launch", requestId, machine: m.id, cwd: "/w", ...(agent ? { agent } : {}) });
  d.send({ type: "capabilities", canLaunch: true, folders: [] });
  await machineUpdate(c);
  launch("old", "codex");
  await result(c, "old");
  launch("plain");
  await d.next("session.launch");
  // Reports Codex, but does not read `agent` (gasho-daemon 0.30.0).
  d.send({ type: "capabilities", canLaunch: true, folders: [], agents: { codex: { status: "available", version: "0.170.0" } } });
  await machineUpdate(c);
  launch("reports only", "codex");
  await result(c, "reports only");
  d.send({ type: "capabilities", canLaunch: true, folders: [], agents: { codex: { status: "available", version: "0.170.0", canLaunch: true } } });
  await machineUpdate(c);
  launch("new", "codex");
  await d.next("session.launch");
});

scenario("hub.test.ts:662", "the default agent is kept by the Gasho server, and every browser hears of a change", async (s) => {
  const hub = await s.hub();
  const first = await s.browser(hub, "iPhone");
  const second = await s.browser(hub, "PC");
  const a = await s.client(hub, first);
  const b = await s.client(hub, second);
  a.send({ type: "defaultAgent.set", requestId: "r1", agent: "codex" });
  await serverResult(a, "r1");
  await b.next("server");
  a.send({ type: "defaultAgent.set", requestId: "r2", agent: "gemini" });
  await serverResult(a, "r2");
  // Kept over a restart of the Gasho server.
  await hub.restart();
  await s.client(hub, first, { name: "after restart" });
});

/** The default effort level and model scenarios: a gasho-daemon 0.36.4 that can start Codex, and a browser. */
async function launching(s: Parameters<Parameters<typeof scenario>[2]>[0]) {
  const { hub, m, b } = await setup(s);
  const connect = async (n: number) => {
    const d = await s.daemon(hub, m, { version: "0.36.4", name: `daemon-${n}` });
    const c = await s.client(hub, b, { name: `browser-${n}` });
    d.send({ type: "capabilities", canLaunch: true, folders: [], agents: { codex: { status: "available", version: "0.170.0", canLaunch: true } } });
    await c.next((x) => x.type === "machine" && (x.machine as { agents?: unknown }).agents !== undefined);
    const launched = async (requestId: string, extra: Record<string, unknown> = {}) => {
      c.send({ type: "session.launch", requestId, machine: m.id, cwd: "/w", ...extra });
      await d.next("session.launch");
    };
    return { d, c, launched };
  };
  return { hub, m, b, connect };
}

scenario("hub.test.ts:696", "the default effort level is kept by the Gasho server, and every launch of Claude Code starts with it", async (s) => {
  const { hub, connect } = await launching(s);
  let { c, launched } = await connect(1);
  await launched("before");
  c.send({ type: "defaultEffort.set", requestId: "r1", effort: "high" });
  await serverResult(c, "r1");
  await launched("high");
  // Codex is started as before, and a launch that names its own effort level keeps it.
  await launched("codex", { agent: "codex" });
  await launched("own", { effort: "low" });
  c.send({ type: "defaultEffort.set", requestId: "r2", effort: "ultra" });
  await serverResult(c, "r2");
  await launched("still high");
  // Kept over a restart of the Gasho server.
  await hub.restart();
  ({ c, launched } = await connect(2));
  // Back to Claude Code's own default: launched without --effort.
  c.send({ type: "defaultEffort.set", requestId: "r3" });
  await serverResult(c, "r3");
  await launched("default");
});

scenario("hub.test.ts:747", "the default model is kept by the Gasho server, and every launch of Claude Code starts with it", async (s) => {
  const { hub, connect } = await launching(s);
  let { d, c, launched } = await connect(1);
  await launched("before");
  c.send({ type: "defaultModel.set", requestId: "r1", model: "opus" });
  await serverResult(c, "r1");
  await launched("opus");
  // Codex is started as before, and a launch that names its own model keeps it.
  await launched("codex", { agent: "codex" });
  await launched("own", { model: "haiku" });
  c.send({ type: "defaultModel.set", requestId: "r2", model: "gpt" });
  await serverResult(c, "r2");
  await launched("still opus");
  // Kept over a restart of the Gasho server.
  await hub.restart();
  ({ d, c, launched } = await connect(2));
  // Back to Claude Code's own default ("default" is not kept): launched without --model.
  c.send({ type: "defaultModel.set", requestId: "r3", model: "default" });
  await serverResult(c, "r3");
  await launched("default");
  // Fable as the default goes only to a Max plan, or one that does not say.
  c.send({ type: "defaultModel.set", requestId: "r4", model: "fable" });
  await serverResult(c, "r4");
  for (const reported of ["pro", "max", "someone@example.com", { type: "pro" }, undefined]) {
    d.send({ type: "capabilities", canLaunch: true, folders: [], ...(reported === undefined ? {} : { claudeSubscriptionType: reported }) });
    await machineUpdate(c);
    await launched(`fable default ${JSON.stringify(reported)}`);
  }
});
