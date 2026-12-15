<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 開発とリリース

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

リリースと同じ形（cgo を使わない静的なバイナリ）は `scripts/native.ts` がビルドします（`native/<マシン>/`。`node scripts/native.ts linux-x64` のように、ほかのマシン向けにもビルドできる）。`GASHO_HUB_IMPL=csharp` を付けると、C# 版をビルドします（リリースには入れない。[csharp/README.md](../csharp/README.md) の「リリースの形」）。`go/bin/` と `native/` は .gitignore に入れてあります。

`hub.db` の版を守るテスト（`go/internal/hubdb`）は、TypeScript 版 0.28.1 の表（`tests/schema/0.28.1.json`）で作った hub.db を開き、行と `user_version` が残るかを確かめます。Node は要りません。

`gasho-hub start` を手元で試すときは、動いている Gasho サーバーのデータベースを使わないように、`HOME`・`XDG_DATA_HOME`・`XDG_CONFIG_HOME`・`GASHO_HUB_PORT` を一時フォルダーと別のポートに向けます。

動作の一致の試験（4rtofl/Gasho.Epic#788。Go 版で録り、C# 版で再生して比べる）は `tests/parity/` にあります。`tests/parity/lib/hub.ts` が、gasho-hub のバイナリを一時フォルダーと空いているポートで起動し、外から（HTTP・WebSocket・コマンドライン）だけ動かします。どちらのバイナリも同じ環境で起動し、どちらかで分かれるところはありません。録るとき（`PARITY_MODE=record`）は `PARITY_RECORD_BIN`（Go 版）を、比べるときは `PARITY_HUB_BIN` を動かし、どちらも決めなければ `go/bin/parity/gasho-hub` です。`Hub.create({ bin })` で、ほかのバイナリも動かせます（`tests/perf` が 2 つを交互に動かす）。

録音は、`tests/parity/recordings/COMMIT` に書いたコミットの Go 版で録ります（今は `8e8b50c`）。録り直すまでは、main の `go/` が変わっても、録音と比べる Go 版はこのコミットのままです（4rtofl/Gasho.Hub#206）。`npm run parity:build-go`（`scripts/parity-go.ts`）が、このコミットの `go/` を git から `target/parity-go/<コミット>/` に取り出し（手元の clone に無ければ origin から取ってくる）、`go/bin/parity/gasho-hub` にビルドします。録音は Gasho サーバーの版を、どこに出ても `<hub-version>` に置き換えます。1.0.0 は試験のプラグインの版と同じなので、試験の Go 版は、版を `1.0.0-dev` にしてビルドします（`-ldflags -X` で渡すので、ソースは変えない）。

```sh
npm run parity:build-go # COMMIT の Go 版を go/bin/parity/gasho-hub にビルドする
npm run parity:lib      # 起動して /api/health が答え、止めると後が残らない
npm run parity:record   # 場面をすべて録る（場面ごとに 2 回流し、同じでなければ落ちる）
npm run parity:check    # 録音と比べる（PARITY_HUB_BIN を変えれば、ほかのバイナリを比べる）
```

場面（`tests/parity/scenarios/*.ts`）は、1 つの試験から 1 つずつ作ります。元は、Go 版の `go/internal` の試験（場面を作ったときの `COMMIT` の時点。初めの場面は `e6c6433`、4rtofl/Gasho.Hub#218 で足した場面は `8e8b50c`。`COMMIT` を進めても、名前の行は変えない）か、消した TypeScript 版の `apps/hub/test` の試験です。`scenario("relay/staging_test.go:24", …)` のように、元の試験のファイルと行で名前を付けます。録音は `recordings/<ファイル>/<行>.json` に置きます。場面のファイルを読み込むと、その場面が流れます。場面を読み込むだけの確かめはできません。node:test が読み込みと同時に流すからです。

