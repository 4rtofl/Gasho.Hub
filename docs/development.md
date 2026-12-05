# 開発とリリース

## ビルドと試験

```sh
cargo build
cargo fmt --all --check
cargo clippy --all-targets --locked -- -D warnings
cargo test --locked
npm ci && node --test scripts/*.test.ts scripts/*/*.test.ts   # リリースの scripts
```

動作の一致の試験（TypeScript 版の記録と比べる）は `tests/parity/` にあります。

記録は Gasho サーバーの版を、どこに出ても `<hub-version>` に置き換えます。ソースの版（1.0.0）は試験のプラグインの版と同じなので、試験の Gasho サーバーは CI（parity.yml）と同じく `1.0.0-dev` でビルドします（`src/lib.rs` はあとで戻す）。

```sh
sed -i 's/^pub const VERSION: &str = ".*";$/pub const VERSION: \&str = "1.0.0-dev";/' src/lib.rs
CARGO_TARGET_DIR=target/parity-build cargo build --release
git checkout src/lib.rs
PARITY_IMPL=rust PARITY_HUB_BIN=$PWD/target/parity-build/release/gasho-hub npm run parity:check
```

### Laravel Go 版（`go/`、#13）

gasho-hub を Laravel Go で作り直しているところです（#13）。Go 版のコードは `go/` の下にあり（`go/go.mod`、`go.laravel.com` は `v0.2.0` に固定し、`go.sum` もコミットする）、Rust 版とは別にビルドと試験をします。Go は `go/go.mod` の版（1.27）を使います。CI（`ci.yml` の `go` の job）も同じことをします。

```sh
cd go
gofmt -l .                     # 何も出なければよい
go vet ./...
go test ./...                  # internal/hubdb は Node 24 で tests/hub-db/seed.ts を動かす
go build -o bin/gasho-hub ./cmd/gasho-hub
```

リリースと同じ形（cgo を使わない静的なバイナリ）は、`GOOS`・`GOARCH` を変えてビルドします。`go/bin/` は .gitignore に入れてあります。

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o bin/linux-x64/gasho-hub ./cmd/gasho-hub
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags='-s -w' -o bin/darwin-arm64/gasho-hub ./cmd/gasho-hub
```

`hub.db` の版を守るテスト（`go/internal/hubdb`）は、Rust 版の `tests/hub_db.rs` と同じく、`HUB_DB_DIR` に DB を置いて TypeScript 版の側に開かせます。

```sh
(cd go && HUB_DB_DIR=/tmp/hub-db-go go test -count=1 ./internal/hubdb/)
HUB_DB_DIR=/tmp/hub-db-go npm run hub-db:test
```

突き合わせの試験は `PARITY_IMPL=go` で Go 版を選びます。Go 版で通る場面の一覧は `tests/parity/go-ported.txt` で（Rust 版の `ported.txt` とは別）、載った場面だけを流します（`PARITY_ALL=1` で全部）。版は Rust 版と同じく `1.0.0-dev` にしてビルドします（Go 版は `-ldflags -X` で渡すので、ソースは変えない）。

```sh
(cd go && go build -ldflags '-X github.com/4rtofl/Gasho.Hub/go/internal/version.Version=1.0.0-dev' -o bin/parity/gasho-hub ./cmd/gasho-hub)
PARITY_IMPL=go PARITY_HUB_BIN=$PWD/go/bin/parity/gasho-hub npm run parity:check
```

性能の測定（#13 の「合格の線」：TypeScript 版より悪くない）は `tests/perf/` にあります。突き合わせの試験と同じく、Gasho サーバーを一時フォルダーと空いているポートで起動し、`PARITY_IMPL`・`PARITY_HUB_BIN` で差し替えます。1 回ごとに新しく起動して次を測り、5 回の中央値を `tests/perf/.out/` に書きます（Linux だけ。メモリーは `/proc` から読む）。

- `startMs`：`start` から `/api/health` が答えるまで
- `idleRssKb`：作業サーバーとブラウザーがつながり、落ち着いたときのメモリー
- `rttP50Ms`・`rttP99Ms`：ブラウザーの `transcript.get` が作業サーバーに届き、`transcript.page` が戻るまで（3000 回、中央値と 99 パーセンタイル）
- `eventsPerSec`：作業サーバーの `hook` 2000 件を 10 のブラウザーへ配る量（1 秒あたり）
- `bigP50Ms`：15 MB の `transcript.page` の往復（30 回の中央値）
- `peakRssKb`：その回のいちばん大きいメモリー

```sh
npm run perf:run -- --out /tmp/ts.json
PARITY_IMPL=rust PARITY_HUB_BIN=$PWD/target/release/gasho-hub npm run perf:run -- --out /tmp/rust.json
(cd go && go build -trimpath -ldflags='-s -w' -o bin/release/gasho-hub ./cmd/gasho-hub)
PARITY_IMPL=go PARITY_HUB_BIN=$PWD/go/bin/release/gasho-hub npm run perf:run -- --out /tmp/go.json
npm run perf:compare -- /tmp/ts.json /tmp/go.json
```

`perf:compare` は、どの中央値も 1 つ目より 10 % を超えて悪くなければ 0 で、超えたもの、または別のマシンで測ったものがあれば 1 で終わります。中継の遅延（`rttP50Ms`・`rttP99Ms`・`bigP50Ms`）は、0.5 ms を超えて悪いときだけ数えます。小さなメッセージの往復は 0.2 ms ほどで、同じ TypeScript 版を 5 回ずつ測っても中央値が 17〜39 % ずれるためです。合格の線は、同じマシンで、ほかの重い処理を止めて測った結果で見ます。CI（perf.yml）は、手で起動したときと測定を変えるプルリクエストで、TypeScript 版と Laravel Go 版を同じ runner で測って比べますが、runner は揺れが大きいので、結果は表に出すだけで落としません。

`gasho-hub start` を手元で試すときは、動いている Gasho サーバーのデータベースを使わないように、`HOME`・`XDG_DATA_HOME`・`XDG_CONFIG_HOME`・`GASHO_HUB_PORT` を一時フォルダーと別のポートに向けます。

## 版

gasho-hub の版は `src/lib.rs` の `VERSION` です（`Cargo.toml` の `version` は 0.0.0 のまま使いません）。1.x で、TS 版（npm の 0.x）の続きです。プルリクエストでは版を変えません。リリースのときに `scripts/release.ts` が書いて、main にコミットし、`hub-v<版>` の tag を付けます。

前のリリースからマージされたプルリクエストに `enhancement` のラベルがあれば y を、無ければ z を上げます。tag がまだ無いときは、ソースの版（1.0.0）で出します。

## リリース

`.github/workflows/release.yml`（workflow_dispatch で始める）が、main から出します。

1. plan：前の tag からリリースに入るもの（`src`・`database`・`Cargo.*`・`build.rs`・`web/COMMIT`・リリースの scripts）が変わったかを見て、版を決める
2. native：版を書いて、macOS（Apple シリコン）と Linux（x86_64、musl で静的にリンク）の runner で gasho-hub をビルドする（`scripts/native.ts`）
3. release：`web/COMMIT` の [Gasho.Web](https://github.com/4rtofl/Gasho.Web) をビルドして（`scripts/web.ts`、ビルド名は `hub-<版>`）、tarball・`manifest.json`・`install.sh` を作り（`scripts/pack.ts`）、確かめて（`scripts/check-release.ts`）、版のコミットと tag を push し、artifact attestations を付けて GitHub Releases に出す

Actions の変数 `HUB_PRERELEASE` が `true` のあいだは、pre-release にします。`https://gasho.4rtofl.org/hub/`（`infra/install` の Worker）は、最新のリリースの `install.sh` と `latest.json` を出し、版ごとのファイルを GitHub Releases に渡します。pre-release は `latest` に出ません。

