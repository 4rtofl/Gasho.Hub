<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# やりとりを 1 件ずつめくるセッション画面（protocol）

セッション画面は、1 回の指示とその最終回答を 1 ページにしてめくる形です（4rtofl/Gasho.Epic#312、4rtofl/Gasho.Hub#128。Codex と Antigravity のセッションは 4rtofl/Gasho.Epic#853）。そのため protocol には、待たせている入力の一覧と取り消し、会話のやりとりの一覧、やりとりの見出しがあります。どれも Claude Code・Codex・Antigravity のセッションに同じ形であり、gasho-hub は agent で扱いを分けません。

この文書と gasho-hub の実装（`go/internal/relay/check.go`・`client.go`・`daemon.go`・`watch.go`）と試験（`relay_test.go` の `TestTheMessagesOfTheSessionPagingAreRelayed`、`check_test.go` の `TestCommands`）が、gasho-hub の中継の正です。

## 型

```ts
/** 送ったが、まだエージェントに渡していない入力。 */
interface WaitingInput {
  /** session.cancelInput で指す ID。 */
  id: string;
  /** 送った文（先頭 500 文字）。 */
  text: string;
  /** 一緒に送ったファイルの名前。 */
  files?: string[];
  /**
   * true：作業が終わってから、新しい指示として送る（`/`・`!` で始まる入力と、モデルや effort の切り替えを付けた入力）。
   * false：作業中のエージェントに渡せる時（確認に答えたあとなど）に渡し、今の作業の続きとして届く。
   */
  next: boolean;
}

/** 会話のやりとり：1 回の指示から、次の指示の前まで。 */
interface TranscriptTurn {
  /** やりとりが始まる entry の添字（TranscriptPage の start と同じ数え方）。指示と一緒に打ったモデルや effort の切り替えの記録があれば、その記録から。 */
  index: Int;
  /** 指示の entry の uuid。見出しはこれに付く。 */
  uuid: string;
  /** 指示の時刻。 */
  ts?: string;
  /** 指示（先頭 300 文字）。スラッシュコマンドは記録の文（"/compact"）、シェルのコマンドは "!" を付けた形。 */
  prompt: string;
  /** そのやりとりの最後の entry の時刻。 */
  endTs?: string;
  /** 最後の回答の最初の文（先頭 120 文字）。回答がまだ無ければ無い。 */
  answer?: string;
  /** 見出し。作業が終わって作ったものだけ。 */
  title?: TurnTitle;
}

interface TurnTitle {
  /** 20 字ほど。 */
  text: string;
  /** done：完了。ask：確認（エージェントが答えを求めている）。progress：途中（回答の 1 行目が「⏳ 途中:」）。 */
  state: "done" | "ask" | "progress";
  /** haiku：Claude Code の Haiku が回答から作った。mark：回答の 1 行目の ✅・⏳・❓ から取った。 */
  by: "haiku" | "mark";
}
```

| どこ | フィールド | 意味 |
|---|---|---|
| `SessionInfo`（gasho-daemon → gasho-hub → ブラウザー） | `queuedInputs?: WaitingInput[]` | 待たせている入力。古い順。`pendingInputs` が数えるもののうち、名前の変更で gasho-daemon が打つ `/rename` を除いたもの。Gasho から起動したセッションだけが持ち、古い gasho-daemon は送らない（Codex と Antigravity のセッションでは、4rtofl/Gasho.Daemon#264 より前の gasho-daemon も送らない）。どこまで待たせるかは agent による（下の「agent ごとの違い」） |
| `capabilities`（gasho-daemon → gasho-hub）と `MachineInfo` | `canCancelInput?: boolean` | `session.cancelInput` を受け付けるか |
| `TranscriptEntry` | `queued?: boolean` | 作業中に送った文で、エージェントがその作業の途中で受け取ったもの（Claude Code の queued_command など）。新しいやりとりにならない |
| `TranscriptEntry` | `stopBlocked?: boolean` | Stop の hook が Claude の終了を止め、Claude が続けた所（Claude Code が会話の記録に書く、本文が `Stop hook feedback:` で始まる isMeta の user の行。hook が exit 2 で止めても、`decision: "block"` で止めても書かれる）。`role: "system"`・`blocks: []` の entry に付く。ページは、この直前の Claude の発言も回答として全文で出す。中身が空なので、この項目を知らない画面は何も描かない。古い gasho-daemon は送らない（4rtofl/Gasho.Epic#469） |
| `transcript.get`（ブラウザー → gasho-hub → gasho-daemon） | `turns?: boolean` | `true` で、ページに会話の全部のやりとりを付けてもらう。どの agent のセッションでも同じ |
| `TranscriptPage`（`transcript.page`） | `turns?: TranscriptTurn[]` | 会話の全部のやりとり、古い順。`turns: true` で頼まれたときだけ付く。古い gasho-daemon は付けない（Codex と Antigravity のセッションでは、4rtofl/Gasho.Daemon#264 より前の gasho-daemon も付けない） |

## メッセージ

### ブラウザー → gasho-hub → gasho-daemon

| type | フィールド | 意味 |
|---|---|---|
| `session.cancelInput` | `requestId`・`machine`・`sessionId`・`inputId` | 待たせている入力（`queuedInputs` の `id`）を 1 件取り消す。答えは `command.result`（`{ ok: true }`、または `{ ok: false, error }`）。もう打ち込んだ入力は取り消せず、error で答える |

