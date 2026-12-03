# 動作の一致の試験で、わざと違うところ

Rust 版の gasho-hub は、TypeScript 版と同じ振る舞いをめざします。ただし、次のところは、わざと違えています。
試験（`lib/scenario.ts` の `allowDifferences`）は、比べる前に、記録と Rust 版の出したものの両方から、ここに書いたところを外します。

## Gasho サーバー自身の更新（ServerInfo の `update`）

ブラウザーに渡す ServerInfo（`snapshot` と `server` の `server`。`pluginApi` を持つもの）の `update` です。どう入れたかで答えが変わり、入れ方そのものが TypeScript 版と Rust 版で違うので、比べません（`allowDifferences` が `update` を外します）。

- TypeScript 版は、npm の `@4rtofl/gasho-hub` を `npx`・`npm install -g`・`service install` で入れます。clone から動かしているときは「git pull して画面をビルドし直し（npm run web:build）……」、npx などで動かしているときは `npx @4rtofl/gasho-hub service install` を `command` に入れて答えます。
- Rust 版は、`install.sh`（`gasho-hub install`）で `versions/<版>/` に入れたものだけを更新できます。clone から動かしているときは「git pull して cargo build し直し……」、常駐させずに動かしているときは `curl -fsSL https://gasho.4rtofl.org/hub/install.sh | sh` を `command` に入れて答えます。npx・`npm install -g` の形はありません。

試験の Gasho サーバーは、どちらも clone（Rust 版は `target/release/gasho-hub`）から動かすので、`canUpdate: false` で、理由の文だけが違います。

`install.sh` で入れた形での更新（`canUpdate: true`・`installed`・`previous`・`progress`・`failed`・`rolledBack` と、`hub.update`）、試しの起動と戻し、TS 版からの切り替えは、この試験ではなく、`src/self_update/tests.rs` と CI の `scripts/check-install.sh`・`scripts/check-update.sh` で確かめます。`update.json`・`trial.json`・`rollback.json`・`last-error.json` の形は TypeScript 版と同じです。

## コマンドラインの使い方の表示（`usage:`）

コマンドを間違えたときに出す使い方の文です。試験は、使い方を出したことだけを比べます（`lib/scenario.ts` の `cli` が `<usage>` に置き換えます）。

- TypeScript 版は、どう起動したか（clone の `node apps/hub/src/cli.ts`、npx、`gasho-hub`）でコマンドの名前を変えます。
- Rust 版は、いつも `gasho-hub` と書きます。`install`（install.sh が流す）があり、`service install` は入っている版の常駐の設定を書き直すだけです（TypeScript 版の `service install` は、npm からその版を入れるところからします）。

`service install`・`service print`・`service use <版>`・hub.env の場所は、両方が書きます。終了コードと、標準出力に出すものは、同じです。

## 最新版の調べ方（`latest`）

gasho-daemon と Gasho サーバーの最新版の調べ方です。

- TypeScript 版は、npm（`npm view`）に尋ねます。
- Rust 版は、`gasho.4rtofl.org` の `/daemon/latest.json`・`/hub/latest.json` を読みます（Gasho.Hub#4）。読む先は `GASHO_DAEMON_RELEASES`・`GASHO_HUB_RELEASES` で変えられます。
- 試験（`scenarios/update.ts` の `update.test.ts:136`）は、両方を同じ偽物に尋ねさせます。読めなかった理由の文は、それぞれの言葉で書かれるので、`<look-up failed>` に置き換えて比べます。
- Rust 版は、gasho-daemon の `latest.json` が 404 のとき「gasho-daemon の版は、まだ公開されていません。」と添えます。TypeScript 版には、この場合がありません。
