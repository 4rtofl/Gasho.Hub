// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Scenarios from 4rtofl/Gasho.Legacy's apps/hub/test/auth.test.ts (P in Gasho.Hub#4's list of scenes). The other three
// tests of that file (the rate limiter, the allow list, the store's devices) are R: unit tests of gasho-hub (go/).
import { scenario } from "../lib/scenario.ts";

const CODE_RE = /^[A-HJKMNP-Z2-9]{4}-[A-HJKMNP-Z2-9]{4}$/;

scenario("auth.test.ts:14", "pairing codes avoid look-alike characters and accept sloppy input", async (s) => {
  const hub = await s.hub();
  const codes = Array.from({ length: 20 }, () => s.code(hub));
  s.fact("every code avoids look-alike characters", codes.every((c) => CODE_RE.test(c)));
  // Lower case, spaces and no hyphen are taken.
  const sloppy = ` ${codes[0]?.toLowerCase().replace("-", " ")} `;
  await s.http(hub, "POST", "/api/pair", { body: { code: sloppy, kind: "browser", name: "a" } });
  await s.http(hub, "POST", "/api/pair", { body: { code: codes[1]?.replace("-", ""), kind: "browser", name: "b" } });
  await s.http(hub, "POST", "/api/pair", { body: { code: codes[2], kind: "browser", name: "c" } });
});

scenario("auth.test.ts:20", "device cookie round trip", async (s) => {
  const hub = await s.hub();
  const b = await s.browser(hub);
  const [id, token] = b.cookie.slice("gasho_device=".length).split(".");
  s.fact("the cookie is <device id>.<token>", id === b.id && (token?.length ?? 0) > 0);
  // Other cookies beside it, with spaces, are read past.
  await s.http(hub, "GET", "/api/me", { headers: { cookie: `a=1; b = 2; ${b.cookie}` } });
  // A cookie without a dot, or with a wrong token, is no registration.
  await s.http(hub, "GET", "/api/me", { headers: { cookie: "gasho_device=nodot" } });
  await s.http(hub, "GET", "/api/me", { headers: { cookie: `${b.cookie}x` } });
});

scenario("auth.test.ts:69", "store: a pairing code works once and only before it expires", async (s) => {
  const hub = await s.hub();
  const code = s.code(hub);
  await s.http(hub, "POST", "/api/pair", { body: { code: code.toLowerCase().replace("-", ""), kind: "browser", name: "a" } });
  await s.http(hub, "POST", "/api/pair", { body: { code, kind: "browser", name: "b" } });
  await s.http(hub, "POST", "/api/pair", { body: { code: "ABCD-EFGH", kind: "browser", name: "c" } });
  // The expiry (a code used after its time) depends on the clock: an R test.
});
