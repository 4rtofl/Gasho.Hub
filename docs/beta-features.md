<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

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

今の一覧の `features` には、次の 18 個があります。

- `sidebar-items`（サイドバーの項目の並べ替えとその他のツール。4rtofl/Gasho.Epic#768、[sidebar-items.md](sidebar-items.md)）：画面（Web・GPUI）の機能で、`requires` は `web` だけです。gasho-hub は、チャネルや On/Off にかかわらず並びを保存して配り、機能が有効でない画面は読まずに今までのサイドバーを出します。
- `prompt-tools`（入力欄のツールのボタン（Ultracode と Fast）。4rtofl/Gasho.Epic#780）：画面（Web・GPUI・Mobile）の機能で、`requires` は `web` だけです。working server ごとに出すかは、working server の `features` と `AgentInfo.operations` に `fast` と `ultracode` があるかで決めます。gasho-hub は、チャネルや On/Off にかかわらず、`fast` を features・operations として通し、`session.input` の `fast` が真偽値かを確かめて中継し、操作の記録の要約に `[fast: on|off]` を書きます。利用者が打つ `/fast`（引数なしも `on|off` も）は、`/model` と同じく止めます。
- `qwen-code`（Qwen Code のセッション。4rtofl/Gasho.Epic#793、[chat.md](chat.md#qwen-code-のセッションagent-qwen)）：画面と gasho-daemon の機能で、`requires` は `web` と `daemon` です。gasho-hub は、チャネルや On/Off にかかわらず、`agent: "qwen"` の `session.launch` を、`capabilities` の `agents.qwen` に `canLaunch` を言わない gasho-daemon には送らずに断ります。
- `worktree-remove-background`（worktree の削除を裏で進める。4rtofl/Gasho.Epic#804）：画面（Web）の機能で、`requires` は `web` だけです。gasho-daemon は今も `worktree.remove` を裏で進めているので、gasho-hub と gasho-daemon の扱いは変わりません。機能が有効な画面は、確認の画面を閉じてから答えを待ち、有効でない画面は答えが来るまで確認の画面を開いたままにします。
- `session-tab-pin`（セッションのタブの固定。4rtofl/Gasho.Epic#800、[session-tab-pin.md](session-tab-pin.md)）：画面（Web・Mobile）と gasho-daemon の機能で、`requires` は `web` と `daemon` です。gasho-daemon は、機能が有効なときだけ `SessionInfo` に `pinned` を載せ、`session.pin` を受けます。gasho-hub は、`capabilities` で `canPinSessions` を言わない working server（古い gasho-daemon）には `session.pin` を送らずに断ります。
- `unified-accounts`（機械ごとのアカウントの一覧と＋からの登録。4rtofl/Gasho.Epic#777、[accounts.md](accounts.md#機械ごとのアカウントの一覧と＋からの登録)）：画面と gasho-daemon の機能で、`requires` は `web` と `daemon` です。gasho-daemon は、機能が有効なときだけ `capabilities` で `canManageAntigravityAccounts`・`canPickAntigravityAccount`・`canAddApiAccount` を言い、gasho-hub は、それを言わない working server には Antigravity の `account.*`・Antigravity のセッションの `account`・`account.api.add` を送らずに断ります。
- `senju`（Senju で画面を見て操作する。4rtofl/Gasho.Epic#782、[senju.md](senju.md)）：画面と gasho-daemon の機能で、`requires` は `web` と `daemon` です。gasho-hub は、チャネルが Beta で On のときだけ、Senju の接続（`/ws/senju`）・アプリへの `senju`・`senju.policy.set` を受けます（画面と gasho-daemon の版は見ません）。gasho-daemon への `senju` と、`screen.request` の中継・許可の記録は、その gasho-daemon に送る `beta` の `enabled` に `senju` があるときだけです。
- `reactions`（Reactions。4rtofl/Gasho.Epic#823、[automations.md](automations.md#reactions)）：画面と gasho-daemon の機能で、`requires` は `web` と `daemon` です（GPUI は部品に数えず、gasho-daemon の条件だけで決めます）。gasho-hub は、チャネルや On/Off にかかわらず、`automation.create`・`automation.edit`・`automation.remove`・`automation.run`・`automation.chat` の中身を確かめて中継し、`capabilities` で `canReactions` を言わない gasho-daemon には送らずに断ります。gasho-daemon が送る `automationRun` も、フラグを見ずにすべての画面に渡します。
- `reply-data-table`（返答の中の表。4rtofl/Gasho.Epic#851）：画面と gasho-daemon の機能で、`requires` は `web` と `daemon` です（GPUI と Mobile は部品に数えません）。画面は返答の gasho-ui のブロックの `component: "data-table"` を表で出し、gasho-daemon は、その gasho-daemon に送る `beta` の `enabled` に `reply-data-table` があるときだけ、エージェントの決まりの文に段落を足し、visual_guide に data-table の項目を出します。gasho-hub は返答の中身を見ないので、扱いは変わりません。
- `ctrl-enter-send`（Ctrl+Enter で送信する設定。4rtofl/Gasho.Epic#1035）：画面（Web・GPUI）の機能で、`requires` は `web` だけです（GPUI は部品に数えません）。機能が有効な画面は、設定 › 一般 に「Ctrl+Enter で送信する」のスイッチを出し、その端末の入力欄の送り方を切り替えます。スイッチの値は端末ごとに画面が保存し、gasho-hub と gasho-daemon は持たないので、扱いは変わりません。
- `chat-attachments`（プラグインの Chat からの添付。4rtofl/Gasho.Epic#1002）：画面と gasho-daemon の機能で、`requires` は `web` と `daemon` です（GPUI は部品に数えず、gasho-daemon の条件だけで決めます）。画面は、プラグインの Chat の入力欄でファイルを添付させ、`session.input` の `files` で送ります。gasho-daemon は、その gasho-daemon に送る `beta` の `enabled` に `chat-attachments` があるとき、Claude Code のチャットを、そのチャットに添付されたファイルだけを読める Read を付けて起動します。gasho-hub は、チャネルや On/Off にかかわらず `files` を検証して中継するので、protocol と gasho-hub の扱いは変わりません
- `session-account-switch`（セッションのアカウントの切り替え。4rtofl/Gasho.Epic#994、[accounts.md](accounts.md#セッションのアカウントの切り替え)）：画面と gasho-daemon の機能で、`requires` は `web` と `daemon` です。gasho-daemon は、機能が有効なときだけ `capabilities` で `canSwitchAccount` を言い、`session.switchAccount` を受けます。gasho-hub は、チャネルや On/Off にかかわらず `session.switchAccount` の中身を確かめて中継し、`canSwitchAccount` を言わない working server（古い gasho-daemon、機能が有効でない gasho-daemon）には送らずに断ります。
- `scheduled-messages`（メッセージの予約。4rtofl/Gasho.Epic#849、[scheduled-messages.md](scheduled-messages.md)）：画面と gasho-daemon の機能で、`requires` は `web` と `daemon` です。gasho-daemon は、機能が有効なときだけ `capabilities` で `canScheduleMessages` を言い、`schedule.create`・`schedule.edit`・`schedule.cancel` を受け、予約の一覧（`scheduledMessages`）を送ります。gasho-hub は、チャネルや On/Off にかかわらず命令の中身を確かめて中継し、`canScheduleMessages` を言わない working server には送らずに断ります。一覧は `MachineInfo.scheduledMessages` に持って画面へ配ります。
- `tab-question-bubble`（回答待ちのタブの吹き出し。4rtofl/Gasho.Epic#958）：画面（Web）の機能で、`requires` は `web` だけです。画面は、今も届くセッションの状態（質問や権限の確認で回答待ち）を見て、タブから吹き出しを出すだけなので、protocol と gasho-hub・gasho-daemon の扱いは変わりません。GPUI と Mobile は部品に数えません。
- `cvp-model-label`（CVP のアカウントのモデル名に CVP と出す。4rtofl/Gasho.Epic#1069、[accounts.md](accounts.md#アカウントの-cvpaccountcvpset)）：画面（Web・GPUI）と gasho-daemon の機能で、`requires` は `web` と `daemon` です（GPUI と Mobile は部品に数えません）。gasho-daemon は、Claude Code のアカウントの「CVP が有効」を `AgentAccount.cvp` で、セッションの CVP の状態を `SessionInfo.cvp` で送り、`capabilities` で `canSetAccountCvp` を言って `account.cvp.set` を受けます。gasho-hub は、チャネルや On/Off にかかわらず、`AgentAccount.cvp` を Claude Code のアカウント（API 接続を除く）だけに残し、`account.cvp.set` の中身を確かめて中継し、`canSetAccountCvp` を言わない working server には送らずに断ります。`SessionInfo.cvp` は中身を見ずに画面へ配ります。
- `plugin-session-run`（プラグインがセッションの環境でエージェントを動かす。4rtofl/Gasho.Epic#1043）：gasho-daemon の機能で、`requires` は `daemon` だけです。gasho-daemon は、その gasho-daemon に送る `beta` の `enabled` に `plugin-session-run` があるときだけ、プラグインに `ctx.session.run`（Plugin API 1.31）を出し、セッションのアカウント・接続先の環境でエージェントを動かします。`ctx.session.run` は gasho-daemon の中のプラグインが呼ぶもので、画面は ID を申告しません。gasho-hub が中継する `plugin.request` などの形も変わらないので、gasho-hub の扱いは変わりません。
- `antigravity-usage`（Antigravity のプランの使用量。4rtofl/Gasho.Epic#1053）：画面と gasho-daemon の機能で、`requires` は `web` と `daemon` です（GPUI と Mobile は部品に数えません）。gasho-daemon は、機能が有効で agy が見つかったときだけ `capabilities` で `canReadAntigravityUsage` を言い、`usage.get` の `agent: "antigravity"` に `agy usage --json` を読んで答えます。gasho-hub は、チャネルや On/Off にかかわらず、`agent: "antigravity"` の `usage.get` を、`canReadAntigravityUsage` を言わない gasho-daemon には送らずに、画面に理由を返します。答えの `antigravity`（`AntigravityUsage`）は、形を確かめて `machine.usage` で画面に渡します。
- `tab-shortcuts`（Gasho.GPUI のタブを移るキーと画面を開くキー。4rtofl/Gasho.Epic#1097）：Gasho.GPUI だけの機能で、`requires` は書きません（GPUI は部品に数えないので、Beta チャネルで On なら有効です）。Gasho.GPUI は、機能が有効なときだけ、Ctrl+Tab・⌘1〜⌘9 でセッションのタブを移り、⌘N で新しいセッションを始める画面を、⌘, で設定を開きます。gasho-web の画面と gasho-daemon は ID を申告せず、protocol と gasho-hub の扱いは変わりません。
- `model-catalog`（Claude Code が選べるモデルをすべて出す。4rtofl/Gasho.Epic#1159）：画面と gasho-daemon の機能で、`requires` は `web` と `daemon` です（GPUI と Mobile は部品に数えません）。gasho-daemon は、Claude Code の初期化の返事から、アカウントごとに選べるモデルの一覧（`CatalogModel[]`）を読み、`capabilities` の `modelCatalog`（新しいセッションが使う既定のアカウントの一覧）と、Claude Code のアカウントの `modelCatalog` で言います。画面は、機能が有効なときだけ一覧を出し、5 つの別名でないモデル（`claude-mythos-5-2` など、Claude Code の `value`）を送ります。gasho-hub は、チャネルや On/Off にかかわらず、一覧を形を確かめて（`value` は英数字と `-` `.` `_` で 100 文字まで、先頭は英数字。`displayName` は 60 文字まで。50 件まで）`machine` で画面に渡し、Codex のアカウントと API 接続の一覧は捨てます。`session.launch`・`session.input`・`defaultModel.set` の `model` は、別名のほか、その形の値も通し、形の違うものは断ります。別名でないモデルは、一覧を言わない（機能も申告しない）前の gasho-daemon には送らずに、画面に理由を返します。Claude Code のセッションでないもの（Codex の起動など）には、今までどおり別名だけを通します。既定のモデルが別名でないときは、起動するアカウントの一覧（無ければ working server の一覧）にあるときだけ起動に付け、`launch.defaults` も、その working server の一覧にあるときだけ付けます（つないだときは別名だけを送り、`capabilities` で一覧が届いてから送り直します）。
- `wasm-plugins`（wasm のプラグイン。4rtofl/Gasho.Epic#1175、[wasm-plugins.md](wasm-plugins.md)）：画面と gasho-daemon の機能で、`requires` は `web` と `daemon` です。gasho-hub は、チャネルや On/Off にかかわらず `gasho-plugin.json` の `wasm` の欄を確かめて受け付け、component を SHA-256 で覚えて配ります。gasho-daemon に送る `plugins` に component（`wasm`）と共有の値（`shared`）を載せるのは、その gasho-daemon に送る `beta` の `enabled` に `wasm-plugins` があるときだけで、無いときは今までどおり 1.x の部分だけを伝えます。view の木と `ui-event`（`plugin.view.*`）は、機能が有効な画面からだけ受け、`plugin.status` で `wasmApi` を言う gasho-daemon にだけ送ります。hub の part（hub.wasm）は、Beta チャネルで On のあいだ、gasho-hub が gasho-plugin-host で動かし（画面や gasho-daemon の版には依らない）、その view は、機能を知っていて版の足りた画面と Gasho.GPUI の画面に、working server が 0 台でも通します（[wasm-plugins.md](wasm-plugins.md) の「hub の part」）。`requires` は、hub の part の view を描く画面（web 1.115.0）と `hub.call` を送る gasho-daemon（daemon 1.114.0）です。
- `github-ref-cards`（返答の中の Issue・PR のカード。4rtofl/Gasho.Epic#1156、[github-ref-cards.md](github-ref-cards.md)）：Gasho.GPUI と gasho-daemon の機能で、`requires` は `daemon` だけです（GPUI は部品に数えません）。gasho-daemon は、機能が有効なときだけ `capabilities` で `canReadGitHubRefs` を言い、`github.refs` に、その機械の gh で読んだ Issue・PR を答えます。gasho-hub は、チャネルや On/Off にかかわらず `github.refs` の中身を確かめて中継し、`canReadGitHubRefs` を言わない working server（古い gasho-daemon、機能が有効でない gasho-daemon）には送らずに断ります。答えの `githubRefs`・`githubError` は、型を持たずにそのまま画面に渡します。

