<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 実行ログ

gasho-hub は、動いているあいだ（`gasho-hub start`）、何が起きたかを自分のフォルダーのファイルに残します。起動した版、gasho-daemon・gasho-senju・ブラウザーの接続と切断、認証と登録の失敗、データベースやプラグインの失敗、落ちたときの場所と理由が入ります。これまでの標準エラー（Linux は `journalctl --user -u gasho-hub`、Mac は `~/Library/Logs/gasho-hub.log`）にも出します。

`gasho-hub pair` などのほかのコマンドは、このファイルに書きません。

## 置き場

| OS | フォルダー |
|---|---|
| Linux | `~/.local/state/gasho/logs/gasho-hub/`（`XDG_STATE_HOME` が絶対の道なら、`$XDG_STATE_HOME/gasho/logs/gasho-hub/`） |
| macOS | `~/Library/Logs/gasho/gasho-hub/` |

`hub.env` に `GASHO_HUB_RUNLOG=<フォルダー>` を書くと置き場が変わり、`GASHO_HUB_RUNLOG=off` でファイルに残すのをやめます。フォルダーは持ち主だけが開ける権限（`0700`。広ければ狭める）、ファイルは `0600` です。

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

## 残さないもの

- トークン・パスワード・登録コード・`Authorization` と `Cookie` の値・URL の `?` から後ろは、書く前に `…` に置き換えます（標準エラーも同じ）。フォルダーの道とセッションの ID は残します
- 接続の相手が切断のときに送ってきた理由は書かず、閉じたコードだけを書きます。Web Push を送れなかったときは、送り先のホストと、HTTP の状態か失敗の種類（時間切れなど）だけを書きます
- プラグインが出力した文は、人やエージェントの書いた文を含むことがあるので、標準エラーにだけ出します
- 登録していないブラウザーの接続のように、同じ相手が繰り返すものは、10 分に 1 行だけ書き、その間の回数を次の行に付けます
- メモリー不足などで OS に止められたとき（SIGKILL）と、Go の実行環境が止めたとき（map への同時の書き込み、スタックのあふれなど）の理由は、ファイルに残せません。後のほうは標準エラーに出ます

## 落ちたとき

gasho-hub が panic で落ちるときは、理由・場所・呼び出しの順（引数の値は含まない）を、トークンなどを伏せてから、ファイルと標準エラーに書き、終了コード 2 で終わります。常駐なら、systemd・launchd が起動し直します。

## ファイルに書けないとき

ディスクがいっぱいのときやフォルダーを作れないときも、gasho-hub は動き続けます。書けなかった行は標準エラーに出し、書けるようになったら、書けなかった行の数と理由を 1 行残します。

## 標準エラー

標準エラーがただのファイルのとき（Mac の常駐の `~/Library/Logs/gasho-hub.log`。だれも古い行を消さない）は、起動と失敗（`warn`・`error`）の行だけを出します。journald や端末のときと、`GASHO_HUB_RUNLOG=off` のときは、全部の行を出します。
