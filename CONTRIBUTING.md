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
- `gasho-web`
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

`ael`（下の「AEL（`.ael/`）」）は、ここに入れません。手元では動かさず、CI に任せます。

## AEL（`.ael/`）

`.ael/` には、このリポジトリの設計を [AEL](https://ael.sh/docs/)（Agentic Engineering Language。[0xff-ai/ael](https://github.com/0xff-ai/ael)）の KCL で書きます（4rtofl/Gasho.Epic#1200）。CI の `ael` の job が、`ael check` で、LLM を呼ばずに構文木でコードと突き合わせます。Go の構文木の検査は、AEL では試験的です。

- `.ael/system.k`：主なコンポーネント（Go のパッケージを役割ごとにまとめたもの）、`impl.Bind` の `owns`（どのファイルを持つか）、`uses`（使ってよい依存）と `forbids`（禁じる依存）
- `.ael/intent.k`：果たすこと（Requirement）と、守っている不変条件（Invariant）。不変条件は、確かめている試験に `verified_by` で結び、確かめていないことを `impl.Gap` に書きます
- `.ael/reasoning.k`：境界を決めた理由（Decision）と、決めた Issue
- `.ael/kcl.mod`：`[ael] ignore` で、試験のファイル（`go/**/*_test.go`・`tests/**` など）を、持ち主の要るファイルから外します。外した試験も、`verified_by` では結べます
- `.ael/ael.pins`：結んだ試験と記号のハッシュ。`ael pin` だけが作ります（下の「pins を受け取る」）

文面（title・statement・rationale・Gap の reason など）は日本語で、ID・記号・glob・package の名前は英語のままで書きます。

### `.ael/` を変える PR

- `.ael/` の下を変える sub PR は、親の `bump:*` を問わず、人のレビュー（Epic の PR の Approve）に回ります。決まりの全体は [Gasho.Epic の CONTRIBUTING.md](https://github.com/4rtofl/Gasho.Epic/blob/main/CONTRIBUTING.md) にあります
- エージェントは、コードや `.ael/` に触る前に、スキル `ael-understand` で、触るファイルの持ち主・禁じる依存・不変条件と、それを決めた Decision を読みます。コードを変えるときは `ael-code`、`.ael/` を変えるときは `ael-edit` に従います。スキルは `.claude/skills/` と `.agents/skills/` にあります（0xff-ai/ael の v0.3.0 の `skills/` を、変えずに置いたもの）
- スキルが手元で流すように書く `ael map`・`ael contract`・`ael check` などは、手元では動かしません。`.ael/*.k` を読み、CI の `ael` の job の結果で確かめます
- 新しいパッケージ（`go/internal/<名前>/`）を足したら、`.ael/system.k` のどれかのコンポーネントの `owns` に入れます。どこにも入らないファイルがあると、`bind/unowned-file` で落ちます
- コードが `.ael/` と合わないとき、`.ael/` を曲げて合わせません。コードを直すか、`.ael/` の変更として人のレビューに回します

### CI の `ael` の job

`.github/workflows/ael.yml` の `ael` の job です。main のルールセットの必須のチェックには入れていません（2 週の様子見のあと、別の Issue で決めます）。

- 0xff-ai/ael のリリースから `ael-x86_64-unknown-linux-gnu.tar.gz` を落とし、同じリリースの `SHA256SUMS` と合うときだけ使います。合わない、または `SHA256SUMS` にその行が無いと、job は落ちます。版は、workflow の `AEL_VERSION` の 1 か所にあります。上げるときは、そこだけを変えます
- PR では、`ael check --allow-spec-edit --incremental --base <比べる相手> --strict` と `ael diff --base <比べる相手> --fail-on-breaking HEAD` を流します。比べる相手は、checkout したマージのコミットの 1 つめの親（`HEAD^1`）で、そのマージを作ったときの base です。base のブランチの今の先端ではないので、CI を待つあいだに base が進んでも、それだけでは落ちません（4rtofl/Gasho.Epic#1456）。`--allow-spec-edit` は、`.ael/` の変更をコードと合わせて確かめるためで、変更を受け入れることではありません。受け入れるかは、Epic の PR の人のレビューで決めます。base にまだ `.ael/` が無い PR（`.ael/` を初めて入れる PR）では、すべてが「足した」に、kcl.mod の `ignore` の各パターンが breaking に数えられるので、`ael diff` は表示だけにし、`--fail-on-breaking` を付けません
- main への push では、`ael check --strict` を流します
- 落ちたら、`gh run view <run> --log-failed` で読んで直します

### pins を受け取る

`.ael/ael.pins` のハッシュは `ael pin` でしか作れず、`ael` は CI でしか動かさないので、`ael` の job の最後で `ael pin` を流し、作り直した `.ael/ael.pins` を Artifact `ael-pins` に上げます。check が落ちても上げます。

```sh
tmp=$(mktemp -d)
gh run download <run> -R 4rtofl/Gasho.Hub -n ael-pins -D "$tmp"   # 置く先にファイルがあると落ちるので、一時フォルダーに落とす
cp "$tmp/ael.pins" .ael/ael.pins                                 # job が作ったもので置き換える
git diff -- .ael/ael.pins                                        # 結び先が意図どおりかを読む
```

- `verified_by` や `code` を足した・変えたときと、結んだ試験を直したとき（`drift/verifier-modified`・`pin/needs-update`）に受け取ります
- 差分を読んで、増えた・変わった項目が、足した・直した結び先だけかを確かめてからコミットします。結んだ試験の中身が弱くなっていないかも読みます。関わらない項目が変わっていたら、コミットせずに理由を調べます
- 初めて `.ael/` を入れたときは、pins の無いコミットで job を回し、届いた pins をコミットして strict を通しました

## 著作権とライセンスの表示

全てのファイルに、[REUSE](https://reuse.software/) の形で著作権とライセンスを書きます。CI の `go` が `reuse lint` で確かめ、表示の無いファイルがあると落ちます。

- ファイルを足したら、先頭に表示を入れます: `pipx run reuse==6.3.0 annotate --copyright 4rtofl --year <今年> --license MPL-2.0 <ファイル>`
- コメントを書けないファイル（JSON・画像・lock ファイルなど）と、作ったまま置くファイル（生成物・テストの fixture）は、`REUSE.toml` に書きます
- 第三者が作ったもの（フォント・音・絵・取り込んだ部品のコード）は、元の著作者とライセンスで書き、そのライセンスの本文を `LICENSES/` に置きます（`pipx run reuse==6.3.0 download <SPDX の ID>`）
- `reuse` は libmagic でファイルの文字コードを読みます。macOS では、先に `brew install libmagic` を入れます