Go 版の変わった答えを録音に入れるときは、`COMMIT` をそのコミットに進め、録り直して、録音と一緒にコミットします（Go 版の変更は 4rtofl/Gasho.Hub#218 でまとめて追う）。CI の `parity`（`.github/workflows/parity.yml`）は、まず `COMMIT` の Go 版を、コミットした録音と比べます。そのあと同じ Go 版で録り直して、どの場面も 2 回の録音が同じになるかを確かめます。録り直したファイルは、コミットしたものとは比べません。録音は、受け取ったものと送ったものを見えた順に混ぜて残しますが、その順は走らせるたびに変わるからです。比べるときは、相手ごとに、受け取ったものと送ったものを分けて順を比べます。必須のチェックではありません。流れるのは、手で起動したときと、`csharp/`・`tests/parity/`・`scripts/parity-go.ts`・`scripts/parity-csharp.ts`・`scripts/native.ts`・`global.json`・`package.json`・`package-lock.json`・`parity.yml` を変える PR と main への push です。`go/` だけを変える PR では流しません。流しても、同じ `COMMIT` の Go 版を確かめるだけになるからです（4rtofl/Gasho.Hub#206）。比べる前にそろえるもの（時刻・ID・ポートなど）と、Go 版と C# 版のわざとの違いは、`tests/parity/differences.md` に書きます。落ちた場面が出したものは `tests/parity/.out/` に残ります。CI では artifact に上げます。

C# 版を比べる job（`parity (csharp)`）は、npm の script `parity:build-csharp`（`scripts/parity-csharp.ts`）で C# 版をビルドして流します。`csharp/` かこの script が無いときは、飛ばして成功で終えます。script は、次の形でビルドします。

- リリースと同じ NativeAOT の publish（`dotnet publish -c Release -r linux-x64`、`PublishAot`）にする。trim や AOT でふるまいが変わるところも、突き合わせで見つけるため
- 版は、Go 版と同じく `1.0.0-dev` にする（`tests/perf` は、2 つの版がそろっていないと測らない）
- できたバイナリは `csharp/bin/parity/gasho-hub` に置く（git には入れない）
- ビルドのときに Go 版から読むもの（Beta 機能の一覧 `go/internal/beta/features.json`）は、main の `go/` ではなく、`tests/parity/recordings/COMMIT` のコミットのものを渡す（`git show <コミット>:go/internal/beta/features.json` を `target/parity-csharp/` に書き、`-p:BetaFeaturesFile` で渡す。`scripts/parity-go.ts` の `parityCommit()` がコミットを読み、`haveCommit()` が手元に無いコミットを取ってくる）。録音を作った Go 版と同じ一覧で比べるため

```sh
npm run parity:build-csharp
PARITY_HUB_BIN=csharp/bin/parity/gasho-hub npm run parity:check
```

性能の測定（4rtofl/Gasho.Epic#788。Go 版と C# 版を同じ負荷で比べる）は `tests/perf/` にあります。突き合わせの試験と同じく `tests/parity/lib/hub.ts` で起動し、`--a` と `--b` の 2 つのバイナリを、同じマシンで a、b、a、b…と交互に 5 回ずつ測ります。2 つは同じ版の文字列で起動します（`/api/health` と snapshot に版が入るので、違うと `run.ts` は測らずに止まる）。1 回ごとに新しく起動して、次の 12 を測ります。

- `startMs`：`start` から `/api/health` が答えるまで
- `idleRssKb`：作業サーバーとブラウザーがつながり、落ち着いたときのメモリ
- `rttP50Ms`・`rttP99Ms`：ブラウザーの `transcript.get` が作業サーバーに届き、`transcript.page` が戻るまで（3000 回、中央値と 99 パーセンタイル）
- `eventsPerSec`：作業サーバーの `hook` 2000 件を 10 のブラウザーへ配る量（1 秒あたり。9 のブラウザーは、負荷をかける側の 2 つの worker thread に置く）
- `connectP99Ms`：100 のブラウザーが同時につなぎ、snapshot を受け取るまで（99 パーセンタイル）
- `apiReqPerSec`：`/api/health` とブラウザーの `/api/me` を交互に 5000 回、10 ずつ並べて（1 秒あたり。2 つの worker thread から）
- `bigP50Ms`：15 MB の `transcript.page` の往復（30 回の中央値）
- `peakRssKb`：その回のいちばん大きいメモリ
- `cpuMs`：最初の往復から最後の 15 MB までに、Gasho サーバーが使った CPU 時間（負荷の量は決まっているので、同じ仕事に要る CPU）
- `binaryKb`・`tarballKb`：バイナリと、リリースの形（`scripts/pack.ts` と同じ）の tarball の大きさ

各回には、測っているあいだの load average、ほかのプロセスが使っていた CPU（コアの数）、Linux では I/O を待っていた時間の割合（PSI）と、負荷をかける側（Node）の CPU と、いちばん忙しかった thread の event loop の使い方も残します。event loop が 90 % を超えた負荷は、その数が Gasho サーバーではなく負荷をかける側の限りかもしれないので、表に出します。Linux はメモリと CPU 時間を `/proc` から、macOS は `ps` から読みます（macOS にはいちばん大きいメモリが無いので、100 ms ごとに読んだうちのいちばん大きいもの）。

