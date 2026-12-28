// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Signs the macOS gasho-hub with Apple's Developer ID and has Apple notarize it (4rtofl/Gasho.Epic#1046), as
// Gasho.Daemon's scripts/sign.ts does for gasho-daemon. It is signed with the hardened runtime, Apple's timestamp and an
// identifier that stays (org.4rtofl.gasho-hub), so that its designated requirement (`codesign -d -r-`) names the
// identifier and the team, not the certificate nor the program's hash: the same in every version, and with a renewed
// certificate. Gatekeeper takes it from a browser's download once Apple has notarized it (a lone program cannot have
// the ticket stapled to it: Gatekeeper asks Apple over the network).
//
// How it is signed (GASHO_SIGNING; native.ts signs darwin's build so):
//
//   (not set)   with every one of APPLE_SECRETS: Developer ID and notarized; a failure stops the build. Without one of
//               them, gasho-hub is left as the linker signed it (ad hoc), with a warning that names what is missing
//               (never a value): the release goes out all the same
//   trial       with a certificate made for this run (signed by itself) and thrown away with the keychain, with the
//               hardened runtime and no timestamp, not notarized: CI's (pull requests have none of the secrets)
//   ad-hoc      left as the linker signed it, with no warning
//
//   node scripts/sign.ts <dir>     signs <dir>/gasho-hub (and <dir>/gasho-plugin-host when it is there) so. One at a time: it changes the keychain search list while
//                                  it signs
import { execFileSync, spawnSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { PLUGIN_HOST, PLUGIN_HOST_IDENTIFIER } from "./plugin-host.ts";

export const IDENTIFIER = "org.4rtofl.gasho-hub";
/** The programs signed, and the identifier of each: gasho-hub, and gasho-plugin-host beside it when the build has it
 * (plugin-host.ts, 4rtofl/Gasho.Hub#335). */
export const SIGNED: Record<string, string> = { "gasho-hub": IDENTIFIER, [PLUGIN_HOST]: PLUGIN_HOST_IDENTIFIER };
/** The entitlements of the programs that need any: gasho-plugin-host runs the code wasmtime compiles, which the
 * hardened runtime refuses without them (the file says why each). */
export const ENTITLEMENTS: Record<string, string> = { [PLUGIN_HOST]: path.join(import.meta.dirname, "gasho-plugin-host.entitlements") };
/** Those gasho-plugin-host must have: allow-jit alone does not do on a Mac with System Integrity Protection on, since
 * wasmtime maps its code without MAP_JIT (4rtofl/Gasho.Epic#1319). */
const PLUGIN_HOST_ENTITLEMENTS = ["com.apple.security.cs.allow-jit", "com.apple.security.cs.allow-unsigned-executable-memory"];

/** The programs of SIGNED in dir, in its order: gasho-hub is needed. */
export function signedIn(dir: string): string[] {
  if (!fs.existsSync(path.join(dir, "gasho-hub"))) throw new Error(`no gasho-hub in ${dir} to sign`);
  return Object.keys(SIGNED).filter((name) => fs.existsSync(path.join(dir, name)));
}

/** What is wrong with the entitlements of gasho-plugin-host, as `codesign -d --entitlements -` says them. */
export function entitlementProblems(said: string): string[] {
  return PLUGIN_HOST_ENTITLEMENTS.filter((key) => {
    const k = key.replaceAll(".", "\\.");
    // The XML, or the list of newer codesigns.
    return !new RegExp(`<key>${k}</key>\\s*<true/>`).test(said) && !new RegExp(`\\[Key\\] ${k}\\s*\\n\\s*\\[Value\\]\\s*\\n\\s*\\[Bool\\] true`).test(said);
  }).map((key) => `it has not the entitlement ${key}`);
}

/** What `codesign -d --entitlements -` says of a program. */
export function entitlementsOf(file: string): string {
  const r = spawnSync("codesign", ["-d", "--entitlements", "-", file], { encoding: "utf8" });
  if (r.status !== 0) throw new Error(`codesign -d --entitlements ${file}: ${r.stderr.trim()}`);
  return r.stdout;
}
/** The Actions secrets of Developer ID and of Apple's notary service (docs/release.md「公開に要る設定」), as Gasho.Daemon and
 * Gasho.Senju name them. */
export const APPLE_SECRETS = [
  "APPLE_DEVELOPER_ID_P12",
  "APPLE_DEVELOPER_ID_PASSWORD",
  "APPLE_TEAM_ID",
  "APPLE_NOTARY_KEY",
  "APPLE_NOTARY_KEY_ID",
  "APPLE_NOTARY_ISSUER_ID",
] as const;
/** The intermediate certificate of Developer ID, which codesign puts into the signature when the Mac lacks it. */
const DEVELOPER_ID_CA = "https://www.apple.com/certificateauthority/DeveloperIDG2CA.cer";
/** The days a certificate of a trial lasts. */
const TRIAL_DAYS = 2;

export interface SigningKey {
  /** The .p12: a certificate for code signing and its key. */
  p12: Buffer;
  password: string;
}

export interface AppleKeys extends SigningKey {
  team: string;
  /** The App Store Connect API key (the .p8's text), its ID and its issuer's. */
  notaryKey: string;
  notaryKeyId: string;
  notaryIssuer: string;
}

/** Developer ID's keys from the environment, or the names of those missing (blank counts as missing). */
export function appleSigning(env: NodeJS.ProcessEnv = process.env): { keys: AppleKeys } | { missing: string[] } {
  const missing = APPLE_SECRETS.filter((name) => !env[name]?.trim());
  if (missing.length > 0) return { missing };
  const v = (name: (typeof APPLE_SECRETS)[number]) => env[name]!.trim();
  return {
    keys: {
      p12: Buffer.from(v("APPLE_DEVELOPER_ID_P12"), "base64"),
      // The password as it is: blanks may be part of it.
      password: env.APPLE_DEVELOPER_ID_PASSWORD!,
      team: v("APPLE_TEAM_ID"),
      notaryKey: v("APPLE_NOTARY_KEY"),
      notaryKeyId: v("APPLE_NOTARY_KEY_ID"),
      notaryIssuer: v("APPLE_NOTARY_ISSUER_ID"),
    },
  };
}

export type Signing = { kind: "developer-id"; keys: AppleKeys } | { kind: "trial" } | { kind: "ad-hoc"; warning?: string };

/** How darwin's build is signed (GASHO_SIGNING, above). */
export function signingOf(env: NodeJS.ProcessEnv = process.env): Signing {
  const mode = env.GASHO_SIGNING ?? "";
  if (mode === "trial") return { kind: "trial" };
  if (mode === "ad-hoc") return { kind: "ad-hoc" };
  if (mode !== "") throw new Error(`GASHO_SIGNING is ${mode}: it is trial, ad-hoc or not set`);
  const apple = appleSigning(env);
  return "keys" in apple ? { kind: "developer-id", keys: apple.keys } : { kind: "ad-hoc", warning: unsignedWarning(apple.missing) };
}

/** The warning of a release left signed ad hoc (a workflow command: GitHub Actions shows it on the run). It names the
 * secrets missing, never a value. */
export function unsignedWarning(missing: string[]): string {
  return `::warning title=gasho-hub is not signed with Developer ID::The Actions secrets ${missing.join(", ")} ${missing.length === 1 ? "is" : "are"} not set, so darwin-arm64's gasho-hub is released signed ad hoc and not notarized: Gatekeeper stops it when a browser downloaded it (docs/release.md, 署名).`;
}

/** The designated requirement of a program signed with Developer ID by team, with the identifier. */
export function developerIdRequirement(identifier: string, team: string): string {
  return `designated => identifier "${identifier}" and anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] /* exists */ and certificate leaf[field.1.2.840.113635.100.6.1.13] /* exists */ and certificate leaf[subject.OU] = ${team}`;
}

/** What is wrong with a designated requirement for one of Developer ID (team's, the identifier's), or undefined. The
 * team is said with quotes or without them (codesign quotes one that starts with a digit). */
export function developerIdProblem(requirement: string | undefined, identifier: string, team: string): string | undefined {
  const want = [developerIdRequirement(identifier, team), developerIdRequirement(identifier, `"${team}"`)];
  if (requirement !== undefined && want.includes(requirement)) return undefined;
  return `its designated requirement is ${requirement ?? "(none)"}, not ${want[0]}`;
}

/** What is wrong with a designated requirement for one of a trial's certificate (any, or the one of hash), or undefined. */
export function trialProblem(requirement: string | undefined, identifier: string, hash?: string): string | undefined {
  const leaf = hash ? hash.toLowerCase() : "[0-9a-f]{40}";
  const re = new RegExp(`^designated => identifier "${identifier.replaceAll(".", "\\.")}" and certificate leaf = H"${leaf}"$`);
  if (requirement !== undefined && re.test(requirement)) return undefined;
  return `its designated requirement is ${requirement ?? "(none)"}, not identifier "${identifier}" and certificate leaf = H"${hash?.toLowerCase() ?? "<SHA-1>"}"`;
}

/** What is wrong with a signature as `codesign -dv --verbose=4` says it (its stderr): the hardened runtime for both; and
 * for Developer ID, its certificate, team and Apple's timestamp. */
export function signatureProblems(details: string, developerId: boolean, team?: string): string[] {
  const problems: string[] = [];
  const flags = /^CodeDirectory .*\bflags=(0x[0-9a-f]+)\(([^)]*)\)/m.exec(details);
  if (!flags || (Number.parseInt(flags[1], 16) & 0x10000) === 0) problems.push(`it has no hardened runtime (flags=${flags ? `${flags[1]}(${flags[2]})` : "?"}, not 0x10000(runtime))`);
  if (developerId) {
    if (!/^Authority=Developer ID Application: /m.test(details)) problems.push("it is not signed by a Developer ID Application certificate (no Authority=Developer ID Application: …)");
    if (!/^Timestamp=/m.test(details)) problems.push("it has no timestamp of Apple's (no Timestamp=…)");
    const said = /^TeamIdentifier=(.*)$/m.exec(details)?.[1];
    if (team !== undefined && said !== team) problems.push(`its team is ${said ?? "(none)"}, not ${team}`);
  }
  return problems;
}

