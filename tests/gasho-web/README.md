<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 試験に使う gasho-web

`COMMIT` は、install.sh と更新の確かめ（`scripts/check-install.sh`・`scripts/check-update.sh`）が入れる gasho-web（[4rtofl/Gasho.Web](https://github.com/4rtofl/Gasho.Web)）のコミットです（Gasho.Hub#29）。`scripts/gasho-web.ts` がそのコミットの `go/` と `scripts/` を取り出し、その `scripts/native.ts` と `scripts/pack.ts` で、画面の代わりの小さな `index.html` を入れたリリースを `dist/web-releases/<版>/` に作ります。`scripts/serve-releases.ts --web` が、それを `gasho.4rtofl.org/web/` の形で配ります。

gasho-hub のリリースには gasho-web は入りません。gasho-web は自分のリリースから入ります。gasho-web の `install`・常駐・`/.well-known/gasho-hub` の作りが変わったら、`COMMIT` を書き換える PR を出します。
