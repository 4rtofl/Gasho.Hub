<!--
SPDX-FileCopyrightText: 2027 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# worktree が残っているかの確かめ（protocol）

画面のサイドバーは、登録していないリポジトリの worktree を覚えて、セッションが無くなっても行を出し続けます。`gasho-daemon worktree remove` など、画面を通さずに消した worktree の行を外せるよう、フォルダーが残っているかを gasho-daemon に確かめる命令と、worktree を消したことの知らせを足しました（4rtofl/Gasho.Epic#1082、4rtofl/Gasho.Hub#450）。

この文書と gasho-hub の実装（`go/internal/relay/check.go`・`client.go`・`daemon.go`）と試験（`worktreecheck_test.go`、`check_test.go` の `TestTheWorktreesToCheckAreChecked`）が、gasho-hub の中継の正です。型の正は Gasho.Daemon の `protocol/schema/protocol.ts` です。

## メッセージ

| どこ | 形 | 意味 |
|---|---|---|
| 画面 → gasho-hub → gasho-daemon | `{ type: "worktree.check", paths: string[] }`（画面は `requestId`・`machine` も付ける） | `paths` のフォルダーが残っているかを確かめる。答えは `command.result`（`{ ok: true, gone }`、または `{ ok: false, error }`） |
| `CommandResult` | `gone?: string[]` | `paths` のうち、フォルダーが無くなっていたもの。受け取った文字列のまま |
| `capabilities`（gasho-daemon → gasho-hub）と `MachineInfo` | `canCheckWorktrees?: boolean` | `worktree.check` に答えるか |
| gasho-daemon → gasho-hub | `{ type: "worktree.removed" }` | worktree を消し終えた。どれを消したかは言わない |
| gasho-hub → 画面 | `{ type: "worktree.removed", machine: string }` | その working server で worktree が消えた |

画面が行を外すのは、`worktree.check` の答えの `gone` にあるときだけです。`worktree.removed` は、確かめるきっかけにだけ使います。

## gasho-hub のすること

- `worktree.check` の `paths` は、絶対パス（1024 文字まで）の 1〜100 件。違えば、gasho-daemon へ送らずに断る（「確かめる worktree の指定が正しくありません。」）
- そのマシンの `canCheckWorktrees` が無ければ、gasho-daemon へ送らずに断る（「この working server の gasho-daemon は古いため、worktree が残っているかを確かめられません。gasho-daemon を更新してください。」）。古い gasho-daemon は知らない命令に答えないため
- 読むだけなので、操作の記録に残さず、更新を待つあいだも通す。答えは 15 秒まで待ち、そのまま画面に渡す
- `capabilities` の `canCheckWorktrees` は、`true` のときだけ `MachineInfo` へ写す。新しい `hello` を受けたら、前の接続の値を消し、その接続の `capabilities` が言うまで無いものとする。入れ替わった前の接続の `capabilities` が遅れて届いても受けない
- `worktree.removed` は、`machine` を付けて、つながっているすべての画面に配る。覚えておかないので、あとからつないだ画面には届かない
