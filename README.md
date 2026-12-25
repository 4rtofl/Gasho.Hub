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
| `scripts/` | リリースのファイル（tarball・`manifest.json`・`install.sh`）を作る処理（`native.ts`・`pack.ts`、macOS の署名と公証の `sign.ts` と gasho-plugin-host の entitlement `gasho-plugin-host.entitlements`、Gasho.Daemon から gasho-plugin-host をビルドする `plugin-host.ts`、install.sh のひな形 `install.sh`）と確かめる処理（`check-release.ts`・`check-install.sh`）、更新を確かめる道具（`next-release.ts`・`serve-releases.ts`・`check-update.sh`・`hub-client.ts`・`fake-relay.ts`・`fake-systemd/`）、試験で入れる gasho-web を作る処理（`gasho-web.ts`）、突き合わせの試験で動かす Go 版を作る処理（`parity-go.ts`）、GitHub Releases への公開の処理（`release.ts`・`version.ts`）と、それらの試験（`*.test.ts`） |
| `tests/` | 試験に使うもの。`gasho-web/COMMIT` は install.sh と更新の確かめで入れる gasho-web のコミット（[tests/gasho-web/README.md](tests/gasho-web/README.md)）、`schema/0.28.1.json` は hub.db の版を守る試験で使う TypeScript 版 0.28.1 の表、`parity/` は Go 版の動作を録音と比べる試験で、`parity/recordings/COMMIT` はその録音を作った Go 版のコミット（[docs/development.md](docs/development.md)） |
| `docs/` | 入れ方（`install.md`）、開発とリリース（`development.md`）、2026-12-15 に Go 版と C# 版を測った結果（`perf.md`。C# 版へは移さないと決めた材料）、protocol に足したメッセージの説明（`chat.md`・`questions.md`・`sessions.md`・`terminal.md`・`transcripts.md`・`worktree-headings.md`・`sidebar-items.md`・`session-tab-pin.md`・`scheduled-messages.md`・`session-paging.md`・`automations.md`・`clone-palette.md`・`accounts.md`・`senju.md`・`wasm-plugins.md`・`github-ref-cards.md`・`orchestration.md`）、古いアプリとの互換と残す口（`compatibility.md`。Beta 機能の On/Off とリリースのチャネルはやめた）、検証ステージで人が触っているかを返す口（`staging.md`） |
| `.github/workflows/` | CI（`ci.yml`）、macOS の確かめ（`macos.yml`）、リリース（`release.yml`）、sub PR の自動マージ（`sub-pr-auto-merge.yml`）、Gasho.Epic への Issue の知らせ（`epic-notify.yml`）、PR の競合を解く Chusai（`chusai.yml`） |

## 確かめ方

Go は `go/go.mod` の版（1.27）、Node.js は 24 以上を使います。PR を出す前に、[CONTRIBUTING.md](CONTRIBUTING.md) の次のコマンドを流します（先に `npm ci`）。

```sh
gofmt -l go                          # 何も出なければよい
go -C go vet ./...
go -C go test -count=1 -race ./...
node --test scripts/*.test.ts scripts/*/*.test.ts
(cd infra/install && npm test)       # install-worker の job と同じ
```

CI（`.github/workflows/ci.yml`）は、ほかに、リリースと同じ形で tarball を作って、runner の home に install.sh で入れることと、Gasho からの更新を確かめます。macOS で確かめることは `.github/workflows/macos.yml` の `darwin-arm64` の job にまとめてあり、PR では流さず、main への push と、手で流したときと、結果の無いコミットをリリースするときに流します。tarball に入れる gasho-plugin-host は、Gasho.Daemon からビルドします（下の「リリース」）。CI では `gasho-plugin-host (linux-x64)` の job が 1 回ビルドし、`native (linux-x64)`・`update (linux-x64)` の job が受け取ります。macOS のものは `darwin-arm64` の job の中でビルドします。必須のチェックの一覧は [CONTRIBUTING.md](CONTRIBUTING.md) にあります。

## リリース

