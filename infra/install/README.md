<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# gasho-hub-install

`https://gasho.4rtofl.org/hub/` から gasho-hub のリリースを返す Cloudflare Worker（#4）。4rtofl/Gasho.Daemon の `infra/install`（`/daemon/` を返す `gasho-daemon-install`）と同じ形で、リリースの置き場を持つこのリポジトリが、自分の Worker を持つ。ファイルの本体は、このリポジトリの GitHub Releases（tag は `hub-v<版>`。#4 の「公開と更新（gasho-daemon と同じ形）」）に置き、この Worker が返す。install.sh・gasho-hub の更新と最新版の確認には、この URL だけを教える。置き場を変えるときは、この Worker（`cloudflare.config.ts` の `env.RELEASES` と `src/install.ts`）だけを直し、出した gasho-hub は作り直さない。

| パス | 返すもの |
|---|---|
| `/hub/install.sh` | 最新のリリースの `install.sh`（GitHub の `releases/latest/download/install.sh`） |
| `/hub/latest.json` | 最新のリリースの `manifest.json` |
| `/hub/stable/install.sh` | `/hub/install.sh` と同じ（[下](#hubstable)） |
| `/hub/stable/latest.json` | `/hub/latest.json` と同じ |
| `/hub/<版>/install.sh`・`/hub/<版>/manifest.json` | tag `hub-v<版>` のリリースのもの（pre-release も） |
| `/hub/<版>/gasho-hub-<platform>.tar.gz` | `https://github.com/4rtofl/Gasho.Hub/releases/download/hub-v<版>/<ファイル>` への 302 |

- `install.sh` と JSON は、Worker が GitHub から取って（GitHub のリダイレクトをたどる）200 で返す。`Content-Type` は `text/plain; charset=utf-8`・`application/json`
- tarball は Worker を通さない。Worker は GitHub に問い合わせずに 302 を返し、GitHub がさらにファイルの置き場（`release-assets.githubusercontent.com`）へ 302 する。取る側（install.sh の curl の `-L`、gasho-hub の更新の net/http）は、2 段のリダイレクトをたどる。無い版・無いファイルは、たどった先で GitHub が 404 を返す
- 受け付けるのは、`x.y.z`（`/^\d{1,9}\.\d{1,9}\.\d{1,9}$/`）の版と、上のファイル名（platform は `darwin-arm64`・`linux-x64`）だけ。ほかは 404。メソッドは GET と HEAD だけ（ほかは 405）
- GitHub が 404 を返したものは 404。GitHub の `releases/latest` は pre-release を返さないので、pre-release しか無いあいだ（`HUB_PRERELEASE=true`）、`/hub/install.sh` と `/hub/latest.json`（`/hub/stable/` のものも）は 404 になる。無い版も 404
- GitHub が 404 のほかの失敗を返したとき・つながらないとき・5 秒のうちにファイルを送り終えないときは、GitHub の同じファイルへの 302 を返す（`Cache-Control: no-store`。キャッシュしない）。取る側は、GitHub から直接取る。取れなかった理由はログに出す
- キャッシュ：GitHub から取ったものは、Cloudflare の Cache API に、200 は 5 分、404 は 1 分置く（キーはパス。クエリは見ない）。応答の `Cache-Control` も同じ長さ（`public, max-age=300`・`max-age=60`）。tarball の 302 と、受け付けないパスの 404 は `max-age=300`。そのため、新しいリリースを公開してから `/hub/latest.json` などに出るまで、最長 5 分（それまで 404 だったものは 1 分）かかる
- GitHub のトークンも secret も持たない（このリポジトリは公開）

### `/hub/stable/`

前にあった Stable チャネルのパス。gasho-hub の版は 1 本になり、チャネルは無くなった（4rtofl/Gasho.Hub#333）。前に Stable で入れたものがこのパスを読むので、パスは残し、`/hub/install.sh`・`/hub/latest.json` と同じ答え（最新のリリース）を返す（4rtofl/Gasho.Hub#362。[docs/compatibility.md](../../docs/compatibility.md#配信の-hubstable)）。

- 4rtofl/Gasho.Epic の `stable.json` は読まない。`install.sh` に `GASHO_HUB_CHANNEL` も差し込まない
- GitHub から取れないときは、`/hub/install.sh`・`/hub/latest.json` と同じく、GitHub の最新のリリースのファイルへの 302（上）
- キャッシュのキーはパスなので、新しいリリースを公開してからの 5 分ほどは、`/hub/stable/` の答えと `stable/` の無いパスの答えが、違う版になることがある

## デプロイの手順

4rtofl.org の Cloudflare に入れる人が流す。Cloudflare には `npx cf auth login` でログインしておく（wrangler のログインは引き継がれない）。

### 1. DNS のレコード

`gasho.4rtofl.org` の DNS のレコード（`AAAA` `gasho` `100::`、Proxied）は、gasho-daemon の Worker（4rtofl/Gasho.Daemon の `infra/install`）のために作ってあるので、作らなくてよい。この Worker は、同じ host の `/hub/` の route を足すだけ。

### 2. デプロイする

```sh
cd infra/install
npm install
npx cf deploy
```

`package.json` の `devDependencies` に wrangler を残すのは、`cf deploy` の中の `cf build` が wrangler を呼ぶため。

route（`gasho.4rtofl.org/hub/*`、zone `4rtofl.org`）は `cloudflare.config.ts` の `triggers` に書いてあるので、deploy で付く。`/daemon/*` の route（`gasho-daemon-install`）とは重ならないので、そちらは触らない。`workers.dev` には出さない（`workersDev: false`）。

`npx cf observability tail --worker gasho-hub-install` を開いておくと、要求と、GitHub が 404 のほかを返したときのログが見られる。

### 3. 確かめる

最初のリリース（`hub-v1.0.0` とする）を公開したあとに流す。リリースがまだ無いあいだは、JSON と install.sh は 404、tarball は 302 の先で GitHub が 404 を返す。

```sh
curl -fsSL https://gasho.4rtofl.org/hub/1.0.0/manifest.json
curl -sI https://gasho.4rtofl.org/hub/1.0.0/gasho-hub-linux-x64.tar.gz   # 302 と Location
curl -fsSL -o x.tar.gz https://gasho.4rtofl.org/hub/1.0.0/gasho-hub-linux-x64.tar.gz && sha256sum x.tar.gz   # manifest.json の sha256 と同じ
curl -s -o /dev/null -w '%{http_code}\n' https://gasho.4rtofl.org/hub/latest.json   # pre-release しか無いあいだは 404
curl -fsSL https://gasho.4rtofl.org/hub/stable/latest.json   # /hub/latest.json と同じ（最新の版）
curl -fsSL https://gasho.4rtofl.org/hub/stable/install.sh | grep '^VERSION='   # /hub/install.sh と同じ（最新の版）
```

## 手元で動かす

```sh
npm install
npx cf dev        # http://localhost:8787/hub/1.0.0/manifest.json などで、本物の GitHub から取って返す
```

`cf dev` は Cloudflare へのログインが要らない（手元の workerd で動く）。キャッシュは `.cloudflare/` に置かれる。

## テスト

```sh
npm test
```

Node.js 24 の組み込みのテストで動かす（`npm install` は要らない）。CI では `.github/workflows/ci.yml` の `install-worker` の job が流す。

`src/index.ts` は Worker の入り口（`export default`）だけにし、中身は `src/install.ts` に置く。Workers は入り口のモジュールの export を全部 handler と見なすので、定数などを export すると起動しない。
