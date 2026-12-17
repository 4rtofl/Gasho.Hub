// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The peers of the measuring side, for run.ts and its worker threads (worker.ts): WebSocket peers (a fake gasho-daemon
// and fake browsers), and an HTTP connection. They keep nothing, unlike the parity tests' Peer, which records every
// message, and do as little as they can for each message, so that they are not what limits the numbers.
import type { IncomingMessage } from "node:http";
import net from "node:net";
import { WebSocket } from "ws";

export type Message = Record<string, unknown> & { type?: string };

export const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

export class Client {
  private ws: WebSocket;
  private waiters: { want: (m: Message) => boolean; resolve: (m: Message) => void }[] = [];
  /** Called with every message no waiter took. */
  onMessage: (m: Message) => void = () => undefined;
  /** Called first with every message as it came: when it says true, the message is not read any further. */
  onRaw?: (data: Buffer) => boolean;
  readonly opened: Promise<void>;
  private readonly closed: Promise<void>;
  private socket?: net.Socket;

  /**
   * `compress`: it offers permessage-deflate, as a browser does (4rtofl/Gasho.Epic#924). Without it, it does not, so
   * that what the other parts of the load measure is not changed by a Gasho server that compresses.
   */
  constructor(url: string, headers: Record<string, string> = {}, { compress = false } = {}) {
    // No check that a text is UTF-8: the parity tests check what the Gasho servers send.
    this.ws = new WebSocket(url, { headers, maxPayload: 64 * 1024 * 1024, skipUTF8Validation: true, perMessageDeflate: compress });
    this.ws.once("upgrade", (res: IncomingMessage) => (this.socket = res.socket as net.Socket));
    // Listening from the start: a Gasho server sends a browser its snapshot as soon as it is open.
    this.ws.on("message", (data: Buffer) => {
      if (this.onRaw?.(data)) return;
      const m = JSON.parse(String(data)) as Message;
      const i = this.waiters.findIndex((w) => w.want(m));
      if (i >= 0) this.waiters.splice(i, 1)[0]?.resolve(m);
      else this.onMessage(m);
    });
    this.opened = new Promise((resolve, reject) => this.ws.once("open", () => resolve()).once("error", reject));
    // Once open, an error ends the connection, which is all that is wanted of it.
    this.ws.on("error", () => undefined);
    this.closed = new Promise((resolve) => this.ws.once("close", () => resolve()));
  }

  static async open(url: string, headers: Record<string, string> = {}): Promise<Client> {
    const c = new Client(url, headers);
    await c.opened;
    return c;
  }

  /** The bytes read from its connection so far, as they came (compressed, where they were). */
  bytesRead(): number {
    return this.socket?.bytesRead ?? 0;
  }

  /** The extensions the Gasho server agreed on ("" for none). */
  get extensions(): string {
    return this.ws.extensions;
  }

  send(m: unknown): void {
    this.ws.send(JSON.stringify(m));
  }

  next(type: string, ms = 30_000): Promise<Message> {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error(`no ${type} in ${ms} ms`)), ms);
      timer.unref();
      this.waiters.push({ want: (m) => m.type === type, resolve: (m) => (clearTimeout(timer), resolve(m)) });
    });
  }

  /** Closes it as a page that is closed does, and waits until it is closed (or, after `ms`, drops it). */
  async end(ms = 5000): Promise<void> {
    this.ws.close();
    await Promise.race([this.closed, sleep(ms)]);
    this.ws.terminate();
  }

  close(): void {
    this.ws.terminate();
  }
}

/** A browser's page of `cookie` on the Gasho server at `wsUrl`, connected and given its snapshot. */
export async function page(wsUrl: string, cookie: string, opts: { compress?: boolean } = {}): Promise<Client> {
  const c = new Client(`${wsUrl}/ws/client`, { cookie }, opts);
  await Promise.all([c.opened, c.next("snapshot")]);
  return c;
}

