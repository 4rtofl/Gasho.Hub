# 動作の一致の試験で、わざと違うところ

gasho-hub（Laravel Go 版、`go/`）は、TypeScript 版と同じ振る舞いをめざします。ただし、次のところは、わざと違えています。
試験（`lib/scenario.ts` の `allowDifferences`）は、比べる前に、記録と gasho-hub の出したものの両方から、ここに書いたところを外します。

## Gasho サーバー自身の更新（ServerInfo の `update`）

ブラウザーに渡す ServerInfo（`snapshot` と `server` の `server`。`pluginApi` を持つもの）の `update` です。どう入れたかで答えが変わり、入れ方そのものが TypeScript 版と Laravel Go 版で違うので、比べません（`allowDifferences` が `update` を外します）。

- TypeScript 版は、npm の `@4rtofl/gasho-hub` を `npx`・`npm install -g`・`service install` で入れます。clone から動かしているときは「git pull して画面をビルドし直し（npm run web:build）……」、npx などで動かしているときは `npx @4rtofl/gasho-hub service install` を `command` に入れて答えます。
- Laravel Go 版は、`install.sh`（`gasho-hub install`）で `versions/<版>/` に入れたものだけを更新できます。clone から動かしているときは「git pull して go build し直し……」、常駐させずに動かしているときは `curl -fsSL https://gasho.4rtofl.org/hub/install.sh | sh` を `command` に入れて答えます。npx・`npm install -g` の形はありません。

試験の Gasho サーバーは、どちらも clone（Laravel Go 版は `go/bin/parity/gasho-hub`）から動かすので、`canUpdate: false` で、理由の文だけが違います。

`install.sh` で入れた形での更新（`canUpdate: true`・`installed`・`previous`・`progress`・`failed`・`rolledBack` と、`hub.update`）、試しの起動と戻し、TS 版からの切り替えは、この試験ではなく、`go/internal/selfupdate` の試験と CI の `scripts/check-install.sh`・`scripts/check-update.sh` で確かめます。`update.json`・`trial.json`・`rollback.json`・`last-error.json` の形は TypeScript 版と同じです。

## コマンドラインの使い方の表示（`usage:`）

コマンドを間違えたときに出す使い方の文です。試験は、使い方を出したことだけを比べます（`lib/scenario.ts` の `cli` が `<usage>` に置き換えます）。

- TypeScript 版は、どう起動したか（clone の `node apps/hub/src/cli.ts`、npx、`gasho-hub`）でコマンドの名前を変えます。
- Laravel Go 版は、いつも `gasho-hub` と書きます。`install`（install.sh が流す）があり、`service install` は入っている版の常駐の設定を書き直すだけです（TypeScript 版の `service install` は、npm からその版を入れるところからします）。

`service install`・`service print`・`service use <版>`・hub.env の場所は、両方が書きます。終了コードと、標準出力に出すものは、同じです。

## 最新版の調べ方（`latest`）

gasho-daemon と Gasho サーバーの最新版の調べ方です。

- TypeScript 版は、npm（`npm view`）に尋ねます。
- Laravel Go 版は、`gasho.4rtofl.org` の `/daemon/latest.json`・`/hub/latest.json` を読みます（Gasho.Hub#4）。読む先は `GASHO_DAEMON_RELEASES`・`GASHO_HUB_RELEASES` で変えられます。
- 試験（`scenarios/update.ts` の `update.test.ts:136`）は、両方を同じ偽物に尋ねさせます。読めなかった理由の文は、それぞれの言葉で書かれるので、`<look-up failed>` に置き換えて比べます。
- Laravel Go 版は、gasho-daemon の `latest.json` が 404 のとき「gasho-daemon の版は、まだ公開されていません。」と添えます。TypeScript 版には、この場合がありません。

## proxy の後ろの X-Forwarded-*

Laravel Go 版は、Laravel Go の kernel に X-Forwarded-* を読ませます（全部の proxy を信頼する。`go/internal/app/app.go` の `m.Proxies = []string{"*"}`）。そのため、TypeScript 版と次の 2 つが違います。

- `X-Forwarded-Host` があると、kernel が要求の Host をそれに替えます。`/api` の same-origin の確かめ（`Origin` と Host を比べる）は、替えたあとの Host と比べます。TypeScript 版は、いつも要求の `Host` と比べます。proxy が公開の名前を `X-Forwarded-Host` で渡すときは、こちらのほうが合います。直接つないだ人が付けても、自分の `Origin` と合わせられるだけで、ほかのサイトからの要求は通りません。`/ws/client` の `Origin` の確かめは Laravel Go の外にあり、TypeScript 版と同じく要求の `Host` と比べます。
- `X-Forwarded-Proto` の大文字小文字を見ません（`HTTPS` でも端末の cookie に `Secure` を付けます）。TypeScript 版は `https` のときだけ付けます。

