// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Builds the C# gasho-hub that the parity tests (tests/parity) play back (PARITY_HUB_BIN): as a release would build it
// (NativeAOT, dotnet publish -c Release for this machine, native.ts's publishCsharp), so that what trimming and AOT
// change is found too, into csharp/bin/parity/gasho-hub. Its version is 1.0.0-dev, as the Laravel Go one's
// (parity-go.ts), and what it takes from go/ as it is built, the list of Beta features (go/internal/beta/features.json),
// is that of the commit the recordings were made with (tests/parity/recordings/COMMIT), not this checkout's: the
// recordings follow that commit (4rtofl/Gasho.Hub#206). Needs git and dotnet (global.json), and clang to link it.
//
//   node scripts/parity-csharp.ts
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { BINARY, publishCsharp, ROOT } from "./native.ts";
import { haveCommit, parityCommit } from "./parity-go.ts";

/** Where the parity tests are told to look for the C# gasho-hub (docs/development.md). */
export const PARITY_CSHARP_BIN = path.join(ROOT, "csharp", "bin", "parity", BINARY);
/** The version the parity tests' Gasho servers say: tests/parity's plugins are 1.0.0. */
const PARITY_VERSION = "1.0.0-dev";
const FEATURES = "go/internal/beta/features.json";

function main(): void {
  if (process.argv.length > 2) {
    console.error("usage: node scripts/parity-csharp.ts");
    process.exit(2);
  }
  const commit = parityCommit();
  haveCommit(commit);
  const work = path.join(ROOT, "target", "parity-csharp");
  fs.mkdirSync(work, { recursive: true });
  const features = path.join(work, "features.json");
  fs.writeFileSync(features, execFileSync("git", ["show", `${commit}:${FEATURES}`], { cwd: ROOT, maxBuffer: 1 << 26 }));
  const out = path.join(work, "publish");
  publishCsharp(`${process.platform}-${process.arch}`, out, ROOT, { GoVersion: PARITY_VERSION, BetaFeaturesFile: features });
  fs.mkdirSync(path.dirname(PARITY_CSHARP_BIN), { recursive: true });
  fs.copyFileSync(path.join(out, BINARY), PARITY_CSHARP_BIN);
  fs.chmodSync(PARITY_CSHARP_BIN, 0o755);
  const said = execFileSync(PARITY_CSHARP_BIN, ["version"], { encoding: "utf8" }).trim();
  if (said !== PARITY_VERSION) throw new Error(`the C# gasho-hub built says ${said}, not ${PARITY_VERSION}`);
  console.log(`${path.relative(ROOT, PARITY_CSHARP_BIN)}: ${FEATURES} at ${commit.slice(0, 7)}`);
}

if (import.meta.main) main();
