// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

import assert from "node:assert/strict";
import fs from "node:fs";
import { test, type TestContext } from "node:test";
import { type CacheLike, type Env, handle, route } from "../src/install.ts";

const RELEASES = "https://github.com/4rtofl/Gasho.Hub/releases";
const env: Env = { RELEASES };
const BASE = "https://gasho.4rtofl.org";

/** Reads a file of infra/install. */
function read(name: string): string {
	return fs.readFileSync(new URL(`../${name}`, import.meta.url), "utf8");
}

/** Answers GitHub's URLs from the files given (404 for the rest), and records the URLs fetched. */
function github(files: Record<string, string | number> = {}) {
	const urls: string[] = [];
	const fetcher = (async (url: string) => {
		urls.push(url);
		const f = files[url];
		if (typeof f === "number") return new Response("error", { status: f });
		return f === undefined ? new Response("Not Found", { status: 404 }) : new Response(f, { status: 200, headers: { "Content-Type": "application/octet-stream" } });
	}) as typeof fetch;
	return { urls, fetcher };
}

/** A cache kept in a map, with the writes waited for by waitUntil. */
function memoryCache() {
	const entries = new Map<string, Response>();
	const pending: Promise<unknown>[] = [];
	const cache: CacheLike = {
		async match(key) {
			return entries.get(key.url)?.clone();
		},
		async put(key, res) {
			entries.set(key.url, res);
		},
	};
	return { entries, cache, waitUntil: (p: Promise<unknown>) => pending.push(p), settled: () => Promise.all(pending) };
}

function get(path: string, method = "GET"): Request {
	return new Request(`${BASE}${path}`, { method });
}

/** A GitHub that cannot be reached. */
const unreachable = (async () => {
	throw new Error("network down");
}) as typeof fetch;

/** Answers GitHub's URLs from the files given; the rest stop before the answer, or in the middle of the file, until the signal. */
function stalledGitHub(part: "answer" | "file", files: Record<string, string> = {}) {
	return (async (url: string, init: RequestInit) => {
		if (files[url] !== undefined) return new Response(files[url]);
		const givenUp = new Promise<never>((_, reject) => init.signal!.addEventListener("abort", () => reject(init.signal!.reason)));
		if (part === "answer") return givenUp;
		return new Response(new ReadableStream({ start: (c) => c.enqueue(new TextEncoder().encode("{")), pull: () => givenUp }));
	}) as typeof fetch;
}

/** Lets the time GitHub is waited for run out at once, and records how long it was to be. */
function noWaiting(t: TestContext): number[] {
	const waits: number[] = [];
	t.mock.method(AbortSignal, "timeout", (ms: number) => {
		waits.push(ms);
		const c = new AbortController();
		setTimeout(() => c.abort(new DOMException("The operation was aborted due to timeout", "TimeoutError")));
		return c.signal;
	});
	return waits;
}

/** Asks for the path with an empty cache, and gives what was logged and cached with the answer. */
async function ask(path: string, fetcher: typeof fetch) {
	const c = memoryCache();
	const logs: string[] = [];
	const deps = { fetcher, cache: c.cache, waitUntil: c.waitUntil };
	const res = await handle(get(path), env, deps, (s) => logs.push(s));
	await c.settled();
	return { res, logs, cached: c.entries.size, deps };
}

/** Checks that the answer is a 302 to the file on GitHub, which nothing keeps, and that why was logged. */
function assertSentToGitHub({ res, logs, cached }: Awaited<ReturnType<typeof ask>>, url: string, what: string) {
	assert.equal(res.status, 302, what);
	assert.equal(res.headers.get("Location"), url, what);
	assert.equal(res.headers.get("Cache-Control"), "no-store", what);
	assert.equal(cached, 0, what);
	assert.equal(logs.length, 1, what);
}

