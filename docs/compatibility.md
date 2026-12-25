<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 古いアプリとの互換

gasho-hub と gasho-daemon の版は 1 本（いつも最新）です。Gasho（Stable）と Gasho Canary の違いは、アプリだけに置きます（4rtofl/Gasho.Epic#1016）。そのため 4rtofl/Gasho.Hub#333 で、gasho-hub から Beta 機能の On/Off とリリースのチャネル（Beta・Stable）をやめました。gasho-hub は、つないでくる古いアプリとの互換を保ちます。この文書は、その決まりと、互換のために残した口、消してよくなる条件を書きます。

この文書と gasho-hub の実装（`go/internal/relay/compat.go`・`senju.go`・`go/internal/app/devices.go`・`pair.go`）と試験（`go/internal/relay/compat_test.go`・`launchtables_test.go`・`launchorchestration_test.go`・`go/internal/latest/newest_test.go`・`go/internal/app/codekind_test.go`・`go/cmd/gasho-hub/main_test.go`）が、ここに書いた口の正です。

## 決まり

### 機能は口を足して入れる

- 機能は、新しいメッセージ、メッセージの新しいフィールド、`capabilities` の新しい `can*` を足して入れます。今ある口の形と意味は変えません
- gasho-hub は、機能が有効かを持ちません。On/Off もチャネルもありません
- アプリは、gasho-hub と gasho-daemon が対応しているかを見て、機能を使います。版の数では決めません
  - gasho-hub が対応しているか：メッセージやフィールドがあるか（例：`snapshot` の `senju`、`ServerInfo` の `sidebarItems`）
  - gasho-daemon が対応しているか：`MachineInfo` の `can*`（`canSenju`・`canPinSessions`・`canScheduleMessages` など）、`features`、`AgentInfo.operations`
- gasho-hub は、対応していない gasho-daemon に命令を送らず、理由を返します（今までどおり `can*` を見て断る）
- gasho-daemon が自分から動きを変える機能は、アプリが頼んだときだけ動かします。例：返答の表の決まりをエージェントに渡すかは、`session.launch` の `tables`（真偽値）でアプリが頼みます（4rtofl/Gasho.Daemon#352）。`tables` を受ける gasho-daemon は `capabilities` で `canLaunchTables: true` を言い、gasho-hub はそれを `MachineInfo` に写します。アプリは、`canLaunchTables` を言う working server にだけ `tables` を送ります（古い gasho-daemon は、知らないフィールドのある `session.launch` を断るため）。gasho-hub は、`tables` が真偽値でなければ「返答の表の指定が正しくありません。」で断り、ほかはそのまま中継します

### `session.launch` のオーケストレーションと開始モデル

返答の表と同じ作りで、オーケストレーション ON と、Claude Code のほかのエージェントの開始モデルを足しました（4rtofl/Gasho.Epic#1735、4rtofl/Gasho.Hub#414）。使うのは Gasho Canary だけです。

| `session.launch` の口 | 形 | 受ける gasho-daemon が `capabilities` で言うもの |
|---|---|---|
| `orchestration` | 真偽値。`true` で、ほかのエージェントに作業を任せる道具をそのセッションに渡すように頼む。付けなければ OFF | `canLaunchOrchestration: true` |
| `model`（`agent` が `codex`・`antigravity`・`qwen` のとき） | そのエージェントの一覧（`AgentInfo.models`）のモデル ID | `canLaunchAgentModel: true` |

