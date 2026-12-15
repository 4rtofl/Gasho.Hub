// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios from 4rtofl/Gasho.Legacy's apps/hub/test/media.test.ts: images and videos Claude sent in a session, served
// to browsers over HTTP (GET /media/…), read part by part from a fake gasho-daemon.
import { setup } from "../lib/fixtures.ts";
import { type Peer, type Scene, scenario } from "../lib/scenario.ts";
import type { Hub } from "../lib/hub.ts";

const FILE = "/tmp/claude-1000/x/scratchpad/shot.png";
const MAX_MEDIA_PART = 1024 * 1024;

type Ask = { requestId: string; sessionId: string; path: string; offset: number; length: number };
type Reply = { type: "media"; requestId: string; error?: string; notFound?: boolean; media?: { mime: string; size: number; mtime: number; offset: number; data: string } };

/**
 * A fake working server that answers media.get from `files` (or `answer`, when set) until `stop()`. Each answer is
 * recorded without its data, as its size: the parts of a large file would not fit in a recording.
 */
function workingServer(d: Peer) {
  const files = new Map<string, Buffer>();
  const asked: Ask[] = [];
  let answer: ((m: Ask) => Reply) | undefined;
  let stopped = false;
  const partOf = (m: Ask): Reply => {
    const bytes = m.sessionId === "s1" ? files.get(m.path) : undefined;
    if (!bytes) return { type: "media", requestId: m.requestId, error: "ファイルがありません。", notFound: true };
    const data = bytes.subarray(m.offset, m.offset + m.length).toString("base64");
    return { type: "media", requestId: m.requestId, media: { mime: "image/png", size: bytes.length, mtime: 1_700_000_000_000, offset: m.offset, data } };
  };
  const loop = (async () => {
    while (!stopped) {
      const m = (await d.next("media.get", 1000).catch(() => undefined)) as unknown as Ask | undefined;
      if (!m) continue;
      asked.push(m);
      const reply = answer?.(m) ?? partOf(m);
      const shown = reply.media ? { ...reply, media: { ...reply.media, data: `<${Buffer.from(reply.media.data, "base64").length} bytes>` } } : reply;
      d.send(reply, shown);
    }
  })();
  return {
    files,
    asked,
    answer: (a: ((m: Ask) => Reply) | undefined) => {
      answer = a;
    },
    partOf,
    stop: async () => {
      stopped = true;
      await loop;
    },
  };
}

async function start(s: Scene) {
  const { hub, m, b } = await setup(s);
  const d = await s.daemon(hub, m, { version: "0.18.0", ignore: ["plugins"] });
  const w = workingServer(d);
  // A scenario that fails before it stops the working server still lets the test's process end.
  s.onDispose(w.stop);
  const url = (file = FILE, session = "s1") => `/media/${m.id}/${session}?path=${encodeURIComponent(file)}`;
  const get = (headers: Record<string, string> = {}, file?: string) => s.http(hub, "GET", url(file), { headers: { cookie: b.cookie, ...headers } });
  return { hub, m, b, w, url, get };
}

/** A response's body, or how reading it failed: for a body cut off on purpose. */
async function bodyOf(hub: Hub, p: string, cookie: string) {
  const res = await fetch(`${hub.url}${p}`, { headers: { cookie } });
  try {
    return { status: res.status, bytes: (await res.arrayBuffer()).byteLength };
  } catch {
    return { status: res.status, cutOff: true };
  }
}

scenario("media.test.ts:68", "only a registered browser gets a file, and only by GET or HEAD", async (s) => {
  const { hub, m, b, w, url } = await start(s);
  w.files.set(FILE, Buffer.from("PNG!"));
  await s.http(hub, "GET", url());
  await s.http(hub, "POST", url(), { headers: { cookie: b.cookie } });
  await s.http(hub, "GET", `/media/${m.id}?path=x`, { headers: { cookie: b.cookie } });
  await s.http(hub, "GET", `/media/${m.id}/%E0%A4%A?path=x`, { headers: { cookie: b.cookie } });
  await w.stop();
});

scenario("media.test.ts:75", "the whole file, with its type, size and version", async (s) => {
  const { hub, b, w, url, get } = await start(s);
  const bytes = Buffer.from(Array.from({ length: 5000 }, (_, i) => i % 251));
  w.files.set(FILE, bytes);
  const res = await fetch(`${hub.url}${url()}`, { headers: { cookie: b.cookie } });
  const etag = res.headers.get("etag") ?? "";
  s.fact("whole", {
    status: res.status,
    headers: Object.fromEntries(["content-type", "content-length", "accept-ranges", "x-content-type-options", "content-disposition", "content-security-policy", "cache-control", "last-modified"].map((h) => [h, res.headers.get(h)])),
    same: Buffer.from(await res.arrayBuffer()).equals(bytes),
    etag,
  });
  await get({ "if-none-match": etag });
  await get({ "if-none-match": `W/${etag}, "x"` });
  w.asked.length = 0;
  const head = await fetch(`${hub.url}${url()}`, { method: "HEAD", headers: { cookie: b.cookie } });
  s.fact("head", { status: head.status, length: head.headers.get("content-length"), asked: w.asked.map((m) => m.length) });
  await w.stop();
});

scenario("media.test.ts:103", "a Range gets that part of the file; a suffix the end of it; one beyond the file is refused", async (s) => {
  const { w, get } = await start(s);
  const bytes = Buffer.from(Array.from({ length: 1000 }, (_, i) => 65 + (i % 26)));
  w.files.set(FILE, bytes);
  await get({ range: "bytes=10-19" });
  await get({ range: "bytes=990-" });
  await get({ range: "bytes=-5" });
  await get({ range: "bytes=1000-" });
  await get({ range: "bytes=0-1" });
  await get({ range: "bytes=0-1", "if-range": '"old"' });
  await get({ range: "bytes=0-1,3-4" });
  await w.stop();
});

