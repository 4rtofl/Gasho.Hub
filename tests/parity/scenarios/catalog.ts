// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios from 4rtofl/Gasho.Legacy's apps/hub/test/catalog.test.ts (P in Gasho.Hub#4's list of scenes): plugins
// added, updated and removed from the catalog of GashoPlugins, by browsers. The releases come from a fake gh
// (GASHO_GH_BIN), a script that serves files from a folder of the scenario as `gh release download` would. Left out:
// 61, 91, 111, 173 and 183 (R: readTgz, compareVersions and parseCatalog are unit tests of gasho-hub, go/). Of 242,
// what depends on the clock (a read again a minute after a failure) is left to its unit tests too.
import { createHash } from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import zlib from "node:zlib";
import type { Hub } from "../lib/hub.ts";
import { type Browser, type Peer, type Scene, scenario } from "../lib/scenario.ts";

/** One entry of a tar archive (ustar). */
function entry(name: string, data: string | Buffer = "", type = "0"): Buffer {
  const body = Buffer.isBuffer(data) ? data : Buffer.from(data);
  const h = Buffer.alloc(512);
  h.write(name, 0, 100, "utf8");
  h.write("0000644\0", 100);
  h.write("0000000\0", 108);
  h.write("0000000\0", 116);
  h.write(`${body.length.toString(8).padStart(11, "0")}\0`, 124);
  h.write("00000000000\0", 136);
  h.write("        ", 148);
  h.write(type, 156);
  h.write("ustar\0", 257);
  h.write("00", 263);
  let sum = 0;
  for (const b of h) sum += b;
  h.write(`${sum.toString(8).padStart(6, "0")}\0 `, 148);
  return Buffer.concat([h, body, Buffer.alloc((512 - (body.length % 512)) % 512)]);
}

// A fixed time in the gzip header, so that the same release is the same file every run.
const tgz = (...entries: Buffer[]) => {
  const gz = zlib.gzipSync(Buffer.concat([...entries, Buffer.alloc(1024)]));
  gz.writeUInt32LE(0, 4);
  return gz;
};
const sha256 = (data: Buffer) => createHash("sha256").update(data).digest("hex");

const manifest = (version: string, extra: object = {}) => ({
  id: "hello",
  name: "Hello",
  version,
  api: "1.0",
  web: { js: "web.js" },
  daemon: { js: "daemon.js" },
  methods: { greet: { kind: "read" } },
  settings: { interval: { type: "number", scope: "server", label: "間隔", default: 60 } },
  ...extra,
});

function release(version: string, extra: object = {}) {
  const file = tgz(
    entry("./", "", "5"),
    entry("./gasho-plugin.json", JSON.stringify(manifest(version, extra))),
    entry("./web.js", `export default { v: "${version}" }`),
    entry("./daemon.js", "export default { methods: {} }"),
  );
  return {
    file,
    entry: { id: "hello", name: "Hello", version, api: "1.0", daemon: true, release: `hello-v${version}`, file: `hello-${version}.tgz`, sha256: sha256(file), size: file.length },
  };
}

const catalogJson = (plugins: object[]) => JSON.stringify({ repo: "o/plugins", updatedAt: "2026-11-14T09:00:00Z", plugins });

interface World {
  hub: Hub;
  b: Browser;
  c: Peer;
  /** Puts a file in a release of the fake repository (undefined: takes it away). */
  asset(name: string, data: string | Buffer | undefined): void;
  /** Reads the catalog again, as a browser's "read again" does, and waits until it is read. */
  read(): Promise<void>;
  pluginsDir: string;
  /** How many times gh was asked for the catalog. */
  catalogReads(): number;
}

