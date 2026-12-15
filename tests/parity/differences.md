<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 突き合わせの試験で比べないもの

突き合わせの試験（4rtofl/Gasho.Epic#788）は、gasho-hub を外から動かし、答えを録音（`recordings/`）と比べます。録音は Laravel Go 版（`go/`）の、`recordings/COMMIT` のコミット（今は `8e8b50c`）で録り、同じ Go 版で流して比べます。ほかの gasho-hub（たとえば、ほかのコミットの Go 版）も、`PARITY_HUB_BIN` で渡せば、同じ録音と比べられます（[docs/development.md](../../docs/development.md)）。

`lib/` には、どのバイナリを動かしているかで分かれる所を置きません（4rtofl/Gasho.Hub#220）。そろえ方を変えるときも、場面か `lib/normalize.ts` で、どのバイナリにも同じ扱いをします。

## 比べる前にそろえるもの

次のものは、走らせるたびに変わるか、テストの側の都合で変わります。録音と比べる前に、両方を同じ形にそろえます。そろえた形で同じなら、同じ答えとします。

- 時刻（ISO 8601 の文字列と、1e12〜1e13 のミリ秒）は `<time>` に置き換えます
- 次の値は、最初に出た順に番号を振った名前に置き換えます：UUID、トークン（43 文字の base64url）、VAPID の鍵、登録のコード、worktree の見出しの ID（`h-<時刻>-<乱数>`）。同じ値は同じ名前になるので、どこで同じ値を使ったかは比べます
- Gasho サーバーの一時フォルダーとポート、Gasho サーバーの版、場面が置いた秘密の値は、決まった名前に置き換えます（`Scene.secret`）
- 1 つの相手（偽の gasho-daemon・偽のブラウザー）について、受け取ったものと送ったものは、別々に順を比べます。場面が待たなかったメッセージが、場面の次のメッセージの前に来たか後に来たかは、テストの側の時間の都合だからです。録音には、見えた順に混ぜたまま残します

## 場面にしていないもの

次の試験は、外から動かすと答えが走らせるたびに変わるか、録音が大きくなりすぎます。そのため突き合わせの場面にはせず、Go 版の試験で確かめます。

- 端末の出力が、遅いブラウザーのせいでほかを止めないこと（`relay/terminal_test.go` の `TestATerminalsOutputHoldsUpNothingElse`）。遅いブラウザーに届かない分は、そのブラウザーの読む速さで変わります
- `terminal.open` が答えを 15 秒待つこと（`relay/terminal_test.go`）
- 300 を超える worktree も見出しを忘れないこと（`relay/headings_test.go` の `TestNoWorktreeIsForgottenPast300`）。320 の worktree を、そのたびに machine ごと全部のブラウザーに伝えるので、録音が数万件になります
- hub.db に書けないときのアカウントの命令（`relay/accounts_relay_test.go`・`relay/accounts_api_test.go` の `failWrites`）。外からは hub.db を書けなくできません
- Gasho サーバー自身の更新（`install.sh` で入れた形での `hub.update`、試しの起動と戻し）。`go/internal/selfupdate` の試験と、CI の `scripts/check-install.sh`・`scripts/check-update.sh` で確かめます