- gasho-hub は、2 つの `can*` を、`true` のときだけ `MachineInfo` に写します。アプリは、それを言う working server にだけ、その口を付けて送ります
- `orchestration` が真偽値でなければ「オーケストレーションの指定が正しくありません。」で断ります。`canLaunchOrchestration` を言わない working server には、`true` でも `false` でも、送らずに断ります。古い gasho-daemon は、知らないフィールドのある `session.launch` を捨てて、答えも返さないためです
- ほかのエージェントの `model` は、英数字で始まる 100 文字までの、英数字と `.` `_` `:` `/` `@` `+` `(` `)` `-` の文字列です。`AgentInfo.models` の `id` と `session.input` の `agentModel` と同じ決まりなので、画面に届いた一覧のモデルは、どれも送れます（`gpt-5.6-luna`、API 接続の `openai/gpt-5.6-luna`、Qwen Code の `qwen3-coder(openai)` など）。合わなければ「モデルの指定が正しくありません。」で断ります
- `canLaunchAgentModel` を言わない working server には、ほかのエージェントのモデル ID の付いた `session.launch` を送らずに断ります
- そのエージェントの一覧に本当にあるモデルかは、gasho-daemon が確かめます
- 今までの口の扱いは変えていません。Claude Code の `model` は別名（`opus` など）か Claude Code の一覧のモデルだけを受け、`canLaunchAgentModel` を見ません。ほかのエージェントに別名を付けた `session.launch` は、今までどおり、どの gasho-daemon にもそのまま送ります
- 役割・モデルの特徴・Effort・既定の司令塔・残枠の閾値の設定（`ServerInfo` の `orchestration`、`orchestration.set`、`capabilities` の `orchestrationDefaults`）と、振り替えの記録・司令塔の引き継ぎ（`SessionInfo` の `rerouted`・`handoff`、`session.handoff`）は、[orchestration.md](orchestration.md) にあります

### 口は、使うアプリが残っていないときだけ消す

- 口（メッセージ、フィールド、`capabilities` の項目、配信の道）を消すのは、その口を使う Stable のアプリと、出回っている gasho-daemon が残っていないときだけです
- 消す前に、その口を読む・送るアプリのリポジトリの main のコードで、もう使っていないことを確かめます。使わなくなった版より前のアプリが出回っていないことも確かめます（出回っているかは、利用者に聞くか、アプリの配り方で確かめる）
- gasho-daemon は gasho-hub から更新するので、つながっている gasho-daemon の版は、`MachineInfo` の `daemonVersion` で確かめます
- 口を消す PR は、この文書の「残す口」から外し、「消した口」に書き足します

## 残す口

### Beta の知らせ（画面へ）

| 口 | 形 |
|---|---|
| `snapshot` の `beta` | `BetaInfo`（下の形）。すべての画面に付ける |
| `{ type: "beta", beta: BetaInfo }` | `features` で `beta`（文字列の配列）を送った画面に、送るたびに返す |

```ts
interface BetaInfo {
  channel: "beta";          // いつも beta
  features: BetaFeature[];  // 下の 20 件。いつも同じ
  concluded: [];            // いつも空
}

interface BetaFeature {
  id: string;
  name: string;
  description: string;
  epic: string;             // 元の Epic の Issue（owner/repo#番号）
  status: "trial";
  default: true;
  requires: Partial<Record<"web" | "daemon", string>>;  // 前に要った版。今は見ない
  on: true;
  chosen: false;
  enabled: true;
  missing: [];
}
```

