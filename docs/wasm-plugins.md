<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# wasm のプラグイン（プラグインの API 2）

プラグインの 2.x の部分（WebAssembly の component、WIT の package `gasho:plugin@2`。この gasho-hub が受けるのは API 2.2 まで）を、gasho-hub が受け付け、配り、画面と gasho-daemon のあいだで view の木と `ui-event` を運ぶ仕組みです（4rtofl/Gasho.Epic#1174・#1175、4rtofl/Gasho.Hub#334）。Beta 機能 `wasm-plugins` として足しました（今は gasho-hub に On/Off が無い。[compatibility.md](compatibility.md)）。

メッセージの形の正は Gasho.Daemon の `protocol/schema/protocol.ts` で（4rtofl/Gasho.Daemon#344）、gasho-hub の実装（`go/internal/plugins`・`go/internal/files`・`go/internal/relay/views.go`）と試験（`manifest_test.go`・`install_test.go`・`registry_test.go`・`files/plugins_test.go`・`relay/wasm_test.go`・`relay/wasm22_test.go`）は、それに合わせます。

## gasho-plugin.json の `wasm`

プラグインの動く部分は、`wasm` の欄にまとめた component だけです。1.x の部分（`web` の `web.js`、`daemon` の `daemon.js`）は、gasho-hub が受けて配るのをやめました（4rtofl/Gasho.Epic#1702、4rtofl/Gasho.Hub#408）。

```json
{
  "id": "word-meaning",
  "version": "1.1.0",
  "api": "1.21",
  "methods": { "meaning": { "kind": "read", "timeoutSeconds": 60 } },
  "wasm": {
    "api": "2.0",
    "daemon": "daemon.wasm",
    "app": "app.wasm",
    "permissions": ["process"],
    "commands": ["claude"],
    "contributes": {
      "answerSelection": [{ "id": "meaning", "label": "意味を調べる", "parts": ["app", "daemon"] }]
    }
  }
}
```

### 1.x の部分（`web`・`daemon`）が残っているもの

- `wasm.contributes` に項目が 1 つでもあるもの（画面を component で出すもの）は、`web` と `daemon` を読み飛ばし、component だけを動かします。ファイルがあるかも見ず、画面に伝える `manifest` にも入れません
- 項目が 1 つも無いもの（`wasm` の無いものと、daemon の component だけのものを含む）は「古い作り」です（`plugins.ErrOldMake`）
  - 新しく入れることは断ります：「このプラグインは古い作り（web.js・daemon.js）なので、この Gasho では使えません。」
  - もう入っているものは、一覧に名前・バージョン・設定の値を残し、`PluginInfo.error` でわけを伝えます：「このプラグインは古い作り（web.js・daemon.js）なので、動かせません。新しいバージョンに更新してください。」。component があっても、gasho-daemon にも gasho-plugin-host にも渡しません。On/Off・設定・`shared`・`plugin-data` には触らないので、新しいバージョンに更新すると、前の値のまま動きます
- `web` も `daemon` も無い `api` 1.x のプラグイン（テーマだけ・component だけ）は、今までどおり動きます

### 最上位の `api` に `2.N` を書く

1.x の部分を持たないプラグインは、最上位の `api` に `2.N` を書けます（4rtofl/Gasho.Hub#403）。画面を移し終えたプラグインを `"api": "2.2"` で出すと、2.2 を知らない Gasho には入らず、前のバージョンが動き続けます。

- 受けるのは、`wasm.api` と同じく 2.2 までです。`web` と `daemon` は書けません。`wasm` があれば、`wasm.api` と同じ値にします。`theme` だけのプラグインも書けます
- `permissions`・`methods`・`settings` は、1.x のときと同じです
- working server で動くか（`old`）は、`plugin.status` の `api` でなく `wasmApi` で見分けます

gasho-hub が確かめること（`plugins.CheckManifest`）：