/** Counts the events `c` receives, without reading them, until there are `count`; others go on as before. */
export function countEvents(c: Client, count: number): Promise<void> {
  return countOf(c, "event", count);
}

/**
 * Counts the messages of `type` `c` receives, without reading them, until there are `count`; others go on as before.
 * A message is told by what only one of its type has, whichever order a Gasho server writes its keys in.
 */
export function countOf(c: Client, type: string, count: number): Promise<void> {
  const mark = Buffer.from(`"type":${JSON.stringify(type)}`);
  return new Promise((resolve) => {
    let n = 0;
    c.onRaw = (data) => {
      if (!data.includes(mark)) return false;
      if (++n === count) {
        c.onRaw = undefined;
        resolve();
      }
      return true;
    };
  });
}

/**
 * A connection to a Gasho server kept alive, that asks one GET at a time and reads of each answer only its status and
 * where it ends (by its Content-Length, or its chunks). Node's HTTP client spent more on asking than the Gasho server
 * spent on answering: two threads of it were kept busy at about 9000 requests a second.
 */
export class HttpConn {
  private socket: net.Socket;
  private got: Buffer = Buffer.alloc(0);
  private waiting?: { what: string; resolve: () => void; reject: (e: Error) => void };
  private failed?: Error;
  private readonly host: string;
  readonly opened: Promise<void>;

  constructor(port: number) {
    this.host = `127.0.0.1:${port}`;
    this.socket = net.connect(port, "127.0.0.1");
    this.socket.setNoDelay(true);
    this.opened = new Promise((resolve, reject) => this.socket.once("connect", () => resolve()).once("error", reject));
    this.socket.on("data", (d: Buffer) => {
      this.got = this.got.length ? Buffer.concat([this.got, d]) : d;
      this.read();
    });
    this.socket.on("error", (e) => this.fail(e));
    this.socket.on("close", () => this.fail(new Error(`${this.host} closed the connection`)));
  }

  /** The bytes of a GET of `path`, with `headers`, to send with get. */
  request(path: string, headers: Record<string, string> = {}): Buffer {
    const lines = [`GET ${path} HTTP/1.1`, `Host: ${this.host}`, ...Object.entries(headers).map(([k, v]) => `${k}: ${v}`)];
    return Buffer.from(`${lines.join("\r\n")}\r\n\r\n`);
  }

  /** Sends `request` and waits for its whole answer, which must be 200. */
  get(request: Buffer): Promise<void> {
    if (this.failed) return Promise.reject(this.failed);
    return new Promise((resolve, reject) => {
      this.waiting = { what: request.toString("latin1", 0, request.indexOf(" HTTP/1.1")), resolve, reject };
      this.socket.write(request);
    });
  }

  private read(): void {
    const w = this.waiting;
    if (!w) return;
    const head = this.got.indexOf("\r\n\r\n");
    if (head < 0) return;
    const text = this.got.toString("latin1", 0, head);
    const length = /\r\ncontent-length:\s*(\d+)/i.exec(text)?.[1];
    let end: number;
    if (length !== undefined) end = head + 4 + Number(length);
    else if (/\r\ntransfer-encoding:\s*chunked/i.test(text)) {
      // The last chunk, of no bytes, and no trailer (a JSON body has no line of a lone 0).
      const last = this.got.indexOf("\r\n0\r\n\r\n", head + 2);
      if (last < 0) return;
      end = last + 7;
    } else return this.fail(new Error(`${w.what}: an answer with neither Content-Length nor chunks: ${text}`));
    if (this.got.length < end) return;
    this.got = this.got.subarray(end);
    this.waiting = undefined;
    const status = /^HTTP\/1\.[01] (\d{3})/.exec(text)?.[1];
    if (status === "200") w.resolve();
    else w.reject(new Error(`${w.what} answered ${status ?? text}`));
  }

  private fail(e: Error): void {
    this.failed ??= e;
    const w = this.waiting;
    this.waiting = undefined;
    w?.reject(e);
  }

  close(): void {
    this.socket.destroy();
  }
}
