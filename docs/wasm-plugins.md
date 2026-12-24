<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# wasm のプラグイン（プラグインの API 2）

プラグインの 2.x の部分（WebAssembly の component、WIT の package `gasho:plugin@2`。この gasho-hub が受けるのは API 2.1 まで）を、gasho-hub が受け付け、配り、画面と gasho-daemon のあいだで view の木と `ui-event` を運ぶ仕組みです（4rtofl/Gasho.Epic#1174・#1175、4rtofl/Gasho.Hub#334）。Beta 機能 `wasm-plugins` として足しました（今は gasho-hub に On/Off が無い。[compatibility.md](compatibility.md)）。

メッセージの形の正は Gasho.Daemon の `protocol/schema/protocol.ts` で（4rtofl/Gasho.Daemon#344）、gasho-hub の実装（`go/internal/plugins`・`go/internal/files`・`go/internal/relay/views.go`）と試験（`manifest_test.go`・`install_test.go`・`registry_test.go`・`files/plugins_test.go`・`relay/wasm_test.go`）は、それに合わせます。

## gasho-plugin.json の `wasm`

移す間は、1 つのプラグインに 1.x の部分（`web`・`daemon`）と 2.x の部分（`wasm`）を両方入れます。`api` は 1.x のままにし、2.x の部分は `wasm` の欄にまとめます。`wasm` の欄を知らない gasho-hub・gasho-daemon・画面は、それを読まずに今と同じに動きます。