要るもの（人が用意する）：

- `RELEASE_DEPLOY_KEY`（Secrets）：main に版のコミットと tag を push するための、書き込みのできるデプロイキーの秘密鍵。ruleset でデプロイキーに main への直接の push を許す
- `HUB_PRERELEASE`（Variables）：最初は `true`。TS 版からの切り替えを確かめたら外す

## 画面

tarball の `web/` は、`web/COMMIT` に書いた Gasho.Web のコミットの画面です。画面を上げるときは、`web/COMMIT` を書き換えるプルリクエストを出します。手元では次でビルドします（`dist/web/` に置く）。

```sh
node scripts/web.ts            # GASHO_WEB_REPO=<clone のパス> で、手元の clone から取れる
```

## 入れ方と更新の確かめ

CI（`.github/workflows/ci.yml`）は、リリースと同じ形で tarball を作り、runner の home に入れて確かめます。

- `scripts/check-install.sh`：install.sh。SHA-256 が合わない tarball では何も変えない。入れたあと、常駐の Gasho サーバーが版を言い、画面を出す。`--from-ts` は、TS 版（`tests/parity/ts-hub/COMMIT` の 4rtofl/Gasho からビルドした 0.x を、TS 版自身の `service install` で常駐させたもの、`scripts/ts-hub-package.ts`）から切り替える。起動で失敗させた版は TS 版に戻り（1）、次は引き継ぐ（0）
- `scripts/check-update.sh`：Gasho からの更新（`hub.update`、`scripts/hub-client.ts` がブラウザーの代わりをする）。リリースと次の版（`scripts/next-release.ts`）を `scripts/serve-releases.ts` で `gasho.4rtofl.org/hub/` と同じ形に出し、合わないリリースでは何も変えず、次の版は試しの期間のあとに確定し、起動で失敗する版は自分で戻り、前の版へは取り直さずに戻る

macOS の runner は少なく、アカウントのリポジトリ全体で取り合うので、macOS で確かめることは 1 つの job（`darwin-arm64`）にまとめ、1 台の runner で順に流します。Rust 版の試験と lint、scripts の試験、macOS 用のビルド、両方のマシンのリリース（Linux 用は `native (linux-x64)` の job から受け取る）の作成と確かめ、`check-install.sh`、`check-install.sh --from-ts`、`check-update.sh` の順です。3 つの確かめは、どれも gasho-hub の無いマシンを求めるので、あいだで `scripts/ci-darwin-reset.sh` が入れたものを消します（CI の macOS の runner でしか動かない）。gasho-hub 自身・リリースの scripts・`web/COMMIT`・`tests/parity/ts-hub/`・`package*.json`・`ci.yml` のどれにも触れないプルリクエストでは、この job を飛ばします（`changes` の job が決める。飛ばした job は、必須のチェックでは通ったものとみなされる）。main への push では、いつも流します。

Linux の runner にはユーザーの systemd が無いので、`scripts/fake-systemd/systemctl`（ユニットを systemd と同じに読み、`INVOCATION_ID` を付けて動かし、失敗したら起動し直す）が代わりをします。macOS は launchd で動かします。

起動で失敗させるのには、`GASHO_HUB_FAIL_ON_START=<版>`（hub.env に書く）を使います。その版は起動するときに失敗します。試しのためのもので、ふだんは使いません。

手元の Linux で流すときは、動いている Gasho に触れないように、`HOME`・`XDG_*` を一時フォルダーに、`GASHO_HUB_PORT` を別のポートに向け、`XDG_RUNTIME_DIR`・`DBUS_SESSION_BUS_ADDRESS` を外します（本物の `systemctl --user` には届かなくなる）。
