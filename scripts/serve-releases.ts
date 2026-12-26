// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Serves releases from a folder as gasho.4rtofl.org/hub/ does (infra/install), for a trial Gasho and the checks of the
// update (scripts/check-update.sh): point GASHO_HUB_RELEASES at what it prints. The folder holds a release per
// version, as pack.ts builds it in dist/release (scripts/next-release.ts puts one there):
//
//   <dir>/<version>/manifest.json, install.sh, gasho-hub-<platform>.tar.gz
//
// and it answers:
//
//   /hub/<version>/manifest.json, /hub/<version>/install.sh     the file
//   /hub/<version>/<tarball>                                       302 to /github/…, which is 302 to /assets/… (the
//                                                                     two redirects of the real one), the file at last
//   /hub/latest.json, /hub/install.sh                           the --latest version's, else 404 (pre-releases only)
//
// With --web WEBDIR, it serves gasho-web's releases too, as gasho.4rtofl.org/web/ does, for the versions
// from before 4rtofl/Gasho.Hub#411, which take them (<webdir>/<version>/ as for gasho-hub: scripts/published.ts): /web/<version>/<file>, and /web/latest.json and
// /web/install.sh of the newest version there (--web-latest says another).
//
//   node scripts/serve-releases.ts <dir> [--port N] [--host H] [--latest VERSION] [--web WEBDIR [--web-latest VERSION]]
//
// The port is 0 (any) by default; the first line it prints is the base URL. It logs each request after it.
import fs from "node:fs";
import http from "node:http";
import path from "node:path";

const VERSION_RE = /^\d{1,9}\.\d{1,9}\.\d{1,9}$/;
const FILE_RE = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;

export interface Options {
  dir: string;
  latest?: string;
  /** gasho-web's releases, and the version of /web/latest.json (the newest one there when not given). */
  web?: string;
  webLatest?: string;
}

/** The newest version in dir (a folder per version). */
export function newest(dir: string): string | undefined {
  const key = (v: string) => v.split(".").map(Number);
  const versions = fs.readdirSync(dir).filter((v) => VERSION_RE.test(v));
  versions.sort((a, b) => {
    const [x, y] = [key(a), key(b)];
    for (let i = 0; i < 3; i++) if (x[i] !== y[i]) return x[i] - y[i];
    return 0;
  });
  return versions.at(-1);
}

/** What a path is answered with: a file, a redirect, or 404. */
export function route(o: Options, url: string): { file: string } | { redirect: string } | { status: 404 } {
  const parts = url.split("?")[0].split("/").filter((p) => p !== "");
  const fileIn = (dir: string, version: string, name: string) => {
    if (!VERSION_RE.test(version) || !FILE_RE.test(name)) return undefined;
    const f = path.join(dir, version, name);
    return fs.existsSync(f) && fs.statSync(f).isFile() ? f : undefined;
  };
  const file = (version: string, name: string) => fileIn(o.dir, version, name);
  const [top, a, b] = parts;
  if (top === "web" && o.web) {
    const latest = o.webLatest ?? newest(o.web);
    const f =
      parts.length === 2 && (a === "latest.json" || a === "install.sh") && latest
        ? fileIn(o.web, latest, a === "latest.json" ? "manifest.json" : a)
        : parts.length === 3
          ? fileIn(o.web, a, b)
          : undefined;
    return f ? { file: f } : { status: 404 };
  }
  if (parts.length === 2 && top === "hub" && (a === "latest.json" || a === "install.sh") && o.latest) {
    const f = file(o.latest, a === "latest.json" ? "manifest.json" : a);
    if (f) return { file: f };
  }
  if (parts.length === 3 && top === "hub") {
    const f = file(a, b);
    if (f && b.endsWith(".tar.gz")) return { redirect: `/github/${a}/${b}` };
    if (f) return { file: f };
  }
  if (parts.length === 3 && top === "github" && file(a, b)) return { redirect: `/assets/${a}/${b}` };
  if (parts.length === 3 && top === "assets") {
    const f = file(a, b);
    if (f) return { file: f };
  }
  return { status: 404 };
}

export function serve(o: Options, port: number, host: string): Promise<http.Server> {
  const server = http.createServer((req, res) => {
    const r = route(o, req.url ?? "/");
    const said = "file" in r ? 200 : "redirect" in r ? 302 : 404;
    console.log(`${req.method} ${req.url} ${said}`);
    if ("file" in r) {
      res.writeHead(200, { "content-type": "application/octet-stream", "content-length": fs.statSync(r.file).size });
      fs.createReadStream(r.file).pipe(res);
    } else if ("redirect" in r) {
      res.writeHead(302, { location: r.redirect, "content-length": 0 });
      res.end();
    } else {
      res.writeHead(404, { "content-type": "text/plain" });
      res.end("Not Found\n");
    }
  });
  return new Promise((resolve) => server.listen(port, host, () => resolve(server)));
}

if (import.meta.main) {
  const args = process.argv.slice(2);
  const opt = (name: string) => {
    const i = args.indexOf(name);
    if (i < 0) return undefined;
    const v = args[i + 1];
    args.splice(i, 2);
    return v;
  };
  const port = Number(opt("--port") ?? 0);
  const host = opt("--host") ?? "127.0.0.1";
  const latest = opt("--latest");
  const web = opt("--web");
  const webLatest = opt("--web-latest");
  const [dir] = args;
  const bad = (v: string | undefined) => v !== undefined && !VERSION_RE.test(v);
  if (!dir || args.length !== 1 || !fs.existsSync(dir) || bad(latest) || bad(webLatest) || (web !== undefined && !fs.existsSync(web))) {
    console.error("usage: node scripts/serve-releases.ts <dir> [--port N] [--host H] [--latest VERSION] [--web WEBDIR [--web-latest VERSION]]");
    process.exit(2);
  }
  const server = await serve({ dir: path.resolve(dir), latest, web: web && path.resolve(web), webLatest }, port, host);
  const at = server.address();
  if (at && typeof at === "object") console.log(`http://${host}:${at.port}/hub`);
}
