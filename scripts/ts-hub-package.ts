// Builds the TypeScript gasho-hub's npm package (@4rtofl/gasho-hub, 0.x) from 4rtofl/Gasho at the commit the parity
// tests compare against (tests/parity/ts-hub/COMMIT), as its apps/hub/scripts/pack.ts did, and puts it where its own
// `service install` finds it already installed: <GASHO_HUB_HOME>/versions/<version>/node_modules/@4rtofl/gasho-hub,
// with ws beside it. Then its `service install` sets it up as a machine running the TypeScript gasho-hub has it: the
// checks of the move from it (scripts/check-install.sh, scripts/check-update.sh) start from there. Its screen is a stand-in
// (stubScreen): the screen is gasho-web's now (Gasho.Hub#29). It prints the version.
//
//   node scripts/ts-hub-package.ts             fetches from GitHub (GASHO_REPO overrides it, such as a local clone)
//   node scripts/ts-hub-package.ts --no-service    lays it out only
//
// It installs into GASHO_HUB_HOME (or $XDG_DATA_HOME/gasho/hub) and writes the service's file for the user it runs as:
// run it only where no Gasho server is installed (a runner, or with HOME and XDG_* pointed at a temporary folder).
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { ROOT } from "./native.ts";

const COMMIT = fs.readFileSync(path.join(ROOT, "tests", "parity", "ts-hub", "COMMIT"), "utf8").trim();
const SRC = path.join(ROOT, "target", "ts-hub-package", COMMIT);
const TOOLS = ["typescript@7.0.2", "@types/node@24", "@types/ws@8.18.1", "ws@8.22.2"];

/** The compiled package (lib/, web/, package.json) in a folder of target/, made once. */
function build(repo: string): { pkg: string; version: string } {
  const pkg = path.join(SRC, "package");
  if (!fs.existsSync(path.join(SRC, ".ready"))) {
    fs.rmSync(SRC, { recursive: true, force: true });
    fs.mkdirSync(SRC, { recursive: true });
    const git = (...args: string[]) => execFileSync("git", args, { cwd: SRC, stdio: ["ignore", "ignore", "inherit"] });
    git("init", "-q");
    git("fetch", "-q", "--depth", "1", repo, COMMIT);
    git("checkout", "-q", "FETCH_HEAD", "--", "apps/hub/src", "apps/hub/package.json", "apps/hub/tsconfig.json", "apps/hub/tsconfig.build.json", "tsconfig.base.json", "packages/protocol");
    fs.rmSync(path.join(SRC, ".git"), { recursive: true, force: true });
    fs.writeFileSync(path.join(SRC, "package.json"), `${JSON.stringify({ private: true, type: "module" })}\n`);
    execFileSync("npm", ["install", "--no-audit", "--no-fund", "--no-save", ...TOOLS], { cwd: SRC, stdio: ["ignore", "ignore", "inherit"] });
    const scope = path.join(SRC, "node_modules", "@gasho");
    fs.mkdirSync(scope, { recursive: true });
    fs.symlinkSync(path.join("..", "..", "packages", "protocol"), path.join(scope, "protocol"));
    const hub = path.join(SRC, "apps", "hub");
    execFileSync(path.join(SRC, "node_modules", ".bin", "tsc"), ["-p", path.join(hub, "tsconfig.build.json"), "--outDir", path.join(pkg, "lib")], { stdio: "inherit" });
    fs.chmodSync(path.join(pkg, "lib", "cli.js"), 0o755);
    const version = /export const HUB_VERSION = "([^"]+)"/.exec(fs.readFileSync(path.join(hub, "src", "version.ts"), "utf8"))?.[1];
    if (!version) throw new Error("HUB_VERSION not found in apps/hub/src/version.ts");
    const meta = { name: "@4rtofl/gasho-hub", version, type: "module", bin: { "gasho-hub": "lib/cli.js" }, dependencies: { ws: "8.22.2" } };
    fs.writeFileSync(path.join(pkg, "package.json"), `${JSON.stringify(meta, null, 2)}\n`);
    fs.writeFileSync(path.join(SRC, ".ready"), `${version}\n`);
  }
  const version = fs.readFileSync(path.join(SRC, ".ready"), "utf8").trim();
  return { pkg, version };
}

/** A stand-in for the screen of a version that serves one: index.html and build.json, in web. */
export function stubScreen(web: string, build: string): void {
  fs.mkdirSync(web, { recursive: true });
  fs.writeFileSync(path.join(web, "index.html"), "<!doctype html><title>Gasho</title>\n");
  fs.writeFileSync(path.join(web, "build.json"), `${JSON.stringify({ build })}\n`);
}

function main(): void {
  const { pkg, version } = build(process.env.GASHO_REPO || "https://github.com/4rtofl/Gasho.git");
  const root = process.env.GASHO_HUB_HOME || path.join(process.env.XDG_DATA_HOME || path.join(os.homedir(), ".local", "share"), "gasho", "hub");
  const dir = path.join(root, "versions", version);
  const into = path.join(dir, "node_modules", "@4rtofl", "gasho-hub");
  fs.rmSync(dir, { recursive: true, force: true });
  fs.mkdirSync(path.dirname(into), { recursive: true });
  fs.cpSync(pkg, into, { recursive: true });
  stubScreen(path.join(into, "web"), `hub-${version}`);
  fs.cpSync(path.join(SRC, "node_modules", "ws"), path.join(dir, "node_modules", "ws"), { recursive: true });
  fs.writeFileSync(path.join(dir, "package.json"), `${JSON.stringify({ private: true, description: `gasho-hub ${version}` }, null, 2)}\n`);
  if (!process.argv.includes("--no-service")) {
    // Its own command, as `npx @4rtofl/gasho-hub service install` ran it: it finds the version installed already.
    const env = { ...process.env };
    delete env.GASHO_HUB_LAUNCHER;
    execFileSync(process.execPath, [path.join(into, "lib", "cli.js"), "service", "install"], { stdio: ["ignore", 2, 2], env });
  }
  console.log(version);
}

if (import.meta.main) main();
