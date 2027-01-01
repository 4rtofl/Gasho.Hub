<!--
SPDX-FileCopyrightText: 2027 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# ソフトの導入・Git の設定・GitHub CLI のログイン（protocol）

画面から、working server にエージェント（Claude Code・Codex・Antigravity CLI・Qwen Code）と GitHub CLI を入れ、Git の名前とメールアドレスを設定し、GitHub CLI にログインする命令と、進み具合の知らせを足しました（4rtofl/Gasho.Epic#2163、4rtofl/Gasho.Hub#454）。エージェントのログインは、今までどおり `account.login.start` など（[accounts.md](accounts.md)）です。

この文書と gasho-hub の実装（`go/internal/relay/setup.go`・`client.go`・`daemon.go`）と試験（`setup_test.go`・`setup_relay_test.go`）が、gasho-hub の中継の正です。型の正は Gasho.Daemon の `protocol/schema/protocol.ts`（`SetupTool`）、入れ方と状態の見方の正は Gasho.Daemon の `docs/tools.md` です。

## メッセージ

画面の命令には、ほかの命令と同じく `requestId` と `machine` も付けます。答えは、どれも `command.result` です。

| どこ | 形 | 意味 |
|---|---|---|
| 画面 → gasho-hub → gasho-daemon | `{ type: "setup.get" }` | ソフトの今の状態を聞く。答えの `setupTools` に 6 つとも入る |
| 同じ | `{ type: "setup.install", tool, termsAccepted?: boolean }` | `tool`（`claude`・`codex`・`antigravity`・`qwen`・`git`・`gh`）を入れる。始まると `ok: true` を返し、進み具合は `setup.tool` で届く。規約への同意（`termsAccepted: true`）が無ければ gasho-daemon が断る。管理者の権限が要るときは `ok: false` で、`setupTools` の `manualCommand` に、利用者が実行するコマンドが入る |
| 同じ | `{ type: "setup.git", name, email }` | Git の全体の設定に、名前とメールアドレスを書く |
| 同じ | `{ type: "setup.github.login" }` | GitHub CLI のログインを始める。答えの `login` に、確認コード（`userCode`）と開く先（`url`）が入る |
| 同じ | `{ type: "setup.github.login.cancel", loginId }` | そのログインをやめる |
| `capabilities`（gasho-daemon → gasho-hub）と `MachineInfo` | `canSetUpTools?: boolean` | `setup.*` に答え、`setup.tool` を送るか |
| gasho-daemon → gasho-hub | `{ type: "setup.tool", tool: SetupTool }` | ソフト 1 つの今の状態。導入とログインが進むたびに送る |
| gasho-hub → 画面 | `{ type: "setup.tool", machine: string, tool: SetupTool }` | その working server のソフトの今の状態 |

## gasho-hub のすること

- そのマシンの `canSetUpTools` が無ければ、gasho-daemon へ送らずに断る（「この working server の gasho-daemon は古いため、ソフトの導入とログインを扱えません。gasho-daemon を更新してください。」）。古い gasho-daemon は知らない命令に答えないため
- 形が正しくなければ、gasho-daemon へ送らずに断る。`tool` は上の 6 つ、`termsAccepted` は真偽値、`name` は 1〜200 文字、`email` は `@` のある 320 文字まで（どちらも改行と `<` `>` は入らない）、`loginId` は 100 文字まで
- 答えは 45 秒まで待ち（`setup.github.login.cancel` は 15 秒）、そのまま画面に渡す
- `setup.get` は見るだけなので、操作の記録に残さず、更新を待つあいだも通す。ほかの命令は操作の記録に残すが、書くのはソフトの名前だけで、Git の名前とメールアドレスは書かない
- `setup.tool` は、`machine` を付けて、つながっているすべての画面に配る
- 確認コードと Git のメールアドレスが入るので、`setup.tool` の中身と命令の答えは、覚えず、ログにもデータベースにも書かない。あとから開いた画面は、`setup.get` で今の状態（途中の導入とログインも入る）を聞く
- `capabilities` の `canSetUpTools` は、`true` のときだけ `MachineInfo` へ写す。新しい `hello` を受けたら、前の接続の値を消す
