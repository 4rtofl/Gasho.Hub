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
- `darwin-arm64`
- `csharp`（C# 版。`csharp/`・`global.json` などに触れない PR では、job を飛ばして通ったものとみなす）

必須のチェックや、下の「手元で確かめる」のコマンドを変えたときは、このファイルを同じ PR で直します。[Gasho.Epic の CONTRIBUTING.md](https://github.com/4rtofl/Gasho.Epic/blob/main/CONTRIBUTING.md) の必須のチェックの表も、同じ親の Issue の中で直します（[この決まりを変えるとき](https://github.com/4rtofl/Gasho.Epic/blob/main/CONTRIBUTING.md#この決まりを変えるとき)）。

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

C# 版（`csharp/`）に触れたときは、次も流します。CI の `csharp` の job と同じで、.NET の SDK は `global.json` の版（11.0）が要ります。常駐の試験は、unit を `scripts/fake-systemd/` で動かすので Node.js 24 以上が要ります（無いと、手元では飛ばし、CI では落ちる）。NativeAOT の publish（clang と zlib1g-dev が要る）と、Go 版との比べは CI が行います（[csharp/README.md](csharp/README.md)）。

```sh
dotnet build csharp                  # 警告はすべてエラー
dotnet test csharp
```

## 著作権とライセンスの表示

全てのファイルに、[REUSE](https://reuse.software/) の形で著作権とライセンスを書きます。CI の `go` が `reuse lint` で確かめ、表示の無いファイルがあると落ちます。

- ファイルを足したら、先頭に表示を入れます: `pipx run reuse==6.3.0 annotate --copyright 4rtofl --year <今年> --license MPL-2.0 <ファイル>`
- コメントを書けないファイル（JSON・画像・lock ファイルなど）と、作ったまま置くファイル（生成物・テストの fixture）は、`REUSE.toml` に書きます
- 第三者が作ったもの（フォント・音・絵・取り込んだ部品のコード）は、元の著作者とライセンスで書き、そのライセンスの本文を `LICENSES/` に置きます（`pipx run reuse==6.3.0 download <SPDX の ID>`）
- `reuse` は libmagic でファイルの文字コードを読みます。macOS では、先に `brew install libmagic` を入れます