/** A Gasho server whose gh serves the releases of `assets` ("<release>/<file>"), and a browser. */
async function setup(s: Scene, assets: Record<string, string | Buffer>, before?: (pluginsDir: string) => void): Promise<World> {
  const hub = await s.hub({ start: false });
  const store = path.join(hub.dir, "releases");
  const asset = (name: string, data: string | Buffer | undefined) => {
    const file = path.join(store, name);
    if (data === undefined) fs.rmSync(file, { force: true });
    else {
      fs.mkdirSync(path.dirname(file), { recursive: true });
      fs.writeFileSync(file, data);
    }
  };
  for (const [name, data] of Object.entries(assets)) asset(name, data);
  const asked = path.join(hub.dir, "gh-asked");
  const gh = path.join(hub.dir, "gh");
  // gh release download <release> --repo <repo> --pattern <file> --output <out>. Reading the catalog takes a while, as
  // gh's does: a browser hears that it is being read (loading) before it is over, however fast the Gasho server tells it
  // (an instant answer could be over before that, and the two be told as one).
  fs.writeFileSync(
    gh,
    `#!/bin/sh\necho "$@" >> '${asked}'\nif [ "$3" = catalog ]; then sleep 0.1; fi\nif [ -f '${store}'/"$3/$7" ]; then cp '${store}'/"$3/$7" "$9"; else echo 'release not found' >&2; exit 1; fi\n`,
    { mode: 0o755 },
  );
  Object.assign(hub.env, { GASHO_GH_BIN: gh, GASHO_PLUGIN_REPO: "o/plugins" });
  const pluginsDir = path.join(hub.dir, "plugins");
  if (before) {
    fs.mkdirSync(pluginsDir, { recursive: true });
    before(pluginsDir);
  }
  await hub.start();
  // The catalog read as the Gasho server starts is over before the browser connects: what it is told does not depend
  // on how fast that was.
  for (let i = 0; i < 200 && !fs.existsSync(asked); i++) await new Promise((r) => setTimeout(r, 20));
  await new Promise((r) => setTimeout(r, 500));
  const b = await s.browser(hub, "iPhone");
  const c = await s.client(hub, b);
  const read = async () => {
    c.send({ type: "plugin.catalog.get", refresh: true });
    await c.next((m) => m.type === "plugin.catalog" && !(m.catalog as { loading?: boolean }).loading);
  };
  const catalogReads = () => (fs.existsSync(asked) ? fs.readFileSync(asked, "utf8").split("\n").filter((l) => l.startsWith("release download catalog ")).length : 0);
  return { hub, b, c, asset, read, pluginsDir, catalogReads };
}

const result = (c: Peer, requestId: string) => c.next((m) => m.type === "plugin.result" && m.requestId === requestId, 20_000);

scenario("catalog.test.ts:242", "the catalog is read with gh when a browser asks (at most every 10 minutes), and kept when it cannot be read", async (s) => {
  const one = release("1.0.0");
  const w = await setup(s, { "catalog/catalog.json": catalogJson([one.entry]) });
  const { c } = w;
  s.fact("read as it started", w.catalogReads());
  // Not again within 10 minutes, unless asked to.
  c.send({ type: "plugin.catalog.get" });
  await new Promise((r) => setTimeout(r, 500));
  s.fact("read when a browser asks", w.catalogReads());
  w.asset("catalog/catalog.json", undefined);
  await w.read();
  s.fact("read when asked to", w.catalogReads());
  // After a failure, a browser's ask waits a minute (what is known stays, with why it could not be read).
  w.asset("catalog/catalog.json", "{");
  c.send({ type: "plugin.catalog.get" });
  await new Promise((r) => setTimeout(r, 500));
  s.fact("read after a failure", w.catalogReads());
  await w.read();
  // Entries that are not right are left out; the others are kept.
  w.asset("catalog/catalog.json", catalogJson([one.entry, { ...one.entry, id: "Bad" }, { ...one.entry, id: "two", release: "x" }, 42]));
  await w.read();
  w.asset("catalog/catalog.json", JSON.stringify({ repo: "o/plugins", plugins: "none" }));
  await w.read();
  await s.settle();
});

scenario("catalog.test.ts:278", "the genres of the catalog reach browsers with it, and a catalog that names none has no genres", async (s) => {
  const one = release("1.0.0");
  const withGenres = { repo: "o/plugins", genres: [{ id: "devtools", name: "開発ツール" }, { id: "Bad", name: "x" }], plugins: [{ ...one.entry, genre: "devtools" }, { ...one.entry, id: "odd", release: "odd-v1.0.0", file: "odd-1.0.0.tgz", genre: "Not An Id" }] };
  const w = await setup(s, { "catalog/catalog.json": JSON.stringify(withGenres) });
  w.asset("catalog/catalog.json", catalogJson([one.entry]));
  await w.read();
  await s.settle();
});

