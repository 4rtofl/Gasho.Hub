<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# gasho-hub-install

`https://gasho.4rtofl.org/hub/` から gasho-hub のリリースを返す Cloudflare Worker（#4）。4rtofl/Gasho.Daemon の `infra/install`（`/daemon/` を返す `gasho-daemon-install`）と同じ形で、リリースの置き場を持つこのリポジトリが、自分の Worker を持つ。ファイルの本体は、このリポジトリの GitHub Releases（tag は `hub-v<版>`。#4 の「公開と更新（gasho-daemon と同じ形）」）に置き、この Worker が返す。install.sh・gasho-hub の更新と最新版の確認には、この URL だけを教える。置き場を変えるときは、この Worker（`wrangler.jsonc` の `vars.RELEASES` と `src/install.ts`）だけを直し、出した gasho-hub は作り直さない。

| パス | 返すもの |
|---|---|
| `/hub/install.sh` | 最新のリリースの `install.sh`（GitHub の `releases/latest/download/install.sh`）。Beta チャネル |
| `/hub/latest.json` | 最新のリリースの `manifest.json`。Beta チャネル |
| `/hub/stable/install.sh` | `stable.json` の `hub` の版のリリースの `install.sh`。1 行目のあとに `GASHO_HUB_CHANNEL=stable; export GASHO_HUB_CHANNEL` を差し込む（Stable で始める） |
| `/hub/stable/latest.json` | `stable.json` の `hub` の版のリリースの `manifest.json`。Stable チャネル |
| `/hub/<版>/install.sh`・`/hub/<版>/manifest.json` | tag `hub-v<版>` のリリースのもの（pre-release も） |
| `/hub/<版>/gasho-hub-<platform>.tar.gz` | `https://github.com/4rtofl/Gasho.Hub/releases/download/hub-v<版>/<ファイル>` への 302 |

- `install.sh` と JSON は、Worker が GitHub から取って（GitHub のリダイレクトをたどる）200 で返す。`Content-Type` は `text/plain; charset=utf-8`・`application/json`
- tarball は Worker を通さない。Worker は GitHub に問い合わせずに 302 を返し、GitHub がさらにファイルの置き場（`release-assets.githubusercontent.com`）へ 302 する。取る側（install.sh の curl の `-L`、gasho-hub の更新の net/http）は、2 段のリダイレクトをたどる。無い版・無いファイルは、たどった先で GitHub が 404 を返す
- 受け付けるのは、`x.y.z`（`/^\d{1,9}\.\d{1,9}\.\d{1,9}$/`）の版と、上のファイル名（platform は `darwin-arm64`・`linux-x64`）だけ。ほかは 404。メソッドは GET と HEAD だけ（ほかは 405）
- GitHub が 404 を返したものは 404。GitHub の `releases/latest` は pre-release を返さないので、pre-release しか無いあいだ（`HUB_PRERELEASE=true`）、`/hub/install.sh` と `/hub/latest.json` は 404 になる。無い版も 404
- GitHub が 404 のほかの失敗を返したとき・つながらないとき・5 秒のうちにファイルを送り終えないときは、GitHub の同じファイルへの 302 を返す（`Cache-Control: no-store`。キャッシュしない）。取る側は、GitHub から直接取る。取れなかった理由はログに出す
- キャッシュ：GitHub から取ったものは、Cloudflare の Cache API に、200 は 5 分、404 は 1 分置く（キーはパス。クエリは見ない）。応答の `Cache-Control` も同じ長さ（`public, max-age=300`・`max-age=60`）。tarball の 302 と、受け付けないパスの 404 は `max-age=300`。そのため、新しいリリースを公開してから `/hub/latest.json` などに出るまで、最長 5 分（それまで 404 だったものは 1 分）かかる
- GitHub のトークンも secret も持たない（このリポジトリは公開）

### Stable チャネル（`/hub/stable/`）

チャネル（Beta・Stable）は 4rtofl/Gasho.Epic#261 で足した（このリポジトリは #119）。4rtofl/Gasho.Hub#333 で gasho-hub からチャネルをやめたが、この Worker の `/hub/stable/` は 4rtofl/Gasho.Epic#1017 で消すまで残す（[docs/compatibility.md](../../docs/compatibility.md#配信の-hubstable)）。今の版の install.sh と `gasho-hub install` は、差し込んだ `GASHO_HUB_CHANNEL` を見ない。今の `/hub/install.sh`・`/hub/latest.json` は、変えずに最新を返す。

