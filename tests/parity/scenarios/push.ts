// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios from 4rtofl/Gasho.Legacy's apps/hub/test/push.test.ts: the browsers' Web Push subscriptions, and the
// notifications sent to a fake push service (lib/push-service.ts), decrypted and compared as a browser would read them.
import path from "node:path";
import { DatabaseSync } from "node:sqlite";
import { type Browser, type Machine, type Peer, type Scene, scenario } from "../lib/scenario.ts";
import { type BrowserKeys, browserKeys, type PushService, pushService, trustEnv } from "../lib/push-service.ts";
import { freePort, type Hub } from "../lib/hub.ts";

const session = { sessionId: "s1", cwd: "/home/rg/repos/Bobert", title: "プラグインの整理", status: "idle", rcMode: "server", prLinks: [], managed: true };

interface World {
  hub: Hub;
  m: Machine;
  phone: Browser;
  svc: PushService;
  keys: Map<string, BrowserKeys>;
  /** A subscription of a new browser key pair at `endpoint`. */
  subscription(endpoint: string): { endpoint: string; keys: { p256dh: string; auth: string } };
  /** The working server, with the sessions of push.test.ts's setup: s1 idle, s2 waiting. */
  daemon(): Promise<Peer>;
}

async function world(s: Scene, env: Record<string, string> = {}): Promise<World> {
  const hub = await s.hub({ env: { ...trustEnv(), ...env } });
  const m = await s.machine(hub, "ubuntu");
  const phone = await s.browser(hub, "iPhone");
  const keys = new Map<string, BrowserKeys>();
  const svc = await pushService(s, keys);
  let n = 0;
  return {
    hub,
    m,
    phone,
    svc,
    keys,
    subscription(endpoint) {
      const k = browserKeys();
      keys.set(endpoint, k);
      s.secret(k.authB64, `<push-auth-${++n}>`);
      return { endpoint, keys: { p256dh: k.p256dh, auth: k.authB64 } };
    },
    async daemon() {
      const d = await s.daemon(hub, m, { version: "0.20.0", ignore: ["plugins"] });
      d.send({ type: "sessions", sessions: [session, { ...session, sessionId: "s2", status: "waiting" }] });
      return d;
    },
  };
}

const stop = (d: Peer, at = 1) => d.send({ type: "hook", event: { sessionId: "s1", event: "Stop", at, summary: "秘密" } });
const ignore = ["machine", "plugins", "event", "notification"];

scenario("push.test.ts:114", "only https subscriptions with proper keys are taken", async (s) => {
  const w = await world(s);
  const c = await s.client(w.hub, w.phone);
  const sub = w.subscription("https://fcm.googleapis.com/fcm/send/x");
  const wrong = [
    { ...sub, endpoint: "http://127.0.0.1/x" },
    { ...sub, endpoint: "not a url" },
    { ...sub, endpoint: `https://${"x".repeat(1020)}` },
    { ...sub, keys: { ...sub.keys, auth: "AAAA" } },
    { ...sub, keys: { ...sub.keys, p256dh: Buffer.alloc(65).toString("base64url") } },
    { endpoint: sub.endpoint },
    undefined,
    "https://fcm.googleapis.com/fcm/send/x",
  ];
  for (const subscription of wrong) {
    c.send({ type: "push.subscribe", subscription, kinds: ["done"] });
    await c.next("push");
  }
  c.send({ type: "push.subscribe", subscription: sub, kinds: ["done"] });
  await c.next("push");
  await w.svc.close();
});