- `wasm.api` は `2.0` の形で、この gasho-hub が受ける 2.2 まで（`plugins.WasmAPI`）。2.3 以上と 3.x は断ります。入っているプラグインの新しいバージョンを断ったときは、入っているバージョンが動き続けます
- `daemon`・`hub`・`app` のどれか 1 つ以上があり、どれもプラグインのフォルダーの中のファイルを指し、そのファイルがあること
- `wasm.permissions` は、`process` と、API 2.1 からの `github.read`（GitHub を読む）・`github.write`（GitHub に書き込む）・`files.read`（リポジトリのファイルを読む）・`session.read`（セッションの会話を読む）・`session.ask`（セッションの写しに質問する）だけ（4rtofl/Gasho.Epic#1673）。2.1 からの 5 つは `wasm.api` が `2.1` 以上のときだけで、`2.0` のプラグインに書いてあれば、2.1 以上にするよう言って断ります。1.x の権限（`session.input` など）は今までどおり `permissions` に書きます。`process` と 2.1 からの 5 つは、`permissions` には書けません（`wasm` を知らない gasho-hub が知らない権限で断らないように）
- `wasm.commands` は、`wasm.permissions` に `process` があるときだけ。コマンドの名前（英数字と `.`・`_`・`+`・`-`、64 文字まで、32 個まで）で、パスや引数は書けません
- `wasm.contributes` は、場所ごとの項目の並びのオブジェクト（JSON で 64KB まで）。各項目に `id`（英小文字・数字・`-` の 1〜64 文字）があり、同じ場所の中で重なりません。`parts` があれば、`app`・`daemon`・`hub` から 1 つ以上で、そのプラグインがその part の component を持つこと。ほかの中身は、書いたまま残します
- `wasm.contributes` のうち、API 2.2 で足したものは、`wasm.api` が 2.2 以上のときだけ書けます。2.1 までのプラグインにあれば「wasm.contributes.sessionPanel の a の order は、プラグインの API 2.2 からです。wasm.api を 2.2 以上にしてください。」の形で断ります。値の形は見ません（画面が、違う形の値を無いものとして扱う）。どの API にも無い名前は、今までどおり書いたまま画面に渡します
  - 場所 `sessionHeader`（会話の上のヘッダー）・`worktreeTabs`（worktree のタブの行）。書ける項目は 1 つだけで、`wasm.daemon` が要ります
  - `sessionPanel` の項目の `order`・`title`・`when`・`agents`（`["claude","codex"]` のように書くと、そのエージェントのセッションにだけボタンを出す）・`opens`、`page` の項目の `layout`、`homeTile` の項目の `after`・`size`・`tall`
- `web`・`daemon`・`theme` が無くても、`wasm` があればプラグインです。`methods` は、`daemon` か `wasm.daemon`・`wasm.hub` があるときに書けます

## component を覚えて配る

- gasho-hub はプラグインのフォルダーを読むとき（カタログから入れるとき、`plugin add`、開発中のリンク）に、`wasm` の欄の component のファイルの SHA-256 と大きさを覚えます（`plugins.Revision.Components`）
- 配る口：`GET /plugins/<id>/components/<sha256>`（`sha256` は 64 桁の小文字の hex）
  - gasho-daemon は `Authorization: Bearer <machine id>.<token>`（hello と同じ id と token）で取ります。画面（ブラウザー・Gasho.GPUI）は、`/plugins/` のほかのファイルと同じく cookie で取ります
  - 200：`Content-Type: application/wasm`、`Cache-Control: private, max-age=31536000, immutable`。gzip にはしません（受けた側が SHA-256 をそのまま確かめるため）
  - 401：認証が無い・違う。404：そのプラグインに、その SHA-256 の component が無い（ほかのプラグインのもの、覚えていないもの）
  - 前の版の component も、その版の写し（キャッシュ。5 つの版まで）が残るあいだは取れます
- gasho-daemon の token で取れるのは component だけで、前に web の部分のファイルがあった所（`/plugins/<id>/<hash>/<file>`）は、今までどおり 401 です。登録したブラウザーには 404 を返します（[compatibility.md](compatibility.md) の「消した口」）