scenario("catalog.test.ts:295", "a plugin of the catalog is added, updated and removed from a browser, and each is recorded", async (s) => {
  const one = release("1.0.0");
  const w = await setup(s, { "catalog/catalog.json": catalogJson([one.entry]), "hello-v1.0.0/hello-1.0.0.tgz": one.file });
  const { c } = w;
  c.send({ type: "plugin.install", requestId: "i1", plugin: "hello" });
  await result(c, "i1");
  s.fact("plugins folder", fs.readdirSync(w.pluginsDir));
  s.fact("installed manifest", JSON.parse(fs.readFileSync(path.join(w.pluginsDir, "hello", "gasho-plugin.json"), "utf8")));
  // Twice: it is there already; and ids that are not right.
  c.send({ type: "plugin.install", requestId: "i2", plugin: "hello" });
  await result(c, "i2");
  c.send({ type: "plugin.install", requestId: "i3", plugin: "Not An Id" });
  await result(c, "i3");
  c.send({ type: "plugin.install", requestId: "", plugin: "hello" });

  // Nothing newer to update to; then a newer version, whose file does not match the catalog; then one that does.
  c.send({ type: "plugin.update", requestId: "u1", plugin: "hello" });
  await result(c, "u1");
  const two = release("1.1.0");
  w.asset("catalog/catalog.json", catalogJson([{ ...two.entry, sha256: "0".repeat(64) }]));
  w.asset("hello-v1.1.0/hello-1.1.0.tgz", two.file);
  await w.read();
  c.send({ type: "plugin.update", requestId: "u2", plugin: "hello" });
  await result(c, "u2");
  c.send({ type: "plugin.setting", requestId: "s1", plugin: "hello", key: "interval", value: 30 });
  await result(c, "s1");
  c.send({ type: "plugin.enable", requestId: "e1", plugin: "hello", enabled: false });
  await result(c, "e1");
  w.asset("catalog/catalog.json", catalogJson([two.entry]));
  await w.read();
  c.send({ type: "plugin.update", requestId: "u3", plugin: "hello" });
  await result(c, "u3");
  s.fact("plugins folder after the update", fs.readdirSync(w.pluginsDir));

  // A release that is gone from the repository.
  const three = release("1.2.0");
  w.asset("catalog/catalog.json", catalogJson([three.entry]));
  await w.read();
  c.send({ type: "plugin.update", requestId: "u4", plugin: "hello" });
  await result(c, "u4");

  c.send({ type: "plugin.remove", requestId: "r1", plugin: "hello" });
  await result(c, "r1");
  s.fact("plugins folder after the removal", fs.readdirSync(w.pluginsDir));
  c.send({ type: "plugin.remove", requestId: "r2", plugin: "hello" });
  await result(c, "r2");
  c.send({ type: "plugin.update", requestId: "u5", plugin: "hello" });
  await result(c, "u5");
  // Added again: it starts enabled, with its settings at their defaults.
  w.asset("catalog/catalog.json", catalogJson([two.entry]));
  await w.read();
  c.send({ type: "plugin.install", requestId: "i4", plugin: "hello" });
  await result(c, "i4");
  await s.settle();
});

scenario("catalog.test.ts:352", "adding a theme from the catalog disables the theme enabled before, and browsers never hear of both enabled", async (s) => {
  const theme = { id: "vscode-dark", name: "VS Code Dark", version: "1.0.0", api: "1.6", theme: { background: "#121314" } };
  const file = tgz(entry("./", "", "5"), entry("./gasho-plugin.json", JSON.stringify(theme)));
  const listed = { ...theme, theme: undefined, daemon: false, release: "vscode-dark-v1.0.0", file: "vscode-dark-1.0.0.tgz", sha256: sha256(file), size: file.length };
  const w = await setup(s, { "catalog/catalog.json": catalogJson([listed]), "vscode-dark-v1.0.0/vscode-dark-1.0.0.tgz": file }, (dir) => {
    fs.mkdirSync(path.join(dir, "ayu-dark"));
    fs.writeFileSync(path.join(dir, "ayu-dark", "gasho-plugin.json"), JSON.stringify({ ...theme, id: "ayu-dark", name: "ayu Dark" }));
  });
  w.c.send({ type: "plugin.install", requestId: "i1", plugin: "vscode-dark" });
  await result(w.c, "i1");
  await s.settle();
});