scenario("push.test.ts:124", "subscriptions are kept per browser, moved with their endpoint, and forgotten with the browser's registration", async (s) => {
  const w = await world(s);
  const mac = await s.browser(w.hub, "Mac");
  const a = await s.client(w.hub, w.phone);
  const b = await s.client(w.hub, mac);
  const s1 = w.subscription("https://web.push.apple.com/1");
  a.send({ type: "push.subscribe", subscription: s1, kinds: ["done", "bogus", "permission"] });
  await a.next("push");
  // The kinds change.
  a.send({ type: "push.subscribe", subscription: s1, kinds: ["error"] });
  await a.next("push");
  a.send({ type: "push.subscribe", subscription: { endpoint: "http://x" }, kinds: ["done"] });
  await a.next("push");
  // Another browser cannot drop it, the browser itself can.
  b.send({ type: "push.unsubscribe", endpoint: s1.endpoint });
  await b.next("push");
  a.send({ type: "push.unsubscribe", endpoint: s1.endpoint });
  await a.next("push");
  a.send({ type: "push.unsubscribe", endpoint: 42 });
  await a.next("push");
  // The same endpoint subscribed by another browser moves to it.
  b.send({ type: "push.subscribe", subscription: s1, kinds: ["done"] });
  await b.next("push");
  a.send({ type: "push.subscribe", subscription: s1, kinds: ["done"] });
  await a.next("push");
  // Only the newest few per browser.
  for (let i = 0; i < 7; i++) {
    b.send({ type: "push.subscribe", subscription: w.subscription(`https://p.example/${i}`), kinds: ["done"] });
    await b.next("push");
    await new Promise((r) => setTimeout(r, 5));
  }
  // Revoked from the other browser: its subscriptions go with it.
  await s.http(w.hub, "DELETE", `/api/devices/${mac.id}`, { headers: { cookie: w.phone.cookie }, body: {} });
  await b.closed;
  const db = new DatabaseSync(path.join(w.hub.dir, "hub.db"), { readOnly: true });
  s.fact("subscriptions left", db.prepare("SELECT endpoint, device_id FROM push_subscriptions ORDER BY endpoint").all());
  db.close();
  await w.svc.close();
});

scenario("push.test.ts:152", "a revoked browser is sent nothing even if its subscription is still there (left by an older Gasho server)", async (s) => {
  const w = await world(s);
  const c = await s.client(w.hub, w.phone);
  c.send({ type: "push.subscribe", subscription: w.subscription(w.svc.endpoint("1")), kinds: ["done"] });
  await c.next("push");
  c.close();
  await c.closed;
  await w.hub.stop();
  // As an older Gasho server revokes: the row stays.
  const db = new DatabaseSync(path.join(w.hub.dir, "hub.db"));
  db.prepare("UPDATE devices SET revoked_at = 1 WHERE id = ?").run(w.phone.id);
  db.close();
  await w.hub.start();
  const d = await w.daemon();
  stop(d);
  s.fact("sent", await w.svc.count(1000));
  await w.svc.close();
});

scenario("push.test.ts:164", "a notification goes, encrypted, to the subscriptions that asked for its kind, with only the session's name and kind", async (s) => {
  const w = await world(s, { GASHO_VAPID_SUBJECT: "mailto:x@example.com" });
  const mac = await s.browser(w.hub, "Mac");
  const a = await s.client(w.hub, w.phone, { ignore });
  const b = await s.client(w.hub, mac, { ignore });
  a.send({ type: "push.subscribe", subscription: w.subscription(w.svc.endpoint("a")), kinds: ["done", "permission"] });
  await a.next("push");
  b.send({ type: "push.subscribe", subscription: w.subscription(w.svc.endpoint("b")), kinds: ["permission"] });
  await b.next("push");
  const d = await w.daemon();
  stop(d);
  s.fact("done", await w.svc.take(1));
  // Both for a permission, but not to a browser on screen.
  b.send({ type: "presence", visible: true });
  // The presence and the hook come on two connections: the pong says the Gasho server has taken the presence before
  // the hook is sent.
  b.send({ type: "ping" });
  await b.next("pong");
  d.send({ type: "hook", event: { sessionId: "s1", event: "Notification", notificationType: "permission_prompt", at: 2, summary: "rm -rf" } });
  s.fact("permission", await w.svc.take(1));
  s.fact("more", await w.svc.count());
  await w.svc.close();
});

