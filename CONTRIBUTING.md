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
- `gasho-web`
- `package`
- `tarball (linux-x64)`
- `install.sh (linux-x64)`
- `update (linux-x64)`
- `darwin-arm64`（macOS で確かめることを 1 つの job にまとめたもの。gasho-hub やリリースの scripts に触れない PR では飛ばし、飛ばした job は通ったものとみなされます。main への push では、Go の vet と試験、scripts の試験と Go のキャッシュの保存だけを流し、macOS 用のリリースのビルド・tarball・install.sh・更新の確かめは PR だけで流します。[docs/development.md](docs/development.md)）
- `epic-approved`（下の「Epic の PR の承認を待つ（`epic-approved`）」）

必須のチェックや、下の「手元で確かめる」のコマンドを変えたときは、このファイルを同じ PR で直します。[Gasho.Epic の CONTRIBUTING.md](https://github.com/4rtofl/Gasho.Epic/blob/main/CONTRIBUTING.md) の必須のチェックの表も、同じ親の Issue の中で直します（[この決まりを変えるとき](https://github.com/4rtofl/Gasho.Epic/blob/main/CONTRIBUTING.md#この決まりを変えるとき)）。

### Epic の PR の承認を待つ（`epic-approved`）

`epic-approved` は CI の job ではなく、Gasho.Epic の sub PR の bot（Gasho Triage の App）が PR の head に付けるコミットのステータスです（4rtofl/Gasho.Epic#894）。承認の要る Epic の中身を、Epic の PR の承認より前に main に入れないためのものです。決まりの全体は [Gasho.Epic の README の「承認の要る Epic の sub PR」](https://github.com/4rtofl/Gasho.Epic#承認の要る-epic-の-sub-prepic-approved)にあります。

- 承認の要る Epic（Epic の bot が、その Epic の PR に承認を求めるもの）の sub PR は、Epic の PR が承認されるまで pending のままで、main に入りません。人のマージも止まります。Epic の PR が今の中身で承認されると、Epic の bot が success を付けます
- ほかの PR（承認の要らない Epic の sub PR、sub PR でない PR）には、`.github/workflows/sub-pr-auto-merge.yml` が動いたときに、bot がすぐ success を付けます
- fork からの PR には付きません（secret が渡らず、bot が動かないため）。fork からの PR は受け付けない決まりと同じです
- 積んだ sub PR は、下の sub PR が main に入ると、GitHub が base を main に付け替えます（`pull_request` の `edited`）。そのとき、sub PR の bot が見直し、Chusai（`.github/workflows/chusai.yml`）が main を取り込みます

## 手元で確かめる

PR を出す前に、次を流します。CI の `go` と `install-worker` の job と同じ形で、`.github/chusai.json` の `verify` も含みます。Go は `go/go.mod` の版（1.27）、Node.js は 24 以上が要り、先に `npm ci` を流しておきます。

```sh
gofmt -l go                          # 何も出なければよい
pipx run reuse==6.3.0 lint
go -C go vet ./...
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
