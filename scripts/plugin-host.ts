// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// gasho-plugin-host, which runs the hub parts of plugins of plugin API 2 beside gasho-hub (4rtofl/Gasho.Epic#1176,
// 4rtofl/Gasho.Hub#335), is Gasho.Daemon's program (its crate plugin-host/), but no part of gasho-daemon's release: a
// release of gasho-hub builds it from Gasho.Daemon and puts it beside gasho-hub in each tarball (pack.ts), signed (and
// notarized) with it on darwin (native.ts, sign.ts, with the entitlements allow-jit and
// allow-unsigned-executable-memory). It is built from the commit Gasho.Epic's main points its submodule Gasho.Daemon
// at (the gitlink), as the release of gasho-hub is from Gasho.Hub's.
// A pull request's CI builds it from the head of Gasho.Daemon's open pull request of the same Epic (the one its title
// ends with; of a branch of Gasho.Daemon, never of a fork) while there is one, else from the gitlink of the Epic's
// branch (epic/<number>) when it moved Gasho.Daemon, else from main's: a change of the two repositories in one Epic is
// tried together.
//
//   node scripts/plugin-host.ts ref                                   the commit (TITLE: the pull request's title);
//                                                                     ref=<commit> into $GITHUB_OUTPUT too
//   node scripts/plugin-host.ts build <platform> <daemon> <out>       builds it in Gasho.Daemon's checkout <daemon>
//                                                                     into <out>/gasho-plugin-host (GASHO_CARGO_PROFILE
//                                                                     ci: CI's lighter profile)
//   node scripts/plugin-host.ts probe <daemon> <out>                  builds the tests' hub part (plugin-host/probe)
//                                                                     into <out>/hub-probe.wasm, which
//                                                                     `gasho-plugin-host check` runs
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";

export const PLUGIN_HOST = "gasho-plugin-host";
/** Its identifier in the signature (Gasho.Daemon's sign.ts names it so too). */
export const PLUGIN_HOST_IDENTIFIER = "org.4rtofl.gasho-plugin-host";
export const DAEMON_REPO = "4rtofl/Gasho.Daemon";
const EPIC_REPO = "4rtofl/Gasho.Epic";
/** The tests' hub part, as `probe` puts it. */
export const PROBE = "hub-probe.wasm";
/** Rust's target for each machine of a release: static on Linux (musl), as gasho-daemon is. */
export const RUST_TARGETS: Record<string, string> = {
  "darwin-arm64": "aarch64-apple-darwin",
  "linux-x64": "x86_64-unknown-linux-musl",
};
const API = "https://api.github.com";

/** The Epic a pull request's title ends with: …（4rtofl/Gasho.Epic#<number>）. */
export function parentOf(title: string): number | undefined {
  const m = /（4rtofl\/Gasho\.Epic#(\d+)）\s*$/.exec(title);
  return m ? Number(m[1]) : undefined;
}

type Get = (url: string) => Promise<string>;

async function fetchText(url: string): Promise<string> {
  const token = process.env.GH_TOKEN || process.env.GITHUB_TOKEN;
  const res = await fetch(url, {
    headers: { Accept: "application/vnd.github+json", ...(token ? { Authorization: `Bearer ${token}` } : {}) },
    signal: AbortSignal.timeout(30_000),
  });
  if (!res.ok) throw new Error(`${url}: ${res.status} ${res.statusText}`);
  return res.text();
}

/** The commit a branch of Gasho.Epic points Gasho.Daemon at; undefined for a branch there is not (404). */
async function gitlink(get: Get, branch: string, needed: boolean): Promise<string | undefined> {
  let text: string;
  try {
    text = await get(`${API}/repos/${EPIC_REPO}/contents/Gasho.Daemon?ref=${branch}`);
  } catch (e) {
    if (!needed && /\b404\b/.test(String(e))) return undefined;
    throw e;
  }
  const sha = (JSON.parse(text) as { sha?: unknown }).sha;
  if (typeof sha !== "string" || !/^[0-9a-f]{40}$/.test(sha)) throw new Error(`Gasho.Epic ${branch}'s gitlink of Gasho.Daemon is not a commit: ${String(sha)}`);
  return sha;
}

