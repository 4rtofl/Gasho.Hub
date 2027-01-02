<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# gasho-hub の入れ方

gasho-hub（Gasho サーバーの 1.x。Laravel Go で作っている）は、Gasho サーバーにするマシンで install.sh を流して入れます。動くのは macOS（Apple シリコン）・Linux（x86_64）・Windows（x64）です。Windows では、install.sh の代わりに exe で入れます（[Windows](#windows)）。

Gasho Canary のアプリからも入れられます。[ダウンロードのページ](https://gasho.app/download/)からアプリを入れて開き、「セットアップの方法」で「サーバーセットアップ」を選ぶと、SSH でつないだ macOS・Linux のマシンに、gasho-hub（画面では「中継サーバー」）と gasho-daemon を入れて、アプリも登録します。Windows のマシンを中継サーバーに選んだときは、exe をそのマシンで自分で開きます。1 台のコンピューターだけで使う「クイックセットアップ」では、gasho-hub は要りません。ここからは、コマンドで入れるときの説明です。

画面は、Gasho Canary のアプリです（macOS・Linux・Windows）。gasho-hub は 7742 で動き、アプリも gasho-daemon も 7742 につなぎます。ファイアウォールなどで、このポートを通してください。ブラウザーの画面を配っていた gasho-web（7740）の提供は終わり、install.sh は gasho-web を入れません（4rtofl/Gasho.Epic#1020）。前に入れた gasho-web が残っているマシンは、[gasho-web が使っていたポート（7740）](#gasho-web-が使っていたポート7740) を見てください。

```sh
curl -fsSL https://gasho.4rtofl.org/hub/install.sh | sh
```

- install.sh が使うのは `curl`・`tar`・`uname`・`mktemp`・`sha256sum`（Mac は `shasum -a 256`）だけです。Node.js は要りません
- `https://gasho.4rtofl.org/hub/install.sh` は、最新のリリースの install.sh です。版を決めて入れるときは `https://gasho.4rtofl.org/hub/<版>/install.sh` を使うか、`GASHO_HUB_VERSION` に版を書きます（install.sh がその版の install.sh を取って、代わりに流します）

  ```sh
  curl -fsSL https://gasho.4rtofl.org/hub/install.sh | GASHO_HUB_VERSION=1.128.0 sh
  ```

  1.128.0 までの版の install.sh は、gasho-web も入れます
- 取り先は `GASHO_HUB_RELEASES` で変えられます（既定は `https://gasho.4rtofl.org/hub`）。tarball は `<取り先>/<版>/<ファイル>` です
- Gasho サーバーには、リリースのチャネル（Beta・Stable）がありません。いつも `/hub/install.sh`（最新）で入れます。前にあった `/hub/stable/install.sh` でも、同じ最新の版が入ります（[compatibility.md](compatibility.md#配信の-hubstable)）
- 1.2.0 より前の版（1.1.x・1.0.x・TS 版の 0.x）が入っているマシンでも、同じ install.sh を流します（[1.2.0 より前の版から](#120-より前の版から)）

## install.sh がすること

1. このマシンの tarball（`gasho-hub-darwin-arm64.tar.gz`・`gasho-hub-linux-x64.tar.gz`）を、`<取り先>/<版>/` から一時フォルダーに取る。一時フォルダーは、`TMPDIR` を指定していればその中、無ければ `/tmp` に作る。`/tmp` でプログラムを実行できないマシン（noexec で mount したサーバーなど）では、入れる先の隣（`~/.local/share/gasho/`）に作る。`TMPDIR` を指定していて、そこで実行できないときは、ほかの場所は使わず、そう伝えて 1 で終わる
2. install.sh に書き込まれた SHA-256 と合うかを確かめる。合わなければ、何も変えずに 1 で終わる
3. 展開して、中の `gasho-hub install` を流し、その終わりの番号で終わる
4. 一時フォルダーを消す

tarball には、`gasho-hub` と、プラグインの hub の部分を動かす `gasho-plugin-host` が入っています。ブラウザーで gasho-hub を開くと、Gasho Canary のアプリの入れ方と、残っている gasho-web の止め方のページを出します。

`gasho-hub install` は、次のものを置きます。

| もの | 場所 |
|---|---|
| gasho-hub | `~/.local/share/gasho/hub/versions/<版>/`（`GASHO_HUB_HOME` で変えられる。既定は `$XDG_DATA_HOME/gasho/hub`）。隠したフォルダーに写してから名前を変える |
| 動かす版へのリンク | `~/.local/share/gasho/hub/current` → `versions/<版>` |
| コマンド | `~/.local/bin/gasho-hub` → `…/current/gasho-hub`。`~/.local/bin` が PATH に無ければ、ログインシェルの設定ファイルに 1 行足す |
| 常駐の設定 | Linux は systemd のユーザーのサービス（`~/.config/systemd/user/gasho-hub.service`）、Mac は launchd のエージェント（`~/Library/LaunchAgents/local.gasho.hub.plist`）。名前は TS 版と同じ。前のファイルは `.bak` に残す |

初めて入れるときに常駐を始められなければ（Linux で `systemctl --user` が systemd につながらないときなど）、`current` と常駐の設定を流す前の形に戻し、理由を出して 1 で終わります。原因を直してもう一度流すと、常駐が始まります。それまで、`~/.local/bin/gasho-hub` のリンクの先はありません。

常駐の設定は `/bin/sh` を起動し、`current/gasho-hub` を起動します。

`GASHO_HUB_PORT`（既定 7742）などの設定は、常駐の設定ではなく `~/.config/gasho/hub.env`（`GASHO_HUB_ENV` で変えられる。1 行に `名前=値`）に書きます。TS 版と同じファイルです。データベース（`~/.local/share/gasho/hub.db`）もそのまま使います。

### gasho-web が使っていたポート（7740）

7742 に移る前の gasho-hub（1.1.x まで）に登録した gasho-daemon・gasho-senju・アプリは、7740 の URL を覚えています。これらは、つながらなくなると `/.well-known/gasho-hub` を読んで、新しい URL を見つけます。前は gasho-web が 7740 で答えていました。今は、7740 が空いていれば gasho-hub が引き取って答えます（4rtofl/Gasho.Hub#411）。

- 引き取った 7740 が答えるのは、`/.well-known/gasho-hub` と、アプリの入れ方のページだけです。`/api/`・`/ws/`・`/plugins/`・`/media/` は 404 です。つないでよいネットワーク（`GASHO_ALLOW_NETS`）と、待ち受けるアドレス（`GASHO_HUB_HOST`）は、7742 と同じです
- 7740 をほかのプログラム（gasho-web など）が使っていても、gasho-hub は起動し、7742 で動きます。10 秒ごとに見て、空いたら、起動し直さずに引き取ります。gasho-web が入っているマシンでは、gasho-web が起動し直しただけのときに取らないように、30 秒続けて空いているのを待ちます
- ポートは `GASHO_WEB_PORT` で変えられます（`hub.env`、無ければ gasho-web の `web.env`、無ければ 7740）。`GASHO_WEB_PORT=0` なら引き取らず、gasho-web の画面（下の[オリジン](#gasho-web-の画面のオリジン)）も許しません

教える URL は、次の順で決めます。

1. `hub.env` の `GASHO_HUB_URL`
2. gasho-web の `~/.config/gasho/web.env` の `GASHO_HUB_URL`（読むだけで、書きません。使ったときは、起動のログに出します）
3. 尋ねてきた URL のホスト名と、gasho-hub のポート（例：`http://<ホスト名>:7742`）

`http://`・`https://` の URL でない値は、ログに出して、次へ進みます。

#### 残っている gasho-web を止める

gasho-hub を更新しても、動いている gasho-web は止まりません。ファイルも設定も変えません。要らなくなったら、次のように止めます。

```sh
# Linux
systemctl --user disable --now gasho-web

# macOS
launchctl bootout gui/$(id -u)/local.gasho.web
launchctl disable gui/$(id -u)/local.gasho.web
```

止めると、1 分ほどで gasho-hub が 7740 を引き取ります。

- `web.env` を消す前に、`GASHO_HUB_URL`・`GASHO_WEB_PORT` の行があれば、`hub.env` に写します。写さないと、教える URL とポートが既定に戻ります
- gasho-web のファイル（`~/.local/share/gasho/web/`・`~/.local/bin/gasho-web`）を消すと、「前の版に戻す」で 1.128.0 までの版へ戻れなくなります（その版は gasho-web を要るので、理由を残して新しい版に戻ります）。止めただけなら戻れますが、その版は gasho-web をまた起動します

#### gasho-web をまた使う

引き取ったあとで gasho-web をまた動かすには、7740 を空けるために、次の順に起動します。

```sh
# Linux（macOS は launchctl の bootout・enable・bootstrap で、同じ順に）
systemctl --user stop gasho-hub
systemctl --user enable --now gasho-web
systemctl --user start gasho-hub
```

gasho-hub を止めているあいだは、アプリと gasho-daemon の接続が切れます。始めると、自分でつなぎ直します。

### gasho-web の画面のオリジン

残っている gasho-web が配る画面は、gasho-hub の `/api/`・`/ws/client`・`/plugins/`・`/plugin-assets/`・`/media/` を使います（4rtofl/Gasho.Epic#4）。許すのは、次のオリジン（画面を開いた URL の `scheme://ホスト名:ポート`）のページです。

- gasho-hub 自身のオリジン
- gasho-hub を開いたのと同じホスト名で、ポートが `GASHO_WEB_PORT`（既定 7740）のもの。http・https のどちらも
- `GASHO_HUB_ALLOW_ORIGINS` に書いたもの。カンマで区切る（例：`GASHO_HUB_ALLOW_ORIGINS=https://gasho.example.ts.net:8443`）。HTTPS の proxy の後ろで、gasho-web を別の名前やポートで出すときに使う

許したオリジンには、CORS のヘッダー（credentials つき）を付けて答えます。許していないオリジンのページからの、Cookie つきの要求は 403 で断り、`/ws/client` は Origin があれば同じく確かめます。`/ws/daemon` は Origin を見ません。どちらの設定も、読めない値なら起動しません。

ログインの Cookie（`gasho_device`）は `SameSite=Strict` のままです。SameSite はホスト名で決まり、ポートを見ないので、同じホスト名の別のポートの画面からも送られます。

### ログインしていないあいだも動かす（Linux）

Linux では、`loginctl enable-linger <ユーザー>` を一度流しておきます（要るときは install が出します）。gasho-hub は、マシンの起動のあとログインを待たずに始まり、ログアウトしても止まりません。ほかの利用者もログインするマシンでは、必ず有効にします。

## Windows

Windows 11（x64）では、GitHub のリリースの `gasho-hub-windows-x64.exe` で入れます（4rtofl/Gasho.Hub#469）。WSL も管理者の権限も要りません。winget・MSI では配っていません。

### 入れる

[最新のリリース](https://github.com/4rtofl/Gasho.Hub/releases/latest)から `gasho-hub-windows-x64.exe` を落として開きます。PowerShell なら、次の 1 行で入ります。

```powershell
curl.exe -fsSLo "$env:TEMP\gasho-hub-setup.exe" https://github.com/4rtofl/Gasho.Hub/releases/latest/download/gasho-hub-windows-x64.exe; & "$env:TEMP\gasho-hub-setup.exe"
```

入れ終わると gasho-hub が動き始め、登録コードと、アプリをつなぐ手順を表示します。あとで登録コードを出すときは、新しいターミナルで `gasho-hub pair` を流します。

- exe には署名がありません。ブラウザーで落として開くと、SmartScreen の「Windows によって PC が保護されました」が出ることがあります。SHA-256 を確かめてから、「詳細情報」→「実行」を選びます。SHA-256 は、リリースの `gasho-hub-windows-x64.exe.sha256` にあります

  ```powershell
  Get-FileHash .\gasho-hub-windows-x64.exe -Algorithm SHA256
  ```

- 版を決めて入れるときは、`https://github.com/4rtofl/Gasho.Hub/releases/download/hub-v<版>/gasho-hub-windows-x64.exe` を使います
- ほかのマシンからつなぐには、Windows のファイアウォールで 7742 を通します。これだけは管理者の権限が要ります。管理者の PowerShell で、次を流します（同じマシンの中で `http://127.0.0.1:7742` につなぐだけなら要りません）

  ```powershell
  New-NetFirewallRule -DisplayName "gasho-hub" -Direction Inbound -Protocol TCP -LocalPort 7742 -Profile Private -Action Allow
  ```

  それでもつながらないときは、「受信の規則」に gasho-hub.exe を止める規則が無いかを見ます。Windows は、ファイアウォールの確認を断ったときなどにこの規則を作り、許す規則より優先します

### 置くもの

| もの | 場所 |
|---|---|
| gasho-hub | `%LOCALAPPDATA%\gasho\hub\versions\<版>\`（`GASHO_HUB_HOME` で変えられる）。`gasho-hub.exe`・`gasho-hub-service.exe`・`gasho-plugin-host.exe` |
| 動かす版 | `%LOCALAPPDATA%\gasho\hub\current`。`versions\<版>` を指すジャンクション（作るのに管理者の権限が要らない） |
| コマンド | `…\hub\current` を、利用者の環境変数 `Path` に足す。すでに開いているターミナルには効かない |
| 自動起動 | レジストリの `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` の `GashoHub` と、`…\hub\service.json` |
| ログ | `…\hub\gasho-hub.log`（標準エラー。10 MB で `gasho-hub.log.1` に移す） |
| 実行ログ | `%LOCALAPPDATA%\gasho\logs\gasho-hub\`（日付ごと。[logs.md](logs.md)） |
| データ | `%LOCALAPPDATA%\gasho\hub.db` と、同じフォルダーのプラグイン |
| 設定 | `%USERPROFILE%\.config\gasho\hub.env`。書き方はほかの OS と同じ |

データと設定のフォルダーは、入れた利用者と SYSTEM だけが開けます。同じマシンのほかの利用者は読めません。

`GASHO_HUB_HOME` に、まだ無いフォルダーを書くと、gasho-hub がそのフォルダーを作り、同じように本人と SYSTEM だけにします。前からあるフォルダーを書いたときは、次のようにします。

- フォルダーと、中にあるファイルの権限は変えません。gasho-hub が中に置くもの（`versions`・`current`・`service.json`・ログなど）は、そのものを本人と SYSTEM だけにします
- 次のフォルダーには入れず、何も変えずに終わります：ほかの利用者が、中のものを消したり置き換えたりできるフォルダー（フル コントロールを許しているなど）、ほかの利用者が持ち主のフォルダー、gasho-hub が使う名前（`versions`・`service.json` など）のものが、gasho-hub のものでなく置いてあるフォルダー
- フォルダーの名前をほかの利用者が変えられるときは、フォルダーごと別のものに置き換えられることまでは防げません。ほかの利用者を信頼できないマシンでは、既定の場所のまま使います

gasho-hub は、サインインすると始まり、サインアウトすると止まります。窓を出さない `gasho-hub-service.exe` が起動し、gasho-hub が落ちたら起動し直します。マシンを起動しただけでは始まりません。

### 更新する

ほかの OS と同じく、アプリの「端末」画面の更新ボタンを押します（[更新](#更新)）。登録とデータは残り、新しい版が起動しなければ前の版に戻ります。新しい exe を落として開いても、同じ形で引き継ぎます。

- 試しの期間（60 秒）のあいだにサインアウトすると、新しい版が止まったと見なし、次のサインインで前の版に戻ることがあります。そのときは、もう一度更新します
- 使わなくなった版のフォルダーは、`gasho-hub-service.exe` がその中から動いているあいだは消せません。次のサインインのあとの更新で片付けます

### 取り除く

```powershell
gasho-hub uninstall
```

gasho-hub を止め、自動起動の設定、`Path` に足したもの、`%LOCALAPPDATA%\gasho\hub`、プラグインのキャッシュを消します。`GASHO_HUB_HOME` で選んだフォルダーでは、gasho-hub が置いたものだけを消し、ほかのファイルとフォルダーは残します。登録とデータ（`hub.db`）、プラグイン、`hub.env` は、入れ直したときのために残します。実行ログも残します。残したものは場所を表示します。要らなければ、手で消します。足したファイアウォールの規則も残るので、管理者の PowerShell で `Remove-NetFirewallRule -DisplayName "gasho-hub"` を流します。

## `http://` を使ってよい場面

gasho-hub は `http://` で待ち受けます。`http://` は通信を暗号化しないので、アプリ・gasho-daemon・gasho-senju からつなぐ URL は、次のように選びます。

- `http://<ホスト名>` は、自宅の LAN のような、信頼できるネットワークの中だけで使います。同じマシンの中（`127.0.0.1`）と、Tailscale のアドレス（Tailscale が暗号化する。Tailscale は動かしたままにする）でも使えます
- ノート PC やスマートフォンのように外へ持ち出す機械は、LAN の中で使うときも、Tailscale のアドレスか、HTTPS の中継の `https://` の URL でつなぎます。LAN の `http://` の URL で登録した機械を持ち出すときは、先に登録し直します（[Gasho サーバーの URL を変えるとき](#gasho-サーバーの-url-を変えるとき)）
- Tailscale のアドレスでつなぐときは、`hub.env` に `GASHO_ALLOW_NETS=lan,tailscale` を書きます（既定は `lan` だけ）

4rtofl/Gasho.Daemon#389 からの gasho-daemon は、同じマシンの中と Tailscale のほかの `http://` で登録していると、注意を出します。公の IP アドレスへの `http://` の新しい登録は、`--allow-http` を付けないと断ります。

### HTTPS の中継を同じマシンに置くとき

Tailscale Serve などの中継を Gasho サーバーと同じマシンに置くときは、gasho-hub が `127.0.0.1` だけで待ち受けるようにして、`http://` の口をほかのマシンに開きません。待ち受けるアドレスは `GASHO_HUB_HOST` で、既定は `0.0.0.0`（すべてのアドレス）です。

中継が `https://gasho.example.ts.net` を 7742 へ渡すときは、次のように書きます。

```sh
# ~/.config/gasho/hub.env
GASHO_HUB_HOST=127.0.0.1
GASHO_HUB_URL=https://gasho.example.ts.net
```

- 書いたら、`gasho-hub service install` で起動し直します
- `GASHO_HUB_URL` は、`/.well-known/gasho-hub` で教える URL です（[gasho-web が使っていたポート](#gasho-web-が使っていたポート7740)）。書かないと、尋ねてきたホスト名と 7742 を教えます
- `http://<ホスト名>:7740`・`http://<ホスト名>:7742` ではつながらなくなります。その URL で登録していた機械は、中継の URL で登録し直します（同じマシンの gasho-daemon は `http://127.0.0.1:7742` でもよい）
- 中継を通る接続は、接続元が `127.0.0.1` になり、`GASHO_ALLOW_NETS` では絞れません。つないでよい相手は、中継の側で絞ります

### Gasho サーバーの URL を変えるとき

つながらなくなった gasho-daemon・gasho-senju・アプリは、`/.well-known/gasho-hub` を読んで、新しい URL に自分で付いていきます。付いていくのは、登録したときと同じホストの中での変更（ポートの変更と、`http://` から `https://` への変更）だけです（4rtofl/Gasho.Epic#1430）。

別のホストの URL に変えたとき（IP アドレスから名前に変えたときも）と、`https://` から `http://` に変えたときは、登録は変わりません。それぞれの機械で登録し直します。gasho-daemon は次のようにします。

```sh
gasho-hub pair                                                   # Gasho サーバーで、登録コードを出す
gasho-daemon register --server <新しい URL> --code <登録コード>   # working server で
```

登録し直した機械は、新しい端末として一覧に出ます。前の登録は、「端末」の画面か `gasho-hub revoke <ID>` で取り消します。

## 新しいマシン

install.sh を流すと、置いてから常駐を始めます。始まったら、アプリやマシンを登録します（アプリは[ダウンロードのページ](https://gasho.app/download/)から Gasho Canary を入れ、初めの画面の「始める」→「Gasho サーバーを構築済み？」から `http://<ホスト名>:7742` と登録コードを入れる。gasho-daemon は `--server http://<ホスト名>:7742` で登録する。信頼できるネットワークの外からもつなぐ機械の URL は、[`http://` を使ってよい場面](#http-を使ってよい場面)）。hub.db がすでにある（前に手で動かした）ときは、切り替えの前に `hub.db.before-<版>` に写して残します。

```sh
gasho-hub pair
```

`gasho-hub pair` は、登録コード（10 分のあいだ、1 回だけ使える）を出します。`--kind` を付けると、その種類の登録だけに使えるコードになります。付けなければ、どの種類の登録にも使えます。

```sh
gasho-hub pair --kind browser   # アプリ（Gasho Canary など）
gasho-hub pair --kind machine   # working server（gasho-daemon）
gasho-hub pair --kind senju     # Senju（gasho-senju）
```

違う種類の登録に使うと断られますが、コードは使ったことにならず、正しい種類の登録に使えます。端末を取り消すと、その端末の画面で出した未使用のコードも使えなくなります。

ポート（既定 7742）を、ほかのプログラムが使っているときは、常駐の設定だけを書いて始めません。そのプログラムを止めてから、出てきたコマンド（`systemctl --user start gasho-hub` など）か、もう一度 install.sh を流して始めます。

## 引き継ぎ

1.2.0 からの版が常駐しているマシンで install.sh を流すと、更新と同じ形で引き継ぎます。

1. 新しい版を `versions/<版>/` に置き、その版で `version` と、データベースの写しでの `check-db` を流して確かめる
2. データベースを `hub.db.before-<版>` に写して残す
3. `trial.json` を書いて `current` を新しい版に切り替え、常駐の設定を書き直して、Gasho サーバーを起動し直す
4. 試しの期間（60 秒、`GASHO_HUB_PROBATION_MS`）が済むまで待って、結果を出す

| 出すこと | 終わりの番号 |
|---|---|
| `gasho-hub <版> runs and is confirmed`：新しい版で動いている | 0 |
| `gasho-hub <版> did not start well, so it went back to <前の版>: <理由>`：新しい版が試しの期間に止まったので、前の版に戻した。画面にも、戻ったことと理由が出る | 1 |
| `gasho-hub <版> is not confirmed yet; …`：待つあいだに結果が出なかった。うまく起動しなければ、あとで自分で前の版に戻る。ログを見る（Linux は `journalctl --user -u gasho-hub -n 100`、Mac は `~/Library/Logs/gasho-hub.log`。日付ごとのファイルは [logs.md](logs.md)） | 2 |

- 登録したアプリとマシンは、そのまま使えます（同じ hub.db を使う）
- 切り替えの途中で終わったとき（Ctrl-C や SSH の切断など）は、もう一度流すと、切り替えからやり直します
- 同じ版が入っていて常駐が動いているときは、常駐の設定とリンクだけを直します（`gasho-hub <版> is installed already`）。常駐が止まっていれば始めます。ポートをほかのプログラムが使っていれば、始めずに、新しく入れるときと同じ案内を出します

前の版は `versions/` に残ります。確定したあとも、Gasho の画面の「前の版に戻す」で戻せます。

## 1.2.0 より前の版から

1.1.x・1.0.x と TS 版（npm の `@4rtofl/gasho-hub`、0.x）は、画面を自分で 7740 から配っていました。今の版は画面を配らないので、これらの版から画面の「更新」では上げられません。install.sh を流して入れ直します。

```sh
curl -fsSL https://gasho.4rtofl.org/hub/install.sh | sh
```

- 登録したアプリとマシン、設定（`hub.env`）は、そのまま使えます。gasho-hub は 7742 に移ります（`hub.env` に `GASHO_HUB_PORT` があれば、そのポートのまま）。7740 で登録した gasho-daemon は、7740 を引き取った gasho-hub に教わって、7742 に付いていきます。付いていけない古い gasho-daemon は、登録し直します
- 前の版へ自分で戻る道は付きません。試しの期間は無く、「前の版に戻す」にも出ません。hub.db は、入れ替える前に `hub.db.before-<版>` に写して残します
- 1.1.x で画面の「更新」を押すと、新しい版は、ポートを取る前に止まって 1.1.x に戻ります。画面には「画面を配らないので、…画面での更新では上げられません」という理由と、上のコマンドが出ます。1.1.x は、そのまま動き続けます。1.0.x は、新しい版を入れずに失敗します

## 更新

アプリの「端末」画面を開き、「Gasho サーバー」の更新ボタンを押します。通常の表示では、「Gasho サーバーと gasho-daemon の更新」欄にあります。

gasho-hub が自分で `<取り先>/` から新しい版を取って入れ替えます（`hub.update`）。npm は使いません。自動では更新しません。

1. `versions/<版>` にすでにあれば、取らずにそれを使う（前の版）。無ければ取る。1.2.0 より前の版と 1.x でない版は、理由を付けて断る
2. `<取り先>/<版>/manifest.json` を読み、このマシンの tarball を取る（リダイレクトをたどる）。大きさと SHA-256 が `manifest.json` と合わなければ、何も変えずに失敗する
3. 展開して、`gasho-hub` があれば `versions/<版>` に置く
4. その版を一度起動して確かめる：`version` がその版を言うこと、データベースの写しで `check-db` が通ること
5. データベースを `hub.db.before-<版>` に写して残す
6. 実行中のコマンドが終わるのを待つ（最長 2 分）。待つあいだ、新しいコマンドとプラグインの変更は断る。終わらなければ、更新をやめて受け付けを戻す
7. `trial.json` を書いて `current` を切り替え、75 で終わる。常駐の設定が起動し直す
8. 新しい版は、試しの期間（60 秒）のあいだ `/api/health` に答えていれば確定する（`update.json` を書き、`trial.json` を消す）。使わなくなった版を片付ける（前の版は残す）。`hub.db.before-*` は、確定したときにだけ片付ける（確定した版と、最後に戻した版の写しは残す）
   - `update.json` を書けないとき（ディスクがいっぱいなど）は、確定しない。その版のまま動き、`trial.json`・前の版・`hub.db.before-*` を残す。前の版に戻す理由にはせず、次に起動したときの試しの期間で確定する。もう一度 install.sh を流しても、起動し直して確定をやり直す

動いている gasho-web は、更新のあいだも、そのあとも、そのままです。1.128.0 までの版が更新の用意に使った `~/.local/share/gasho/hub/web-release/` は、確定したあとに消します。

試しの期間に止まった版は、次に起動するときに前の版に戻ります（`rollback.json` に理由を書く。1 週間、画面に出る）。戻った版が起動しても、止まった版が migrate する前の `hub.db.before-<止まった版>` は残ります。

更新できるのは、install.sh（Windows は exe）で入れて常駐させた gasho-hub だけです。リポジトリからビルドして動かしているとき、常駐させずに動かしているときは、画面に理由と、入れ直すコマンドが出ます。

## コマンド

| コマンド | すること |
|---|---|
| `gasho-hub install` | install.sh（Windows は exe）が流す。このリリースを `versions/<版>/` に置いて常駐させる（ほかの版から引き継ぐ） |
| `gasho-hub service install` | 入っている版の常駐の設定を書き直して、起動し直す |
| `gasho-hub service print` | 常駐の設定のファイルを出す |
| `gasho-hub service use <版>` | ほかの版に切り替える（更新と同じく試しの期間つき） |
| `gasho-hub uninstall` | 取り除く（Windows だけ。[取り除く](#取り除く)） |
