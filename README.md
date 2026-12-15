<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# Gasho.Hub

Gasho の gasho-hub（Gasho サーバー）と、その protocol を置くリポジトリです。gasho-hub は、マシンごとの gasho-daemon とブラウザー（画面）のあいだを WebSocket で中継し、マシンの登録、プラグイン、Web Push、Gasho からの更新などを受け持ちます。Laravel Go で作っています（#13）。画面は gasho-web（[4rtofl/Gasho.Web](https://github.com/4rtofl/Gasho.Web)）が配ります。

入れ方は [docs/install.md](docs/install.md) にあります（`curl -fsSL https://gasho.4rtofl.org/hub/install.sh | sh`）。動くのは macOS（Apple シリコン）と Linux（x86_64）です。ビルドと試験、版、リリースのくわしいことは [docs/development.md](docs/development.md) にあります。

## 中身

| フォルダー | 中身 |
|---|---|
| `go/` | Go の gasho-hub（`go/go.mod`）。`cmd/gasho-hub` がコマンド（`start`・`install`・`service`・`version`・`pair`・`devices`・`revoke`・`plugin`・`check-db`）で、`internal/` に中身があります。Laravel Go のアプリ（`app`。`/api/`・hub.db・migration）、WebSocket の中継（`ws`・`relay`。gasho-daemon は `/ws/daemon`、ブラウザーは `/ws/client`）、hub.db の読み書き（`store`・`hubdb`・`migrations`）、マシンの登録（`auth`）、プラグイン（`plugins`・`catalog`・`tgz`・`files`）、Web Push（`push`）、Claude が送ったファイル（`media`）、worktree の見出し（`headings`）、常駐（`service`）、install.sh から流す `install`（`install`・`installer`）、Gasho からの更新（`selfupdate`・`release`・`latest`・`webrelease`）など |
| `infra/install/` | `https://gasho.4rtofl.org/hub/` から gasho-hub のリリース（`install.sh`・`latest.json`・tarball）を返す Cloudflare Worker（[infra/install/README.md](infra/install/README.md)） |
| `scripts/` | リリースのファイル（tarball・`manifest.json`・`install.sh`）を作る処理（`native.ts`・`pack.ts`、install.sh のひな形 `install.sh`）と確かめる処理（`check-release.ts`・`check-install.sh`）、更新を確かめる道具（`next-release.ts`・`serve-releases.ts`・`check-update.sh`・`hub-client.ts`・`fake-relay.ts`・`fake-systemd/`）、試験で入れる gasho-web を作る処理（`gasho-web.ts`）、突き合わせの試験で動かす Go 版と C# 版を作る処理（`parity-go.ts`・`parity-csharp.ts`）、GitHub Releases への公開の処理（`release.ts`・`version.ts`）と、それらの試験（`*.test.ts`） |
| `tests/` | 試験に使うもの。`gasho-web/COMMIT` は install.sh と更新の確かめで入れる gasho-web のコミット（[tests/gasho-web/README.md](tests/gasho-web/README.md)）、`schema/0.28.1.json` は hub.db の版を守る試験で使う TypeScript 版 0.28.1 の表、`parity/` は Go 版と C# 版の動作の一致の試験で、`parity/recordings/COMMIT` はその録音を作った Go 版のコミット（[docs/development.md](docs/development.md)） |
| `docs/` | 入れ方（`install.md`）、開発とリリース（`development.md`）、2026-12-15 に Go 版と C# 版を測った結果（`perf.md`。C# 版へは移さないと決めた材料）、protocol に足したメッセージの説明（`chat.md`・`questions.md`・`sessions.md`・`terminal.md`・`transcripts.md`・`worktree-headings.md`・`sidebar-items.md`・`session-tab-pin.md`・`beta-features.md`・`session-paging.md`・`automations.md`・`clone-palette.md`・`accounts.md`・`senju.md`）、リリースのチャネル（`release-channel.md`）、検証ステージで人が触っているかを返す口（`staging.md`） |
| `.github/workflows/` | CI（`ci.yml`）、リリース（`release.yml`）、sub PR の自動マージ（`sub-pr-auto-merge.yml`）、Gasho.Epic への Issue の知らせ（`epic-notify.yml`）、PR の競合を解く Chusai（`chusai.yml`） |

## 確かめ方

