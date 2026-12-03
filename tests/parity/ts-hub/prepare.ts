// Fetches the TypeScript gasho-hub that the parity tests compare against: apps/hub and packages/protocol of 4rtofl/Gasho
// at the commit in ./COMMIT, into tests/parity/.cache/ts-hub-<commit>/, with the one package it needs (ws) and
// @gasho/protocol linked to the copy. Nothing else of Gasho is fetched or built (the screen is not needed).
//
//   node tests/parity/ts-hub/prepare.ts         from GitHub (GASHO_REPO overrides it, such as a local clone's path)
//
// It prints the folder. Run again, it does nothing when the folder is there.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";

const HERE = import.meta.dirname;
export const COMMIT = fs.readFileSync(path.join(HERE, "COMMIT"), "utf8").trim();
export const TS_HUB_DIR = path.resolve(HERE, "..", ".cache", `ts-hub-${COMMIT}`);
/** The TypeScript gasho-hub's command line, in the fetched copy. */
export const TS_HUB_CLI = path.join(TS_HUB_DIR, "apps", "hub", "src", "cli.ts");
const WS_VERSION = "8.22.2";

export function prepare(repo = process.env.GASHO_REPO || "https://github.com/4rtofl/Gasho.git"): string {
  if (fs.existsSync(path.join(TS_HUB_DIR, ".ready"))) return TS_HUB_DIR;
  // Made in a folder of its own and renamed into place: node --test runs each file in a process of its own, and those
  // that start together must not read a copy that another is still making.
  const work = `${TS_HUB_DIR}.tmp-${process.pid}`;
  fs.rmSync(work, { recursive: true, force: true });
  fs.mkdirSync(work, { recursive: true });
  try {
    const git = (...args: string[]) => execFileSync("git", args, { cwd: work, stdio: ["ignore", "ignore", "inherit"] });
    git("init", "-q");
    git("fetch", "-q", "--depth", "1", repo, COMMIT);
    git("checkout", "-q", "FETCH_HEAD", "--", "apps/hub/src", "apps/hub/package.json", "packages/protocol");
    fs.rmSync(path.join(work, ".git"), { recursive: true, force: true });
    fs.writeFileSync(path.join(work, "package.json"), `${JSON.stringify({ private: true, type: "module" })}\n`);
    execFileSync("npm", ["install", "--no-audit", "--no-fund", "--no-save", `ws@${WS_VERSION}`], { cwd: work, stdio: ["ignore", "ignore", "inherit"] });
    const scope = path.join(work, "node_modules", "@gasho");
    fs.mkdirSync(scope, { recursive: true });
    fs.symlinkSync(path.join("..", "..", "packages", "protocol"), path.join(scope, "protocol"));
    fs.writeFileSync(path.join(work, ".ready"), `${COMMIT}\n`);
    // A rename onto a folder that is there fails: the copy that another process finished first is kept, and one left
    // without .ready by a run that was stopped (from before copies were renamed into place) is replaced.
    try {
      fs.renameSync(work, TS_HUB_DIR);
    } catch {
      if (!fs.existsSync(path.join(TS_HUB_DIR, ".ready"))) {
        fs.rmSync(TS_HUB_DIR, { recursive: true, force: true });
        fs.renameSync(work, TS_HUB_DIR);
      }
    }
  } finally {
    fs.rmSync(work, { recursive: true, force: true });
  }
  return TS_HUB_DIR;
}

if (import.meta.main) console.log(prepare());