test("routes the paths of the table in the issue", () => {
	assert.deepEqual(route("/hub/install.sh", RELEASES), { kind: "fetch", url: `${RELEASES}/latest/download/install.sh`, type: "text/plain; charset=utf-8" });
	assert.deepEqual(route("/hub/latest.json", RELEASES), { kind: "fetch", url: `${RELEASES}/latest/download/manifest.json`, type: "application/json" });
	assert.deepEqual(route("/hub/1.0.0/install.sh", RELEASES), { kind: "fetch", url: `${RELEASES}/download/hub-v1.0.0/install.sh`, type: "text/plain; charset=utf-8" });
	assert.deepEqual(route("/hub/1.2.3/manifest.json", RELEASES), { kind: "fetch", url: `${RELEASES}/download/hub-v1.2.3/manifest.json`, type: "application/json" });
	assert.deepEqual(route("/hub/1.0.0/gasho-hub-linux-x64.tar.gz", RELEASES), { kind: "redirect", url: `${RELEASES}/download/hub-v1.0.0/gasho-hub-linux-x64.tar.gz` });
	assert.deepEqual(route("/hub/123456789.0.10/gasho-hub-darwin-arm64.tar.gz", RELEASES), {
		kind: "redirect",
		url: `${RELEASES}/download/hub-v123456789.0.10/gasho-hub-darwin-arm64.tar.gz`,
	});
});

test("windows-x64's tarball is routed as the others, for the update (Gasho.Hub#469)", () => {
	assert.deepEqual(route("/hub/1.0.0/gasho-hub-windows-x64.tar.gz", RELEASES), { kind: "redirect", url: `${RELEASES}/download/hub-v1.0.0/gasho-hub-windows-x64.tar.gz` });
});

test("anything else is not routed", () => {
	for (const path of [
		"/",
		"/hub",
		"/hub/",
		"/hub/latest",
		"/hub/manifest.json",
		"/hub/install.sh/",
		"/hub/latest/install.sh",
		"/hub/1.0.0",
		"/hub/1.0.0/",
		"/hub/1.0.0/README.md",
		"/hub/1.0.0/gasho-hub-linux-arm64.tar.gz",
		"/hub/1.0.0/gasho-hub-darwin-x64.tar.gz",
		"/hub/1.0.0/gasho-hub-linux-x64.tar",
		"/hub/1.0.0/install.sh/x",
		"/hub/1.0/install.sh",
		"/hub/1.0.0.0/install.sh",
		"/hub/v1.0.0/install.sh",
		"/hub/1.0.0-rc.1/install.sh",
		"/hub/1234567890.0.0/install.sh",
		"/hub/1.0.x/install.sh",
		"/hub/..%2F/install.sh",
		"/hub/1.0.0%2Finstall.sh",
		"/other/1.0.0/install.sh",
		"/hub/1.0.0/latest.json",
		"/daemon/1.0.0/install.sh",
		"/daemon/latest.json",
		"/hub/1.0.0/gasho-daemon-linux-x64.tar.gz",
		"/hub/stable",
		"/hub/stable/",
		"/hub/stable/manifest.json",
		"/hub/stable/1.0.0/install.sh",
		"/hub/stable/gasho-hub-linux-x64.tar.gz",
		"/hub/beta/latest.json",
	]) {
		assert.equal(route(path, RELEASES), null, path);
	}
});

