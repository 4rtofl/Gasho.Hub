<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# リリースのチャネル（Beta・Stable）

Gasho に届く版を、2 つのチャネルに分けます（4rtofl/Gasho.Epic#261、4rtofl/Gasho.Hub#119）。

- **Beta**（既定）：今までどおりのリリースの流れ。Epic の PR がマージされて出た最新の版
- **Stable**：Beta で配った版の組のうち、人が 4rtofl/Gasho.Epic の `stable.json` を書き換えて格上げしたもの。Stable 用にビルドし直さない

チャネルは Gasho サーバー（gasho-hub）が 1 つだけ持ち、全端末で共通です。gasho-hub は、自分と gasho-daemon の最新の版をチャネルに合わせて調べ、gasho-daemon と gasho-web にチャネルを渡します。

この文書と gasho-hub の実装（`go/internal/channel`・`go/internal/latest`・`go/internal/relay/channel.go`・`go/internal/app` の `/api/health`）と試験が、ここに書いた口の正です。Gasho.Web の `packages/protocol` と Gasho.Daemon の `protocol/schema/protocol.ts` は、これに合わせて同じ形を足します（Gasho.Daemon#161・Gasho.Web#130）。

## 決まり

- 何も設定していない Gasho サーバーは Beta。今と同じ版を更新として出す
- 版は下げない。Stable に切り替えたとき、今の版が Stable の版より新しければ、Stable が追いつくまで今の版のままにする（hub.db の migration は戻せないため）。チャネルの版が今の版より古いときは、更新として出さない
- 利用者が手で前の版に戻す道（`hub.update` に古い版を渡す。画面の「前の版に戻す」）は、チャネルにかかわらず今までどおり使える。gasho-hub はチャネルを理由に `hub.update` を断らない

## 保存

hub.db の `meta` の key `release_channel` に、`beta` か `stable` を置きます。無いとき、知らない値のときは Beta です。表は前からあるので、migration はありません。チャネルを知らない古い版に戻っても、その版はこの値を読まないだけです。

## 配信（`https://gasho.4rtofl.org`）

| チャネル | gasho-hub | gasho-daemon | gasho-web |
|---|---|---|---|
| Beta | `/hub/latest.json`・`/hub/install.sh` | `/daemon/latest.json`・`/daemon/install.sh` | `/web/latest.json`・`/web/install.sh` |
| Stable | `/hub/stable/latest.json`・`/hub/stable/install.sh` | `/daemon/stable/latest.json`・`/daemon/stable/install.sh` | `/web/stable/latest.json`・`/web/stable/install.sh` |

- どれも、Stable は 4rtofl/Gasho.Epic の main の `stable.json`（`{"epic": "<コミット>", "daemon": "x.y.z", "hub": "x.y.z", "web": "x.y.z"}`）の版のリリースのものを返す。`/hub/stable/` はこのリポジトリの Worker（`infra/install`）、`/daemon/stable/`・`/web/stable/` はそれぞれのリポジトリの Worker が返す
- `stable.json` が無いあいだは 404、読めない・版が書いていないときは 502（キャッシュしない）。くわしくは [infra/install/README.md](../infra/install/README.md)
- 版ごとのファイル（`/hub/<版>/…`）は、チャネルにかかわらず同じ所にある

## 画面（protocol）

```ts
interface ServerInfo {
  /** リリースのチャネル。古い gasho-hub には無い（Beta として扱う）。 */
  releaseChannel?: "beta" | "stable";
}

interface LatestVersions {
  /** どのチャネルの版か。古い gasho-hub には無い（Beta）。 */
  channel?: "beta" | "stable";
  /** gasho-daemon・Gasho サーバーの、チャネルの最新の版。Stable なら stable.json の版（今の版より古いこともある）。 */
  daemon?: string;
  hub?: string;
  /** Stable で、Gasho サーバーの今の版のほうが Stable の版（hub）より新しい。Stable が追いつくまで、今の版のまま。 */
  hubAhead?: boolean;
  // checking・checkedAt・error・hubError は今までどおり
}
```

### ブラウザー → gasho-hub

| type | フィールド | 意味 |
|---|---|---|
| `server.channel.set` | `requestId`（1〜100 文字）・`channel`（`"beta"` か `"stable"`） | チャネルを変える。`server.result` で `{ ok: true }`、ほかの値は `{ ok: false, error: "チャネルの指定が正しくありません（beta か stable）。" }`。hub.db に書き込めないときは `{ ok: false, error: "チャネルを保存できませんでした（hub.db に書き込めません：<hub.db のエラー>）。" }` で、チャネルは変わらない |

