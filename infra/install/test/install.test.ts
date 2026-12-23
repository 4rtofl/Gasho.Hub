// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";
import { type CacheLike, type Env, handle, route, STABLE_LINE, stableInstallSh, stableVersion } from "../src/install.ts";

const RELEASES = "https://github.com/4rtofl/Gasho.Hub/releases";
const STABLE = "https://raw.githubusercontent.com/4rtofl/Gasho.Epic/main/stable.json";
const env: Env = { RELEASES, STABLE };
const BASE = "https://gasho.4rtofl.org";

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
	const res = await handle(get("/hub/1.0.0/gasho-hub-linux-x64.tar.gz"), { RELEASES: `${RELEASES}/`, STABLE });
	assert.equal(res.headers.get("Location"), `${RELEASES}/download/hub-v1.0.0/gasho-hub-linux-x64.tar.gz`);
});

// ---- the Stable channel (Gasho.Epic#261) ----

const INSTALL_SH = "#!/bin/sh\n# install.sh of 1.40.0\nset -eu\nVERSION=\"1.40.0\"\n";

/** stable.json naming hub 1.40.0, and the files of that release and of the latest (1.42.0). */
function stableGitHub(stable: string | number = '{"epic":"abc","daemon":"1.41.0","hub":"1.40.0","web":"1.39.0"}') {
	return github({
		[STABLE]: stable,
		[`${RELEASES}/download/hub-v1.40.0/install.sh`]: INSTALL_SH,
		[`${RELEASES}/download/hub-v1.40.0/manifest.json`]: '{"version":"1.40.0"}',
		[`${RELEASES}/latest/download/install.sh`]: "#!/bin/sh\necho 1.42.0\n",
		[`${RELEASES}/latest/download/manifest.json`]: '{"version":"1.42.0"}',
	});
}

test("the Stable paths are routed to the release stable.json names", () => {
	assert.deepEqual(route("/hub/stable/latest.json", RELEASES), { kind: "stable", file: "manifest.json", type: "application/json" });
	assert.deepEqual(route("/hub/stable/install.sh", RELEASES), { kind: "stable", file: "install.sh", type: "text/plain; charset=utf-8" });
});

test("stable.json's hub is read only when it is a version", () => {
	assert.equal(stableVersion('{"epic":"abc","daemon":"1.2.3","hub":"1.2.4","web":"1.2.5"}'), "1.2.4");
	assert.equal(stableVersion('{"hub":"1.2.4"}'), "1.2.4");
	for (const text of ["", "not json", "null", "[]", '"1.2.3"', '{"daemon":"1.2.3"}', '{"hub":"v1.2.3"}', '{"hub":"1.2"}', '{"hub":123}']) {
		assert.equal(stableVersion(text), null, text);
	}
});

test("/hub/stable/latest.json is the manifest.json of stable.json's version; /hub/latest.json stays the latest (Beta)", async () => {
	const gh = stableGitHub();
	const res = await handle(get("/hub/stable/latest.json"), env, { fetcher: gh.fetcher });
	assert.equal(res.status, 200);
	assert.equal(res.headers.get("Content-Type"), "application/json");
	assert.equal(res.headers.get("Cache-Control"), "public, max-age=300");
	assert.equal(await res.text(), '{"version":"1.40.0"}');
	assert.deepEqual(gh.urls, [STABLE, `${RELEASES}/download/hub-v1.40.0/manifest.json`]);

	const beta = await handle(get("/hub/latest.json"), env, { fetcher: gh.fetcher });
	assert.equal(await beta.text(), '{"version":"1.42.0"}');
	const betaSh = await handle(get("/hub/install.sh"), env, { fetcher: gh.fetcher });
	assert.equal(await betaSh.text(), "#!/bin/sh\necho 1.42.0\n");
});

test("/hub/stable/install.sh is that release's install.sh, starting the Stable channel after its first line", async () => {
	const gh = stableGitHub();
	const res = await handle(get("/hub/stable/install.sh"), env, { fetcher: gh.fetcher });
	assert.equal(res.status, 200);
	assert.equal(res.headers.get("Content-Type"), "text/plain; charset=utf-8");
	assert.equal(await res.text(), `#!/bin/sh\n${STABLE_LINE}\n# install.sh of 1.40.0\nset -eu\nVERSION="1.40.0"\n`);
	assert.equal(stableInstallSh("#!/bin/sh"), `#!/bin/sh\n${STABLE_LINE}\n`);
});

test("when stable.json changes, /hub/stable/latest.json follows once the cache lets it", async () => {
	const files: Record<string, string> = {
		[STABLE]: '{"hub":"1.40.0"}',
		[`${RELEASES}/download/hub-v1.40.0/manifest.json`]: '{"version":"1.40.0"}',
		[`${RELEASES}/download/hub-v1.41.0/manifest.json`]: '{"version":"1.41.0"}',
	};
	const fetcher = (async (url: string) => (files[url] === undefined ? new Response("", { status: 404 }) : new Response(files[url]))) as typeof fetch;
	const c = memoryCache();
	const deps = { fetcher, cache: c.cache, waitUntil: c.waitUntil };
	assert.equal(await (await handle(get("/hub/stable/latest.json"), env, deps)).text(), '{"version":"1.40.0"}');
	await c.settled();
	files[STABLE] = '{"hub":"1.41.0"}';
	// Kept in the cache for FOUND_TTL: still the version before.
	assert.equal(await (await handle(get("/hub/stable/latest.json"), env, deps)).text(), '{"version":"1.40.0"}');
	// Once the cache has let it go: the new one.
	assert.equal(await (await handle(get("/hub/stable/latest.json"), env, { fetcher })).text(), '{"version":"1.41.0"}');
});

