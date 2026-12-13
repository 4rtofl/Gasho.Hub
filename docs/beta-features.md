# Beta 機能（protocol）

機能の追加は、Beta 機能として Beta チャネルに出し、コントリビューターが使ってから、正規版・プラグイン・改善・廃止を決めます（4rtofl/Gasho.Epic#262。チャネルは #261、判定の流れは #263）。gasho-hub は、Beta 機能の一覧と、利用者が選んだ On/Off を持ち、機能ごとに有効かを決めて、画面（gasho-web）と gasho-daemon に配ります（4rtofl/Gasho.Hub#118）。

この文書と gasho-hub の実装（`go/internal/beta`・`go/internal/relay/beta.go`）と試験（`go/internal/beta/beta_test.go`・`go/internal/relay/beta_test.go`）が、このメッセージの正です。Gasho.Web の `packages/protocol` と Gasho.Daemon の `protocol/schema/protocol.ts` は、これに合わせて同じ形を足します。

## 一覧

一覧は `go/internal/beta/features.json` の 1 か所だけで定義し、gasho-hub に埋め込みます。画面と gasho-daemon は一覧を持たず、gasho-hub が配るものを読みます。Beta 機能を足す・状態を変える・判定を終えるときは、この JSON を書き換える PR を Gasho.Hub に出します。次は、架空の機能を 1 つずつ置いた例です。

```json
{
  "features": [
    {
      "id": "new-feature",
      "name": "…",
      "description": "…",
      "epic": "4rtofl/Gasho.Epic#262",
      "judge": "4rtofl/Gasho.Epic#300",
      "status": "trial",
      "default": true,
      "requires": { "web": "1.43.0", "daemon": "1.30.0" }
    }
  ],
  "concluded": [
    {
      "id": "old-feature",
      "name": "…",
      "description": "…",
      "epic": "4rtofl/Gasho.Epic#200",
      "judge": "4rtofl/Gasho.Epic#201",
      "result": "plugin",
      "reason": "…",
      "plugin": "old-feature"
    }
  ]
}
```

| 項目 | 意味 |
|---|---|
| `id` | 機能の ID。`a-z` で始め、`a-z`・`0-9`・`-` の 64 文字まで。一度使った ID は、判定を終えたあとも別の機能に使わない |
| `name`・`description` | 画面のカードに出す名前と説明 |
| `epic` | 元の Epic の Issue（`owner/repo#番号`） |
| `judge` | 判定の Issue（#263 の流れで、元の Issue が閉じたときに bot が作る）。それまでは書かない（無くてよい） |
| `status` | `trial`（試用中）か `iterate`（改善中）。#263 のラベルでは、試用中はラベル `beta`（Feature の Issue に付く）が、改善中は判定のラベル `beta:iterate` が表す |
| `default` | 利用者が選んでいないときの On/Off。Beta 機能は既定で On。危ないものだけ `false` にする |
| `requires` | 要る部品（`web`・`daemon`）と、その最低の版（`x.y.z`）。書かない部品は要らない |
| `result` | 判定の結果。`ga`（正規版）・`plugin`（プラグイン）・`drop`（廃止）。#263 のラベル `beta:ga`・`beta:plugin`・`beta:drop` と同じ名前 |
| `reason` | 判定の理由 |
| `plugin` | `result` が `plugin` のときだけ、そのプラグインの ID |

一覧が正しくない（知らない項目・重なった ID・知らない値・形の違う版や Issue）と、試験（`TestTheListIsRightAndAnEmptyOneIsToldAsEmptyLists`）が落ち、gasho-hub は起動しません。