test("install.sh and the JSON are fetched from GitHub and answered with their type", async () => {
	const gh = github({
		[`${RELEASES}/download/hub-v1.0.0/install.sh`]: "#!/bin/sh\necho 1.0.0\n",
		[`${RELEASES}/download/hub-v1.0.0/manifest.json`]: '{"version":"1.0.0"}',
		[`${RELEASES}/latest/download/install.sh`]: "#!/bin/sh\necho latest\n",
		[`${RELEASES}/latest/download/manifest.json`]: '{"version":"1.1.0"}',
	});
	const cases: [string, string, string][] = [
		["/hub/1.0.0/install.sh", "text/plain; charset=utf-8", "#!/bin/sh\necho 1.0.0\n"],
		["/hub/1.0.0/manifest.json", "application/json", '{"version":"1.0.0"}'],
		["/hub/install.sh", "text/plain; charset=utf-8", "#!/bin/sh\necho latest\n"],
		["/hub/latest.json", "application/json", '{"version":"1.1.0"}'],
	];
	for (const [path, type, body] of cases) {
		const res = await handle(get(path), env, { fetcher: gh.fetcher });
		assert.equal(res.status, 200, path);
		assert.equal(res.headers.get("Content-Type"), type, path);
		assert.equal(res.headers.get("Cache-Control"), "public, max-age=300", path);
		assert.equal(await res.text(), body, path);
	}
	// Each was fetched once, and GitHub's own Content-Type (application/octet-stream) was not passed on.
	assert.equal(gh.urls.length, 4);
});

test("GitHub follows its redirects, with a User-Agent", async () => {
	let init: RequestInit | undefined;
	await handle(get("/hub/1.0.0/manifest.json"), env, {
		fetcher: (async (_url: string, i: RequestInit) => {
			init = i;
			return new Response("{}");
		}) as typeof fetch,
	});
	assert.equal(init?.redirect, "follow");
	assert.ok((init?.headers as Record<string, string>)["User-Agent"]);
});

test("a file GitHub has not got is 404: the latest while there are only pre-releases, a version not published", async () => {
	const gh = github({ [`${RELEASES}/download/hub-v1.0.0/manifest.json`]: "{}" });
	for (const path of ["/hub/install.sh", "/hub/latest.json", "/hub/1.0.0/install.sh", "/hub/9.9.9/manifest.json"]) {
		const res = await handle(get(path), env, { fetcher: gh.fetcher });
		assert.equal(res.status, 404, path);
		assert.equal(res.headers.get("Cache-Control"), "public, max-age=60", path);
	}
});

test("paths not routed are 404 without asking GitHub", async () => {
	const gh = github();
	for (const path of ["/hub/", "/hub/1.0/install.sh", "/hub/1.0.0/gasho-hub-linux-arm64.tar.gz", "/hub/1.0.0/other.txt"]) {
		const res = await handle(get(path), env, { fetcher: gh.fetcher });
		assert.equal(res.status, 404, path);
	}
	assert.deepEqual(gh.urls, []);
});

test("the tarballs are a 302 to GitHub's releases/download, without asking GitHub", async () => {
	const gh = github();
	for (const platform of ["linux-x64", "darwin-arm64"]) {
		const res = await handle(get(`/hub/1.0.0/gasho-hub-${platform}.tar.gz`), env, { fetcher: gh.fetcher });
		assert.equal(res.status, 302);
		assert.equal(res.headers.get("Location"), `https://github.com/4rtofl/Gasho.Hub/releases/download/hub-v1.0.0/gasho-hub-${platform}.tar.gz`);
		assert.equal(res.headers.get("Cache-Control"), "public, max-age=300");
	}
	assert.deepEqual(gh.urls, []);
});

test("when GitHub fails, its files are a 302 to GitHub, not cached: the next request asks GitHub again", async () => {
	const files: [string, string][] = [
		["/hub/install.sh", `${RELEASES}/latest/download/install.sh`],
		["/hub/latest.json", `${RELEASES}/latest/download/manifest.json`],
		["/hub/1.0.0/install.sh", `${RELEASES}/download/hub-v1.0.0/install.sh`],
		["/hub/1.0.0/manifest.json", `${RELEASES}/download/hub-v1.0.0/manifest.json`],
	];
	for (const [path, url] of files) {
		for (const fetcher of [github({ [url]: 503 }).fetcher, unreachable]) {
			const asked = await ask(path, fetcher);
			assertSentToGitHub(asked, url, path);
			const next = await handle(get(path), env, { ...asked.deps, fetcher: github({ [url]: "back" }).fetcher });
			assert.equal(next.status, 200, path);
			assert.equal(await next.text(), "back", path);
		}
	}
});

