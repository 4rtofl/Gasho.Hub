<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# オーケストレーションの設定（protocol）

オーケストレーション（セッションが、ほかのエージェントやモデルに作業を任せる機能。4rtofl/Gasho.Epic#1735）の設定を、gasho-hub が hub.db に持ち、画面と gasho-daemon に配ります（4rtofl/Gasho.Epic#1736、4rtofl/Gasho.Hub#416）。設定は 1 つで、すべての画面とすべての working server に同じものが届きます。使う画面は Gasho Canary だけです。

持つのは、利用者が変えた所だけです。設定に無い項目には、gasho-daemon の組込の既定（`capabilities` の `orchestrationDefaults`）が使われます。重ねるのは gasho-daemon で、gasho-hub は形だけを確かめます。

残枠の閾値と、それによる振り替え・司令塔の引き継ぎの口は、4rtofl/Gasho.Epic#1737（4rtofl/Gasho.Hub#420）で足しました。いつ、どのモデルに替えるかは gasho-daemon が決め、gasho-hub は中継だけをします。

未信頼のフォルダーに任せた子を始めてよいか、利用者に確かめる口（[フォルダーを信頼するかの確認](#フォルダーを信頼するかの確認)）は、4rtofl/Gasho.Epic#2185（4rtofl/Gasho.Hub#458）で足しました。確認を出すのも、答えを受けて子を起動するのも gasho-daemon で、gasho-hub は中継だけをします。

この文書と gasho-hub の実装（`go/internal/relay/orchestration.go`・`handoff.go`・`trust.go`）と試験（`orchestration_test.go`・`handoff_test.go`・`trust_test.go`）が、このメッセージの正です。型の名前は、Gasho.Daemon の `protocol/schema/protocol.ts` と同じです。オーケストレーション ON で起動する `session.launch` の `orchestration` は、[compatibility.md](compatibility.md#sessionlaunch-のオーケストレーションと開始モデル) にあります。

## 型

```ts
type OrchestrationEffort = "recommended" | "none" | "low" | "medium" | "high" | "xhigh" | "max";
type OrchestrationLevel = Exclude<OrchestrationEffort, "recommended">;

/** モデルの指し方。account は、API 接続など、既定でないアカウントで動かすときだけ付ける。 */
interface OrchestrationModel { agent: AgentKind; account?: string; model: string }

/** モデルの特徴。 */
interface OrchestrationProfile extends OrchestrationModel { tags: string[]; note: string }

/** 役割の候補。 */
interface OrchestrationCandidate extends OrchestrationModel { effort?: OrchestrationEffort }

/** 組込の役割と同じ名前なら、書いた項目だけを置き換える。ほかの名前なら、独自の役割（candidates が要る）。 */
interface OrchestrationRole {
  name: string;
  effort?: OrchestrationEffort;
  /** 前から順に、はじめの使えるものを使う。 */
  candidates?: OrchestrationCandidate[];
}

/** 使用率（1〜100 の整数）。この値以上で、Worker は振り替え、司令塔は確認を出す。 */
interface OrchestrationLimits { worker?: number; commander?: number }

/** 利用者が変えた所だけを持つ。無い項目は組込の既定。{} は「何も変えていない」。 */
interface OrchestrationSettings {
  /** 既定の司令塔。model が無ければ、そのエージェントの既定のモデル。 */
  commander?: { agent: AgentKind; account?: string; model?: string };
  /** 組込の特徴を、モデルごとに置き換える。 */
  models?: OrchestrationProfile[];
  roles?: OrchestrationRole[];
  limits?: OrchestrationLimits;
}

/** gasho-daemon の組込の既定。役割の Effort はすべて recommended。 */
interface OrchestrationDefaults {
  /** 組込の司令塔。無ければ、言わない（前の版の）gasho-daemon。 */
  commander?: { agent: AgentKind; account?: string; model?: string };
  models: OrchestrationProfile[];
  roles: {
    name: string;
    /** 推奨の段階。hard は、難しい作業のときの段階。無ければ、司令塔が決め、渡さなければモデルの既定。 */
    recommended?: { effort: OrchestrationLevel; hard?: OrchestrationLevel };
    /** effort は、その候補に固定する段階。無ければ、役割の Effort に従う。 */
    candidates: OrchestrationCandidate[];
  }[];
  /** これを言う gasho-daemon は、設定の limits に対応している。 */
  limits?: { worker: number; commander: number };
}

/** 上限（か閾値）に当たった枠。 */
interface OrchestrationLimit {
  agent: AgentKind;
  account?: string;
  /** 5 時間・週・モデル別・グループ別。minutes は枠の長さが分かるとき、name はモデルかグループの名前。 */
  window: { minutes?: Int; name?: string };
  /** near：閾値以上。reached：上限のエラーで止まった。 */
  kind: "near" | "reached";
  percent?: number;
  /** もう一度使える時刻（ms）。分からなければ無い。 */
  resetsAt?: Int;
}

interface SessionInfo {
  /** Worker：このセッションになるまでに飛ばした候補。古い順。 */
  rerouted?: { from: OrchestrationModel; limit: OrchestrationLimit }[];
  /** 司令塔：引き継ぎの確認。答えるまである。candidates は使えるものだけで、先頭がおすすめ。 */
  handoff?: { id: string; limit: OrchestrationLimit; candidates: OrchestrationModel[] };
}

interface ServerInfo {
  /** オーケストレーションの設定。誰も変えていなければ {}。無ければ、設定を持てない古い gasho-hub。 */
  orchestration?: OrchestrationSettings;
}

interface MachineInfo {
  /** その gasho-daemon の組込の既定。無ければ、設定を使えない gasho-daemon。 */
  orchestrationDefaults?: OrchestrationDefaults;
}
```

使う Effort は、候補の `effort`、役割の `effort`、`recommended` の順に、はじめにあるものです。`recommended` は司令塔の指定に任せ、固定の段階は司令塔の指定より優先します。`recommended` で司令塔が指定しないときは、組込の役割の推奨の段階（`orchestrationDefaults` の `recommended`）、それも無ければモデルの既定になります（決めるのは gasho-daemon）。

## メッセージ

### ブラウザー → gasho-hub

`requestId`（1〜100 文字）を付け、`server.result` で答えます（`{ ok: true }`、または `{ ok: false, error }`）。

| type | フィールド | 意味 |
|---|---|---|
| `orchestration.set` | `settings`（`OrchestrationSettings`） | 設定の全体を、送ったものに置き換える。`{}` なら保存した設定を消し、組込の既定に戻す |

答えは、すべての画面に `server` を、つながっているすべての gasho-daemon に `orchestration.settings` を送ったあとに返します。

次の決まりに 1 つでも合わなければ、全体を断ります。断ったときは、何も保存せず、`server` も `orchestration.settings` も送りません。

| 項目 | 決まり |
|---|---|
| `agent` | `claude`・`codex`・`antigravity`・`qwen` のどれか |
| `account` | 制御文字を含まない 1〜100 文字 |
| `model` | `session.launch` の `model` と同じ決まり。Claude Code は、別名（`opus` など）か、英数字で始まる 100 文字までの英数字と `.` `_` `-`。ほかのエージェントは、それに `:` `/` `@` `+` `(` `)` を足したもの。Claude Code で `account` の付いたものは、API 接続のモデル名と同じ、制御文字を含まない 1〜200 文字 |
| `effort` | `OrchestrationEffort` のどれか |
| `models` | 200 個まで。同じモデル（`agent`・`account`・`model` が同じもの）は 1 つだけ。`tags` と `note` はどちらも要る |
| `tags` | 1 つのモデルに 10 個まで。1 つは空でない 30 文字までで、改行と制御文字は使えない。`[]` でもよい |
| `note` | 300 文字までの 1 行（改行と制御文字は使えない）。空でもよい |
| `roles` | 30 個まで。`name` は重ならない |
| 役割の `name` | 空でない 60 文字まで。前後の空白、改行、制御文字は使えない |
| `candidates` | 1 つの役割に 30 個まで。`[]` でもよい |
| `limits` | `worker` と `commander` は、1〜100 の整数。どちらも省ける |

- 文字の数は UTF-16 で数える
- 型に無い項目があれば「オーケストレーションの設定に、この Gasho サーバーの知らない項目があります。gasho-hub を更新してください。」で断る。黙って落とすと、画面には保存できたと見え、知らない項目だけの設定は `{}` として今の設定を消してしまうため
- 無い項目は、付けずに送る。`null` は断る
- 組込の役割の名前は gasho-daemon によって違いうるので、gasho-hub は見ない。独自の役割に `candidates` があるか、そのモデルがその working server で使えるかは、画面と gasho-daemon が見る
- hub.db に書き込めないときは、`{ ok: false, error: "オーケストレーションの設定を保存できませんでした（hub.db に書き込めません：<hub.db のエラー>）。" }` で答える

古い gasho-hub は、`orchestration.set` を読み飛ばして答えません。画面は、`ServerInfo` に `orchestration` があるときだけ送ります。`limits` は、つながっている working server のどれかの `orchestrationDefaults` に `limits` があるときだけ付けます（下の「引き継ぎに対応しているかの見分け方」と同じ理由。`limits` を知らない gasho-hub は、設定の全体を断ります）。

司令塔の引き継ぎの確認には、ほかのセッションの操作と同じく `machine` を付けた命令で答え、結果は `command.result` で届きます。

| type | フィールド | 意味 |
|---|---|---|
| `session.handoff` | `machine`・`sessionId`・`handoff`（`SessionInfo.handoff` の `id`）・`to?`（`OrchestrationModel`） | `to` のモデルに引き継ぐ。`to` が無ければ「切り替えない」。引き継いだときは、結果の `sessionId` に新しいセッションの ID が入る |

- gasho-hub は、`requestId` を付け替えて、`machine` を除いてそのまま gasho-daemon に渡し、答えを、送った画面にだけ返す。答えを待つのは 90 秒まで
- 90 秒を過ぎても、gasho-daemon は引き継ぎを続けていることがある。`to` があるときは、失敗と言い切らずに、`{ ok: false, error: "<working server の名前> からまだ応答がありません。引き継ぎが終わると、新しい司令塔がセッションの一覧に出ます。" }` で答える。`to` が無いときは、ほかの操作と同じ「working server から応答がありません。」を返す。そのあとに届いた答えは捨てるので、90 秒を過ぎてから失敗した引き継ぎの理由は、画面に届かない
- `handoff` の無いセッションには、gasho-daemon に渡さずに「このセッションに、引き継ぎの確認はありません。」で断る。`handoff` の ID が今の確認のものか、`to` のモデルがいま使えるかは、gasho-daemon が見る
- `handoff` が 1〜100 文字の文字列でなければ「引き継ぎの確認の指定が正しくありません。」で断る。`to` は、設定のモデルと同じ決まりで確かめる

### gasho-hub → ブラウザー

- 設定が変わると、`server`（`ServerInfo` の全体）を送り直す

### 引き継ぎに対応しているかの見分け方

画面は、そのセッションの working server の `MachineInfo.orchestrationDefaults.limits` があり、かつ `SessionInfo.handoff` があるときだけ、引き継ぎの確認を出して `session.handoff` を送ります。

`handoff` があるだけでは、送れません。gasho-hub は `SessionInfo` の知らない項目をそのまま画面に流すので、4rtofl/Gasho.Hub#420 より前の gasho-hub でも `handoff` は届きますが、その gasho-hub は `session.handoff` を読み飛ばして答えないためです。`orchestrationDefaults` は知っている項目だけを写すので、`limits` が届くのは、#420 からの gasho-hub だけです。

### gasho-hub → gasho-daemon

| type | フィールド | いつ送るか |
|---|---|---|
| `orchestration.settings` | `settings`（`OrchestrationSettings`） | つながったとき、`welcome` のあとに（保存した設定があるときだけ）。設定が変わるたびに（消したときは `{}`） |

gasho-daemon は、`welcome` のたびに、前に受けた設定を忘れます。このメッセージを知らない gasho-daemon は、読み飛ばします。

### gasho-daemon → gasho-hub

設定に対応する gasho-daemon は、`capabilities` の `orchestrationDefaults` で組込の既定を言います。gasho-hub は、それを `MachineInfo` に写します。

- `models` か `roles` が配列でなければ、写さない
- 上の決まりに合わないモデル・役割・候補（gasho-hub の知らないエージェントのものなど）は、それだけを落とし、ほかは写す。型に無い項目も落とす
- 役割の `recommended` は、`effort` が `OrchestrationLevel` のどれでもなければ、それだけを落とし、役割と候補は写す。`hard` だけが合わなければ、`hard` だけを落とす
- `commander` は、上の決まりに合わなければ、それだけを落とす
- 候補の `effort` は、`OrchestrationEffort` のどれでもなければ、それだけを落とし、候補は写す
- 同じモデルの特徴と、同じ名前の役割は、はじめのものだけを写す。上の数を超えたものは落とす
- `limits` は、`worker` と `commander` の両方が 1〜100 の整数のときだけ写す

セッションの `rerouted` と `handoff` は、次のように確かめて画面に送ります。合わないものを落としても、セッションとほかの項目はそのまま出ます。

- `rerouted`：`from` か `limit` の合わないものを、1 つずつ落とす。1 つも残らなければ、`rerouted` を付けない
- `handoff`：`id`（1〜100 文字）か `limit` が合わないか、`candidates` が配列でなければ、`handoff` を付けない。合わない候補は、それだけを落とす。候補が無くなっても、「切り替えない」と答えられるので出す
- `limit`：`agent`・`account`・`window`・`kind` が合わなければ、合わないものとする。`minutes`（1 からの整数）・`name`（1〜100 文字）・`percent`（0 からの数）・`resetsAt`（整数）は、合わなければその項目だけを落とす
- 型に無い項目は落とす

## フォルダーを信頼するかの確認

司令塔が、利用者のまだ信頼していないフォルダーで Claude Code の子に作業を任せると、gasho-daemon は子を起動せずに待たせ、司令塔のセッションに確認を付けます。画面はそれをカードで出し、利用者の答えを返します。

```ts
/** SessionInfo.trustRequests の 1 件。古い順に並ぶ。答えたものと取り消したものは、一覧から消える。 */
interface TrustRequest {
  id: string;
  /** 子のセッションの名前。 */
  name: string;
  /** フォルダーの実パス。 */
  folder: string;
  /** Claude Code が、そのフォルダーについて示した注意書き。 */
  warnings: string[];
  /** はじめに尋ねた時刻（ms）。 */
  at: number;
}
```

gasho-hub は、`trustRequests` を確かめずに、そのまま画面に送ります。

### アプリ → gasho-hub

ほかのセッションの操作と同じく `machine` を付けた命令で答え、結果は `command.result` で届きます。

| type | フィールド | 意味 |
|---|---|---|
| `session.trustFolder` | `machine`・`sessionId`（司令塔）・`trustRequest`（`TrustRequest` の `id`）・`trust`（真偽値） | `trust` が `true` なら、フォルダーを信頼して子を起動する。起動できたら、結果の `sessionId` に子のセッションの ID が入る。`false` なら、起動せず、フォルダーは未信頼のまま |
| `features` | `features`（`AppFeature` の配列） | 確認のカードを出せるアプリは、つないだときに `"session.trustFolder"` を入れて送る。送り直すと、前のものと置き換わる |

- gasho-hub は、`requestId` を付け替えて、`machine` を除いてそのまま gasho-daemon に渡し、答えを、送った画面にだけ返す
- 答えを待つのは 150 秒まで。gasho-daemon が、子の worktree を作り（git を待つのは 90 秒まで）、Claude Code の起動を待ち（30 秒まで）、指示を送り終えるまでかかるため
- 150 秒を過ぎても、gasho-daemon は起動を続けていることがある。`trust` が `true` のときは、失敗と言い切らずに、`{ ok: false, error: "<working server の名前> からまだ応答がありません。起動が終わると、任せた作業のセッションが一覧に出ます。" }` で答える。`false` のときは、ほかの操作と同じ「working server から応答がありません。」を返す。そのあとに届いた答えは捨てる
- 次のものは、gasho-daemon に渡さずに断る
  - `sessionId` が無い・合わない：「セッションの指定が正しくありません。」
  - `trustRequest` が、制御文字を含まない 1〜100 文字の文字列でない：「フォルダーを信頼するかの確認の指定が正しくありません。」
  - `trust` が真偽値でない：「信頼の指定が正しくありません。」
  - `trustRequests` の無いセッション（確認を知らない前の gasho-daemon のセッションを含む）：「このセッションに、フォルダーを信頼するかの確認はありません。」
- `trustRequest` の ID が今の確認のものかは、gasho-daemon が見る
- 操作の記録には、「司令塔の名前 → 子の名前 フォルダー」に、信頼したら `[trust]`、しなければ `[not trusted]` を付けて残す

### gasho-hub → gasho-daemon

| type | フィールド | いつ送るか |
|---|---|---|
| `app.features` | `features`（`AppFeature` の配列） | つながったとき、`welcome` のあとに（1 つも無ければ `[]`）。アプリが `features` を送る・切れる・登録を外されることで、中身が変わったとき |

- 中身は、いまつながっているアプリのどれかが言った `features` を合わせたもの。`"machine.sessions"`・`"session.trustFolder"` の順に、1 つずつ入れる。この 2 つのほかの値は、gasho-hub が知らないので落とす。`AppFeature` に値を足すときは、gasho-hub の `trust.go` の `appFeatures` にも足す
- gasho-daemon は、`"session.trustFolder"` があるときだけ、子を確認待ちにする。無いとき、`app.features` を送らない前の gasho-hub のとき、gasho-hub につながっていないときは、今までと同じエラーを司令塔に返す
- gasho-daemon は、`welcome` のたびに、前に受けたものを忘れる。このメッセージを知らない gasho-daemon は、読み飛ばす

### 確認に対応しているかの見分け方

アプリは、セッションに `trustRequests` があるときだけカードを出し、`session.trustFolder` を送ります。`trustRequests` は、gasho-hub が `app.features` を送り、gasho-daemon がそれを受けたときだけ付くので、あれば、どちらも対応しています。

## hub.db

`meta` の `orchestration_settings` に、設定を JSON で置きます。表は足していません。行が無いか空なら、誰も変えていないとみなします。

上の決まりに合わない値（あとの版の gasho-hub が保存し、前の版に戻したときなど）は、無いものとして扱い、`{}` を配ります。次に `orchestration.set` を受けるまで、値はそのまま残ります。
