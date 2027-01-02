// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The run log hides what is secret as gasho-log of 4rtofl/Gasho.Daemon does (go/internal/hublog/redact.go): its examples
// are a copy of gasho-log's, of the commit that redact.rev says.
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";

const TESTDATA = path.resolve(import.meta.dirname, "../go/internal/hublog/testdata");

test("redact.json is the one of gasho-log, of the commit in redact.rev", { timeout: 60_000 }, async () => {
  const rev = fs.readFileSync(path.join(TESTDATA, "redact.rev"), "utf8").trim();
  assert.match(rev, /^[0-9a-f]{40}$/);
  const url = `https://raw.githubusercontent.com/4rtofl/Gasho.Daemon/${rev}/log/testdata/redact.json`;
  let res = await fetch(url);
  for (let n = 1; n < 3 && res.status >= 500; n++) res = await fetch(url);
  assert.equal(res.status, 200, url);
  assert.equal(fs.readFileSync(path.join(TESTDATA, "redact.json"), "utf8"), await res.text());
});