test("GitHub is waited for 5 seconds, for its answer and for the whole file: then the same 302", async (t) => {
	const waits = noWaiting(t);
	for (const part of ["answer", "file"] as const) {
		assertSentToGitHub(await ask("/hub/1.0.0/manifest.json", stalledGitHub(part)), `${RELEASES}/download/hub-v1.0.0/manifest.json`, part);
	}
	assert.deepEqual(waits, [5000, 5000]);
});

test("found files and 404s from GitHub are cached by path, without the query", async () => {
	const gh = github({ [`${RELEASES}/download/hub-v1.0.0/manifest.json`]: '{"version":"1.0.0"}' });
	const c = memoryCache();
	const deps = { fetcher: gh.fetcher, cache: c.cache, waitUntil: c.waitUntil };
	assert.equal((await handle(get("/hub/1.0.0/manifest.json"), env, deps)).status, 200);
	assert.equal((await handle(get("/hub/latest.json"), env, deps)).status, 404);
	await c.settled();
	assert.deepEqual([...c.entries.keys()].sort(), [`${BASE}/hub/1.0.0/manifest.json`, `${BASE}/hub/latest.json`]);
	assert.equal(gh.urls.length, 2);

	const again = await handle(get("/hub/1.0.0/manifest.json?x=1"), env, deps);
	assert.equal(again.status, 200);
	assert.equal(again.headers.get("Content-Type"), "application/json");
	assert.equal(await again.text(), '{"version":"1.0.0"}');
	assert.equal((await handle(get("/hub/latest.json"), env, deps)).status, 404);
	assert.equal(gh.urls.length, 2);
});

test("HEAD answers like GET without the body; other methods are 405", async () => {
	const gh = github({ [`${RELEASES}/download/hub-v1.0.0/install.sh`]: "#!/bin/sh\n" });
	const head = await handle(get("/hub/1.0.0/install.sh", "HEAD"), env, { fetcher: gh.fetcher });
	assert.equal(head.status, 200);
	assert.equal(head.headers.get("Content-Type"), "text/plain; charset=utf-8");
	assert.equal(head.body, null);
	const redirect = await handle(get("/hub/1.0.0/gasho-hub-linux-x64.tar.gz", "HEAD"), env, { fetcher: gh.fetcher });
	assert.equal(redirect.status, 302);
	const post = await handle(get("/hub/1.0.0/install.sh", "POST"), env, { fetcher: gh.fetcher });
	assert.equal(post.status, 405);
	assert.equal(post.headers.get("Allow"), "GET, HEAD");
});

test("a trailing slash on RELEASES makes no difference", async () => {
	const res = await handle(get("/hub/1.0.0/gasho-hub-linux-x64.tar.gz"), { RELEASES: `${RELEASES}/` });
	assert.equal(res.headers.get("Location"), `${RELEASES}/download/hub-v1.0.0/gasho-hub-linux-x64.tar.gz`);
});

// ---- /hub/stable/, kept for what was installed before: the latest release too (Gasho.Hub#362) ----

/** Each path of /hub/stable/, and the one it answers the same as. */
const STABLE_PATHS: [string, string][] = [
	["/hub/stable/install.sh", "/hub/install.sh"],
	["/hub/stable/latest.json", "/hub/latest.json"],
];

/** What an answer is, to compare two of them. */
async function answer(res: Response) {
	return { status: res.status, headers: Object.fromEntries(res.headers), body: await res.text() };
}

test("/hub/stable/install.sh and /hub/stable/latest.json are the latest release's, the same answer as without stable/", async () => {
	const files = {
		[`${RELEASES}/latest/download/install.sh`]: "#!/bin/sh\n# install.sh of 1.122.0\nset -eu\n",
		[`${RELEASES}/latest/download/manifest.json`]: '{"version":"1.122.0"}',
	};
	for (const [stable, latest] of STABLE_PATHS) {
		const got = await answer(await handle(get(stable), env, { fetcher: github(files).fetcher }));
		assert.equal(got.status, 200, stable);
		assert.match(got.body, /1\.122\.0/, stable);
		assert.deepEqual(got, await answer(await handle(get(latest), env, { fetcher: github(files).fetcher })), stable);
	}
});

