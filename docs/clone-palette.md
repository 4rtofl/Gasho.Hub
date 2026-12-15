<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 1 本の入力欄で順に選ぶ clone の画面（protocol）

「リポジトリを clone」を、1 本の入力欄でリポジトリ・置き場所・名前の順に選ぶ形にするため（4rtofl/Gasho.Epic#335、4rtofl/Gasho.Hub#138）、working server の GitHub CLI（gh）で clone できるリポジトリの一覧を返すコマンドを protocol に足しました。Beta 機能 `clone-palette`（[beta-features.md](beta-features.md)）として足し、2026-12-14 に正規版になりました（4rtofl/Gasho.Epic#750）。clone そのものは、今の `repo.clone` と `repo.register` で行います。

この文書と gasho-hub の実装（`go/internal/relay/check.go`・`client.go`・`daemon.go`）と試験（`relay_test.go` の `TestTheRepositoriesGhCanCloneAreAskedOfTheWorkingServer`、`check_test.go` の `TestCommands`）が、gasho-hub の中継の正です。

## 型

```ts
/** repo.clone で clone できる GitHub のリポジトリ。 */
interface CloneableRepo {
  owner: string;
  name: string;
  description?: string;
  /** 主な言語（GitHub の名前。"TypeScript"）。 */
  language?: string;
}
```

| 足した所 | フィールド | 意味 |
|---|---|---|
| `capabilities`（gasho-daemon → gasho-hub）と `MachineInfo` | `canListCloneable?: boolean` | `repo.cloneable` に答えるか |
| `CommandResult` | `cloneable?: CloneableRepo[]` | `repo.cloneable` の答え。最後に push された順 |

## メッセージ

### ブラウザー → gasho-hub → gasho-daemon

| type | フィールド | 意味 |
|---|---|---|
| `repo.cloneable` | `requestId`・`machine` | その working server の gh のログインで clone できるリポジトリ（自分の・共同作業者になっている・所属する組織の）を、最後に push された順に最大 300 件。答えは `command.result`（`{ ok: true, cloneable }`、または `{ ok: false, error }`）。gh が無い、ログインしていない、GitHub につなげないときは、理由を書いた `error` で答える |

gasho-daemon は、GitHub の GraphQL API（`gh api graphql` の `viewer.repositories`）を 100 件ずつ、3 ページまで読みます。`gh repo list` は 1 回に 1 つの owner しか出さないため、組織のリポジトリまで 1 つの一覧にするのに GraphQL を使います。

## gasho-hub のすること

- `repo.cloneable` は、そのマシンの `canListCloneable` が無ければ、gasho-daemon へ送らずに断る（「この working server の gasho-daemon は古いため、GitHub のリポジトリの一覧を出せません。gasho-daemon を更新してください。」）。古い gasho-daemon は知らないコマンドに答えないため
- 一覧を読むだけなので、`session.history`・`session.skills` と同じく、操作の記録に残さず、更新を待つあいだも通す
- 答えは 65 秒まで待つ（gasho-daemon は 1 ページを 20 秒まで待つ）
- `capabilities` の `canListCloneable` は、`true` のときだけ `MachineInfo` へ写す
