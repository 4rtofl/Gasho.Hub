// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

import assert from "node:assert/strict";
import { test } from "node:test";
import zlib from "node:zlib";
import { sessions, SESSIONS } from "./sessions.ts";

test("sessions: 58 of about 72 KB as the whole machine, that compress as a real list does", () => {
  const list = sessions();
  assert.equal(list.length, SESSIONS);
  const whole = Buffer.from(JSON.stringify({ type: "machine", machine: { id: "m", name: "ubuntu", sessions: list } }));
  assert.ok(whole.length > 64 * 1024 && whole.length < 80 * 1024, `${whole.length} bytes`);
  const ratio = whole.length / zlib.deflateRawSync(whole, { level: 1 }).length;
  assert.ok(ratio > 3.5 && ratio < 4.5, `compressed ${ratio.toFixed(2)} times`);
});

test("sessions: the same list again, but for the tokens of one session each round", () => {
  assert.deepEqual(sessions(), sessions());
  const [a, b] = [sessions(1), sessions(2)];
  const differ = a.flatMap((s, i) => (JSON.stringify(s) === JSON.stringify(b[i]) ? [] : [i]));
  assert.deepEqual(differ, [1, 2]);
  assert.deepEqual(
    a.map((s) => s.sessionId),
    sessions().map((s) => s.sessionId),
  );
});
