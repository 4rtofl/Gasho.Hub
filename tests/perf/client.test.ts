// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

import assert from "node:assert/strict";
import http from "node:http";
import net from "node:net";
import { test } from "node:test";
import { HttpConn } from "./client.ts";

async function listen(server: net.Server): Promise<number> {
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", () => r()));
  return (server.address() as net.AddressInfo).port;
}

test("HttpConn: answers by Content-Length and by chunks, one after another on one connection", async () => {
  const seen: string[] = [];
  const server = http.createServer((req, res) => {
    seen.push(`${req.url} ${req.headers.cookie ?? ""} ${req.headers.host}`);
    if (req.url === "/length") return res.end('{"ok":true}');
    if (req.url === "/missing") return res.writeHead(404).end('{"error":"not found"}');
    // Without a length, Node sends chunks; one of them is a line that starts with 0.
    res.write('{"a":"x\r\n0');
    res.write('"}');
    res.end();
  });
  const port = await listen(server);
  const c = new HttpConn(port);
  try {
    await c.opened;
    for (let i = 0; i < 3; i++) {
      await c.get(c.request("/length"));
      await c.get(c.request("/chunks", { Cookie: "gasho_session=b.t" }));
    }
    await assert.rejects(c.get(c.request("/missing")), /GET \/missing answered 404/);
    await c.get(c.request("/length"));
    assert.equal(seen.length, 8);
    assert.equal(seen[1], `/chunks gasho_session=b.t 127.0.0.1:${port}`);
  } finally {
    c.close();
    server.close();
  }
});

test("HttpConn: an answer that comes in pieces, and a connection that is closed", async () => {
  const answer = Buffer.from('HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 11\r\n\r\n{"ok":true}');
  const server = net.createServer((s) => {
    s.once("data", () => {
      // Split inside the head, and inside the body.
      s.write(answer.subarray(0, 20));
      setTimeout(() => s.write(answer.subarray(20, answer.length - 3)), 20);
      setTimeout(() => s.write(answer.subarray(answer.length - 3)), 40);
      s.once("data", () => s.destroy());
    });
  });
  const port = await listen(server);
  const c = new HttpConn(port);
  try {
    await c.opened;
    await c.get(c.request("/api/health"));
    await assert.rejects(c.get(c.request("/api/health")), /closed the connection/);
    await assert.rejects(c.get(c.request("/api/health")), /closed the connection/);
  } finally {
    c.close();
    server.close();
  }
});