scenario("media.test.ts:129", "a large file is read from the working server part by part", async (s) => {
  const { hub, b, w, url } = await start(s);
  const bytes = Buffer.alloc(MAX_MEDIA_PART * 2 + 12345);
  for (let i = 0; i < bytes.length; i++) bytes[i] = (i * 7) % 256;
  w.files.set(FILE, bytes);
  w.asked.length = 0;
  const res = await fetch(`${hub.url}${url()}`, { headers: { cookie: b.cookie } });
  s.fact("same", Buffer.from(await res.arrayBuffer()).equals(bytes));
  s.fact("asked", w.asked.map((m) => [m.offset, m.length]));
  await w.stop();
});

scenario("media.test.ts:147", "what the working server cannot give is answered with why", async (s) => {
  const { hub, b, w, get } = await start(s);
  w.files.set(FILE, Buffer.from("PNG!"));
  await get({}, "/tmp/none.png");
  await s.http(hub, "GET", `/media/other-machine/s1?path=${encodeURIComponent(FILE)}`, { headers: { cookie: b.cookie } });
  await get({}, "relative.png");
  await get({}, "");
  // Any well-formed type is taken (media.test.ts:108); one that is not is a wrong answer.
  w.answer((m) => ({ type: "media", requestId: m.requestId, media: { mime: "application", size: 4, mtime: 1, offset: m.offset, data: "UE5HIQ==" } }));
  await get();
  w.answer((m) => ({ type: "media", requestId: m.requestId, error: "読めません。" }));
  await get();
  w.answer(undefined);
  await w.stop();
});

// From go/internal/media/media_test.go (4rtofl/Gasho.Epic#73): the files Claude sent that are not images or videos.
scenario("media/media_test.go:108", "an image or a video is shown, and saved with download=1; any other file is always saved, HTML too", async (s) => {
  const { hub, b, w, url } = await start(s);
  let typed: [string, Buffer] = ["image/png", Buffer.from("png")];
  w.answer((m) => {
    const [mime, bytes] = typed;
    const data = bytes.subarray(m.offset, m.offset + m.length).toString("base64");
    return { type: "media", requestId: m.requestId, media: { mime, size: bytes.length, mtime: 1_700_000_000_000, offset: m.offset, data } };
  });
  const big = Buffer.alloc(MAX_MEDIA_PART * 2 + 48);
  for (let i = 0; i < big.length; i++) big[i] = "0123456789abcdef".charCodeAt(i % 16);
  const files: [string, string, string, Buffer][] = [
    ["/tmp/a.png", "image/png", "", Buffer.from("png")],
    ["/tmp/v.mp4", "video/mp4", "", Buffer.from("mp4")],
    ["/tmp/a.png", "image/png", "1", Buffer.from("png")],
    ["/tmp/v.mp4", "video/mp4", "1", Buffer.from("mp4")],
    ["/tmp/写真 1.png", "image/png", "1", Buffer.from("png")],
    ["/tmp/a.png", "image/png", "0", Buffer.from("png")],
    ["/tmp/資料 一覧.zip", "application/octet-stream", "", big],
    ["/tmp/report.pdf", "application/octet-stream", "", Buffer.from("%PDF-1.7")],
    ["/tmp/a b.csv", "application/octet-stream", "", Buffer.from("a,b\n1,2\n")],
    // A working server that still gives a type of its own: HTML is saved, not run.
    ["/tmp/x.html", "text/html", "", Buffer.from("<script>alert(1)</script>")],
    ["/tmp/x.html", "application/octet-stream", "1", Buffer.from("<p>")],
    // An SVG keeps its own policy, shown or saved.
    ["/tmp/a.svg", "image/svg+xml", "", Buffer.from("<svg/>")],
    ["/tmp/a.svg", "image/svg+xml", "1", Buffer.from("<svg/>")],
  ];
  for (const [file, mime, download, bytes] of files) {
    typed = [mime, bytes];
    const res = await s.http(hub, "GET", `${url(file)}${download ? `&download=${download}` : ""}`, { headers: { cookie: b.cookie } });
    if (bytes.length > 2000) s.fact(`${file}: as many bytes as the file`, (res.body as { bytes?: number }).bytes === bytes.length);
  }
  await w.stop();
});

scenario("media.test.ts:163", "an SVG is sent with a sandbox, whatever the case of the type the working server gives (#99)", async (s) => {
  const { w, get } = await start(s);
  w.answer((m) => ({ type: "media", requestId: m.requestId, media: { mime: "image/SVG+xml", size: 4, mtime: 1, offset: m.offset, data: m.length ? "PHN2Zw==" : "" } }));
  await get({}, "/tmp/a b(1).svg");
  await w.stop();
});

scenario("media.test.ts:175", "a file that changes while it is sent is cut off, not sent in parts of two versions", async (s) => {
  const { hub, b, w, url } = await start(s);
  w.files.set(FILE, Buffer.alloc(MAX_MEDIA_PART + 10, 1));
  let n = 0;
  w.answer((m) => {
    const r = w.partOf(m);
    // The second part comes from a newer version of the file.
    if (r.media && n++ === 2) r.media.mtime += 1;
    return r;
  });
  s.fact("changed", await bodyOf(hub, url(), b.cookie));
  await w.stop();
});