`concluded` には、判定を終えた機能を残します。画面と判定のための記録で、gasho-hub はこれを `BetaInfo` の `concluded` で配るだけです。今の `concluded` には、2026-12-14 にすべて正規版にすると決めた 23 の機能（4rtofl/Gasho.Epic#750、4rtofl/Gasho.Hub#194）が `result: "ga"` であり、判定の Issue のある 18 の機能には `judge` を書いています。正規版の機能は本体の機能で、Beta の仕組みには関わりません。チャネルや On/Off にかかわらず常に動き、画面と gasho-daemon はその ID を申告せず、gasho-hub もその ID で扱いを分けません。それぞれの protocol は、機能の文書（[session-paging.md](session-paging.md)・[automations.md](automations.md)・[clone-palette.md](clone-palette.md)・[accounts.md](accounts.md)・[sessions.md](sessions.md)・[chat.md](chat.md) など）にあります。

仕組みを試すために置いた `hello`（「Beta 機能の試し」）は、4rtofl/Gasho.Epic#307 で外しました。機能が無くても、gasho-hub は `features: []` を配ります。試験は、試験の中で作る一覧を使います（`go/internal/relay/beta_test.go` の `testList`。gasho-hub には `relay.Sources.Beta` で渡す）。利用者に試験用の機能は配りません。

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

`beta.set` は、この gasho-hub の一覧の `features` に無い ID（判定を終えたものを含む）と、`on` が `true`・`false`・`null` でないものを断ります。hub.db に書き込めないときは、`{ ok: false, error: "Beta 機能の On/Off を保存できませんでした（hub.db に書き込めません：<hub.db のエラー>）。" }` で答え、何も配りません。古い gasho-hub は `beta.set` を読み飛ばして答えず、`features` の `web`・`beta` も読み飛ばします。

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
