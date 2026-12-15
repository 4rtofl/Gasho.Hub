// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// A relay before the Gasho server, on another port, as Tailscale Serve is (https://<name>.ts.net:8443 → 127.0.0.1:7742),
// for the checks of the update (scripts/check-update.sh, Gasho.Hub#36): gasho-web's GASHO_HUB_URL points at it, and the
// Gasho server checks, through it, that it is itself.
//
//   node scripts/fake-relay.ts <target>     forwards each request to <target> (http://host:port), 502 when it cannot
//   node scripts/fake-relay.ts --another    answers /api/health as another Gasho server does (without "self")
//
// It listens on 127.0.0.1, on any port; the first line it prints is its URL. It logs each request after it.
import http from "node:http";

const target = process.argv[2];
if (!target) {
  console.error("usage: node scripts/fake-relay.ts <target> | --another");
  process.exit(2);
}

const server = http.createServer((req, res) => {
  console.log(`${req.method} ${req.url}`);
  if (target === "--another") {
    if (req.url === "/api/health") {
      res.writeHead(200, { "content-type": "application/json; charset=utf-8" });
      res.end(JSON.stringify({ ok: true, version: "0.0.0", protocol: 1 }));
    } else {
      res.writeHead(404).end();
    }
    return;
  }
  const to = new URL(req.url ?? "/", target);
  const forwarded = http.request(
    to,
    { method: req.method, headers: { ...req.headers, host: to.host, "x-forwarded-for": req.socket.remoteAddress } },
    (answer) => {
      res.writeHead(answer.statusCode ?? 502, answer.headers);
      answer.pipe(res);
    },
  );
  forwarded.on("error", () => {
    if (!res.headersSent) res.writeHead(502);
    res.end();
  });
  req.pipe(forwarded);
});

server.listen(0, "127.0.0.1", () => {
  const address = server.address();
  if (address && typeof address === "object") console.log(`http://127.0.0.1:${address.port}`);
});
