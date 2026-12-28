<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 会話の追記の送り先（protocol）

gasho-daemon は、追っているセッションの会話のファイルに増えた分を `transcript.append` で送ります。gasho-hub はそれを、その会話を表示している画面（ブラウザーのページと Mobile のアプリ）にだけ送ります（4rtofl/Gasho.Epic#43、#56）。表示していない会話の追記を、全部の画面に送らないためです。

この文書と gasho-hub の実装（`go/internal/relay/watch.go`）と試験（`relay_test.go` の `TestTranscriptAppendsGoToThePagesThatShowTheConversation`）が、このメッセージの正です。型の正は Gasho.Daemon の `protocol/schema/protocol.ts` で、Gasho.Mobile の `core/protocol` は、これに合わせて同じ形を足します。

## メッセージ

### 画面 → gasho-hub

| type | フィールド | 意味 |
|---|---|---|
| `transcript.watch` | `sessions`（`{ machine, sessionId }` の配列。100 件まで） | この画面が今表示している会話。前に送った一覧と入れ替える。空の配列は、会話を表示していない（ホームなど） |

## 決まり

- 一覧を送った画面には、一覧にある会話の `transcript.append` だけを送ります。`transcript.get` を送っても、一覧には足しません
- 一覧を一度も送っていない画面（このメッセージを知らない古い画面・Mobile）には、これまでどおり全部の `transcript.append` を送ります
- 一覧は接続ごとに覚え、接続が切れたら消します。つなぎ直した画面（gasho-hub を起動し直したあとも）は、一覧を送り直すまで全部を受け取ります。そのあいだの追記も取りこぼしません
- 画面は、会話を開いたら一覧を送ってから `transcript.get` を送ります。gasho-hub は 1 つの接続のメッセージを届いた順に扱うので、最新のページのあとの追記は、その画面に届きます
- 形の正しくない一覧（配列でない、101 件以上、`machine`・`sessionId` が空か文字列でない）は受け取らず、前の一覧のままにします
- `/api/health` の `protocol` は上げていません。古い gasho-hub は知らない `type` を無視して全部を送るので、新しい画面は、表示していない会話の追記を捨てれば動きます
- gasho-daemon は変わりません。古い gasho-daemon も全部の会話の追記を送ってきますが、gasho-hub が絞ります