## gasho-daemon に伝えること（`plugins`）

版が 1.110.0 からの gasho-daemon（component を動かせる版）にだけ、`wasm.daemon` のあるプラグインを伝えます。`DaemonPluginEntry` には、`id`・`hash`・`run`・`settings`・`sessionStop` のほかに次を載せます。それより古い gasho-daemon には、空の `plugins` を送ります。

- `wasm`（`DaemonPluginWasm`）：`api`、`components`（`part`・`sha256`・`size`）、`permissions`（`permissions` と `wasm.permissions` を合わせた全部）、`commands`
- `shared`：プラグインが Gasho サーバーに置く JSON の値（`PluginInfo.shared` と同じ）。画面の `plugin.shared` か component の `plugin.shared.set` で変わると、`plugins` を送り直します
- `wasm.api` がその gasho-daemon の `wasmApi` より新しいプラグインも、ほかと同じに入れます。`permissions` に知らない名前があっても、gasho-daemon は読み飛ばします（`wasm` を読む 1.114.0 からのどの版も、知らない文字列の値を `Unrecognized` として読む）
- 有効か無効かが変わると（On/Off、チャネル、gasho-daemon のつなぎ直し）、`plugins` を送り直します
- 前の gasho-daemon が送る `plugin.code.get`（`daemon.js` を求める）と `plugin.event` は、読み飛ばします（[compatibility.md](compatibility.md) の「消した口」）

`{ type: "machine.name", name }` で、その working server の Gasho での名前も伝えます（API 2.2 の `host.machine` の `name`）。gasho-daemon が知っているのはホスト名だけで、画面で付けた名前と違うことがあるためです。つながったとき（`plugins` より先）と、名前を変えたときに、その working server の gasho-daemon にだけ送ります。版では分けません。知らない gasho-daemon は、知らない種類のメッセージとして読み飛ばします。

component の `shared` の書き込み（gasho-daemon → gasho-hub）：`{ type: "plugin.shared.set", requestId, plugin, key, value }`。画面の `plugin.shared` と同じ上限（キー 100 文字、値 64KB、全部で 256KB）で確かめ、答えは `{ type: "plugin.shared.result", requestId, error? }` です。hub.db に書き込めないときは、値を変えず、`error` に「プラグインの共有の値を保存できませんでした（hub.db に書き込めません：<hub.db のエラー>）。」を入れて答えます。

## 画面に伝えること

- `PluginInfo.manifest.wasm`：`gasho-plugin.json` の `wasm` の欄（入れたあとの確かめに出す権限と `commands` もここ）
- `PluginInfo.components`：component（`part`・`sha256`・`size`）。app の part を動かすアプリ（Gasho.GPUI）が取ります
- `PluginInfo.daemon[machine].state`：プラグインの `wasm.api` を、その gasho-daemon の `wasmApi` が受けないときは `old`（画面は gasho-daemon が古いと言う）。view を頼まれたときも、gasho-daemon を更新するよう言って断ります
- `PluginInfo.daemon[machine].wasm`：その working server で動いているのが component のとき `true`（`plugin.status` の `sha256`）
- `ServerInfo.wasmApi`：この gasho-hub が中継できるプラグインの API（`"2.2"`）。無い gasho-hub は 2.1 まで。画面は、2.2 以上のときだけ、`view` に API 2.2 の項目（下の「古い相手に送らないもの」）を書きます
- `MachineInfo.wasmApi`：その gasho-daemon が動かす component の API（`plugin.status` の `wasmApi`）
- カタログの項目（`CatalogPlugin.wasm`）：`api`・`permissions`・`commands`。入れる前の確かめに出します

## view の木と `ui-event`

画面 → gasho-hub → gasho-daemon。gasho-hub は、プラグインが有効で `wasm.daemon` を持ち、working server がつながっていて、その gasho-daemon の `wasmApi` がプラグインの `wasm.api` を受けるときだけ送ります。そうでなければ、答えの `error` で理由を返します。

