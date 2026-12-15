// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Builds gasho-hub (the Laravel Go one, go/) into native/<platform>-<arch>/ (the platform and the CPU as Node.js names
// them), where pack.ts takes it into the tarball of each machine, as Gasho.Daemon's scripts/native.ts does. Needs go
// (the version in go/go.mod). It is built statically (CGO_ENABLED=0), so any machine can build it for any other.
//
// With GASHO_HUB_IMPL=csharp, it builds the C# gasho-hub (csharp/, 4rtofl/Gasho.Epic#788) there instead, for the
// checks of install.sh and of the update with its tarball (.github/workflows/ci.yml); the release builds the Go one
// alone. It is published with NativeAOT (dotnet publish -c Release, the .NET of global.json), on the machine it is for:
// clang links it. For macOS, GASHO_SQLITE_STATIC names the SQLite it is linked with (csharp/scripts/sqlite-static.sh).
//
//   node scripts/native.ts                       for this machine
//   node scripts/native.ts <platform>-<arch>     for one of RELEASE_TARGETS (the release builds each on a runner of its
//                                                own: .github/workflows/release.yml)
import { execFileSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { hubVersion } from "./version.ts";

export const ROOT = path.resolve(import.meta.dirname, "..");
export const NATIVE_DIR = path.join(ROOT, "native");
/** The program of a release, in each folder of native/ (and at the top of each tarball, beside web/). */
export const BINARY = "gasho-hub";
/** Beside the program: the sourceHash it was built from. */
export const SOURCE_FILE = "source";
/** The machines a release has a tarball for (as Node.js names them), and Go's GOOS and GOARCH for each. */
export const RELEASE_TARGETS: Record<string, [string, string]> = {
  "darwin-arm64": ["darwin", "arm64"],
  "linux-x64": ["linux", "amd64"],
};
/** The machines gasho-hub can be built for: those of a release, and the others Go builds for (by hand). */
const TARGETS: Record<string, [string, string]> = {
  ...RELEASE_TARGETS,
  "darwin-x64": ["darwin", "amd64"],
  "linux-arm64": ["linux", "arm64"],
};
/** Which gasho-hub is built: the Laravel Go one (go/, the one released), or the C# one (csharp/, not released). */
export type Impl = "go" | "csharp";
/** GASHO_HUB_IMPL: "csharp" for the C# gasho-hub; the Go one when it is unset or empty. */
export function implFromEnv(): Impl {
  const impl = process.env.GASHO_HUB_IMPL ?? "";
  if (impl === "" || impl === "go") return "go";
  if (impl === "csharp") return "csharp";
  throw new Error(`GASHO_HUB_IMPL=${impl}: not go nor csharp`);
}
/** What the program is built from (files under the folders included); go/bin is what go builds, not its source. The C#
 * one also reads its version and its list of Beta features from go/ (GashoHub.csproj); bin and obj are what dotnet
 * builds. */
const SOURCES: Record<Impl, string[]> = {
  go: ["go/go.mod", "go/go.sum", "go/cmd", "go/internal"],
  csharp: [
    "global.json",
    "csharp/Directory.Build.props",
    "csharp/Directory.Packages.props",
    "csharp/src",
    "go/internal/version/version.go",
    "go/internal/beta/features.json",
  ],
};
/** The machines the C# gasho-hub is built for, as .NET names them (its runtime identifiers). */
const DOTNET_RIDS: Record<string, string> = {
  "darwin-arm64": "osx-arm64",
  "darwin-x64": "osx-x64",
  "linux-arm64": "linux-arm64",
  "linux-x64": "linux-x64",
};

/** A hash of the program's source, so that no program built from another source gets into a release. */
export function sourceHash(root = ROOT, impl = implFromEnv()): string {
  const h = crypto.createHash("sha256");
  const walk = (rel: string) => {
    const full = path.join(root, rel);
    if (fs.statSync(full).isDirectory()) {
      for (const e of fs.readdirSync(full).sort()) {
        if (impl === "csharp" && (e === "bin" || e === "obj")) continue;
        walk(path.posix.join(rel, e));
      }
    } else {
      h.update(`${rel}\0`).update(fs.readFileSync(full)).update("\0");
    }
  };
  for (const s of SOURCES[impl]) walk(s);
  return h.digest("hex");
}

/** Publishes the C# gasho-hub for platform from the source at root into out (gasho-hub there, beside what else dotnet
 * writes), as the release's form is: NativeAOT, -c Release. properties are given to dotnet as -p:name=value (its
 * version as GoVersion, its list of Beta features as BetaFeaturesFile: GashoHub.csproj). */
export function publishCsharp(platform: string, out: string, root = ROOT, properties: Record<string, string> = {}): void {
  const rid = DOTNET_RIDS[platform];
  if (!rid) throw new Error(`the C# gasho-hub is not built for ${platform}`);
  // NativeAOT links on the machine it is for (its system's linker and libraries).
  if (!platform.startsWith(`${process.platform}-`)) throw new Error(`the C# gasho-hub for ${platform} is built on ${platform.split("-")[0]}`);
  const props = { ...properties };
  if (process.platform === "darwin") {
    // SQLitePCLRaw.lib.e_sqlite3 has no static library for macOS: one built from SQLite's amalgamation.
    const sqlite = process.env.GASHO_SQLITE_STATIC;
    if (!sqlite) throw new Error("GASHO_SQLITE_STATIC: the libe_sqlite3.a to link with (sh csharp/scripts/sqlite-static.sh <folder>)");
    props.SqliteStaticLibrary = path.resolve(sqlite);
  }
  fs.rmSync(out, { recursive: true, force: true });
  execFileSync(
    "dotnet",
    ["publish", "csharp/src/GashoHub", "-c", "Release", "-r", rid, "-o", out, ...Object.entries(props).map(([k, v]) => `-p:${k}=${v}`)],
    { stdio: "inherit", cwd: root, env: { ...process.env, DOTNET_CLI_TELEMETRY_OPTOUT: "1", DOTNET_NOLOGO: "1" } },
  );
}

/** Builds gasho-hub for platform from the source at root into native/<platform>/ of root. */
export function build(platform: string, root = ROOT, impl = implFromEnv()): void {
  const target = TARGETS[platform];
  if (!target) throw new Error(`gasho-hub is not built for ${platform}`);
  const dir = path.join(root, "native", platform);
  fs.mkdirSync(dir, { recursive: true });
  if (impl === "csharp") {
    const out = path.join(root, "target", "csharp-publish", platform);
    publishCsharp(platform, out, root);
    fs.copyFileSync(path.join(out, BINARY), path.join(dir, BINARY));
  } else {
    execFileSync("go", ["build", "-trimpath", "-ldflags", "-s -w", "-o", path.join(dir, BINARY), "./cmd/gasho-hub"], {
      stdio: "inherit",
      cwd: path.join(root, "go"),
      env: { ...process.env, CGO_ENABLED: "0", GOOS: target[0], GOARCH: target[1] },
    });
  }
  fs.chmodSync(path.join(dir, BINARY), 0o755);
  // What it says is the version of its source.
  if (platform === `${process.platform}-${process.arch}`) {
    const said = execFileSync(path.join(dir, BINARY), ["version"], { encoding: "utf8" }).trim();
    const want = hubVersion(root);
    if (said !== want) throw new Error(`the gasho-hub built says ${said}, not ${want}`);
  }
  fs.writeFileSync(path.join(dir, SOURCE_FILE), `${sourceHash(root, impl)}\n`);
  console.log(`built ${path.relative(process.cwd(), path.join(dir, BINARY))}${impl === "csharp" ? " (the C# gasho-hub)" : ""}`);
}

if (import.meta.main) {
  const platform = process.argv[2] ?? `${process.platform}-${process.arch}`;
  if (!TARGETS[platform]) {
    console.error(`usage: node scripts/native.ts [${Object.keys(TARGETS).join(" | ")}]`);
    process.exit(2);
  }
  build(platform);
}
