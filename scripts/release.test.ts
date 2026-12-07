// What a release says (release.ts): node --test scripts/
import assert from "node:assert/strict";
import { test } from "node:test";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { nextVersion, notesSection, parseSeries, readSeries, releaseNotes } from "./release.ts";

test("the section under ## リリースの文 of a pull request's description is read up to the next heading", () => {
  assert.equal(notesSection(null), "");
  assert.equal(notesSection("## つくり\n\nなにか"), "");
  const body = "前置き\r\n\r\n## リリースの文\r\n\r\n- 7742 も開けてください\r\n\r\n```sh\r\n## not a heading\r\n```\r\n### 細かいこと\r\n\r\nそのまま\r\n\r\n## 確かめ\r\n\r\nここは入らない";
  assert.equal(notesSection(body), "- 7742 も開けてください\n\n```sh\n## not a heading\n```\n### 細かいこと\n\nそのまま");
});

test("a release says how its version went up, its pull requests, and what they tell those who update", () => {
  assert.equal(releaseNotes("1.0.0", undefined, []), "gasho-hub 1.0.0（最初の公開）\n");
  assert.equal(releaseNotes("1.0.5", "1.0.4", [{ number: 3, title: "直す", labels: [] }]), "gasho-hub 1.0.4 → 1.0.5（修正）\n\n## マージした PR\n\n- #3 直す\n");
  // The label enhancement does not make it a feature: only the series does.
  assert.equal(releaseNotes("1.2.4", "1.2.3", [{ number: 50, title: "足す", labels: ["enhancement"] }]), "gasho-hub 1.2.3 → 1.2.4（修正）\n\n## マージした PR\n\n- #50 足す\n");
  const one = releaseNotes("1.3.0", "1.2.3", [
    { number: 33, title: "足す", labels: ["enhancement"], body: "## リリースの文\n\n先に 1.2.3 に上げてください。" },
    { number: 34, title: "直す", labels: [], body: "## つくり\n\nなにか" },
  ], { series: "1.3", issue: 6 });
  assert.equal(one, "gasho-hub 1.2.3 → 1.3.0（系列 1.3。4rtofl/Gasho.Epic#6）\n\n## マージした PR\n\n- #33 足す\n- #34 直す\n\n## お知らせ\n\n先に 1.2.3 に上げてください。\n");
  // The series went up with no change here; versions.json already says a newer series: only the x.y.
  assert.equal(releaseNotes("1.3.0", "1.2.3", [], { series: "1.3", issue: 6 }), "gasho-hub 1.2.3 → 1.3.0（系列 1.3。4rtofl/Gasho.Epic#6）\n\n## マージした PR\n\nなし\n");
  assert.equal(releaseNotes("1.3.0", "1.2.3", [], { series: "1.4", issue: 9 }), "gasho-hub 1.2.3 → 1.3.0（系列 1.3）\n\n## マージした PR\n\nなし\n");
  const two = releaseNotes("1.3.1", "1.3.0", [
    { number: 40, title: "移る", labels: [], body: "## リリースの文\n\n7742 も開ける。" },
    { number: 41, title: "直す", labels: [], body: "## リリースの文\n\nもう一つ。" },
  ]);
  assert.match(two, /^gasho-hub 1.3.0 → 1.3.1（修正）/);
  assert.match(two, /## お知らせ\n\n### #40 移る\n\n7742 も開ける。\n\n### #41 直す\n\nもう一つ。\n$/);
});

test("a series newer than x.y of the last tag releases <series>.0, with or without a change", () => {
  assert.deepEqual(nextVersion("1.2.3", "1.3", true), { version: "1.3.0", bump: "series" });
  assert.deepEqual(nextVersion("1.2.3", "1.3", false), { version: "1.3.0", bump: "series" });
  assert.deepEqual(nextVersion("1.0.14", "1.3", false), { version: "1.3.0", bump: "series" });
  assert.deepEqual(nextVersion("1.2.9", "1.10", false), { version: "1.10.0", bump: "series" });
});

test("x going up is a newer series too: y and z go back to 0", () => {
  assert.deepEqual(nextVersion("0.1.3", "1.3", false), { version: "1.3.0", bump: "series" });
  assert.deepEqual(nextVersion("1.9.4", "2.0", false), { version: "2.0.0", bump: "series" });
  assert.deepEqual(nextVersion("1.9.4", "2.0", true), { version: "2.0.0", bump: "series" });
});

test("the same series releases z up only when something changed", () => {
  assert.deepEqual(nextVersion("1.3.0", "1.3", true), { version: "1.3.1", bump: "patch" });
  assert.deepEqual(nextVersion("1.3.7", "1.3", true), { version: "1.3.8", bump: "patch" });
  assert.equal(nextVersion("1.3.0", "1.3", false), undefined);
});

test("a series older than x.y of the last tag stops the release", () => {
  assert.throws(() => nextVersion("1.3.0", "1.2", true), /the series 1.2 is older than the last version 1.3.0/);
  assert.throws(() => nextVersion("2.0.1", "1.9", false), /older/);
  assert.throws(() => nextVersion("1.10.0", "1.9", true), /older/);
});

test("versions.json is read from a URL or a file, and one that cannot be read or is not a series stops the release", async () => {
  assert.deepEqual(parseSeries('{"series": "1.3", "issue": 6}'), { series: "1.3", issue: 6 });
  for (const bad of ["", "{", "null", '{"series": "1.3"}', '{"series": 1.3, "issue": 6}', '{"series": "1.3.0", "issue": 6}', '{"series": "1.3", "issue": "6"}', '{"series": "1.3", "issue": 0}']) {
    assert.throws(() => parseSeries(bad), /versions\.json/, bad);
  }
  const urls: string[] = [];
  const get = async (url: string) => {
    urls.push(url);
    return '{"series": "1.3", "issue": 6}';
  };
  assert.deepEqual(await readSeries("https://example.test/versions.json", get), { series: "1.3", issue: 6 });
  assert.deepEqual(urls, ["https://example.test/versions.json"]);
  await assert.rejects(readSeries("https://example.test/versions.json", async () => {
    throw new Error("404 Not Found");
  }), /404/);
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-hub-series-"));
  const file = path.join(dir, "versions.json");
  fs.writeFileSync(file, '{"series": "2.0", "issue": 15}\n');
  assert.deepEqual(await readSeries(file), { series: "2.0", issue: 15 });
  await assert.rejects(readSeries(path.join(dir, "none.json")), /ENOENT/);
});