画面が Gasho.Web か Gasho.GPUI かは見分けず、どちらにも同じ条件で運びます（4rtofl/Gasho.Hub#341）。view を知らない画面は `plugin.view.*` を送らないので、画面の名乗り（`features` など）は見ません。Gasho.GPUI が view を使うかどうかは、Gasho.GPUI の中で決めます。

| type | フィールド（画面から） | gasho-daemon に送るもの | 答え |
|---|---|---|---|
| `plugin.view.render` | `requestId`・`plugin`・`machine`・`instance`（100 文字まで）・`view`（64KB まで） | `instance` を gasho-hub の ID にしたもの | `plugin.view.tree` |
| `plugin.view.contributions` | `requestId`・`plugin`・`machine`・`place`・`sessionId?`・`worktree?`・`app`（全体で 64KB まで） | `machine` を除いたもの | `plugin.view.tree` |
| `plugin.view.event` | `requestId`・`plugin`・`machine`・`instance?` か `place?`（＋`sessionId?`・`worktree?`）・`event`（256KB まで） | `instance` を gasho-hub の ID にしたもの | `plugin.view.result` |
| `plugin.view.close` | `plugin`・`machine`・`instance` | `instance` を gasho-hub の ID にしたもの | なし |

- `instance` は画面が決める view の ID です。gasho-hub は、機器（登録した画面）・working server・プラグイン・`instance` の組ごとに、自分の ID（UUID）を作って gasho-daemon に送ります。別の機器が同じ `instance` を使っても、gasho-daemon には別の view です。同じ機器の画面どうしは、同じ `instance` を使いません（Gasho.Web は時刻と乱数、Gasho.GPUI は pid と連番で作る）。1 つの画面で開ける view は 200 まで
- `plugin.view.render` は「無ければ作って描く」です。gasho-daemon がつなぎ直すと、その working server の view を開いている画面に `plugin.view.invalidate` を送り、描き直させます
- 動き直した部分は、前に描いた view を持っていません。`plugin.status` で、部分が `running` でない状態から `running` になったとき（落ちて動き直した、gasho-daemon がつなぎ直したあとに動き出した）と、`running` のまま `sha256` が変わったときは、その部分の view を開いている画面にだけ `plugin.view.invalidate` を送ります。daemon の part は working server ごとに、hub の part は Gasho サーバーの 1 つを見ます（4rtofl/Gasho.Hub#390）。知らせても描けなかった view には、描けるまで、同じ版の部分についてもう一度は送りません（部分が動いていないあいだに頼んで断られたときは送る）。描くたびに部分が落ちる view が、部分を 10 分に 5 回落として止めたままにしないためです
- この 2 つ（つなぎ直したときと、部分が動き直したか新しいバージョンに替わったとき）の `plugin.view.invalidate` には、`anew: true` を付けます。次の `plugin.view.render` で view が作り直されるので、画面は、見せている値を伝え直します。部分が自分で頼んだ描き直しには付けません。`anew` を知らない画面は、読み飛ばして描き直します
- 部分が動いていないために断った `plugin.view.render`・`plugin.view.contributions` は、画面の接続ごと・部分ごとに覚えておき、その部分が動いたら、その接続にだけ `plugin.view.refresh` を 1 度送ります（`plugins` で動いたことを伝えたあと）。描いている途中で部分がいなくなり、`error` で答えたものも同じです。状態の変化をまとめて受け取る画面は、部分が止まって動き直したことに気づかず、断られたままになるためです。gasho-hub を起動し直した直後は、gasho-daemon の状態が届く前に画面が頼むので、よく起きます。知らせたあとに部分が描けずに `error` を返した画面には、何か描けるまで、同じ版の部分についてもう一度は送りません（上の `plugin.view.invalidate` と同じわけ）。接続が切れたら忘れます
- 画面とのつながりが切れても、その画面の view は 5 分のあいだ残します（4rtofl/Gasho.Hub#402）。スマホの画面を消して戻ったときに、開いていたダイアログや選びかけのものが消えないようにするためです
  - 同じ機器の画面が、同じ `instance` で `plugin.view.render` を送ると、同じ view のまま続きます。続けられるのは、`view` の `slot`・`id`・`sessionId`・`worktree` も前と同じときだけです。違えば、前の view を閉じて新しく作ります。比べるのは、最後の描き直しの値です。`/clear` でセッションの id が変わっても、同じ接続から同じ `instance` で描き直せば同じ view のまま続き、そのあとは新しい id の view として扱います（操作の記録の `sessionId` も）
  - 前の接続が切れたことに、gasho-hub がまだ気づいていなくても（気づくのは ping で、1 分ほどかかることがある）、後から描き直しを頼んだ接続に引き継ぎます。引き継いだあとに前の接続から届いた `plugin.view.event` は誤りにし、`plugin.view.close` は効かせません
  - gasho-daemon と gasho-plugin-host には、切れたことも戻ったことも伝えません（次の `app.visible` のほかは）。画面がいないあいだに来た `plugin.view.invalidate` と `plugin.view.screen` は捨てます（戻った画面は、必ず描き直しを頼む）
  - 切れて 10 秒たっても画面が戻らない view は、最後に送った `view` に `app.visible: false` を付けた `plugin.view.render` を 1 度送り、答えは捨てます。間隔で読み直す view が、閉じた画面のために読み続けないようにするためです。戻った画面が描き直しを頼むと、もとの見え方に戻ります。送るのは、`wasm.api` が 2.2 以上のプラグインの view で、相手の gasho-daemon か gasho-plugin-host も 2.2 以上のときだけです。画面がもう `visible: false` と伝えているときと、部分が動き直してその view を持っていないときは送りません
  - 5 分たつか、戻った画面が `plugin.view.close` を送ると閉じ、`plugin.view.close` を送ります。残すのは 1 つの機器で 200 までで、超えたら先に残したものから閉じます。機器の登録を外したときは、すぐに閉じます
