<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# セッションのアカウントと使用量（protocol）

セッションごとにアカウントを選ぶこと、アカウントごとの使用量、API 接続のアカウントについて、gasho-hub が確かめて中継することを書きます。どれも Beta 機能（[beta-features.md](beta-features.md)）として足し、2026-12-14 に正規版になりました（4rtofl/Gasho.Epic#750）。

| 機能 | 元の Issue |
|---|---|
| セッションごとに Claude Code のアカウントを選ぶ（`session-accounts`） | 4rtofl/Gasho.Epic#498 |
| Codex のセッションごとにアカウントを選ぶ（`codex-account-servers`） | 4rtofl/Gasho.Epic#499 |
| アカウントごとの使用量（`account-usage`） | 4rtofl/Gasho.Epic#500 |
| API 接続を Claude Code のアカウントとして選ぶ（`api-accounts`） | 4rtofl/Gasho.Epic#715 |

gasho-hub の実装は `go/internal/relay/accounts.go`・`go/internal/relay/usage.go`、試験は `go/internal/relay/accounts_relay_test.go`・`go/internal/relay/accounts_test.go` です。

## セッションのアカウント

- gasho-daemon は、`capabilities` で、Claude Code のセッションのアカウントを選べるなら `canPickAccount`、Codex のなら `canPickCodexAccount` を言う
- gasho-hub は、`account` の付いた `session.launch`・`session.fork`・`session.resume` を、そのエージェントの `canPickAccount`・`canPickCodexAccount` を言わない working server（古い gasho-daemon）には送らずに断る（そうした gasho-daemon は、既定のアカウントでセッションを始めてしまうため）。`session.fork` はもとのセッションの `agent` で、`session.resume` は Claude Code のものとして見る
- `account` は 1〜100 文字の文字列。違う形のものは断る。`account` が無ければ、今までどおりそのエージェントの既定のアカウントで動く

## アカウントごとの使用量

- gasho-daemon は、既定のほかのアカウントの使用量を読めるなら、`capabilities` で `canReadAccountUsage` を言う
- gasho-hub は、`canReadAccountUsage` を言わない working server への `agent`・`account` の付いた `usage.get` を送らずに断り、その画面に理由を `machine.usage` の `error` で返す
- gasho-hub は使用量を working server・エージェント・アカウントごとに覚え、既定の Claude Code のアカウントのものだけを `snapshot` に入れてすべての画面に配る。ほかのアカウントのものは、`agent`・`account` の付いた `usage.get` を送った画面にだけ配る

## API 接続のアカウント

登録は working server の `gasho-daemon account add-api` で行い、起動は今までの `session.launch` の `account` にその id を載せるだけです。protocol のコマンドは足していません。

- gasho-daemon は、API 接続のアカウントを `AgentAccount` に `api: { name, model }`（表示名とモデル名）を付けて送る
- gasho-hub は `api` の `name`（1〜64 文字）と `model`（1〜200 文字）を確かめ、制御文字を含むものや形の違うものはそのアカウントごと落とし、ほかの欄（URL や API キーが付いて届いても）は落とす
- `api` を持つアカウントは `email` と `plan` を落として `default` を常に false にし、それを既定にする `account.default.set` を断る
- 操作の記録では、API 接続のアカウントを表示名で出す
