<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 実行ログ

gasho-hub は、動いているあいだ（`gasho-hub start`）、何が起きたかを自分のフォルダーのファイルに残します。起動した版、gasho-daemon・gasho-senju・ブラウザーの接続と切断、認証と登録の失敗、データベースやプラグインの失敗、落ちたときの場所と理由が入ります。これまでの標準エラー（Linux は `journalctl --user -u gasho-hub`、Mac は `~/Library/Logs/gasho-hub.log`、Windows は `%LOCALAPPDATA%\gasho\hub\gasho-hub.log`）にも出します。

`gasho-hub pair` などのほかのコマンドは、このファイルに書きません。

## 置き場

| OS | フォルダー |
|---|---|
| Linux | `~/.local/state/gasho/logs/gasho-hub/`（`XDG_STATE_HOME` が絶対の道なら、`$XDG_STATE_HOME/gasho/logs/gasho-hub/`） |
| macOS | `~/Library/Logs/gasho/gasho-hub/` |
| Windows | `%LOCALAPPDATA%\gasho\logs\gasho-hub\` |

`hub.env` に `GASHO_HUB_RUNLOG=<フォルダー>` を書くと置き場が変わり、`GASHO_HUB_RUNLOG=off` でファイルに残すのをやめます。フォルダーは持ち主だけが開ける権限（`0700`。広ければ狭める）、ファイルは `0600` です。Windows では、gasho-hub が作るフォルダーと、その中のファイルは、本人と SYSTEM だけが開けます。

Windows で `GASHO_HUB_RUNLOG` に前からあるフォルダーを書くと、そのフォルダーの権限は変えません。

- 本人・SYSTEM・Administrators だけを許しているフォルダーなら、そのまま使います（ログのファイルは、管理者も開けることがあります）
- ほかの相手も許しているか、持ち主がほかの相手のフォルダーには書きません。理由と直し方を標準エラーに 1 行出し、ファイルなしで動きます。まだ無いフォルダーを書くか、そのフォルダーの権限を本人・SYSTEM・Administrators だけにします

Windows の `gasho-hub uninstall` は、実行ログのフォルダーを残し、場所を表示します（登録やプラグインと同じ）。要らなければ、手で消します。

## ファイルの形

1 行に 1 つの JSON です。時刻は UTC です。

```json
{"at":"2027-01-02T03:04:05.678Z","level":"info","from":"relay","text":"gasho-daemon \"ubuntu\" (3f2b…) connected from 192.168.1.20, version \"1.40.0\""}
```

- `level`：`error`（頼まれたことか gasho-hub そのものが失敗した）・`warn`（うまくいかないことがあったが続けている）・`info`
- `from`：書いた所（gasho-hub のパッケージの名前、`http`、`panic`）
- `text`：8 KiB を超えた分は切り、`…(+<切ったバイト数> bytes)` を付けます

ファイルの名前は `<UTC の日付>-<番号>.jsonl`（`20270102-000.jsonl`）です。UTC の日付が替わるか、10 MB になると、次のファイルに移ります。書き終えたファイルは gzip で圧縮し、名前に `.gz` が付きます。30 日を過ぎたファイルと、合計が 50 MB を超えた分は、古いものから消します。いま書いているファイルは消しません。

同じフォルダーに 2 つの gasho-hub が書くとき（更新で入れ替わるときなど）は、それぞれ別の番号のファイルに書きます。`.new` と `.sweep` は、番号を決めるときと掃除のときに、ほかの gasho-hub を待たせるためのファイルです。ファイルをまたぐ行の順は、時刻で見ます。

```sh
cd ~/.local/state/gasho/logs/gasho-hub
tail -f "$(ls *.jsonl | tail -n 1)"      # いまのログ
zcat -f *.jsonl* | grep '"level":"error"' # 残っているぶん全部から
```

```powershell
cd "$env:LOCALAPPDATA\gasho\logs\gasho-hub"
Get-Content -Wait -Encoding utf8 (Get-ChildItem *.jsonl | Select-Object -Last 1)   # いまのログ
```

Windows では、ほかのプログラムが開いているファイルを消せません。書き終えたファイルを `Get-Content -Wait` などで開いたままにすると、圧縮と削除は、閉じたあとの掃除（次のファイルに移るときと、gasho-hub が起動するとき）まで延びます。そのあいだも行は失われず、次の行も書けます。

## 残さないもの

- トークン・パスワード・登録コード・`Authorization` と `Cookie` の値・URL の `?` から後ろは、書く前に `…` に置き換えます（標準エラーも同じ）。フォルダーの道とセッションの ID は残します
- URL のパスワードに、符号化していない `@`・`/`・`?` が入っていると、普通の URL と見分けられず、一部が残ることがあります：`https://u:p@q/ss@host/x` の `q/ss`、`https://u:12/ss@host/x` の全部、`https://u:pa/ss?x@host/y` の `ss`
- 接続の相手が切断のときに送ってきた理由は書かず、閉じたコードだけを書きます。Web Push を送れなかったときは、送り先のホストと、HTTP の状態か失敗の種類（時間切れなど）だけを書きます
- プラグインが出力した文は、人やエージェントの書いた文を含むことがあるので、標準エラーにだけ出します。標準エラーもファイルに残るとき（Mac の常駐の `~/Library/Logs/gasho-hub.log` と、Windows の常駐の `gasho-hub.log`）は、`GASHO_HUB_RUNLOG=off` でも、どこにも出しません
- 登録していないブラウザーの接続のように、同じ相手が繰り返すものは、10 分に 1 行だけ書き、その間の回数を次の行に付けます
- メモリー不足などで OS に止められたとき（SIGKILL）と、Go の実行環境が止めたとき（map への同時の書き込み、スタックのあふれなど）の理由は、ファイルに残せません。後のほうは標準エラーに出ます