Go は `go/go.mod` の版（1.27）、Node.js は 24 以上を使います。PR を出す前に、[CONTRIBUTING.md](CONTRIBUTING.md) の次のコマンドを流します（先に `npm ci`）。

```sh
gofmt -l go                          # 何も出なければよい
go -C go vet ./...
go -C go test -count=1 -race ./...
node --test scripts/*.test.ts scripts/*/*.test.ts
(cd infra/install && npm test)       # install-worker の job と同じ
```

CI（`.github/workflows/ci.yml`）は、ほかに、リリースと同じ形で tarball を作って、runner の home に install.sh で入れることと、Gasho からの更新を確かめます。macOS で確かめることは `darwin-arm64` の job にまとめてあり、gasho-hub やリリースの scripts に触れない PR では飛ばします。必須のチェックの一覧は [CONTRIBUTING.md](CONTRIBUTING.md) にあります。

## リリース

gasho-hub は、このリポジトリの GitHub Releases に、マシンごとの tarball（`gasho-hub-darwin-arm64.tar.gz`・`gasho-hub-linux-x64.tar.gz`）と `manifest.json`・`install.sh` を置いて出します。tag は `hub-v<版>` です。`https://gasho.4rtofl.org/hub/`（`infra/install`）が、それを返します。

- リリース（`.github/workflows/release.yml`）は、main の先頭ではなく、4rtofl/Gasho.Epic の main の submodule `Gasho.Hub` が指すコミット（gitlink）から出します（4rtofl/Gasho.Epic#232）。main にマージした PR は、それを取り込む Gasho.Epic の PR がマージされて gitlink が進んだときに出ます
- release.yml は workflow_dispatch で始まり、Cloudflare の Worker が 15 分ごとに起動します
- 版の x.y（系列）は Gasho のアプリで揃え、4rtofl/Gasho.Epic の `versions.json` から読みます（4rtofl/Gasho.Epic#6）。系列が最後の tag の x.y より新しければ `<系列>.0` を出し、同じなら、リリースに入るもの（`go/go.mod`・`go/go.sum`・`go/cmd`・`go/internal`・リリースの scripts）が変わったときだけ z を上げます
- PR では版を変えません。リリースがビルドの前に `go/internal/version/version.go` に版を書き（コミットはしない）、gitlink のコミットに tag を付けて、tag だけを push します。main には何も push しません

決まりのくわしいことは [docs/development.md](docs/development.md) の「版」と「リリース」にあります。

## sub PR の自動マージ

[4rtofl/Gasho.Epic](https://github.com/4rtofl/Gasho.Epic) の親につながった sub-issue を閉じる PR（sub PR）は、`bump:*` に関係なく、必須のチェックが通ると人が見ずにマージされます（[4rtofl/Gasho.Epic#175](https://github.com/4rtofl/Gasho.Epic/issues/175)）。レビューは、この PR ではなく、Gasho.Epic の submodule の更新の PR でまとめてします。

- 対象は、このリポジトリのブランチから main への、Draft でない PR で、閉じる Issue がすべてこのリポジトリの Issue で、Gasho.Epic の親につながった sub-issue のものです。ほかの PR は、人が見てマージします
- 対象なら、bot（Gasho Triage）が自動マージを有効にし、必須のチェック（[CONTRIBUTING.md](CONTRIBUTING.md) の一覧）が通るとマージされます。チェックが落ちればマージされません
- 本文の書き換えなどで対象でなくなると、bot は自分が有効にした自動マージを外します。人が有効にした自動マージには触りません
- 止めたいときは、Draft にするか、自動マージを外します（push や本文の書き換え、Ready for review で、bot がまた有効にします）
- 見直させたいときは、Actions の「Sub PR auto-merge」を、PR の番号を入れて手で動かします

中身は Gasho.Epic の `.github/workflows/sub-pr-auto-merge.yml` と `scripts/sub-pr/` にあり、このリポジトリの `.github/workflows/sub-pr-auto-merge.yml` が呼びます。secret の `TRIAGE_APP_PRIVATE_KEY` と、リポジトリの設定の「Allow auto-merge」が要ります。

## 貢献

貢献の決まりは [CONTRIBUTING.md](CONTRIBUTING.md) にあります。

## ライセンス

[Mozilla Public License 2.0](LICENSE)
