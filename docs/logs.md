<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 実行ログ

gasho-hub は、動いているあいだ（`gasho-hub start`）、何が起きたかを自分のフォルダーのファイルに残します。起動した版、gasho-daemon・gasho-senju・ブラウザーの接続と切断、認証と登録の失敗、データベースやプラグインの失敗、落ちたときの場所と理由が入ります。これまでの標準エラー（Linux は `journalctl --user -u gasho-hub`、Mac は `~/Library/Logs/gasho-hub.log`、Windows は `%LOCALAPPDATA%\gasho\hub\gasho-hub.log`）にも出します。

`gasho-hub pair` などのほかのコマンドは、このファイルに書きません。

読み方は 2 つあります。gasho-hub のマシンでは `gasho-hub logs`（下の「コマンドで読む」）、登録した端末では Gasho の画面です（下の「画面から読む」）。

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

ファイルを直に読むこともできます。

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

## コマンドで読む

`gasho-hub logs` は、gasho-hub が止まっていても、動いていても、残っているログを読みます。圧縮した前の日の分も続けて出します。`gasho-daemon logs`・`gasho-senju logs` と、引数も出方も同じです。

```sh
gasho-hub logs                                    # 新しい 200 行を、古い順に出す（最後が最新）
gasho-hub logs --since 2027-01-01 --level warn    # その日からの、warn と error
gasho-hub logs --grep relay --limit 0             # 「relay」を含む行を、すべて
```

| 引数 | 意味 |
|---|---|
| `--since <日付か時刻>`・`--until <日付か時刻>` | その時刻から・その時刻より前の行。そのマシンの時刻帯で読む。`2027-01-02`・`"2027-01-02 12:04:05"`・`12:04`（今日）。日付だけの `--until` は、その日の終わりまで |
| `--level <error\|warn\|info\|debug>` | その重さ以上の行 |
| `--grep <文>` | 文か出どころにその文を含む行（英字の大文字と小文字は分けない） |
| `--limit <行数>` | 出す行の数（既定は 200。0 ならすべて） |
| `--json` | ファイルの行のまま（1 行に 1 つの JSON）出す |

- 1 行は `2027-01-02 12:04:05.678 warn relay: 文` の形です。文の 2 行目からは字下げし、端末の表示を変える制御文字と、文字の向きを変える制御文字（U+202E など）は `�` に替えます（`--json` では、ファイルの行のまま）
- 日付だけのときの境は、その日が実際に始まる最初の時刻です（夏時間で 0 時が無い日も）。夏時間で飛ばされて無い時刻は、引数の誤りにします。2 度ある時刻は、`--since` では先のほう、`--until` では後のほうです
- 読めないファイルがあるときは、読めた行を出し、標準エラーに 1 行で知らせます。見たものがどれも読めないときは、1 で終わります
- ログや当てはまる行が無いときは、そのことを標準エラーに書いて、0 で終わります。引数が正しくないときは、使い方を標準エラーに書いて、1 で終わります
- 読む場所は、`hub.env` の `GASHO_HUB_RUNLOG` も含めて、gasho-hub と同じ決め方です

## 画面から読む

登録した端末が頼むと、gasho-hub が、gasho-daemon・gasho-senju に取り次ぐか、自分のログを読んで、頼んだ画面にだけ返します（4rtofl/Gasho.Epic#2233、4rtofl/Gasho.Hub#467）。型の正は Gasho.Daemon の `protocol/schema/protocol.ts`（`LogQuery`・`LogPage`）、gasho-hub の実装は `go/internal/relay/logs.go`、試験は `logs_test.go` です。

| どこ | 形 |
|---|---|
| 画面 → gasho-hub | `{ type: "log.get", requestId, target, machine?, device?, cursor?, since?, until?, level?, text?, limit }`。`target` は `daemon`（`machine` が要る）・`senju`（`device` が要る）・`hub` |
| gasho-hub → gasho-daemon・gasho-senju | `{ type: "log.get", requestId, cursor?, since?, until?, level?, text?, limit }`。`requestId` は gasho-hub が作る |
| 答え（どこも同じ） | `{ type: "log.page", requestId, lines, cursor?, skipped?, error?, reason? }`。`lines` は新しい順 |

- 続き（さらに古い行）は、答えの `cursor` を付けて頼みます。`lines` が空でも、`cursor` があれば続きがあります
- 答えは、送った相手の、送ったときの接続から届いた `log.page` だけを受けます。1 つの接続は 1 つの登録のもので、違う登録の `hello` を送った接続は閉じます（4001）。行の数が頼んだ数を超えるもの、2 行以上で文と出どころが合わせて 64 KiB を超えるもの、全体が 1 MiB を超えるもの、形の正しくないものは渡さず、`unreadable` を返します
- 断るときは `lines` を空にし、`reason` と、人が読む `error` を付けます

| `reason` | いつ |
|---|---|
| `offline` | 相手がつながっていない。答える前に切れた・つなぎ直した・登録が外れた |
| `unsupported` | 相手が `canReadLogs` を言っていない（古い版）。頼みは送らない |
| `invalid` | 頼みの形が正しくない。知らない `machine`・`device` |
| `off` | ログをファイルに残さない設定（`GASHO_HUB_RUNLOG=off` など）で動いている |
| `unreadable` | ファイルか、届いた答えを読めない。読んでいるときに問題（panic）が起きた（gasho-hub は動き続け、次の頼みから読む） |
| `timeout` | 15 秒のあいだに答えが無い。頼みが重なりすぎた |

- gasho-hub 自身のログは、1 回に 500 行・文が合わせて 64 KiB まで（1 行だけは超えてよい）返します。1 ページずつ読み、待つのは 8 つまでです。読んでいるあいだに、伏せるものが増えたら、1 度読み直し、また増えたら `unreadable` を返します。文と出どころは、返す前に、トークンなどをもう一度伏せます。`text` は、伏せたあとの文と出どころに対して探します（伏せる前の文で探すと、当たるかどうかで、伏せたものを 1 文字ずつ当てられるため）
- ログを頼まれたことと断ったことは、実行ログに書きません。読むたびに行が増えるためです
- gasho-senju の操作の記録（`senju.jsonl`）は、実行ログではないので、この口では読めません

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
