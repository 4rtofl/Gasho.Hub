// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// A fake push service for the Web Push scenarios: an HTTPS server on the loopback, with a certificate of a CA made for
// the test run, which the Gasho server under test trusts through its environment (SSL_CERT_FILE, as OpenSSL and Go read
// it). What it is sent is checked and decrypted as a browser and a push service would (RFC 8291 and 8292), and kept as
// what can be compared: the headers, the VAPID claims, the payload. The ciphertext itself differs every time, and is not
// kept.
import { execFileSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import https from "node:https";
import os from "node:os";
import path from "node:path";
import type { Scene } from "./scenario.ts";

let made: { ca: string; key: string; cert: string } | undefined;

/** A CA and a certificate it signed for localhost and 127.0.0.1, made once per test process. */
function certificates(): { ca: string; key: string; cert: string } {
  if (made) return made;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gasho-parity-push-"));
  const run = (args: string[]) => execFileSync("openssl", args, { cwd: dir, stdio: "pipe" });
  run(["req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-keyout", "ca.key", "-out", "ca.pem", "-days", "2", "-subj", "/CN=gasho parity test CA"]);
  run(["req", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-keyout", "server.key", "-out", "server.csr", "-subj", "/CN=localhost"]);
  fs.writeFileSync(path.join(dir, "ext.cnf"), "basicConstraints=CA:FALSE\nkeyUsage=digitalSignature\nextendedKeyUsage=serverAuth\nsubjectAltName=DNS:localhost,IP:127.0.0.1\n");
  run(["x509", "-req", "-in", "server.csr", "-CA", "ca.pem", "-CAkey", "ca.key", "-CAcreateserial", "-out", "server.pem", "-days", "2", "-extfile", "ext.cnf"]);
  made = { ca: path.join(dir, "ca.pem"), key: fs.readFileSync(path.join(dir, "server.key"), "utf8"), cert: fs.readFileSync(path.join(dir, "server.pem"), "utf8") };
  process.on("exit", () => fs.rmSync(dir, { recursive: true, force: true }));
  return made;
}

/** The environment that makes a Gasho server trust the fake push service. */
export function trustEnv(): Record<string, string> {
  const { ca } = certificates();
  return { SSL_CERT_FILE: ca };
}

/** A browser's side of a subscription: its key pair and secret. */
export interface BrowserKeys {
  ecdh: crypto.ECDH;
  auth: Buffer;
  p256dh: string;
  authB64: string;
}

export function browserKeys(): BrowserKeys {
  const ecdh = crypto.createECDH("prime256v1");
  ecdh.generateKeys();
  const auth = crypto.randomBytes(16);
  return { ecdh, auth, p256dh: ecdh.getPublicKey().toString("base64url"), authB64: auth.toString("base64url") };
}

/** Decrypts an aes128gcm message as the browser does (RFC 8291); what is wrong in it is said instead. */
function decrypt(body: Buffer, ua: BrowserKeys): unknown {
  const salt = body.subarray(0, 16);
  const rs = body.readUInt32BE(16);
  const idlen = body.readUInt8(20);
  const asPublic = body.subarray(21, 21 + idlen);
  const data = body.subarray(21 + idlen);
  const shared = ua.ecdh.computeSecret(asPublic);
  const info = Buffer.concat([Buffer.from("WebPush: info\0"), ua.ecdh.getPublicKey(), asPublic]);
  const ikm = Buffer.from(crypto.hkdfSync("sha256", shared, ua.auth, info, 32));
  const cek = Buffer.from(crypto.hkdfSync("sha256", ikm, salt, Buffer.from("Content-Encoding: aes128gcm\0"), 16));
  const nonce = Buffer.from(crypto.hkdfSync("sha256", ikm, salt, Buffer.from("Content-Encoding: nonce\0"), 12));
  const decipher = crypto.createDecipheriv("aes-128-gcm", cek, nonce);
  decipher.setAuthTag(data.subarray(data.length - 16));
  const plain = Buffer.concat([decipher.update(data.subarray(0, data.length - 16)), decipher.final()]);
  return { rs, idlen, delimiter: plain[plain.length - 1], payload: JSON.parse(plain.subarray(0, plain.length - 1).toString("utf8")) };
}

/** The VAPID header (RFC 8292) as a push service checks it: the claims, and whether the key signed them. */
function vapid(authorization: string): unknown {
  const m = /^vapid t=([\w-]+)\.([\w-]+)\.([\w-]+), k=([\w-]+)$/.exec(authorization);
  if (!m) return { malformed: authorization };
  const [, header = "", claims = "", signature = "", k = ""] = m;
  const point = Buffer.from(k, "base64url");
  const key = crypto.createPublicKey({ key: { kty: "EC", crv: "P-256", x: point.subarray(1, 33).toString("base64url"), y: point.subarray(33).toString("base64url") }, format: "jwk" });
  const signed = crypto.verify("sha256", Buffer.from(`${header}.${claims}`), { key, dsaEncoding: "ieee-p1363" }, Buffer.from(signature, "base64url"));
  const h = JSON.parse(Buffer.from(header, "base64url").toString()) as Record<string, unknown>;
  const c = JSON.parse(Buffer.from(claims, "base64url").toString()) as { aud?: string; exp?: number; sub?: string };
  // 12 hours from now, give or take the time the test takes.
  const expIn = typeof c.exp === "number" ? c.exp - Date.now() / 1000 : NaN;
  return { header: h, aud: c.aud, sub: c.sub, expIn12h: expIn > 12 * 3600 - 60 && expIn <= 12 * 3600, signed, k };
}

export interface PushService {
  /** Its origin, as `<push-service>` in the recording. */
  origin: string;
  /** An endpoint of it; `status` is what it answers there (201 unless set). */
  endpoint(name: string): string;
  status: Record<string, number>;
  /** Waits until `n` messages came since the last take, and gives them sorted by endpoint. */
  take(n: number, ms?: number): Promise<unknown[]>;
  /** How many came since the last take (after waiting `ms` for more). */
  count(ms?: number): Promise<number>;
  close(): Promise<void>;
}

/** Starts a fake push service; `keys` are the browsers' keys of its endpoints, to decrypt with. */
export async function pushService(s: Scene, keys: Map<string, BrowserKeys>): Promise<PushService> {
  const { key, cert } = certificates();
  const status: Record<string, number> = {};
  let posts: { endpoint: string; seen: unknown }[] = [];
  const server = https.createServer({ key, cert }, (req, res) => {
    const chunks: Buffer[] = [];
    req.on("data", (c: Buffer) => chunks.push(c));
    req.on("end", () => {
      const endpoint = `${origin}${req.url ?? ""}`;
      const ua = keys.get(endpoint);
      const body = Buffer.concat(chunks);
      let decrypted: unknown;
      try {
        decrypted = ua ? decrypt(body, ua) : { unknownEndpoint: true };
      } catch (e) {
        decrypted = { undecryptable: e instanceof Error ? e.message : String(e) };
      }
      const h = req.headers;
      posts.push({
        endpoint,
        seen: {
          method: req.method,
          path: req.url,
          headers: { "content-encoding": h["content-encoding"], "content-type": h["content-type"], ttl: h.ttl, urgency: h.urgency },
          vapid: vapid(String(h.authorization ?? "")),
          body: decrypted,
        },
      });
      const code = status[req.url ?? ""] ?? 201;
      res.writeHead(code, { "content-type": "text/plain" }).end(code >= 300 ? "nope" : "");
    });
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", () => r()));
  // A scenario that fails leaves it open: it must not keep the test process running.
  server.unref();
  const port = (server.address() as { port: number }).port;
  const origin = `https://localhost:${port}`;
  s.secret(`localhost:${port}`, "<push-service>");
  const wait = async (until: () => boolean, ms: number) => {
    const end = Date.now() + ms;
    while (!until() && Date.now() < end) await new Promise((r) => setTimeout(r, 20));
  };
  return {
    origin,
    status,
    endpoint: (name) => `${origin}/${name}`,
    async take(n, ms = 5000) {
      await wait(() => posts.length >= n, ms);
      const got = posts.sort((a, b) => a.endpoint.localeCompare(b.endpoint)).map((p) => p.seen);
      posts = [];
      return got;
    },
    async count(ms = 300) {
      await new Promise((r) => setTimeout(r, ms));
      return posts.length;
    },
    // A Gasho server keeps its connections to a push service open for the next message: they are cut, or close would
    // wait for them.
    close: () =>
      new Promise<void>((r) => {
        server.close(() => r());
        server.closeAllConnections();
      }),
  };
}