gasho-hub は、このリポジトリの GitHub Releases に、マシンごとの tarball（`gasho-hub-darwin-arm64.tar.gz`・`gasho-hub-linux-x64.tar.gz`）と `manifest.json`・`install.sh` を置いて出します。tag は `hub-v<版>` です。`https://gasho.4rtofl.org/hub/`（`infra/install`）が、それを返します。

- tarball には、gasho-hub と、プラグインの hub の part を動かす gasho-plugin-host（[docs/wasm-plugins.md](docs/wasm-plugins.md) の「hub の part」）が並んで入ります。install.sh は両方を `versions/<版>/` に置き、更新は tarball をまるごと `versions/<版>/` に展開するので、gasho-plugin-host も gasho-hub と一緒に入れ替わります
- gasho-plugin-host は Gasho.Daemon のプログラム（`plugin-host/`）で、gasho-daemon のリリースには入りません。release.yml の plugin-host の job が、Gasho.Epic の main の submodule `Gasho.Daemon` が指すコミット（plan が読んだもの）からビルドし（`scripts/plugin-host.ts`、release の profile、Linux は musl で静的に）、native の job が受け取って gasho-hub と並べて署名します。Gasho.Daemon のビルドはその crate のコード（build script・macro）を動かすので、Apple の secret の無い job で流します。PR の CI は、同じ Epic（PR の題の末尾の `（4rtofl/Gasho.Epic#<番号>）`）の Gasho.Daemon の開いた PR の head から、無ければ Gasho.Epic の `epic/<番号>` の gitlink（main と違うとき）から、それも無ければ main の gitlink からビルドします（CI の profile）。開いた PR は Gasho.Daemon 自身のブランチのものだけを選び、fork の PR は題が同じでも使いません。ビルドしたものは、Gasho.Daemon のコミットとマシンごとに actions/cache に置き、同じコミットでは作り直しません（main への push が main の gitlink のものを置くので、Gasho.Daemon に触れない PR は待たずに済む）。ビルドした Gasho.Daemon のコミットは、リリースの `manifest.json` の `pluginHost`（`commit` と、入った crate の `crates`）とリリースの文に残します（4rtofl/Gasho.Hub#398）

- リリース（`.github/workflows/release.yml`）は、main の先頭ではなく、4rtofl/Gasho.Epic の main の submodule `Gasho.Hub` が指すコミット（gitlink）から出します（4rtofl/Gasho.Epic#232）。main にマージした PR は、それを取り込む Gasho.Epic の PR がマージされて gitlink が進んだときに出ます
- release.yml は workflow_dispatch で始まり、Cloudflare の Worker が 15 分ごとに起動します
- 版の x.y（系列）は Gasho のアプリで揃え、4rtofl/Gasho.Epic の `versions.json` から読みます（4rtofl/Gasho.Epic#6）。系列が最後の tag の x.y より新しければ `<系列>.0` を出し、同じなら、リリースに入るものが変わったときだけ z を上げます。入るものは、次の 2 つです。どちらかが変われば出ます
  - Gasho.Hub の `go/go.mod`・`go/go.sum`・`go/cmd`・`go/internal` と、リリースの scripts（`pack.ts`・`native.ts`・`plugin-host.ts`・`sign.ts`・`gasho-plugin-host.entitlements`・`install.sh`）
  - gasho-plugin-host に入る Gasho.Daemon のソース。Gasho.Hub に変更が無くても、Gasho.Epic の main の submodule `Gasho.Daemon` が進み、`plugin-host/` とその `path` の依存の crate（`protocol/`・`wasm-host/`）、`Cargo.toml`・`Cargo.lock`・`rust-toolchain.toml` のどれかが変わっていれば出ます。crate の試験・文書と、gasho-daemon だけの変更では出ません（くわしくは [docs/development.md](docs/development.md) の「リリース」）
- PR では版を変えません。リリースがビルドの前に `go/internal/version/version.go` に版を書き（コミットはしない）、gitlink のコミットに tag を付けて、tag だけを push します。main には何も push しません

決まりのくわしいことは [docs/development.md](docs/development.md) の「版」と「リリース」にあります。

### 署名