今の一覧にある機能は、`session-paging`（やりとりを 1 件ずつめくるセッション画面。4rtofl/Gasho.Epic#312、[session-paging.md](session-paging.md)）、`plugin-page-popout`（プラグインのページを別ウィンドウで開く。4rtofl/Gasho.Epic#316）、`skill-tags`（使ったスキルを名前の札で出す。4rtofl/Gasho.Epic#322。画面だけの機能で、画面は `session-paging` も有効なときだけ札を出す）、`attachment-thumbnails`（発言に添付した画像を縮小して出す。4rtofl/Gasho.Epic#328）、`settings-sidebar`（分類の一覧と中身に分けた設定画面。4rtofl/Gasho.Epic#320。画面だけの機能で、protocol のメッセージは足していません）、`plugins-card-grid`（プラグインの画面をカードの格子と詳細にする。4rtofl/Gasho.Epic#331）、`ai-response-cards`（セッション画面の返答を AI Response のカードで出す。4rtofl/Gasho.Epic#361。画面だけの機能で、protocol のメッセージは足していません）、`github-automations`（GitHub の出来事で起動する自動処理。4rtofl/Gasho.Epic#251、[automations.md](automations.md)）、`kanban-plugin-chat`（カンバン用のプラグインを Claude と話しながら作る。4rtofl/Gasho.Epic#351。gasho-daemon だけの機能で、プラグインのデータの置き場の中で Gasho が起動したセッションを、一覧に出して hooks を受け取る。画面の部分はカンバンのプラグインにあり、フラグを読まない）、`devices-cards`（端末画面を全体の状態とカードで見せる。4rtofl/Gasho.Epic#337。画面だけの機能）、`notification-read-all`（通知をまとめて既読にする。4rtofl/Gasho.Epic#342。画面だけの機能で、画面はホームの一覧に出ている未読の通知の ID を、今までの `notification.read` の `ids` にまとめて送る）、`clone-palette`（1 本の入力欄で順に選ぶ clone の画面。4rtofl/Gasho.Epic#335、[clone-palette.md](clone-palette.md)）、`session-accounts`（セッションごとに Claude Code のアカウントを選ぶ。4rtofl/Gasho.Epic#498。gasho-daemon は、On のときだけ `capabilities` の `canPickAccount` を言い、gasho-hub は、それを言わない working server への `account` の付いた `session.launch`・`session.fork`・`session.resume` を断る）、`codex-account-servers`（Codex のセッションごとにアカウントを選ぶ。4rtofl/Gasho.Epic#499。gasho-daemon は、On のときだけ `canPickCodexAccount` を言い、gasho-hub は、それを言わない working server への `account` の付いた Codex の起動を断る）、`account-usage`（アカウントごとの使用量。4rtofl/Gasho.Epic#500。gasho-daemon は、On のときだけ `canReadAccountUsage` を言い、gasho-hub は、それを言わない working server への `agent`・`account` の付いた `usage.get` を断って、その画面に理由を `machine.usage` の `error` で返す。gasho-hub は使用量を working server・エージェント・アカウントごとに覚え、既定の Claude Code のアカウントのものだけを `snapshot` に入れてすべての画面に配る。ほかのアカウントのものは、`agent`・`account` の付いた `usage.get` を送った画面にだけ配る）、`activity-while-working`（作業中は Activity だけを出し、完了したら AI Response だけを出す。4rtofl/Gasho.Epic#548。画面は、作業中は AI Response のカードを出さず、作業の流れを Activity として会話に直接並べ、ターンが終わったら Activity を消して AI Response に回答だけを出す。エージェントが `gasho-daemon session wait --for … --then …` で待ちを知らせたターンは完了にせず、待っている内容を Activity の「いまの様子」に出す。gasho-daemon は、On のときだけ `SessionInfo` に `awaiting?: { for: string; then: string; at: number }`（何を待つか・終わったら何をするか・知らせた時刻のミリ秒）を載せ、次のターンが始まると消す。gasho-hub は `awaiting` を確かめず、ほかの項目と同じく手を加えずに `machine` と `machine.sessions` で流す。Web と Daemon の両方が要る）、`reply-images`（会話の本文の画像をその場に出す。4rtofl/Gasho.Epic#576。画面だけの機能で、protocol のメッセージは足していません。画面は、Claude の本文の Markdown の画像を、リンクでなく画像として出す。手元のファイルは、gasho-daemon の今ある読み取り（`file.get` と、送ったファイルと同じ `GET /media/…`）でセッションのファイルとして読み、Web の画像は会話を開くだけで外のサーバーから読み込む。読めないときは「画像：…」のリンクに戻す。gasho-daemon は、この機能の ID を申告せず、`requires` は `web` だけです）、`reply-visuals`（返答の中の図。4rtofl/Gasho.Epic#647。画面は、エージェントが返答の文中に置いた `gasho-ui` のブロックを、Web ではグラフや Stat Card などの図で、Mobile と GPUI では題と表で出す。gasho-daemon は、On のあいだ、エージェントの決まりの文に短い段落を足し、MCP の道具 `visual_guide`・`visual_check` をつなぐ）、`just-chat-pickers`（プラグインの入力欄でモデルと effort を選ぶ。4rtofl/Gasho.Epic#649。画面は、On のときだけ、プラグインの入力欄（plugin-sdk の `MessageInput`、プラグイン API 1.30）にモデルと effort のボタンを出し、次に送るときに切り替える。gasho-daemon は、On のときだけ Antigravity のチャット（`profile: "chat"`）を起動し、`AgentInfo.operations` の Antigravity に `chat` を出す。gasho-hub は `operations` の `chat` を通し、ほかの項目と同じく手を加えずに画面へ流す。Just Chat のプラグインはフラグを読まない）、`beta-screen-columns`（一覧と詳細に分けた Beta 機能の画面。4rtofl/Gasho.Epic#659。画面だけの機能で、protocol のメッセージは足していません。Off のときは、機能ごとのカードを並べる今までの画面を出す）、`work-steps`（作業中の流れを工程ごとに出す。4rtofl/Gasho.Epic#702。画面は、作業中の Activity を、エージェントが書いた工程の Stepper で出し、工程ごとにツールの一覧を開閉できる。`activity-while-working` も On のときだけ効く。gasho-daemon は、On のあいだ、エージェントの決まりの文に短い段落を足し、工程を書く MCP の道具 `set_steps` をつなぐ。Web と Daemon の両方が要る）、`api-accounts`（API 接続を Claude Code のアカウントとして選ぶ。4rtofl/Gasho.Epic#715。`session-accounts` も有効なときだけ動く。登録は working server の `gasho-daemon account add-api` で行う。gasho-daemon は、On のときだけ、API 接続のアカウントを `AgentAccount` に `api: { name, model }`（表示名とモデル名）を付けて送る。起動は今までの `session.launch` の `account` にその id を載せるだけで、protocol のコマンドは足していない。gasho-hub は `api` の `name`（1〜64 文字）と `model`（1〜200 文字）を確かめ、制御文字を含むものや形の違うものはそのアカウントごと落とし、ほかの欄（URL や API キーが付いて届いても）は落とす。`api` を持つアカウントは `email` と `plan` を落として `default` を常に false にし、それを既定にする `account.default.set` を断る。操作の記録では表示名で出す。Web と Daemon の両方が要る）、`review-request-automations`（レビューの依頼で起動する自動処理。4rtofl/Gasho.Epic#730、[automations.md](automations.md)。`github-automations` も有効なときだけ動く。gasho-daemon は、On のときだけ出来事 `reviewRequest`（CLI では `--on review-request`）の自動処理で起動し、`--chrome` の付いた自動処理のセッションを Claude in Chrome つきで起動する。画面は、出来事「レビューの依頼」と条件、Chrome つきかを出す。gasho-hub は、ほかの自動処理と同じく `trigger` と `chrome` を確かめずにそのまま流す。Web と Daemon の両方が要る）です。`concluded` は空です。仕組みを試すために置いた `hello`（「Beta 機能の試し」）は、4rtofl/Gasho.Epic#307 で外しました。機能が無くても、gasho-hub は `features: []` を配ります。試験は、試験の中で作る一覧を使います（`go/internal/relay/beta_test.go` の `testList`。gasho-hub には `relay.Sources.Beta` で渡す）。利用者に試験用の機能は配りません。