古い gasho-hub は、`server.channel.set` を読み飛ばして答えません。

### gasho-hub → ブラウザー

- チャネルが変わると、`server`（`ServerInfo` の全体）を送り直す
- Beta 機能（[beta-features.md](beta-features.md)）を配り直す。Stable では、すべての Beta 機能が有効でない
- 続けて、新しいチャネルの最新の版を調べ直し、`latest` を送る（調べている途中なら、その後にもう一度調べる）。別のチャネルで知っていた版は引き継がない
- Stable の版がまだ無い（`stable.json` が無い）ときは、`error`・`hubError` が「Stable の gasho-daemon の版は、まだ公開されていません。」「Stable の Gasho サーバーの版は、まだ公開されていません。」になる

### 画面がすること

- 更新を出すのは、`hub`・`daemon` が今の版より新しいときだけ（今の画面の `compareVersions(...) > 0` のまま）
- Stable のときは「Stable の今の版」として `hub`（gasho-daemon は `daemon`）を出す。`hubAhead` のときは「Stable が追いつくまで、今の版のままです」と出す。gasho-daemon は、マシンごとの `daemonVersion` と `daemon` を比べて同じように出す

## gasho-daemon（protocol）

### gasho-hub → gasho-daemon

```ts
{ type: "release.channel", channel: "beta" | "stable" }
```

- `welcome` の直後に毎回送る（Beta のときも）。チャネルが変わったときは、つながっているすべての gasho-daemon に送る
- gasho-daemon は、これを受けてから、自分の最新の版を調べる所（`gasho-daemon update` で版を書かないとき、など）で、Stable なら `<GASHO_DAEMON_RELEASES>/stable/latest.json` を読む。受けていないあいだ（古い gasho-hub につないだとき）は Beta
- 古い gasho-daemon は、知らない type として読み飛ばす
- 画面からの `daemon.update` は、今までどおり版を書いて送る。gasho-daemon は、渡された版をそのまま入れる（手で戻す道のため）

## gasho-web（`/api/health`）

gasho-web が今も読んでいる `/api/health`（認証なし）の答えに、`channel` を足しました。

```json
{"ok": true, "version": "1.28.0", "protocol": 1, "channel": "beta"}
```

- 無いとき（古い gasho-hub）は Beta
- gasho-web は、自分の最新の版を調べるときにこれを読み、Stable なら `<GASHO_WEB_RELEASES>/stable/latest.json` を読む
- チャネルは秘密ではないので、認証なしで答える

## Stable で入れる

```sh
curl -fsSL https://gasho.4rtofl.org/hub/stable/install.sh | sh
```

- Worker は、Stable の版の install.sh の 1 行目（`#!/bin/sh`）のあとに `GASHO_HUB_CHANNEL=stable; export GASHO_HUB_CHANNEL` を差し込んで返す
- install.sh は、`GASHO_HUB_CHANNEL`（`beta`・`stable`。ほかの値は 1 で終わる）を `gasho-hub install` に渡す。`gasho-hub install` は、hub.db の隣（`<hub.db のフォルダー>/hub-release-channel`）にチャネルを書いて残す。gasho-hub は起動するときにそれを hub.db に移し、ファイルを消す。そのため、入れた版は Stable で始まる。同じ版がもう動いているときは、取り込ませるために動かし直す
- `GASHO_HUB_CHANNEL` を付けない install.sh（`/hub/install.sh`）は、チャネルを変えない（入れ直しても、Stable のマシンは Stable のまま）
- Stable では、gasho-web を `<GASHO_WEB_RELEASES>/stable/install.sh` から入れる
  - **一時的な動き**：Gasho.Web#130 の Worker がデプロイされるまでは、`/web/stable/install.sh` が 404 になる。そのあいだは「gasho-web has no Stable release at … yet: installing its latest (Beta) release in its place」と出し、Beta の `/web/install.sh` で入れる。Worker が出れば、何も変えずに Stable の gasho-web が入る
- チャネルを知る版の install.sh だけがこれをする。`stable.json` の hub が、この仕組みの入る前の版を指しているあいだは、`/hub/stable/install.sh` で入れても Beta で始まる（入れたあと、画面で Stable に切り替える）