test("while stable.json is not there, /hub/stable/* are 404 for a minute", async () => {
	for (const path of ["/hub/stable/latest.json", "/hub/stable/install.sh"]) {
		const gh = stableGitHub(404);
		const c = memoryCache();
		const res = await handle(get(path), env, { fetcher: gh.fetcher, cache: c.cache, waitUntil: c.waitUntil });
		await c.settled();
		assert.equal(res.status, 404, path);
		assert.equal(res.headers.get("Cache-Control"), "public, max-age=60", path);
		assert.deepEqual(gh.urls, [STABLE], path);
		assert.equal(c.entries.size, 1);
	}
});

test("a stable.json that cannot be read, or names no version of gasho-hub, is 502 and not cached", async () => {
	const cases: [string, (string | number)?][] = [
		["unreadable", 503],
		["not JSON", "<html>"],
		["no hub", '{"daemon":"1.2.3"}'],
		["not a version", '{"hub":"latest"}'],
	];
	for (const [what, stable] of cases) {
		const gh = stableGitHub(stable);
		const c = memoryCache();
		const logs: string[] = [];
		const res = await handle(get("/hub/stable/latest.json"), env, { fetcher: gh.fetcher, cache: c.cache, waitUntil: c.waitUntil }, (s) => logs.push(s));
		await c.settled();
		assert.equal(res.status, 502, what);
		assert.equal(res.headers.get("Cache-Control"), "no-store", what);
		assert.equal(c.entries.size, 0, what);
		assert.equal(logs.length, 1, what);
	}
	const res = await handle(get("/hub/stable/latest.json"), env, {
		fetcher: (async () => {
			throw new Error("network down");
		}) as typeof fetch,
	}, () => undefined);
	assert.equal(res.status, 502);
});

test("stable.json is waited for 5 seconds too: then /hub/stable/* are 502", async (t) => {
	const waits = noWaiting(t);
	for (const path of ["/hub/stable/latest.json", "/hub/stable/install.sh"]) {
		for (const part of ["answer", "file"] as const) {
			const { res, logs, cached } = await ask(path, stalledGitHub(part));
			assert.equal(res.status, 502, path);
			assert.equal(cached, 0, path);
			assert.equal(logs.length, 1, path);
		}
	}
	assert.deepEqual(waits, [5000, 5000, 5000, 5000]);
});

test("when the release stable.json names cannot be fetched, /hub/stable/latest.json is a 302 to it on GitHub", async (t) => {
	noWaiting(t);
	const stable = '{"hub":"1.40.0"}';
	const url = `${RELEASES}/download/hub-v1.40.0/manifest.json`;
	assertSentToGitHub(await ask("/hub/stable/latest.json", github({ [STABLE]: stable, [url]: 503 }).fetcher), url, "503");
	assertSentToGitHub(await ask("/hub/stable/latest.json", stalledGitHub("file", { [STABLE]: stable })), url, "stalled");
});

test("/hub/stable/install.sh stays 502 then: the one on GitHub has no STABLE_LINE, and would install the Beta channel", async (t) => {
	noWaiting(t);
	const stable = '{"hub":"1.40.0"}';
	const url = `${RELEASES}/download/hub-v1.40.0/install.sh`;
	for (const fetcher of [github({ [STABLE]: stable, [url]: 503 }).fetcher, stalledGitHub("file", { [STABLE]: stable })]) {
		const { res, logs, cached } = await ask("/hub/stable/install.sh", fetcher);
		assert.equal(res.status, 502);
		assert.equal(res.headers.get("Location"), null);
		assert.equal(res.headers.get("Cache-Control"), "no-store");
		assert.equal(cached, 0);
		assert.equal(logs.length, 1);
	}
});

test("stable.json naming a version without a release is 404", async () => {
	const gh = stableGitHub('{"hub":"9.9.9"}');
	for (const path of ["/hub/stable/latest.json", "/hub/stable/install.sh"]) {
		const res = await handle(get(path), env, { fetcher: gh.fetcher });
		assert.equal(res.status, 404, path);
	}
});

test("stable.json is read without a token", async () => {
	let init: RequestInit | undefined;
	await handle(get("/hub/stable/latest.json"), env, {
		fetcher: (async (url: string, i: RequestInit) => {
			if (url === STABLE) init = i;
			return new Response(url === STABLE ? '{"hub":"1.0.0"}' : "{}");
		}) as typeof fetch,
	});
	const headers = init?.headers as Record<string, string>;
	assert.ok(headers["User-Agent"]);
	assert.equal(headers.Authorization, undefined);
});
