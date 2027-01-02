// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const read = (file: string) => readFileSync(new URL(`../${file}`, import.meta.url), "utf8");

// Gasho.Installer is given up (4rtofl/Gasho.Epic#2170): the app is got from the site, and sets the machines up itself.
for (const [file, download, setup] of [
	["README.md", "https://gasho.app/download/", "サーバーセットアップ"],
	["README.en.md", "https://gasho.app/en/download/", "Server setup"],
	["docs/install.md", "https://gasho.app/download/", "サーバーセットアップ"],
] as const) {
	test(`${file} says how to install without Gasho Installer`, () => {
		const text = read(file);
		assert.doesNotMatch(text, /Gasho[ .]Installer/i);
		assert.ok(text.includes(`](${download})`), "no link to the download page");
		assert.ok(text.includes(setup), `no ${setup}`);
	});
}