/** The commit of Gasho.Daemon gasho-plugin-host is built from, and where it was read (above). */
export async function daemonRef(opts: { get?: Get; title?: string } = {}): Promise<{ ref: string; from: string }> {
  const get = opts.get ?? fetchText;
  const main = (await gitlink(get, "main", true))!;
  const parent = parentOf(opts.title ?? "");
  if (parent === undefined) return { ref: main, from: "Gasho.Epic main" };
  type Pull = { number: number; title: string; head: { sha: string; repo?: { full_name?: string } | null } };
  const pulls = JSON.parse(await get(`${API}/repos/${DAEMON_REPO}/pulls?state=open&per_page=100`)) as Pull[];
  // Only a branch of Gasho.Daemon itself: anyone can open one from a fork with the same title, and this CI would build
  // and run its code.
  const sub = pulls.find((p) => p.head.repo?.full_name === DAEMON_REPO && parentOf(p.title) === parent);
  if (sub) return { ref: sub.head.sha, from: `${DAEMON_REPO}#${sub.number}` };
  const epic = await gitlink(get, `epic/${parent}`, false);
  if (epic && epic !== main) return { ref: epic, from: `Gasho.Epic epic/${parent}` };
  return { ref: main, from: "Gasho.Epic main" };
}

/** cargo's arguments to build it for platform (GASHO_CARGO_PROFILE: release, the default, or ci). */
export function cargoArgs(platform: string, env: NodeJS.ProcessEnv): string[] {
  const target = RUST_TARGETS[platform];
  if (!target) throw new Error(`gasho-plugin-host is not built for ${platform}`);
  const profile = env.GASHO_CARGO_PROFILE || "release";
  if (profile !== "release" && profile !== "ci") throw new Error(`GASHO_CARGO_PROFILE is ${profile}: it is release, ci or not set`);
  return ["build", ...(profile === "release" ? ["--release"] : ["--profile", profile]), "--locked", "-p", PLUGIN_HOST, "--target", target];
}

/** Builds it in Gasho.Daemon's checkout daemon into out/. */
function build(platform: string, daemon: string, out: string): void {
  const args = cargoArgs(platform, process.env);
  execFileSync("rustup", ["target", "add", RUST_TARGETS[platform]], { stdio: "inherit", cwd: daemon });
  execFileSync("cargo", args, { stdio: "inherit", cwd: daemon });
  const profile = args.includes("--release") ? "release" : args[args.indexOf("--profile") + 1];
  const targetDir = process.env.CARGO_TARGET_DIR ? path.resolve(daemon, process.env.CARGO_TARGET_DIR) : path.join(daemon, "target");
  fs.mkdirSync(out, { recursive: true });
  fs.copyFileSync(path.join(targetDir, RUST_TARGETS[platform], profile, PLUGIN_HOST), path.join(out, PLUGIN_HOST));
  fs.chmodSync(path.join(out, PLUGIN_HOST), 0o755);
  console.log(`built ${path.join(out, PLUGIN_HOST)} for ${platform}`);
}

/** Builds the tests' hub part of Gasho.Daemon (plugin-host/probe, for wasm32-wasip3) into out/. */
function probe(daemon: string, out: string): void {
  const manifest = path.join("plugin-host", "probe", "Cargo.toml");
  execFileSync("cargo", ["build", "--release", "--locked", "--target", "wasm32-wasip3", "--manifest-path", manifest], { stdio: "inherit", cwd: daemon });
  fs.mkdirSync(out, { recursive: true });
  fs.copyFileSync(path.join(daemon, "plugin-host", "probe", "target", "wasm32-wasip3", "release", "gasho_hub_probe.wasm"), path.join(out, PROBE));
  console.log(`built ${path.join(out, PROBE)}`);
}

async function main(): Promise<void> {
  const [command, ...args] = process.argv.slice(2);
  if (command === "ref" && args.length === 0) {
    const { ref, from } = await daemonRef({ title: process.env.TITLE });
    console.log(`gasho-plugin-host: Gasho.Daemon ${ref} (${from})`);
    if (process.env.GITHUB_OUTPUT) fs.appendFileSync(process.env.GITHUB_OUTPUT, `ref=${ref}\n`);
  } else if (command === "build" && args.length === 3) {
    build(args[0], path.resolve(args[1]), path.resolve(args[2]));
  } else if (command === "probe" && args.length === 2) {
    probe(path.resolve(args[0]), path.resolve(args[1]));
  } else {
    console.error("usage: node scripts/plugin-host.ts ref | build <platform> <daemon> <out> | probe <daemon> <out>");
    process.exit(2);
  }
}

if (import.meta.main) await main();
