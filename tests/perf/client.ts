// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The WebSocket peers of the measuring side (a fake gasho-daemon and fake browsers), for run.ts and its worker threads
// (worker.ts). They keep nothing, unlike the parity tests' Peer, which records every message, and do as little as they
// can for each message, so that they are not what limits the numbers.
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

  constructor(url: string, headers: Record<string, string> = {}) {
    // No check that a text is UTF-8: the parity tests check what the Gasho servers send.
    this.ws = new WebSocket(url, { headers, maxPayload: 64 * 1024 * 1024, skipUTF8Validation: true });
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
export async function page(wsUrl: string, cookie: string): Promise<Client> {
  const c = new Client(`${wsUrl}/ws/client`, { cookie });
  await Promise.all([c.opened, c.next("snapshot")]);
  return c;
}

/** What only an `event` has, whichever order a Gasho server writes its keys in. */
const EVENT = Buffer.from('"type":"event"');

/** Counts the events `c` receives, without reading them, until there are `count`; others go on as before. */
export function countEvents(c: Client, count: number): Promise<void> {
  return new Promise((resolve) => {
    let n = 0;
    c.onRaw = (data) => {
      if (!data.includes(EVENT)) return false;
      if (++n === count) {
        c.onRaw = undefined;
        resolve();
      }
      return true;
    };
  });
}
