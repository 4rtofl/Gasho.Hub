# 開発とリリース

## ビルドと試験

gasho-hub は Laravel Go で作っています（#13。公開した 1.0.0 だけは Laravel Rust で作った版）。コードは `go/` の下にあり（`go/go.mod`、`go.laravel.com` は `v0.2.0` に固定し、`go.sum` もコミットする）、Go は `go/go.mod` の版（1.27）を使います。CI（`ci.yml` の `go` の job）も同じことをします。

```sh
cd go
gofmt -l .                     # 何も出なければよい
go vet ./...
go test -race ./...            # internal/hubdb は Node 24 で tests/hub-db/seed.ts を動かす
go build -o bin/gasho-hub ./cmd/gasho-hub
cd ..
npm ci && node --test scripts/*.test.ts scripts/*/*.test.ts   # リリースの scripts
```

リリースと同じ形（cgo を使わない静的なバイナリ）は `scripts/native.ts` がビルドします（`native/<マシン>/`。`node scripts/native.ts linux-x64` のように、ほかのマシン向けにもビルドできる）。`go/bin/` と `native/` は .gitignore に入れてあります。

`hub.db` の版を守るテスト（`go/internal/hubdb`）は、`HUB_DB_DIR` に DB を置いて TypeScript 版の側に開かせます。

```sh
(cd go && HUB_DB_DIR=/tmp/hub-db go test -count=1 ./internal/hubdb/)
HUB_DB_DIR=/tmp/hub-db npm run hub-db:test
```

動作の一致の試験（TypeScript 版の記録と比べる）は `tests/parity/` にあります。`npm run parity:check` は `go/bin/parity/gasho-hub` を動かします（`PARITY_HUB_BIN` で替えられる）。`PARITY_IMPL=ts` を付けると TypeScript 版と比べ、記録（`npm run parity:record`）はいつも TypeScript 版で取ります。

記録は Gasho サーバーの版を、どこに出ても `<hub-version>` に置き換えます。1.0.0 は試験のプラグインの版と同じなので、試験の Gasho サーバーは CI（parity.yml）と同じく、版を `1.0.0-dev` にしてビルドします（`-ldflags -X` で渡すので、ソースは変えない）。

```sh
(cd go && go build -ldflags '-X github.com/4rtofl/Gasho.Hub/go/internal/version.Version=1.0.0-dev' -o bin/parity/gasho-hub ./cmd/gasho-hub)
npm run parity:check
```

性能の測定（#13 の「合格の線」：TypeScript 版より悪くない）は `tests/perf/` にあります。突き合わせの試験と同じく、Gasho サーバーを一時フォルダーと空いているポートで起動し、`PARITY_IMPL=ts` で TypeScript 版を、`PARITY_HUB_BIN` で測る gasho-hub を選びます。1 回ごとに新しく起動して次を測り、5 回の中央値を `tests/perf/.out/` に書きます（Linux だけ。メモリーは `/proc` から読む）。

- `startMs`：`start` から `/api/health` が答えるまで
- `idleRssKb`：作業サーバーとブラウザーがつながり、落ち着いたときのメモリー
- `rttP50Ms`・`rttP99Ms`：ブラウザーの `transcript.get` が作業サーバーに届き、`transcript.page` が戻るまで（3000 回、中央値と 99 パーセンタイル）
- `eventsPerSec`：作業サーバーの `hook` 2000 件を 10 のブラウザーへ配る量（1 秒あたり）
- `bigP50Ms`：15 MB の `transcript.page` の往復（30 回の中央値）
- `peakRssKb`：その回のいちばん大きいメモリー

```sh
PARITY_IMPL=ts npm run perf:run -- --out /tmp/ts.json
(cd go && go build -trimpath -ldflags='-s -w' -o bin/release/gasho-hub ./cmd/gasho-hub)
PARITY_HUB_BIN=$PWD/go/bin/release/gasho-hub npm run perf:run -- --out /tmp/go.json
npm run perf:compare -- /tmp/ts.json /tmp/go.json
```