- 待つ時間：render と contributions は 15 秒、event は 63 秒（どちらも gasho-daemon が自分で打ち切る時間より長い）。過ぎたら `error` で答えます。gasho-daemon が切れたら、待っている要求は `error` で答えます。`plugin.view.event` は、もう動いたかもしれないので、`error` で結果が分からないことを伝えます（「working server との接続が切れたので、結果が分かりません。」。gasho-plugin-host が止まったときは「プラグインが止まったので、結果が分かりません。」）

gasho-daemon → gasho-hub → 画面：

| type | フィールド（gasho-daemon から） | 画面に送るもの |
|---|---|---|
| `plugin.view.tree` | `requestId`・`revision?`・`tree?`・`error?` | 頼んだ画面に、`requestId` を画面のものにして。`tree` は中を読まず、届いた JSON のまま送る。4MiB を超えたら `error` |
| `plugin.view.result` | `requestId`・`screen?`・`error?` | 頼んだ画面に。`screen` は 256KB まで |
| `plugin.view.invalidate` | `plugin`・`instance`（gasho-hub の ID） | その view を開いた画面にだけ、`{ plugin, machine, instance }`（画面の `instance`）。部分が view を持たなくなったために gasho-hub が送るものには `anew: true` も付ける（上） |
| `plugin.view.screen`（API 2.2） | `plugin`・`instance`（gasho-hub の ID）・`actions` | 操作に答えたあとの、画面への頼み。その view を開いている画面にだけ、`{ plugin, machine, instance, actions }`（画面の `instance`）。256KB か 100 個を超えるもの、知らない view・ほかのプラグインの view のものは捨てる |
| `plugin.view.refresh` | `plugin` | すべての画面に、`{ plugin, machine }`（断った画面にだけ gasho-hub が送ることもある。上） |

