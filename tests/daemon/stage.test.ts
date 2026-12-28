// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

import assert from "node:assert/strict";
import { test } from "node:test";
import { onStage } from "./stage.ts";

test("a test that fails shows what gasho-hub and gasho-daemon said, and one that passes shows nothing", async () => {
  const said: string[] = [];
  let disposed = 0;
  const stage = { logs: () => "--- gasho-hub\nA\n--- gasho-daemon 1\nB", dispose: async () => void disposed++ };
  await assert.rejects(onStage(stage, () => Promise.reject(new Error("why")), (text) => said.push(text)), /why/);
  assert.deepEqual(said, ["--- gasho-hub\nA\n--- gasho-daemon 1\nB"]);
  await onStage(stage, async () => undefined, (text) => said.push(text));
  assert.equal(said.length, 1);
  assert.equal(disposed, 2);
});
