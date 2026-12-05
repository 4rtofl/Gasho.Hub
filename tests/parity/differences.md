# 動作の一致の試験で、わざと違うところ

Rust 版の gasho-hub は、TypeScript 版と同じ振る舞いをめざします。ただし、次のところは、わざと違えています。
試験（`lib/scenario.ts` の `allowDifferences`）は、比べる前に、記録と Rust 版の出したものの両方から、ここに書いたところを外します。

## Gasho サーバー自身の更新（ServerInfo の `update`）

ブラウザーに渡す ServerInfo（`snapshot` と `server` の `server`。`pluginApi` を持つもの）の `update` です。どう入れたかで答えが変わり、入れ方そのものが TypeScript 版と Rust 版で違うので、比べません（`allowDifferences` が `update` を外します）。

- TypeScript 版は、npm の `@4rtofl/gasho-hub` を `npx`・`npm install -g`・`service install` で入れます。clone から動かしているときは「git pull して画面をビルドし直し（npm run web:build）……」、npx などで動かしているときは `npx @4rtofl/gasho-hub service install` を `command` に入れて答えます。
- Rust 版は、`install.sh`（`gasho-hub install`）で `versions/<版>/` に入れたものだけを更新できます。clone から動かしているときは「git pull して cargo build し直し……」、常駐させずに動かしているときは `curl -fsSL https://gasho.4rtofl.org/hub/install.sh | sh` を `command` に入れて答えます。npx・`npm install -g` の形はありません。
- Laravel Go 版（`go/`、Gasho.Hub#13）は、Rust 版と同じ入れ方・同じ答えです。clone から動かしているときの理由の文だけが「git pull して go build し直し……」です。

試験の Gasho サーバーは、どちらも clone（Rust 版は `target/release/gasho-hub`）から動かすので、`canUpdate: false` で、理由の文だけが違います。

`install.sh` で入れた形での更新（`canUpdate: true`・`installed`・`previous`・`progress`・`failed`・`rolledBack` と、`hub.update`）、試しの起動と戻し、TS 版からの切り替えは、この試験ではなく、`src/self_update/tests.rs`（Laravel Go 版は `go/internal/selfupdate` の試験）と CI の `scripts/check-install.sh`・`scripts/check-update.sh` で確かめます。Laravel Go 版をこの 2 つで確かめるときは、`GASHO_HUB_IMPL=go` を付けて `scripts/native.ts`（と `scripts/pack.ts`・`scripts/next-release.ts`）でビルドします。`update.json`・`trial.json`・`rollback.json`・`last-error.json` の形は TypeScript 版と同じです。

## コマンドラインの使い方の表示（`usage:`）

コマンドを間違えたときに出す使い方の文です。試験は、使い方を出したことだけを比べます（`lib/scenario.ts` の `cli` が `<usage>` に置き換えます）。

- TypeScript 版は、どう起動したか（clone の `node apps/hub/src/cli.ts`、npx、`gasho-hub`）でコマンドの名前を変えます。
- Rust 版と Laravel Go 版は、いつも `gasho-hub` と書きます。`install`（install.sh が流す）があり、`service install` は入っている版の常駐の設定を書き直すだけです（TypeScript 版の `service install` は、npm からその版を入れるところからします）。

`service install`・`service print`・`service use <版>`・hub.env の場所は、両方が書きます。終了コードと、標準出力に出すものは、同じです。

## 最新版の調べ方（`latest`）

gasho-daemon と Gasho サーバーの最新版の調べ方です。

- TypeScript 版は、npm（`npm view`）に尋ねます。
- Rust 版は、`gasho.4rtofl.org` の `/daemon/latest.json`・`/hub/latest.json` を読みます（Gasho.Hub#4）。読む先は `GASHO_DAEMON_RELEASES`・`GASHO_HUB_RELEASES` で変えられます。
- 試験（`scenarios/update.ts` の `update.test.ts:136`）は、両方を同じ偽物に尋ねさせます。読めなかった理由の文は、それぞれの言葉で書かれるので、`<look-up failed>` に置き換えて比べます。
- Rust 版は、gasho-daemon の `latest.json` が 404 のとき「gasho-daemon の版は、まだ公開されていません。」と添えます。TypeScript 版には、この場合がありません。

## proxy の後ろの X-Forwarded-*（Laravel Go 版）

Laravel Go 版（`go/`、Gasho.Hub#13）は、Laravel Go の kernel に X-Forwarded-* を読ませます（全部の proxy を信頼する。`go/internal/app/app.go` の `m.Proxies = []string{"*"}`、Laravel Rust 版の `trust_proxies(["*"])` と同じ）。そのため、TypeScript 版と次の 2 つが違います。

