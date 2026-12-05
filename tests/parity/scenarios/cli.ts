// Scenarios from 4rtofl/Gasho's apps/hub/test/cli.test.ts (P in Gasho.Hub#4's list of scenes): the Gasho server's
// command line, run against the folders of a Gasho server under test. Left out: 137 (X: `service print` from a clone of
// the TypeScript gasho-hub; gasho-hub's own service is checked by scripts/check-install.sh).
import fs from "node:fs";
import net from "node:net";
import path from "node:path";
import { DatabaseSync } from "node:sqlite";
import { IMPL } from "../lib/hub.ts";
import { scenario } from "../lib/scenario.ts";

/**
 * How pair says to register, as the TypeScript gasho-hub says it, for what the Laravel Go one says: the screen is
 * gasho-web's, on 7740, the Gasho server is on 7742 (Gasho.Hub#29), and gasho-daemon is put in by install.sh, not npm
 * (Gasho.Hub#39, differences.md).
 */
const PAIR_AS_TS: Record<string, string> = {
  "- browser: open the screen (gasho-web, http://<this server>:7740) and enter the code": "- browser: open the Gasho server and enter the code",
  "- working server: curl -fsSL https://gasho.4rtofl.org/daemon/install.sh | sh -s -- --server http://<this server>:7742 --code <code>":
    "- working server: npx @4rtofl/gasho-daemon register --server http://<this server>:7740 --code <code>",
};

function writePlugin(folder: string, id: string): string {
  fs.mkdirSync(folder, { recursive: true });
  fs.writeFileSync(path.join(folder, "gasho-plugin.json"), JSON.stringify({ id, name: `Plugin ${id}`, version: "1.0.0", api: "1.2", web: { js: "web.js" } }));
  fs.writeFileSync(path.join(folder, "web.js"), "export default {}");
  return folder;
}

scenario("cli.test.ts:48", "plugin add copies a built plugin in (or links it), list says which, and remove forgets what the server kept for it", async (s) => {
  const hub = await s.hub({ start: false });
  const plugins = path.join(hub.dir, "plugins");
  // hub.db, made as the Gasho server makes it, for what it keeps of the plugins.
  s.cli(hub, ["devices"]);
  s.cli(hub, ["plugin", "list"]);
  const copied = writePlugin(path.join(hub.dir, "src", "hello"), "hello");
  s.cli(hub, ["plugin", "add", copied]);
  s.fact("a copy", fs.lstatSync(path.join(plugins, "hello")).isSymbolicLink() === false);
  // The copy was made aside and swapped in: nothing half-copied is left beside it.
  s.fact("plugins folder", fs.readdirSync(plugins));
  // Added again: replaced.
  s.cli(hub, ["plugin", "add", copied]);
  s.fact("plugins folder again", fs.readdirSync(plugins));

  const linkedFrom = writePlugin(path.join(hub.dir, "src", "dev"), "dev");
  s.cli(hub, ["plugin", "add", "--link", linkedFrom]);
  s.fact("a link to it", fs.realpathSync(path.join(plugins, "dev")) === fs.realpathSync(linkedFrom));
  const gone = writePlugin(path.join(hub.dir, "src", "gone"), "gone");
  s.cli(hub, ["plugin", "add", "--link", gone]);
  fs.rmSync(gone, { recursive: true });
  // One that fails its checks is listed with why.
  fs.mkdirSync(path.join(plugins, "broken"));
  s.cli(hub, ["plugin", "list"]);

  const db = new DatabaseSync(path.join(hub.dir, "hub.db"));
  db.prepare("INSERT INTO plugin_settings (plugin, key, value) VALUES ('hello', 'interval', '30')").run();
  db.prepare("INSERT INTO plugins (id, enabled, machines) VALUES ('hello', 0, '\"all\"')").run();
  db.close();
  s.cli(hub, ["plugin", "remove", "hello"]);
  s.fact("removed", fs.existsSync(path.join(plugins, "hello")) === false);
  const after = new DatabaseSync(path.join(hub.dir, "hub.db"), { readOnly: true });
  s.fact("kept for it", {
    settings: after.prepare("SELECT * FROM plugin_settings").all(),
    plugins: after.prepare("SELECT * FROM plugins").all(),
  });
  after.close();
  // Removing a link removes only the link.
  s.cli(hub, ["plugin", "remove", "dev"]);
  s.fact("the linked folder stays", fs.existsSync(path.join(linkedFrom, "gasho-plugin.json")));
  s.cli(hub, ["plugin", "list"]);
});