/** The program's designated requirement, as `codesign -d -r-` says it ("designated => …"; "# designated => cdhash …"
 * for one signed ad hoc, which has only the one implied). */
export function designated(file: string): string | undefined {
  const out = execFileSync("codesign", ["-d", "-r-", file], { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
  return out.split("\n").find((l) => /^(# )?designated => /.test(l));
}

/** What `codesign -dv --verbose=4` says of the program (on its stderr). */
export function details(file: string): string {
  const r = spawnSync("codesign", ["-dv", "--verbose=4", file], { encoding: "utf8" });
  if (r.status !== 0) throw new Error(`codesign -dv ${file}: ${r.stderr.trim()}`);
  return r.stderr;
}

/** What is wrong with the signature of a program (its requirement and its details), as signed in mode. */
export function signedProblems(file: string, identifier: string, mode: "trial" | "developer-id", opts: { team?: string; hash?: string } = {}): string[] {
  const requirement = designated(file);
  const problem = mode === "developer-id" ? developerIdProblem(requirement, identifier, opts.team ?? "") : trialProblem(requirement, identifier, opts.hash);
  return [...(problem ? [problem] : []), ...signatureProblems(details(file), mode === "developer-id", opts.team)];
}

/** codesign's arguments to sign file: the hardened runtime, the identifier, the entitlements (a plist) when it needs any,
 * and Apple's timestamp or none. */
export function codesignArgs(file: string, identifier: string, hash: string, keychain: string, timestamp: boolean, entitlements?: string): string[] {
  return [
    "--force",
    "--options",
    "runtime",
    timestamp ? "--timestamp" : "--timestamp=none",
    "--identifier",
    identifier,
    ...(entitlements ? ["--entitlements", entitlements] : []),
    "--keychain",
    keychain,
    "--sign",
    hash,
    file,
  ];
}

/** The App Store Connect API key notarytool signs in with: the .p8's file, its ID and its issuer's. */
export interface NotaryAuth {
  key: string;
  keyId: string;
  issuer: string;
}

/** How long notarytool waits for Apple's answer. */
const NOTARY_TIMEOUT = "30m";

/** xcrun's arguments for notarytool: submit the zip `what` and wait for the answer, or the log of the submission `what`. */
export function notarytoolArgs(command: "submit" | "log", what: string, auth: NotaryAuth): string[] {
  const keys = ["--key", auth.key, "--key-id", auth.keyId, "--issuer", auth.issuer];
  if (command === "log") return ["notarytool", "log", what, ...keys];
  return ["notarytool", "submit", what, ...keys, "--wait", "--timeout", NOTARY_TIMEOUT, "--output-format", "json"];
}

/** The submission's ID and status, from what `notarytool submit --output-format json` printed. */
export function notaryResult(out: string): { id?: string; status: string } {
  const json = out.slice(out.indexOf("{"), out.lastIndexOf("}") + 1);
  try {
    const r = JSON.parse(json) as { id?: unknown; status?: unknown };
    return { id: typeof r.id === "string" ? r.id : undefined, status: typeof r.status === "string" ? r.status : "unknown" };
  } catch {
    return { status: "unknown" };
  }
}

function security(...args: string[]): string {
  return execFileSync("security", args, { encoding: "utf8", stdio: ["ignore", "pipe", "inherit"] });
}

/** The user's keychain search list. */
function searchList(): string[] {
  return [...security("list-keychains", "-d", "user").matchAll(/"([^"]*)"/g)].map((m) => m[1]);
}

/** Makes a certificate for code signing, signed by itself, and its .p12 in dir (a trial's: it lasts TRIAL_DAYS). */
function trialKey(dir: string): SigningKey {
  const at = (f: string) => path.join(dir, f);
  fs.writeFileSync(
    at("certificate.cnf"),
    "[req]\ndistinguished_name = dn\nx509_extensions = ext\nprompt = no\n[dn]\nCN = Gasho Hub (trial)\n[ext]\nbasicConstraints = critical, CA:false\nkeyUsage = critical, digitalSignature\nextendedKeyUsage = critical, codeSigning\n",
  );
  const password = crypto.randomBytes(24).toString("base64url");
  fs.writeFileSync(at("trial-password"), password, { mode: 0o600 });
  const openssl = (...args: string[]) => execFileSync("openssl", args, { stdio: ["ignore", "ignore", "pipe"] });
  openssl("req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", String(TRIAL_DAYS), "-config", at("certificate.cnf"), "-keyout", at("key.pem"), "-out", at("certificate.pem"));
  fs.chmodSync(at("key.pem"), 0o600);
  // The ciphers macOS's `security import` reads: it does not read what OpenSSL 3 and later make by default ("MAC
  // verification failed").
  openssl("pkcs12", "-export", "-inkey", at("key.pem"), "-in", at("certificate.pem"), "-name", "Gasho Hub (trial)", "-out", at("trial.p12"), "-passout", `file:${at("trial-password")}`, "-certpbe", "PBE-SHA1-3DES", "-keypbe", "PBE-SHA1-3DES", "-macalg", "sha1");
  const key = { p12: fs.readFileSync(at("trial.p12")), password };
  for (const f of ["key.pem", "trial.p12", "trial-password"]) fs.rmSync(at(f));
  return key;
}

/**
 * Signs each of SIGNED in dir with key ("developer-id": the AppleKeys, with Apple's timestamp; "trial": a certificate
 * made here), in a keychain of its own that is removed afterwards, and checks each signature (signedProblems). Throws
 * on any failure.
 */
export function sign(dir: string, how: { kind: "developer-id"; keys: AppleKeys } | { kind: "trial" }): void {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-signing-"));
  const keychain = path.join(tmp, "signing.keychain-db");
  const pass = crypto.randomBytes(16).toString("hex");
  try {
    const key = how.kind === "developer-id" ? how.keys : trialKey(tmp);
    fs.writeFileSync(path.join(tmp, "signing.p12"), key.p12, { mode: 0o600 });
    security("create-keychain", "-p", pass, keychain);
    security("set-keychain-settings", keychain);
    security("unlock-keychain", "-p", pass, keychain);
    security("import", path.join(tmp, "signing.p12"), "-k", keychain, "-P", key.password, "-T", "/usr/bin/codesign");
    fs.rmSync(path.join(tmp, "signing.p12"));
    if (how.kind === "developer-id") {
      // Without it, a Mac that lacks it puts no chain into the signature. A runner has it: go on without it.
      const ca = path.join(tmp, "DeveloperIDG2CA.cer");
      if (spawnSync("curl", ["-fsS", "-o", ca, DEVELOPER_ID_CA], { stdio: "inherit" }).status === 0) {
        spawnSync("security", ["import", ca, "-k", keychain], { stdio: "ignore" });
      } else {
        console.log(`sign.ts: could not fetch ${DEVELOPER_ID_CA}; going on with the Mac's own`);
      }
    }
    // codesign may use the key without asking.
    security("set-key-partition-list", "-S", "apple-tool:,apple:,codesign:", "-s", "-k", pass, keychain);
    const identities = [...security("find-identity", "-p", "codesigning", keychain).matchAll(/^\s*\d+\) ([0-9A-F]{40}) "([^"]*)"/gm)];
    const identity = how.kind === "developer-id" ? identities.find((m) => m[2].startsWith("Developer ID Application: ")) : identities[0];
    if (!identity) throw new Error(how.kind === "developer-id" ? "APPLE_DEVELOPER_ID_P12 has no Developer ID Application certificate with its key" : "the trial's .p12 has no certificate for code signing with its key");
    const hash = identity[1];
    // codesign finds a certificate macOS does not trust only in a keychain of the search list (--keychain alone: "no
    // identity found"); the list is put back whatever happens. Meanwhile a signal does not end this process before
    // that (Ctrl+C stops codesign, which fails).
    const saved = searchList();
    const wait = () => {};
    process.on("SIGINT", wait).on("SIGTERM", wait);
    try {
      security("list-keychains", "-d", "user", "-s", keychain, ...saved);
      for (const name of signedIn(dir)) {
        execFileSync("codesign", codesignArgs(path.join(dir, name), SIGNED[name], hash, keychain, how.kind === "developer-id", ENTITLEMENTS[name]), { stdio: "inherit" });
      }
    } finally {
      security("list-keychains", "-d", "user", "-s", ...saved);
      process.off("SIGINT", wait).off("SIGTERM", wait);
    }
    for (const name of signedIn(dir)) {
      const file = path.join(dir, name);
      execFileSync("codesign", ["--verify", "--strict", "--verbose=2", file], { stdio: "inherit" });
      const problems = signedProblems(file, SIGNED[name], how.kind, how.kind === "developer-id" ? { team: how.keys.team } : { hash });
      if (ENTITLEMENTS[name]) problems.push(...entitlementProblems(entitlementsOf(file)));
      if (problems.length > 0) throw new Error(`${file} was signed, but ${problems.join("; ")}`);
      console.log(`signed ${path.relative(process.cwd(), file)} (${how.kind}): ${designated(file)}`);
    }
  } finally {
    try {
      security("delete-keychain", keychain);
    } catch {
      // Not made: nothing to remove.
    }
    fs.rmSync(tmp, { recursive: true, force: true });
  }
}

/** Has Apple notarize the programs of SIGNED in dir (signed with Developer ID): throws, with Apple's log, unless it is
 * Accepted. The programs are not changed (nothing can be stapled to them). */
export function notarize(dir: string, keys: AppleKeys): void {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-notary-"));
  try {
    const keyFile = path.join(tmp, "AuthKey.p8");
    const auth = { key: keyFile, keyId: keys.notaryKeyId, issuer: keys.notaryIssuer };
    fs.writeFileSync(keyFile, keys.notaryKey.endsWith("\n") ? keys.notaryKey : `${keys.notaryKey}\n`, { mode: 0o600 });
    const programs = path.join(tmp, "programs");
    fs.mkdirSync(programs);
    const names = signedIn(dir);
    for (const name of names) fs.copyFileSync(path.join(dir, name), path.join(programs, name));
    const zip = path.join(tmp, "notarize.zip");
    execFileSync("ditto", ["-c", "-k", "--keepParent", programs, zip], { stdio: "inherit" });
    console.log(`sign.ts: submitting ${names.join(", ")} to Apple's notary service (this takes some minutes)`);
    const r = spawnSync("xcrun", notarytoolArgs("submit", zip, auth), { encoding: "utf8", stdio: ["ignore", "pipe", "inherit"] });
    const result = notaryResult(r.stdout ?? "");
    if (result.status !== "Accepted") {
      console.error(r.stdout);
      if (result.id) spawnSync("xcrun", notarytoolArgs("log", result.id, auth), { stdio: ["ignore", "inherit", "inherit"] });
      throw new Error(`Apple did not notarize ${names.join(", ")}: ${result.status}${result.id ? ` (${result.id})` : ""}`);
    }
    console.log(`notarized ${names.join(", ")}: ${result.id}`);
  } finally {
    fs.rmSync(tmp, { recursive: true, force: true });
  }
}

/** Signs darwin's build in dir as GASHO_SIGNING says (above). On another machine than a Mac it is left as Go's linker
 * signed it, unless Developer ID's keys are given (a release needs a Mac). */
export function signRelease(dir: string, env: NodeJS.ProcessEnv = process.env): void {
  const how = signingOf(env);
  if (how.kind === "ad-hoc") {
    if (how.warning) console.log(how.warning);
    return;
  }
  if (process.platform !== "darwin") {
    if (how.kind === "developer-id") throw new Error("gasho-hub is signed with Developer ID on a Mac only (codesign, notarytool)");
    console.log("sign.ts: gasho-hub is left signed ad hoc: codesign is macOS's");
    return;
  }
  sign(dir, how);
  if (how.kind === "developer-id") notarize(dir, how.keys);
  else console.log("sign.ts: a trial: signed with a certificate made for this run, and not notarized");
}

if (import.meta.main) {
  const args = process.argv.slice(2);
  if (args.length !== 1) {
    console.error("usage: node scripts/sign.ts <dir>");
    process.exit(2);
  }
  signRelease(path.resolve(args[0]));
}
