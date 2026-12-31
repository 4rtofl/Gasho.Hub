<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# G2RUSL の返答と「回答を簡略化」（protocol）

G2RUSL は、エージェントが返答の中の動くカードを書くための小さな言語です（4rtofl/Gasho.Epic#1460）。文を読む・検査する・計算するのは gasho-daemon（4rtofl/Gasho.Daemon#409・#410）で、カードを描くのは Gasho.GPUI です。gasho-hub は、そのための項目を中継するだけで、G2RUSL の文は読みも検査もしません（4rtofl/Gasho.Hub#366）。

この文書と gasho-hub の実装（`go/internal/relay/check.go`・`client.go`・`daemon.go`）と試験（`g2rusl_test.go`）が、gasho-hub の中継の正です。項目の型は Gasho.Daemon の `protocol/schema/protocol.ts` にあります。

## 足した項目

どれも省ける項目で、古い gasho-daemon と古いアプリは送りません。

| 足した所 | フィールド | 意味 |
|---|---|---|
| `capabilities`（gasho-daemon → gasho-hub）と `MachineInfo` | `canLaunchG2rusl?: boolean` | `session.launch` の `g2rusl` を受けるか |
| `session.launch` | `g2rusl?: boolean` | そのセッションのエージェントに、G2RUSL のツールと決まりを渡す |
| `session.input` | `simplify?: boolean` | 「回答を簡略化」をオン（`true`）・オフ（`false`）にする。省くと、今のまま |
| `SessionInfo` | `simplify?: boolean` | 「回答を簡略化」がオンのとき `true` |
| `features` と `AgentInfo.operations` | `"simplify"` | `session.input` の `simplify` を受けるか。`features` は gasho-daemon が、`operations` はそのエージェントのセッションが受けるか |
| `TranscriptBlock` の `text` | `cards?: { ticket, source, words }[]` | `text` の中の札（`[g2:<ticket>]` だけの行）のカード。`source` は G2RUSL の文の全体（32 KB まで）、`words` は描いた姿の文（4,000 文字まで） |
| `GitHubRefItem`（`github.refs` の答え） | `checks?: { state, done, total }` | PR の CI の結果と、終わった数・全部の数 |

## gasho-hub のすること

- `canLaunchG2rusl` は、`true` のときだけ `MachineInfo` へ写す
- `session.launch` の `g2rusl` は、真偽値でなければ「G2RUSL の指定が正しくありません。」で断り、ほかはそのまま中継する。`tables` と同じく、アプリが `canLaunchG2rusl` を言う working server にだけ送る（古い gasho-daemon は、知らないフィールドのある `session.launch` を断る）
- `session.input` の `simplify` は、次のときに gasho-daemon へ送らずに断る。操作の記録には `[simplify: on]`・`[simplify: off]` と書く
  - 真偽値でない：「回答を簡略化の指定が正しくありません。」
  - その working server の `features` に `simplify` が無い：「この working server の gasho-daemon は古いため、次のものを扱えません：回答を簡略化。gasho-daemon を更新してください。」（`ultracode`・`fast` と同じ形）
  - `features` にはあり、そのセッションのエージェントの `operations` に無い：「このセッションのエージェントでは、回答を簡略化を使えません。」
- `transcript.append`・`transcript.page` の `cards`、`SessionInfo` の `simplify`、`github.refs` の答えの `checks` は、中身を見ずにそのまま渡す

## 大きさ

gasho-hub が受けるメッセージは 16 MB までです（`go/internal/ws/ws.go` の `MaxMessage`）。`cards` は 1 つの `text` に 4 枚まで、1 ページの合計は 4 MB までで、gasho-daemon が、超える分を古い返答から外します。gasho-hub は `cards` のための上限を持ちません。`g2rusl_test.go` の `TestTheCardsOfAReplyReachTheScreensWhole` が、ほかの中身が 8 MB あるページに 4 MB の `cards` を足しても、欠けずに届くことを確かめます。
