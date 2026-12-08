# セッションの一覧の差分（protocol）

gasho-daemon は、セッションのどれかが変わるたびに、一覧を丸ごと送ります（`sessions`）。Claude が作業しているあいだは、変化のほとんどがトークンの数です。gasho-hub は前の一覧と比べ、差分を受けると伝えた画面には、変わったセッションだけを送ります（4rtofl/Gasho.Epic#42）。

この文書と gasho-hub の実装（`go/internal/relay/sessions.go`）と試験（`relay_test.go`）が、このメッセージの正です。Gasho.Web の `packages/protocol` と Gasho.Daemon の `protocol/schema/protocol.ts` は、これに合わせて同じ形を足します。

## メッセージ

### ブラウザー → gasho-hub

| type | フィールド | 意味 |
|---|---|---|
| `features` | `features`（文字列の配列） | すべての画面が受けるもの以外に、この画面が受けられるもの。`"machine.sessions"` があれば、この接続には以後 `machine.sessions` を送る。つないだ直後に送る |
| `machine.get` | `machine` | そのマシンの全体を `machine` で送り直す。通し番号の抜けに気づいたときに使う |

古い gasho-hub は、どちらも読み飛ばします（`machine.sessions` も送りません）。

### gasho-hub → ブラウザー

| type | フィールド | 意味 |
|---|---|---|
| `machine.sessions` | `machine`・`seq`・`ids`・`sessions` | `ids` は一覧の全てのセッションの ID を一覧の順に、`sessions` は追加か変更があったセッションだけ。`ids` に無いセッションは消えた |

`MachineInfo` に `sessionsSeq`（その一覧の通し番号）を足しました。`snapshot` と `machine` に載ります。

## 通し番号

- gasho-hub は、マシンの一覧を受けて何か変わるたびに、`sessionsSeq` を 1 増やします。全く同じ一覧は数えず、誰にも送りません。gasho-hub を起動し直すと 0 から数えます
- 画面は、`machine.sessions` の `seq` が持っている `sessionsSeq` の次なら当て、そうでなければ `machine.get` で全体を取り直します。当てた一覧は、同じときに `machine` で受ける一覧と同じになります
- `machine`（全体）は、セッション以外の変化（capabilities・接続・名前など）でも送ります。そのときも `sessionsSeq` は今の値です

## 差分を受けない画面

`features` を送らない画面（古い画面・Gasho.Mobile・Gasho.GPUI）には、今までどおり一覧が変わるたびに `machine` を送ります。

## hub.db

トークンの数（`tokens`・`tokenHours`）だけが変わった一覧は、hub.db（`machines.sessions`）に書きません。hub.db の一覧は、マシンがオフラインのあいだと gasho-hub を起動し直した直後に出す写しです。最新のトークンの数は、次の書き込み（ほかの項目の変化か、gasho-daemon の切断）で書かれます。