```sh
# リリースと同じ形で、版を 1.0.0-dev にする
CGO_ENABLED=0 go -C go build -trimpath -ldflags '-s -w -X github.com/4rtofl/Gasho.Hub/go/internal/version.Version=1.0.0-dev' -o bin/perf/gasho-hub ./cmd/gasho-hub
dotnet publish csharp/src/GashoHub -c Release -r linux-x64 -o target/perf-csharp -p:GoVersion=1.0.0-dev   # clang が要る
node --test tests/perf/*.test.ts
node tests/perf/run.ts --a go/bin/perf/gasho-hub --b target/perf-csharp/gasho-hub --a-label go --b-label csharp
node tests/perf/compare.ts tests/perf/.out/<時刻>.json   # 表を出し直す
```

`run.ts` は結果を `tests/perf/.out/<時刻>.json`（`--out` で替えられる）に書き、`compare.ts` の表を出します。表は、2 つの中央値と 5 回の幅（いちばん小さい回〜大きい回）を並べ、片方のいちばん悪い回がもう片方のいちばん良い回より良いとき（幅が重ならないとき）だけ、揺れを越える差として印を付けます。比べる値は、ほかの重い処理を止めた同じマシンで測ったものを使います。CI（`perf.yml`）は、手で起動したときと測定を変えるプルリクエストで、linux-x64 と darwin-arm64 の runner で、Go 版（`--a`）と C# 版（`--b`）をどちらもリリースと同じ形（Go は静的、C# は NativeAOT の `-c Release`）、版を `1.0.0-dev`、Beta 機能の一覧をそのコミットのものにしてビルドし、測って表を出しますが、runner は揺れが大きいので落としません。Linux の C# 版は 2 つを、別の runner で 1 組ずつ測ります。glibc にリンクしたもの（`perf (linux-x64)`。`scripts/native.ts` と同じで、glibc 2.38 以上が要る）と、musl で静的にしたもの（`perf (linux-musl-x64)`。ci.yml の `csharp (probe)` と同じく、.NET の Alpine の SDK のイメージの中で、OpenSSL も入れてビルドする。4rtofl/Gasho.Hub#205 が、C# 版のリリースの形として出した案）です。この 2 つの C# 版のバイナリは artifact の `perf-bin-linux-x64` と `perf-bin-linux-musl-x64` に上げるので、clang の無いマシンでも、それを落として測れます（`gh run download <run> -n perf-bin-linux-x64 -D <フォルダー>`。artifact では実行の権限が落ちるので、`chmod +x` する。glibc の版は、runner の Ubuntu の glibc より古いマシンでは動かない）。これまでに測った結果は [perf.md](perf.md) にあります。

C# 版の gasho-hub（4rtofl/Gasho.Epic#788）は `csharp/` にあり、まだリリースに入れていません。ビルドと試験、決まり（フォルダーと名前空間、型の写し方、ほかの作業の受け持ち）は [csharp/README.md](../csharp/README.md) にあります。CI の `csharp` の job が、ビルド（警告はすべてエラー）と試験、linux-x64 の NativeAOT の publish（trim と AOT の警告が 0）、Go 版と hub.db を交互に開く確かめ、`/api/health` が Go 版と同じ形で答えるかを流します。`install.sh (csharp, linux-x64)` と `update (csharp, linux-x64)` の job は、C# 版をリリースと同じ形の tarball にして（`GASHO_HUB_IMPL=csharp`：[csharp/README.md](../csharp/README.md) の「リリースの形」）、`scripts/check-install.sh` と `scripts/check-update.sh` を流します。`csharp (probe)` の job は、4rtofl/Gasho.Hub#205 の試作の測定（.NET 11 と 10 の比べ、glibc と OpenSSL の依存、ディストリごとの起動、古い glibc に向けたビルド、musl の静的なビルド）を job の summary に出します。動かなかったことも結果なので、どの手順が失敗しても job は通ります。`darwin-arm64` の job も、C# 版に触れる PR では osx-arm64 の publish を流します（Go 版に触れない PR では、Go の手順を飛ばす）。

```sh
dotnet build csharp
dotnet test csharp
```

## 版

