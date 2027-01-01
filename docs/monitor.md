<!--
SPDX-FileCopyrightText: 2027 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# マシンの負荷（protocol）

working server の CPU・メモリ・GPU・ディスク・ネットワークの今の値を、見ている画面にだけ配ります（4rtofl/Gasho.Epic#2234、4rtofl/Gasho.Hub#468）。見ている画面が無いあいだ、gasho-daemon は値を読みません。フッターとホームに出すメモリ（`memory`・`machine.memory`）は、これとは別で、今までどおりです。

この文書と gasho-hub の実装（`go/internal/relay/monitor.go`）と試験（`monitor_test.go`）が、gasho-hub の中継の正です。型の正は Gasho.Daemon の `protocol/schema/protocol.ts`（`MonitorSample`）です。

## メッセージ

| どこ | 形 | 意味 |
|---|---|---|
| `capabilities`（gasho-daemon → gasho-hub）と `MachineInfo` | `canMonitor?: boolean` | `monitor.set` を受けて `monitor` を送るか |
| 画面 → gasho-hub | `{ type: "monitor.watch", machine?: string }` | この画面が今見ている working server。前に言ったものと置き換える。`machine` を省くと、見るのをやめる。答えは無い |
| gasho-hub → gasho-daemon | `{ type: "monitor.set", on: boolean }` | 値を読んで送り始める・やめる。同じ値が重ねて届くことがある |
| gasho-daemon → gasho-hub | `{ type: "monitor", sample: MonitorSample }` | 今の値。`on` のあいだ送り続ける |
| gasho-hub → 画面 | `{ type: "machine.monitor", machine: string, sample?: MonitorSample }` | その working server の今の値。見ている画面にだけ届く。`sample` が無いのは、値が止まったとき |

## gasho-hub のすること

- 接続ごとに、見ている working server を 1 つ覚えます。数を足し引きせず、変わるたびに、今ある接続から「見ている画面があるか」を求め直します。画面の接続が切れたときと、登録が外れたときは、見るのをやめたものとして扱います
- `monitor.set` は、見ている画面があるかが変わったときに送ります。送る先は、今の接続の `capabilities` で `canMonitor: true` を言った gasho-daemon だけです。送っているあいだに `canMonitor` を言わなくなった gasho-daemon には、`{ on: false }` を 1 回送ります
- gasho-daemon は、接続ごとに、止まった状態から始めます。つなぎ直した gasho-daemon には、`capabilities` で `canMonitor` を言ったあと、見ている画面があれば `{ on: true }` を送ります
- 値は、今の gasho-daemon の接続から届いたものだけを、届いた形のまま配ります。中身は覚えず、データベースにも書きません。履歴は画面が持ちます
- 次の値は捨てます
  - 見ている画面が無いときに届いたもの。`{ on: false }` を送り直します
  - 置き換えられた前の接続から、遅れて届いたもの
  - `canMonitor` を言っていない gasho-daemon からのもの
  - `sample` が 16 KB を超えるもの、`sample` がオブジェクトでないもの、`at` が数でないもの
- 値を送っていた gasho-daemon の接続が切れた・置き換えられた・登録が外れた、または `canMonitor` を言わなくなったときは、見ている画面に `sample` の無い `machine.monitor` を送ります
- `capabilities` の `canMonitor` は、`true` のときだけ `MachineInfo` へ写します。接続が切れたときと、新しい `hello` を受けたときに消します。つながっていない working server には付きません

## 画面のすること

- つながっている（`connected` が `true` の）working server の `MachineInfo` に `canMonitor: true` が無ければ、gasho-daemon（か gasho-hub）を更新すると見られることを出します。その working server の `monitor.watch` を送っても、値は届きません
- 見ている working server は接続ごとに覚えるので、つなぎ直したとき（gasho-hub が起動し直したあとも）は、`monitor.watch` を送り直します。画面と gasho-daemon のどちらが先につないでも、同じ結果になります
- 形の正しくない `monitor.watch`（`machine` が空か、文字列でない。`null` も）は受け取らず、前のままにします。やめるときは `machine` を省きます