古い相手に送らないもの：gasho-daemon と gasho-plugin-host は、知らない項目のあるメッセージを丸ごと捨てます。そのため、API 2.2 で画面が書くようになった `app.utcOffset`・`app.visible`・`app.kept` と `view.drafts` は、`wasmApi` が 2.1 までの gasho-daemon と、`hello` の `api` が 2.1 までの gasho-plugin-host に送るときに外します（`plugin.view.render` と `plugin.view.contributions`）。

木と WIT の値の JSON は jco の JS の形（variant は `{ tag, val }`）です。gasho-hub は中を読まないので、形は確かめません（gasho-daemon が、番号が前を指すか・1 つの node が 2 か所に入らないか・10000 node と 4MiB までかを確かめてから送ります）。

### 操作の記録（`plugin.operation`、API 2.2）

画面の操作（`plugin.view.event`）から daemon の part が GitHub に書き込んだときと、daemon の part がセッションを起動・送信・削除したときや worktree を消したときに、gasho-daemon が `{ type: "plugin.operation", plugin, summary, requestId? }` を送ります（「write」のメソッドの呼び出しは、今までどおり gasho-hub が自分で記録する。その中から部分が文を付けて書き込んだときも、`plugin.operation` が届く）。gasho-hub は、操作の記録に `Gasho:plugin.call` として `Hello：gh issue edit 17 (by <機器> via hello)` の形で 1 行書きます（`relay/operations.go`）。

- `requestId` は、元になった `plugin.view.event` か `plugin.request` のものです。だれの頼みかは、送ってから 10 分のあいだ覚えておくので、答えたあとや画面が閉じたあとに届いても、機器が分かります。hub の part の `daemons.call` なら `by hub` です
- 知らない `requestId`、ほかの working server やほかのプラグインの `requestId`、無いときは、機器なし（`(via hello)`）で書きます
- `summary` は、改行と続く空白を 1 つの空白にし、300 文字までにします。空なら書きません

### プラグインが見せる画像（`/plugin-assets/`、API 2.2）

木の画像の `gasho-asset:<working server の id>/<SHA-256>` を、画面は `GET /plugin-assets/<working server の id>/<プラグインの id>/<SHA-256>` で読みます（`media/assets.go`）。

- 登録した画面だけが読めます（ほかは 401）。確かめと、許した origin の画面への渡し方（CORS）は `/media/` と同じです
- gasho-hub は `{ type: "plugin.asset.get", requestId, plugin, name, offset, length }` で gasho-daemon に頼み、`{ type: "plugin.asset", requestId, media?, error?, notFound? }` で受けます。1 回に 1MiB までで、読めた分から画面に送ります
- 出すのは PNG・JPEG・GIF・WebP だけです。gasho-daemon の言う型と、中身の頭のバイトの両方で確かめます。ほかの型・名前の形でないもの・無い画像は 404 です
- `Cache-Control: private, max-age=31536000, immutable` と `X-Content-Type-Options: nosniff` を付けます。名前が中身の SHA-256 なので、同じ URL の中身は変わりません
- 次のときは gasho-daemon に送らずに断ります：プラグインが無い（404）・無効（403）、working server がオフラインか `wasmApi` が 2.1 まで（503）

## hub の part（gasho-plugin-host）

`wasm.hub` のあるプラグインの hub の part（world `gasho:plugin/hub-plugin`）は、gasho-hub が子のプロセスにした gasho-plugin-host（Gasho.Daemon の `plugin-host/`、4rtofl/Gasho.Daemon#362）で動きます（4rtofl/Gasho.Epic#1176、4rtofl/Gasho.Hub#335）。実装は `go/internal/pluginhost`（プロセス）と `go/internal/relay/hubparts.go`（中継）、試験は `relay/hubparts_test.go` です。メッセージの形の正は Gasho.Daemon の `protocol/schema/protocol.ts` の `HubToPluginHost`・`PluginHostToHub` で、決まりは Gasho.Daemon の `docs/plugin-host.md` にあります。