gasho-hub の版は `go/internal/version/version.go` の `var Version = "x.y.z"` の行です（`scripts/version.ts` が読み書きする）。1.x で、TS 版（npm の 0.x）の続きです。プルリクエストでは版を変えません。リリースのときに `scripts/release.ts` がビルドの前に書き込み（コミットはしない）、元にしたコミットに `hub-v<版>` の tag を付けます。main には何も push しないので、main のソースの版は古いままです（tag が優先）。

x.y は Gasho のアプリで揃えます（系列。4rtofl/Gasho.Epic#6）。系列は 4rtofl/Gasho.Epic の `versions.json`（`{"series": "1.3", "issue": 6}`：揃える x.y と、その系列にした Gasho.Epic の Issue）にあり、リリースの plan が `https://raw.githubusercontent.com/4rtofl/Gasho.Epic/main/versions.json` から読みます。環境変数 `GASHO_VERSIONS_URL` に URL かファイルを渡すと、そこから読みます（手元で plan を試すとき）。

- 系列が、最後の tag（`hub-v<版>`）の x.y より新しい：`<系列>.0` を出す。このリポジトリに変更が無くても出す。x が上がるとき（1.x → 2.0）も同じ。リリースの文に、系列を上げた Gasho.Epic の Issue を書く
- 同じ：前のリリースからリリースに入るものが変わったときだけ、z を上げる。プルリクエストのラベル（`enhancement` など）では y を上げない
- 古い、または `versions.json` が読めない：plan が止まり、何も出さない

tag がまだ無いときは、ソースの版で出します（x.y が系列と違えば止まる）。

## リリース

`.github/workflows/release.yml`（workflow_dispatch で始める。4rtofl/Gasho.Epic の `infra/release-trigger` の Worker が 15 分ごとに起動する）が、main の先頭ではなく、4rtofl/Gasho.Epic の main の submodule `Gasho.Hub` が指すコミット（gitlink）から出します（4rtofl/Gasho.Epic#232）。main にマージしたプルリクエストは、それを取り込む Gasho.Epic のプルリクエストがマージされて gitlink が進んだときに出ます。

gitlink は `https://api.github.com/repos/4rtofl/Gasho.Epic/contents/Gasho.Hub` の `.sha` から読みます（`GH_TOKEN` か `GITHUB_TOKEN` があれば付ける）。環境変数 `GASHO_GITLINK_URL` に http(s) の URL か `file:` の URL（中身は 40 桁の sha か `{"sha": "..."}`）を渡すと、そこから読みます（手元で plan を試すとき）。

- gitlink が読めない、またはこのリポジトリのコミットでない：plan が止まり、何も出さない
- 前の tag が gitlink の祖先でない（gitlink が前の tag より古いとき。切り替えのときなど）：何も出さずに成功で終わり、次の起動でまた見る
- gitlink のコミットがこの決まりより前（その `scripts/release.ts` が `GASHO_GITLINK_URL` を読まない）：plan のあとの job はそのコミットの scripts を動かし、古い scripts は版を main に push するので、何も出さずに成功で終わる
- tag を push したのにリリースを出せなかった版があれば、gitlink より先に、その tag から出す

1. plan：gitlink と系列（上の「版」）を読み、前の tag から gitlink のコミットまでにリリースに入るもの（`go/go.mod`・`go/go.sum`・`go/cmd`・`go/internal`・リリースの scripts）が変わったかを見て、版を決める
2. native：版を書いて、macOS（Apple シリコン）と Linux（x86_64）の runner で gasho-hub を静的に（cgo を使わずに）ビルドする（`scripts/native.ts`）
3. release：版を書いて Go の試験を流し、tarball・`manifest.json`（`"gashoWeb": true`）・`install.sh` を作り（`scripts/pack.ts`）、確かめて（`scripts/check-release.ts`）、gitlink のコミットに tag を付けて tag だけを push し、artifact attestations を付けて GitHub Releases に出す

Actions の変数 `HUB_PRERELEASE` が `true` のあいだは、pre-release にします。`https://gasho.4rtofl.org/hub/`（`infra/install` の Worker）は、最新のリリースの `install.sh` と `latest.json` を出し、版ごとのファイルを GitHub Releases に渡します。pre-release は `latest` に出ません。

要るもの（人が用意する）：

- `HUB_PRERELEASE`（Variables）：最初は `true`。TS 版からの切り替えを確かめたら外す

