// Builds gasho-hub into native/<platform>-<arch>/ (the platform and the CPU as Node.js names them), where pack.ts takes
// it into the tarball of each machine, as Gasho.Daemon's scripts/native.ts does. Needs cargo (and rustup, for a release
// target).
//
//   node scripts/native.ts                       for this machine
//   node scripts/native.ts <platform>-<arch>     for one of RELEASE_TARGETS (the release builds each on a runner of its
//                                                own: .github/workflows/release.yml)
import { execFileSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";

export const ROOT = path.resolve(import.meta.dirname, "..");
export const NATIVE_DIR = path.join(ROOT, "native");
/** The program of a release, in each folder of native/ (and at the top of each tarball, beside web/). */
export const BINARY = "gasho-hub";
/** Beside the program: the sourceHash it was built from. */
export const SOURCE_FILE = "source";
/** The machines a release has a tarball for (as Node.js names them), and Rust's target for each. */
export const RELEASE_TARGETS: Record<string, string> = {
  "darwin-arm64": "aarch64-apple-darwin",
  // musl, linked statically: it runs whatever glibc the machine has.
  "linux-x64": "x86_64-unknown-linux-musl",
};
/** What the program is built from (files under the folders included). */
const SOURCES = ["Cargo.toml", "Cargo.lock", "build.rs", "src", "database"];

/** A hash of the program's source, so that no program built from another source gets into a release. */
export function sourceHash(root = ROOT): string {
  const h = crypto.createHash("sha256");
  const walk = (rel: string) => {
    const full = path.join(root, rel);
    if (fs.statSync(full).isDirectory()) {
      for (const e of fs.readdirSync(full).sort()) walk(path.posix.join(rel, e));
    } else {
      h.update(`${rel}\0`).update(fs.readFileSync(full)).update("\0");
    }
  };
  for (const s of SOURCES) walk(s);
  return h.digest("hex");
}

function build(platform: string, target: string | undefined): void {
  if (target) execFileSync("rustup", ["target", "add", target], { stdio: "inherit", cwd: ROOT });
  execFileSync("cargo", ["build", "--release", "--locked", ...(target ? ["--target", target] : [])], { stdio: "inherit", cwd: ROOT });
  const targetDir = process.env.CARGO_TARGET_DIR ? path.resolve(ROOT, process.env.CARGO_TARGET_DIR) : path.join(ROOT, "target");
  const dir = path.join(NATIVE_DIR, platform);
  fs.mkdirSync(dir, { recursive: true });
  fs.copyFileSync(path.join(targetDir, ...(target ? [target] : []), "release", BINARY), path.join(dir, BINARY));
  fs.chmodSync(path.join(dir, BINARY), 0o755);
  // A build that cargo took from another copy of this source (next-release.ts) says another version.
  if (platform === `${process.platform}-${process.arch}`) {
    const said = execFileSync(path.join(dir, BINARY), ["version"], { encoding: "utf8" }).trim();
    const want = /^pub const VERSION: &str = "([^"]*)";$/m.exec(fs.readFileSync(path.join(ROOT, "src", "lib.rs"), "utf8"))?.[1];
    if (said !== want) throw new Error(`the gasho-hub built says ${said}, not ${want}: build it again after cargo clean -p gasho-hub`);
  }
  fs.writeFileSync(path.join(dir, SOURCE_FILE), `${sourceHash()}\n`);
  console.log(`built ${path.relative(process.cwd(), path.join(dir, BINARY))}`);
}

if (import.meta.main) {
  const platform = process.argv[2];
  if (platform === undefined) {
    build(`${process.platform}-${process.arch}`, undefined);
  } else if (RELEASE_TARGETS[platform]) {
    build(platform, RELEASE_TARGETS[platform]);
  } else {
    console.error(`usage: node scripts/native.ts [${Object.keys(RELEASE_TARGETS).join(" | ")}]`);
    process.exit(2);
  }
}