## 落ちたとき

gasho-hub が panic で落ちるときは、理由・場所・呼び出しの順（引数の値は含まない）を、トークンなどを伏せてから、ファイルと標準エラーに書き、終了コード 2 で終わります。ファイルには改行を 1 つ先に付けて書くので、その前に空の行が入ることがあります。常駐なら、systemd・launchd（Windows は `gasho-hub-service.exe`）が起動し直します。

## 終わるとき

gasho-hub が終わるときは、書いている途中の行と、掃除が今のファイルを終えるのを、合わせて 2 秒まで待ちます。終わり始めたあとの新しい行は、ファイルに書きません。ディスクが遅くて 2 秒で書き終わらなかった 1 行は、そのあとで書かれることがあります。

## ファイルに書けないとき

ディスクがいっぱいのときやフォルダーを作れないときも、gasho-hub は動き続けます。起動したときに書けなければ、理由を標準エラーに 1 行出します。書けなかった行は標準エラーに出し、書けるようになったら、書けなかった行の数と理由を 1 行残します。

## 標準エラー

標準エラーがただのファイルのとき（Mac の常駐の `~/Library/Logs/gasho-hub.log`。だれも古い行を消さない）は、起動と失敗（`warn`・`error`）の行だけを出します。journald や端末のときと、`GASHO_HUB_RUNLOG=off` のときは、全部の行を出します（ただのファイルには、`off` でもプラグインが出力した文を出しません）。

Windows では、`gasho-hub-service.exe` が gasho-hub の標準エラーを受け取って `gasho-hub.log` に書き、10 MB で `gasho-hub.log.1` に移します。古い行が消えるので、プラグインが出力した文のほかは、全部の行を出します（`GASHO_HUB_RUNLOG=off` のときも同じ）。このファイルには、gasho-hub の起動し直しなど、`gasho-hub-service.exe` が書く行も入ります（トークンなどは同じように伏せます）。実行ログのファイルは gasho-hub だけが、`gasho-hub.log` は `gasho-hub-service.exe` だけが書きます。
