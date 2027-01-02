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
// Beside the program, `build` writes what it was built from (HOST_SOURCE_FILE: the commit of Gasho.Daemon, and the crates
// of it that go in). native.ts and pack.ts take it into the release's manifest.json, and the plan of the next release
// (release.ts) compares that commit with the gitlink (compareDaemon, hostInputs): a change of Gasho.Daemon that goes into
// gasho-plugin-host is released without one of this repository (4rtofl/Gasho.Hub#398).
//
//   node scripts/plugin-host.ts ref                                   the commit (TITLE: the pull request's title);
//                                                                     ref=<commit> into $GITHUB_OUTPUT too
//   node scripts/plugin-host.ts build <platform> <daemon> <out>       builds it in Gasho.Daemon's checkout <daemon>
//                                                                     into <out>/gasho-plugin-host (GASHO_CARGO_PROFILE
//                                                                     ci: CI's lighter profile), with
//                                                                     <out>/gasho-plugin-host.json beside it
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
/** Beside the program (and in native/<platform>/): what it was built from, a HostSource as JSON. */
export const HOST_SOURCE_FILE = `${PLUGIN_HOST}.json`;
/** The tests' hub part, as `probe` puts it. */
export const PROBE = "hub-probe.wasm";
/**
 * Rust's target for each machine of a release: static on Linux (musl), as gasho-daemon is; on Windows too, with the C
 * runtime in it (RUSTFLAGS in build), which a new machine has not.
 */
