// What a release says (release.ts): node --test scripts/
import assert from "node:assert/strict";
import { test } from "node:test";
import { notesSection, releaseNotes } from "./release.ts";

test("the section under ## リリースの文 of a pull request's description is read up to the next heading", () => {
  assert.equal(notesSection(null), "");
  assert.equal(notesSection("## つくり\n\nなにか"), "");
  const body = "前置き\r\n\r\n## リリースの文\r\n\r\n- 7742 も開けてください\r\n\r\n```sh\r\n## not a heading\r\n```\r\n### 細かいこと\r\n\r\nそのまま\r\n\r\n## 確かめ\r\n\r\nここは入らない";
  assert.equal(notesSection(body), "- 7742 も開けてください\n\n```sh\n## not a heading\n```\n### 細かいこと\n\nそのまま");
});

test("a release says how its version went up, its pull requests, and what they tell those who update", () => {
  assert.equal(releaseNotes("1.0.0", undefined, []), "gasho-hub 1.0.0（最初の公開）\n");
  assert.equal(releaseNotes("1.0.5", "1.0.4", [{ number: 3, title: "直す", labels: [] }]), "gasho-hub 1.0.4 → 1.0.5（修正）\n\n## マージした PR\n\n- #3 直す\n");
  const one = releaseNotes("1.1.0", "1.0.4", [
    { number: 33, title: "足す", labels: ["enhancement"], body: "## リリースの文\n\n先に 1.1.0 に上げてください。" },
    { number: 34, title: "直す", labels: [], body: "## つくり\n\nなにか" },
  ]);
  assert.equal(one, "gasho-hub 1.0.4 → 1.1.0（機能の追加。enhancement: #33）\n\n## マージした PR\n\n- #33 足す\n- #34 直す\n\n## お知らせ\n\n先に 1.1.0 に上げてください。\n");
  const two = releaseNotes("1.2.0", "1.1.0", [
    { number: 40, title: "移る", labels: ["enhancement"], body: "## リリースの文\n\n7742 も開ける。" },
    { number: 41, title: "直す", labels: [], body: "## リリースの文\n\nもう一つ。" },
  ]);
  assert.match(two, /## お知らせ\n\n### #40 移る\n\n7742 も開ける。\n\n### #41 直す\n\nもう一つ。\n$/);
});