登録のコードを間違えた回数は、TypeScript 版と同じく、つないできたソケットの相手のアドレスで数えます（`X-Forwarded-For` は見ません）。試験の場面は `X-Forwarded-*` を送らないので、場面の答えは変わりません。`allowDifferences` で外すものもありません。確かめは Go のテスト（`go/internal/app/pair_test.go`）でします。

## 読めない URL への答え

要求の行の URL が Go の `url.ParseRequestURI` で読めない要求（`GET /%E0%A4%A` のように、パスの `%` のあとに 16 進の 2 桁が無いもの）への答えです。読めない URL には、記録が何であっても、Laravel Go 版は 400 で答えます。

- Laravel Go 版は、Go の net/http が、gasho-hub のハンドラーより前に答えます。答えを差し替える口はありません。
- その答えは、状態が 400、Content-Type が `text/plain; charset=utf-8`、本文が `400 Bad Request` です。答えには `Connection: close` が付き、その接続は閉じられます。
- TypeScript 版は、ハンドラーが答えます。パスによって、400 の `bad request` のことも、404 の `not found`（`Cache-Control: no-store`）のこともあります。

試験（`lib/scenario.ts` の `unreadableByGo`・`asGoAnswers`・`allowDifferences`）は、Laravel Go 版を比べるときだけ、要求の行の URL が読めない要求を、要求の側だけで（パスで分けずに）選びます。その要求の答えは記録と比べず、Laravel Go 版の答えが、状態 400 で、ヘッダーが Content-Type `text/plain; charset=utf-8` だけであることを確かめます（本文は比べません）。TypeScript 版の check（`PARITY_IMPL=ts`）では、今までどおり記録と比べます。

URL として読めても、デコードすると UTF-8 にならないもの（`/%E0%A4` など）は、gasho-hub のハンドラーが TypeScript 版と同じく答えます。

## Web Push の購読の endpoint の読み方

`push.subscribe` の `endpoint` を確かめるときと、VAPID の `aud`（endpoint の origin）を作るときの、URL の読み方です。

- TypeScript 版は WHATWG URL（`new URL()`）で読みます。Laravel Go 版は Go の `net/url` で読み、scheme が `https`（大文字小文字は見ない）で host があるものを受け取ります。長さは TypeScript 版と同じく UTF-16 の単位で数えます。
- そのため、ブラウザーが送らない形のいくつかで、受け取るかどうかが違います。`https:x`・`https:/x`・`https:\\x` のように `//` の無いものを、TypeScript 版は `https://x/` と読んで受け取り、Laravel Go 版は host が無いとして断ります。
- VAPID の `aud` は、scheme と host を小文字にし、既定のポート（443）を外して作ります。host が Unicode のとき、TypeScript 版は punycode に直し、Laravel Go 版は直しません。push のサービスの host は ASCII です。

ブラウザーの `PushSubscription.endpoint` は WHATWG URL で書き直された形なので、本物の購読では答えは変わりません。試験の場面は今までどおりで、`allowDifferences` で外すものもありません。確かめは Go のテスト（`go/internal/push/send_test.go`）でします。

## 答えの `X-Request-Id`

Laravel Go 版の `/api/` の答えには、`X-Request-Id` のヘッダーが付きます。Laravel Go の kernel が、どの答えにも付けるものです（`go.laravel.com` v0.2.0 の `web/kernel.go`）。要求に `X-Request-Id` があり、ログに書いても崩れない形（1〜128 文字の英数字と `-_.:`）なら、その値をそのまま返します。無ければ、16 バイトの乱数を 16 進にしたものです。TypeScript 版は付けません。

外すには、`/api/` のすべての答えを包んでヘッダーを消す必要がありますが、付いていて困るものではないので、そのままにします。値は要求ごとに違い、gasho-hub の中のことは何も表しません。WebSocket の中継（`/ws/`）・画面のファイル・`/media/`・`/plugins/` は Laravel Go の外で答えるので、付きません。

試験は、記録するヘッダーを決めていて（`lib/scenario.ts` の `http`）、`X-Request-Id` はその中に無いので、場面の答えは変わりません。`allowDifferences` で外すものもありません。

## 別のオリジンの画面（CORS・Origin の確かめ）と `/api/health` の `protocol`

gasho-web が別のポートで配る画面を受け入れるため（Gasho.Hub#28、Gasho.Epic#4）、Laravel Go 版は、TypeScript 版と次のところが違います。