export const RUST_TARGETS: Record<string, string> = {
  "darwin-arm64": "aarch64-apple-darwin",
  "linux-x64": "x86_64-unknown-linux-musl",
  "windows-x64": "x86_64-pc-windows-msvc",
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

/** What a gasho-plugin-host was built from: "pluginHost" of a release's manifest.json. */
export interface HostSource {
  /** The commit of Gasho.Daemon. */
  commit: string;
  /** The folders of the crates of Gasho.Daemon that go in: plugin-host, and its path dependencies. */
  crates: string[];
}

/** The HostSource in a manifest or a file, or undefined for anything else (a release from before it was recorded). */
export function parseHostSource(value: unknown): HostSource | undefined {
  const { commit, crates } = (value ?? {}) as Record<string, unknown>;
  if (typeof commit !== "string" || !/^[0-9a-f]{40}$/.test(commit)) return undefined;
  if (!Array.isArray(crates) || crates.length === 0 || !crates.every((c) => typeof c === "string" && c !== "")) return undefined;
  return { commit, crates };
}

/** What cratesOf reads of `cargo metadata --format-version 1`. */
export interface CargoMetadata {
  workspace_root: string;
  /** source: null for a crate of a path. */
  packages: { id: string; name: string; source: string | null; manifest_path: string }[];
  resolve: { nodes: { id: string; deps: { pkg: string; dep_kinds: { kind: string | null }[] }[] }[] };
}

/** The folders of plugin-host and of its path dependencies, all the way down, without those only the tests use. */
export function cratesOf(metadata: CargoMetadata): string[] {
  const packages = new Map(metadata.packages.map((p) => [p.id, p]));
  const nodes = new Map(metadata.resolve.nodes.map((n) => [n.id, n]));
  const host = metadata.packages.find((p) => p.name === PLUGIN_HOST && p.source === null);
  if (!host) throw new Error(`Gasho.Daemon has no ${PLUGIN_HOST}`);
  const ids = new Set([host.id]);
  // A set goes on to what is added to it while it is read.
  for (const id of ids) {
    for (const dep of nodes.get(id)?.deps ?? []) {
      if (packages.get(dep.pkg)?.source === null && dep.dep_kinds.some((k) => k.kind !== "dev")) ids.add(dep.pkg);
    }
  }
  return [...ids].map((id) => path.relative(metadata.workspace_root, path.dirname(packages.get(id)!.manifest_path))).sort();
}

/** What every crate of Gasho.Daemon is built with. */
const BUILT_WITH = /^(Cargo\.toml|Cargo\.lock|rust-toolchain\.toml|\.cargo\/.*)$/;
/**
 * What a crate's folder has that is not built into the program: its tests, the tests' components, its documents, and
 * what the Rust of protocol/src is generated from (protocol/schema and generate.sh). Anything else there counts.
 */
const NOT_BUILT = /^((tests|benches|examples|probe|schema)\/.*|[^/]+\.(md|sh))$/;

/**
 * Those of `files` (of Gasho.Daemon) that go into gasho-plugin-host, made of `crates`. Cargo.lock counts whole, though
 * it has the dependencies of gasho-daemon too: it seldom changes, and a release too many is better than a fix that
 * reaches nobody.
 */
export function hostInputs(files: string[], crates: string[]): string[] {
  return files.filter((f) => BUILT_WITH.test(f) || crates.some((c) => f.startsWith(`${c}/`) && !NOT_BUILT.test(f.slice(c.length + 1))));
}

/** What changed in Gasho.Daemon from one commit to another. */
export interface Compared {
  /** The second follows the first. When it does not, `files` is not what changed between them. */
  ahead: boolean;
  /** `files` has every file. */
  complete: boolean;
  files: string[];
}

/** The most files GitHub's compare gives: with as many, some may be left out. */
const COMPARE_FILES = 300;

/** What changed in Gasho.Daemon from `from` to `to`, in one request; undefined when one of them is not there (404). */
export async function compareDaemon(from: string, to: string, get: Get = fetchText): Promise<Compared | undefined> {
  let text: string;
  try {
    // The files come with the first page, whatever its number of commits.
    text = await get(`${API}/repos/${DAEMON_REPO}/compare/${from}...${to}?per_page=1`);
  } catch (e) {
    if (/\b404\b/.test(String(e))) return undefined;
    throw e;
  }
  const { status, files } = JSON.parse(text) as { status?: string; files?: { filename: string; previous_filename?: string }[] };
  return {
    ahead: status === "ahead" || status === "identical",
    complete: files !== undefined && files.length < COMPARE_FILES,
    files: (files ?? []).flatMap((f) => (f.previous_filename ? [f.filename, f.previous_filename] : [f.filename])),
  };
}

/** cargo's arguments to build it for platform (GASHO_CARGO_PROFILE: release, the default, or ci). */
export function cargoArgs(platform: string, env: NodeJS.ProcessEnv): string[] {
  const target = RUST_TARGETS[platform];
  if (!target) throw new Error(`gasho-plugin-host is not built for ${platform}`);
  const profile = env.GASHO_CARGO_PROFILE || "release";
  if (profile !== "release" && profile !== "ci") throw new Error(`GASHO_CARGO_PROFILE is ${profile}: it is release, ci or not set`);
  return ["build", ...(profile === "release" ? ["--release"] : ["--profile", profile]), "--locked", "-p", PLUGIN_HOST, "--target", target];
}

/** What the gasho-plugin-host built for platform in Gasho.Daemon's checkout daemon is made from. */
function hostSource(platform: string, daemon: string): HostSource {
  const read = (cmd: string, args: string[]) => execFileSync(cmd, args, { cwd: daemon, encoding: "utf8", stdio: ["ignore", "pipe", "inherit"], maxBuffer: 256 << 20 });
  const metadata = JSON.parse(read("cargo", ["metadata", "--format-version", "1", "--locked", "--filter-platform", RUST_TARGETS[platform]])) as CargoMetadata;
  return { commit: read("git", ["rev-parse", "HEAD"]).trim(), crates: cratesOf(metadata) };
}

/** Builds it in Gasho.Daemon's checkout daemon into out/, with what it was built from beside it. */
function build(platform: string, daemon: string, out: string): void {
  const args = cargoArgs(platform, process.env);
  execFileSync("rustup", ["target", "add", RUST_TARGETS[platform]], { stdio: "inherit", cwd: daemon });
  const env = { ...process.env, CARGO_TARGET_X86_64_PC_WINDOWS_MSVC_RUSTFLAGS: "-C target-feature=+crt-static" };
  execFileSync("cargo", args, { stdio: "inherit", cwd: daemon, env });
  const profile = args.includes("--release") ? "release" : args[args.indexOf("--profile") + 1];
  const targetDir = process.env.CARGO_TARGET_DIR ? path.resolve(daemon, process.env.CARGO_TARGET_DIR) : path.join(daemon, "target");
  fs.mkdirSync(out, { recursive: true });
  const program = platform.startsWith("windows-") ? `${PLUGIN_HOST}.exe` : PLUGIN_HOST;
  fs.copyFileSync(path.join(targetDir, RUST_TARGETS[platform], profile, program), path.join(out, program));
  fs.chmodSync(path.join(out, program), 0o755);
  const source = hostSource(platform, daemon);
  fs.writeFileSync(path.join(out, HOST_SOURCE_FILE), `${JSON.stringify(source)}\n`);
  console.log(`built ${path.join(out, program)} for ${platform} from Gasho.Daemon ${source.commit} (${source.crates.join(", ")})`);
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
