<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# Gasho.Hub への貢献

貢献の決まり（Issue の立て方、ブランチ、PR、レビューとマージ、リリース）は、Gasho のすべてのリポジトリで共通で、[Gasho.Epic の CONTRIBUTING.md](https://github.com/4rtofl/Gasho.Epic/blob/main/CONTRIBUTING.md) にあります。ここには、このリポジトリだけのことを書きます。

## 必須のチェック

main のルールセットは、PR に次のチェックを求めます。すべて通らないと、マージできません。

- `go`（`reuse lint` も流す。下の「著作権とライセンスの表示」）
- `install-worker`
- `scripts (linux-x64)`
- `native (linux-x64)`
- `daemon-e2e (linux-x64)`（公開済みの gasho-daemon とつないで確かめる。[docs/development.md](docs/development.md) の「gasho-daemon とつないで確かめる」）
- `package`
- `tarball (linux-x64)`
- `install.sh (linux-x64)`
- `update (linux-x64)`
- `epic-approved`（下の「Epic の PR の承認を待つ（`epic-approved`）」）

必須のチェックや、下の「手元で確かめる」のコマンドを変えたときは、このファイルを同じ PR で直します。[Gasho.Epic の CONTRIBUTING.md](https://github.com/4rtofl/Gasho.Epic/blob/main/CONTRIBUTING.md) の必須のチェックの表も、同じ親の Issue の中で直します（[この決まりを変えるとき](https://github.com/4rtofl/Gasho.Epic/blob/main/CONTRIBUTING.md#この決まりを変えるとき)）。

### macOS の確かめ（`macos.yml`）

macOS の runner は少なく、PR が空きを待って止まっていたので、macOS の確かめ（`darwin-arm64` の job）は PR では流さず、必須のチェックにも入れていません（4rtofl/Gasho.Epic#1549）。`.github/workflows/macos.yml` が、次のときに、いつも全部を流します。

- main への push。動いている run と runner の空きを待つ run は止めず、その次に控えるものは最新のコミットの 1 つだけにします
- 手で流したとき。launchd・署名・install.sh・更新など、macOS で動きが変わりうるところを直す PR では、マージの前にブランチを選んで流します

  ```sh
  gh workflow run macos.yml -R 4rtofl/Gasho.Hub --ref <ブランチ>
  ```

- リリースするコミットに、macOS の確かめの結果が無いとき（リリースの中で流します）

macOS の確かめに落ちたコミットは、リリースされません。main で落ちたら、直す PR を出すか、試験の揺れなら、その run の落ちた job を流し直します。くわしくは [docs/development.md](docs/development.md) の「入れ方と更新の確かめ」と「リリース」にあります。

### Windows の確かめ

PR と main への push の CI は、Windows でも次を流します。必須のチェックには入れていません（4rtofl/Gasho.Hub#469）。Windows に関わるところを直す PR では、マージの前に、通っているかを見ます。

- `windows-x64`：`go vet` と `go test`
- `gasho-plugin-host (windows-x64)`：Gasho.Daemon から gasho-plugin-host をビルドする
- `install (windows-x64)`：リリースのファイルを作り、管理者でない利用者で、入れる・サインインのときのコマンドで起動する・更新する・前の版に戻る・取り除くまでを通す（`scripts/check-windows-as.ps1`・`scripts/check-windows.ps1`）

Linux では、`GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go -C go vet ./...` で、コンパイルできるかまでは確かめられます。

### Epic の PR の承認を待つ（`epic-approved`）

`epic-approved` は CI の job ではなく、Gasho.Epic の sub PR の bot（Gasho Triage の App）が PR の head に付けるコミットのステータスです（4rtofl/Gasho.Epic#894）。承認の要る Epic の中身を、Epic の PR の承認より前に main に入れないためのものです。決まりの全体は [Gasho.Epic の README の「承認の要る Epic の sub PR」](https://github.com/4rtofl/Gasho.Epic#承認の要る-epic-の-sub-prepic-approved)にあります。

- 承認の要る Epic（Epic の bot が、その Epic の PR に承認を求めるもの）の sub PR は、Epic の PR が承認されるまで pending のままで、main に入りません。人のマージも止まります。Epic の PR が今の中身で承認されると、Epic の bot が success を付けます
- ほかの PR（承認の要らない Epic の sub PR、sub PR でない PR）には、`.github/workflows/sub-pr-auto-merge.yml` が動いたときに、bot がすぐ success を付けます
- fork からの PR には付きません（secret が渡らず、bot が動かないため）。fork からの PR は受け付けない決まりと同じです
- 積んだ sub PR は、下の sub PR が main に入ると、GitHub が base を main に付け替えます（`pull_request` の `edited`）。そのとき、sub PR の bot が見直します。main と衝突していれば、Chusai（`.github/workflows/chusai.yml`）が、次の朝の実行（4:07 JST ごろ）か、ラベル `chusai:run` を付けたときに main を取り込みます

## 手元で確かめる

PR を出す前に、次を流します。CI の `go` と `install-worker` の job と同じ形で、`.github/chusai.json` の `verify` も含みます。Go は `go/go.mod` の版（1.27）、Node.js は 24 以上が要り、先に `npm ci` を流しておきます。

```sh
gofmt -l go                          # 何も出なければよい
pipx run reuse==6.3.0 lint
go -C go vet ./...
GOOS=windows go -C go vet ./internal/hublog
go -C go test -count=1 -race ./...
node --test scripts/*.test.ts scripts/*/*.test.ts
(cd infra/install && npm test)       # install-worker の job と同じ
```

## 著作権とライセンスの表示

全てのファイルに、[REUSE](https://reuse.software/) の形で著作権とライセンスを書きます。CI の `go` が `reuse lint` で確かめ、表示の無いファイルがあると落ちます。

- ファイルを足したら、先頭に表示を入れます: `pipx run reuse==6.3.0 annotate --copyright 4rtofl --year <今年> --license MPL-2.0 <ファイル>`
- コメントを書けないファイル（JSON・画像・lock ファイルなど）と、作ったまま置くファイル（生成物・テストの fixture）は、`REUSE.toml` に書きます
- 第三者が作ったもの（フォント・音・絵・取り込んだ部品のコード）は、元の著作者とライセンスで書き、そのライセンスの本文を `LICENSES/` に置きます（`pipx run reuse==6.3.0 download <SPDX の ID>`）
- `reuse` は libmagic でファイルの文字コードを読みます。macOS では、先に `brew install libmagic` を入れます