scenario("push.test.ts:192", "a subscription the push service no longer knows (404, 410) is forgotten; other failures keep it", async (s) => {
  const w = await world(s);
  const c = await s.client(w.hub, w.phone, { ignore });
  w.svc.status["/gone"] = 410;
  w.svc.status["/missing"] = 404;
  w.svc.status["/busy"] = 503;
  // A push service that cannot be reached.
  const closed = await freePort();
  s.secret(`localhost:${closed}`, "<down-service>");
  for (const e of [w.svc.endpoint("gone"), w.svc.endpoint("missing"), w.svc.endpoint("busy"), w.svc.endpoint("ok"), `https://localhost:${closed}/x`]) {
    c.send({ type: "push.subscribe", subscription: w.subscription(e), kinds: ["done"] });
    await c.next("push");
    // Kept in the order of created_at (ms), then of the endpoint, whose port differs each run: one ms apart, the
    // order is the order of subscribing.
    await new Promise((r) => setTimeout(r, 5));
  }
  const d = await w.daemon();
  stop(d);
  s.fact("sent", await w.svc.take(4));
  // What is kept shows when the browser connects again (the forgetting is not told).
  await new Promise((r) => setTimeout(r, 500));
  const again = await s.client(w.hub, w.phone, { name: "browser:again", ignore });
  again.close();
  await w.svc.close();
});

scenario("push.test.ts:220", "the VAPID keys survive a restart of the Gasho server", async (s) => {
  const w = await world(s);
  const before = await s.client(w.hub, w.phone, { name: "before" });
  before.close();
  await before.closed;
  await w.hub.restart();
  const after = await s.client(w.hub, w.phone, { name: "after" });
  after.close();
  await after.closed;
  await w.svc.close();
});

scenario("push.test.ts:271", "the Gasho server answers ping with pong, and its snapshot says so with this browser's Web Push", async (s) => {
  const w = await world(s);
  const c = await s.client(w.hub, w.phone);
  c.send({ type: "ping" });
  await c.next("pong");
  await w.svc.close();
});

scenario("push.test.ts:292", "subscribing from one page tells every page of that browser, and a notification is pushed with the badge", async (s) => {
  const w = await world(s);
  const other = await s.browser(w.hub, "Mac");
  const c1 = await s.client(w.hub, w.phone, { name: "page-1", ignore });
  const c2 = await s.client(w.hub, w.phone, { name: "page-2", ignore });
  const o = await s.client(w.hub, other, { name: "other", ignore });
  const d = await w.daemon();
  c1.send({ type: "push.subscribe", subscription: w.subscription(w.svc.endpoint("z")), kinds: ["done"] });
  await c1.next("push");
  await c2.next("push");
  // Its pages are connected but in the background: it is sent the notification.
  c1.send({ type: "presence", visible: false });
  await new Promise((r) => setTimeout(r, 100));
  stop(d);
  s.fact("sent", await w.svc.take(1));
  c2.send({ type: "push.unsubscribe", endpoint: w.svc.endpoint("z") });
  await c1.next("push");
  await c2.next("push");
  s.fact("other got push", o.pending().some((m) => m.type === "push"));
  await w.svc.close();
});

scenario("push.test.ts:314", "a browser with a page on screen is not pushed to, until the page goes away, hides or goes silent", async (s) => {
  const w = await world(s);
  const c = await s.client(w.hub, w.phone, { ignore });
  const d = await w.daemon();
  c.send({ type: "push.subscribe", subscription: w.subscription(w.svc.endpoint("z")), kinds: ["done"] });
  await c.next("push");
  c.send({ type: "presence", visible: true });
  await new Promise((r) => setTimeout(r, 100));
  stop(d, 1);
  s.fact("on screen", await w.svc.count(1000));
  c.send({ type: "presence", visible: false });
  await new Promise((r) => setTimeout(r, 100));
  stop(d, 2);
  s.fact("hidden", await w.svc.take(1));
  // The page goes away.
  c.send({ type: "presence", visible: true });
  c.close();
  await c.closed;
  await new Promise((r) => setTimeout(r, 100));
  d.send({ type: "hook", event: { sessionId: "s1", event: "UserPromptSubmit", at: 3 } });
  stop(d, 4);
  s.fact("gone", await w.svc.take(1));
  await w.svc.close();
});

scenario("push.test.ts:339", "a permission prompt counts its session in the badge before the sessions say it waits", async (s) => {
  const w = await world(s);
  const c = await s.client(w.hub, w.phone, { ignore });
  const d = await w.daemon();
  c.send({ type: "push.subscribe", subscription: w.subscription(w.svc.endpoint("z")), kinds: ["permission"] });
  await c.next("push");
  c.close();
  await c.closed;
  d.send({ type: "hook", event: { sessionId: "s1", event: "Notification", notificationType: "permission_prompt", at: 2, summary: "rm -rf" } });
  s.fact("sent", await w.svc.take(1));
  await w.svc.close();
});
