# 画面の版

`COMMIT` は、リリースの tarball の `web/` に入れる画面（[4rtofl/Gasho.Web](https://github.com/4rtofl/Gasho.Web)）のコミットです（Gasho.Hub#4）。`scripts/web.ts` がそのコミットを取り出し、`npm ci` と `npm run web:build` で画面をビルドして `dist/web/` に置きます。`release.yml` と CI は、それを tarball に入れます。

画面を上げるときは、`COMMIT` を Gasho.Web の新しいコミットに書き換える PR を出します。Gasho.Web が画面を公開するようになったら、その公開物を取る形に変えます。
