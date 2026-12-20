<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 返答の中の Issue・PR のカード（protocol）

Gasho.GPUI のセッション画面で、エージェントの返答の中の Issue・PR の番号にポインターを置くとカードを出すため（4rtofl/Gasho.Epic#1156、4rtofl/Gasho.Hub#325）、working server の GitHub CLI（gh）で Issue・PR を読む命令 `github.refs` を protocol に足しました。Beta 機能 `github-ref-cards`（[beta-features.md](beta-features.md)）のもので、gasho-daemon は、その機能が有効なときだけ答えます。GitHub への書き込みはせず、トークンは gasho-daemon の機械の外に出しません。

この文書と gasho-hub の実装（`go/internal/relay/check.go`・`client.go`・`daemon.go`）と試験（`relay_test.go` の `TestTheIssuesAndPRsOfAReplyAreReadWithTheWorkingServersGh`、`check_test.go` の `TestTheIssuesAndPRsToReadAreChecked`）が、gasho-hub の中継の正です。答えの型（`GitHubRefResult`・`GitHubRefItem`）は Gasho.Daemon の `protocol/schema/protocol.ts` にあり、gasho-hub は型を持たずにそのまま渡します。

## 型

```ts
/** 読む Issue・PR。 */
interface GitHubRefKey {
  owner: string;
  repo: string;
  number: number;
}
```

| 足した所 | フィールド | 意味 |
|---|---|---|
| `capabilities`（gasho-daemon → gasho-hub）と `MachineInfo` | `canReadGitHubRefs?: boolean` | `github.refs` に答えるか。Beta 機能が有効なときだけ言う |
| `CommandResult` | `githubRefs?: GitHubRefResult[]` | `github.refs` の答え。`refs` の 1 件ごとに `{ owner, repo, number, item }`。`item` が `null` なら、その番号の Issue も PR も無い |
| `CommandResult` | `githubError?: "gh-missing" \| "gh-auth" \| "rate-limit" \| "failed"` | 読めなかったわけ（gh が無い・ログインしていない・API の上限に当たった・ほか） |

## メッセージ

### 画面 → gasho-hub → gasho-daemon

| type | フィールド | 意味 |
|---|---|---|
| `github.refs` | `requestId`・`machine`・`refs`（`GitHubRefKey` を 1〜20 件） | その working server の gh のログインで、Issue・PR を読む。答えは `command.result`（`{ ok: true, githubRefs }`、または `{ ok: false, error, githubError? }`） |

gasho-daemon は、`refs` をまとめて 1 回の `gh api graphql` で読み、同じ Issue・PR の答えを 60 秒覚えます（Gasho.Daemon#335）。

## gasho-hub のすること

- `refs` は 1〜20 件。`owner` は GitHub のユーザー・組織の名前の文字（英数字と `-`、1〜39 文字、`-` で始まらない）、`repo` はリポジトリの名前の文字（英数字と `-`・`_`・`.`、1〜100 文字、`.` と `..` でない）、`number` は 1 から 2147483647（GraphQL の `Int`）の整数。どれかが違えば、gasho-daemon へ送らずに断る（「Issue・PR の指定が正しくありません。」）
- そのマシンの `canReadGitHubRefs` が無ければ、gasho-daemon へ送らずに断る（「この working server の gasho-daemon は古いため、GitHub の Issue・PR を読めません。gasho-daemon を更新し、Beta 機能「返答の中の Issue・PR のカード」を On にしてください。」）。古い gasho-daemon は知らない命令に答えないため
- 読むだけなので、`repo.cloneable` と同じく、操作の記録に残さず、更新を待つあいだも通す。検証ステージの「人が触った」にも数えない（[staging.md](staging.md)）
- 答えは、ほかの命令と同じく 15 秒まで待つ
- 答えの `githubRefs`・`githubError` は、そのまま画面に渡す
- `capabilities` の `canReadGitHubRefs` は、`true` のときだけ `MachineInfo` へ写す