リリースの darwin-arm64 の gasho-hub は、Apple の Developer ID Application の証明書で署名し、Apple の公証（notarization）に通して出します（4rtofl/Gasho.Epic#1046）。gasho-daemon（4rtofl/Gasho.Daemon）と同じ形です。

- 署名：`scripts/native.ts` が、ビルドのあとに `scripts/sign.ts` で、使い捨てのキーチェーンに証明書を入れ、`codesign --force --options runtime --timestamp --identifier org.4rtofl.gasho-hub` で署名する。hardened runtime と Apple のタイムスタンプが付く
- 署名の条件（`codesign -d -r-`）は、識別子と Team ID で決まる形（`identifier "org.4rtofl.gasho-hub" and anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] /* exists */ and certificate leaf[field.1.2.840.113635.100.6.1.13] /* exists */ and certificate leaf[subject.OU] = <Team ID>`）になる。版をまたいで同じで、証明書を作り直しても変わらない。`sign.ts` は、この形（Team ID は `APPLE_TEAM_ID`）と、`codesign -dv --verbose=4` の `flags=0x10000(runtime)`・`Authority=Developer ID Application: …`・`Timestamp=…` を確かめ、違えば止まる
- 公証：gasho-hub を zip にまとめて `xcrun notarytool submit --wait`（App Store Connect API のキー）に出し、Accepted でなければ `notarytool log` を出して止まる。単体のプログラムには公証の ticket を staple できないので、Gatekeeper は起動のときにネットで公証を確かめる。tarball の名前と中身は変わらない
- release.yml の native の job（darwin-arm64）は、署名したものをリリースと同じ形で tarball にし、`scripts/check-release.ts`（`GASHO_SIGNING_REQUIRED=developer-id`）で確かめる。release の job は Linux で、codesign が無いため
- secret（下の「公開に要る設定」）が 1 つでも無いと、gasho-hub は Go のリンカーが付けた ad-hoc 署名のまま出て、native の job に `gasho-hub is not signed with Developer ID` の warning が出る（足りない secret の名前だけを出す）。6 つがそろっているのに署名か公証に失敗すると、リリースは止まる
- gasho-plugin-host も同じ証明書で、`--identifier org.4rtofl.gasho-plugin-host --entitlements scripts/gasho-plugin-host.entitlements` を付けて署名し、gasho-hub と一緒に公証に出す。entitlement は `com.apple.security.cs.allow-jit` と `com.apple.security.cs.allow-unsigned-executable-memory` で、wasmtime が component から作った機械語を hardened runtime の下で動かすのに要る（Gasho.Daemon の gasho-daemon と同じ）。wasmtime は機械語を置くメモリを MAP_JIT なしで取るので、allow-jit だけでは、SIP が有効な Mac で hub の part を動かした瞬間に macOS が gasho-plugin-host を止める（4rtofl/Gasho.Epic#1319）。CI の Mac ではこの権限が無くても動くので、`sign.test.ts` が entitlements の中身を、`sign.ts` と `check-release.ts` が署名したものの entitlements を確かめる。`check-release.ts` は、その署名と entitlement も確かめ、darwin-arm64 の job は、署名した gasho-plugin-host で Gasho.Daemon の試験の hub の part（`plugin-host/probe`）を `gasho-plugin-host check` で動かす
- gasho-hub には entitlement を付けない。gasho-hub は cgo を使わない Go のプログラムで、JIT や実行時に作るコード、ほかの開発者のライブラリ、`DYLD_*` の環境変数を使わない。起動する子のプロセス（gasho-web・`launchctl` など）は、それぞれ自分の署名で動き、hardened runtime を受け継がない
- macOS の確かめ（`macos.yml` の `darwin-arm64` の job）には、リリースの中で流すときも Apple の secret を渡さない。`GASHO_SIGNING=trial` で、その場で作って捨てる証明書を使い、同じく hardened runtime を付けて（タイムスタンプなし、公証なし）署名し、その版で install.sh と Gasho からの更新を確かめる（`GASHO_SIGNING_REQUIRED=trial`）。`GASHO_SIGNING=ad-hoc` なら署名せず、warning も出さない

