<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 開発とリリース

## 中身

Gasho.Hub は、gasho-hub（Gasho サーバー）を置くリポジトリです。protocol の型は Gasho.Daemon に置きます（[chat.md](chat.md) の「protocol の置き場と反映の手順」）。gasho-hub は、マシンごとの gasho-daemon とアプリ（画面）のあいだを WebSocket で中継し、マシンの登録、プラグイン、Web Push、Gasho からの更新などを受け持ちます。画面は、Gasho Canary のアプリ（[4rtofl/Gasho.GPUI](https://github.com/4rtofl/Gasho.GPUI)）です。

| フォルダー | 中身 |
|---|---|
| `go/` | Go の gasho-hub（`go/go.mod`）。`cmd/gasho-hub` がコマンド（`start`・`install`・`service`・`version`・`pair`・`devices`・`revoke`・`plugin`・`check-db`）で、`internal/` に中身があります。Laravel Go のアプリ（`app`。`/api/`・hub.db・migration）、WebSocket の中継（`ws`・`relay`。gasho-daemon は `/ws/daemon`、ブラウザーは `/ws/client`）、hub.db の読み書き（`store`・`hubdb`・`migrations`）、マシンの登録（`auth`）、プラグイン（`plugins`・`catalog`・`tgz`・`files`）、Web Push（`push`）、Claude が送ったファイル（`media`）、worktree の見出し（`headings`）、常駐（`service`）、install.sh から流す `install`（`install`・`installer`）、Gasho からの更新（`selfupdate`・`release`・`latest`）、gasho-web が使っていたポートの引き取り（`webport`）、動いているマシンの印（`machinehost`）、実行ログ（`hublog`。[logs.md](logs.md)。伏せ字の例 `testdata/redact.json` は Gasho.Daemon の gasho-log の写しで、`redact.rev` がその写し元のコミット）など |
| `infra/install/` | `https://gasho.4rtofl.org/hub/` から gasho-hub のリリース（`install.sh`・`latest.json`・tarball）を返す Cloudflare Worker（[infra/install/README.md](../infra/install/README.md)） |
| `scripts/` | リリースのファイル（tarball・`manifest.json`・`install.sh`）を作る処理（`native.ts`・`pack.ts`、macOS の署名と公証の `sign.ts` と gasho-plugin-host の entitlement `gasho-plugin-host.entitlements`、Gasho.Daemon から gasho-plugin-host をビルドする `plugin-host.ts`、install.sh のひな形 `install.sh`）と確かめる処理（`check-release.ts`・`check-install.sh`）、更新を確かめる道具（`published.ts`・`next-release.ts`・`serve-releases.ts`・`check-update.sh`・`check-reinstall.sh`・`check-lib.sh`・`hub-client.ts`・`fake-systemd/`）、突き合わせの試験で動かす Go 版を作る処理（`parity-go.ts`）、GitHub Releases への公開の処理（`release.ts`・`version.ts`）と、それらの試験（`*.test.ts`） |
| `tests/` | 試験に使うもの。`schema/0.28.1.json` は hub.db の版を守る試験で使う TypeScript 版 0.28.1 の表、`parity/` は Go 版の動作を録音と比べる試験で、`parity/recordings/COMMIT` はその録音を作った Go 版のコミット（[docs/development.md](development.md)） |
| `docs/` | 入れ方（`install.md`）、実行ログ（`logs.md`）、開発（`development.md`）、リリースと署名（`release.md`）、2026-12-15 に Go 版と C# 版を測った結果（`perf.md`。C# 版へは移さないと決めた材料）、protocol に足したメッセージの説明（`chat.md`・`questions.md`・`sessions.md`・`terminal.md`・`transcripts.md`・`worktree-headings.md`・`worktree-check.md`・`setup-tools.md`・`monitor.md`・`sidebar-items.md`・`session-tab-pin.md`・`scheduled-messages.md`・`session-paging.md`・`automations.md`・`clone-palette.md`・`accounts.md`・`senju.md`・`wasm-plugins.md`・`github-ref-cards.md`・`g2rusl.md`・`agent-tools.md`・`gassho-mode.md`・`orchestration.md`・`browser.md`・`reply-html.md`・`direct-handover.md`）、古いアプリとの互換と残す口（`compatibility.md`。Beta 機能の On/Off とリリースのチャネルはやめた） |
| `.github/workflows/` | CI（`ci.yml`）、macOS の確かめ（`macos.yml`）、リリース（`release.yml`）、sub PR の自動マージ（`sub-pr-auto-merge.yml`）、PR の競合を解く Chusai（`chusai.yml`）。Issue の出来事を Gasho.Epic に知らせるのは、ここの workflow ではなく、Cloudflare の Worker（Gasho.Epic の `infra/github-events`） |

### パッケージの依存の向き

`go/internal/` のパッケージの間の import は、次の決まりに従います（決めた Issue：4rtofl/Gasho.Hub#13・4rtofl/Gasho.Epic#1200）。CI では確かめないので、import を足すときと PR を読むときに見ます。試験のファイル（`*_test.go`）には当てはめません。

- **組み立ては `serve` だけ**：Laravel Go のアプリ・中継・ファイルの配信・タイマーを 1 つの `http.Server` に組むのは `serve` だけで、`serve` を動かすのは `cmd/gasho-hub` だけです。`app`・`relay`・hub.db のデータ・プラグイン・設定と登録（中身は次の項目）は、自分の前に何があるかを知らず、`serve` を import しません。`app` は `relay`・`files`・`media` を import せず、`relay`・データ・プラグイン・設定と登録・`files`・`media` は `app` を import しません。入口の順（送り元の許可・Origin・中継・API・ファイル）を、1 か所で読めるようにするためです
- **中継は機能の上に立つ**：`relay` は、hub.db のデータ（`store`・`hubdb`・`migrations`・`headings`・`sidebaritems`）、プラグイン（`plugins`・`pluginhost`・`catalog`・`tgz`）、設定と登録（`auth`・`config`・`netallow`・`origins`）を使い、それらは `relay` を import しません。データは API（`app`）から、プラグインはコマンド（`cmd/gasho-hub`）からも使うので、中継を知ると、protocol を変えるたびにそれらの変更も要るようになります。中継が持つ行（machines・events・notifications など）の読み書きも `store` に置きます
- **WebSocket は運ぶだけ**：`ws` は接続を受けて閉じるまで回すだけで、`relay` も `app` も import しません。protocol と接続の扱い（読み書きの待ち・閉じ方）を混ぜず、接続の扱いだけを別に確かめられるようにするためです
- **下回りは葉**：`hublog`・`version`・`timers`・`port` は、gasho-hub のほかのパッケージを import しません。どこからも使うので、上の層を import すると、import の循環になるか、上の層の状態（hub.db・中継）を持ち込みます
- **Laravel Go に依らない所**：`ws`・`files`・`media`・設定と登録・下回りは、`go.laravel.com` を import しません。わけは `ws`・`timers`・`serve` のパッケージのコメントにあります

## ビルドと試験

gasho-hub は Laravel Go で作っています（#13。公開した 1.0.0 だけは Laravel Rust で作った版）。コードは `go/` の下にあり（`go/go.mod`、`go.laravel.com` は `v0.2.0` に固定し、`go.sum` もコミットする）、Go は `go/go.mod` の版（1.27）を使います。CI（`ci.yml` の `go` の job）も同じことをします。

```sh
cd go
gofmt -l .                     # 何も出なければよい
go vet ./...
go test -race ./...
go build -o bin/gasho-hub ./cmd/gasho-hub
cd ..
npm ci && node --test scripts/*.test.ts scripts/*/*.test.ts   # リリースの scripts
```

リリースと同じ形（cgo を使わない静的なバイナリ）は `scripts/native.ts` がビルドします（`native/<マシン>/`。`node scripts/native.ts linux-x64` のように、ほかのマシン向けにもビルドできる）。`go/bin/` と `native/` は .gitignore に入れてあります。

`hub.db` の版を守るテスト（`go/internal/hubdb`）は、TypeScript 版 0.28.1 の表（`tests/schema/0.28.1.json`）で作った hub.db を開き、行と `user_version` が残るかを確かめます。Node は要りません。

`gasho-hub start` を手元で試すときは、動いている Gasho サーバーのデータベースを使わないように、`HOME`・`XDG_DATA_HOME`・`XDG_CONFIG_HOME`・`GASHO_HUB_PORT` を一時フォルダーと別のポートに向けます。

動作の一致の試験（4rtofl/Gasho.Epic#788。Go 版で録り、再生して比べる）は `tests/parity/` にあります。`tests/parity/lib/hub.ts` が、gasho-hub のバイナリを一時フォルダーと空いているポートで起動し、外から（HTTP・WebSocket・コマンドライン）だけ動かします。どちらのバイナリも同じ環境で起動し、どちらかで分かれるところはありません。録るとき（`PARITY_MODE=record`）は `PARITY_RECORD_BIN`（Go 版）を、比べるときは `PARITY_HUB_BIN` を動かし、どちらも決めなければ `go/bin/parity/gasho-hub` です。`Hub.create({ bin })` で、ほかのバイナリも動かせます（`tests/perf` が 2 つを交互に動かす）。

録音は、`tests/parity/recordings/COMMIT` に書いたコミットの Go 版で録ります（今は `8e8b50c`）。録り直すまでは、main の `go/` が変わっても、録音と比べる Go 版はこのコミットのままです（4rtofl/Gasho.Hub#206）。`npm run parity:build-go`（`scripts/parity-go.ts`）が、このコミットの `go/` を git から `target/parity-go/<コミット>/` に取り出し（手元の clone に無ければ origin から取ってくる）、`go/bin/parity/gasho-hub` にビルドします。録音は Gasho サーバーの版を、どこに出ても `<hub-version>` に置き換えます。1.0.0 は試験のプラグインの版と同じなので、試験の Go 版は、版を `1.0.0-dev` にしてビルドします（`-ldflags -X` で渡すので、ソースは変えない）。

```sh
npm run parity:build-go # COMMIT の Go 版を go/bin/parity/gasho-hub にビルドする
npm run parity:lib      # 起動して /api/health が答え、止めると後が残らない
npm run parity:record   # 場面をすべて録る（場面ごとに 2 回流し、同じでなければ落ちる）
npm run parity:check    # 録音と比べる（PARITY_HUB_BIN を変えれば、ほかのバイナリを比べる）
```

場面（`tests/parity/scenarios/*.ts`）は、1 つの試験から 1 つずつ作ります。元は、Go 版の `go/internal` の試験（場面を作ったときの `COMMIT` の時点。初めの場面は `e6c6433`、4rtofl/Gasho.Hub#218 で足した場面は `8e8b50c`。`COMMIT` を進めても、名前の行は変えない）か、消した TypeScript 版の `apps/hub/test` の試験です。`scenario("relay/beta_test.go:72", …)` のように、元の試験のファイルと行で名前を付けます。録音は `recordings/<ファイル>/<行>.json` に置きます。場面のファイルを読み込むと、その場面が流れます。場面を読み込むだけの確かめはできません。node:test が読み込みと同時に流すからです。

Go 版の変わった答えを録音に入れるときは、`COMMIT` をそのコミットに進め、録り直して、録音と一緒にコミットします（Go 版の変更は 4rtofl/Gasho.Hub#218 でまとめて追う）。CI の `parity`（`.github/workflows/parity.yml`）は、まず `COMMIT` の Go 版を、コミットした録音と比べます。そのあと同じ Go 版で録り直して、どの場面も 2 回の録音が同じになるかを確かめます。録り直したファイルは、コミットしたものとは比べません。録音は、受け取ったものと送ったものを見えた順に混ぜて残しますが、その順は走らせるたびに変わるからです。比べるときは、相手ごとに、受け取ったものと送ったものを分けて順を比べます。必須のチェックではありません。流れるのは、手で起動したときと、`tests/parity/`・`scripts/parity-go.ts`・`package.json`・`package-lock.json`・`parity.yml` を変える PR と main への push です。`go/` だけを変える PR では流しません。流しても、同じ `COMMIT` の Go 版を確かめるだけになるからです（4rtofl/Gasho.Hub#206）。比べる前にそろえるもの（時刻・ID・ポートなど）と、場面にしていない試験は、`tests/parity/differences.md` に書きます。落ちた場面が出したものは `tests/parity/.out/` に残ります。CI では artifact に上げます。

性能の測定（4rtofl/Gasho.Epic#788。2 つの gasho-hub を同じ負荷で比べる。たとえば、2 つのコミットの Go 版）は `tests/perf/` にあります。突き合わせの試験と同じく `tests/parity/lib/hub.ts` で起動し、`--a` と `--b` の 2 つのバイナリを、同じマシンで a、b、a、b…と交互に 5 回ずつ測ります。2 つは同じ版の文字列で起動します（`/api/health` と snapshot に版が入るので、違うと `run.ts` は測らずに止まる）。1 回ごとに新しく起動して、次の 14 を測ります。

- `startMs`：`start` から `/api/health` が答えるまで
- `idleRssKb`：作業サーバーとブラウザーがつながり、落ち着いたときのメモリ
- `rttP50Ms`・`rttP99Ms`：ブラウザーの `transcript.get` が作業サーバーに届き、`transcript.page` が戻るまで（3000 回、中央値と 99 パーセンタイル）
- `eventsPerSec`：作業サーバーの `hook` 2000 件を 10 のブラウザーへ配る量（1 秒あたり。9 のブラウザーは、負荷をかける側の 2 つの worker thread に置く）
- `connectP99Ms`：100 のブラウザーが同時につなぎ、snapshot を受け取るまで（99 パーセンタイル）
- `apiReqPerSec`：`/api/health` とブラウザーの `/api/me` を交互に 5000 回、10 ずつ並べて（1 秒あたり。2 つの worker thread から）
- `bigP50Ms`：15 MB の `transcript.page` の往復（30 回の中央値）
- `peakRssKb`：その回のいちばん大きいメモリ
- `cpuMs`：最初の往復から最後の 15 MB までに、Gasho サーバーが使った CPU 時間（負荷の量は決まっているので、同じ仕事に要る CPU）
- `machinesCpuPct`・`machineKb`：作業サーバーが 58 のセッションの一覧（`tests/perf/sessions.ts`。machine を丸ごとで約 72 KB）を、1 つのセッションのトークンを変えながら毎秒 20 回・5 秒（`--machines-per-sec`・`--machines-sec` で変えられる）送り、permessage-deflate を申し出る 10 のブラウザーへ毎回 machine を丸ごと配るあいだに、Gasho サーバーが使った CPU（1 コアを使い切って 100）と、ブラウザー 1 つの接続に machine 1 つあたりに届いたバイト（KiB。縮めたところは縮めたまま）（4rtofl/Gasho.Epic#924）。ほかの負荷のブラウザーは permessage-deflate を申し出ないので、ほかの項目は圧縮で変わらない
- `binaryKb`・`tarballKb`：バイナリと、リリースの形（`scripts/pack.ts` と同じ）の tarball の大きさ

各回には、測っているあいだの load average、ほかのプロセスが使っていた CPU（コアの数）、Linux では I/O を待っていた時間の割合（PSI）と、負荷をかける側（Node）の CPU と、いちばん忙しかった thread の event loop の使い方も残します。event loop が 90 % を超えた負荷は、その数が Gasho サーバーではなく負荷をかける側の限りかもしれないので、表に出します。Linux はメモリと CPU 時間を `/proc` から、macOS は `ps` から読みます（macOS にはいちばん大きいメモリが無いので、100 ms ごとに読んだうちのいちばん大きいもの）。

```sh
go -C go build -trimpath -ldflags '-s -w' -o bin/perf/gasho-hub ./cmd/gasho-hub   # リリースと同じ形
node --test tests/perf/*.test.ts
node tests/perf/run.ts --a go/bin/perf/gasho-hub --b <比べる gasho-hub>   # 表の名前は --a-label・--b-label（決めなければ a・b）
node tests/perf/compare.ts tests/perf/.out/<時刻>.json   # 表を出し直す
```

`run.ts` は結果を `tests/perf/.out/<時刻>.json`（`--out` で替えられる）に書き、`compare.ts` の表を出します。表は、2 つの中央値と 5 回の幅（いちばん小さい回〜大きい回）を並べ、片方のいちばん悪い回がもう片方のいちばん良い回より良いとき（幅が重ならないとき）だけ、揺れを越える差として印を付けます。比べる値は、ほかの重い処理を止めた同じマシンで測ったものを使います。CI（`perf.yml`）は、手で起動したときと測定を変えるプルリクエストで、linux-x64 と darwin-arm64 の runner で測って表を出しますが、runner は揺れが大きいので落としません。2026-12-15 に Go 版と C# 版を測った結果（C# 版へは移さないと決めた材料）は [perf.md](perf.md) にあります。

### PR を出す前の確かめ

Go は `go/go.mod` の版（1.27）、Node.js は 24 以上を使います。PR を出す前に、[CONTRIBUTING.md](../CONTRIBUTING.md) の次のコマンドを流します（先に `npm ci`）。

```sh
gofmt -l go                          # 何も出なければよい
go -C go vet ./...
GOOS=windows go -C go vet ./internal/hublog
go -C go test -count=1 -race ./...
node --test scripts/*.test.ts scripts/*/*.test.ts
(cd infra/install && npm test)       # install-worker の job と同じ
```

CI（`.github/workflows/ci.yml`）は、ほかに、リリースと同じ形で tarball を作って、runner の home に install.sh で入れることと、Gasho からの更新を確かめます。macOS で確かめることは `.github/workflows/macos.yml` の `darwin-arm64` の job にまとめてあり、PR では流さず、main への push と、手で流したときと、結果の無いコミットをリリースするときに流します。tarball に入れる gasho-plugin-host は、Gasho.Daemon からビルドします（[release.md](release.md)）。CI では `gasho-plugin-host (linux-x64)` の job が 1 回ビルドし、`native (linux-x64)`・`update (linux-x64)` の job が受け取ります。macOS のものは `darwin-arm64` の job の中でビルドします。必須のチェックの一覧は [CONTRIBUTING.md](../CONTRIBUTING.md) にあります。

## 版

gasho-hub の版は `go/internal/version/version.go` の `var Version = "x.y.z"` の行です（`scripts/version.ts` が読み書きする）。1.x で、TS 版（npm の 0.x）の続きです。プルリクエストでは版を変えません。リリースのときに `scripts/release.ts` がビルドの前に書き込み（コミットはしない）、元にしたコミットに `hub-v<版>` の tag を付けます。main には何も push しないので、main のソースの版は古いままです（tag が優先）。

x.y は Gasho のアプリで揃えます（系列。4rtofl/Gasho.Epic#6）。系列は 4rtofl/Gasho.Epic の `versions.json`（`{"series": "1.3", "issue": 6}`：揃える x.y と、その系列にした Gasho.Epic の Issue）にあり、リリースの plan が `https://raw.githubusercontent.com/4rtofl/Gasho.Epic/main/versions.json` から読みます。環境変数 `GASHO_VERSIONS_URL` に URL かファイルを渡すと、そこから読みます（手元で plan を試すとき）。

- 系列が、最後の tag（`hub-v<版>`）の x.y より新しい：`<系列>.0` を出す。このリポジトリに変更が無くても出す。x が上がるとき（1.x → 2.0）も同じ。リリースの文に、系列を上げた Gasho.Epic の Issue を書く
- 同じ：前のリリースからリリースに入るものが変わったときだけ、z を上げる。プルリクエストのラベル（`enhancement` など）では y を上げない
- 古い、または `versions.json` が読めない：plan が止まり、何も出さない

tag がまだ無いときは、ソースの版で出します（x.y が系列と違えば止まる）。

## リリース

配るファイル、署名と公証、公開に要る設定、sub PR の自動マージは [release.md](release.md) にあります。

`.github/workflows/release.yml`（workflow_dispatch で始める。4rtofl/Gasho.Epic の `infra/release-trigger` の Worker が 15 分ごとに起動する）が、main の先頭ではなく、4rtofl/Gasho.Epic の main の submodule `Gasho.Hub` が指すコミット（gitlink）から出します（4rtofl/Gasho.Epic#232）。main にマージしたプルリクエストは、それを取り込む Gasho.Epic のプルリクエストがマージされて gitlink が進んだときに出ます。

gitlink は `https://api.github.com/repos/4rtofl/Gasho.Epic/contents/Gasho.Hub` の `.sha` から読みます（`GH_TOKEN` か `GITHUB_TOKEN` があれば付ける）。環境変数 `GASHO_GITLINK_URL` に http(s) の URL か `file:` の URL（中身は 40 桁の sha か `{"sha": "..."}`）を渡すと、そこから読みます（手元で plan を試すとき）。

- gitlink が読めない、またはこのリポジトリのコミットでない：plan が止まり、何も出さない
- 前の tag が gitlink の祖先でない（gitlink が前の tag より古いとき。切り替えのときなど）：何も出さずに成功で終わり、次の起動でまた見る
- gitlink のコミットがこの決まりより前（その `scripts/release.ts` が `GASHO_GITLINK_URL` を読まない）：plan のあとの job はそのコミットの scripts を動かし、古い scripts は版を main に push するので、何も出さずに成功で終わる
- tag を push したのにリリースを出せなかった版があれば、gitlink より先に、その tag から出す

1. plan：gitlink と系列（上の「版」）を読み、前の tag から gitlink のコミットまでにリリースに入るもの（`go/go.mod`・`go/go.sum`・`go/cmd`・`go/internal`・リリースの scripts）が変わったかを見て、版を決める。変わっていなければ、gasho-plugin-host に入る Gasho.Daemon のソースも見る（下の「Gasho.Daemon だけの変更で出すリリース」）。続けて、出すコミットの macOS の確かめ（`macos.yml` の `darwin-arm64`）の結果を見る（下の「macOS の確かめとリリース」）
2. native：版を書いて、macOS（Apple シリコン）と Linux（x86_64）の runner で gasho-hub を静的に（cgo を使わずに）ビルドする（`scripts/native.ts`）。macOS のものは Developer ID で署名して公証に通し（`scripts/sign.ts`）、tarball にして確かめる（[release.md の「署名」](release.md#署名)）
3. release：版を書いて Go の試験を流し、tarball・`manifest.json`（`"gashoWeb": true` と、gasho-plugin-host を作った Gasho.Daemon のコミットの `"pluginHost"`）・`install.sh` を作り（`scripts/pack.ts`）、確かめて（`scripts/check-release.ts`）、gitlink のコミットに tag を付けて tag だけを push し、artifact attestations を付けて GitHub Releases に出す

Gasho.Daemon だけの変更で出すリリース（4rtofl/Gasho.Hub#398）：gasho-hub の tarball には、Gasho.Daemon からビルドする gasho-plugin-host が入ります。プラグインの囲い（`wasm-host/`）の直しが gasho-daemon にだけ届くことが無いように、Gasho.Hub に変更が無くても、gasho-plugin-host に入るものが変わったら z を上げて出します。

- 記録：`scripts/plugin-host.ts build` が、ビルドした Gasho.Daemon のコミットと、入った crate（`cargo metadata` で `path` の依存をたどったもの。試験だけの依存は除く）を `gasho-plugin-host.json` に書き、`pack.ts` が `manifest.json` の `pluginHost` に入れる。2 つのマシンのコミットが違うと、リリースは止まる。`curl -fsSL https://gasho.4rtofl.org/hub/latest.json` でも読める
- 判定：plan が、前のリリースの `manifest.json` のコミットと、Gasho.Epic の main の submodule `Gasho.Daemon` が指すコミットを、GitHub の compare API で比べる。記録した crate のフォルダー（`tests/`・`benches/`・`examples/`・`probe/`・`schema/` と、直下の `.md`・`.sh` は除く）、`Cargo.toml`・`Cargo.lock`・`rust-toolchain.toml`・`.cargo/` のどれかが変わっていれば出す。Gasho.Hub に変更があるときは、どのみち出すので比べない
- `Cargo.lock` は、gasho-daemon だけの依存が変わったときも出す。変わることが少なく、直しが届かないより、余計に出るほうがよいため
- 分からないときは出す：コミットのどちらかが無い、前のコミットの続きでない、変わったファイルが多くて一覧が切れている（300 個以上）、前のリリースに記録が無い。記録の無いリリースからは一度だけ出て、次からは、そのリリースの記録と比べる。gitlink のコミットの `pack.ts` が記録を書かないときは、出しても記録が付かず毎回出てしまうので、記録が無いことを理由には出さない
- GitHub が答えないとき（404 のほかの失敗）は、plan が止まり、次の起動でまた見る

macOS の確かめとリリース（4rtofl/Gasho.Epic#1549）：PR では macOS を確かめないので、macOS の確かめが通ったコミットだけを公開します。plan の job の `scripts/macos-result.ts read` が、出すコミットの `macos.yml` の run と、コミットのステータス `macos (release)` を読みます。

- 通っている：そのまま進む
- 落ちている：plan が止まり、何も出さない。main の run の落ちた job を流し直して通るか、gitlink が直したコミットに進むと、次の起動で出る
- 空きを待っている・動いている：この回は何も出さずに成功で終わり、次の起動でまた見る
- 結果が無い（次の push に譲って取り消された、runner が付かなかった）：リリースの macos の job が、`macos.yml` をそのコミットに流す。通るまでビルド（plugin-host と native）を始めないので、確かめに runner が付かない回に、macOS のビルドをして捨てることが無い。結果は、macos-result の job がコミットのステータス `macos (release)` に残し、15 分ごとの起動が同じコミットを確かめ直さないようにする。確かめが通ったあとのビルドに runner が付かなかったときも、次の起動はビルドから始まる。落ちたものを確かめ直すときは、その run の落ちた job を流し直す
- 結果が読めない：plan が止まり、何も出さない

依存のコードが動く macos の job には、Apple の secret も、ステータスを書く権限も渡しません。

Actions の変数 `HUB_PRERELEASE` が `true` のあいだは、pre-release にします。`https://gasho.4rtofl.org/hub/`（`infra/install` の Worker）は、最新のリリースの `install.sh` と `latest.json` を出し、版ごとのファイルを GitHub Releases に渡します。pre-release は `latest` に出ません。

要るもの（人が用意する）：

- `HUB_PRERELEASE`（Variables）：最初は `true`。TS 版からの切り替えを確かめたら外す
- Apple の 6 つの secret（`APPLE_DEVELOPER_ID_P12` など。組織の secret）：macOS の gasho-hub の署名と公証に使う。無ければ ad-hoc 署名のまま出て warning が出る（[release.md の「公開に要る設定」](release.md#公開に要る設定)）

リリースの文には、gitlink を進めた Gasho.Epic のプルリクエスト（わかるとき）と、前のリリースからマージしたプルリクエストを並べます。プルリクエストの本文に「## リリースの文」の節があれば、その中身を「## お知らせ」に写します（上げる人に知らせること：開けるポート、先に通る版など）。

## gasho-daemon とつないで確かめる

`tests/daemon/` は、このソースの gasho-hub と、公開済みの gasho-daemon をつないで確かめます（4rtofl/Gasho.Hub#410）。画面の代わりの client が、アプリと同じ `/api/pair` と `/ws/client` でつなぎ、登録、セッションの起動、指示と返事、許可の確認、gasho-hub の起動し直しを試します。ブラウザーは使いません。CI では、`daemon-e2e (linux-x64)` の job が PR ごとに流します。

```sh
npm ci
go -C go build -o bin/e2e/gasho-hub ./cmd/gasho-hub
node --test tests/daemon/*.test.ts
```

- gasho-daemon は、`https://gasho.4rtofl.org/daemon/` の最新のリリースから、流すマシンのもの（linux-x64・darwin-arm64）を取ります。大きさと SHA-256 がリリースの言うものと違えば、展開せずに落ちます。Rust のビルドは要りません
- エージェントは gasho-daemon のモック（`GASHO_MOCK_AGENTS=1`。Gasho.Daemon の `docs/mock-agents.md`）です。AI もログインも要りません
- 試験ごとに一時フォルダーを作り、空いているポートを使います。そのマシンで動いている gasho-hub・gasho-daemon には触りません。gasho-web が使っていたポートの引き取り（`webport.test.ts`）も、7740 ではなく空いているポートで試します
- 落ちると、gasho-hub と gasho-daemon の両方のログを出します

| 環境変数 | 意味 | 既定 |
|---|---|---|
| `GASHO_E2E_HUB_BIN` | 試す gasho-hub | `go/bin/e2e/gasho-hub` |
| `GASHO_E2E_DAEMON_VERSION` | 取ってくる gasho-daemon の版（`1.128.0` など） | 最新のリリース |
| `GASHO_E2E_DAEMON_BIN` | 自分でビルドした gasho-daemon を使う（取ってこない） | 無し |

## 入れ方と更新の確かめ

CI（`.github/workflows/ci.yml`）と macOS の確かめ（`.github/workflows/macos.yml`）は、リリースと同じ形で tarball を作り、runner の home に入れて確かめます。

- `scripts/check-install.sh`：install.sh。SHA-256 が合わない tarball では何も変えない。ほかのプログラムが IPv4 だけ（`0.0.0.0`）でポートを持っているときは、常駐の設定だけを書いて「使われている」と言い、空いてから始めると動く。入るのは gasho-hub だけで、install.sh は gasho-hub の tarball のほかに何も取りに行かない。入れたあと、gasho-hub が 7742 と 7740 で Gasho サーバーの所と案内のページを答え、7740 では `/api/`・`/ws/` などを答えない
- `scripts/check-update.sh`：Gasho からの更新（`hub.update`、`scripts/hub-client.ts` がアプリの代わりをする）。公開済みの版（`UPDATE_FROM`。今は 1.128.0）を、その install.sh で gasho-web と並べて入れ、このソースの版（1.999.0 として `scripts/next-release.ts` で作る）に上げる。合わないリリースでは何も変えない。起動で失敗する版からは戻る。更新のあいだ、gasho-web は起動し直さず、設定もファイルも変わらない。gasho-web を止めると、gasho-hub が起動し直さずに 7740 を引き取る。最後に「前の版に戻す」で戻り、公開済みの版が gasho-web をまた始める
- `scripts/check-reinstall.sh`：画面を自分で配る版（`SERVES_SCREEN`。1.1.0）から。画面で更新すると、このソースの版は理由を残して 1.1.0 に戻る。install.sh を流すと、登録を残したまま入れ替わる

公開済みの版は、`scripts/published.ts` が `gasho.4rtofl.org` から取り、大きさと SHA-256 を確かめます。それを `scripts/serve-releases.ts` が、このソースの版と一緒に `gasho.4rtofl.org/hub/`・`/web/` と同じ形で配ります。版は `ci.yml` と `macos.yml` の `env` に書いてあります。gasho-web と並んで動いているマシンが残っているあいだ、`UPDATE_FROM` は、gasho-web を一緒に入れる最後の版のままにします。

macOS の runner は少なく、アカウントのリポジトリ全体で取り合います。PR が空きを待って止まっていたので、macOS の確かめは CI と別の `.github/workflows/macos.yml` に分け、PR では流しません（4rtofl/Gasho.Epic#1549）。流すのは、main への push、手で流したとき（`gh workflow run macos.yml -R 4rtofl/Gasho.Hub --ref <ブランチ>`）、結果の無いコミットをリリースするとき（上の「リリース」）で、どれも同じことを全部確かめます。

- macOS で確かめることは 1 つの job（`darwin-arm64`）にまとめ、1 台の runner で順に流す。Go の vet と試験、scripts の試験、gasho-plugin-host のビルド（同じ Gasho.Daemon のコミットのものがキャッシュにあれば省く）、macOS 用のビルド（その場で作る証明書で、hardened runtime を付けて署名する。[release.md の「署名」](release.md#署名)）、両方のマシンのリリースの作成と確かめ、`check-install.sh`、`check-update.sh`、`check-reinstall.sh` の順。3 つの確かめは、どれも gasho-hub と gasho-web の無いマシンを求めるので、あいだで `scripts/ci-darwin-reset.sh` が入れたものを消す（GitHub Actions の macOS の runner でしか動かない）
- Linux 用の gasho-hub は、同じ run の Linux の job（`for darwin-arm64 (linux-x64)`）が先に作って渡す
- 同じブランチの run は、1 つずつ流す（`concurrency`、`cancel-in-progress: false`）。runner の空きを待つ run も止めない（取り消すと列の最後に並び直し、push が続くあいだ始まらなくなる）。その次に控えるものは、最新のコミットの 1 つだけが残り、間のコミットは結果が無いままになる
- 手で流すと、gasho-plugin-host は、そのブランチの PR の題の Epic に合わせて、PR の CI と同じ Gasho.Daemon のコミットからビルドする
- GitHub は、飛ばした job を通ったものとみなす。macOS の job を `ci.yml` に置いて `if` で飛ばすのでなく、PR では始まらない workflow に置くのは、このため。PR で macOS の job が作られないこと、macOS の確かめがどの step も省かないことは、`scripts/ci.test.ts` が確かめる

Linux の runner にはユーザーの systemd が無いので、`scripts/fake-systemd/systemctl`（ユニットを systemd と同じに読み、`INVOCATION_ID` を付けて動かし、失敗したら起動し直す）が代わりをします。macOS は launchd で動かします。

起動で失敗させるのには、`GASHO_HUB_FAIL_ON_START=<版>`（hub.env に書く）を使います。その版は起動するときに失敗します。試しのためのもので、ふだんは使いません。

手元の Linux で流すときは、動いている Gasho に触れないように、`HOME`・`XDG_*` を一時フォルダーに、`GASHO_HUB_PORT`・`GASHO_WEB_PORT` を別のポートに向け（hub.env と web.env に書く）、`XDG_RUNTIME_DIR`・`DBUS_SESSION_BUS_ADDRESS` を外します（本物の `systemctl --user` には届かなくなる）。Docker があれば、コンテナの中で流すほうが簡単です（`docker run --rm --init --user node -v "$PWD:/src:ro" -w /src node:24-bookworm sh scripts/check-install.sh dist/release`）。