- 中身は、On/Off をやめたときに trial だった機能（4rtofl/Gasho.Hub の 9efc336 の `go/internal/beta/features.json`）のうち、`wasm-plugins` を除く 20 件を固めたものです：`sidebar-items`・`unified-accounts`・`prompt-tools`・`qwen-code`・`worktree-remove-background`・`session-tab-pin`・`reactions`・`senju`・`reply-data-table`・`ctrl-enter-send`・`chat-attachments`・`session-account-switch`・`scheduled-messages`・`tab-question-bubble`・`plugin-session-run`・`antigravity-usage`・`cvp-model-label`・`tab-shortcuts`・`model-catalog`・`github-ref-cards`
- `wasm-plugins`（4rtofl/Gasho.Epic#1175）は載せません。Gasho.Mobile は wasm を知らず、gasho-daemon は wasm をいつも扱って `plugin.status` の `wasmApi` で言うためです。gasho-hub は、版が 1.110.0 からの gasho-daemon に wasm の部分を知らせ、それより古いものには 1.x の部分だけを知らせます（[wasm-plugins.md](wasm-plugins.md)）
- 4rtofl/Gasho.Hub#333 のあとに足す機能は、この表に載せません。Canary だけに入れる機能は、アプリがビルドの指定（Gasho.GPUI の `canary` の feature など）で分け、gasho-hub と gasho-daemon は口を足すだけにします
- どれも、いつも On で有効です。前に利用者が Off にしていた機能も On になります（4rtofl/Gasho.Web#384 で Gasho.Web の trial の機能を On に固めるのと同じ）。gasho-daemon がつながっていない・古いときも、`missing` は空です（gasho-daemon の版も 1 本なので）
- 中身は変わらないので、gasho-daemon がつながる・外れるときも送り直しません
- 使うアプリ
  - Gasho.Mobile（2026-12-20 に保留。main の c6e0b85 で確かめた）：つないだとき `features` の `beta` で `prompt-tools`・`unified-accounts`・`session-tab-pin`・`senju`・`reply-data-table` を送り、`snapshot` の `beta` と `beta` を読む。`channel` が `beta` で、機能が `enabled`（または `on` で `missing` が `web` だけ）のときに、その機能を出す
  - Gasho.GPUI の 4rtofl/Gasho.GPUI#630 より前の版、Gasho.Web の 4rtofl/Gasho.Web#384 より前の版（`features` で `beta` を送り、`beta` を読む）
- 消してよくなる条件：Gasho.Mobile の扱いが決まり（4rtofl/Gasho.Epic#1169 の作り直しで Gasho.Mobile を使わなくなる、または Gasho.Mobile が `beta` を読まなくなった版に置き換わる）、かつ、`features` で `beta` を送る版の Gasho.GPUI・Gasho.Web が出回っていないとき

### Beta の知らせ（古い gasho-daemon へ）

| 口 | 形 |
|---|---|
| gasho-daemon → gasho-hub：`capabilities` の `betaFeatures` | 文字列の配列。その gasho-daemon が知っている Beta 機能の ID |
| gasho-hub → gasho-daemon：`{ type: "beta", enabled: string[] }` | `betaFeatures` を言った gasho-daemon に、言った ID のうち上の 20 件にあるものを、表の順に返す。中身が前と同じなら送り直さない |

