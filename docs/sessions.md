<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# セッションの一覧の差分（protocol）

gasho-daemon は、セッションのどれかが変わるたびに、一覧を丸ごと送ります（`sessions`）。Claude が作業しているあいだは、変化のほとんどがトークンの数です。gasho-hub は前の一覧と比べ、差分を受けると伝えた画面には、変わったセッションだけを送ります（4rtofl/Gasho.Epic#42）。差分を受けると gasho-hub が伝えた gasho-daemon は、変わったセッションだけを送ります（`sessions.changed`。下の「gasho-daemon からの差分」、4rtofl/Gasho.Epic#927）。

この文書と gasho-hub の実装（`go/internal/relay/sessions.go`）と試験（`relay_test.go`・`sessions_test.go`）が、このメッセージの正です。型の正は Gasho.Daemon の `protocol/schema/protocol.ts` です。

## メッセージ

### ブラウザー → gasho-hub

| type | フィールド | 意味 |
|---|---|---|
| `features` | `features`（文字列の配列） | すべての画面が受けるもの以外に、この画面が受けられるもの。`"machine.sessions"` があれば、この接続には以後 `machine.sessions` を送る。`"session.trustFolder"` は [orchestration.md](orchestration.md#フォルダーを信頼するかの確認) にある。つないだ直後に送る |
| `machine.get` | `machine` | そのマシンの全体を `machine` で送り直す。通し番号の抜けに気づいたときに使う |

古い gasho-hub は、どちらも読み飛ばします（`machine.sessions` も送りません）。

### gasho-hub → ブラウザー

| type | フィールド | 意味 |
|---|---|---|
| `machine.sessions` | `machine`・`seq`・`ids`・`sessions` | `ids` は一覧の全てのセッションの ID を一覧の順に、`sessions` は追加か変更があったセッションだけ。`ids` に無いセッションは消えた |

`MachineInfo` に `sessionsSeq`（その一覧の通し番号）を足しました。`snapshot` と `machine` に載ります。

同じ `sessionId` のセッションと、1 つのセッションの中の同じ `id` の問い（`permissionRequests`）は、最初の 1 つだけを送ります。`screen` のある問いは、gasho-hub が組み立てて送ります（[senju.md](senju.md#画面の操作の問い)）。

## 通し番号

- gasho-hub は、マシンの一覧を受けて何か変わるたびに、`sessionsSeq` を 1 増やします。全く同じ一覧は数えず、誰にも送りません。gasho-hub を起動し直すと 0 から数えます
- 画面は、`machine.sessions` の `seq` が持っている `sessionsSeq` の次なら当て、そうでなければ `machine.get` で全体を取り直します。当てた一覧は、同じときに `machine` で受ける一覧と同じになります
- `machine`（全体）は、セッション以外の変化（capabilities・接続・名前など）でも送ります。そのときも `sessionsSeq` は今の値です

## 差分を受けない画面

`features` を送らない画面（古い画面・Gasho.Mobile・Gasho.GPUI）には、今までどおり一覧が変わるたびに `machine` を送ります。

## gasho-daemon からの差分

gasho-daemon から gasho-hub へも、変わったセッションだけを送れます（4rtofl/Gasho.Epic#927）。画面とのあいだと同じく、受けられることを受け手（gasho-hub）が先に伝えます。

### gasho-hub → gasho-daemon

| type | フィールド | 意味 |
|---|---|---|
| `hub.features` | `features`（文字列の配列） | この gasho-hub が受けられるもの。`"sessions.changed"` があれば、その接続では `sessions.changed` を送ってよい。`welcome` のすぐ後に、接続のたびに送る |
| `sessions.get` | なし | 一覧の全体を `sessions` で送り直してほしい。`sessions.changed` を一覧に当てられないときに送る |

古い gasho-daemon は、どちらも知らない type として読み飛ばし、今までどおり `sessions` だけを送ります。

### gasho-daemon → gasho-hub

| type | フィールド | 意味 |
|---|---|---|
| `sessions.changed` | `ids?`（文字列の配列）・`sessions` | `sessions` は、前に送った一覧から追加か変更があったセッションだけ。`ids` は、一覧の並びか集合が変わったときだけ付け、付いたら一覧の全てのセッションの ID を一覧の順に並べ、それが一覧の並びと集合を決める。`ids` に無いセッションは消えた。`ids` が無ければ、並びと集合は前のまま |

### 当て方

- gasho-hub は、`sessions.changed` を今の一覧に当てて全体の一覧を組み立て、`sessions` で全体を受けたときと同じ道（セッションの確かめ・`sessionsSeq`・画面への `machine.sessions` と `machine`・hub.db の写し・`work`）に渡します。画面が受けるものは、全体を受けたときと同じです
- 当てる元は、その接続で受けた一覧です。gasho-daemon は、つないだ直後に一度は全体（`sessions`）を送ります。その接続でまだ全体を受けていないうちの `sessions.changed` は当てず、`sessions.get` を送ります
- 次のときは、一覧を変えずに `sessions.get` を送ります：`ids` に、`sessions` にも今の一覧にも無い ID がある。`ids` が無いのに、今の一覧に無いセッションが `sessions` にある。`sessions` のセッションに `sessionId` が無い。`sessions` か `ids` が配列でない
- `sessions.get` を送ってから全体を受けるまでの `sessions.changed` は、当てず、`sessions.get` も送り直しません。全体を受けたら、そのあとの `sessions.changed` をまた当てます
- 確かめで外したセッション（`sessionId` や `cwd` の無いもの。4rtofl/Gasho.Epic#46）は、`ids` に載っていても、体が来るまで外したままにし、`sessions.get` は送りません。正しい体が来たら、`ids`（無ければ前の並び）の位置に入ります
- 受けられると伝えたことは、接続ごとです。gasho-daemon は、つなぎ直すたびに忘れ、`hub.features` を受けるまで全体だけを送ります

## hub.db

hub.db の一覧（`machines.sessions`）は、マシンがオフラインのあいだと gasho-hub を起動し直した直後に出す写しです。画面・プラグイン・Mobile・GPUI に送るもの（`machine`・`machine.sessions`）は、メモリの一覧から、受けるたびにすぐ送ります。hub.db に書くときは、一覧の変わり方で分けます（4rtofl/Gasho.Epic#919）。全体を受けたときも、`sessions.changed` から組み立てたときも同じです。

| 変わり方 | hub.db に書くとき |
|---|---|
| セッションが増えた・減った、並びが変わった、どれかのセッションの `status` か `work` が変わった | すぐ書く |
| トークンの数（`tokens`・`tokenHours`）だけが変わった | 書かない。最新の数は、次の書き込みで書かれる |
| ほかの項目（`context`・`lastActivityAt` など）が変わった | すぐには書かず、まだ書いていない最初の変化から 5 秒後に、そのときの一覧を 1 回だけ書く |

- 5 秒を待つあいだにすぐ書いたとき（上の表の 1 行め、gasho-daemon の hello と切断）は、そのときの一覧を書くので、5 秒後には書きません
- gasho-daemon が切れると、切断の処理で最新の一覧を書きます。gasho-hub を止めるときも、gasho-daemon との接続を切る処理で書きます。止めているあいだには、5 秒後の書き込みをしません
- 登録を外したマシン（行は消える）は、5 秒後にも書きません
- gasho-hub が異常終了すると、最大 5 秒分の、`status` と並びのほかの変化が、hub.db に残らないことがあります。gasho-daemon がつなぎ直すと全体を送り直すので、すぐ最新に戻ります

## 作業の始まり（`work`）

セッションが作業しているあいだ（`status` が `busy`。確認を待つ `waiting` も同じ作業として続く）、gasho-hub はセッションに `work` を付けて送ります（4rtofl/Gasho.Epic#220、4rtofl/Gasho.Hub#100）。画面は、作業の経過時間と、作業を始めてから書いたトークン数（`tokens.output` − `work.outputTokens`）を出し、作業ごとの文言を `sessionId` と `work.startedAt` から選びます。どの画面も、ページを読み直しても、同じ値を受けます。

| フィールド | 意味 |
|---|---|
| `work.startedAt` | 作業の始まり（ms。gasho-hub の時計）。gasho-hub がそのセッションを作業中と最初に見た時刻 |
| `work.outputTokens` | そのときの `tokens.output`。無いときは省く |

- `busy` と `waiting` を行き来しても、`work` は変わりません。`idle`・`unknown` になると `work` を消します。次の作業は、新しい `startedAt` から数えます
- `work` は gasho-hub が付けるもので、gasho-daemon は送りません。gasho-daemon が送った `work` は、gasho-hub の値で置き換えます
- 作業の始まりに `tokens` が無いセッションには、`outputTokens` を付けません。Claude Code の `tokens` は、まだ数え終えていないと無く、あとから付いた数を起点にすると前の作業の分が入るためです。その作業のあいだに `tokens` が届いても、付けません。Codex（`agent: "codex"`）の `tokens` は、gasho-daemon がスレッドを見始めてから増えた分の合計で、無いのはまだ何も報告していないときなので、`outputTokens` を 0 にします。`tokens` を持たないエージェントのセッションには付けません
- `work` は一覧の一部として hub.db（`machines.sessions`）にも書かれ、gasho-hub を起動し直しても、gasho-daemon がつなぎ直しても、作業が続いていれば同じ値を送ります。gasho-daemon が切れているあいだに作業が終わって次が始まったときは、前の作業の値が続きます
- `work` だけを見て送り分けることはありません。`work` が付くのも消えるのも `status` が変わったときなので、`machine.sessions` の差分にも、`machine` の全体にも載ります
- 前の版の gasho-hub は `work` を送りません。Web 版と GPUI は、`work` が無くても、フックや会話履歴から作業の開始時刻が取れれば経過時間を出します。作業を始めてから書いたトークン数は、`work.outputTokens` が無ければ出しません

## 待ちの知らせ（`awaiting`）

エージェントが `gasho-daemon session wait --for … --then …` で待ちを知らせたターンを、画面が完了にせず、待っている内容を Activity の「いまの様子」に出すため（4rtofl/Gasho.Epic#548）、gasho-daemon は `SessionInfo` に次を載せ、次のターンが始まると消します。

```ts
awaiting?: { for: string; then: string; at: number }; // 何を待つか・終わったら何をするか・知らせた時刻のミリ秒
```

gasho-hub は `awaiting` を確かめず、ほかの項目と同じく手を加えずに `machine` と `machine.sessions` で流します。

## セッションの権限（`permissions`・`session.setPermissions`）

動いている Codex のセッションの権限の設定（サンドボックスと承認の求め方）を、会話を保ったまま画面から変えます（4rtofl/Gasho.Epic#1842、4rtofl/Gasho.Hub#484）。gasho-hub の実装は `go/internal/relay/check.go`・`client.go`・`daemon.go`、試験は `check_test.go`・`permissions_test.go` です。

| 口 | 形 | 意味 |
|---|---|---|
| `capabilities`（gasho-daemon → gasho-hub）と `MachineInfo` の `canSetPermissions` | `true` | `session.setPermissions` を受けるか |
| `SessionInfo` の `permissions` | `SessionPermissions` | そのセッションの今の権限の設定と、選べるもの。中の項目は Gasho.Daemon の `protocol/schema/protocol.ts` にある |
| `session.setPermissions`（画面 → gasho-hub → gasho-daemon） | `requestId`・`machine`・`sessionId`・`permission` | セッションの権限を `permission` の設定に変える。答えは `command.result`（`{ ok: true }`、または `{ ok: false, error }`） |

`permission` は、権限の設定の ID です。`read-only`・`ask`・`workspace-write`・`full-access-ask`・`full-access` のほか、codex-acp の `permission-profile:<id>` もあります。

- gasho-hub は、`canSetPermissions` を、`true` のときだけ `MachineInfo` へ写す
- gasho-hub は `permissions` を確かめず、ほかの項目と同じく手を加えずに `machine` と `machine.sessions` で流す
- `session.setPermissions` は、次のときに gasho-daemon へ送らずに断り、ほかはそのまま中継する
  - `sessionId` が無いか正しくない：「セッションの指定が正しくありません。」
  - `permission` が、英数字で始まる 128 文字までの、英数字と `.` `_` `:` `/` `-` の文字列でない（空・空白・改行・制御文字など）：「権限の指定が正しくありません。」
  - その working server が `canSetPermissions` を言わない：「この working server の gasho-daemon は古いため、セッションの権限を変えられません。gasho-daemon を更新してください。」
- そのセッションで選べる ID かと、権限を変えられるセッションか（Codex か、など）は、gasho-daemon が確かめる
- 中継した `session.setPermissions` は、操作の記録に `Gasho:session.setPermissions` として残す。記録の文は、セッションの名前（無ければ題）と `[permission: <ID>]`
- プラグインからは送れない（manifest の `permissions` に書くと断る）
