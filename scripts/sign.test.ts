// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// How macOS's gasho-hub is signed and notarized (sign.ts): node --test scripts/. Signing itself runs on macOS only (with
// a certificate made for the test): Developer ID's and Apple's notary service need the release's secrets.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { test } from "node:test";
import { APPLE_SECRETS, appleSigning, codesignArgs, designated, ENTITLEMENTS, entitlementProblems, signatureProblems, developerIdProblem, developerIdRequirement, IDENTIFIER, notarytoolArgs, notaryResult, SIGNED, signedIn, signRelease, signedProblems, signingOf, trialProblem, unsignedWarning } from "./sign.ts";

const ROOT = path.resolve(import.meta.dirname, "..");
const TEAM = "ABCDE12345";
const ALL: Record<string, string> = {
  APPLE_DEVELOPER_ID_P12: Buffer.from("the p12").toString("base64"),
  APPLE_DEVELOPER_ID_PASSWORD: " pass word ",
  APPLE_TEAM_ID: TEAM,
  APPLE_NOTARY_KEY: "-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----",
  APPLE_NOTARY_KEY_ID: "KEY1234567",
  APPLE_NOTARY_ISSUER_ID: "00000000-1111-2222-3333-444444444444",
};

test("gasho-hub is signed with its own identifier, and the six secrets are named as Gasho.Daemon's and Gasho.Senju's", () => {
  // gasho-plugin-host beside it, with its own (4rtofl/Gasho.Hub#335).
  assert.deepEqual(SIGNED, { "gasho-hub": "org.4rtofl.gasho-hub", "gasho-plugin-host": "org.4rtofl.gasho-plugin-host" });
  assert.equal(IDENTIFIER, "org.4rtofl.gasho-hub");
  assert.deepEqual([...APPLE_SECRETS], ["APPLE_DEVELOPER_ID_P12", "APPLE_DEVELOPER_ID_PASSWORD", "APPLE_TEAM_ID", "APPLE_NOTARY_KEY", "APPLE_NOTARY_KEY_ID", "APPLE_NOTARY_ISSUER_ID"]);
});

test("Developer ID's keys are read when all six are set, and the missing ones are named otherwise", () => {
  const all = appleSigning(ALL);
  assert.ok("keys" in all);
  assert.equal(all.keys.p12.toString(), "the p12");
  assert.equal(all.keys.password, " pass word ");
  assert.equal(all.keys.team, TEAM);
  assert.equal(all.keys.notaryKeyId, "KEY1234567");
  assert.equal(all.keys.notaryIssuer, "00000000-1111-2222-3333-444444444444");
  assert.deepEqual(appleSigning({}), { missing: [...APPLE_SECRETS] });
  // A blank one (a secret that is not set gives "" to the job) is missing.
  assert.deepEqual(appleSigning({ ...ALL, APPLE_NOTARY_KEY: "", APPLE_TEAM_ID: "  " }), { missing: ["APPLE_TEAM_ID", "APPLE_NOTARY_KEY"] });
});

test("without every secret, gasho-hub is left ad hoc with a warning that names the missing ones and no value", () => {
  assert.equal(signingOf(ALL).kind, "developer-id");
  const none = signingOf({});
  assert.equal(none.kind, "ad-hoc");
  assert.match((none as { warning: string }).warning, /^::warning title=gasho-hub is not signed with Developer ID::The Actions secrets APPLE_DEVELOPER_ID_P12, .*APPLE_NOTARY_ISSUER_ID are not set, so darwin-arm64's gasho-hub is released signed ad hoc and not notarized/);
  const some = signingOf({ ...ALL, APPLE_NOTARY_KEY_ID: "" });
  assert.equal(some.kind, "ad-hoc");
  const warning = (some as { warning: string }).warning;
  assert.equal(warning, unsignedWarning(["APPLE_NOTARY_KEY_ID"]));
  assert.match(warning, /secrets APPLE_NOTARY_KEY_ID is not set,/);
  for (const [name, value] of Object.entries(ALL)) assert.ok(!warning.includes(value.trim()), `the warning has no value of ${name}`);
  // CI's: a trial whatever the secrets, or nothing and no warning.
  assert.deepEqual(signingOf({ ...ALL, GASHO_SIGNING: "trial" }), { kind: "trial" });
  assert.deepEqual(signingOf({ GASHO_SIGNING: "ad-hoc" }), { kind: "ad-hoc" });
  assert.throws(() => signingOf({ GASHO_SIGNING: "developer-id" }), /GASHO_SIGNING is developer-id/);
});

test("left ad hoc, the build is not touched, and the warning goes out", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-adhoc-"));
  const file = path.join(dir, "gasho-hub");
  fs.writeFileSync(file, "the program");
  const logged: string[] = [];
  const log = console.log;
  console.log = (...a: unknown[]) => void logged.push(a.join(" "));
  try {
    signRelease(dir, {});
    signRelease(dir, { GASHO_SIGNING: "ad-hoc" });
  } finally {
    console.log = log;
    fs.rmSync(dir, { recursive: true, force: true });
  }
  assert.equal(logged.length, 1);
  assert.match(logged[0], /^::warning title=gasho-hub is not signed with Developer ID::/);
});

