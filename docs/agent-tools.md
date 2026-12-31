<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 入力欄のツール：Plan・ゴール・オーケストレーションと Codex の Fast（protocol）

入力欄のツールのボタンから、4 つのエージェントのセッションで Fast・Plan・ゴールとオーケストレーションを切り替えます（4rtofl/Gasho.Epic#2100）。切り替えるのは gasho-daemon（4rtofl/Gasho.Daemon#585）で、ボタンを出すのは Gasho.GPUI（4rtofl/Gasho.GPUI#1154）です。gasho-hub は、そのための項目を確かめて中継します（4rtofl/Gasho.Hub#446）。使う画面は Gasho Canary だけです。

この文書と gasho-hub の実装（`go/internal/relay/check.go`・`client.go`）と試験（`agenttools_test.go`）が、gasho-hub の中継の正です。項目の型は Gasho.Daemon の `protocol/schema/protocol.ts` にあります。

## 足した項目

どれも省ける項目で、古い gasho-daemon と古いアプリは送りません。

| 足した所 | フィールド | 意味 |
|---|---|---|
| `features` と `AgentInfo.operations` | `"plan"`・`"goal"`・`"orchestration"` | `session.input` の同じ名前の項目を受けるか。`features` は gasho-daemon が、`operations` はそのエージェントのセッションが受けるか |
| `AgentInfo.models`（`AgentModel`） | `fast?: boolean` | Fast を使えるモデル |
| `SessionInfo` | `plan?: boolean`・`orchestration?: boolean` | 今オンか |
| `session.input` | `plan?: boolean` | Plan をオン（`true`）・オフ（`false`）にする。省くと、今のまま |
| `session.input` | `goal?: boolean` | `true` で、この入力の文をゴールにして始める。この 1 通だけに効く |
| `session.input` | `orchestration?: boolean` | オーケストレーションをオン・オフにする。省くと、今のまま |

Codex の Fast は、前からある `session.input` と `SessionInfo` の `fast` を使います。

## gasho-hub のすること

- `AgentModel` の `fast` は、`true` のときだけ `MachineInfo` へ写す
- `SessionInfo` の `plan`・`orchestration` は、中身を見ずにそのまま渡す
- `session.input` の `plan`・`goal`・`orchestration` は、次のときに gasho-daemon へ送らずに断る。操作の記録には `[plan: on]`・`[goal: on]`・`[orchestration: off]` のように書く
  - 真偽値でない：「Plan の指定が正しくありません。」「ゴールの指定が正しくありません。」「オーケストレーションの指定が正しくありません。」
  - その working server の `features` に無い：「この working server の gasho-daemon は古いため、次のものを扱えません：Plan、ゴール。gasho-daemon を更新してください。」（`fast`・`simplify` と同じ形）
  - `features` にはあり、そのセッションのエージェントの `operations` に無い：「このセッションのエージェントでは、オーケストレーションを使えません。」（`simplify` と同じ形）
- `session.input` の `fast` は、今までどおり `features` だけを見る。エージェントかモデルが Fast を使えないときは、gasho-daemon が `unapplied` で答える

## 前の gasho-hub につないだとき

前の gasho-hub は、`features` と `operations` の `plan`・`goal`・`orchestration` と、`AgentModel` の `fast` を落とします。画面は、`features` と `operations` の両方にあるものだけを出し、Codex の Fast は `fast` のあるモデルにだけ出すので、どれも出ません。`SessionInfo` の `plan`・`orchestration` は前の gasho-hub でも届くので、それだけで対応しているとみなしません。