scenario("cli.test.ts:87", "plugin add and remove refuse what is not a plugin, a path for an id, and an id not installed", async (s) => {
  const hub = await s.hub({ start: false });
  const empty = path.join(hub.dir, "empty");
  fs.mkdirSync(empty);
  s.cli(hub, ["plugin", "add", empty]);
  s.cli(hub, ["plugin", "add"]);
  s.cli(hub, ["plugin", "add", "--link"]);
  s.cli(hub, ["plugin", "add", path.join(hub.dir, "nowhere")]);
  const wrong = path.join(hub.dir, "wrong");
  fs.mkdirSync(wrong);
  fs.writeFileSync(path.join(wrong, "gasho-plugin.json"), JSON.stringify({ id: "wrong", name: "Wrong", version: "1", api: "1.2", web: { js: "web.js" } }));
  s.cli(hub, ["plugin", "add", wrong]);
  for (const id of ["../hub.db", ".hidden"]) s.cli(hub, ["plugin", "remove", id]);
  s.cli(hub, ["plugin", "remove"]);
  s.fact("hub.db made", fs.existsSync(path.join(hub.dir, "hub.db")));
  s.cli(hub, ["plugin", "remove", "nothing"]);
  s.cli(hub, ["plugin"]);
  s.cli(hub, ["plugin", "nope"]);
});

scenario("cli.test.ts:107", "pair issues a code the Gasho server takes once; devices lists the registrations, and revoke takes one off", async (s) => {
  const hub = await s.hub();
  // The code and its time differ each run: only the shape of what pair prints is kept.
  const paired = hub.cli(["pair"]);
  s.fact("pair", {
    code: paired.status,
    lines: paired.stdout
      .split("\n")
      .map((l) => l.replace(/^(registration code: ).*$/, "$1<code>").replace(/^(valid until ).*( \(single use\))$/, "$1<time>$2"))
      .map((l) => (IMPL === "go" ? (PAIR_AS_TS[l] ?? l) : l)),
    stderr: paired.stderr,
  });
  const code = /^registration code: (\S+)$/m.exec(paired.stdout)?.[1] ?? "";
  s.secret(code, "<pair-cli>");
  await s.http(hub, "POST", "/api/pair", { body: { code, kind: "machine", name: "ubuntu" } });
  await s.http(hub, "POST", "/api/pair", { body: { code, kind: "machine", name: "again" } });
  const m = await s.machine(hub, "mac");
  s.cli(hub, ["devices"]);
  s.cli(hub, ["revoke", m.id]);
  s.cli(hub, ["revoke", m.id]);
  s.cli(hub, ["revoke"]);
});

scenario("cli.test.ts:127", "version prints the version alone (an update compares it), and an unknown command the usage", async (s) => {
  const hub = await s.hub({ start: false });
  s.cli(hub, ["version"]);
  const unknown = hub.cli(["sart"]);
  // What the usage says differs between the two (differences.md): its form is compared.
  s.fact("unknown command", { code: unknown.status, stdout: unknown.stdout, usage: unknown.stderr.startsWith("usage:") });
});

scenario("cli.test.ts:190", "start serves on its port until SIGTERM, which ends it with 0", async (s) => {
  const hub = await s.hub();
  await s.http(hub, "GET", "/api/health");
  s.fact("says no device is registered", hub.log.includes("no devices are registered yet"));
  s.fact("exit code", await hub.stop());
});

scenario("cli.test.ts:205", "start, while another Gasho server holds the port, ends with 1 before it opens the database", async (s) => {
  const hub = await s.hub({ start: false });
  const holder = net.createServer().listen(hub.port, "127.0.0.1");
  await new Promise((resolve) => holder.once("listening", resolve));
  try {
    const r = hub.cli(["start"]);
    s.fact("start", { code: r.status, inUse: `${r.stdout}${r.stderr}`.includes(`port ${hub.port} on 127.0.0.1 is in use`) });
    s.fact("hub.db made", fs.existsSync(path.join(hub.dir, "hub.db")));
  } finally {
    holder.close();
  }
});
