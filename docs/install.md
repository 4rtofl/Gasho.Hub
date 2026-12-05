# gasho-hub の入れ方

gasho-hub（Gasho サーバーの 1.x。Laravel Go で作っている）は、Gasho サーバーにするマシンで install.sh を流して入れます。TS 版（npm の `@4rtofl/gasho-hub`、0.x）からの切り替えも、同じ install.sh で行います。動くのは macOS（Apple シリコン）と Linux（x86_64）です。

```sh
curl -fsSL https://gasho.4rtofl.org/hub/install.sh | sh
```

- install.sh が使うのは `curl`・`tar`・`uname`・`mktemp`・`sha256sum`（Mac は `shasum -a 256`）だけです。Node.js は要りません（TS 版の版に戻すときだけ使います）
- `https://gasho.4rtofl.org/hub/install.sh` は、最新のリリースの install.sh です。版を決めて入れるときは `https://gasho.4rtofl.org/hub/<版>/install.sh` を使うか、`GASHO_HUB_VERSION` に版を書きます（install.sh がその版の install.sh を取って、代わりに流します）

  ```sh
  curl -fsSL https://gasho.4rtofl.org/hub/install.sh | GASHO_HUB_VERSION=1.1.0 sh
  ```
- 取り先は `GASHO_HUB_RELEASES` で変えられます（既定は `https://gasho.4rtofl.org/hub`）。tarball は `<取り先>/<版>/<ファイル>` です

## install.sh がすること

1. このマシンの tarball（`gasho-hub-darwin-arm64.tar.gz`・`gasho-hub-linux-x64.tar.gz`）を、`<取り先>/<版>/` から一時フォルダーに取る
2. install.sh に書き込まれた SHA-256 と合うかを確かめる。合わなければ、何も変えずに 1 で終わる
3. 展開して、中の `gasho-hub install` を流す。終わったら一時フォルダーを消す