`perf:compare` は、どの中央値も 1 つ目より 10 % を超えて悪くなければ 0 で、超えたもの、または別のマシンで測ったものがあれば 1 で終わります。中継の遅延（`rttP50Ms`・`rttP99Ms`・`bigP50Ms`）は、0.5 ms を超えて悪いときだけ数えます。小さなメッセージの往復は 0.2 ms ほどで、同じ TypeScript 版を 5 回ずつ測っても中央値が 17〜39 % ずれるためです。合格の線は、同じマシンで、ほかの重い処理を止めて測った結果で見ます。CI（perf.yml）は、手で起動したときと測定を変えるプルリクエストで、TypeScript 版と Laravel Go 版を同じ runner で測って比べますが、runner は揺れが大きいので、結果は表に出すだけで落としません。

`gasho-hub start` を手元で試すときは、動いている Gasho サーバーのデータベースを使わないように、`HOME`・`XDG_DATA_HOME`・`XDG_CONFIG_HOME`・`GASHO_HUB_PORT` を一時フォルダーと別のポートに向けます。

## 版

gasho-hub の版は `go/internal/version/version.go` の `var Version = "x.y.z"` の行です（`scripts/version.ts` が読み書きする）。1.x で、TS 版（npm の 0.x）の続きです。プルリクエストでは版を変えません。リリースのときに `scripts/release.ts` が書いて、main にコミットし、`hub-v<版>` の tag を付けます。

前のリリースからマージされたプルリクエストに `enhancement` のラベルがあれば y を、無ければ z を上げます。tag がまだ無いときは、ソースの版（1.0.0）で出します。

## リリース

`.github/workflows/release.yml`（workflow_dispatch で始める）が、main から出します。

1. plan：前の tag からリリースに入るもの（`go/go.mod`・`go/go.sum`・`go/cmd`・`go/internal`・リリースの scripts）が変わったかを見て、版を決める
2. native：版を書いて、macOS（Apple シリコン）と Linux（x86_64）の runner で gasho-hub を静的に（cgo を使わずに）ビルドする（`scripts/native.ts`）
3. release：版を書いて Go の試験を流し、tarball・`manifest.json`（`"gashoWeb": true`）・`install.sh` を作り（`scripts/pack.ts`）、確かめて（`scripts/check-release.ts`）、版のコミットと tag を push し、artifact attestations を付けて GitHub Releases に出す

Actions の変数 `HUB_PRERELEASE` が `true` のあいだは、pre-release にします。`https://gasho.4rtofl.org/hub/`（`infra/install` の Worker）は、最新のリリースの `install.sh` と `latest.json` を出し、版ごとのファイルを GitHub Releases に渡します。pre-release は `latest` に出ません。

要るもの（人が用意する）：

- `RELEASE_DEPLOY_KEY`（Secrets）：main に版のコミットと tag を push するための、書き込みのできるデプロイキーの秘密鍵。ruleset でデプロイキーに main への直接の push を許す
- `HUB_PRERELEASE`（Variables）：最初は `true`。TS 版からの切り替えを確かめたら外す

リリースの文には、前のリリースからマージしたプルリクエストを並べます。プルリクエストの本文に「## リリースの文」の節があれば、その中身を「## お知らせ」に写します（上げる人に知らせること：開けるポート、先に通る版など）。

## 画面

