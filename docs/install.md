<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# gasho-hub の入れ方

gasho-hub（Gasho サーバーの 1.x。Laravel Go で作っている）は、Gasho サーバーにするマシンで install.sh を流して入れます。動くのは macOS（Apple シリコン）と Linux（x86_64）です。

1.2.0 から、画面は gasho-hub に入っていません。画面は gasho-web（[4rtofl/Gasho.Web](https://github.com/4rtofl/Gasho.Web)）が 7740 で配り、gasho-hub は 7742 で動きます（4rtofl/Gasho.Epic#4）。install.sh は、gasho-hub を入れたあと、gasho-web も入れます。ブラウザーは 7740 を、gasho-daemon は 7742 を開きます。ファイアウォールなどで、どちらのポートも通してください。

```sh
curl -fsSL https://gasho.4rtofl.org/hub/install.sh | sh
```

- install.sh が使うのは `curl`・`tar`・`uname`・`mktemp`・`sha256sum`（Mac は `shasum -a 256`）だけです。Node.js は要りません（TS 版の版に戻すときだけ使います）
- `https://gasho.4rtofl.org/hub/install.sh` は、最新のリリースの install.sh です。版を決めて入れるときは `https://gasho.4rtofl.org/hub/<版>/install.sh` を使うか、`GASHO_HUB_VERSION` に版を書きます（install.sh がその版の install.sh を取って、代わりに流します）

  ```sh
  curl -fsSL https://gasho.4rtofl.org/hub/install.sh | GASHO_HUB_VERSION=1.1.0 sh
  ```
- 取り先は `GASHO_HUB_RELEASES` で変えられます（既定は `https://gasho.4rtofl.org/hub`）。tarball は `<取り先>/<版>/<ファイル>` です
- Gasho サーバーには、リリースのチャネル（Beta・Stable）がありません。いつも `/hub/install.sh`（最新）で入れます。前にあった `/hub/stable/install.sh` でも、同じ最新の版が入ります（[compatibility.md](compatibility.md#配信の-hubstable)）
- gasho-web の取り先は `GASHO_WEB_RELEASES` で変えられます（既定は `https://gasho.4rtofl.org/web`。gasho-web の install.sh と同じ）
- 1.0.x・TS 版（npm の `@4rtofl/gasho-hub`、0.x）のマシンでは、先に 1.1.0 を入れます（[1.0.x・TS 版から](#10xts-版から)）

## install.sh がすること

1. このマシンの tarball（`gasho-hub-darwin-arm64.tar.gz`・`gasho-hub-linux-x64.tar.gz`）を、`<取り先>/<版>/` から一時フォルダーに取る
2. install.sh に書き込まれた SHA-256 と合うかを確かめる。合わなければ、何も変えずに 1 で終わる
3. 展開して、中の `gasho-hub install` を流す。だめなら、その終わりの番号で終わる（gasho-web は入れない）
4. gasho-web の最新のリリースの install.sh（`<gasho-web の取り先>/install.sh`）を流す。gasho-web は自分の `~/.local/share/gasho/web/` に入り、7740 で常駐する。だめなら、gasho-hub は入ったまま、「画面はまだ入っていません。`curl -fsSL https://gasho.4rtofl.org/web/install.sh | sh` で入れてください」と出して 1 で終わる
5. 一時フォルダーを消す

tarball には `gasho-hub` だけが入っています。ブラウザーが gasho-hub（7742）を開くと、同じホスト名の gasho-web（`GASHO_WEB_PORT`、既定 7740）へのリンクの小さなページを出します（転送はしない）。`/api/`・`/ws/`・`/plugins/`・`/media/`・`/.well-known/` は今までどおりです。

`gasho-hub install` は、次のものを置きます。

| もの | 場所 |
|---|---|
| gasho-hub | `~/.local/share/gasho/hub/versions/<版>/`（`GASHO_HUB_HOME` で変えられる。既定は `$XDG_DATA_HOME/gasho/hub`）。隠したフォルダーに写してから名前を変える |
| 動かす版へのリンク | `~/.local/share/gasho/hub/current` → `versions/<版>` |
| コマンド | `~/.local/bin/gasho-hub` → `…/current/gasho-hub`。`~/.local/bin` が PATH に無ければ、ログインシェルの設定ファイルに 1 行足す |
| 常駐の設定 | Linux は systemd のユーザーのサービス（`~/.config/systemd/user/gasho-hub.service`）、Mac は launchd のエージェント（`~/Library/LaunchAgents/local.gasho.hub.plist`）。名前は TS 版と同じ。前のファイルは `.bak` に残す |

初めて入れるときに常駐を始められなければ（Linux で `systemctl --user` が systemd につながらないときなど）、`current` と常駐の設定を流す前の形に戻し、理由を出して 1 で終わります。原因を直してもう一度流すと、常駐が始まります。それまで、`~/.local/bin/gasho-hub` のリンクの先はありません。

常駐の設定は `/bin/sh` を起動し、`current/gasho-hub` があればそれを、無ければ TS 版の `launcher.mjs`（`~/.local/share/gasho/hub/launcher.mjs`）を Node.js で起動します。そのため、`current` を TS 版に戻しても同じファイルで起動します。

`GASHO_HUB_PORT`（既定 7742）などの設定は、常駐の設定ではなく `~/.config/gasho/hub.env`（`GASHO_HUB_ENV` で変えられる。1 行に `名前=値`）に書きます。TS 版と同じファイルです。データベース（`~/.local/share/gasho/hub.db`）もそのまま使います。gasho-web の設定は `~/.config/gasho/web.env` です（gasho-hub は読むだけで、書きません）。gasho-hub を 7742 以外で動かすときは、web.env に `GASHO_HUB_URL=http://<ホスト名>:<ポート>` を書きます。

### 画面（gasho-web）のオリジン

gasho-web が配る画面は、gasho-hub の `/api/`・`/ws/client`・`/plugins/`・`/plugin-assets/`・`/media/` を使います（4rtofl/Gasho.Epic#4）。許すのは、次のオリジン（画面を開いた URL の `scheme://ホスト名:ポート`）のページです。

- gasho-hub 自身のオリジン
- gasho-hub を開いたのと同じホスト名で、ポートが `GASHO_WEB_PORT`（既定 7740）のもの。http・https のどちらも
- `GASHO_HUB_ALLOW_ORIGINS` に書いたもの。カンマで区切る（例：`GASHO_HUB_ALLOW_ORIGINS=https://gasho.example.ts.net:8443`）。HTTPS の proxy の後ろで、gasho-web を別の名前やポートで出すときに使う

許したオリジンには、CORS のヘッダー（credentials つき）を付けて答えます。許していないオリジンのページからの、Cookie つきの要求は 403 で断り、`/ws/client` は Origin があれば同じく確かめます。`/ws/daemon` は Origin を見ません。どちらの設定も、読めない値なら起動しません。

ログインの Cookie（`gasho_device`）は `SameSite=Strict` のままです。SameSite はホスト名で決まり、ポートを見ないので、同じホスト名の別のポートの画面からも送られます。

### ログインしていないあいだも動かす（Linux）

Linux では、`loginctl enable-linger <ユーザー>` を一度流しておきます（要るときは install が出します）。gasho-hub と gasho-web は、マシンの起動のあとログインを待たずに始まり、ログアウトしても止まりません。ほかの利用者もログインするマシンでは、必ず有効にします。

## `http://` を使ってよい場面

gasho-hub（7742）と gasho-web（7740）は `http://` で待ち受けます。`http://` は通信を暗号化しないので、ブラウザー・gasho-daemon・gasho-senju・Gasho.GPUI からつなぐ URL は、次のように選びます。

- `http://<ホスト名>` は、自宅の LAN のような、信頼できるネットワークの中だけで使います。同じマシンの中（`127.0.0.1`）と、Tailscale のアドレス（Tailscale が暗号化する。Tailscale は動かしたままにする）でも使えます
- ノート PC やスマートフォンのように外へ持ち出す機械は、LAN の中で使うときも、Tailscale のアドレスか、HTTPS の中継の `https://` の URL でつなぎます。LAN の `http://` の URL で登録した機械を持ち出すときは、先に登録し直します（[Gasho サーバーの URL を変えるとき](#gasho-サーバーの-url-を変えるとき)）
- Tailscale のアドレスでつなぐときは、`hub.env` と `web.env` に `GASHO_ALLOW_NETS=lan,tailscale` を書きます（既定は `lan` だけ）

4rtofl/Gasho.Daemon#389 からの gasho-daemon は、同じマシンの中と Tailscale のほかの `http://` で登録していると、注意を出します。公の IP アドレスへの `http://` の新しい登録は、`--allow-http` を付けないと断ります。

### HTTPS の中継を同じマシンに置くとき

Tailscale Serve などの中継を Gasho サーバーと同じマシンに置くときは、gasho-hub と gasho-web が `127.0.0.1` だけで待ち受けるようにして、`http://` の口をほかのマシンに開きません。待ち受けるアドレスは、gasho-hub が `GASHO_HUB_HOST`、gasho-web が `GASHO_WEB_HOST` で、既定はどちらも `0.0.0.0`（すべてのアドレス）です。

中継が `https://gasho.example.ts.net` を 7740 へ、`https://gasho.example.ts.net:8443` を 7742 へ渡すときは、次のように書きます。

```sh
# ~/.config/gasho/hub.env
GASHO_HUB_HOST=127.0.0.1
GASHO_HUB_ALLOW_ORIGINS=https://gasho.example.ts.net

# ~/.config/gasho/web.env
GASHO_WEB_HOST=127.0.0.1
GASHO_HUB_URL=https://gasho.example.ts.net:8443
```

- 書いたら、`gasho-hub service install` と `gasho-web service install` で起動し直します
- `http://<ホスト名>:7740`・`http://<ホスト名>:7742` ではつながらなくなります。その URL で登録していた機械は、中継の URL で登録し直します（同じマシンの gasho-daemon は `http://127.0.0.1:7742` でもよい）
- 中継を通る接続は、接続元が `127.0.0.1` になり、`GASHO_ALLOW_NETS` では絞れません。つないでよい相手は、中継の側で絞ります

### Gasho サーバーの URL を変えるとき

つながらなくなった gasho-daemon・gasho-senju・Gasho.GPUI は、`/.well-known/gasho-hub` を読んで、新しい URL に自分で付いていきます。付いていくのは、登録したときと同じホストの中での変更（ポートの変更と、`http://` から `https://` への変更）だけです（4rtofl/Gasho.Epic#1430）。

別のホストの URL に変えたとき（IP アドレスから名前に変えたときも）と、`https://` から `http://` に変えたときは、登録は変わりません。それぞれの機械で登録し直します。gasho-daemon は次のようにします。

```sh
gasho-hub pair                                                   # Gasho サーバーで、登録コードを出す
gasho-daemon register --server <新しい URL> --code <登録コード>   # working server で
```

登録し直した機械は、新しい端末として一覧に出ます。前の登録は、「端末」の画面か `gasho-hub revoke <ID>` で取り消します。

## 新しいマシン

install.sh を流すと、置いてから常駐を始め、gasho-web も入れます。始まったら、ブラウザーやマシンを登録します（ブラウザーは `http://<ホスト名>:7740` を開き、gasho-daemon は `--server http://<ホスト名>:7742` で登録する。信頼できるネットワークの外からもつなぐ機械の URL は、[`http://` を使ってよい場面](#http-を使ってよい場面)）。hub.db がすでにある（前に手で動かした）ときは、切り替えの前に `hub.db.before-<版>` に写して残します。

```sh
gasho-hub pair
```

`gasho-hub pair` は、登録コード（10 分のあいだ、1 回だけ使える）を出します。`--kind` を付けると、その種類の登録だけに使えるコードになります。付けなければ、どの種類の登録にも使えます。

```sh
gasho-hub pair --kind browser   # ブラウザー（gasho-web・Gasho.GPUI など）
gasho-hub pair --kind machine   # working server（gasho-daemon）
gasho-hub pair --kind senju     # Senju（gasho-senju）
```

違う種類の登録に使うと断られますが、コードは使ったことにならず、正しい種類の登録に使えます。端末を取り消すと、その端末の画面で出した未使用のコードも使えなくなります。

ポート（既定 7742）を、ほかのプログラムが使っているときは、常駐の設定だけを書いて始めません。そのプログラムを止めてから、出てきたコマンド（`systemctl --user start gasho-hub` など）か、もう一度 install.sh を流して始めます。

gasho-web は自分の常駐（ログインやマシンの起動で始まる）で動きます。gasho-hub は、起動したときに gasho-web が 7740 で答えなければ、ログにそう出すだけで、起こしません（利用者が止めた gasho-web はそのまま）。gasho-hub が gasho-web の常駐を始めるのは、画面を gasho-web に分ける版への試しの期間と、画面を配る版がうまく起動せずに戻ってきたときだけです（[画面を gasho-web に分ける版への更新](#画面を-gasho-web-に分ける版への更新)）。

## 1.0.x・TS 版から

1.0.x と TS 版（`service install` で常駐させた 0.x）は、7740 で画面を配っています。1.2.0 からの版は画面を配らないので、間に 1.1.0 を挟みます。1.1.0 が、上げる前の確かめと、gasho-web の用意をします（[画面を gasho-web に分ける版への更新](#画面を-gasho-web-に分ける版への更新)）。

1. install.sh で 1.1.0 を入れる（下の「引き継ぎ」の形で、今の版から引き継ぐ）

   ```sh
   curl -fsSL https://gasho.4rtofl.org/hub/install.sh | GASHO_HUB_VERSION=1.1.0 sh
   ```
2. Gasho の画面（設定の「Gasho サーバー」）の「更新」から、最新の版に上げる

1.0.x・TS 版のマシンで 1.2.0 からの版の install.sh を流すと、その版は、画面を受け持つ gasho-web が用意されていないので、ポートを取らずにすぐ前の版に戻ります（install.sh は 1 で終わり、理由と 1.1.0 の入れ方を出す。gasho-web は入れない）。

### 引き継ぎ

ほかの版が常駐しているマシンで install.sh を流すと、更新と同じ形で引き継ぎます。

1. 新しい版を `versions/<版>/` に置き、その版で `version` と、データベースの写しでの `check-db` を流して確かめる
2. データベースを `hub.db.before-<版>` に写して残す
3. `trial.json`（TS 版から 1.x へ）を書いて `current` を新しい版に切り替え、常駐の設定を書き直して、Gasho サーバーを起動し直す
4. 試しの期間（60 秒、`GASHO_HUB_PROBATION_MS`）が済むまで待って、結果を出す

| 出すこと | 終わりの番号 |
|---|---|
| `gasho-hub <版> runs and is confirmed`：新しい版で動いている | 0 |
| `gasho-hub <版> did not start well, so it went back to <前の版>: <理由>`：新しい版が試しの期間に止まったので、TS 版に戻した。画面にも、戻ったことと理由が出る | 1 |
| `gasho-hub <版> is not confirmed yet; …`：待つあいだに結果が出なかった。うまく起動しなければ、あとで自分で TS 版に戻る。ログを見る（Linux は `journalctl --user -u gasho-hub -n 100`、Mac は `~/Library/Logs/gasho-hub.log`） | 2 |

- 登録したブラウザーとマシンは、そのまま使えます（同じ hub.db を使う）
- 切り替えの途中で終わったとき（Ctrl-C や SSH の切断など）は、もう一度流すと、切り替えからやり直します
- 同じ版が入っていて常駐が動いているときは、常駐の設定とリンクだけを直します（`gasho-hub <版> is installed already`）。常駐が止まっていれば始めます。ポートをほかのプログラムが使っていれば、始めずに、新しく入れるときと同じ案内を出します
- 1.1.0 から 1.2.0 からの版へは、install.sh ではなく「更新」で上げます。install.sh では gasho-web が用意されないので、上の 1.0.x・TS 版と同じく前の版に戻ります

前の版は `versions/` に残ります。確定したあとも、Gasho の画面の「前の版に戻す」で戻せます。

## 更新

1.x になったあとは、Web 版の「端末」画面を開き、「Gasho サーバー」の更新ボタンを押します。通常の表示では、「Gasho サーバーと gasho-daemon の更新」欄にあります。

gasho-hub が自分で `<取り先>/` から新しい版を取って入れ替えます（`hub.update`）。npm は使いません。自動では更新しません。

1. `versions/<版>` にすでにあれば、取らずにそれを使う（前の 1.x、切り替える前の TS 版の 0.x）。無ければ、1.x だけを取る。0.x（npm にしか無い）と 1.x でない版は、理由を付けて断る
2. `<取り先>/<版>/manifest.json` を読み、このマシンの tarball を取る（リダイレクトをたどる）。大きさと SHA-256 が `manifest.json` と合わなければ、何も変えずに失敗する
3. 展開して、`gasho-hub` があれば `versions/<版>` に置く（1.2.0 より前の版、画面を配る版は、`web/index.html` も）
4. その版を一度起動して確かめる：`version` がその版を言うこと、データベースの写しで `check-db` が通ること（画面を配る版は画面の `web/index.html`・`build.json` があること、TS 版の版は launcher の `--check` も）
5. データベースを `hub.db.before-<版>` に写して残す
6. 実行中のコマンドが終わるのを待つ（最長 2 分）。待つあいだ、新しいコマンドとプラグインの変更は断る。終わらなければ、更新をやめて受け付けを戻す
7. `trial.json` を書いて `current` を切り替え、75 で終わる。常駐の設定が起動し直す
8. 新しい版は、試しの期間（60 秒）のあいだ `/api/health` に答え、gasho-web が答えていれば確定する（1.2.0 より前の版は、画面があれば。`update.json` を書き、`trial.json` を消す）。使わなくなった版を片付ける（前の版は残す）。`hub.db.before-*` は、確定したときにだけ片付ける（確定した版と、最後に戻した版の写しは残す）
   - `update.json` を書けないとき（ディスクがいっぱいなど）は、確定しない。その版のまま動き、`trial.json`・前の版・`hub.db.before-*` を残す。前の版に戻す理由にはせず、次に起動したときの試しの期間で確定する。もう一度 install.sh を流しても、起動し直して確定をやり直す

### 画面を gasho-web に分ける版への更新

画面を配らず、gasho-web（[4rtofl/Gasho.Web](https://github.com/4rtofl/Gasho.Web)）に 7740 を渡す版は、`manifest.json` に `"gashoWeb": true` と書いてあります（4rtofl/Gasho.Epic#4）。1.1.0 からの版は、その版へ上げる前に、次のことを確かめます。どれかがだめなら、何も変えずに失敗し、理由を画面に出します。Gasho サーバーは今の版・今のポートのまま、画面もそのまま動きます。

1. `hub.env` の `GASHO_HUB_PORT`：書いていなければ、Gasho サーバーは 7742 に移る。gasho-web のポート（web.env の `GASHO_WEB_PORT`、既定 7740）と同じなら断る（その行を消す）。7742 以外のポートなら、gasho-web の `web.env`（`~/.config/gasho/web.env`）に `GASHO_HUB_URL` が無ければ断る（その行を消すか、web.env に `GASHO_HUB_URL=http://<ホスト名>:<ポート>` を書く）。gasho-hub は web.env を書かない
2. Gasho サーバーが 7742 に移るなら、つながっている gasho-daemon がどれも、capabilities で `canFollowHub: true` を言っていること（4rtofl/Gasho.Daemon#50。移ったあと、`/.well-known/gasho-hub` で見つけ直せる。付いていくのは、同じホストの中での変更だけ：[Gasho サーバーの URL を変えるとき](#gasho-サーバーの-url-を変えるとき)）。古い gasho-daemon は「先に gasho-daemon を上げてください」、`GASHO_HUB_URL` でつないでいるもの（`false` を言う）は「`GASHO_HUB_URL` を外すか、ポートを 7742 にする」と、機械の名前を付けて出し、付いていかない URL に変わるときの登録し直し方も添える。実行中のコマンドを待ったあと、切り替える前にもう一度確かめる
3. 新しい版を取って確かめたあと（画面が無いことは断る理由にしない）、gasho-web の最新のリリースを、gasho-web の install.sh と同じ所（`GASHO_WEB_RELEASES`、既定は `https://gasho.4rtofl.org/web`）から取る。`latest.json` を読み、大きさと SHA-256 を確かめて、`~/.local/share/gasho/hub/web-release/<版>/` に展開する（隠したフォルダーで組んでから名前を変える。置くのは 1 つの版だけで、前のものは消してから置く）。そこで `gasho-web version` と、127.0.0.1 の空いたポートで一度だけ `gasho-web start` を流し、`/web/config.json` がその版を答えるのを確かめてから止める（web.env はそのまま読む）

`web-release/` には gasho-web を置くだけで、gasho-web の `~/.local/share/gasho/web/`・常駐の設定・`~/.local/bin/gasho-web` には触りません（今の版が 7740 で画面を配っているあいだに gasho-web が起動しないように）。更新が途中で失敗したら、`web-release/` は消します。

切り替えた先の版（1.2.0 から）は、試しの期間に次のことをします。

1. 画面を配る版から来て、`web-release/` にも、入った gasho-web（`~/.local/share/gasho/web/current`）にも gasho-web が無ければ、ポートを取らずに止まり、前の版に戻る（理由に 1.1.0 からの上げ方を書く）
2. 自分のポート（7742）を取ったあと、`web-release/` の gasho-web を `gasho-web install` で入れる（gasho-web の `~/.local/share/gasho/web/` と常駐の設定を置き、7740 で起動する）。gasho-web が答えなければ、常駐を有効にし直して `gasho-web service install` で始める
3. gasho-web が 7740 で答え、`/.well-known/gasho-hub` が教える URL がこの Gasho サーバーに届くのを確かめてから、`web-release/` を消す。届くかどうかは、ポートの番号ではなく、その URL の `/api/health` へ実際につないで確かめる（Tailscale Serve などの中継を挟み、web.env の `GASHO_HUB_URL` が `https://<名前>.ts.net:8443` のように別のポートを指していてもよい。4rtofl/Gasho.Hub#36）。gasho-hub は起動ごとに乱数のしるしをメモリーに持ち、それをヘッダー `X-Gasho-Hub-Self` に付けて尋ねる。しるしが合えば `/api/health` は `"self": true` を足して答える。この答えだけは `GASHO_ALLOW_NETS` の確かめの前に返すので、中継の接続元が許されていなくても確かめは通る（しるしは答えに出さないので、外から分かるのは、当てたしるしが合ったかどうかだけ）。起動の直後は 30 秒ほど尋ね直し、転送（3xx）は追わない。gasho-web が loopback に 403 で答えるときは確かめない。gasho-web の常駐が始まらない、答えない、教える URL につながらない、その先が別の Gasho サーバーのときは、理由を残して gasho-web を止め、自分も止まる。次の起動で前の版に戻り、前の版がまた 7740 で画面を配る

その版の試しの期間に、画面を配る版へ移ってうまく起動せずに戻ってきたときは、一度だけ gasho-web の常駐を有効にし直して始めます（止めたあとなので）。

画面を配る版へ戻るとき（「前の版に戻す」、試しの期間に止まった版が戻るとき）は、先に gasho-web を止め、マシンの起動で始まらないようにします（Linux は `systemctl --user stop gasho-web` と `disable`、Mac は `launchctl bootout` と `disable`）。gasho-web の unit・plist とファイルは消しません。もう一度 1.2.0 からの版に上げると、2. で常駐を有効にし直して始めます。

1.0.x と TS 版は、上げる前の確かめをしません。1.0.x の「更新」からは、画面の無い版を入れずに失敗します（TS 版の「更新」は npm から取るので、もともと 1.x には上げられません）。どちらも、[1.0.x・TS 版から](#10xts-版から) のとおり、install.sh で 1.1.0 を入れてから上げます。

試しの期間に止まった版は、次に起動するときに前の版に戻ります（`rollback.json` に理由を書く。1 週間、画面に出る）。戻った版が起動しても、止まった版が migrate する前の `hub.db.before-<止まった版>` は残ります。ただし、TS 版に戻ったときは、TS 版が起動するときの片付けで `hub.db.before-1.x` が消えます（TS 版の振る舞い）。`update.json`・`trial.json`・`rollback.json`・`last-error.json` は、TS 版と同じ形です。

更新できるのは、install.sh で入れて常駐させた gasho-hub だけです。リポジトリからビルドして動かしているとき、常駐させずに動かしているときは、画面に理由と、入れ直すコマンドが出ます。

## コマンド

| コマンド | すること |
|---|---|
| `gasho-hub install` | install.sh が流す。このリリースを `versions/<版>/` に置いて常駐させる（ほかの版から引き継ぐ） |
| `gasho-hub service install` | 入っている版の常駐の設定を書き直して、起動し直す |
| `gasho-hub service print` | 常駐の設定のファイルを出す |
| `gasho-hub service use <版>` | ほかの版に切り替える（更新と同じく試しの期間つき） |
