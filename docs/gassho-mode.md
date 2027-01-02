<!--
SPDX-FileCopyrightText: 2027 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 合掌モード（protocol）

合掌モードがオンのとき、エージェントは、装飾の絵文字を 🙏 だけにし、利用者に何かをお願いするときに限って 1 つの返答に 1 回だけ出します（4rtofl/Gasho.Epic#2263）。エージェントに指示を渡すのは gasho-daemon（4rtofl/Gasho.Daemon#651）で、切り替えるのは Gasho.GPUI（4rtofl/Gasho.GPUI#1279）です。gasho-hub は、そのための項目を確かめて中継します（4rtofl/Gasho.Hub#476）。使う画面は Gasho Canary だけです。

この文書と gasho-hub の実装（`go/internal/relay/check.go`・`client.go`）と試験（`gasshomode_test.go`）が、gasho-hub の中継の正です。項目の型は Gasho.Daemon の `protocol/schema/protocol.ts` にあります。

## 足した項目

どれも省ける項目で、古い gasho-daemon と古いアプリは送りません。

| 足した所 | フィールド | 意味 |
|---|---|---|
| `features` と `AgentInfo.operations` | `"gasshoMode"` | `session.input` と `session.launch` の `gasshoMode` を受けるか。`features` は gasho-daemon が、`operations` はそのエージェントが受けるか |
| `session.input`・`session.launch` | `gasshoMode?: boolean` | 合掌モードがオン（`true`）かオフ（`false`）か |

## gasho-hub のすること

- `gasshoMode` は、次のときに gasho-daemon へ送らずに断り、ほかはそのまま中継する。無いときに足すことはしない
  - 真偽値でない：「合掌モードの指定が正しくありません。」
  - その working server の `features` に `gasshoMode` が無い：`session.input` は「この working server の gasho-daemon は古いため、次のものを扱えません：合掌モード。gasho-daemon を更新してください。」、`session.launch` は「この working server の gasho-daemon は古いため、合掌モードを指定してセッションを起動できません。gasho-daemon を更新してください。」
  - `features` にはあり、エージェントの `operations` に無い：`session.input` は「このセッションのエージェントでは、合掌モードを使えません。」、`session.launch` は「このエージェントでは、合掌モードを使えません。」
- オフ（`false`）も、オンと同じように断る。アプリは、`features` と `operations` の両方に `gasshoMode` があるときだけ送る
- 操作の記録には書かない。`simplify` などと違い、アプリが発言のたびに付けるので、書くとすべての発言の要約に付く（`session.launch` の `tables`・`g2rusl` と同じ扱い）