### gasho-daemon → gasho-hub → ブラウザー

| type | フィールド | 意味 |
|---|---|---|
| `transcript.turn` | `sessionId`・`turn: TranscriptTurn`（ブラウザーへは `machine` を足す） | やりとりが始まった、または見出しができた。始まったやりとりは、その指示の entry を送った `transcript.append` のあとに送る |

## gasho-hub のすること

- `session.cancelInput` は、`inputId` が 1〜100 文字の文字列でなければ「取り消す指示の指定が正しくありません。」で断る
- `session.cancelInput` は、そのマシンの `canCancelInput` が無ければ、gasho-daemon へ送らずに断る（「この working server の gasho-daemon は古いため、送った指示を取り消せません。gasho-daemon を更新してください。」）。古い gasho-daemon は知らないコマンドに答えないため
- 通した `session.cancelInput` は、ほかのコマンドと同じく操作の記録に残す。記録の文は、そのセッションの `queuedInputs` にあった文（先頭 300 文字）
- `capabilities` の `canCancelInput` は、`true` のときだけ `MachineInfo` へ写す
- `transcript.get` の `turns` は、`true` のときだけ gasho-daemon へ送る。`transcript.page` の `turns` は、ほかの項目と同じく手を加えずに返す
- `transcript.turn` は、`turn` が object のときだけ、`transcript.append` と同じ画面（その会話を表示していると `transcript.watch` で言った画面と、言ったことの無い古い画面）へ送る。gasho-hub は持たないので、あとから開いた画面は `transcript.get` の `turns` で読む
- `SessionInfo` の `queuedInputs` と `TranscriptEntry` の `queued`・`stopBlocked` は、手を加えずに流す。`stopBlocked` の entry は `blocks` が空の配列で、形を確かめる決まり（`uuid`・`role`・`blocks` の配列）を満たすので、`transcript.append` でも `transcript.page` でも外さない

## gasho-daemon と画面のすること

- gasho-daemon（4rtofl/Gasho.Daemon#166、Codex と Antigravity は 4rtofl/Gasho.Daemon#264）：Claude Code・Codex・Antigravity のセッションで、待たせている入力を `queuedInputs` で知らせ、`session.cancelInput` で 1 件消す。会話を読むときにやりとりの一覧を作り、`turns` で返す。Gasho から起動したセッションの作業が終わったら、回答の 1 行目に ✅・⏳・❓ があればそこから、無ければ Claude Code を `-p` と Haiku で起動して、見出しと完了か確認かを作らせ、保存して `transcript.turn` で送る。見出しを作る Claude Code は、会話を保存せず hooks を動かさず、Gasho のセッションの一覧に出さない。Gasho の外で起動したセッションのやりとりには見出しが付かない
- 画面（4rtofl/Gasho.Web#152）：`turns` と `transcript.turn` で縦線と一覧を作り、読み込んだ entry を `index` で区切ってページにする。`queuedInputs` を入力欄の中に並べ、「取り消す」で `session.cancelInput` を送る
- Stop の hook に止められた所（Claude Code のセッションだけ。4rtofl/Gasho.Epic#469）：gasho-daemon は `stopBlocked` の entry を送る。画面は、めくる形のページで、止められた所ごとに直前の Claude の発言を回答として全文で出し、間に「Stop の hook で続けました」を出す。PreToolUse など、Stop のほかの hook の止めは送らない

## agent ごとの違い

形は同じで、中身が agent の作りで変わるのは次の所です。gasho-hub はどれも区別せずに流します。

- 作業の終わり：Claude Code は Stop の hook で、Codex と Antigravity は gasho-daemon がその作業の終わりを受けたときに、見出しを作る
- 見出し：Codex と Antigravity のやりとりも、Claude Code と同じく、回答の 1 行目の ✅・⏳・❓ か、Claude Code の既定のアカウントの Haiku で作る（`by` は `mark` か `haiku`）。Claude Code が無いマシンでは、印のある回答のやりとりにだけ見出しが付く
- `queuedInputs`：Claude Code は、作業中に打ち込めない入力を待たせる。Codex は、作業中に送った入力をすべて待たせ、作業が終わってから新しい指示として送る（`next: true`）。Antigravity は作業中の入力を agy にそのまま送るので、待たせるのは、agy が作業していないあいだ（起き上がるまで・モデルの切り替えのあいだ）に送ったものだけ。そのうち最初のものが新しいやりとりを始め（`next: true`）、残りはそのやりとりに入る（`next: false`）。どれも、打ち込んだ（Codex と Antigravity では agent に送った）入力は `session.cancelInput` で取り消せず、error で答える
- `queued`：Claude Code と Antigravity の、作業中に送って作業の途中で受け取った指示に付く。Codex は作業中に送った指示を作業のあとに送るので、付かない
- `stopBlocked`：Claude Code の Stop の hook だけ

## protocol の置き場

型の正は Gasho.Daemon の `protocol/schema/protocol.ts` で、Gasho.Web の `packages/protocol/src/index.ts` に同じ形を足します（[chat.md](chat.md) の「protocol の置き場と反映の手順」）。
