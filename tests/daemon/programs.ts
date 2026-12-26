// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The programs the tests here run: gasho-hub (GASHO_E2E_HUB_BIN), and a published gasho-daemon (release.ts), of the
// version GASHO_E2E_DAEMON_VERSION, or the one at GASHO_E2E_DAEMON_BIN.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { daemonRelease } from "./release.ts";

export interface E2E {
  hub: string;
  daemon: string;
  /** What gasho-daemon says its version is. */
  version: string;
  dispose(): void;
}

export async function prepare(): Promise<E2E> {
  const hub = path.resolve(process.env.GASHO_E2E_HUB_BIN || path.join(import.meta.dirname, "../../go/bin/e2e/gasho-hub"));
  // A folder of this run's own, as another run would replace a program that runs.
  const unpacked = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-daemon-"));
  const dispose = () => fs.rmSync(unpacked, { recursive: true, force: true });
  try {
    const own = process.env.GASHO_E2E_DAEMON_BIN;
    const daemon = own ? path.resolve(own) : (await daemonRelease({ dir: unpacked, version: process.env.GASHO_E2E_DAEMON_VERSION || undefined })).bin;
    const version = execFileSync(daemon, ["version"], { encoding: "utf8" }).trim();
    console.log(`gasho-daemon ${version} (${daemon})`);
    return { hub, daemon, version, dispose };
  } catch (e) {
    dispose();
    throw e;
  }
}
