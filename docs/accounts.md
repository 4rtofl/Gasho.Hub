<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# セッションのアカウントと使用量（protocol）

セッションごとにアカウントを選ぶこと、アカウントごとの使用量、API 接続のアカウントについて、gasho-hub が確かめて中継することを書きます。機能ごとの元の Issue は次の表にあります。

| 機能 | 元の Issue |
|---|---|
| セッションごとに Claude Code のアカウントを選ぶ | 4rtofl/Gasho.Epic#498 |
| Codex のセッションごとにアカウントを選ぶ | 4rtofl/Gasho.Epic#499 |
| アカウントごとの使用量 | 4rtofl/Gasho.Epic#500 |
| API 接続を Claude Code のアカウントとして選ぶ | 4rtofl/Gasho.Epic#715 |
| 機械ごとのアカウントの一覧と＋からの登録（Beta 機能 `unified-accounts` として足した。今は On/Off が無い。[compatibility.md](compatibility.md)） | 4rtofl/Gasho.Epic#777 |
| セッションのアカウントの切り替え（Beta 機能 `session-account-switch`） | 4rtofl/Gasho.Epic#994 |
| アカウントとセッションの CVP（Beta 機能 `cvp-model-label`、[compatibility.md](compatibility.md)） | 4rtofl/Gasho.Epic#1069 |

gasho-hub の実装は `go/internal/relay/accounts.go`・`go/internal/relay/usage.go`、試験は `go/internal/relay/accounts_relay_test.go`・`go/internal/relay/accounts_api_test.go`・`go/internal/relay/accounts_test.go` です。

## セッションのアカウント

- gasho-daemon は、`capabilities` で、Claude Code のセッションのアカウントを選べるなら `canPickAccount`、Codex のなら `canPickCodexAccount` を言う
- gasho-hub は、`account` の付いた `session.launch`・`session.fork`・`session.resume` を、そのエージェントの `canPickAccount`・`canPickCodexAccount` を言わない working server（古い gasho-daemon）には送らずに断る（そうした gasho-daemon は、既定のアカウントでセッションを始めてしまうため）。`session.fork` はもとのセッションの `agent` で、`session.resume` は Claude Code のものとして見る
- `account` は 1〜100 文字の文字列。違う形のものは断る。`account` が無ければ、今までどおりそのエージェントの既定のアカウントで動く

## セッションのアカウントの切り替え

- 動いている Claude Code のセッションを、別のアカウントで続け直す命令 `session.switchAccount`（`sessionId` と、切り替え先の `account`）。gasho-daemon は、セッションを休止して、そのアカウントで起こす。断る条件（ターンの最中、ログインしていないアカウント、API 接続で動いている会話など）は gasho-daemon が決める（4rtofl/Gasho.Daemon の `docs/accounts.md`）
- gasho-daemon は、切り替えられるとき `capabilities` で `canSwitchAccount` を言う（4rtofl/Gasho.Daemon#343 より前の gasho-daemon は、Beta 機能 `session-account-switch` が有効なあいだだけ言った）。gasho-hub は、`true` のときだけ `MachineInfo` へ写す
- gasho-hub は、`sessionId` が無い・`account` が 1〜100 文字の文字列でない命令を断る。`canSwitchAccount` を言わない working server には送らずに断る（古い gasho-daemon は知らない命令に答えないため）
- 操作の記録の要約は、セッションの名前と `[account: <アカウントの名前>]`

## アカウントごとの使用量

- gasho-daemon は、既定のほかのアカウントの使用量を読めるなら、`capabilities` で `canReadAccountUsage` を言う
- gasho-hub は、`canReadAccountUsage` を言わない working server への `agent`・`account` の付いた `usage.get` を送らずに断り、その画面に理由を `machine.usage` の `error` で返す
- gasho-hub は使用量を working server・エージェント・アカウントごとに覚え、既定の Claude Code のアカウントのものだけを `snapshot` に入れてすべての画面に配る。ほかのアカウントのものは、`agent`・`account` の付いた `usage.get` を送った画面にだけ配る

## API 接続のアカウント

登録は working server の `gasho-daemon account add-api` で行うか、`unified-accounts` が有効なら画面から `account.api.add`（下の節）で行います。起動は今までの `session.launch` の `account` にその id を載せるだけです。

- gasho-daemon は、API 接続のアカウントを `AgentAccount` に `api: { name, model }`（表示名とモデル名）を付けて送る
- gasho-hub は `api` の `name`（1〜64 文字）と `model`（1〜200 文字）を確かめ、制御文字を含むものや形の違うものはそのアカウントごと落とし、ほかの欄（URL や API キーが付いて届いても）は落とす
- `api` を持つアカウントは `email` と `plan` を落として `default` を常に false にし、それを既定にする `account.default.set` を断る
- 操作の記録では、API 接続のアカウントを表示名で出す

## 機械ごとのアカウントの一覧と＋からの登録

Beta 機能 `unified-accounts`（4rtofl/Gasho.Epic#777）で、画面はアカウントを機械ごとの 1 つの一覧にし、＋からプロバイダ（Claude Code・Codex・Antigravity・API 接続）を選んで登録します。gasho-hub が足したのは、Antigravity のアカウントと、画面からの API 接続の登録の中継です。

### Antigravity のアカウント