- 使う gasho-daemon：4rtofl/Gasho.Daemon#343 より前の版。受けた `enabled` の機能だけを動かすので、全部を有効として返し、Beta の機能を出したままにする。新しい gasho-daemon は `betaFeatures` を言わず、`beta` を受けません
- Senju：`betaFeatures` に `senju` を言った gasho-daemon にも、`canSenju` を言ったものと同じく Senju を知らせます（[senju.md](senju.md#senju-を受けるか)）
- 消してよくなる条件：つながる gasho-daemon がすべて 4rtofl/Gasho.Daemon#343 以降の版になったとき

### 種類の無い登録コード

登録コードは、種類（`browser`・`machine`・`senju`）を付けて出せます（4rtofl/Gasho.Hub#353）。種類の無いコードは、互換のために残した口です。

| 口 | 形 |
|---|---|
| `POST /api/pairing-codes` の本文に `kind` が無い（`{}`・空・`kind` が `null`） | 種類の無いコードを出す。答えは今までどおり `{ code, expiresAt }` で、`kind` は付けない |
| `gasho-hub pair`（`--kind` なし） | 種類の無いコードを出す。出力は今までどおり |
| `POST /api/pair` に種類の無いコードを送る | 3 つのどの種類でも登録できる |

- 種類を付けるとき：`POST /api/pairing-codes` は `{ "kind": "machine" }` のように受け、答えに同じ `kind` を付けます。3 つのどれでもない `kind` は 400 で断り、コードを出しません。`gasho-hub pair` は `--kind` で受けます
- 種類を付けたコードは、その種類の `POST /api/pair` だけに使えます。違う種類に使うと、コードが違うときと同じ答え（400 の `the code is wrong, used or expired`）で断り、コードは使ったことにしません
- `gasho-hub pair` の出力の `registration code: <コード>` の行は、`--kind` を付けても同じ形です。Gasho.Installer と、Gasho.Daemon の仮の Senju がこの行を読みます
- `kind` を知らない前の gasho-hub は、本文の `kind` も `pair` のあとの引数も見ずに、種類の無いコードを出します。アプリは、答えに `kind` があるかで、種類が付いたかを見分けられます
- 使うアプリ：`kind` を付けずに頼む Gasho.Web・Gasho.GPUI・Gasho.Mobile と、`--kind` を付けずに `gasho-hub pair` を流す Gasho.Installer
- 消してよくなる条件：上のアプリが、どれも種類を付けて頼む版に置き換わったとき。消すかどうかは、まだ決めていません

### hub.db

- `pairing_codes` の `kind`（登録コードの種類）は、migration `2026_12_22_000000_pairing_codes_kind`（schema 13）が足す、空でもよい列です。前の版が出したコードと、種類の無いコードでは空です。前の版の gasho-hub に戻したときは、その版はこの列を見ません
- 表 `beta_features`（On/Off）と、`meta` の `release_channel`（チャネル）は残します。migration は戻せないので、表は消しません。gasho-hub は、どちらも読まず書きません。前の gasho-hub が書いた値は無視します
- 前の版の gasho-hub に戻したときは、その版が、残った値を読みます

### 配信の `/hub/stable/`

- `https://gasho.4rtofl.org/hub/stable/install.sh`・`/hub/stable/latest.json`（`infra/install` の Worker）は、前に Stable チャネルで入れたものが読むので残し、`/hub/install.sh`・`/hub/latest.json` と同じ、最新のリリースの答えを返します（4rtofl/Gasho.Hub#362）。`stable.json` は読みません
- 今の版の install.sh と `gasho-hub install` は `GASHO_HUB_CHANNEL` を見ず、渡しもしません。gasho-web は、いつも最新（`/web/install.sh`）を入れます
- gasho-hub の更新の確かめ（`latest`）は、`/hub/stable/`・`/daemon/stable/` を読みません

## 受けても答えない口

古い画面が送っても、gasho-hub は読み飛ばし、答えません（`server.result` を返さない）。知らないメッセージを読み飛ばす、前からの扱いと同じです。

- `beta.set`（Beta 機能の On/Off）
- `server.channel.set`（チャネルの切り替え）

検証ステージで人が触っているか（[staging.md](staging.md)）は、これらも人の操作として数えます。

## 消した口

4rtofl/Gasho.Hub#333 で消しました。どれも、無いときの古いアプリの扱いが「Beta（最新）」なので、古いアプリはそのまま最新の版を見ます。

| 口 | 古いアプリが無いときにすること |
|---|---|
| `ServerInfo.releaseChannel` | Beta として扱う |
| `LatestVersions` の `channel`・`hubAhead` | Beta の最新の版として扱う。`hub`・`daemon`・`hubError`・`error`・`checking`・`checkedAt` は今までどおり |
| `/api/health` の `channel` | gasho-web は Beta として扱い、`/web/latest.json` を読む |
| gasho-hub → gasho-daemon：`release.channel` | gasho-daemon は Beta として扱い、`/daemon/latest.json` を読む |
| Senju の close のコード 4003 | 今の gasho-hub は、Senju を Beta 機能で閉じない |
| `GASHO_HUB_CHANNEL`（install.sh・`gasho-hub install`） | 見ない。`hub-release-channel`（hub.db の隣）も書かない |

Gasho.Mobile は、このうちどれも読んでいません（main の c6e0b85 の `ServerInfo`・`LatestVersions`）。