tarball には、`gasho-hub` と `web/`（Gasho の画面。[4rtofl/Gasho.Web](https://github.com/4rtofl/Gasho.Web) の `web/COMMIT` のコミットをビルドしたもの）が並んで入っています。gasho-hub は、自分の隣の `web/` を画面として配ります（`GASHO_WEB_DIST` で変えられる）。

`gasho-hub install` は、次のものを置きます。

| もの | 場所 |
|---|---|
| gasho-hub・`web/` | `~/.local/share/gasho/hub/versions/<版>/`（`GASHO_HUB_HOME` で変えられる。既定は `$XDG_DATA_HOME/gasho/hub`）。隠したフォルダーに写してから名前を変える |
| 動かす版へのリンク | `~/.local/share/gasho/hub/current` → `versions/<版>` |
| コマンド | `~/.local/bin/gasho-hub` → `…/current/gasho-hub`。`~/.local/bin` が PATH に無ければ、ログインシェルの設定ファイルに 1 行足す |
| 常駐の設定 | Linux は systemd のユーザーのサービス（`~/.config/systemd/user/gasho-hub.service`）、Mac は launchd のエージェント（`~/Library/LaunchAgents/local.gasho.hub.plist`）。名前は TS 版と同じ。前のファイルは `.bak` に残す |

常駐の設定は `/bin/sh` を起動し、`current/gasho-hub` があればそれを、無ければ TS 版の `launcher.mjs`（`~/.local/share/gasho/hub/launcher.mjs`）を Node.js で起動します。そのため、`current` を TS 版に戻しても同じファイルで起動します。

`GASHO_HUB_PORT` などの設定は、常駐の設定ではなく `~/.config/gasho/hub.env`（`GASHO_HUB_ENV` で変えられる。1 行に `名前=値`）に書きます。TS 版と同じファイルです。データベース（`~/.local/share/gasho/hub.db`）もそのまま使います。

### 別のポートで配る画面（gasho-web）

ブラウザーの画面は、gasho-hub 自身が配るもののほかに、gasho-web が別のポートで配るものも、gasho-hub の `/api/`・`/ws/client`・`/plugins/`・`/media/` を使えます（4rtofl/Gasho.Epic#4）。許すのは、次のオリジン（画面を開いた URL の `scheme://ホスト名:ポート`）のページです。

- gasho-hub 自身のオリジン（今までどおり）
- gasho-hub を開いたのと同じホスト名で、ポートが `GASHO_WEB_PORT`（既定 7740）のもの。http・https のどちらも
- `GASHO_HUB_ALLOW_ORIGINS` に書いたもの。カンマで区切る（例：`GASHO_HUB_ALLOW_ORIGINS=https://gasho.example.ts.net:8443`）。HTTPS の proxy の後ろで、gasho-web を別の名前やポートで出すときに使う

許したオリジンには、CORS のヘッダー（credentials つき）を付けて答えます。許していないオリジンのページからの、Cookie つきの要求は 403 で断り、`/ws/client` は Origin があれば同じく確かめます。`/ws/daemon` は Origin を見ません。どちらの設定も、読めない値なら起動しません。

ログインの Cookie（`gasho_device`）は `SameSite=Strict` のままです。SameSite はホスト名で決まり、ポートを見ないので、同じホスト名の別のポートの画面からも送られます。

Linux では、ログアウトしているあいだも動かすために、`loginctl enable-linger <ユーザー>` が要ります（要るときは install が出します）。

## 新しいマシン

install.sh を流すと、置いてから常駐を始めます。始まったら、ブラウザーやマシンを登録します。hub.db がすでにある（前に手で動かした）ときは、切り替えの前に `hub.db.before-<版>` に写して残します。

```sh
gasho-hub pair
```

ポート（既定 7740）を、ほかの Gasho サーバーが使っているときは、常駐の設定だけを書いて始めません。そのサーバーを止めてから、出てきたコマンド（`systemctl --user start gasho-hub` など）で始めます。

## TS 版からの切り替え

TS 版（`service install` で常駐させた 0.x）のマシンで、install.sh を流します。更新と同じ形で引き継ぎます。

1. 新しい版を `versions/<版>/` に置き、その版で `version` と、データベースの写しでの `check-db` を流して確かめる
2. データベースを `hub.db.before-<版>` に写して残す
3. `trial.json`（TS 版から 1.x へ）を書いて `current` を新しい版に切り替え、常駐の設定を書き直して、Gasho サーバーを起動し直す
4. 試しの期間（60 秒、`GASHO_HUB_PROBATION_MS`）が済むまで待って、結果を出す

| 出すこと | 終わりの番号 |
|---|---|
| `gasho-hub <版> runs and is confirmed`：新しい版で動いている | 0 |
| `gasho-hub <版> did not start well, so it went back to <前の版>: <理由>`：新しい版が試しの期間に止まったので、TS 版に戻した。画面にも、戻ったことと理由が出る | 1 |
| `gasho-hub <版> is not confirmed yet; …`：待つあいだに結果が出なかった。うまく起動しなければ、あとで自分で TS 版に戻る。ログを見る（Linux は `journalctl --user -u gasho-hub -n 100`、Mac は `~/Library/Logs/gasho-hub.log`） | 2 |

- 登録したブラウザーとマシンは、そのまま使えます（同じ hub.db を使う）。開いている画面は、つなぎ直すと新しい版の画面を読み直します
- 前の 1.x が入っているマシンで、新しい版の install.sh を流したときも、同じ形で引き継ぎます。同じ版が入っているときは、常駐の設定とリンクだけを直します（`gasho-hub <版> is installed already`）

TS 版は `versions/` に残ります。確定したあとも、Gasho の画面の「前の版に戻す」で TS 版に戻せます。

## 更新

1.x になったあとは、Gasho の画面（設定の「Gasho サーバー」）の「更新」から、gasho-hub が自分で `<取り先>/` から新しい版を取って入れ替えます（`hub.update`）。npm は使いません。自動では更新しません。

1. `versions/<版>` にすでにあれば、取らずにそれを使う（前の 1.x、切り替える前の TS 版の 0.x）。無ければ、1.x だけを取る。0.x（npm にしか無い）と 1.x でない版は、理由を付けて断る
2. `<取り先>/<版>/manifest.json` を読み、このマシンの tarball を取る（リダイレクトをたどる）。大きさと SHA-256 が `manifest.json` と合わなければ、何も変えずに失敗する
3. 展開して、`gasho-hub` と `web/index.html` がそろっていれば `versions/<版>` に置く
4. その版を一度起動して確かめる：`version` がその版を言うこと、画面（`web/index.html`・`build.json`）があること、データベースの写しで `check-db` が通ること（TS 版の版は、launcher の `--check` も）
5. データベースを `hub.db.before-<版>` に写して残す
6. 実行中のコマンドが終わるのを待つ（最長 2 分）。待つあいだ、新しいコマンドとプラグインの変更は断る。終わらなければ、更新をやめて受け付けを戻す
7. `trial.json` を書いて `current` を切り替え、75 で終わる。常駐の設定が起動し直す
8. 新しい版は、試しの期間（60 秒）のあいだ `/api/health` に答え、画面があれば確定する（`update.json` を書き、`trial.json` を消す）。使わなくなった版を片付ける（前の版は残す）。`hub.db.before-*` は、確定したときにだけ片付ける（確定した版と、最後に戻した版の写しは残す）

### 画面を gasho-web に分ける版への更新

画面を配らず、gasho-web（[4rtofl/Gasho.Web](https://github.com/4rtofl/Gasho.Web)）に 7740 を渡す版は、`manifest.json` に `"gashoWeb": true` と書いてあります（4rtofl/Gasho.Epic#4）。1.1.0 からの版は、その版へ上げる前に、次のことを確かめます。どれかがだめなら、何も変えずに失敗し、理由を画面に出します。Gasho サーバーは今の版・今のポートのまま、画面もそのまま動きます。

1. `hub.env` の `GASHO_HUB_PORT`：書いていなければ、Gasho サーバーは 7742 に移る。gasho-web のポート（web.env の `GASHO_WEB_PORT`、既定 7740）と同じなら断る（その行を消す）。7742 以外のポートなら、gasho-web の `web.env`（`~/.config/gasho/web.env`）に `GASHO_HUB_URL` が無ければ断る（その行を消すか、web.env に `GASHO_HUB_URL=http://<ホスト名>:<ポート>` を書く）。gasho-hub は web.env を書かない
2. Gasho サーバーが 7742 に移るなら、つながっている gasho-daemon がどれも、capabilities で `canFollowHub: true` を言っていること（4rtofl/Gasho.Daemon#50。移ったあと、`/.well-known/gasho-hub` で見つけ直せる）。古い gasho-daemon は「先に gasho-daemon を上げてください」、`GASHO_HUB_URL` でつないでいるもの（`false` を言う）は「`GASHO_HUB_URL` を外すか、ポートを 7742 にする」と、機械の名前を付けて出す。実行中のコマンドを待ったあと、切り替える前にもう一度確かめる
3. 新しい版を取って確かめたあと（画面が無いことは断る理由にしない）、gasho-web の最新のリリースを、gasho-web の install.sh と同じ所（`GASHO_WEB_RELEASES`、既定は `https://gasho.4rtofl.org/web`）から取る。`latest.json` を読み、大きさと SHA-256 を確かめて、`~/.local/share/gasho/hub/web-release/<版>/` に展開する（隠したフォルダーで組んでから名前を変える。置くのは 1 つの版だけで、前のものは消してから置く）。そこで `gasho-web version` と、127.0.0.1 の空いたポートで一度だけ `gasho-web start` を流し、`/web/config.json` がその版を答えるのを確かめてから止める（web.env はそのまま読む）

`web-release/` には gasho-web を置くだけで、gasho-web の `~/.local/share/gasho/web/`・常駐の設定・`~/.local/bin/gasho-web` には触りません（今の版が 7740 で画面を配っているあいだに gasho-web が起動しないように）。gasho-web を入れて 7740 で起動するのは、切り替えた先の版が 7742 に移ってからです。更新が途中で失敗したら、`web-release/` は消します。

1.0.x と TS 版は、この確かめをしません。そのため、画面を gasho-web に分ける版へは、先に 1.1.0 に上げてから上げます。1.0.x の「更新」からは、画面の無い版を入れずに失敗します（TS 版の「更新」は npm から取るので、もともと 1.x には上げられません）。どちらも、install.sh で 1.1.0 を入れます（`curl -fsSL https://gasho.4rtofl.org/hub/install.sh | GASHO_HUB_VERSION=1.1.0 sh`）。

試しの期間に止まった版は、次に起動するときに前の版に戻ります（`rollback.json` に理由を書く。1 週間、画面に出る）。戻った版が起動しても、止まった版が migrate する前の `hub.db.before-<止まった版>` は残ります。ただし、TS 版に戻ったときは、TS 版が起動するときの片付けで `hub.db.before-1.x` が消えます（TS 版の振る舞い）。`update.json`・`trial.json`・`rollback.json`・`last-error.json` は、TS 版と同じ形です。

更新できるのは、install.sh で入れて常駐させた gasho-hub だけです。リポジトリからビルドして動かしているとき、常駐させずに動かしているときは、画面に理由と、入れ直すコマンドが出ます。

## コマンド

| コマンド | すること |
|---|---|
| `gasho-hub install` | install.sh が流す。このリリースを `versions/<版>/` に置いて常駐させる（ほかの版から引き継ぐ） |
| `gasho-hub service install` | 入っている版の常駐の設定を書き直して、起動し直す |
| `gasho-hub service print` | 常駐の設定のファイルを出す |
| `gasho-hub service use <版>` | ほかの版に切り替える（更新と同じく試しの期間つき） |
