<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# メッセージの予約

入力欄から、メッセージを指定した日時にセッションへ送る予約です（4rtofl/Gasho.Epic#849、Beta 機能 `scheduled-messages`）。予約は gasho-daemon が持ち、時刻になると `gasho-daemon session send` と同じ経路で送ります。gasho-hub は、命令の中身を確かめて中継し、gasho-daemon が送る一覧を画面へ配ります。予約の持ち方と送り方、失敗の扱いは gasho-daemon が決めます（4rtofl/Gasho.Daemon の `daemon/src/daemon/scheduled.rs`）。

gasho-hub の実装は `go/internal/relay/scheduled.go`・`check.go`・`client.go`・`daemon.go`、試験は `go/internal/relay/scheduled_test.go` と `go/internal/beta/beta_test.go` です。

## protocol

- 画面から：`schedule.create`（`sessionId`・`text`・`sendAt`）、`schedule.edit`（`id`・`sendAt`）、`schedule.cancel`（`id`）。`sendAt` は UTC の epoch ミリ秒
- gasho-daemon から：`scheduledMessages`（`messages`）。予約（`ScheduledMessage`：`id`・`sessionId`・`text`・`sendAt`・`createdAt`・`state`（`waiting` か `failed`）・`error`）の全件を、つないだときと、変わるたびに送る。機能を Off にしたときは `[]` を送る
- gasho-daemon は、機能が有効なあいだだけ `capabilities` で `canScheduleMessages` を言う

## gasho-hub がすること

- `capabilities` の `canScheduleMessages` を、`true` のときだけ `MachineInfo` へ写す
- `scheduledMessages` の一覧を `MachineInfo.scheduledMessages` に持ち、`machine` で画面へ配る。`id`（1〜100 文字）・`sessionId`・整数の `sendAt`・文字列の `state` のそろわないものは落とす
- 命令を確かめ、違う形のものは中継せずに断る
  - `schedule.create`：`sessionId` が無い、`text` が文字列でない・空白だけ・20,000 文字を超える、`sendAt` が正の整数でない
  - `schedule.edit`：`id` が 1〜100 文字の文字列でない、`sendAt` が正の整数でない
  - `schedule.cancel`：`id` が 1〜100 文字の文字列でない
- 送る時刻が過ぎていないかは、gasho-daemon が自分の時計で決める。gasho-hub は見ない
- `canScheduleMessages` を言わない working server（古い gasho-daemon、機能が有効でない gasho-daemon）には送らずに断る
- 操作の記録の要約は、`schedule.create` が本文の頭（300 文字まで）と `[at: <UTC の時刻>]`、`schedule.edit` が予約の ID と `[at: …]`、`schedule.cancel` が予約の ID

parity の場面は、まだありません。録音は `tests/parity/recordings/COMMIT` に書いた main のコミットの Go 版で録る決まりなので、4rtofl/Gasho.Epic#849 のマージのあとに、別の Issue で足します。