1.2.0 から、リリースに画面は入りません。画面は gasho-web（[Gasho.Web](https://github.com/4rtofl/Gasho.Web)）が自分のリリースで配ります（4rtofl/Gasho.Epic#4、Gasho.Hub#29）。install.sh と更新の確かめで入れる gasho-web は、`tests/gasho-web/COMMIT` に書いた Gasho.Web のコミットです。`scripts/gasho-web.ts` が、そのコミットの scripts で、画面の代わりの `index.html` を入れたリリースを `dist/web-releases/<版>/` に作ります。

```sh
node scripts/gasho-web.ts      # GASHO_WEB_REPO=<clone のパス> で、手元の clone から取れる。go が要る
```

## 入れ方と更新の確かめ

CI（`.github/workflows/ci.yml`）は、リリースと同じ形で tarball を作り、runner の home に入れて確かめます。

- `scripts/check-install.sh`：install.sh。SHA-256 が合わない tarball では何も変えない。ほかのプログラムが IPv4 だけ（`0.0.0.0`）でポートを持っているときは、常駐の設定だけを書いて「使われている」と言い、空いてから始めると動く。gasho-web のリリースが無いときは、gasho-hub を入れたまま gasho-web の入れ方を出して 1 で終わり、もう一度流すと gasho-web を入れる。入れたあと、gasho-web が 7740 で画面を配って gasho-hub のポートを言い、gasho-hub は 7742 で gasho-web へのリンクを出す。`--from-ts` は、TS 版（`tests/parity/ts-hub/COMMIT` の 4rtofl/Gasho からビルドした 0.x を、TS 版自身の `service install` で常駐させたもの、`scripts/ts-hub-package.ts`。画面は代わりのもの）から切り替えようとして、gasho-web が用意されていないので TS 版に戻る（1）
- `scripts/check-update.sh`：Gasho からの更新（`hub.update`、`scripts/hub-client.ts` がブラウザーの代わりをする）。1.1.0（`hub-v1.1.0` の tag から `scripts/next-release.ts --from-ref` で作る。画面は代わりのもの）と、このソースの版（1.2.0 として作る）と、gasho-web のリリースを、`scripts/serve-releases.ts` で `gasho.4rtofl.org/hub/`・`/web/` と同じ形に出す。合わないリリースと、gasho-web が無いときは何も変えない。gasho-web がほかのポートを言うときは、試しの期間に gasho-web を止めて 1.1.0 に戻り、1.1.0 がまた画面を配る。1.2.0 に上がると 7742 に移り、gasho-web が 7740 で画面を配る。起動で失敗する 1.1.0 へは、gasho-web を止めてから移り、1.2.0 に戻って gasho-web を始め直す。「前の版に戻す」では gasho-web を止め、1.1.0 が取り直さずに画面を配る

macOS の runner は少なく、アカウントのリポジトリ全体で取り合うので、macOS で確かめることは 1 つの job（`darwin-arm64`）にまとめ、1 台の runner で順に流します。Go の vet と試験、scripts の試験、macOS 用のビルド、両方のマシンのリリース（Linux 用は `native (linux-x64)` の job から受け取る）の作成と確かめ、`check-install.sh`、`check-install.sh --from-ts`、`check-update.sh` の順です。3 つの確かめは、どれも gasho-hub と gasho-web の無いマシンを求めるので、あいだで `scripts/ci-darwin-reset.sh` が入れたものを消します（CI の macOS の runner でしか動かない）。gasho-hub 自身・リリースの scripts・`tests/gasho-web/`・`tests/parity/ts-hub/`・`package*.json`・`ci.yml` のどれにも触れないプルリクエストでは、この job を飛ばします（`changes` の job が決める。飛ばした job は、必須のチェックでは通ったものとみなされる）。main への push では、いつも流します。

Linux の runner にはユーザーの systemd が無いので、`scripts/fake-systemd/systemctl`（ユニットを systemd と同じに読み、`INVOCATION_ID` を付けて動かし、失敗したら起動し直す）が代わりをします。macOS は launchd で動かします。

起動で失敗させるのには、`GASHO_HUB_FAIL_ON_START=<版>`（hub.env に書く）を使います。その版は起動するときに失敗します。試しのためのもので、ふだんは使いません。

手元の Linux で流すときは、動いている Gasho に触れないように、`HOME`・`XDG_*` を一時フォルダーに、`GASHO_HUB_PORT`・`GASHO_WEB_PORT` を別のポートに向け（hub.env と web.env に書く）、`XDG_RUNTIME_DIR`・`DBUS_SESSION_BUS_ADDRESS` を外します（本物の `systemctl --user` には届かなくなる）。