scenario("catalog.test.ts:374", "a release that is not what the catalog says, or needs a newer plugin API, is not added", async (s) => {
  const wrongId = tgz(entry("gasho-plugin.json", JSON.stringify({ ...manifest("1.0.0"), id: "other" })), entry("web.js", "x"), entry("daemon.js", "x"));
  const wrongVersion = tgz(entry("gasho-plugin.json", JSON.stringify(manifest("0.9.0"))), entry("web.js", "x"), entry("daemon.js", "x"));
  const link = tgz(entry("gasho-plugin.json", JSON.stringify(manifest("1.0.0"))), entry("web.js", "", "2"));
  const notGzip = Buffer.from("not a gzip file");
  const w = await setup(s, { "hello-v1.0.0/hello-1.0.0.tgz": wrongId, "catalog/catalog.json": catalogJson([{ ...release("1.0.0").entry, sha256: sha256(wrongId), size: wrongId.length }]) });
  const { c } = w;
  const install = async (requestId: string, plugin = "hello") => {
    c.send({ type: "plugin.install", requestId, plugin });
    await result(c, requestId);
  };
  await install("i1");
  s.fact("plugins folder", fs.readdirSync(w.pluginsDir));
  for (const [n, data] of [["i2", wrongVersion], ["i3", link], ["i4", notGzip]] as const) {
    w.asset("hello-v1.0.0/hello-1.0.0.tgz", data);
    w.asset("catalog/catalog.json", catalogJson([{ ...release("1.0.0").entry, sha256: sha256(data), size: data.length }]));
    await w.read();
    await install(n);
  }
  s.fact("plugins folder after", fs.readdirSync(w.pluginsDir));
  w.asset("catalog/catalog.json", catalogJson([{ ...release("1.0.0", { api: "1.99" }).entry, api: "1.99" }]));
  await w.read();
  await install("i5");
  await install("i6", "nope");
  // None of them left a state behind: a browser that connects later sees no plugin.
  const later = await s.client(w.hub, await s.browser(w.hub, "Mac"), { name: "browser:later" });
  later.close();
});

scenario("catalog.test.ts:394", "a plugin being developed (a link) is not updated from the catalog, and removing it removes only the link", async (s) => {
  const two = release("2.0.0");
  // In a folder of its own, as the Gasho server watches the parent of a linked folder with all under it: not the whole
  // of the temporary folder, where other scenarios make and remove theirs meanwhile.
  const devDir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-parity-dev-"));
  s.onDispose(async () => fs.rmSync(devDir, { recursive: true, force: true }));
  s.secret(devDir, "<dev-dir>");
  const src = path.join(devDir, "hello");
  fs.mkdirSync(src);
  fs.writeFileSync(path.join(src, "web.js"), 'export default { v: "1.0.0" }');
  fs.writeFileSync(path.join(src, "daemon.js"), "export default { methods: {} }");
  fs.writeFileSync(path.join(src, "gasho-plugin.json"), JSON.stringify(manifest("1.0.0")));
  const w = await setup(s, { "catalog/catalog.json": catalogJson([two.entry]) }, (dir) => fs.symlinkSync(src, path.join(dir, "hello")));
  const { c } = w;
  c.send({ type: "plugin.update", requestId: "u1", plugin: "hello" });
  await result(c, "u1");
  c.send({ type: "plugin.remove", requestId: "r1", plugin: "hello" });
  await result(c, "r1");
  s.fact("plugins folder", fs.readdirSync(w.pluginsDir));
  s.fact("the developed folder stays", fs.readdirSync(src).sort());
});