test("/hub/stable/* fail the way the latest release's do: 404 when GitHub has none, a 302 to GitHub when GitHub fails", async () => {
	for (const [stable, latest] of STABLE_PATHS) {
		const url = `${RELEASES}/latest/download/${latest === "/hub/install.sh" ? "install.sh" : "manifest.json"}`;
		for (const [files, status] of [[{}, 404], [{ [url]: 503 }, 302]] as [Record<string, number>, number][]) {
			const got = await answer(await handle(get(stable), env, { fetcher: github(files).fetcher }, () => undefined));
			assert.equal(got.status, status, stable);
			if (status === 302) assert.equal(got.headers.location, url, stable);
			assert.deepEqual(got, await answer(await handle(get(latest), env, { fetcher: github(files).fetcher }, () => undefined)), stable);
		}
	}
});

test("/hub/stable/* ask GitHub for the latest release's file only: stable.json is not read, nor set in cloudflare.config.ts", async () => {
	for (const [stable, file] of [["/hub/stable/install.sh", "install.sh"], ["/hub/stable/latest.json", "manifest.json"]] as const) {
		const gh = github();
		// A STABLE left in the vars of the Worker makes no difference.
		await handle(get(stable), { RELEASES, STABLE: "https://raw.githubusercontent.com/4rtofl/Gasho.Epic/main/stable.json" } as Env, { fetcher: gh.fetcher });
		assert.deepEqual(gh.urls, [`${RELEASES}/latest/download/${file}`], stable);
	}
	assert.doesNotMatch(read("cloudflare.config.ts"), /\bSTABLE\b|stable\.json/);
});

// ---- the settings of the Worker, and the commands that run it (Gasho.Hub#406) ----

test("cloudflare.config.ts has the settings wrangler.jsonc had", () => {
	// Read as text: cf/config is not there to import, as CI runs these tests without npm install.
	const config = read("cloudflare.config.ts")
		.replace(/^\s*\/\/.*$/gm, "")
		.replace(/\s+/g, " ");
	for (const setting of [
		'name: "gasho-hub-install"',
		'entrypoint: "src/index.ts"',
		'compatibilityDate: "2026-11-01"',
		"workersDev: false",
		"observability: { enabled: true, }",
		'triggers: [ triggers.fetch({ pattern: "gasho.4rtofl.org/hub/*", zone: "4rtofl.org", }), ]',
		`env: { RELEASES: bindings.text("${RELEASES}"), }`,
	]) {
		assert.ok(config.includes(setting), setting);
	}
});

test("the scripts run cf, and wrangler.jsonc is gone", () => {
	assert.equal(fs.existsSync(new URL("../wrangler.jsonc", import.meta.url)), false);
	const { scripts, devDependencies } = JSON.parse(read("package.json"));
	assert.equal(scripts.dev, "cf dev");
	assert.equal(scripts.deploy, "cf deploy");
	assert.equal(scripts.tail, "cf observability tail --worker gasho-hub-install");
	// cf build runs wrangler.
	assert.deepEqual(Object.keys(devDependencies).sort(), ["cf", "wrangler"]);
});

test("the README shows the commands of cf, and none of wrangler", () => {
	const readme = read("README.md");
	assert.doesNotMatch(readme, /wrangler (dev|deploy|tail|login)|npx wrangler|wrangler\.jsonc/);
	for (const command of ["npx cf auth login", "npx cf deploy", "npx cf dev", "npx cf observability tail --worker gasho-hub-install"]) {
		assert.ok(readme.includes(command), command);
	}
});