## 有効か

機能は、次のすべてを満たすときだけ有効です。

1. チャネルが Beta（4rtofl/Gasho.Epic#261。Stable では、すべての Beta 機能が有効でない）
2. On（利用者が選んでいなければ一覧の `default`）
3. `requires` の部品がそろう
   - `web`：その画面を配った gasho-web の版が `requires.web` 以上で、画面がその ID を申告している。画面ごとに決める（古い画面を開いたままの端末では、その画面だけ有効でない）
   - `daemon`：つながっているすべての gasho-daemon の版が `requires.daemon` 以上で、どれもその ID を申告している。1 台でも足りなければ有効でない。1 台もつながっていなければ有効でない

版の比べ方は `x.y.z` の数で、`-` や `+` より後ろは見ません。

Stable にしても、利用者の On/Off は消しません。Beta に戻すと、前の On/Off に従います。

## 型

```ts
type BetaPart = "web" | "daemon";

interface BetaFeature {
  id: string;
  name: string;
  description: string;
  epic: string;
  judge?: string;
  status: "trial" | "iterate";
  /** 一覧の既定。 */
  default: boolean;
  requires: Partial<Record<BetaPart, string>>;
  /** 利用者が選んだ値。選んでいなければ default。 */
  on: boolean;
  /** 利用者が選んだか。false なら default に従っている。 */
  chosen: boolean;
  /** Beta チャネルで、on で、missing が空。 */
  enabled: boolean;
  /** 足りない部品。チャネルや on にかかわらず出す。 */
  missing: BetaMissing[];
}

interface BetaMissing {
  part: BetaPart;
  /** 要る版。 */
  need: string;
  /** version：版が古い（または版を言っていない）。undeclared：版は足りるが ID を申告していない。offline：gasho-daemon が 1 台もつながっていない。 */
  reason: "version" | "undeclared" | "offline";
  /** その部品の今の版（言っていれば）。 */
  have?: string;
  /** daemon のとき、そのマシンの ID と名前。 */
  machine?: string;
  name?: string;
}

interface BetaConcluded {
  id: string;
  name: string;
  description: string;
  epic: string;
  judge?: string;
  result: "ga" | "plugin" | "drop";
  reason: string;
  plugin?: string;
}

interface BetaInfo {
  channel: "beta" | "stable";
  features: BetaFeature[];
  concluded: BetaConcluded[];
}
```