test("on another machine than a Mac, Developer ID's keys stop the build", { skip: process.platform === "darwin" }, () => {
  assert.throws(() => signRelease(os.tmpdir(), ALL), /on a Mac only/);
});

test("the designated requirement of Developer ID is the identifier and the team's, whatever the certificate", () => {
  const want = `designated => identifier "org.4rtofl.gasho-hub" and anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] /* exists */ and certificate leaf[field.1.2.840.113635.100.6.1.13] /* exists */ and certificate leaf[subject.OU] = ${TEAM}`;
  assert.equal(developerIdRequirement(IDENTIFIER, TEAM), want);
  assert.equal(developerIdProblem(want, IDENTIFIER, TEAM), undefined);
  // A team ID that starts with a digit is quoted.
  assert.equal(developerIdProblem(developerIdRequirement(IDENTIFIER, '"1BCDE12345"'), IDENTIFIER, "1BCDE12345"), undefined);
  // Another team, another identifier, ad hoc, a certificate of its own, or a requirement with more in it.
  assert.match(developerIdProblem(developerIdRequirement(IDENTIFIER, "ZZZZZ99999"), IDENTIFIER, TEAM) ?? "", /not designated => identifier/);
  assert.ok(developerIdProblem(developerIdRequirement("org.4rtofl.gasho-daemon", TEAM), IDENTIFIER, TEAM));
  assert.ok(developerIdProblem("# designated => cdhash H\"0123456789abcdef0123456789abcdef01234567\"", IDENTIFIER, TEAM));
  assert.ok(developerIdProblem(`designated => identifier "${IDENTIFIER}" and certificate leaf = H"0123456789abcdef0123456789abcdef01234567"`, IDENTIFIER, TEAM));
  assert.ok(developerIdProblem(`${want} and cdhash H"0123456789abcdef0123456789abcdef01234567"`, IDENTIFIER, TEAM));
  assert.ok(developerIdProblem(undefined, IDENTIFIER, TEAM));
});

test("a trial's requirement is the identifier and its certificate", () => {
  const hash = "0123456789ABCDEF0123456789ABCDEF01234567";
  const said = `designated => identifier "org.4rtofl.gasho-hub" and certificate leaf = H"${hash.toLowerCase()}"`;
  assert.equal(trialProblem(said, IDENTIFIER, hash), undefined);
  assert.equal(trialProblem(said, IDENTIFIER), undefined);
  assert.ok(trialProblem(said, IDENTIFIER, "F".repeat(40)));
  assert.ok(trialProblem(said.replace("gasho-hub", "gasho-hubx"), IDENTIFIER));
  assert.ok(trialProblem("# designated => cdhash H\"0123456789abcdef0123456789abcdef01234567\"", IDENTIFIER));
});

