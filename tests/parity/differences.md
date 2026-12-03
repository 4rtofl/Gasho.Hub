# 動作の一致の試験で、わざと違うところ

Rust 版の gasho-hub は、TypeScript 版と同じ振る舞いをめざします。ただし、次のところは、わざと違えています。
試験（`lib/scenario.ts` の `allowDifferences`）は、比べる前に、記録と Rust 版の出したものの両方から、ここに書いたところを外します。

## Gasho サーバー自身の更新（ServerInfo の `update`）

ブラウザーに渡す ServerInfo（`snapshot` と `server` の `server`。`pluginApi` を持つもの）の `update` です。

- TypeScript 版は、リポジトリの clone から動かしているときに「git pull して画面をビルドし直し（npm run web:build）……」と答えます。
- Rust 版は、どう入れたかの見分け（`install.sh` で入れた形、常駐、試しの起動）を段 5 で移すまで、いつも `canUpdate: false` と、cargo build で動かしているという `reason` を答えます。

段 5 で更新を移したら、ここを見直します。

## コマンドラインの使い方の表示（`usage:`）

コマンドを間違えたときに出す使い方の文です。試験は、使い方を出したことだけを比べます（`lib/scenario.ts` の `cli` が `<usage>` に置き換えます）。

- TypeScript 版は、どう起動したか（clone の `node apps/hub/src/cli.ts`、npx、`gasho-hub`）でコマンドの名前を変え、`service` のコマンドと hub.env の場所も書きます。
- Rust 版は、いつも `gasho-hub` と書きます。`service` のコマンドは段 5 で移すまで書きません。

終了コードと、標準出力に出すものは、同じです。

## 最新版の調べ方（`latest`）

gasho-daemon と Gasho サーバーの最新版の調べ方です。

- TypeScript 版は、npm（`npm view`）に尋ねます。
- Rust 版は、`gasho.4rtofl.org` の `/daemon/latest.json`・`/hub/latest.json` を読みます（Gasho.Hub#4）。読む先は `GASHO_DAEMON_RELEASES`・`GASHO_HUB_RELEASES` で変えられます。
- 試験（`scenarios/update.ts` の `update.test.ts:136`）は、両方を同じ偽物に尋ねさせます。読めなかった理由の文は、それぞれの言葉で書かれるので、`<look-up failed>` に置き換えて比べます。
- Rust 版は、gasho-daemon の `latest.json` が 404 のとき「gasho-daemon の版は、まだ公開されていません。」と添えます。TypeScript 版には、この場合がありません。