リリースの文には、gitlink を進めた Gasho.Epic のプルリクエスト（わかるとき）と、前のリリースからマージしたプルリクエストを並べます。プルリクエストの本文に「## リリースの文」の節があれば、その中身を「## お知らせ」に写します（上げる人に知らせること：開けるポート、先に通る版など）。

## 画面

1.2.0 から、リリースに画面は入りません。画面は gasho-web（[Gasho.Web](https://github.com/4rtofl/Gasho.Web)）が自分のリリースで配ります（4rtofl/Gasho.Epic#4、Gasho.Hub#29）。install.sh と更新の確かめで入れる gasho-web は、`tests/gasho-web/COMMIT` に書いた Gasho.Web のコミットです。`scripts/gasho-web.ts` が、そのコミットの scripts で、画面の代わりの `index.html` を入れたリリースを `dist/web-releases/<版>/` に作ります。

```sh
node scripts/gasho-web.ts      # GASHO_WEB_REPO=<clone のパス> で、手元の clone から取れる。go が要る
```

## 入れ方と更新の確かめ

CI（`.github/workflows/ci.yml`）は、リリースと同じ形で tarball を作り、runner の home に入れて確かめます。

- `scripts/check-install.sh`：install.sh。SHA-256 が合わない tarball では何も変えない。ほかのプログラムが IPv4 だけ（`0.0.0.0`）でポートを持っているときは、常駐の設定だけを書いて「使われている」と言い、空いてから始めると動く。gasho-web のリリースが無いときは、gasho-hub を入れたまま gasho-web の入れ方を出して 1 で終わり、もう一度流すと gasho-web を入れる。入れたあと、gasho-web が 7740 で画面を配って gasho-hub のポートを言い、gasho-hub は 7742 で gasho-web へのリンクを出す
- `scripts/check-update.sh`：Gasho からの更新（`hub.update`、`scripts/hub-client.ts` がブラウザーの代わりをする）。1.1.0（`hub-v1.1.0` の tag から `scripts/next-release.ts --from-ref` で作る。画面は代わりのもの）と、このソースの版（1.2.0 として作る）と、gasho-web のリリースを、`scripts/serve-releases.ts` で `gasho.4rtofl.org/hub/`・`/web/` と同じ形に出す。合わないリリースと、gasho-web が無いときは何も変えない。gasho-web がほかのポートを言うときは、試しの期間に gasho-web を止めて 1.1.0 に戻り、1.1.0 がまた画面を配る。1.2.0 に上がると 7742 に移り、gasho-web が 7740 で画面を配る。起動で失敗する 1.1.0 へは、gasho-web を止めてから移り、1.2.0 に戻って gasho-web を始め直す。「前の版に戻す」では gasho-web を止め、1.1.0 が取り直さずに画面を配る

macOS の runner は少なく、アカウントのリポジトリ全体で取り合うので、macOS で確かめることは 1 つの job（`darwin-arm64`）にまとめ、1 台の runner で順に流します。Go の vet と試験、scripts の試験、macOS 用のビルド、両方のマシンのリリース（Linux 用は `native (linux-x64)` の job から受け取る）の作成と確かめ、`check-install.sh`、`check-update.sh` の順です。2 つの確かめは、どれも gasho-hub と gasho-web の無いマシンを求めるので、あいだで `scripts/ci-darwin-reset.sh` が入れたものを消します（CI の macOS の runner でしか動かない）。gasho-hub 自身・リリースの scripts・`tests/gasho-web/`・`package*.json`・`ci.yml` のどれにも触れないプルリクエストでは、この job を飛ばします（`changes` の job が決める。飛ばした job は、必須のチェックでは通ったものとみなされる）。main への push では、いつも流します。

Linux の runner にはユーザーの systemd が無いので、`scripts/fake-systemd/systemctl`（ユニットを systemd と同じに読み、`INVOCATION_ID` を付けて動かし、失敗したら起動し直す）が代わりをします。macOS は launchd で動かします。

起動で失敗させるのには、`GASHO_HUB_FAIL_ON_START=<版>`（hub.env に書く）を使います。その版は起動するときに失敗します。試しのためのもので、ふだんは使いません。

手元の Linux で流すときは、動いている Gasho に触れないように、`HOME`・`XDG_*` を一時フォルダーに、`GASHO_HUB_PORT`・`GASHO_WEB_PORT` を別のポートに向け（hub.env と web.env に書く）、`XDG_RUNTIME_DIR`・`DBUS_SESSION_BUS_ADDRESS` を外します（本物の `systemctl --user` には届かなくなる）。
