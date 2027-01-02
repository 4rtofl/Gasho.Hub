<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# チャット用の起動の設定とセッションの印（protocol）

Just Chat（4rtofl/Gasho.Epic#176）のチャットは、どのフォルダーにも属さないセッションです。ツールを絞って起動し、ふつうのセッションと分けて扱うため、`session.launch` に起動の設定を、セッションの情報にその印を足しました（4rtofl/Gasho.Hub#93）。

この文書と gasho-hub の実装（`go/internal/relay/check.go`・`client.go`・`daemon.go`）と試験（`relay_test.go` の `TestAChatIsLaunchedOnlyByAGashoDaemonThatKnowsItsProfileAndIsMarkedForTheBrowsers`）が、gasho-hub の中継の正です。

## 型

```ts
/** セッションの起動の設定。将来の値を足せるよう、別名にしてある。 */
export type SessionProfile = "chat";
```

| どこ | フィールド | 意味 |
|---|---|---|
| `session.launch`（ブラウザー → gasho-hub → gasho-daemon） | `profile?: SessionProfile` | `"chat"` でチャット用に起動する（ツールを Web 検索と Web からの取得に絞る。Codex は sandbox を read-only に）。付けないふつうの起動は今までと同じ |
| `SessionInfo`（gasho-daemon → gasho-hub → ブラウザー） | `profile?: SessionProfile` | その設定で起動したセッションの印。`kind` とは別の項目。ふつうのセッションには付かない |
| `capabilities`（gasho-daemon → gasho-hub）と `MachineInfo` | `profiles?: SessionProfile[]` | その gasho-daemon が起動できる設定。知らない gasho-daemon は送らない |

## gasho-hub のすること

- `session.launch` の `profile` が `SessionProfile` のどれでもなければ、「起動の設定の指定が正しくありません。」で断る
- `profile` を付けた `session.launch` は、そのマシンの `profiles` にその値が無ければ、gasho-daemon へ送らずに断る（「この working server の gasho-daemon は古いため、チャットを起動できません。gasho-daemon を更新してください。」）。`profile` を知らない gasho-daemon は、それを読み飛ばしてツールを絞らないふつうのセッションを起動してしまうため
- 通した `session.launch` は、`profile` をそのまま gasho-daemon へ送る。操作の記録の文には `[profile: chat]` を付ける
- `capabilities` の `profiles` は、文字列を（gasho-hub の知らない値も）重ねずに `MachineInfo` へ写す。リストでなければ写さない
- `SessionInfo` の `profile` は、ほかの項目と同じく手を加えずに `machine` と `machine.sessions` で流す

## 既定の model と effort

チャットの起動も、ふつうの起動と同じに扱います。ブラウザーが `model`・`effort` を付けていればそれを使い、無ければ（Claude Code の起動では）gasho-hub の既定（`defaultModel`・`defaultEffort`）を付けて送ります。Codex と Antigravity の起動に既定を付けないのも同じです。

## protocol の置き場と反映の手順

protocol の型の正は、Gasho.Daemon の `protocol/schema/protocol.ts`（TypeScript）です（4rtofl/Gasho.Epic#2037）。gasho-daemon と gasho-hub のあいだの型（`HubToDaemon`・`DaemonToHub`）も、画面のアプリと gasho-hub のあいだの型（`HubToClient`・`ClientToHub`）も、ここに書きます。gasho-daemon を通らず、gasho-hub と画面だけで使う形も同じです。形を変えるときは Gasho.Epic の Issue で決めてから、次の順に同じ変更を入れます。

1. **Gasho.Daemon の `protocol/schema/protocol.ts`**：型を足し（整数のフィールドには `Int`）、`protocol/generate.sh` で JSON Schema と Rust の型を作り直して commit する。作られるのは次の 2 組で、どちらも手では直さない。くわしい手順は Gasho.Daemon の `protocol/README.md` にある
   - gasho-daemon など、working server の側が使うもの：`protocol/schema/protocol.schema.json` と `protocol/src/generated.rs`（crate `gasho-protocol`）
   - 画面のアプリが使うもの：`protocol/schema/client.schema.json` と `protocol-client/src/generated.rs`（crate `gasho-client-protocol`）。gasho-hub が先に新しくなっても画面が読めるよう、知らない項目は読み飛ばし、知らない `type` は `Unrecognized` で受ける
2. **Gasho.Hub**：gasho-hub は型を持たず、受けたメッセージを JSON のまま扱う。素通しの項目は変えなくても届くが、検証（`check.go` の `validateCommand`）・起動の可否（`client.go` の `unsupported`）・capabilities の写し（`daemon.go` の `capabilities`）に関わる項目と、gasho-hub が自分で組み立てて画面に送る項目（`client.go` の `serverInfo` など）は gasho-hub にも足し、この `docs/` に中継の決まりを書いて試験で確かめる
3. **画面のアプリ**：1 の型に合わせる。Gasho.GPUI は今は手書きの Rust の型を持つので、そこにも同じ形を足す（`gasho-client-protocol` への置き換えは 4rtofl/Gasho.GPUI#2）

## プラグインからの再開と起こし（プラグイン API 1.24）

