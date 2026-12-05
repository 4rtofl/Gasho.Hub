// Builds the screen that a release of gasho-hub carries in web/ (Gasho.Hub#4): 4rtofl/Gasho.Web at the commit in
// web/COMMIT is fetched into target/web/<commit>/, installed (npm ci) and built (npm run web:build) with its build
// named hub-<version>, and its apps/web/dist is copied to dist/web/ (WEB_DIR), where pack.ts takes it. The fetched copy
// is kept, so that building again only builds.
//
//   node scripts/web.ts [--version VERSION]      VERSION: the source's (version.ts) by default
//
// GASHO_WEB_REPO changes where Gasho.Web is fetched from (a local clone's path, say).
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { ROOT } from "./native.ts";
import { hubVersion, WEB_DIR } from "./pack.ts";

export const WEB_COMMIT = fs.readFileSync(path.join(ROOT, "web", "COMMIT"), "utf8").trim();

export function buildWeb(version = hubVersion(), repo = process.env.GASHO_WEB_REPO || "https://github.com/4rtofl/Gasho.Web.git"): void {
  if (!/^[0-9a-f]{40}$/.test(WEB_COMMIT)) throw new Error(`web/COMMIT is not a commit: ${WEB_COMMIT}`);
  const src = path.join(ROOT, "target", "web", WEB_COMMIT);
  if (!fs.existsSync(path.join(src, ".fetched"))) {
    fs.rmSync(src, { recursive: true, force: true });
    fs.mkdirSync(src, { recursive: true });
    const git = (...args: string[]) => execFileSync("git", args, { cwd: src, stdio: ["ignore", "ignore", "inherit"] });
    git("init", "-q");
    git("fetch", "-q", "--depth", "1", repo, WEB_COMMIT);
    git("checkout", "-q", "FETCH_HEAD");
    fs.writeFileSync(path.join(src, ".fetched"), `${WEB_COMMIT}\n`);
  }
  const npm = (...args: string[]) =>
    execFileSync("npm", args, { cwd: src, stdio: "inherit", env: { ...process.env, GASHO_WEB_BUILD: `hub-${version}` } });
  npm("ci", "--no-audit", "--no-fund");
  npm("run", "web:build");
  const dist = path.join(src, "apps", "web", "dist");
  for (const f of ["index.html", "build.json"]) {
    if (!fs.existsSync(path.join(dist, f))) throw new Error(`the screen built from Gasho.Web ${WEB_COMMIT} has no ${f}`);
  }
  fs.rmSync(WEB_DIR, { recursive: true, force: true });
  fs.mkdirSync(path.dirname(WEB_DIR), { recursive: true });
  fs.cpSync(dist, WEB_DIR, { recursive: true });
  console.log(`built the screen of Gasho.Web ${WEB_COMMIT.slice(0, 7)} (hub-${version}) in ${path.relative(process.cwd(), WEB_DIR)}`);
}

if (import.meta.main) {
  const args = process.argv.slice(2);
  const i = args.indexOf("--version");
  buildWeb(i >= 0 ? args[i + 1] : undefined);
}
