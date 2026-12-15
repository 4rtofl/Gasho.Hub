// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Builds a release of gasho-web (4rtofl/Gasho.Web) at the commit in tests/gasho-web/COMMIT, for the checks of install.sh
// and of the update (scripts/check-install.sh, scripts/check-update.sh), which install it as gasho.4rtofl.org/web/ would
// give it (scripts/serve-releases.ts --web). Its go/ and scripts/ are fetched into target/gasho-web/<commit>/; its own
// scripts/native.ts builds gasho-web (go is needed) and its scripts/pack.ts packs it, with a stand-in for the screen
// (a small index.html: the screen is not what these checks look at), into <out>/<version>/. It prints the version.
//
//   node scripts/gasho-web.ts [--out DIR] [--platform PLATFORM]...
//
// DIR is dist/web-releases; PLATFORM is this machine by default (darwin-arm64, linux-x64). GASHO_WEB_REPO fetches from
// elsewhere (a local clone).
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { ROOT } from "./native.ts";

export const COMMIT_FILE = path.join(ROOT, "tests", "gasho-web", "COMMIT");

function main(): void {
  const args = process.argv.slice(2);
  let out = path.join(ROOT, "dist", "web-releases");
  const platforms: string[] = [];
  for (let i = 0; i < args.length; i += 2) {
    if (args[i] === "--out" && args[i + 1]) out = path.resolve(args[i + 1]);
    else if (args[i] === "--platform" && args[i + 1]) platforms.push(args[i + 1]);
    else {
      console.error("usage: node scripts/gasho-web.ts [--out DIR] [--platform PLATFORM]...");
      process.exit(2);
    }
  }
  if (platforms.length === 0) platforms.push(`${process.platform}-${process.arch}`);
  const commit = fs.readFileSync(COMMIT_FILE, "utf8").trim();
  if (!/^[0-9a-f]{40}$/.test(commit)) throw new Error(`tests/gasho-web/COMMIT is not a commit: ${commit}`);
  const src = path.join(ROOT, "target", "gasho-web", commit);
  if (!fs.existsSync(path.join(src, ".ready"))) {
    fs.rmSync(src, { recursive: true, force: true });
    fs.mkdirSync(src, { recursive: true });
    const git = (...a: string[]) => execFileSync("git", a, { cwd: src, stdio: ["ignore", "ignore", "inherit"] });
    git("init", "-q");
    git("fetch", "-q", "--depth", "1", process.env.GASHO_WEB_REPO || "https://github.com/4rtofl/Gasho.Web.git", commit);
    git("checkout", "-q", "FETCH_HEAD", "--", "go", "scripts");
    fs.rmSync(path.join(src, ".git"), { recursive: true, force: true });
    fs.writeFileSync(path.join(src, "package.json"), `${JSON.stringify({ private: true, type: "module" })}\n`);
    fs.writeFileSync(path.join(src, ".ready"), `${commit}\n`);
  }
  fs.rmSync(path.join(src, "native"), { recursive: true, force: true });
  for (const p of platforms) execFileSync(process.execPath, ["scripts/native.ts", p], { cwd: src, stdio: ["ignore", 2, 2] });
  const web = path.join(src, "stub-web");
  fs.mkdirSync(web, { recursive: true });
  fs.writeFileSync(path.join(web, "index.html"), "<!doctype html><title>gasho-web</title>\n");
  fs.writeFileSync(path.join(web, "build.json"), `${JSON.stringify({ build: `gasho-web-${commit.slice(0, 7)}` })}\n`);
  execFileSync(process.execPath, ["scripts/pack.ts"], { cwd: src, stdio: ["ignore", 2, 2], env: { ...process.env, GASHO_WEB_DIR: web, GASHO_NATIVE_REQUIRED: "" } });
  const manifest = JSON.parse(fs.readFileSync(path.join(src, "dist", "release", "manifest.json"), "utf8")) as { version: string };
  const to = path.join(out, manifest.version);
  fs.rmSync(to, { recursive: true, force: true });
  fs.mkdirSync(out, { recursive: true });
  fs.cpSync(path.join(src, "dist", "release"), to, { recursive: true });
  console.log(manifest.version);
}

if (import.meta.main) main();