- `MachineAccounts` に `antigravity?: AgentAccounts` を足した（Claude Code・Codex と同じ形。`home` は ~/.gemini のログイン）。gasho-hub は Claude Code・Codex と同じく、`id`・`status`・`default`・`email`・`plan`・`login` のほかの欄を落とす
- `account.login.start`・`account.login.code`・`account.login.cancel`・`account.logout`・`account.default.set` は `agent: "antigravity"` を受ける。Antigravity のログインは `AccountLogin` の `needsCode: true`（ページに出た認可コードを貼る）
- gasho-daemon は、Antigravity の `account.*` に答え、`accounts.antigravity` を送るなら、`capabilities` で `canManageAntigravityAccounts` を言う。gasho-hub は、それを言わない working server（古い gasho-daemon）への `agent: "antigravity"` の `account.*` を送らずに断る
- gasho-daemon は、Antigravity のセッションのアカウントを選べるなら `canPickAntigravityAccount` を言う。gasho-hub は、それを言わない working server への `account` の付いた Antigravity の `session.launch`・`session.fork`（もとのセッションが Antigravity のもの）を送らずに断る
- Antigravity の使用量は、今までどおりアカウントごとには読まない（`usage.get` の `agent: "antigravity"` は送らない）

### 画面からの API 接続の登録（`account.api.add`）

- コマンドは `{ type: "account.api.add"; name: string; url: string; model: string; contextTokens?: number; key: string }`。答えは `CommandResult` で、足せたときは `account` に、足した API 接続の `AgentAccount.id` が入る。足した API 接続の名前とモデルは、今までどおり `capabilities` の `accounts.claude` で届く
- gasho-daemon は、`account.api.add` に答えるなら `capabilities` で `canAddApiAccount` を言う。gasho-hub は、それを言わない working server には送らずに断る
- gasho-hub は、中身を `gasho-daemon account add-api` と同じに確かめる。`name` は前後の空白を除いて 1〜64 文字、`model` は 1〜200 文字で、どちらも制御文字を含まない。`url` は 2048 バイトまでで空白と制御文字を含まず、`https://` か、この機械（`localhost`・`*.localhost`・ループバック）・プライベートアドレス・Tailscale（`100.64.0.0/10`・`fd7a:115c:a1e0::/48` を含む `fc00::/7`・`*.ts.net`）への `http://`。ユーザー名やパスワードを含む URL は断る。`contextTokens` は 1〜100000000 の整数、`key` は前後の空白を除いて 1〜4096 バイトで、空白と制御文字を含まない
- gasho-hub は、gasho-daemon に protocol の欄（`type`・`name`・`url`・`model`・`contextTokens`・`key`）だけを送る

### API キーを残さない

API キーは、画面から gasho-hub を通って gasho-daemon に届きますが、gasho-hub はどこにも残しません（4rtofl/Gasho.Epic#497 の決まりを #777 で変えた）。gasho-daemon は、今までの API 接続のキーと同じく `accounts/api-keys/<id>`（0600）にだけ置き、`capabilities`・結果・ログには出しません。

- `key` は hub.db に保存しない。操作の記録（hub.db の events と、すべての画面に配る `event`）には `[api] <名前> (<モデル>)` だけを書き、URL と `key` は書かない
- gasho-hub のログ・断りの文（検査の誤りも含む）に `key` を出さない
- `key` は、答えを待つあいだだけメモリに持つ。gasho-daemon の答えの `error`（`login.error` も）に `key` が入っていたら `…` に置き換え、`account` に入っていたら落とす。答えは、送った画面にだけ返す
- 試験 `TestTheKeyOfAnAPIConnectionAddedReachesTheWorkingServerOnly` が、ログ・hub.db のファイル・ほかの画面と送った画面に届いたものの、どこにもキーと URL が無いことを確かめる

## アカウントの CVP（`account.cvp.set`）

Beta 機能 `cvp-model-label`（4rtofl/Gasho.Epic#1069）で、画面は Claude Code のアカウントごとに「CVP（Cyber Verification Program）が有効」を On・Off し、CVP が有効な Opus・Sonnet・Mythos のセッションのモデル名の後ろに「CVP」と出します（Fable と Haiku には出しません。claude.ai でも、その 2 つには印が付かないため）。形は Gasho.Daemon の `protocol/schema/protocol.ts`（4rtofl/Gasho.Daemon#321）と同じです。

- `AgentAccount` に `cvp?: boolean` を足した。Claude Code のアカウントで「CVP が有効」と設定したときだけ `true` が付く。gasho-hub は、`accounts.claude` の API 接続でないアカウントの `cvp: true` だけを残し、ほかの値と、API 接続・Codex・Antigravity のアカウントに付いたものは落とす
- コマンドは `{ type: "account.cvp.set"; agent: "claude"; account: string; enabled: boolean }`。答えは `CommandResult` で、`account.default.set` と同じく、gasho-daemon は変えたあとのアカウントの一覧を `capabilities` で配り直す
- gasho-hub は、`agent` が `claude` でないもの（「CVP は、Claude Code のアカウントだけに設定できます。」）、`enabled` が真偽値でないもの、`account` が 1〜100 文字の制御文字を含まない文字列でないものを断る。`account` が API 接続のときも断る（「API 接続には、CVP を設定できません。」）
- gasho-daemon は、`account.cvp.set` に答えるなら `capabilities` で `canSetAccountCvp` を言う。gasho-hub は、それを `MachineInfo.canSetAccountCvp` で画面に配り、言わない working server（古い gasho-daemon）には送らずに断る
- 操作の記録には `[claude] <メールアドレス> (<id>) [cvp: on|off]` を書く
- セッションの CVP の状態 `SessionInfo.cvp?: { enabled: boolean; tier?: string; source: "account" | "refusal" }` は、gasho-daemon が決めて送る。今はアカウントの設定から（`source: "account"`、`tier` なし）だけで、Claude Code が API に断られたときの記録から知る `source: "refusal"` と `tier` は 4rtofl/Gasho.Epic#1080 で足す。gasho-hub は、ほかの `SessionInfo` の欄と同じく中身を見ずに画面へ配る
