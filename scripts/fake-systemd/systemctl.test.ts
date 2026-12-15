// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// node --test scripts/
import assert from "node:assert/strict";
import { test } from "node:test";
import { parseUnit, words } from "./systemctl.ts";

test("a unit's line is split as systemd splits it", () => {
  assert.deepEqual(words(`"/bin/sh" "-c" "a=$$1 \\"b\\" 100%%" plain`), ["/bin/sh", "-c", 'a=$1 "b" 100%', "plain"]);
  const u = parseUnit(`[Service]\nWorkingDirectory=/home/u\nExecStart="/bin/sh" "-c" "x" start\nEnvironment="PATH=/a b"\nRestart=on-failure\nRestartSec=2\n`);
  assert.deepEqual(u, { exec: ["/bin/sh", "-c", "x", "start"], env: { PATH: "/a b" }, cwd: "/home/u", restartSec: 2, restartOnFailure: true });
});