- 動かすのは、hub.wasm を持つ有効なプラグインがあるときだけです（画面や gasho-daemon の版には依らない）。最後の 1 つを無効にする・消すと、各 part に `plugin.stop` を送り、受けた呼び出しの答えを待って（130 秒まで）socket を閉じます
- 起動：`gasho-plugin-host --cache-dir <folder>`。socket は fd 3（Unix の socketpair）、stderr の行は gasho-hub の log に出します。gasho-plugin-host は gasho-hub の隣のもの（`GASHO_PLUGIN_HOST` で替えられる）、キャッシュは `GASHO_PLUGIN_HOST_CACHE`（既定 `~/.cache/gasho/hub-plugin-host`）、part のデータは `GASHO_PLUGIN_DATA/<plugin>`（既定 `~/.local/share/gasho/hub-plugin-data/<plugin>`）です
- `hello` を受けたら、`daemons` を送ってから、part ごとに `plugin.start`（`path` は component のキャッシュのファイル、`settings` は scope `hub` の値、`shared` は共有の値）を送ります。そのあとは、版か component が変われば `plugin.start`、設定が変われば `plugin.settings`、共有の値が変われば鍵ごとに `plugin.shared`（消えたら `value` 無し）です
- API 2.2 以上の gasho-plugin-host（`hello` の `api`）には、`plugin.start` に `permissions`（`permissions` と `wasm.permissions` を合わせたもの。`DaemonPluginWasm.permissions` と同じ）も載せます。画面への頼みの権限（`terminal`・`session.input`）を、gasho-plugin-host が確かめるためです
- `plugin.status`（毎回、全部）を `PluginInfo.hub`（`state`・`error`）にして画面に配ります。gasho-hub が hub の part を動かしていないプラグインには `hub` がありません
- 落ちたら（gasho-hub が閉じたのでなく終わったら）、受けた呼び出しと view の要求を `error` で返し、1 秒あけて起動し直します。起動してから 1 分たたずに落ちるたびに間を倍にし、60 秒までです。起動し直して `hello` を受けたら、hub の part の view を開いている画面に `plugin.view.invalidate` を送ります
- 生きたまま答えなくなったものも、止めて（SIGKILL）同じように起動し直します。protocol に ping は無いので、起動して 30 秒のうちに `hello` を言わないとき、またはメソッドの呼び出しに gasho-hub の時間切れ（`timeoutMs` と 3 秒）までに答えないときに、答えなくなったと見ます。gasho-plugin-host は、part の呼び出しが `timeoutMs` を超えたら自分で答えるので（Gasho.Daemon の `docs/plugin-host.md`）、それより後まで答えが無いのは、gasho-plugin-host 自身が止まっているときです
- `daemons`：working server（`id`・`name`・`online`・そこで動いている daemon の part の版 `plugins`）、すべての working server のセッション（最後に使った順）、worktree（Gasho.Web の `SessionListContext.worktrees` と同じ集め方：管理された、チャットでないセッションの worktree を最後に使った順に、次に各 working server の登録したリポジトリの worktree）。変わったら、250 ms まとめて送ります
  - API 2.2 以上の gasho-plugin-host には、working server の `agents`（`id`・`status`・`canLaunch`・`operations`・`models`。`claude` の `models` は `AgentInfo` に無いので、`MachineInfo.models` の `default` 以外の id と名前を入れ、`efforts` は `MachineInfo.modelCatalog` にあるモデルにだけ入れる）と `profiles`、セッションの `title`・`startedAt`・`lastActivityAt`・`pendingInputs`・`background`（裏で動くものの数）・`awaiting`（`SessionAwaiting.for` の文）・`previousSessionIds`・`model` も載せます。2.1 までのものには、今までと同じものを送ります
  - `lastActivityAt`（と、それで決まる並び）だけが変わったときは、前に送ってから 10 秒たつまで待ちます。エージェントが動いているあいだは絶えず変わり、そのたびに hub の part の画面が描き直されるためです。ほかの項目が変わったときは 250 ms で送り、そのときの `lastActivityAt` も載せます

