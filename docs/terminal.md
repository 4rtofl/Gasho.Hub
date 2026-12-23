<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 端末の経路（protocol）

セッションのフォルダーで動く対話シェル（pty）を、プラグインの画面から使うための経路です（4rtofl/Gasho.Epic#84、#72）。gasho-daemon がシェルを `gasho-terminal-host` で動かし、gasho-hub が、端末の出力とキーを、開いたブラウザーと gasho-daemon のあいだでだけ中継します。全てのブラウザーには送りません。

この文書と gasho-hub の実装（`go/internal/relay/terminal.go`）と試験（`terminal_test.go`）が、端末のメッセージの正です。Gasho.Web の `packages/protocol` と Gasho.Daemon の `protocol/schema/protocol.ts` は、これに合わせて同じ形を足します。

## 端末の ID

- 1 回の「開く」ごとに、gasho-hub が UUID を作ります（`terminal`）。ブラウザーの 1 つのページの、1 つのパネルにつき 1 つの「つなぎ」です
- シェルはセッションのフォルダーごとに 1 つで、ID とは別のものです。同じフォルダーを 2 つのブラウザーで開くと ID は 2 つになり、gasho-daemon は同じシェルの `gasho-terminal-host` に 2 回 attach します。大きさは、最後に開いた（大きさを送った）ものに合わせます
- 出力は、その ID を開いたブラウザーにだけ送ります。キー・大きさ・閉じる・終えるは、その ID を開いたページ（WebSocket の接続）からだけ受けます
- フォルダーは、gasho-daemon が `sessionId` のセッションのフォルダーから決めます。ブラウザーからパスは受け取りません

## メッセージ

### ブラウザー → gasho-hub

| type | フィールド | 意味 |
|---|---|---|
| `terminal.open` | `requestId`・`plugin`・`machine`・`sessionId`・`cols`・`rows` | 端末を開く。答えは `terminal.opened` |
| `terminal.input` | `terminal`・`data`（文字列、64KB まで） | キー（貼り付けも）。操作のログには残さない |
| `terminal.resize` | `terminal`・`cols`（2〜500）・`rows`（1〜200） | 大きさを変える |
| `terminal.close` | `terminal` | パネルを閉じた。つなぎを外すだけで、シェルは動き続ける |
| `terminal.end` | `terminal` | 「終了」。シェルを終える。そのシェルの全てのつなぎに `terminal.exit` が届く |

### gasho-hub → ブラウザー

| type | フィールド | 意味 |
|---|---|---|
| `terminal.opened` | `requestId`・`machine`・`terminal?`・`error?` | 開けたら `terminal`、断られたら `error` |
| `terminal.output` | `terminal`・`data`（文字列）・`reset?: true` | 出力。`reset` は「画面を消して、ここから描き直す」（attach の最初の画面と、出し直し） |
| `terminal.exit` | `terminal`・`code?`（整数）・`error?` | つなぎが終わった（シェルの `exit`、終了、gasho-daemon の切断、プラグインの無効など）。開き直すには `terminal.open` から |

### gasho-hub → gasho-daemon

| type | フィールド | 意味 |
|---|---|---|
| `terminal.open` | `terminal`・`sessionId`・`cols`・`rows` | セッションのフォルダーのシェルにつなぐ（無ければ起動する）。答えは `terminal.opened` |
| `terminal.input` | `terminal`・`data` | キー |
| `terminal.resize` | `terminal`・`cols`・`rows` | 大きさ |
| `terminal.close` | `terminal` | つなぎを外す。シェルは残す。答えは要らない |
| `terminal.end` | `terminal` | シェルを終える。そのシェルの全てのつなぎに `terminal.exit` を送る |
| `terminal.redraw` | `terminal` | 遅いブラウザーの分を捨てたので、今の画面（とその上の 1,000 行）から `reset: true` で出し直す |

### gasho-daemon → gasho-hub

| type | フィールド | 意味 |
|---|---|---|
| `terminal.opened` | `terminal`・`error?` | 開けた、または断った（セッションが無い、上限、起動の失敗など）。開けたら、続けて `reset: true` の出力で今の画面を送る |
| `terminal.output` | `terminal`・`data`・`reset?: true` | 出力。`data` は UTF-8 の文字列（文字の途中で切れたバイトは、次の出力まで持つ）。まとめて送る（目安は 16〜30ms ごと、1 つ 64KB まで）。64KB を超える画面（`reset: true` から）は、64KB ずつに分けて続けて送り、最後の 1 つだけを短くする（下の「遅いブラウザーと、ほかの中継」） |
| `terminal.exit` | `terminal`・`code?`・`error?` | つなぎが終わった。`terminal.opened` の前に送ると、開けなかったことになる |

