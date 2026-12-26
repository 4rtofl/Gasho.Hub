<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# オーケストレーションの設定（protocol）

オーケストレーション（セッションが、ほかのエージェントやモデルに作業を任せる機能。4rtofl/Gasho.Epic#1735）の設定を、gasho-hub が hub.db に持ち、画面と gasho-daemon に配ります（4rtofl/Gasho.Epic#1736、4rtofl/Gasho.Hub#416）。設定は 1 つで、すべての画面とすべての working server に同じものが届きます。使う画面は Gasho Canary だけです。

持つのは、利用者が変えた所だけです。設定に無い項目には、gasho-daemon の組込の既定（`capabilities` の `orchestrationDefaults`）が使われます。重ねるのは gasho-daemon で、gasho-hub は形だけを確かめます。

この文書と gasho-hub の実装（`go/internal/relay/orchestration.go`）と試験（`orchestration_test.go`）が、このメッセージの正です。型の名前は、Gasho.Daemon の `protocol/schema/protocol.ts` と同じです。オーケストレーション ON で起動する `session.launch` の `orchestration` は、[compatibility.md](compatibility.md#sessionlaunch-のオーケストレーションと開始モデル) にあります。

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

/** 利用者が変えた所だけを持つ。無い項目は組込の既定。{} は「何も変えていない」。 */
interface OrchestrationSettings {
  /** 既定の司令塔。model が無ければ、そのエージェントの既定のモデル。 */
  commander?: { agent: AgentKind; account?: string; model?: string };
  /** 組込の特徴を、モデルごとに置き換える。 */
  models?: OrchestrationProfile[];
  roles?: OrchestrationRole[];
}

/** gasho-daemon の組込の既定。Effort はすべて recommended。 */
interface OrchestrationDefaults {
  models: OrchestrationProfile[];
  roles: {
    name: string;
    /** 推奨の段階。hard は、難しい作業のときの段階。無ければ、司令塔が決め、渡さなければモデルの既定。 */
    recommended?: { effort: OrchestrationLevel; hard?: OrchestrationLevel };
    candidates: OrchestrationModel[];
  }[];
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

- 文字の数は UTF-16 で数える
- 型に無い項目があれば「オーケストレーションの設定に、この Gasho サーバーの知らない項目があります。gasho-hub を更新してください。」で断る。黙って落とすと、画面には保存できたと見え、知らない項目だけの設定は `{}` として今の設定を消してしまうため
- 無い項目は、付けずに送る。`null` は断る
- 組込の役割の名前は gasho-daemon によって違いうるので、gasho-hub は見ない。独自の役割に `candidates` があるか、そのモデルがその working server で使えるかは、画面と gasho-daemon が見る
- hub.db に書き込めないときは、`{ ok: false, error: "オーケストレーションの設定を保存できませんでした（hub.db に書き込めません：<hub.db のエラー>）。" }` で答える

古い gasho-hub は、`orchestration.set` を読み飛ばして答えません。画面は、`ServerInfo` に `orchestration` があるときだけ送ります。

### gasho-hub → ブラウザー

- 設定が変わると、`server`（`ServerInfo` の全体）を送り直す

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
- 同じモデルの特徴と、同じ名前の役割は、はじめのものだけを写す。上の数を超えたものは落とす

## hub.db

`meta` の `orchestration_settings` に、設定を JSON で置きます。表は足していません。行が無いか空なら、誰も変えていないとみなします。

上の決まりに合わない値（あとの版の gasho-hub が保存し、前の版に戻したときなど）は、無いものとして扱い、`{}` を配ります。次に `orchestration.set` を受けるまで、値はそのまま残ります。