画面 → gasho-hub → gasho-plugin-host：

- `machine` の無い `plugin.request` は hub の part のメソッドです（`caller: "app"`、`timeoutMs` は `methods` の `timeoutSeconds`、`write` の処理は操作の記録に残す）。`sessionId` があれば、そのセッションの working server を `machine` に添えます
- `machine` の無い `plugin.view.render`・`contributions`・`event`・`close` は hub の part の view です。`sessionId`・`worktree` があれば、それのある working server を `machine` に添えます（同じ path の worktree が 2 台にあれば添えない）
- 画面は見分けません（gasho-daemon が 0 台でもよい。view を知らない古い画面は送らない）。プラグインが無い・無効・hub の part が無い・その part が running でなければ `error` で答えます
- gasho-plugin-host の `plugin.view.invalidate` は開いた画面に、`plugin.view.refresh` はすべての画面に、`machine` 無しで送ります

hub の part と daemon の part：

- hub の part の `daemons.call` は、指した working server の gasho-daemon に `plugin.request`（`caller: "hub"`）として送り、答えを `daemons.result` で返します。無い・つながっていない・その daemon の part が動いていない working server は `error` です。動いていないときの `error` は、そのまま利用者に見せられるわけの文です（gasho-daemon が古い・動かしていない・まだ動いていない・動かせなかった。動かせなかったときは、gasho-daemon の言うわけを 500 文字まで付ける）。`capabilities` で `canTakePluginCaller`（`plugin.request` の `caller` を受け、part の call-context に渡す。gasho-hub は `MachineInfo` にも写す）を言わない gasho-daemon には送らず、「この working server の gasho-daemon は古いため、hub の part からは呼べません。」で返します。caller を知らない gasho-daemon は、呼び出しを app からのものとして動かしてしまうためです（版の数では決めない。[compatibility.md](compatibility.md)）。`summary`（API 2.2）があると、「write」のメソッドの操作の記録の文がそれになります（300 文字まで。無ければメソッドの名前）。`timeoutMs`（API 2.2）が `methods` の `timeoutSeconds` より短ければ、その時間で時間切れにします。長ければ `timeoutSeconds` までです
- daemon の part の `hub.call` は、gasho-daemon からの `plugin.hub.call`（`requestId`・`plugin`・`method`・`params?`）を、hub の part への `plugin.request`（`caller: "daemon"` と `machine`）にし、答えを `plugin.hub.result` で返します。gasho-hub は `hub.features` で `plugin.hub` を名乗ります（gasho-daemon は、名乗る gasho-hub にだけ送る）
- hub の part の `plugin.shared.set` は、画面の `plugin.shared` と同じ上限で確かめて保存し、`plugin.shared.result` で答えます（hub.db に書き込めないときは、daemon の part と同じ `error`）
- hub の part の `plugin.setting.set`（API 2.2。`requestId`・`plugin`・`key`・`value`）は、自分の設定（`wasm.settings`）を変えます。画面の `plugin.setting` と同じ確かめをして保存し、画面と hub の part に知らせてから、`plugin.setting.result`（`requestId`・`error?`）で答えます。操作の記録には、機器の代わりにプラグインの id を書きます（`Rewind：件数 = 50 (by rewind)`）。無い設定・scope が `hub` でない設定・型に合わない値は、わけを `error` に入れて断ります

設定：`wasm.settings` は、hub の part の設定です。形は `settings` と同じで、scope は `hub` だけ、名前はトップの `settings` と重ならないこと（`wasm.hub` の無いプラグインには書けない）。値は `PluginInfo.values` に載り、画面の `plugin.setting` で保存します。hub の part の `hub-host.settings` に渡るのは scope `hub` の値だけです。gasho-daemon に送る `plugins` の `settings` には、今までどおり scope `server` の値だけを載せ、scope `hub` の値は載せません。

リリース：gasho-plugin-host は、gasho-hub の tarball（darwin-arm64・linux-x64）に gasho-hub と並んで入ります（README の「リリース」）。