test("codesign -dv says the hardened runtime, Developer ID's certificate, the team and Apple's timestamp", () => {
  const developerId = [
    "Executable=/tmp/gasho-hub",
    "Identifier=org.4rtofl.gasho-hub",
    "Format=Mach-O thin (arm64)",
    "CodeDirectory v=20500 size=91200 flags=0x10000(runtime) hashes=2840+7 location=embedded",
    "Signature size=9049",
    "Authority=Developer ID Application: 4rtofl (ABCDE12345)",
    "Authority=Developer ID Certification Authority",
    "Authority=Apple Root CA",
    "Timestamp=Dec 18, 2026 at 10:00:00",
    "Info.plist=not bound",
    `TeamIdentifier=${TEAM}`,
    "Runtime Version=26.0.0",
  ].join("\n");
  assert.deepEqual(signatureProblems(developerId, true, TEAM), []);
  assert.deepEqual(signatureProblems(developerId, false), []);
  const problems = signatureProblems(developerId, true, "ZZZZZ99999");
  assert.deepEqual(problems, ["its team is ABCDE12345, not ZZZZZ99999"]);
  // As Go's linker signs it: ad hoc, no runtime, no team, no timestamp.
  const adHoc = ["Executable=/tmp/gasho-hub", "Identifier=a.out", "CodeDirectory v=20400 size=91200 flags=0x20002(adhoc,linker-signed) hashes=2840+0 location=embedded", "Signature=adhoc", "TeamIdentifier=not set"].join("\n");
  assert.equal(signatureProblems(adHoc, false).length, 1);
  assert.match(signatureProblems(adHoc, false)[0], /no hardened runtime \(flags=0x20002\(adhoc,linker-signed\)/);
  assert.equal(signatureProblems(adHoc, true, TEAM).length, 4);
  // Signed with --timestamp=none: no Timestamp line.
  assert.deepEqual(signatureProblems(developerId.replace(/^Timestamp=.*\n/m, ""), true, TEAM), ["it has no timestamp of Apple's (no Timestamp=…)"]);
  // More flags beside the runtime are fine.
  assert.deepEqual(signatureProblems(developerId.replace("flags=0x10000(runtime)", "flags=0x10002(adhoc,runtime)"), false), []);
});

test("codesign signs with the hardened runtime and the identifier, with Apple's timestamp for Developer ID", () => {
  assert.deepEqual(codesignArgs("/d/gasho-hub", IDENTIFIER, "ABC", "/k/signing.keychain-db", true), ["--force", "--options", "runtime", "--timestamp", "--identifier", IDENTIFIER, "--keychain", "/k/signing.keychain-db", "--sign", "ABC", "/d/gasho-hub"]);
  assert.deepEqual(codesignArgs("/d/gasho-hub", IDENTIFIER, "ABC", "/k/signing.keychain-db", false).slice(0, 4), ["--force", "--options", "runtime", "--timestamp=none"]);
});

// gasho-plugin-host runs the code wasmtime compiles, which the hardened runtime allows only with allow-jit and
// allow-unsigned-executable-memory: wasmtime maps its code without MAP_JIT, so a Mac with System Integrity Protection on
// kills it when a hub part runs with allow-jit alone (4rtofl/Gasho.Epic#1319, as Gasho.Daemon's
// scripts/gasho-daemon.entitlements since 4rtofl/Gasho.Daemon#382). CI's Mac runs a component without it too, so what
// is checked is the entitlements codesign is given, and what `codesign -d` says of the signed program.
test("gasho-plugin-host is signed with the entitlements to run the code wasmtime compiles, and gasho-hub with none", () => {
  assert.deepEqual(Object.keys(ENTITLEMENTS), ["gasho-plugin-host"]);
  const plist = fs.readFileSync(ENTITLEMENTS["gasho-plugin-host"], "utf8");
  assert.match(plist, /<key>com\.apple\.security\.cs\.allow-jit<\/key>\s*<true\/>/);
  assert.match(plist, /<key>com\.apple\.security\.cs\.allow-unsigned-executable-memory<\/key>\s*<true\/>/);
  // Those two, and none more.
  assert.deepEqual([...plist.matchAll(/<key>([^<]+)<\/key>/g)].map((m) => m[1]), ["com.apple.security.cs.allow-jit", "com.apple.security.cs.allow-unsigned-executable-memory"]);
  assert.deepEqual(codesignArgs("/d/gasho-plugin-host", "org.4rtofl.gasho-plugin-host", "ABC", "/k/k", true, "/s/e.plist"), ["--force", "--options", "runtime", "--timestamp", "--identifier", "org.4rtofl.gasho-plugin-host", "--entitlements", "/s/e.plist", "--keychain", "/k/k", "--sign", "ABC", "/d/gasho-plugin-host"]);
  // What `codesign -d --entitlements -` says of it: the XML, or the list of newer codesigns.
  assert.deepEqual(entitlementProblems(plist), []);
  const listed = (keys: string[]) => keys.map((k) => `\t[Key] ${k}\n\t[Value]\n\t\t[Bool] true\n`).join("");
  assert.deepEqual(entitlementProblems(listed(["com.apple.security.cs.allow-jit", "com.apple.security.cs.allow-unsigned-executable-memory"])), []);
  const jitAlone = "<dict><key>com.apple.security.cs.allow-jit</key><true/></dict>";
  assert.deepEqual(entitlementProblems(jitAlone), ["it has not the entitlement com.apple.security.cs.allow-unsigned-executable-memory"]);
  assert.deepEqual(entitlementProblems(listed(["com.apple.security.cs.allow-jit"])), ["it has not the entitlement com.apple.security.cs.allow-unsigned-executable-memory"]);
  assert.deepEqual(entitlementProblems(""), ["it has not the entitlement com.apple.security.cs.allow-jit", "it has not the entitlement com.apple.security.cs.allow-unsigned-executable-memory"]);
});

test("the programs signed are those of the build: gasho-hub, and gasho-plugin-host when it is there", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-signed-"));
  try {
    fs.writeFileSync(path.join(dir, "gasho-hub"), "");
    assert.deepEqual(signedIn(dir), ["gasho-hub"]);
    fs.writeFileSync(path.join(dir, "gasho-plugin-host"), "");
    assert.deepEqual(signedIn(dir), ["gasho-hub", "gasho-plugin-host"]);
    fs.rmSync(path.join(dir, "gasho-hub"));
    assert.throws(() => signedIn(dir), /gasho-hub/);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test("notarytool is given the App Store Connect API key as a file, its ID and issuer, and waits for Apple's answer", () => {
  const auth = { key: "/t/AuthKey.p8", keyId: "KEY1234567", issuer: "issuer" };
  assert.deepEqual(notarytoolArgs("submit", "/t/notarize.zip", auth), ["notarytool", "submit", "/t/notarize.zip", "--key", "/t/AuthKey.p8", "--key-id", "KEY1234567", "--issuer", "issuer", "--wait", "--timeout", "30m", "--output-format", "json"]);
  assert.deepEqual(notarytoolArgs("log", "id-1", auth), ["notarytool", "log", "id-1", "--key", "/t/AuthKey.p8", "--key-id", "KEY1234567", "--issuer", "issuer"]);
});

test("notarytool's result is Accepted, or anything else stops the release", () => {
  assert.deepEqual(notaryResult('{"id":"2d7e","message":"Processing complete","status":"Accepted"}\n'), { id: "2d7e", status: "Accepted" });
  assert.deepEqual(notaryResult('Conducting pre-submission checks...\n{"id":"2d7e","status":"Invalid"}'), { id: "2d7e", status: "Invalid" });
  assert.deepEqual(notaryResult(""), { status: "unknown" });
  assert.deepEqual(notaryResult("Error: HTTP status code: 401"), { status: "unknown" });
});

test("darwin's build is signed with Developer ID only when the six secrets reach the release's darwin-arm64 job, and never in CI", () => {
  const release = fs.readFileSync(path.join(ROOT, ".github/workflows/release.yml"), "utf8");
  const native = release.slice(release.indexOf("\n  native:\n"), release.indexOf("\n  release:\n"));
  for (const name of APPLE_SECRETS) {
    const uses = release.split("\n").filter((l) => new RegExp(`secrets\\.${name}\\b`).test(l));
    assert.deepEqual(uses, [`      ${name}: \${{ matrix.platform == 'darwin-arm64' && secrets.${name} || '' }}`], `${name} goes to darwin-arm64 alone`);
    assert.ok(native.includes(uses[0]), `${name} goes to the native job alone`);
  }
  for (const f of fs.readdirSync(path.join(ROOT, ".github/workflows"))) {
    if (f === "release.yml") continue;
    assert.ok(!/APPLE_/.test(fs.readFileSync(path.join(ROOT, ".github/workflows", f), "utf8")), `${f} has no secret of Apple`);
  }
  // CI signs with a trial's certificate, and checks it so.
  const macos = fs.readFileSync(path.join(ROOT, ".github/workflows/macos.yml"), "utf8");
  assert.match(macos, /GASHO_SIGNING: trial/);
  assert.match(macos, /GASHO_SIGNING_REQUIRED: trial/);
});

// The signing itself, with a certificate made for the test, on a program that runs with the hardened runtime.
test("on macOS, a trial signs gasho-hub with the hardened runtime and the identifier, and it still runs", { skip: process.platform !== "darwin" }, () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-sign-"));
  try {
    // A small program built as native.ts builds gasho-hub (static, stripped): Go's linker signs it ad hoc.
    fs.writeFileSync(path.join(dir, "go.mod"), "module example.test/runs\n\ngo 1.21\n");
    fs.writeFileSync(path.join(dir, "main.go"), 'package main\n\nimport "fmt"\n\nfunc main() { fmt.Println("runs") }\n');
    execFileSync("go", ["build", "-trimpath", "-ldflags", "-s -w", "-o", path.join(dir, "gasho-hub"), "."], { cwd: dir, env: { ...process.env, CGO_ENABLED: "0", GOTOOLCHAIN: "local" }, stdio: "inherit" });
    const before = designated(path.join(dir, "gasho-hub"));
    assert.match(before ?? "", /^# designated => cdhash /, "Go's linker signs it ad hoc");
    signRelease(dir, { GASHO_SIGNING: "trial" });
    const file = path.join(dir, "gasho-hub");
    assert.deepEqual(signedProblems(file, IDENTIFIER, "trial"), []);
    assert.equal(execFileSync(file, { encoding: "utf8" }), "runs\n");
    // A trial is not Developer ID's.
    assert.ok(signedProblems(file, IDENTIFIER, "developer-id", { team: TEAM }).length > 0);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