画面のカードの「gasho-daemon の更新が要ります」のような文は、`missing` から画面が作ります（`reason` が `version` なら更新、`undeclared` ならその版に機能が無い、`offline` なら working server がつながっていない）。

## メッセージ

### 画面 → gasho-hub

| type | フィールド | 意味 |
|---|---|---|
| `features`（今あるもの） | `web`（文字列）・`beta`（文字列の配列） | 足す 2 つ。`web` は、その画面を配った gasho-web の版（`/web/config.json` の版）。`beta` は、その画面が対応する Beta 機能の ID。対応するものが無くても `beta: []` を送る。`beta` を送ると、以後その接続に `beta` を送る |
| `beta.set` | `requestId`（1〜100 文字）・`id`・`on`（`true`・`false`・`null`） | On/Off を変える。`null` は選んだ値を忘れて既定に戻す。hub.db に残し、すべての画面と gasho-daemon に配ってから、`server.result`（`{ ok: true }`、または `{ ok: false, error }`）で答える |

`beta.set` は、この gasho-hub の一覧の `features` に無い ID（判定を終えたものを含む）と、`on` が `true`・`false`・`null` でないものを断ります。古い gasho-hub は `beta.set` を読み飛ばして答えず、`features` の `web`・`beta` も読み飛ばします。

### gasho-hub → 画面

- `snapshot` に `beta: BetaInfo` を足す。つないだ直後はまだ申告を受けていないので、`web` の要る機能は `missing` に `web` が入る。`features` を送ったあとに届く `beta` で置き換える
- `{ type: "beta", beta: BetaInfo }`：`features` で `beta` を送った画面に、申告を受けたとき、および中身が変わるたびに送る（同じ中身は送り直さない）

### gasho-daemon → gasho-hub

- `capabilities` に `betaFeatures?: string[]` を足す。その gasho-daemon が対応する Beta 機能の ID。対応するものが無くても `[]` を送る。版は `hello` の `daemonVersion` を使う

### gasho-hub → gasho-daemon

- `{ type: "beta", enabled: string[] }`：その gasho-daemon に有効な Beta 機能の ID。`capabilities` で `betaFeatures` を言った gasho-daemon に、言ったあとと、中身が変わるたびに送る。画面の条件（`requires.web`）は見ずに決める（画面ごとに違うため）。つながり直したら、`capabilities` を言うまでは送らない。受けるまでは、すべて有効でないとして扱う

`betaFeatures` を言わない gasho-daemon（古いもの）と、`features` で `beta` を送らない画面（古い画面・Gasho.Mobile）には、`beta` を送りません（`snapshot` の `beta` だけは付く）。Gasho.GPUI は接続時に `features` で `beta` を送り、gasho-hub から `beta` メッセージを受け取ります。

## 配り直すとき

- 画面が `beta.set` で On/Off を変えたとき
- チャネルが変わったとき（4rtofl/Gasho.Hub#119）
- gasho-daemon がつながったとき（`hello`）、`capabilities` を言ったとき、外れたとき
- 画面が `features` で申告したとき（その画面にだけ）

どれも、中身が変わった接続にだけ送ります。

## hub.db

```sql
CREATE TABLE beta_features (id TEXT PRIMARY KEY, choice INTEGER NOT NULL);
```

migration `2026_12_09_000000_beta_features`（schema 10）が足します。足すだけの変更です。`choice` は `1`（On）か `0`（Off）。行の無い機能は既定に従います。On/Off は全端末で共通です。一覧に無い ID の行（ほかの版の gasho-hub が書いたもの、判定を終えた機能のもの、一覧から外した `hello` のもの）は消しません。版の違う gasho-hub を行き来しても、選んだ値は残ります。そうした行は無視され、起動・`snapshot`・`beta` は一覧にある機能だけで決まります。その ID への `beta.set` は断ります（`TestAChoiceOfAFeatureTakenOutOfTheListIsIgnored`）。

## 部品の作り方

- gasho-web（Gasho.Web#129）：画面が開いたら、今の `features` に `web`（`pageWebVersion()`）と `beta`（その画面が対応する ID）を足して送る。`snapshot` と `beta` の `BetaInfo` を持ち、`useBetaFeature(id)` は、その ID の `enabled` を返す（無ければ `false`）。「Beta 機能」の画面は `features` をカードに並べ（無ければ「今は、機能はありません。」と出す。`concluded` は受けるが画面には出さない。4rtofl/Gasho.Epic#307）、スイッチで `beta.set` を送る。サイドバーの「Beta 機能」は `channel` が `beta` のときだけ出す
- gasho-daemon（Gasho.Daemon#160）：`capabilities` に `betaFeatures` を足し、`beta` の `enabled` を持つ。機能が有効かを読む口は、その ID が `enabled` にあるかを返す（受けるまでは `false`）
