// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Publishes gasho-hub to the GitHub Releases of this repository, as Gasho.Daemon's scripts/release.ts does for
// gasho-daemon (Gasho.Hub#4): the workflow .github/workflows/release.yml runs it. A release is made only from the commit
// 4rtofl/Gasho.Epic's main points its submodule Gasho.Hub at (its gitlink, 4rtofl/Gasho.Epic#232), not from the head of
// main: pull requests merged into main are released once the pull request of Gasho.Epic that takes them is merged and
// moves the gitlink. The plan reads the gitlink from GITLINK_URL (GASHO_GITLINK_URL overrides it: an http(s) URL whose
// JSON has the commit in .sha, with GH_TOKEN or GITHUB_TOKEN as its Authorization when set, or a file: URL holding the
// 40 hex digits or {"sha": "..."}); when it cannot be read, the plan stops and nothing is released.
//
// gasho-hub is released when what goes into it changed from its last tag (hub-v<version>) to the gitlink; without any
// tag yet, it is released at the version in the gitlink's source (its first release, 1.0.0: a version with a release
// already, or older than the newest release, stops the plan). When the last tag is not an ancestor of the gitlink (the
// gitlink is behind it, as while moving to these rules), or when the gitlink's commit is from before these rules (its
// release.ts does not read GASHO_GITLINK_URL: the jobs after plan run the scripts of that commit, which would push the
// version to main), nothing is released and the plan ends well: the next run looks again.
//
// gasho-plugin-host, in the same tarballs, is built from Gasho.Daemon at the commit Gasho.Epic's main points its
// submodule Gasho.Daemon at (plugin-host.ts). manifest.json of a release says that commit and the crates that went in
// ("pluginHost"), and the plan compares it with the commit of now: when what goes into gasho-plugin-host changed, or that
// cannot be told, gasho-hub is released (z up) with no change of this repository (4rtofl/Gasho.Hub#398). A last release
// without the record is released from once. When this repository changed, that is not looked at: it is released anyway.
//
// Versions are x.y.z. The apps of Gasho share x.y, the series: 4rtofl/Gasho.Epic keeps it in versions.json
// ({"series": "1.3", "issue": 6}: the series, and the issue of Gasho.Epic that set it), and raises it when it merges a
// feature (y) or a large change (x) (4rtofl/Gasho.Epic#6). The plan reads it from VERSIONS_URL (GASHO_VERSIONS_URL
// overrides it, with a URL or a file) and compares it with x.y of the last tag:
//   - newer: the release is <series>.0, even with no change here (also when x goes up: 1.2.3 → 2.0.0)
//   - the same: z goes up when what goes into gasho-hub changed, and nothing is released otherwise
//   - older, or not readable: the plan stops (nothing is released until the series is fixed)
// The labels of pull requests do not touch the version. Pull requests do not write it either: the release writes it
// into the source as it builds (version.ts: the line `var Version` of go/internal/version/version.go, which gasho-hub
// says to `version` and an update checks) and tags the gitlink's commit as it is. Nothing is pushed to main: the
// version in main's source stays older, and the tag wins.
//
// A release is made as a draft, given all its files, and then published: a version counts as released when its release
// is published (not a draft). A tag pushed without a published release (a run that failed after the push) is published
// by the next run, alone, built from the tag with its version written; a draft left by a failed run is deleted and made again.
//
//   node scripts/release.ts plan          what to release, or the tag still to publish (also fine to run by hand)
//   node scripts/release.ts apply         writes the version to build (the new one, or the pending tag's) into the source (not committed)
//   node scripts/release.ts pack          builds the files of the release (pack.ts) and checks their version
//   node scripts/release.ts tag           tags the gitlink's commit with the new version and pushes the tag alone
//   node scripts/release.ts publish       makes the release of $TAG with the files in dist/release and publishes it
//   node scripts/release.ts notes <tag>   prints what the release of <tag> says (to look at it by hand)
//
// The steps after plan read the plan from $PLAN. In GitHub Actions, plan and tag write their results to
// $GITHUB_OUTPUT. The program for each machine is built before pack (scripts/native.ts), from the commit the plan chose
// (ref), with the version apply wrote. The screen is gasho-web's (4rtofl/Gasho.Web), released apart (Gasho.Hub#29).
// With HUB_PRERELEASE=true (the Actions variable), the release is a pre-release. The release says the pull request of
// Gasho.Epic that moved the gitlink, when it can be told. What a pull request's description says under its heading
// "## リリースの文" (up to the next heading of that level) goes into the release that has it, under the list of pull
// requests: what those who update need to know (a port to open, a version to go through first).
import { execFileSync, spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { MANIFEST, OUT, pack, readManifest, releaseFiles } from "./pack.ts";
import { compareDaemon, type Compared, DAEMON_REPO, daemonRef, type HostSource, hostInputs, parseHostSource, PLUGIN_HOST } from "./plugin-host.ts";
import { VERSION_FILE, versionOf, writeVersion as writeVersionIn } from "./version.ts";
import { ROOT } from "./native.ts";

export const TAG_PREFIX = "hub-v";
/** Where the series (x.y) of the apps is kept (4rtofl/Gasho.Epic#14); GASHO_VERSIONS_URL overrides it. */
export const VERSIONS_URL = "https://raw.githubusercontent.com/4rtofl/Gasho.Epic/main/versions.json";
/** The repository whose main says which commit is released, and its submodule of this repository. */
export const EPIC_REPO = "4rtofl/Gasho.Epic";
export const SUBMODULE = "Gasho.Hub";
/** Its submodule of Gasho.Daemon, whose commit gasho-plugin-host is built from. */
const DAEMON_SUBMODULE = "Gasho.Daemon";
/** The variable that overrides GITLINK_URL; a release.ts that reads it makes releases from the gitlink. */
export const GITLINK_ENV = "GASHO_GITLINK_URL";
const RELEASE_SCRIPT = "scripts/release.ts";
/** The script that writes the record of gasho-plugin-host into a release, and the name it has there. */
const PACK_SCRIPT = "scripts/pack.ts";
const HOST_RECORD = "pluginHost";
/** Where the gitlink of Gasho.Hub on Gasho.Epic's main is read (its .sha); GASHO_GITLINK_URL overrides it. */
export const GITLINK_URL = `https://api.github.com/repos/${EPIC_REPO}/contents/${SUBMODULE}`;
/** What goes into a release: a change under these paths releases it. */
export const SOURCES = [
  "go/go.mod",
  "go/go.sum",
  "go/cmd",
  "go/internal",
  "scripts/pack.ts",
  "scripts/native.ts",
  "scripts/plugin-host.ts",
  "scripts/sign.ts",
  "scripts/gasho-plugin-host.entitlements",
  "scripts/install.sh",
];

export type Bump = "series" | "patch" | "first";

/** versions.json of 4rtofl/Gasho.Epic: the x.y the apps share, and the issue of Gasho.Epic that set it. */
export interface Series {
  series: string;
  issue: number;
}

/** The pull request of Gasho.Epic that moved the gitlink (Gasho.Daemon's, for a release made for its change alone). */
export interface EpicPull {
  number: number;
  title: string;
}

export interface Plan {
  /** The commit the plan was made on: the gitlink of Gasho.Hub on Gasho.Epic's main. */
  base: string;
  /** What this run builds and publishes from: `base` (with the new version written), or the tag still to publish. */
  ref: string;
  /** The commit of Gasho.Daemon this run builds gasho-plugin-host from, when it builds anything. */
  daemon?: string;
  release?: { from: string; version: string; tag: string; bump: Bump; why: string; pulls: number[]; series: Series; epic?: EpicPull };
  /** A tag without a published release (a run that failed after the tag was pushed): this run publishes only it. */
  pending?: string;
}

/**
 * The version this run builds, which apply writes into the source and pack checks: the new release's, or the pending
 * tag's (its commit says the version of main as it was, not the tag's: the version is never committed). None when there
 * is nothing to build.
 */
export function buildVersion(plan: Plan): string | undefined {
  return plan.release?.version ?? plan.pending?.slice(TAG_PREFIX.length);
}

export function parseVersion(version: string): [number, number, number] {
  const m = /^(\d+)\.(\d+)\.(\d+)$/.exec(version);
  if (!m) throw new Error(`not a version of the form x.y.z: ${version}`);
  return [Number(m[1]), Number(m[2]), Number(m[3])];
}

/** The series in versions.json, checked: x.y, and the number of an issue. */
export function parseSeries(text: string): Series {
  let value: unknown;
  try {
    value = JSON.parse(text);
  } catch (e) {
    throw new Error(`versions.json is not JSON: ${e instanceof Error ? e.message : String(e)}`);
  }
  const { series, issue } = (value ?? {}) as Record<string, unknown>;
  if (typeof series !== "string" || !/^\d+\.\d+$/.test(series)) throw new Error(`versions.json: "series" is not x.y: ${JSON.stringify(series)}`);
  if (typeof issue !== "number" || !Number.isInteger(issue) || issue <= 0) throw new Error(`versions.json: "issue" is not the number of an issue: ${JSON.stringify(issue)}`);
  return { series, issue };
}

/** Reads versions.json from `source` (a URL, or a file), with `get` for a URL (replaced in the tests). */
export async function readSeries(source: string, get: (url: string) => Promise<string> = fetchText): Promise<Series> {
  const text = /^https?:\/\//.test(source) ? await get(source) : fs.readFileSync(source, "utf8");
  return parseSeries(text);
}

/** The commit in what the gitlink's source gives: 40 hex digits, or JSON with them in .sha. */
export function parseGitlink(text: string): string {
  const trimmed = text.trim();
  let sha: unknown = trimmed;
  if (!/^[0-9a-f]{40}$/.test(trimmed)) {
    try {
      sha = ((JSON.parse(trimmed) ?? {}) as Record<string, unknown>).sha;
    } catch {
      throw new Error(`the gitlink is neither a commit nor JSON: ${JSON.stringify(trimmed.slice(0, 80))}`);
    }
  }
  if (typeof sha !== "string" || !/^[0-9a-f]{40}$/.test(sha)) throw new Error(`the gitlink is not a commit: ${JSON.stringify(sha)}`);
  return sha;
}

/**
 * Reads the gitlink from `source`: an http(s) URL (with `get`, replaced in the tests), or a file: URL. GH_TOKEN or
 * GITHUB_TOKEN, when set, goes with an http(s) URL as its Authorization.
 */
export async function readGitlink(source: string, get: (url: string, headers: Record<string, string>) => Promise<string> = fetchText): Promise<string> {
  if (/^https?:\/\//.test(source)) {
    const token = process.env.GH_TOKEN || process.env.GITHUB_TOKEN;
    const headers: Record<string, string> = { Accept: "application/vnd.github+json", ...(token ? { Authorization: `Bearer ${token}` } : {}) };
    return parseGitlink(await get(source, headers));
  }
  if (source.startsWith("file:")) return parseGitlink(fs.readFileSync(new URL(source), "utf8"));
  throw new Error(`not an http(s) or file: URL: ${source}`);
}

/** The source of the gitlink: GASHO_GITLINK_URL, or GITLINK_URL. */
export function gitlinkSource(): string {
  return process.env[GITLINK_ENV] || GITLINK_URL;
}

async function fetchText(url: string, headers: Record<string, string> = {}): Promise<string> {
  const res = await fetch(url, { headers, signal: AbortSignal.timeout(30_000) });
  if (!res.ok) throw new Error(`${url}: ${res.status} ${res.statusText}`);
  return res.text();
}

/** The x.y of a version, compared as a version x.y.0. */
function seriesOf(version: string): string {
  const [x, y] = parseVersion(version);
  return `${x}.${y}`;
}

/**
 * The version after `last` under `series`: <series>.0 when the series is newer than x.y of `last` (with or without a
 * change), z up when it is the same and something `changed`, none when nothing changed. A series older than `last`
 * throws: the release stops.
 */
export function nextVersion(last: string, series: string, changed: boolean): { version: string; bump: Bump } | undefined {
  const [x, y, z] = parseVersion(last);
  const order = compareVersions(`${series}.0`, `${x}.${y}.0`);
  if (order < 0) throw new Error(`the series ${series} is older than the last version ${last}`);
  if (order > 0) return { version: `${series}.0`, bump: "series" };
  return changed ? { version: `${x}.${y}.${z + 1}`, bump: "patch" } : undefined;
}

/** Why a release has its version: the series it went up to (and the issue of Gasho.Epic that set it), or a fix. */
export function why(bump: Bump, version: string, series?: Series): string {
  if (bump === "first") return "最初の公開";
  if (bump === "patch") return "修正";
  const xy = seriesOf(version);
  return series?.series === xy ? `系列 ${xy}。4rtofl/Gasho.Epic#${series.issue}` : `系列 ${xy}`;
}

export function compareVersions(a: string, b: string): number {
  const va = parseVersion(a);
  const vb = parseVersion(b);
  return va[0] - vb[0] || va[1] - vb[1] || va[2] - vb[2];
}

/** The newest of the tags `<prefix><x.y.z>`, older than `below` when given; other tags with the prefix are ignored. */
export function latestTag(tags: string[], prefix: string, below?: string): string | undefined {
  const versions = tags
    .filter((t) => t.startsWith(prefix) && /^\d+\.\d+\.\d+$/.test(t.slice(prefix.length)))
    .map((t) => t.slice(prefix.length))
    .filter((v) => below === undefined || compareVersions(v, below) < 0);
  versions.sort(compareVersions);
  const last = versions.at(-1);
  return last === undefined ? undefined : prefix + last;
}

export interface Pull {
  number: number;
  title: string;
  labels: string[];
  /** The pull request's description (null when it has none). */
  body?: string | null;
}

/** The heading of a pull request's description whose section goes into the release. */
export const NOTES_HEADING = "リリースの文";

/** The section of a pull request's description under "## リリースの文", trimmed; "" when it has none. */
export function notesSection(body: string | null | undefined): string {
  const lines = (body ?? "").replace(/\r\n/g, "\n").split("\n");
  const start = lines.findIndex((l) => l.trim() === `## ${NOTES_HEADING}`);
  if (start < 0) return "";
  const rest = lines.slice(start + 1);
  let fenced = false;
  const end = rest.findIndex((l) => {
    if (/^\s*(```|~~~)/.test(l)) fenced = !fenced;
    return !fenced && /^#{1,2}\s/.test(l);
  });
  return (end < 0 ? rest : rest.slice(0, end)).join("\n").trim();
}

/**
 * What a release says: how the version went up (with the issue of Gasho.Epic that set the series, when it went up and
 * `series` is that series), the commit of Gasho.Daemon its gasho-plugin-host was built from, and the pull requests merged
 * since the tag before it (`only`: nothing of this repository changed since then).
 */
export function releaseNotes(version: string, from: string | undefined, pulls: Pull[], series?: Series, epic?: EpicPull, host?: { commit: string; only: boolean }): string {
  const by = (epic ? `\n${EPIC_REPO}#${epic.number} ${epic.title} から出した。\n` : "") + (host ? `\n${PLUGIN_HOST} は ${DAEMON_REPO}@${host.commit} からビルドした。\n` : "");
  if (from === undefined) return `gasho-hub ${version}（最初の公開）\n${by}`;
  const up = seriesOf(version) !== seriesOf(from);
  const reason = why(up ? "series" : "patch", version, series);
  const list = pulls.length ? pulls.map((p) => `- #${p.number} ${p.title}`).join("\n") : up ? "なし" : host?.only ? `なし（${PLUGIN_HOST} のビルドし直し）` : "なし（main に直接入った変更）";
  const notes = pulls.map((p) => ({ p, text: notesSection(p.body) })).filter((n) => n.text !== "");
  const told = notes.map((n) => (notes.length > 1 ? `### #${n.p.number} ${n.p.title}\n\n${n.text}` : n.text)).join("\n\n");
  return `gasho-hub ${from} → ${version}（${reason}）\n${by}\n## マージした PR\n\n${list}\n${told ? `\n## お知らせ\n\n${told}\n` : ""}`;
}

/** The source of versions.json: GASHO_VERSIONS_URL (a URL or a file), or VERSIONS_URL. */
function versionsSource(): string {
  return process.env.GASHO_VERSIONS_URL || VERSIONS_URL;
}

/** The series, or the plan stops: nothing is released without it. */
async function series(): Promise<Series> {
  const source = versionsSource();
  try {
    const s = await readSeries(source);
    console.log(`series ${s.series} (4rtofl/Gasho.Epic#${s.issue}) from ${source}`);
    return s;
  } catch (e) {
    fail(`the series could not be read from ${source}, so nothing is released: ${e instanceof Error ? e.message : String(e)}`);
  }
}

/** What the plan reads from outside: replaced in the tests. */
export interface PlanDeps {
  /** The repository the plan looks at. */
  root: string;
  /** The commit Gasho.Epic's main points Gasho.Hub at (its gitlink). */
  gitlink(): Promise<string>;
  series(): Promise<Series>;
  /** The versions with a published release. */
  published(): string[];
  /** The merged pull requests of the commits in a range `<a>..<b>`. */
  pulls(range: string): Pull[];
  /** The pull request of Gasho.Epic that moved the gitlink of `submodule` to its commit, if it can be told. */
  epic(submodule: string): EpicPull | undefined;
  /** The commit Gasho.Epic's main points Gasho.Daemon at. */
  daemon(): Promise<string>;
  /** What the gasho-plugin-host of the published release of `tag` was built from; undefined when it does not say. */
  pluginHost(tag: string): HostSource | undefined;
  /** What changed in Gasho.Daemon between two commits; undefined when one of them is not there. */
  compare(from: string, to: string): Promise<Compared | undefined>;
}

/** Reads the gitlink, or the plan stops: nothing is released without it. */
async function gitlinkOrStop(read: () => Promise<string>): Promise<string> {
  const source = gitlinkSource();
  try {
    const sha = await read();
    console.log(`gitlink ${sha} from ${source}`);
    return sha;
  } catch (e) {
    fail(`the gitlink of Gasho.Hub could not be read from ${source}, so nothing is released: ${e instanceof Error ? e.message : String(e)}`);
  }
}

/** Makes sure `sha` is a commit of the repository at `root`, fetching it from origin when it is not there yet. */
function haveCommit(root: string, sha: string): void {
  const has = () => spawnSync("git", ["cat-file", "-e", `${sha}^{commit}`], { cwd: root }).status === 0;
  if (has()) return;
  spawnSync("git", ["fetch", "--quiet", "origin", sha], { cwd: root, stdio: ["ignore", "inherit", "inherit"] });
  if (!has()) fail(`the gitlink ${sha} is not a commit of this repository, so nothing is released`);
}

/** Whether the release.ts of `commit` makes releases from the gitlink: it reads GASHO_GITLINK_URL. */
function fromGitlink(root: string, commit: string): boolean {
  const show = spawnSync("git", ["show", `${commit}:${RELEASE_SCRIPT}`], { cwd: root, encoding: "utf8", maxBuffer: 64 << 20 });
  return show.status === 0 && show.stdout.includes(GITLINK_ENV);
}

/** Reads the commit of Gasho.Daemon to build gasho-plugin-host from, or the plan stops. */
async function daemonOrStop(read: () => Promise<string>): Promise<string> {
  try {
    return await read();
  } catch (e) {
    fail(`the gitlink of Gasho.Daemon could not be read, so nothing is released: ${e instanceof Error ? e.message : String(e)}`);
  }
}

/**
 * Why the gasho-plugin-host of the last release (`tag`) is to be built again from `daemon`, or undefined when nothing
 * that goes into it changed. What cannot be told counts as a change; what could not be asked stops the plan.
 */
async function hostChange(deps: PlanDeps, tag: string, base: string, daemon: string): Promise<string | undefined> {
  let last: HostSource | undefined;
  let compared: Compared | undefined;
  try {
    last = deps.pluginHost(tag);
    if (last && last.commit !== daemon) compared = await deps.compare(last.commit, daemon);
  } catch (e) {
    fail(`what changed in ${PLUGIN_HOST} since ${tag} could not be read, so nothing is released: ${e instanceof Error ? e.message : String(e)}`);
  }
  if (!last) {
    // Only when the release made from the gitlink's commit will say it (its pack.ts): otherwise every run would release
    // it again.
    const show = spawnSync("git", ["show", `${base}:${PACK_SCRIPT}`], { cwd: deps.root, encoding: "utf8", maxBuffer: 64 << 20 });
    if (show.status === 0 && show.stdout.includes(HOST_RECORD)) return `${tag} does not say what it was built from`;
    console.log(`${PLUGIN_HOST}: ${tag} does not say what it was built from, and a release from the gitlink ${base.slice(0, 7)} would not either; it is left until the gitlink moves on`);
    return undefined;
  }
  const range = `${last.commit.slice(0, 7)} → ${daemon.slice(0, 7)}`;
  if (last.commit === daemon) {
    console.log(`${PLUGIN_HOST}: Gasho.Daemon is still at ${daemon.slice(0, 7)}`);
    return undefined;
  }
  if (!compared) return `Gasho.Daemon ${range}: one of them is not there to compare`;
  if (!compared.ahead) return `Gasho.Daemon ${range}: the second does not follow the first`;
  const files = hostInputs(compared.files, last.crates);
  if (files.length) return `Gasho.Daemon ${range}: ${files.slice(0, 5).join(", ")}${files.length > 5 ? ` and ${files.length - 5} more` : ""}`;
  if (!compared.complete) return `Gasho.Daemon ${range}: too many files changed to tell`;
  console.log(`${PLUGIN_HOST}: nothing that goes into it changed (Gasho.Daemon ${range})`);
  return undefined;
}

function isAncestor(root: string, a: string, b: string): boolean {
  return spawnSync("git", ["merge-base", "--is-ancestor", a, b], { cwd: root }).status === 0;
}

export async function makePlan(deps: PlanDeps = defaultDeps()): Promise<Plan> {
  const { root } = deps;
  const git = (...args: string[]) => gitIn(root, ...args);
  const base = await gitlinkOrStop(deps.gitlink);
  haveCommit(root, base);
  // The jobs after plan run the scripts of the commit they build. One from before these rules would push its version to
  // main (its `commit`): nothing is released from it, and the plan ends well until the gitlink moves past it.
  if (!fromGitlink(root, base)) {
    console.log(`gasho-hub: the gitlink ${base.slice(0, 7)} is from before releases were made from the gitlink (its ${RELEASE_SCRIPT} does not read ${GITLINK_ENV}); nothing is released until it moves on`);
    return { base, ref: base };
  }
  const tags = git("tag", "--list").split("\n").filter(Boolean);
  const tag = latestTag(tags, TAG_PREFIX);
  const published = deps.published();
  const current = await deps.series();
  const versionAt = (commit: string) => versionOf(git("show", `${commit}:${VERSION_FILE}`));
  if (!tag) {
    // Its first release: the version in its source, as it is (nothing to compare with), in the series.
    const version = versionAt(base);
    if (seriesOf(version) !== current.series) fail(`${version} in ${VERSION_FILE} is not in the series ${current.series}`);
    if (published.includes(version)) fail(`${TAG_PREFIX}${version} has a release already (made by hand?): write a newer version in ${VERSION_FILE}`);
    const newest = [...published].sort(compareVersions).at(-1);
    if (newest && compareVersions(version, newest) < 0) fail(`${version} is older than the release ${TAG_PREFIX}${newest}: write a newer version in ${VERSION_FILE}`);
    console.log(`gasho-hub: no tag yet; first release ${version}`);
    const epic = deps.epic(SUBMODULE);
    return { base, ref: base, daemon: await daemonOrStop(deps.daemon), release: { from: "", version, tag: TAG_PREFIX + version, bump: "first", why: why("first", version), pulls: [], series: current, ...(epic ? { epic } : {}) } };
  }
  const from = tag.slice(TAG_PREFIX.length);
  // The programs carry the version: one run builds them from one commit. A tag left unpublished goes first, alone.
  if (!published.includes(from)) {
    console.log(`${tag}: tagged but its release is not published yet; publishing it, and what is new in the next run`);
    return { base, ref: tag, daemon: await daemonOrStop(deps.daemon), pending: tag };
  }
  // The gitlink is behind the last tag (or off its line): a release from it would go back. Wait for it to move on.
  if (!isAncestor(root, tag, base)) {
    console.log(`gasho-hub: ${tag} is not an ancestor of the gitlink ${base.slice(0, 7)}; nothing is released until the gitlink moves past it`);
    return { base, ref: base };
  }
  const source = versionAt(base);
  if (source !== from) console.log(`::warning::gasho-hub: the source says ${source}, the last tag ${tag}; the tag wins`);
  const changed = git("diff", "--name-only", tag, base, "--", ...SOURCES).split("\n").filter(Boolean);
  const daemon = await daemonOrStop(deps.daemon);
  let next: ReturnType<typeof nextVersion>;
  let host: string | undefined;
  try {
    next = nextVersion(from, current.series, changed.length > 0);
  } catch (e) {
    fail(`${e instanceof Error ? e.message : String(e)} (${tag}): fix versions.json of 4rtofl/Gasho.Epic; nothing is released`);
  }
  if (!next) {
    host = await hostChange(deps, tag, base, daemon);
    if (host) next = nextVersion(from, current.series, true);
  }
  if (!next) {
    console.log(`gasho-hub: no change from ${tag} to the gitlink ${base.slice(0, 7)}, and the series is still ${current.series}`);
    return { base, ref: base };
  }
  const { version, bump } = next;
  const pulls = changed.length ? deps.pulls(`${tag}..${base}`) : [];
  const epic = deps.epic(host ? DAEMON_SUBMODULE : SUBMODULE);
  console.log(`gasho-hub: ${from} → ${version} (${bump === "series" ? `series ${current.series}` : bump}; ${changed.length} files changed${host ? `; ${PLUGIN_HOST}: ${host}` : ""}; pull requests ${pulls.map((p) => `#${p.number}`).join(", ") || "none"}${epic ? `; 4rtofl/Gasho.Epic#${epic.number}` : ""})`);
  return {
    base,
    ref: base,
    daemon,
    release: {
      from,
      version,
      tag: TAG_PREFIX + version,
      bump,
      why: why(bump, version, current),
      pulls: pulls.map((p) => p.number),
      series: current,
      ...(epic ? { epic } : {}),
    },
  };
}

function defaultDeps(): PlanDeps {
  return {
    root: ROOT,
    gitlink: () => readGitlink(gitlinkSource()),
    series,
    published: publishedVersions,
    pulls: pullRequests,
    epic: epicPull,
    daemon: async () => (await daemonRef()).ref,
    // The record is in the release itself, which is not changed once published.
    pluginHost: (tag) => parseHostSource((JSON.parse(run("gh", ["release", "download", tag, "--pattern", MANIFEST, "--output", "-"])) as Record<string, unknown>)[HOST_RECORD]),
    compare: (from, to) => compareDaemon(from, to),
  };
}

/**
 * The pull request of Gasho.Epic whose merge last moved the gitlink of `submodule` on its main, read with gh. It is only
 * told in the release: when it cannot be read, the release goes without it.
 */
function epicPull(submodule: string): EpicPull | undefined {
  if (process.env.GASHO_GITLINK_URL) return undefined;
  const commit = spawnSync("gh", ["api", `repos/${EPIC_REPO}/commits?path=${submodule}&sha=main&per_page=1`, "--jq", ".[0].sha"], { cwd: ROOT, encoding: "utf8" });
  const sha = commit.status === 0 ? commit.stdout.trim() : "";
  const gh = sha ? spawnSync("gh", ["api", `repos/${EPIC_REPO}/commits/${sha}/pulls`, "--jq", "[.[] | select(.merged_at != null) | {number, title}] | .[0]"], { cwd: ROOT, encoding: "utf8" }) : undefined;
  if (!gh || gh.status !== 0 || !gh.stdout.trim() || gh.stdout.trim() === "null") {
    console.log(`::warning::the pull request of ${EPIC_REPO} that moved the gitlink could not be told; the release goes without it`);
    return undefined;
  }
  const p = JSON.parse(gh.stdout) as EpicPull;
  return { number: p.number, title: p.title };
}

/** The merged pull requests of the commits in `range` that touch the sources. A commit pushed to main directly has none. */
function pullRequests(range: string): Pull[] {
  const shas = git("log", "--format=%H", range, "--", ...SOURCES).split("\n").filter(Boolean);
  const pulls = new Map<number, Pull>();
  for (const sha of shas) {
    const args = ["api", `repos/{owner}/{repo}/commits/${sha}/pulls`, "--jq", "[.[] | select(.merged_at != null) | {number, title, labels: [.labels[].name], body}]"];
    const gh = spawnSync("gh", args, { cwd: ROOT, encoding: "utf8" });
    if (gh.status !== 0) {
      if (/No commit found/.test(gh.stderr)) {
        console.log(`::warning::${sha.slice(0, 7)} is not on GitHub; it counts as a fix`);
        continue;
      }
      fail(`gh ${args.join(" ")} failed: ${gh.stderr || gh.error?.message}`);
    }
    for (const p of JSON.parse(gh.stdout) as Pull[]) pulls.set(p.number, p);
  }
  return [...pulls.values()].sort((a, b) => a.number - b.number);
}

interface Release {
  tagName: string;
  isDraft: boolean;
}

function releases(): Release[] {
  const out = run("gh", ["release", "list", "--limit", "1000", "--json", "tagName,isDraft"]);
  return (JSON.parse(out) as Release[]).filter((r) => r.tagName.startsWith(TAG_PREFIX));
}

/** The versions with a published release (not a draft). */
function publishedVersions(): string[] {
  return releases()
    .filter((r) => !r.isDraft)
    .map((r) => r.tagName.slice(TAG_PREFIX.length))
    .filter((v) => /^\d+\.\d+\.\d+$/.test(v));
}

function writeVersion(version: string): void {
  try {
    writeVersionIn(ROOT, version);
  } catch (e) {
    fail(e instanceof Error ? e.message : String(e));
  }
}

function build(version: string): void {
  const manifest = pack();
  if (manifest.version !== version) fail(`built gasho-hub ${manifest.version}, not ${version}`);
}

/**
 * Tags the gitlink's commit (the plan's base, built with the version written but not committed) with the new version,
 * and pushes the tag alone: nothing goes to main.
 */
function tagRelease(plan: Plan): string {
  const r = plan.release;
  if (!r) return "";
  if (git("rev-parse", "HEAD") !== plan.base) fail("HEAD is not the commit the plan was made on");
  const others = git("diff", "--name-only", "HEAD").split("\n").filter((f) => f && f !== VERSION_FILE);
  if (others.length) fail(`files other than the version changed: ${others.join(", ")}`);
  git("tag", r.tag, plan.base);
  run("git", ["push", "origin", `refs/tags/${r.tag}`], "inherit");
  console.log(`pushed ${r.tag} on ${plan.base.slice(0, 7)}`);
  return r.tag;
}

/**
 * What the release of `tag` says, from the tag before it (the newest older one in its history), with the commit of
 * Gasho.Daemon its gasho-plugin-host was built from (`daemon`, of the manifest.json to publish). The issue of
 * Gasho.Epic that set the series is the plan's ($PLAN) when it made this tag; else versions.json's, if its series is
 * still the tag's x.y (without it, the release says only the series).
 */
async function notesOf(tag: string, daemon?: string): Promise<string> {
  const version = tag.slice(TAG_PREFIX.length);
  const tags = git("tag", "--list", "--merged", tag).split("\n").filter(Boolean);
  const previous = latestTag(tags, TAG_PREFIX, version);
  const from = previous?.slice(TAG_PREFIX.length);
  let set: Series | undefined;
  const planned = process.env.PLAN ? (JSON.parse(process.env.PLAN) as Plan).release : undefined;
  const ours = planned?.tag === tag ? planned : undefined;
  if (from !== undefined && seriesOf(from) !== seriesOf(version)) {
    if (ours) set = ours.series;
    else {
      try {
        set = await readSeries(versionsSource());
      } catch (e) {
        console.log(`::warning::the series could not be read (${e instanceof Error ? e.message : String(e)}); the release of ${tag} says only its x.y`);
      }
    }
  }
  const host = daemon ? { commit: daemon, only: previous !== undefined && git("diff", "--name-only", previous, tag, "--", ...SOURCES) === "" } : undefined;
  return releaseNotes(version, from, previous ? pullRequests(`${previous}..${tag}`) : [], set, ours?.epic, host);
}

/**
 * Makes the release of `tag` with the files pack.ts built in dist/release, from the tag's commit (the checkout: a tag
 * of an earlier run is published by a run of its own), as a draft, and publishes it once all its files are there.
 */
async function publish(tag: string): Promise<void> {
  const version = tag.slice(TAG_PREFIX.length);
  const existing = releases().find((r) => r.tagName === tag);
  if (existing && !existing.isDraft) {
    console.log(`${tag} is already published`);
    return;
  }
  if (git("rev-parse", "HEAD") !== git("rev-parse", `${tag}^{commit}`)) fail(`the files were built from ${git("rev-parse", "--short", "HEAD")}, not from ${tag}`);
  const manifest = readManifest();
  if (manifest.version !== version) fail(`dist/release is of ${manifest.version}, not ${version}`);
  if (existing) {
    console.log(`${tag}: deleting the draft a failed run left`);
    run("gh", ["release", "delete", tag, "--yes"], "inherit");
  }
  const notes = path.join(fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-notes-")), "notes.md");
  fs.writeFileSync(notes, await notesOf(tag, manifest.pluginHost?.commit));
  const prerelease = process.env.HUB_PRERELEASE === "true";
  const files = releaseFiles(manifest).map((f) => path.join(OUT, f));
  run("gh", ["release", "create", tag, "--draft", "--verify-tag", "--title", `gasho-hub ${version}`, "--notes-file", notes, ...(prerelease ? ["--prerelease"] : []), ...files], "inherit");
  run("gh", ["release", "edit", tag, "--draft=false"], "inherit");
  console.log(`published ${tag}${prerelease ? " (pre-release)" : ""}: ${releaseFiles(manifest).join(", ")}`);
}

function git(...args: string[]): string {
  return gitIn(ROOT, ...args);
}

function gitIn(root: string, ...args: string[]): string {
  return run("git", args, "pipe", root).trim();
}

function run(cmd: string, args: string[], stdio: "pipe" | "inherit" = "pipe", cwd = ROOT): string {
  return execFileSync(cmd, args, { cwd, encoding: "utf8", stdio: stdio === "inherit" ? "inherit" : ["ignore", "pipe", "inherit"], maxBuffer: 64 << 20 }) ?? "";
}

function fail(message: string): never {
  throw new Error(message);
}

function output(values: Record<string, string>): void {
  const file = process.env.GITHUB_OUTPUT;
  if (!file) return;
  fs.appendFileSync(file, Object.entries(values).map(([k, v]) => `${k}=${v}\n`).join(""));
}

function planFromEnv(): Plan {
  const text = process.env.PLAN;
  if (!text) fail("PLAN is not set: give it what plan wrote");
  return JSON.parse(text) as Plan;
}

if (import.meta.main) {
  const step = process.argv[2];
  if (step === "plan") {
    const plan = await makePlan();
    console.log(JSON.stringify(plan, null, 2));
    output({
      plan: JSON.stringify(plan),
      release: String(plan.release !== undefined),
      todo: String(plan.release !== undefined || plan.pending !== undefined),
      pending: plan.pending ?? "",
      ref: plan.ref,
      base: plan.base,
      daemon: plan.daemon ?? "",
    });
  } else if (step === "apply") {
    const version = buildVersion(planFromEnv());
    if (version) {
      writeVersion(version);
      console.log(`gasho-hub: wrote ${version}`);
    }
  } else if (step === "pack") {
    const version = buildVersion(planFromEnv());
    if (version) build(version);
  } else if (step === "tag") {
    output({ tag: tagRelease(planFromEnv()) });
  } else if (step === "publish") {
    const tag = process.env.TAG;
    if (!tag) fail("TAG is not set: give it the tag to publish");
    await publish(tag);
  } else if (step === "notes" && process.argv[3]) {
    process.stdout.write(await notesOf(process.argv[3]));
  } else {
    console.error("usage: node scripts/release.ts plan | apply | pack | tag | publish | notes <tag>");
    process.exit(2);
  }
}