記録の消えたチャットをプラグインが続きから開けるよう、plugin-sdk に `useResumeSession` を足し、プラグイン API を 1.24 にしました（4rtofl/Gasho.Epic#209、4rtofl/Gasho.Hub#96）。gasho-hub が受け付けるプラグインの `api` は 1.24 まででした（今は 1.31 まで。1.25 は 4rtofl/Gasho.Epic#162 の添付の Viewer、1.26 は下の「プラグインからの Antigravity の起動」、1.27 は 4rtofl/Gasho.Epic#240 の、プラグインが `Markdown` に渡す本文の画像の写し、1.28 は 4rtofl/Gasho.Epic#245 の、`Markdown` のタスクリストのチェックボックスを押したときに呼ぶ `onTaskToggle`、1.29 は 4rtofl/Gasho.Epic#471 の、AI Response のカードの下端に置けるプラグインの場所 `replyCardEnd`、1.30 は 4rtofl/Gasho.Epic#649 の、`MessageInput` のモデルと effort のボタンと、送るときの `agentModel`・`agentEffort`、1.31 は 4rtofl/Gasho.Epic#1043 の、daemon の部分がセッションのエージェントを、そのセッションのアカウントと接続先の環境で動かす `ctx.session.run`）。

- `useResumeSession` は `session.resume` を、休止したセッションを起こす口は `session.wake` を送ります。形は Gasho の本体の画面が送るものと同じ（`{ type, machine, sessionId }`）で、`via` は付きません
- 新しい権限はありません。送れるのは権限 `session.launch` を持つプラグインだけで、それを確かめるのは `useLaunchSession` と同じくブラウザー（Gasho.Web の plugin-sdk）です。gasho-hub はプラグインから来たかを区別せず、本体の画面からの `session.resume`・`session.wake` と同じに検証し、gasho-daemon へ送ります
- `session.resume` は、`capabilities` に `canResume` を言わない gasho-daemon には送らずに断ります。待つ長さは `session.launch` と同じです。結果（再開したセッションの `sessionId` か、`ok: false` と `error`）は gasho-daemon の言うとおりに返します
- 試験は `relay_test.go` の `TestASessionIsResumedAndWokenThroughTheRelay` と、`manifest_test.go` の api 1.24 の受け付けです

## プラグインからの Antigravity の起動（プラグイン API 1.26）

plugin-sdk の `useLaunchSession` で、エージェントに `antigravity` を頼めるようにし、プラグイン API を 1.26 にしました（4rtofl/Gasho.Epic#79、4rtofl/Gasho.Hub#71、4rtofl/Gasho.Web#62、4rtofl/Gasho.Web#102）。1.25 は、先に添付の Viewer（4rtofl/Gasho.Epic#162、4rtofl/Gasho.Web#85）が使ったので、Antigravity は 1.26 です。`antigravity` を頼めるのは `api` が 1.26 以上のプラグインです。gasho-hub が受け付けるプラグインの `api` は 1.26 まででした（今は 1.31 まで。`go/internal/plugins/manifest.go` の `API`）。

- 新しい権限はありません。送れるのは権限 `session.launch` を持つプラグインだけで、それを確かめるのはブラウザー（Gasho.Web の plugin-sdk）です
- gasho-hub はプラグインから来たかを区別せず、本体の画面からの `session.launch` と同じに検証して送ります。`agent: "antigravity"` は、`capabilities` の `agents.antigravity` に `canLaunch` を言わない gasho-daemon には送らずに断ります（知らないエージェントを Claude Code として起動させないため）。Claude Code の既定の `model`・`effort` は付けません
- 試験は `relay_test.go` の `TestAnAntigravitySessionIsLaunchedOnlyOnAGashoDaemonThatKnowsIt` と、`manifest_test.go` の api 1.26 の受け付けです

## Antigravity のチャット（`operations` の `chat`）

プラグインの入力欄でモデルと effort を選べるようにするため（4rtofl/Gasho.Epic#649）、gasho-daemon は Antigravity のチャット（`profile: "chat"`）を起動し、`AgentInfo.operations` の Antigravity に `chat` を出します。gasho-hub は `operations` の `chat` を通し、ほかの項目と同じく手を加えずに画面へ流します。

## Qwen Code のセッション（`agent: "qwen"`）

Beta 機能 `qwen-code`（4rtofl/Gasho.Epic#793）で、gasho-daemon は Qwen Code（`qwen --acp`）のセッションを起動し、`capabilities` の `agents.qwen` で知らせます。gasho-hub は Antigravity と同じに扱います。

- `agent: "qwen"` の `session.launch` は、`agents.qwen` に `canLaunch` を言わない gasho-daemon には送らずに断ります。Claude Code の既定の `model`・`effort` は付けません
- `session.launch` の `effort` は、Qwen Code にだけ `none`（思考なし）も受けます。入力の `agentEffort` は、ほかのエージェントと同じく形だけを確かめるので、`none` も通ります
- 既定の model と effort（`agentDefault.set`）は、`agent: "qwen"` でも受け、meta の `default_model_qwen`・`default_effort_qwen` に置きます
- Qwen Code にはアカウントがありません。`account` を付けた起動と、`account.*` の `agent: "qwen"` は断ります
- 試験は `relay_test.go` の `TestAQwenCodeSessionIsLaunchedOnlyOnAGashoDaemonThatKnowsIt` です