- `/api/health` は `protocol`（整数）も返します（`{"ok":true,"version":"…","protocol":1}`）。番号は `go/internal/version` の `Protocol` で、振り方は Gasho.Hub#1 で決め直すまでの仮の形です。TypeScript 版には無いので、試験（`lib/scenario.ts` の `allowDifferences`）は比べる前に `protocol` を外します。値は Go のテスト（`go/internal/serve/origins_test.go`）で確かめます。
- 許したオリジン（gasho-hub と同じホスト名で `GASHO_WEB_PORT` のポートのもの、`GASHO_HUB_ALLOW_ORIGINS` に書いたもの）のページには、`/api/`・`/plugins/`・`/media/` で CORS のヘッダー（credentials つき）を付けて答え、`/ws/client` と、`/api` の変更の same-origin の確かめ（`checkSameOrigin`）も通します。TypeScript 版は、自分のオリジンだけを通します。
- 許していないオリジンのページからの、Cookie つきの `/api/`・`/plugins/`・`/media/` の要求は 403 で断ります（`/api/` は `{"error":"cross-origin request"}`、`Origin` が読めなければ `{"error":"bad origin"}`）。TypeScript 版は、変更（`checkSameOrigin`）のほかは答えます（ブラウザーが、CORS のヘッダーの無い答えをページに読ませないだけ）。

試験の場面は、ほかのオリジンからは、Cookie つきの変更（`POST /api/pairing-codes`、Origin `http://evil.example`）だけを送ります。その答えは TypeScript 版と同じ 403 の `cross-origin request` なので、外すものはありません。

## 画面は gasho-web が配る

1.2.0 から、画面は gasho-web が配り（Gasho.Hub#29、Gasho.Epic#4）、Laravel Go 版は画面を同梱しません。TypeScript 版とは次のところが違います。

- 画面のファイル（`GASHO_WEB_DIST`）を配りません。`/api/`・`/ws/`・`/plugins/`・`/media/`・`/.well-known/` のほかのパスには、gasho-web（開いたホスト名の `GASHO_WEB_PORT`、既定 7740）へのリンクの小さな HTML を返します。転送はしません。拡張子のあるパス（前の画面が求めるファイル）は 404 の `not found` です。
- 画面のビルド（`build.json`）を見ないので、ServerInfo に `web` が無く、ビルドし直しても `server` を送りません。
- 既定のポートは 7742 です（TypeScript 版は 7740）。試験はどちらにも `GASHO_HUB_PORT` を渡すので、答えは変わりません。
- `pair` が出す登録の仕方は、ブラウザーは gasho-web（`http://<this server>:7740`）を開くこと、作業サーバーは `--server http://<this server>:7742` で登録することを言います。試験（`scenarios/cli.ts` の `PAIR_AS_TS`）は、その 2 行を TypeScript 版の言い方に直してから比べます。

画面を配ることを確かめる場面（`server.test.ts:190`、`cli.ts:100`）は、Laravel Go 版では比べずに飛ばします（`scenario` の `notInGo`）。記録はそのまま残します。Laravel Go 版の答えは Go のテスト（`go/internal/serve/serve_test.go`、`go/internal/files/moved_test.go`）で確かめます。

## gasho-daemon の入れ方の案内

全部の作業サーバーが Rust 版の gasho-daemon（1.x）に切り替わったので（Gasho.Daemon#9）、Laravel Go 版は、gasho-daemon を入れ直すように言うとき、npm ではなく install.sh を案内します（Gasho.Hub#39）。

- Gasho から更新できない gasho-daemon に添える `command` は、TypeScript 版の `npx @4rtofl/gasho-daemon@latest service install` に替えて `curl -fsSL https://gasho.4rtofl.org/daemon/install.sh | sh` です。古すぎて更新の答えの無い gasho-daemon への `daemon.update` の `error` も、このコマンドを言います。
- パッケージの名前が変わる前の版（0.21.1 まで）への `reason` は、npm の設定（`@4rtofl:registry=https://npm.pkg.github.com`）を足すことを言いません。install.sh は npm を使わないからです。
- `pair` が出す、作業サーバーの登録の仕方は、`npx @4rtofl/gasho-daemon register --server … --code <code>` に替えて `curl -fsSL https://gasho.4rtofl.org/daemon/install.sh | sh -s -- --server http://<this server>:7742 --code <code>` です。

試験は、Laravel Go 版を比べるときだけ、記録の TypeScript 版の 3 つの文を Laravel Go 版の文に置き換えてから比べます（`lib/scenario.ts` の `DAEMON_INSTALL_AS_GO`）。`pair` の行は、ほかの行と同じく `scenarios/cli.ts` の `PAIR_AS_TS` で TypeScript 版の言い方に直します。記録はそのまま残します。