出たものは、Mac で次のように確かめます。

```sh
codesign -dv --verbose=4 gasho-hub     # Authority=Developer ID Application: …・flags=0x10000(runtime)・Timestamp=…
codesign -d -r- gasho-hub              # 上の条件
spctl -a -vvv -t install gasho-hub     # ブラウザーで落として展開したものを、Gatekeeper が受け入れる
xcrun notarytool history --key AuthKey_<Key ID>.p8 --key-id <Key ID> --issuer <Issuer ID>   # 提出が Accepted
```

### 公開に要る設定

署名と公証には、次の 6 つの Actions の secret が要ります。4rtofl の組織の secret として入れ、Gasho.Hub・Gasho.Daemon・Gasho.Senju に渡します（3 つで同じ secret を使う）。release.yml は、darwin-arm64 の native の job にだけ渡します。入れるのは人です（エージェントは鍵の値を扱わない）。

| secret | 中身 |
|---|---|
| `APPLE_DEVELOPER_ID_P12` | Developer ID Application の証明書と秘密鍵の .p12 を base64 にしたもの |
| `APPLE_DEVELOPER_ID_PASSWORD` | その .p12 のパスワード |
| `APPLE_TEAM_ID` | Apple Developer のチームの Team ID（10 文字） |
| `APPLE_NOTARY_KEY` | App Store Connect API のチームのキー（`AuthKey_<Key ID>.p8`）の中身の文 |
| `APPLE_NOTARY_KEY_ID` | そのキーの Key ID |
| `APPLE_NOTARY_ISSUER_ID` | App Store Connect API の Issuer ID |

1. Developer ID Application の証明書：Mac の「キーチェーンアクセス」の「証明書アシスタント」→「認証局に証明書を要求」で、ディスクに保存する CSR を作る。[Apple Developer の Certificates](https://developer.apple.com/account/resources/certificates/list) で「Developer ID Application」（G2 Sub-CA）を選び、CSR を上げて作る（作れるのはチームの Account Holder）。落とした .cer を開いてログインのキーチェーンに入れ、キーチェーンアクセスの「自分の証明書」で証明書（秘密鍵が下に付いたもの）を選び、「書き出す」で .p12 にする（パスワードを付ける）。`base64 -i DeveloperID.p12 | tr -d '\n'` が `APPLE_DEVELOPER_ID_P12` になる
2. App Store Connect API のキー：[App Store Connect](https://appstoreconnect.apple.com/access/integrations/api) の「ユーザとアクセス」→「統合」→「App Store Connect API」の「チームキー」で、アクセスを「Developer」にしてキーを作る。.p8 は 1 度しか落とせない。画面の Key ID と Issuer ID も控える
3. Team ID：[Apple Developer のアカウント](https://developer.apple.com/account) の「メンバーシップの詳細」にある
4. 組織の secret：4rtofl の Settings → Secrets and variables → Actions → New organization secret で、Repository access を「Selected repositories」にし、3 つのリポジトリを選ぶ。`gh` なら、ファイルから入れられる（値が履歴に残らない）

```sh
gh secret set APPLE_DEVELOPER_ID_P12 --org 4rtofl --repos Gasho.Hub,Gasho.Daemon,Gasho.Senju < DeveloperID.p12.base64
gh secret set APPLE_NOTARY_KEY --org 4rtofl --repos Gasho.Hub,Gasho.Daemon,Gasho.Senju < AuthKey_<Key ID>.p8
gh secret set APPLE_TEAM_ID --org 4rtofl --repos Gasho.Hub,Gasho.Daemon,Gasho.Senju   # 聞かれた値を入れる（ほかの 3 つも同じ）
```

.p12・.p8・そのパスワードがあれば、Gasho の名前でプログラムに署名し、公証に出せます。secret に入れたら、手元のファイルは安全な場所に移すか消し、リポジトリや成果物に置きません。証明書を作り直したとき（期限は 5 年）は、`APPLE_DEVELOPER_ID_P12` と `APPLE_DEVELOPER_ID_PASSWORD` だけを入れ替えます。署名の条件は変わりません。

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
