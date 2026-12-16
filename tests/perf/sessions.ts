// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// A working server's list of sessions as large as a real one, for run.ts's machines (4rtofl/Gasho.Epic#924): 58
// sessions, about 72 KB as a Gasho server sends the whole machine, with ids, paths, titles and numbers that differ from
// session to session as a real list's do, so that it compresses about as much as a real one (4 times, with zlib's
// level 1). The same seed gives the same list; `round` changes the tokens of one session, as a gasho-daemon sends its
// list again while Claude works.

/** A small generator of numbers from a seed (mulberry32). */
function generator(seed: number): (n: number) => number {
  let a = seed >>> 0;
  return (n) => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return Math.floor((((t ^ (t >>> 14)) >>> 0) / 4294967296) * n);
  };
}

const REPOS = ["Gasho.Hub", "Gasho.Web", "Gasho.Daemon", "Gasho.GPUI", "Gasho.Mobile", "Gasho.Epic", "Bobert", "dotfiles"];
const WORDS = ["画面", "接続", "圧縮", "試験", "直す", "足す", "遅い", "一覧", "端末", "通知", "fix", "review", "CI", "PR", "release", "worktree", "sessions", "hub", "transcript", "の", "を", "で", "に"];
const PROMPTS = [
  "4rtofl/Gasho.Hub#%d を実装し、sub PR にしてマージまで進めてください。親の Epic を読んでから直す。",
  "CI が落ちたので gh run view --log-failed で読んで直してください (#%d)。main と衝突したら取り込む。",
  "レビューの指摘を直して、試験を足してください (#%d)。手元では軽い確かめだけを流す。",
  "画面の写しを撮って #%d の PR に貼ってください。UI/UX の変更は無い。",
  "#%d の作業を続けてください。終わったら親のセッションに報告する。",
];
const REPLIES = [
  "試験を足し、CI に流しました。go の job が通るのを待っています。",
  "main を取り込み、衝突を直しました。もう一度チェックを待ちます。",
  "PR を出しました。必須のチェックが通ると自動でマージされます。",
  "指摘のとおり、数え方は縮める前のバイトのままにしました。",
  "手元では gofmt -l go だけを流し、ほかは CI に任せます。",
];
const ACTIVITIES = ["Bash: gh pr checks %d --watch --interval 60", "Edit: go/internal/ws/ws.go", "Read: docs/sessions.md", "Grep: CompressionMode", "Bash: gofmt -l go"];
const STATUSES = ["idle", "busy", "waiting", "idle", "idle"];

export const SESSIONS = 58;

/** The list of `round`: the same as round 0 but for the tokens of session round % SESSIONS, which grow with round. */
export function sessions(round = 0, seed = 924): Record<string, unknown>[] {
  const r = generator(seed);
  const pick = <T>(xs: readonly T[]): T => xs[r(xs.length)] as T;
  const hex = (n: number) => Array.from({ length: n }, () => "0123456789abcdef"[r(16)]).join("");
  const uuid = () => [hex(8), hex(4), hex(4), hex(4), hex(12)].join("-");
  const text = (n: number) => Array.from({ length: n }, () => pick(WORDS)).join("");
  return Array.from({ length: SESSIONS }, (_, i) => {
    const repo = pick(REPOS);
    const title = text(3 + r(6));
    const issue = 100 + r(900);
    const startedAt = 1_765_000_000_000 + r(1_000_000_000);
    const tokens = { input: r(200_000), output: r(80_000), cacheRead: r(5_000_000), cacheCreation: r(400_000) };
    if (round > 0 && i === round % SESSIONS) tokens.output += round * 37;
    const tokenHours = Array.from({ length: 4 + r(8) }, (_, h) => [Math.floor(startedAt / 3_600_000) + h, { input: r(50_000), output: r(20_000), cacheRead: r(900_000) }]);
    const status = pick(STATUSES);
    const s: Record<string, unknown> = {
      sessionId: uuid(),
      cwd: `/home/rg/repos/${repo}-worktrees/${issue}-${hex(6)}`,
      branch: `feat/${issue}-${hex(6)}`,
      title,
      lastPrompt: pick(PROMPTS).replace("%d", String(issue)),
      lastReply: pick(REPLIES),
      activity: pick(ACTIVITIES).replace("%d", String(issue)),
      status,
      agent: pick(["claude", "codex"]),
      model: pick(["claude-opus-5-5", "claude-sonnet-5-5", "gpt-5.3-codex"]),
      managed: r(4) !== 0,
      rcMode: "server",
      terminal: `${repo}-${hex(4)}`,
      startedAt,
      updatedAt: startedAt + r(10_000_000),
      tokens,
      tokenHours,
      prLinks: [`https://github.com/4rtofl/${repo}/pull/${1 + r(1000)}`],
    };
    if (status !== "idle") s.work = { startedAt: startedAt + r(1_000_000), outputTokens: r(80_000) };
    return s;
  });
}