- `X-Forwarded-Host` があると、kernel が要求の Host をそれに替えます。`/api` の same-origin の確かめ（`Origin` と Host を比べる）は、替えたあとの Host と比べます。TypeScript 版は、いつも要求の `Host` と比べます。proxy が公開の名前を `X-Forwarded-Host` で渡すときは、こちらのほうが合います。直接つないだ人が付けても、自分の `Origin` と合わせられるだけで、ほかのサイトからの要求は通りません。`/ws/client` の `Origin` の確かめは Laravel Go の外にあり、TypeScript 版と同じく要求の `Host` と比べます。
- `X-Forwarded-Proto` の大文字小文字を見ません（`HTTPS` でも端末の cookie に `Secure` を付けます）。TypeScript 版は `https` のときだけ付けます。

登録のコードを間違えた回数は、TypeScript 版と同じく、つないできたソケットの相手のアドレスで数えます（`X-Forwarded-For` は見ません）。試験の場面は `X-Forwarded-*` を送らないので、場面の答えは変わりません。`allowDifferences` で外すものもありません。確かめは Go のテスト（`go/internal/app/pair_test.go`）でします。

## 読めない URL への答え（Laravel Go 版）

要求の行の URL が Go の `url.ParseRequestURI` で読めない要求（`GET /%E0%A4%A` のように、パスの `%` のあとに 16 進の 2 桁が無いもの）への答えです。読めない URL には、記録が何であっても、Laravel Go 版は 400 で答えます。

- Laravel Go 版は、Go の net/http が、gasho-hub のハンドラーより前に答えます。答えを差し替える口はありません。
- その答えは、状態が 400、Content-Type が `text/plain; charset=utf-8`、本文が `400 Bad Request` です。答えには `Connection: close` が付き、その接続は閉じられます。
- TypeScript 版と Rust 版は、ハンドラーが答えます。パスによって、400 の `bad request` のことも、404 の `not found`（`Cache-Control: no-store`）のこともあります。

試験（`lib/scenario.ts` の `unreadableByGo`・`asGoAnswers`・`allowDifferences`）は、`PARITY_IMPL=go` のときだけ、要求の行の URL が読めない要求を、要求の側だけで（パスで分けずに）選びます。その要求の答えは記録と比べず、Laravel Go 版の答えが、状態 400 で、ヘッダーが Content-Type `text/plain; charset=utf-8` だけであることを確かめます（本文は比べません）。TypeScript 版と Rust 版の check では、今までどおり記録と比べます。

URL として読めても、デコードすると UTF-8 にならないもの（`/%E0%A4` など）は、gasho-hub のハンドラーが TypeScript 版と同じく答えます。

## Web Push の購読の endpoint の読み方（Laravel Go 版）

`push.subscribe` の `endpoint` を確かめるときと、VAPID の `aud`（endpoint の origin）を作るときの、URL の読み方です。

- TypeScript 版は WHATWG URL（`new URL()`）で読みます。Laravel Go 版は Go の `net/url` で読み、scheme が `https`（大文字小文字は見ない）で host があるものを受け取ります。長さは TypeScript 版と同じく UTF-16 の単位で数えます。
- そのため、ブラウザーが送らない形のいくつかで、受け取るかどうかが違います。`https:x`・`https:/x`・`https:\\x` のように `//` の無いものを、TypeScript 版は `https://x/` と読んで受け取り、Laravel Go 版は host が無いとして断ります（Rust 版は `https://` で始まるかだけを見るので、これらも `HTTPS://x` も断ります）。
- VAPID の `aud` は、scheme と host を小文字にし、既定のポート（443）を外して作ります。host が Unicode のとき、TypeScript 版は punycode に直し、Laravel Go 版は直しません。push のサービスの host は ASCII です。

ブラウザーの `PushSubscription.endpoint` は WHATWG URL で書き直された形なので、本物の購読では答えは変わりません。試験の場面は今までどおりで、`allowDifferences` で外すものもありません。確かめは Go のテスト（`go/internal/push/send_test.go`）でします。

## 答えの `X-Request-Id`（Laravel Go 版）

Laravel Go 版の `/api/` の答えには、`X-Request-Id` のヘッダーが付きます。Laravel Go の kernel が、どの答えにも付けるものです（`go.laravel.com` v0.2.0 の `web/kernel.go`）。要求に `X-Request-Id` があり、ログに書いても崩れない形（1〜128 文字の英数字と `-_.:`）なら、その値をそのまま返します。無ければ、16 バイトの乱数を 16 進にしたものです。TypeScript 版と Rust 版は付けません。

外すには、`/api/` のすべての答えを包んでヘッダーを消す必要がありますが、付いていて困るものではないので、そのままにします。値は要求ごとに違い、gasho-hub の中のことは何も表しません。WebSocket の中継（`/ws/`）・画面のファイル・`/media/`・`/plugins/` は Laravel Go の外で答えるので、付きません。

試験は、記録するヘッダーを決めていて（`lib/scenario.ts` の `http`）、`X-Request-Id` はその中に無いので、場面の答えは変わりません。`allowDifferences` で外すものもありません。