```json
{
  "id": "word-meaning",
  "version": "1.1.0",
  "api": "1.21",
  "web": { "js": "web.js", "css": "web.css" },
  "daemon": { "js": "daemon.js" },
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

gasho-hub が確かめること（`plugins.CheckManifest`）：

- `wasm.api` は `2.0` の形で、この gasho-hub が受ける 2.1 まで（`plugins.WasmAPI`）。2.2 以上と 3.x は断ります
- `daemon`・`hub`・`app` のどれか 1 つ以上があり、どれもプラグインのフォルダーの中のファイルを指し、そのファイルがあること
- `wasm.permissions` は、`process` と、API 2.1 からの `github.read`（GitHub を読む）・`github.write`（GitHub に書き込む）・`files.read`（リポジトリのファイルを読む）・`session.read`（セッションの会話を読む）・`session.ask`（セッションの写しに質問する）だけ（4rtofl/Gasho.Epic#1673）。2.1 からの 5 つは `wasm.api` が `2.1` 以上のときだけで、`2.0` のプラグインに書いてあれば、2.1 以上にするよう言って断ります。1.x の権限（`session.input` など）は今までどおり `permissions` に書きます。`process` と 2.1 からの 5 つは、`permissions` には書けません（`wasm` を知らない gasho-hub が知らない権限で断らないように）
- `wasm.commands` は、`wasm.permissions` に `process` があるときだけ。コマンドの名前（英数字と `.`・`_`・`+`・`-`、64 文字まで、32 個まで）で、パスや引数は書けません
- `wasm.contributes` は、場所ごとの項目の並びのオブジェクト（JSON で 64KB まで）。各項目に `id`（英小文字・数字・`-` の 1〜64 文字）があり、同じ場所の中で重なりません。`parts` があれば、`app`・`daemon`・`hub` から 1 つ以上で、そのプラグインがその part の component を持つこと。ほかの中身は、書いたまま残します
- `web`・`daemon`・`theme` が無くても、`wasm` があればプラグインです。`methods` は、`daemon` か `wasm.daemon`・`wasm.hub` があるときに書けます

## component を覚えて配る

- gasho-hub はプラグインのフォルダーを読むとき（カタログから入れるとき、`plugin add`、開発中のリンク）に、`wasm` の欄の component のファイルの SHA-256 と大きさを覚えます（`plugins.Revision.Components`）
- 配る口：`GET /plugins/<id>/components/<sha256>`（`sha256` は 64 桁の小文字の hex）
  - gasho-daemon は `Authorization: Bearer <machine id>.<token>`（hello と同じ id と token）で取ります。画面（ブラウザー・Gasho.GPUI）は、`/plugins/` のほかのファイルと同じく cookie で取ります
  - 200：`Content-Type: application/wasm`、`Cache-Control: private, max-age=31536000, immutable`。gzip にはしません（受けた側が SHA-256 をそのまま確かめるため）
  - 401：認証が無い・違う。404：そのプラグインに、その SHA-256 の component が無い（ほかのプラグインのもの、覚えていないもの）
  - 前の版の component も、その版の写し（キャッシュ。5 つの版まで）が残るあいだは取れます
- gasho-daemon の token で取れるのは component だけで、web の部分のファイル（`/plugins/<id>/<hash>/<file>`）は今までどおりブラウザーだけです

## gasho-daemon に伝えること（`plugins`）

版が 1.110.0 からの gasho-daemon（component を動かせる版）にだけ、`DaemonPluginEntry` に次を載せます。それより古い gasho-daemon には、今までどおり 1.x の部分（`id`・`hash`・`run`・`settings`・`sessionStop`）だけを伝えます。

- `wasm`（`DaemonPluginWasm`）：`api`、`components`（`part`・`sha256`・`size`）、`permissions`（`permissions` と `wasm.permissions` を合わせた全部）、`commands`
- `shared`：プラグインが Gasho サーバーに置く JSON の値（`PluginInfo.shared` と同じ）。画面の `plugin.shared` か component の `plugin.shared.set` で変わると、`plugins` を送り直します
- `daemon.js` の無い、2.x の部分だけのプラグインも入れます
- `wasm.api` がその gasho-daemon の `wasmApi` より新しいプラグインも、ほかと同じに入れます。`permissions` に知らない名前があっても、gasho-daemon は読み飛ばします（`wasm` を読む 1.114.0 からのどの版も、知らない文字列の値を `Unrecognized` として読む）。gasho-daemon は、動かせない component の代わりに `daemon.js` を動かします
- 有効か無効かが変わると（On/Off、チャネル、gasho-daemon のつなぎ直し）、`plugins` を送り直します
- `daemon.js` は、今までどおり `plugin.code.get` で配ります

component の `shared` の書き込み（gasho-daemon → gasho-hub）：`{ type: "plugin.shared.set", requestId, plugin, key, value }`。画面の `plugin.shared` と同じ上限（キー 100 文字、値 64KB、全部で 256KB）で確かめ、答えは `{ type: "plugin.shared.result", requestId, error? }` です。hub.db に書き込めないときは、値を変えず、`error` に「プラグインの共有の値を保存できませんでした（hub.db に書き込めません：<hub.db のエラー>）。」を入れて答えます。

## 画面に伝えること

- `PluginInfo.manifest.wasm`：`gasho-plugin.json` の `wasm` の欄（入れたあとの確かめに出す権限と `commands` もここ）
- `PluginInfo.components`：component（`part`・`sha256`・`size`）。app の part を動かすアプリ（Gasho.GPUI）が取ります
- `PluginInfo.daemon[machine].state`：`daemon.js` の無いプラグインの `wasm.api` を、その gasho-daemon の `wasmApi` が受けないときは `old`（画面は gasho-daemon が古いと言う）。view を頼まれたときも、gasho-daemon を更新するよう言って断ります
- `PluginInfo.daemon[machine].wasm`：その working server で動いているのが component のとき `true`（`plugin.status` の `sha256`）
- `MachineInfo.wasmApi`：その gasho-daemon が動かす component の API（`plugin.status` の `wasmApi`）
- カタログの項目（`CatalogPlugin.wasm`）：`api`・`permissions`・`commands`。入れる前の確かめに出します

## view の木と `ui-event`

画面 → gasho-hub → gasho-daemon。gasho-hub は、プラグインが有効で `wasm.daemon` を持ち、working server がつながっていて、その gasho-daemon の `wasmApi` がプラグインの `wasm.api` を受けるときだけ送ります。そうでなければ、答えの `error` で理由を返します。

画面が Gasho.Web か Gasho.GPUI かは見分けず、どちらにも同じ条件で運びます（4rtofl/Gasho.Hub#341）。view を知らない画面は `plugin.view.*` を送らないので、画面の名乗り（`features` など）は見ません。Gasho.GPUI が view を使うかどうかは、Gasho.GPUI の中で決めます。

| type | フィールド（画面から） | gasho-daemon に送るもの | 答え |
|---|---|---|---|
| `plugin.view.render` | `requestId`・`plugin`・`machine`・`instance`（100 文字まで）・`view`（64KB まで） | `instance` を gasho-hub の ID にしたもの | `plugin.view.tree` |
| `plugin.view.contributions` | `requestId`・`plugin`・`machine`・`place`・`sessionId?`・`worktree?`・`app` | `machine` を除いたもの | `plugin.view.tree` |
| `plugin.view.event` | `requestId`・`plugin`・`machine`・`instance?` か `place?`（＋`sessionId?`・`worktree?`）・`event`（64KB まで） | `instance` を gasho-hub の ID にしたもの | `plugin.view.result` |
| `plugin.view.close` | `plugin`・`machine`・`instance` | `instance` を gasho-hub の ID にしたもの | なし |

- `instance` は画面が決める view の ID です。gasho-hub は、画面（WebSocket の接続）・working server・プラグイン・`instance` の組ごとに、自分の ID（UUID）を作って gasho-daemon に送ります。2 つの画面が同じ `instance` を使っても、gasho-daemon には別の view です。1 つの画面で開ける view は 200 まで
- `plugin.view.render` は「無ければ作って描く」です。gasho-daemon がつなぎ直すと、その working server の view を開いている画面に `plugin.view.invalidate` を送り、描き直させます
- 動き直した部分は、前に描いた view を持っていません。`plugin.status` で、部分が `running` でない状態から `running` になったとき（落ちて動き直した、gasho-daemon がつなぎ直したあとに動き出した）と、`running` のまま `sha256` が変わったときは、その部分の view を開いている画面にだけ `plugin.view.invalidate` を送ります。daemon の part は working server ごとに、hub の part は Gasho サーバーの 1 つを見ます（4rtofl/Gasho.Hub#390）。知らせても描けなかった view には、描けるまで、同じ版の部分についてもう一度は送りません（部分が動いていないあいだに頼んで断られたときは送る）。描くたびに部分が落ちる view が、部分を 10 分に 5 回落として止めたままにしないためです
- 画面が閉じると、その画面の view をすべて `plugin.view.close` で gasho-daemon に送ります
- 待つ時間：render と contributions は 15 秒、event は 63 秒（どちらも gasho-daemon が自分で打ち切る時間より長い）。過ぎたら `error` で答えます。gasho-daemon が切れたら、待っている要求は `error` で答えます

gasho-daemon → gasho-hub → 画面：

| type | フィールド（gasho-daemon から） | 画面に送るもの |
|---|---|---|
| `plugin.view.tree` | `requestId`・`revision?`・`tree?`・`error?` | 頼んだ画面に、`requestId` を画面のものにして。`tree` は中を読まず、届いた JSON のまま送る。1MiB を超えたら `error` |
| `plugin.view.result` | `requestId`・`screen?`・`error?` | 頼んだ画面に。`screen` は 256KB まで |
| `plugin.view.invalidate` | `plugin`・`instance`（gasho-hub の ID） | その view を開いた画面にだけ、`{ plugin, machine, instance }`（画面の `instance`） |
| `plugin.view.refresh` | `plugin` | すべての画面に、`{ plugin, machine }` |

木と WIT の値の JSON は jco の JS の形（variant は `{ tag, val }`）です。gasho-hub は中を読まないので、形は確かめません（gasho-daemon が、番号が前を指すか・1 つの node が 2 か所に入らないか・10000 node と 1MiB までかを確かめてから送ります）。

## hub の part（gasho-plugin-host）

`wasm.hub` のあるプラグインの hub の part（world `gasho:plugin/hub-plugin`）は、gasho-hub が子のプロセスにした gasho-plugin-host（Gasho.Daemon の `plugin-host/`、4rtofl/Gasho.Daemon#362）で動きます（4rtofl/Gasho.Epic#1176、4rtofl/Gasho.Hub#335）。実装は `go/internal/pluginhost`（プロセス）と `go/internal/relay/hubparts.go`（中継）、試験は `relay/hubparts_test.go` です。メッセージの形の正は Gasho.Daemon の `protocol/schema/protocol.ts` の `HubToPluginHost`・`PluginHostToHub` で、決まりは Gasho.Daemon の `docs/plugin-host.md` にあります。

- 動かすのは、hub.wasm を持つ有効なプラグインがあるときだけです（画面や gasho-daemon の版には依らない）。最後の 1 つを無効にする・消すと、各 part に `plugin.stop` を送り、受けた呼び出しの答えを待って（130 秒まで）socket を閉じます
- 起動：`gasho-plugin-host --cache-dir <folder>`。socket は fd 3（Unix の socketpair）、stderr の行は gasho-hub の log に出します。gasho-plugin-host は gasho-hub の隣のもの（`GASHO_PLUGIN_HOST` で替えられる）、キャッシュは `GASHO_PLUGIN_HOST_CACHE`（既定 `~/.cache/gasho/hub-plugin-host`）、part のデータは `GASHO_PLUGIN_DATA/<plugin>`（既定 `~/.local/share/gasho/hub-plugin-data/<plugin>`）です
- `hello` を受けたら、`daemons` を送ってから、part ごとに `plugin.start`（`path` は component のキャッシュのファイル、`settings` は scope `hub` の値、`shared` は共有の値）を送ります。そのあとは、版か component が変われば `plugin.start`、設定が変われば `plugin.settings`、共有の値が変われば鍵ごとに `plugin.shared`（消えたら `value` 無し）です
- `plugin.status`（毎回、全部）を `PluginInfo.hub`（`state`・`error`）にして画面に配ります。gasho-hub が hub の part を動かしていないプラグインには `hub` がありません
- 落ちたら（gasho-hub が閉じたのでなく終わったら）、受けた呼び出しと view の要求を `error` で返し、1 秒あけて起動し直します。起動してから 1 分たたずに落ちるたびに間を倍にし、60 秒までです。起動し直して `hello` を受けたら、hub の part の view を開いている画面に `plugin.view.invalidate` を送ります
- 生きたまま答えなくなったものも、止めて（SIGKILL）同じように起動し直します。protocol に ping は無いので、起動して 30 秒のうちに `hello` を言わないとき、またはメソッドの呼び出しに gasho-hub の時間切れ（`timeoutMs` と 3 秒）までに答えないときに、答えなくなったと見ます。gasho-plugin-host は、part の呼び出しが `timeoutMs` を超えたら自分で答えるので（Gasho.Daemon の `docs/plugin-host.md`）、それより後まで答えが無いのは、gasho-plugin-host 自身が止まっているときです
- `daemons`：working server（`id`・`name`・`online`・そこで動いている daemon の part の版 `plugins`）、すべての working server のセッション（最後に使った順）、worktree（Gasho.Web の `SessionListContext.worktrees` と同じ集め方：管理された、チャットでないセッションの worktree を最後に使った順に、次に各 working server の登録したリポジトリの worktree）。変わったら、250 ms まとめて送ります

画面 → gasho-hub → gasho-plugin-host：

- `machine` の無い `plugin.request` は hub の part のメソッドです（`caller: "app"`、`timeoutMs` は `methods` の `timeoutSeconds`、`write` の処理は操作の記録に残す）。`sessionId` があれば、そのセッションの working server を `machine` に添えます
- `machine` の無い `plugin.view.render`・`contributions`・`event`・`close` は hub の part の view です。`sessionId`・`worktree` があれば、それのある working server を `machine` に添えます（同じ path の worktree が 2 台にあれば添えない）
- 画面は見分けません（gasho-daemon が 0 台でもよい。view を知らない古い画面は送らない）。プラグインが無い・無効・hub の part が無い・その part が running でなければ `error` で答えます
- gasho-plugin-host の `plugin.view.invalidate` は開いた画面に、`plugin.view.refresh` はすべての画面に、`machine` 無しで送ります

hub の part と daemon の part：

- hub の part の `daemons.call` は、指した working server の gasho-daemon に `plugin.request`（`caller: "hub"`）として送り、答えを `daemons.result` で返します。無い・つながっていない・その daemon の part が動いていない working server は `error` です。`capabilities` で `canTakePluginCaller`（`plugin.request` の `caller` を受け、part の call-context に渡す。gasho-hub は `MachineInfo` にも写す）を言わない gasho-daemon には送らず、「この working server の gasho-daemon は古いため、hub の part からは呼べません。」で返します。caller を知らない gasho-daemon は、呼び出しを app からのものとして動かしてしまうためです（版の数では決めない。[compatibility.md](compatibility.md)）
- daemon の part の `hub.call` は、gasho-daemon からの `plugin.hub.call`（`requestId`・`plugin`・`method`・`params?`）を、hub の part への `plugin.request`（`caller: "daemon"` と `machine`）にし、答えを `plugin.hub.result` で返します。gasho-hub は `hub.features` で `plugin.hub` を名乗ります（gasho-daemon は、名乗る gasho-hub にだけ送る）
- hub の part の `plugin.shared.set` は、画面の `plugin.shared` と同じ上限で確かめて保存し、`plugin.shared.result` で答えます（hub.db に書き込めないときは、daemon の part と同じ `error`）

設定：`wasm.settings` は、hub の part の設定です。形は `settings` と同じで、scope は `hub` だけ、名前はトップの `settings` と重ならないこと（`wasm.hub` の無いプラグインには書けない）。値は `PluginInfo.values` に載り、画面の `plugin.setting` で保存します。hub の part の `hub-host.settings` に渡るのは scope `hub` の値だけです。gasho-daemon に送る `plugins` の `settings` には、今までどおり scope `server` の値だけを載せ、scope `hub` の値は載せません。

リリース：gasho-plugin-host は、gasho-hub の tarball（darwin-arm64・linux-x64）に gasho-hub と並んで入ります（README の「リリース」）。