- Stable の版は、4rtofl/Gasho.Epic の main の `stable.json`（`wrangler.jsonc` の `vars.STABLE`、`https://raw.githubusercontent.com/4rtofl/Gasho.Epic/main/stable.json`）の `hub` を読む。トークンは持たない（Gasho.Epic は公開）。形は `{"epic": "<コミット>", "daemon": "x.y.z", "hub": "x.y.z", "web": "x.y.z"}`
- 要求のたびに `stable.json` を読み、その版の `hub-v<版>` のリリースのファイルを返す。答えは、ほかと同じくパスをキーに Cache API に置く（200 は 5 分、404 は 1 分）。そのため `stable.json` が書き換わってから `/hub/stable/latest.json` が新しい版を返すまで、raw.githubusercontent.com のキャッシュ（5 分ほど）と合わせて、最長 10 分ほどかかる
- `stable.json` が無いあいだ（Gasho.Epic#265 が main に入るまで）は、`/hub/stable/*` は 404（1 分キャッシュ）
- `stable.json` が読めない（404 のほかの失敗・つながらない・5 秒のうちに読み終えない）、JSON でない、`hub` に `x.y.z` の版が無いときは 502（キャッシュしない）。ログに理由を出す
- `stable.json` の版のリリースが無いときは 404
- その版のファイルを GitHub から取れないときは、上と同じく、GitHub のその版のファイルへの 302 を返す。`/hub/stable/install.sh` だけは 502（キャッシュしない）。GitHub の `install.sh` には `GASHO_HUB_CHANNEL=stable` の行が無く、転送すると Beta で入るため
- `/hub/stable/install.sh` は `stable.json` の版（チャネルのあった古い版）を入れるので、その版の install.sh が `GASHO_HUB_CHANNEL` を読む。チャネルの無い版（4rtofl/Gasho.Hub#333 から）の install.sh は読まない
- `/daemon/stable/…`・`/web/stable/…` は、それぞれのリポジトリの Worker が返す（Gasho.Daemon#161・Gasho.Web#130）

## デプロイの手順

4rtofl.org の Cloudflare に入れる人が流す。Cloudflare には `npx wrangler login` でログインしておく。

### 1. DNS のレコード

`gasho.4rtofl.org` の DNS のレコード（`AAAA` `gasho` `100::`、Proxied）は、gasho-daemon の Worker（4rtofl/Gasho.Daemon の `infra/install`）のために作ってあるので、作らなくてよい。この Worker は、同じ host の `/hub/` の route を足すだけ。

### 2. デプロイする

```sh
cd infra/install
npm install
npx wrangler deploy
```

route（`gasho.4rtofl.org/hub/*`、zone `4rtofl.org`）は `wrangler.jsonc` の `routes` に書いてあるので、deploy で付く。`/daemon/*` の route（`gasho-daemon-install`）とは重ならないので、そちらは触らない。`workers.dev` には出さない（`workers_dev: false`）。

`npx wrangler tail` を開いておくと、要求と、GitHub が 404 のほかを返したときのログが見られる。

### 3. 確かめる

最初のリリース（`hub-v1.0.0` とする）を公開したあとに流す。リリースがまだ無いあいだは、JSON と install.sh は 404、tarball は 302 の先で GitHub が 404 を返す。

```sh
curl -fsSL https://gasho.4rtofl.org/hub/1.0.0/manifest.json
curl -sI https://gasho.4rtofl.org/hub/1.0.0/gasho-hub-linux-x64.tar.gz   # 302 と Location
curl -fsSL -o x.tar.gz https://gasho.4rtofl.org/hub/1.0.0/gasho-hub-linux-x64.tar.gz && sha256sum x.tar.gz   # manifest.json の sha256 と同じ
curl -s -o /dev/null -w '%{http_code}\n' https://gasho.4rtofl.org/hub/latest.json   # pre-release しか無いあいだは 404
curl -fsSL https://gasho.4rtofl.org/hub/stable/latest.json        # stable.json の hub の版（stable.json が無いあいだは 404）
curl -fsSL https://gasho.4rtofl.org/hub/stable/install.sh | head -3   # 2 行目が GASHO_HUB_CHANNEL=stable; export GASHO_HUB_CHANNEL
```

## 手元で動かす

```sh
npm install
npx wrangler dev        # http://localhost:8787/hub/1.0.0/manifest.json などで、本物の GitHub から取って返す
```

`wrangler dev` は Cloudflare へのログインが要らない（手元の workerd で動く）。キャッシュは `.wrangler/` に置かれる。

## テスト

```sh
npm test
```

Node.js 24 の組み込みのテストで動かす（`npm install` は要らない）。CI では `.github/workflows/ci.yml` の `install-worker` の job が流す。

`src/index.ts` は Worker の入り口（`export default`）だけにし、中身は `src/install.ts` に置く。Workers は入り口のモジュールの export を全部 handler と見なすので、定数などを export すると起動しない。
