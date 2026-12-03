// Makes a hub.db with data in every table, as the TypeScript gasho-hub writes it (its Store, copied in tests/ts-hub/),
// and says what is in it: the manifest that open.ts checks after the Laravel Rust gasho-hub has opened (and migrated)
// the file. Times are of now, so that prune() keeps the rows.
//
//   node tests/hub-db/seed.ts <file>     writes <file> and <file>.json (the manifest)
import fs from "node:fs";
import { Store } from "../ts-hub/store.ts";

export interface Manifest {
  /** What the TypeScript gasho-hub must do with the file: open it, or refuse it (min_schema above its schema). */
  expect: "opens" | "refuses";
  /** The lowest user_version the file may have; it must never go down. */
  userVersion: number;
  devices: { id: string; kind: "browser" | "machine"; token: string; revoked: boolean }[];
  machines: { id: string; daemonVersion?: string; sessions: number; worktreeNames?: Record<string, string> }[];
  events: number;
  notifications: { id: string; read: boolean }[];
  plugins: { id: string; enabled: boolean; settings: Record<string, unknown>; shared: Record<string, unknown> }[];
  push: { endpoint: string; deviceId: string }[];
  tokenDays: Record<string, [string, number][]>;
  meta: Record<string, string>;
}

/** An empty hub.db: what the Laravel Rust gasho-hub's migrations make of an empty file must still open. */
export function emptyManifest(userVersion = 7): Manifest {
  return { expect: "opens", userVersion, devices: [], machines: [], events: 0, notifications: [], plugins: [], push: [], tokenDays: {}, meta: {} };
}

/** A day in Japan Standard Time, `daysAgo` before now (as gasho-daemon counts its days). */
const day = (now: number, daysAgo: number) => new Date(now + 9 * 3600_000 - daysAgo * 24 * 3600_000).toISOString().slice(0, 10);

export function seed(file: string, now = Date.now()): Manifest {
  fs.rmSync(file, { force: true });
  const s = new Store(file);
  try {
    const m: Manifest = emptyManifest();
    const device = (kind: "browser" | "machine", name: string, revoked = false) => {
      const { device: d, token } = s.createDevice(kind, name, now - 3600_000);
      if (revoked) s.revokeDevice(d.id, now - 60_000);
      m.devices.push({ id: d.id, kind, token, revoked });
      return d.id;
    };
    const phone = device("browser", "iPhone");
    const pc = device("browser", "PC");
    device("browser", "old phone", true);
    const ubuntu = device("machine", "ubuntu");
    const mac = device("machine", "mac");
    device("machine", "old server", true);
    s.renameDevice(mac, "MacBook");
    s.touchDevice(phone, now - 1000);
    // A pairing code waiting to be used.
    s.createPairingCode(phone, now);

    const session = (sessionId: string, cwd: string) => ({ sessionId, cwd, title: "プラグインの整理", status: "idle" as const, rcMode: "server" as const, prLinks: [], managed: true });
    s.saveMachine({ id: ubuntu, name: "ubuntu", connected: false, lastSeen: now - 5000, daemonVersion: "0.41.0", sessions: [session("s1", "/home/rg/repos/Gasho"), session("s2", "/home/rg/repos/Bobert")] });
    s.saveMachine({ id: mac, name: "MacBook", connected: false, lastSeen: now - 9000, sessions: [] });
    s.setWorktreeName(ubuntu, "/home/rg/repos/Gasho-worktrees/254", "#254 accordion");
    m.machines.push({ id: ubuntu, daemonVersion: "0.41.0", sessions: 2, worktreeNames: { "/home/rg/repos/Gasho-worktrees/254": "#254 accordion" } });
    m.machines.push({ id: mac, sessions: 0 });

    const days: [string, number][] = [[day(now, 2), 1200], [day(now, 1), 3400], [day(now, 0), 560]];
    s.saveTokenDays(ubuntu, days, now);
    m.tokenDays[ubuntu] = days;

    for (let i = 0; i < 5; i++) {
      s.addEvent({ machine: ubuntu, sessionId: "s1", event: i % 2 ? "Stop" : "Gasho:session.input", at: now - (5 - i) * 60_000, summary: `操作 ${i}` });
    }
    m.events = 5;
    for (const [id, read] of [["n1", true], ["n2", false]] as const) {
      s.addNotification({ id, machine: ubuntu, sessionId: "s1", at: now - 30_000, kind: "done", title: "終わりました", body: "テストが通りました", read });
      m.notifications.push({ id, read });
    }

    s.setPluginState("github-review", { enabled: true });
    s.setPluginSetting("github-review", "repos", ["4rtofl/Gasho"]);
    s.setPluginShared("github-review", "seen", JSON.stringify({ "4rtofl/Gasho#5": true }));
    s.setPluginState("zen", { enabled: false });
    m.plugins.push({ id: "github-review", enabled: true, settings: { repos: ["4rtofl/Gasho"] }, shared: { seen: { "4rtofl/Gasho#5": true } } });
    m.plugins.push({ id: "zen", enabled: false, settings: {}, shared: {} });

    const endpoint = "https://push.example/send/abc";
    s.savePushSubscription({ endpoint, deviceId: phone, p256dh: "BPk", auth: "au", kinds: ["done", "permission"] }, now);
    m.push.push({ endpoint, deviceId: phone });
    void pc;

    const vapid = JSON.stringify({ publicKey: "BPublic", privateKey: "private", subject: "mailto:gasho@example.invalid" });
    s.setMeta("vapid", vapid);
    s.setMeta("defaultAgent", "claude");
    m.meta = { vapid, defaultAgent: "claude" };
    return m;
  } finally {
    s.close();
  }
}

if (import.meta.main) {
  const file = process.argv[2];
  if (!file) {
    console.error("usage: node tests/hub-db/seed.ts <file>");
    process.exit(2);
  }
  fs.writeFileSync(`${file}.json`, `${JSON.stringify(seed(file), null, 2)}\n`);
  console.log(file);
}