gasho-hub は、`terminal.open` に 15 秒のあいだ `terminal.opened` が無ければ、ブラウザーに「working server から応答がありません。」を返し、gasho-daemon に `terminal.close` を送ります。

## できるか・してよいか

- gasho-daemon は、端末の経路を持つことを `capabilities` の `canTerminal: true` で伝えます。gasho-hub は、それを `MachineInfo` の `canTerminal` としてブラウザーにも伝えます。無い gasho-daemon への `terminal.open` は「この working server の gasho-daemon は古いため、ターミナルを開けません。gasho-daemon を更新してください。」で断ります
- 開けるのは、プラグインがあり、有効で、権限 `terminal` を持つときだけです。権限 `terminal` は、プラグインの API 1.22 以上（`"api": "1.22"`）で書いたプラグインだけが持てます。プラグインを無効にしたとき、消したとき、権限の無い版に更新したときは、そのつなぎを閉じ（gasho-daemon に `terminal.close`）、ブラウザーに `terminal.exit` を送ります
- 1 つのページ（接続）で開けるつなぎは 8 までです。working server ごとのシェルの数の上限は gasho-daemon が持ちます

## 遅いブラウザーと、ほかの中継

gasho-hub は、全ての中継を 1 つのイベントループで順に処理し、ふつうは 1 つの出来事で送ったメッセージが書き終わるのを（合わせて 200ms まで）待ってから次へ進みます。200ms のうちに書き終わらなかった接続は「遅れている」とし、書き残しを全部書き終えるまで、その接続へのメッセージは待ちません。ブラウザーの接続の書き残し（端末の出力も含めた全部）が 32MB（いちばん大きいメッセージの 16MB の 2 倍）を超えたら、その接続を閉じの番号なしで切り（ブラウザーは 1006 として受ける）、gasho-hub のログに 1 行書きます。ブラウザーはつなぎ直し、snapshot から追いつきます。gasho-daemon と gasho-senju の接続は切りません。

端末の出力は、毎秒何度も来るので、さらに次のように扱います。

- `terminal.output` は JSON を解かずに中継し、書き終わりを待ちません。端末の出力が書き残っている接続へのほかのメッセージも、書き終わりを待ちません（順番は接続ごとに保たれる）
- 1 つの接続の、書き残った端末の出力が 1MB を超えるときは、その出力を捨て、そのつなぎを「遅れ」にします。遅れのあいだの出力は、`reset: true` のものが来るまで捨てます
- 画面（`reset: true` から始まる、今の画面とその上の 1,000 行）は、この 1MB に数えず、書き残った端末の出力の全部が 8MB を超えるときだけ捨てます。色の多い画面は 1MB を超えることがあり、同じ上限で捨てると、出し直しを頼み続けて最後まで届かないためです（4rtofl/Gasho.Epic#1607）
- 画面の終わりは、`data` の長さ（JSON を解かずに測る）で見分けます。`reset: true` のものから、64KB（文字の途中で切らないので、65,533 バイト以上）のものが続くあいだと、そのあとの短い 1 つまでが画面です。gasho-daemon が分ける大きさ（Gasho.Daemon の `daemon/src/shells.rs` の `OUTPUT_CHUNK`）と、gasho-hub の `terminalPiece` は、同じ値にします。`OUTPUT_CHUNK` だけを小さくすると、1MB を超える画面が遅いブラウザーに届かなくなります
- 書き残りが 256KB を下回ったら、gasho-hub が gasho-daemon に `terminal.redraw` を送り、gasho-daemon が今の画面から出し直します
- ブラウザーの接続が切れたら、gasho-hub がそのつなぎを gasho-daemon に `terminal.close` で外します（操作のログには残さない）。ブラウザーはつなぎ直したあとで開き直し、attach の画面から描きます
- gasho-daemon が切れたら、そのつなぎのブラウザーに `terminal.exit`（`error`）を送ります

## 操作のログ

`Gasho:terminal.open`・`Gasho:terminal.close`・`Gasho:terminal.end` を残します（`summary` はプラグインの名前、セッションのフォルダー、どのブラウザーか）。打ったキー（`terminal.input` の中身）は、どこにも残しません。
