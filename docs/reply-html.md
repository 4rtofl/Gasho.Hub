<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 返答の中の HTML（protocol）

エージェントが作った HTML のページを、返答のカードの中に表示し、その場で操作するための経路です（4rtofl/Gasho.Epic#1787、4rtofl/Gasho.Hub#427）。working server の gasho-daemon が、外への通信を止めた画面なしの Chromium でページを描き、gasho-hub が、画面と入力を、開いたアプリの接続と gasho-daemon のあいだでだけ中継します。

この文書と gasho-hub の実装（`go/internal/relay/html.go`）と試験（`html_test.go`）が、返答の HTML のメッセージの正です。Gasho.Daemon の `protocol/schema/protocol.ts` は、下の「型」を写します。形を変えるときは、先にこの文書を変えます。

画面の 1 枚と入力の形は、IntegratedBrowser（[browser.md](browser.md)）のものを使い回します。この文書には、違う所と足した所だけを書き、同じ所は「browser.md と同じ」と書きます。IntegratedBrowser の形は変えません。

この文書の「アプリ」は `/ws/client` の接続、`Int` は整数、「文字」は UTF-16 の単位で数えた長さ、KB・MB は 1,024 の倍数です。

## ことば

- **札**（`ticket`）：エージェントが道具で HTML を出すと返る ID と、返答の本文に置くその 1 行
- **まとまり**：1 枚の札が指すもの。HTML のファイル 1 つか、フォルダー 1 つの、出したときの写し。1 つ以上のページを持つ
- **ページ**（`page`）：まとまりの中の 1 つの HTML。ID は gasho-daemon が付け、その札のあいだ変わらない
- **見る口**（`view`）：1 回の `html.open` ごとに gasho-hub が作る UUID。返答のカード 1 枚が、見る口 1 つを使う

**見る口は、動いているページを自分だけで持ちます**。IntegratedBrowser のタブと違い、同じ札を 2 つのアプリで開いても、同じ会話の 2 か所で開いても、ページは別々に動き、入力も幅も混ざりません。見る口が終わると、そのページの入力途中の内容も消えます。

## 札

エージェントの返答の本文に、次の 1 行を置きます。

```
[html:k3v9x0q27mwd]
```

- 形は `[html:` と、`0`〜`9`・`a`〜`z` の 12 文字と、`]` です
- 札になるのは、前後の空白を除くとこれだけの行で、囲んだコードブロック（```` ``` ````・`~~~`）の外にあり、**その本文の `html`（下）に同じ札があるもの**だけです。利用者の発言、道具の結果、引用や箇条書きの中のものは、札にしません
- 同じ本文に同じ札が 2 つあるときは、はじめの 1 つだけがカードになります
- 札でない行は、書いてあるとおりの文字で出します

`TranscriptBlock` の `text` に、省ける欄 `html`（`ReplyHtml` の配列）を足します。gasho-daemon が、エージェントの本文にある札のうち、そのセッションで出したものだけを、置いた順に、1 つの本文につき 8 枚まで入れます。中身は、札・出どころ・ページの一覧です。アプリは、見る口を開く前や、開けなかったときも、これで題と出どころを出せます。gasho-hub は、`html` を中身を見ずに渡します。

**ID はセッションに結び付きます。**

- ID は、暗号用の乱数で作ります。中身のハッシュや通し番号にはしません
- gasho-daemon は、`html.open` の `sessionId` のセッションが持つ札だけを開きます。ほかのセッションの札と、無い札は、**同じ** `reason`（`noTicket`）と同じ文で断ります。あるかどうかを、答えから見分けられないようにするためです
- フォークしたセッションは、引き継いだ会話の中にある札を、自分のものとして持ちます。写しは、どちらかのセッションが残っているあいだ消しません。冬眠から戻した・開き直したセッションの札も、そのまま使えます
- 写しは、出したときの中身です。あとで元のファイルが変わっても消えても、変わりません

「作っている途中」の表示は、この経路にはありません。アプリが、会話にある道具の呼び出し（`tool_use`）から出します。

## 置き場所・範囲・座標

見る口には、置き場所（`place`）が 2 つあります。

| | `card`（返答のカード） | `panel`（横のパネル） |
|---|---|---|
| 縦のスクロール | ページは動かない。会話が動く | ページが自分で動く |
| 描かれる枠 | ページの**全体**。高さは `html.state` の `height` | 見えている範囲（viewport）。`width` × `height` |
| 座標の原点（`0, 0`） | **ページ全体の左上** | **viewport の左上**。スクロールした量は入らない（browser.md と同じ） |
| 送る画面 | アプリが伝えた範囲（`range`）を含む所だけ | viewport の全部 |
| ホイール | 送らない。届いても、gasho-daemon が捨てる | 送る |

座標は、すべて CSS の px で、上の枠の左上からです。小数でよい。画像の画素で数えるのは、`html.frame` の `width`・`height` だけです。

**範囲の左上からの座標は、どのメッセージにもありません。** 画面は、枠の中のどこを写したかを `top`・`cssWidth`・`cssHeight` で言います。

- アプリは、描いた画像の中の位置を、次のように座標に直します：`x = 画像の中の横の位置 ÷ 画像を描いた幅 × cssWidth`、`y = top + 画像の中の縦の位置 ÷ 画像を描いた高さ × cssHeight`
- 要素の枠（`BrowserRect`）を画像の上に描くときは、逆に `画像の中の縦の位置 = (y − top) ÷ cssHeight × 画像を描いた高さ` です
- `panel` では `top` はいつも 0 です

例：幅 700、高さ 3,000 のページをカードで広げ、会話のスクロールで上から 1,200〜1,800 が見えているとき、アプリは `range: { top: 1200, height: 600 }` を送ります。届いた画面が `top: 1200`・`cssHeight: 600` なら、画像の上から 100 px（等倍）の所を押した座標は `y: 1300` です。

### 範囲（`range`）

- `card` で、ページのうちアプリが今見せている所です。`top` は枠の上から、`height` はその高さです。「続きを見る」の前なら、切った所までの範囲です
- `range` が無いときは、見えていないものとして扱います。ページは開きますが、画面を送りません
- アプリは、見えている所の上下に余りを足した範囲を送ってよい。スクロールしたときに、描けていない所が出にくくなります（案：上下に見えている高さの半分ずつ）
- ページの下にはみ出す分は無視します。範囲の全部がページの外なら、画面を送りません
- 画面は、範囲の全部を含む 1 枚です。余分を含んでよい（どこを写したかは `top`・`cssHeight` で分かる）。ページの全体を毎回送ってはいけません
- 見えているまま範囲だけが変わったときは、最後に送った画面が新しい範囲の全部を含んでいれば送らず、含まなければ 1 枚送ります
- スクロールのあいだ、アプリは範囲を 1 コマに 1 つまでにまとめ、gasho-daemon は最後のものだけを使います
- `panel` では使いません。届いても無視します

### 高さ

- `html.state` のページの `height` は、`card` で開いたときのページ全体の高さです。ページの中身が変わると、変わるたびに送ります
- `card` での `html.open`・`html.layout` の `height` は、**高さを測るときの、はじめの viewport の高さ**です。アプリは、切る高さ（案は 400）を送ります。`min-height: 100vh` のページは、この高さになります
- **Chromium の viewport は、ページの高さには合わせません。** はじめは `html.layout` の `height` で、`range` の `height` がそれを超えたら、その高さまで広げます。同じ `layout` のあいだは、広げるだけで、小さくしません。ページが viewport より高ければ、gasho-daemon が中でスクロールして、範囲を写します（座標と `top` は、いつもページ全体の左上から）
- viewport を広げると、`100vh` を使うページの中身の高さが変わることがあります。gasho-daemon は測り直して、新しい `height` を送ります。アプリは、「続きを見る」で広げたすぐあとに `height` がもう一度変わっても、そのまま新しい高さで描きます
- viewport は、アプリが送る範囲の高さ（見えている高さと、足した余り）までなので、伸び続けません。範囲が `html.layout` の `height` を超えないあいだ（切ってあるあいだ）は、viewport も変わりません
- 上限は 20,000 です。超えるページは 20,000 で切り、`cut: true` を付けます。続きは、`panel` で見られます
- `panel` のあいだは、`height` を変えません。`card` に戻したら測り直します

### カードと横のパネルのあいだを移る

`html.layout` で、`place`・`width`・`height` を一度に変えます。**見る口もページも同じまま**です。gasho-daemon は読み込み直さず、入力途中の内容・選んだタブ・ページの中の動きを残し、大きさだけを変えます。アプリは、移るために `html.close` と `html.open` を使いません。

移る前の画面で押した位置を、移ったあとの座標として読まないように、番号を付けます。

- `layout` は、アプリが `html.open` で 1 にし、`html.layout` のたびに 1 ずつ増やす番号です
- `html.frame` は、描いたときの `layout` を返します
- アプリは、`place` を変えたら、その `layout` 以上の画面が届くまで、古い画面の上のマウスを送らず、要素の枠も描きません。幅や高さだけを変えたときは、古い画面を伸び縮みさせて使い続けてかまいません

## 流れ

1. 札のあるカードが見える所に来たら、アプリが `html.open` を送る。gasho-hub が確かめ、`view` を付けて gasho-daemon に送る
2. gasho-daemon は、Chromium の起動を**待たずに** `html.opened` で答え、続けて `html.state` を送る
3. 高さが測れたら `html.state` を送り、見せる画面ができたら `html.frame` を送る。アプリは、受けた画面ごとに `html.frame.ack` を返す
4. カードが見えなくなったら `html.show`（`shown: false`）。ページは動いたまま、画面だけが止まる。会話を閉じたら `html.close`

`html.opened` の前に、その見る口のほかのメッセージは届きません。`html.closed` のあとも届きません。

## アプリ → gasho-hub → gasho-daemon

`html.open` のほかは、gasho-hub が見る口の持ち主と形を確かめ、下の欄だけを同じ `type` で gasho-daemon に送ります（型に無い欄は落とします）。

| type | 欄 | 意味 |
|---|---|---|
| `html.open` | アプリから：`requestId`・`machine`・`sessionId`・`ticket`・`page?`・`layout`・`place`・`width`・`height`・`scale`・`range?`・`theme`。gasho-daemon へ：`requestId` と `machine` の代わりに `view` | 札のまとまりを開く。`page` が無ければ、はじめのページを見る。答えは `html.opened` |
| `html.close` | `view` | 見る口を閉じ、そのページを終える。答えは無い |
| `html.show` | `view`・`shown`（真偽値）・`range?` | 見えているか。開いたときは見えている。`range` は前のものを置き換える（`card` で無ければ、見えていない）。見えていない状態から見える状態になったら、ページが変わっていなくても、今の画面を 1 枚送る |
| `html.layout` | `view`・`layout`・`place`・`width`・`height`・`scale`・`range?` | 置き場所と大きさ。`range` は前のものを置き換える。`shown` は変えない |
| `html.page.select` | `view`・`page` | 見るページを変える。前のページは動いたまま残り、入力途中の内容も残る。いつも `html.state` が返る |
| `html.reload` | `view`・`page` | そのページをはじめから読み直す。入力途中の内容は消え、止めた通信の数も 0 に戻る |
| `html.theme` | `view`・`theme`（`dark`・`light`） | 明暗。この見る口のすべてのページに効く。読み直さずに変える |
| `html.input` | `view`・`page`・`input`（`BrowserInput`） | マウス・ホイール・キー・文字。下の「入力」 |
| `html.frame.ack` | `view`・`seq` | `seq` までの画面を受け取った |
| `html.selection.get` | `view`・`requestId`・`page` | ページで選ばれている文字を尋ねる（コピーのため）。答えは `html.selection` |
| `html.select.choose` | `view`・`page`・`id`・`selected?` | `<select>` の一覧で選んだもの。`browser.select.choose` と同じ |
| `html.source.get` | `view`・`requestId`・`page`・`offset` | ページのソースを、`offset` から尋ねる。答えは `html.source`。下の「ソース」 |

## gasho-daemon → gasho-hub → アプリ

| type | 欄 | 意味 |
|---|---|---|
| `html.opened` | gasho-daemon から：`view`・`error?`・`reason?`。アプリへ：`requestId`・`machine`・`view?`・`error?`・`reason?` | 開けたら `view`、断られたら `error`（利用者に見せる文）と `reason`（下の「開けない理由」） |
| `html.state` | `view`・`status`（`starting`・`ready`）・`path`・`pages`（`HtmlPage` の配列）・`page` | まとまりの状態の**全部**。前のものを置き換える。変わるたびに送る（続けて変わるときは 50ms ほどまとめてよい）。`page` は、今見ているページで、ページの中のリンクでも変わる（下の「まとまりの中のリンク」） |
| `html.frame` | `view`・`page`・`layout`・`seq`・`mime`・`width`・`height`・`top`・`cssWidth`・`cssHeight`・`data` | 画面 1 枚。下の「画面」 |
| `html.blocked` | `view`・`page`・`count`・`targets`（`HtmlBlocked` の配列） | そのページの止めた通信の全部。前のものを置き換える。下の「止めた通信」 |
| `html.focus` | `view`・`page`・`editable`・`rect?` | ページの中で、選ばれている要素か、文字のカーソルが動いた。下の「入力」 |
| `html.reveal` | `view`・`page`・`rect` | `card` で、ページがこの場所を見せようとした。下の「入力」 |
| `html.selection` | `view`・`requestId`・`page`・`text`・`truncated?`・`error?` | 選ばれている文字。`browser.selection` と同じ（100,000 文字まで） |
| `html.select` | `view`・`page`・`id`・`list?`（`BrowserSelectList`） | `<select>` の一覧が開いた・閉じた。`browser.select` と同じ |
| `html.source` | `view`・`requestId`・`page`・`offset`・`size`・`text`・`next?`・`error?` | ソースの一部。下の「ソース」 |
| `html.closed` | `view`・`reason`・`error` | 見る口が終わった。開き直すには `html.open` から |
| `html.refused` | `view?`・`message`・`requestId?`・`seq?`・`error` | メッセージを断った。`message` は断ったメッセージの `type`。見る口は、そのまま使える。gasho-hub が gasho-daemon に送ることもある |

`HtmlPage`：

- `id`・`title`。`title` は、`views.json` の名前、無ければページの `<title>`、無ければファイルの名前です
- `file`：まとまりの中の場所（`views/02-クイズ.html`）。HTML のファイル 1 つを出したときは無い（`path` がその場所）
- `height`・`cut`：上の「高さ」。まだ測れていなければ `height` は無い
- `themed`：明暗の切り替えに応えるページ。アプリは、これがあるページにだけボタンを出します。応えるかをどう見分け、どう伝えるか（`prefers-color-scheme`、`#theme=` など）は、Gasho.Daemon が決めます
- `loading`：読み込んでいる
- `error`：このページだけが見せられないわけ。`kind` は、大きすぎる `tooLarge`、落ちた `crashed`、応えない `hung`、ほか `failed`。`text` は利用者に見せる文です。ほかのページと見る口はそのまま使え、`html.reload` でやり直せます

`path` は出どころで、セッションのフォルダーからの場所です（`docs/loan.html`、フォルダーなら `/` で終わる `explainer-bundle/`）。

## 画面

`data`・`mime`・`seq` の形、`ack` の意味、`ack` の無い画面を 3 枚までにすること、止まったときの最後の画面を頼まれた細かさで送ることは、[browser.md の「画面」](browser.md#画面)と同じです。違うのは次の所です。

- `browser.frame` の `tab` の代わりに `page`、足した欄が `layout` と `top` です。`marks` はありません
- `cssWidth` は枠の幅の全部、`cssHeight` は写した所の高さです
- 送るのは、`shown` が `true` で、`card` なら `range` があり、変わった所がその範囲にかかるときだけです。範囲の外だけが変わったとき、見ていないページが変わったとき、変わらないときは送りません
- 見えていて、ページが変わっていなくても 1 枚送るのは、開いた、見えるようになった、範囲が最後の画面からはみ出した、`html.layout`・`html.page.select`・`html.theme`・`html.reload` を受けたときです
- 1 つの見る口につき、1 秒に 30 枚までです
- アプリは、描いた画面より小さい `seq` の画面と、見ているページと違う `page` の画面を捨てます。捨てた画面にも `ack` を返します

### 遅い接続と、ほかの中継

[browser.md の「遅い接続と、ほかの中継」](browser.md#遅い接続とほかの中継)と同じです。画面は見る口ごとに、まだ書き始めていない最後の 1 枚だけを持ち、ほかに書くものが無いときに書きます。HTML のカードがいくつ見えていても、会話とターミナルのメッセージは画面を待ちません。

## 入力

`input` は [browser.md の「入力」](browser.md#入力)の `BrowserInput` で、決まり（1 つの文字は 1 つの道だけで送る、順番、まとめ方）も同じです。違うのは次の所です。

- 座標は、上の「置き場所・範囲・座標」のものです
- `page` は、今見ているページです。違うページへの入力は、gasho-daemon が捨てます
- **`card` では、ホイールを会話のスクロールに使います。** アプリは `wheel` を送らず、gasho-daemon は、届いても捨てます。`panel` では送ります
- `card` では、キー（矢印・Page Down・Space など）でも、アプリから見たページは動きません（gasho-daemon は、頼まれた範囲を写し続ける）。ページの中の、自分でスクロールする欄は動きます
- 見えていないあいだに届いた入力も、ページに届きます（行き違うため）

`html.focus` は、Tab などで選ばれている要素が変わったときと、文字のカーソルが動いたときに送ります。`editable` は文字の欄か、`rect` は文字のカーソルの枠（分からなければ要素の枠）です。選ばれているものが無くなったら、`editable: false` で、`rect` はありません。アプリは、変換の候補の窓を出す位置と、キーボードで動かしたときに見せる位置に使います。

`html.reveal` は、`card` で、ページの中のリンク（`#手順`）や `scrollIntoView` などが、ある場所を見せようとしたときに送ります。`card` ではページの枠が動かないので、アプリが会話を動かします（切ってあって見えない所なら、広げてから）。ページが会話のスクロールを取らないように、gasho-daemon は、**利用者の入力から 1 秒のうちに起きたときだけ**、1 回の入力につき 1 つまで送ります。アプリは、自分がそのカードに入力を送っていないときは無視します。`panel` では送りません（ページが自分で動く）。

`<select>` の一覧（`html.select`・`html.select.choose`）と選んだ文字（`html.selection`）は、[browser.md の「`<select>` の一覧」](browser.md#select-の一覧)と[「コピー・ポート・データ」](browser.md#コピーポートデータ)のうち、エージェントの操作のほかの決まりと同じです。`rect` は、上の座標です。

`alert`・`confirm`・`prompt` は、gasho-daemon がすぐ閉じます（`alert` は OK、ほかはキャンセル）。別窓・ダウンロード・ファイルの選択・権限の求めは、何も起きません。

## まとまりの中のリンク

ページが、同じまとまりの中へ移ろうとしたとき（リンク・`location`・別窓。`02.html#手順` のように `#` があるものも）の決まりです。外への移動は、下の「止めた通信」です。

- **行き先が `pages` にあり、利用者の入力から 1 秒のうちに起きたとき**：見るページが、`html.page.select` を受けたのと同じに変わります。gasho-daemon は、`page` を変えた `html.state` を送り、アプリはタブを合わせます。前のページは移らず、動いたまま、入力途中の内容も残ります。1 回の入力につき 1 回までです
- `pages` にあるかは、`?` と `#` から後ろを除いた場所で見ます。行き先のページが動いていれば、読み直しません。`#` があれば、その場所を見せます（`card` では、`html.state` と新しいページの `height` のあとに、`html.reveal` を送る）
- 利用者の入力なしに起きたときは、何も起きません（ページが、勝手にタブを替え続けないように）
- `pages` に無いファイルへの移動と、まとまりの中へのフォームの送信は、何も起きません。ページは元のままです
- どれも外への通信ではないので、`html.blocked` の件数に入れません
- 同じページの中の `#` への移動は、タブを替えません。`card` では `html.reveal` です（上の「入力」）
- `html.page.select` と行き違ったときは、**gasho-daemon があとに受けたほうが勝ちます**。gasho-daemon は、`html.page.select` のたびに、見るページが変わらなくても `html.state` を送ります。アプリは、いつも最後に届いた `html.state` の `page` に合わせます

## 止めた通信

- 送るのは、止めた通信があるページだけです。無ければ `html.blocked` は届きません。`html.reload` で 0 に戻ったときは、`count: 0` と空の `targets` を送ります
- **1 件は、`kind` と、`?` と `#` から後ろを除いた宛先の組です。** 同じ宛先への 2 回目からは、件数に足しません。くり返し通信しようとするページで、件数が増え続けないようにするためです
- `count` は件数です。10,000 で止めます（10,000 は「10,000 件以上」）
- `targets` は、はじめに止めた順に **50 件まで**です。51 件目からは、`count` だけが増えます。gasho-hub も、51 件目からを落とします
- 変わっても、1 つのページにつき 1 秒に 1 回までにまとめて送ります。見えていないあいだも送ります

`HtmlBlocked`：

- `url`：宛先。はじめに止めたときのもので、`?` から後ろも入ります（何を送ろうとしたかを、利用者が見られるように）。1,000 文字までで、超えたら切って `…` を付けます。`user:pass@` は落とします。`data:`・`blob:` は止めないので、入りません。名前解決や WebRTC のようにアドレスの形でないものは、`stun:example.com:3478`・`example.com` のように書きます
- `kind`：読み込み（画像・スクリプト・CSS・フォント・`iframe`）`load`、ページの中のコードの通信（`fetch`・`XMLHttpRequest`・`sendBeacon`・`EventSource`・WebSocket・WebRTC）`connect`、まとまりの外への移動（リンク・`location`・`refresh`・別窓）`navigate`、フォームの送信 `form`、ほか（名前解決の先読みなど）`other`。知らない `kind` は、アプリが `other` として扱います

アプリは、宛先を文字として見せるだけです。押しても開かず、画像などを取りに行きません。

## ページが決める文字

題・止めた宛先・誤りの文・出どころ・ファイルの名前・`<select>` の表示の文・選んだ文字・ソースは、**信用できないページが決める文字**です。HTML・Markdown・札として読まず、文字のまま見せます。

1 行で見せるもの（`title`・`path`・`file`・`url`・`error` とその `text`）は、次の形に直します。

1. 制御文字（U+0000〜U+001F、U+007F〜U+009F）と、U+2028・U+2029 を、空白 1 つに替える
2. 文字の向きを変える文字（U+061C、U+200E、U+200F、U+202A〜U+202E、U+2066〜U+2069）を除く
3. 上限（下の「上限」）を超えたら、`…` を含めて上限に収まるように切る。サロゲートの組は分けない

gasho-daemon が直して送り、`html.state`・`html.blocked`・`html.opened`・`html.closed` は、gasho-hub も同じに直してから配ります（どちらかの直し忘れで、画面が崩れたり、宛先を別のものに見せたりしないように）。`ReplyHtml` は、gasho-hub が会話の中身を見ないので、gasho-daemon だけが直します。

`<select>` の表示の文と選んだ文字は、長さの上限だけを持ち、中身は直しません（browser.md と同じ）。ソースも直しません（コピーしたものが、元と同じになるように）。アプリは、文字の向きを変える文字を、ソースの表示で見えるようにするか、効かないようにします。

## ソース

ソースは、出したときのファイルの中身そのままです。gasho-daemon が付けた CSP などは入りません。

大きいので、アプリが少しずつ取りに行きます。

1. アプリが `html.source.get` を `offset: 0` で送る
2. gasho-daemon が、`offset` からの `text` と、全体の大きさ `size`、続きがあれば `next` を返す
3. 続きが要るなら、アプリが `offset` を `next` にして、もう一度送る。`next` が無ければ、終わり

- `offset`・`next`・`size` は、**ソースを UTF-8 にしたときのバイトの数**です（文字の数ではない）。アプリは数えず、`next` をそのまま送り返します。`offset` は 0 か、受けた `next` だけです。ほかの値は、gasho-daemon が `error` で断ります
- `text` は 1 回 256KB（UTF-8）までで、文字の途中では切りません。UTF-8 でないファイルは、gasho-daemon が UTF-8 に直し、読めない所は U+FFFD にします
- 1 つの見る口で、答えを待つ `html.source.get` は 1 つまでにします。会話のメッセージを待たせないためです
- `error` があるときは、`text` は空の文字列、`size` は 0 です
- 写しは変わらないので、あいだが空いても続きを取れます。読めた分は、アプリが持っておけます
- 10 秒答えが無ければ、アプリは諦めます。gasho-hub は時間切れの答えを作りません

`html.selection` は、アプリが 5 秒で諦めます。

## 見えていないとき・見る人がいなくなったとき

- **見えていない**（`shown` が `false`、または `card` で `range` が無い）あいだ、gasho-daemon は画面を送りません。ページは動いたまま残り、`html.state`・`html.blocked`・尋ねたものへの答えは送ります
- **見えない見る口は、片付けてよい**：見えなくなって 10 分（利用者が入力したことのあるものは 60 分）たったとき、または、新しく開くために場所が要るときに、gasho-daemon は見る口を終え、`html.closed`（`reason: "idle"`）を送ります。場所が要るときは、入力したことの無いもの、見えなくなって長いものから終えます。見えているものは終えません。アプリは、`idle` では何も出さず、次に見えたときに開き直します。入力途中の内容は消えます
- **見る人がいなくなった**：アプリの接続が切れたら、gasho-hub は、その接続の見る口をすべて gasho-daemon に `html.close` で閉じます。見る口ごとに 1 つずつ届くので、gasho-daemon は、残っている見る口の数が分かります。ページはすぐに終わり、入力途中の内容は消えます。アプリは、つなぎ直したら `html.open` で開き直します。Chromium は、見る口が 1 つも無くなったら終えます
- **gasho-daemon が切れた**：gasho-hub は、開いている見る口に `html.closed`（`offline`）「working server との接続が切れました。」、答えを待つものに `html.opened`（`offline`）を送ります。登録が外れたときの文は「working server の登録が外されました。」です
- gasho-daemon は、gasho-hub との接続が切れたら、すべての見る口が閉じたものとして扱います
- セッションが消えたら、gasho-daemon は `html.closed`（`noSession`）を送り、写しと Chromium のデータを消します（フォークしたセッションが使う写しは残す）

## 開けない理由

`html.opened` と `html.closed` の `reason` です。`error` は、いつも利用者に見せる文です。

| `reason` | いつ | 文を作る所と、文 |
|---|---|---|
| `invalid` | 指定が違う | gasho-hub（下の表） |
| `offline` | working server がつながっていない | gasho-hub：この working server はオフラインです。 |
| `offline` | 切れた | gasho-hub：working server との接続が切れました。 |
| `unsupported` | `canHtml` が無い | gasho-hub：この working server の gasho-daemon は古いため、返答の HTML を開けません。gasho-daemon を更新してください。 |
| `limit` | 1 つの接続で 16 を超えた | gasho-hub：1 つの画面で開いておける HTML は 16 までです。 |
| `limit` | 同時に動かす数か、メモリーの上限 | gasho-daemon |
| `timeout` | 15 秒のあいだ `html.opened` が無い | gasho-hub：working server から応答がありません。 |
| `noSession` | セッションが無い・消えた | gasho-daemon |
| `noTicket` | 札が無い、またはほかのセッションの札 | gasho-daemon |
| `gone` | 札はあるが、写しが消えた・壊れた | gasho-daemon |
| `tooLarge` | まとまりが大きすぎる | gasho-daemon |
| `missing` | working server に、使える Chromium が無い | gasho-daemon |
| `idle` | 見えないあいだに片付けた（`html.closed` だけ） | gasho-daemon |
| `failed` | Chromium が起動できない・落ちた、ほか | gasho-daemon |

- gasho-hub は、gasho-daemon からの知らない `reason` と、無い `reason` を `failed` にします。`invalid`・`offline`・`unsupported`・`timeout` は gasho-hub だけが作り、gasho-daemon から来たら `failed` にします。文が無ければ、`html.opened` は「HTML を開けませんでした。」、`html.closed` は「HTML の表示が終わりました。」です
- 起動してみるまで分からないもの（`missing`・`failed` など）は、`html.opened` のあとに `html.closed` で伝えてかまいません
- 1 つのページだけの誤りは、`html.state` の `HtmlPage.error` で伝えます
- 1 つの接続の上限（16）に近づいたら、アプリは、見えていない遠いカードの見る口を `html.close` で閉じます
- 時間切れのとき、gasho-hub は gasho-daemon に `html.close` を送ります

`html.open` の指定が違うとき（`invalid`）の文：

| 欄 | `error` |
|---|---|
| `sessionId` | セッションの指定が正しくありません。 |
| `ticket` | HTML の札の指定が正しくありません。 |
| `width`・`height`・`scale`・`range` | HTML の大きさの指定が正しくありません。 |
| ほか | HTML への指定が正しくありません。 |

## できるか・起動で頼む

- gasho-daemon は、この経路を持つことを `capabilities` の `canHtml: true` で、`session.launch` の `html` を受けることを `canLaunchHtml: true` で伝えます。gasho-hub は、どちらも `true` のときだけ `MachineInfo` に写します
- `MachineInfo` に `canHtml` があれば、gasho-hub もこの経路を持っています（古い gasho-hub は写さない）。アプリは、`canHtml` の無い working server の札を、文字の行のまま出します
- `session.launch` の `html`（真偽値）は、エージェントに HTML を出す道具と、その決まりを渡すかです。`true` のときだけ渡します。冬眠から戻す・開き直す・フォークするときも引き継ぎます
- `html` の無い `session.launch` は、今と同じ形で送ります。gasho-hub は、`html` が真偽値でなければ「返答の HTML の道具の指定が正しくありません。」で断ります。`canLaunchHtml` を言わない gasho-daemon に `html` を頼むと、送らずに「この working server の gasho-daemon は古いため、返答の HTML の道具を渡せません。gasho-daemon を更新してください。」で断ります
- 道具を渡していないセッションでも、前に出した札は開けます

## IntegratedBrowser とは混ざらない

- 見る口の ID は、`html.*` と `browser.*` で別です。`html.open` で開いたものに `browser.*` を送っても、その逆でも、「この画面で開いたものではありません」で断ります。1 つの接続の数の上限も別に数えます（`browser.open` は 8 のまま）
- `SessionInfo.browser` のタブの数、`browser.state`、エージェントのブラウザーの道具に、返答の HTML は出ません
- 返答の HTML の Chromium は、IntegratedBrowser と別のプロファイルです。cookie と保存したデータは、IntegratedBrowser とも、ほかの見る口とも共有せず、見る口が終わると消えます
- 使い回す型は `BrowserInput`・`BrowserModifier`・`BrowserRect`・`BrowserSelectList`・`BrowserSelectOption` です。ここに欄を足すときは、IntegratedBrowser の形も変わるので、`Html*` の別の型にします
- ページから、エージェントに発言を送る・許可に答える・コマンドを動かす・アドレスを開く口は、この経路にありません

## 操作のログ

`html.*` は、何も残しません。カードは、会話をスクロールするだけで開いたり閉じたりするためです。打った文字、画面、題、ソース、選んだ文字、止めた宛先は、gasho-hub の操作のログにも gasho-hub のログにも書きません。gasho-daemon も、打った文字・ソース・宛先の `?` から後ろを、ログに書きません。

## 形の違うメッセージ

gasho-hub は、断るときも接続を切りません。

| 相手 | いつ | すること |
|---|---|---|
| アプリ | 見る口が無い、またはほかの接続のもの | `html.refused`「この HTML は、この画面で開いたものではありません。」 |
| アプリ | まだ開いていない（`html.opened` の前） | `html.refused`「HTML は、まだ開いていません。」。`html.close` は受ける |
| アプリ | 欄が無い・型が違う・上限を超える | `html.refused`「HTML への指定が正しくありません。」 |
| gasho-daemon | 画面の `data` が 4MB を超える | 中継せず、`html.refused`（`message: "html.frame"`・`seq`）「画面が大きすぎます。」 |
| gasho-daemon | 画面の欄が無い・型が違う | 中継せず、`html.refused`（`seq` は読めたときだけ）「画面の形が正しくありません。」 |
| gasho-daemon | ほかのメッセージの形が違う、上限を超える | 中継せず、`html.refused`「HTML の知らせの形が正しくありません。」 |

- `requestId` の無い・形の違う `html.open` には、答えません
- `html.close` と `html.frame.ack` は、見る口が無くても断らず、読み飛ばします（閉じるのと行き違うため）
- 無い `page` へのメッセージは、gasho-daemon が `html.refused` で断ります。文は「このページはありません。」です。`html.input` と `html.select.choose` は、断らずに捨てます
- gasho-daemon は、画面を断られたら、その `seq` に `ack` があったものとして扱い、質か細かさを下げて送り直します。`html.select` を断られたら、その一覧をやめたものとして扱います
- gasho-hub が知らない見る口に gasho-daemon が送ったメッセージは、読み飛ばします
- 1 つのメッセージが 16MB を超えると、これまでどおり接続が切れます（1009）

### 上限

gasho-hub が確かめるもの：

| もの | 上限 | 超えたら |
|---|---|---|
| `requestId`・`sessionId`・`page`・一覧の `id` | 1〜100 文字 | 断る |
| `ticket` | `0`〜`9`・`a`〜`z` の 12 文字 | 断る |
| `width`・`height`（アプリから） | 100〜4,096 の整数 | 断る |
| `scale` | 1〜4 の数 | 断る |
| `layout` | 1〜1,000,000,000 の整数 | 断る |
| `range` の `top`・`height` | 0〜100,000・1〜4,096 の数 | 断る |
| 入力の座標・文字・キー、`html.select.choose` の `selected` | browser.md と同じ | 断る |
| `offset`・`next`・`size` | 0〜1,000,000,000 の整数 | 断る |
| 1 つの接続の見る口 | 16 | 断る（`limit`） |
| 画面の `data` | 4MB（4,194,304。base64 の文字の数） | 断る |
| 画面の `width`・`height` | 1〜16,384 の整数 | 断る |
| 画面の `cssWidth`・`cssHeight`・`top` | 1〜100,000・1〜100,000・0〜100,000 の数 | 断る |
| `pages` | 1〜50 | 断る |
| ページの `height` | 0〜20,000 の数 | 断る |
| `title`・`file`・`path` | 300 文字 | 切る |
| `error` とその `text` | 1,000 文字 | 切る |
| `count` | 0〜10,000 の整数 | 断る |
| `targets` | 50 | 51 件目からを落とす |
| `targets` の `url` | 1,000 文字 | 切る |
| `html.source` の `text` | 256KB（262,144。UTF-8） | 断る |
| 画面のほかの、gasho-daemon からの 1 つのメッセージ | 2MB | 断る |

gasho-daemon が守るもの（Gasho.Daemon は、これより小さくしてよい）：

| もの | 上限 |
|---|---|
| 1 つのページの HTML | 10MB |
| 1 つのまとまり | 50MB、500 ファイル、50 ページ |
| 1 つの本文の札 | 8 |
| `html.selection` の `text` | 100,000 文字 |
| `<select>` の一覧 | browser.md と同じ |

同時に動かす数とメモリーの上限は、Gasho.Daemon が、測ってから決めます。

## 型

`protocol.ts` に写す形です。`BrowserInput`・`BrowserRect`・`BrowserSelectList` は、[browser.md の「型」](browser.md#型)のものです。

```ts
/**
 * HTML an agent put in its reply (4rtofl/Gasho.Epic#1787): the reply has the line `[html:<ticket>]`, alone on it and
 * outside fenced code, where the screen draws the card.
 */
export interface ReplyHtml {
  /** The 12 letters and digits of the ticket ("k3v9x0q27mwd"), without its brackets. */
  ticket: string;
  /** Where it came from, from the session's folder: a file ("docs/loan.html"), or a folder, ending in "/". */
  path: string;
  /** Its pages, one at least. */
  pages: { id: string; title: string }[];
}

/** Where a view is shown: in the reply, whole and moved by the conversation, or in the panel, which scrolls it. */
export type HtmlPlace = "card" | "panel";

export type HtmlTheme = "dark" | "light";

/**
 * What of a page in a card is seen, in CSS px from the top of the whole page. Not of a panel.
 */
export interface HtmlRange {
  top: number;
  height: number;
}

export type HtmlPageErrorKind = "tooLarge" | "crashed" | "hung" | "failed";

export interface HtmlPage {
  id: string;
  title: string;
  /** Its place in the folder ("views/02-quiz.html"); absent for HTML of a single file. */
  file?: string;
  /** The height of the whole page in a card, in CSS px; absent until it is measured. 20,000 at most. */
  height?: number;
  /** It is taller than `height` tells. */
  cut?: true;
  /** It answers a change of the theme. */
  themed?: true;
  loading?: true;
  /** Why this page is not shown; the others go on. */
  error?: { kind: HtmlPageErrorKind; text: string };
}

export type HtmlBlockedKind = "load" | "connect" | "navigate" | "form" | "other";

/** An address a page was kept from: one for each `kind` and address without its query and fragment. */
export interface HtmlBlocked {
  kind: HtmlBlockedKind;
  /** As it was first asked for, its query too. To be shown as text, never opened. */
  url: string;
}

/** Why HTML is not open (html.opened), or not any more (html.closed). */
export type HtmlEndReason =
  | "invalid"
  | "offline"
  | "unsupported"
  | "limit"
  | "timeout"
  | "noSession"
  | "noTicket"
  | "gone"
  | "tooLarge"
  | "missing"
  | "idle"
  | "failed";

/** Where and how large a view is drawn. */
export interface HtmlLayout {
  /** The app's number of it: 1 as the view is opened, one more with each html.layout. A frame tells its own. */
  layout: Int;
  place: HtmlPlace;
  /** In CSS px. `height`: the viewport's in a panel; in a card, the viewport's the page is first measured in. */
  width: Int;
  height: Int;
  /** Pixels of the image for a CSS px. */
  scale: number;
  /** In a card, what is seen: absent, nothing is. */
  range?: HtmlRange;
}

// 足す欄：
//   TranscriptBlock の text に html?: ReplyHtml[]
//   MachineInfo と DaemonToHub の capabilities に canHtml?: boolean と canLaunchHtml?: boolean
//   session.launch に html?: boolean

/**
 * The messages of a view that the Gasho server passes on as they are (an app's, once checked). Coordinates: CSS px from
 * the top left of the whole page in a card, and of the viewport in a panel.
 */
export type HtmlViewCommand =
  | { type: "html.close"; view: string }
  /** `range`, as in HtmlLayout, takes the place of the one before. */
  | { type: "html.show"; view: string; shown: boolean; range?: HtmlRange }
  /** The pages go on as they are, what was typed in them too: only the size changes. */
  | ({ type: "html.layout"; view: string } & HtmlLayout)
  | { type: "html.page.select"; view: string; page: string }
  | { type: "html.reload"; view: string; page: string }
  | { type: "html.theme"; view: string; theme: HtmlTheme }
  /** A wheel is taken in a panel only. */
  | { type: "html.input"; view: string; page: string; input: BrowserInput }
  /** Every frame up to `seq` was taken. */
  | { type: "html.frame.ack"; view: string; seq: Int }
  | { type: "html.selection.get"; view: string; requestId: string; page: string }
  /** The options chosen, all of them; without `selected`, the list was given up. */
  | { type: "html.select.choose"; view: string; page: string; id: string; selected?: Int[] }
  /** `offset`: 0, or the `next` of the part before. */
  | { type: "html.source.get"; view: string; requestId: string; page: string; offset: Int };

/** A message refused; the view goes on. `message`: its type. */
export interface HtmlRefused {
  type: "html.refused";
  view?: string;
  message: string;
  requestId?: string;
  seq?: Int;
  error: string;
}

/** What gasho-daemon tells of a view, which the Gasho server passes on to the app that opened it. */
export type HtmlViewEvent =
  | {
      type: "html.state";
      view: string;
      status: "starting" | "ready";
      /** As ReplyHtml.path. */
      path: string;
      pages: HtmlPage[];
      /** The page this view shows: the one selected last, by the app or by a link the person followed in a page. */
      page: string;
    }
  | {
      type: "html.frame";
      view: string;
      page: string;
      /** The number of the layout it was drawn in. */
      layout: Int;
      seq: Int;
      mime: "image/jpeg" | "image/webp" | "image/png";
      /** The size of the image, in its pixels. */
      width: Int;
      height: Int;
      /** What it shows, in CSS px: the whole width, from `top` of the page (a card), or of the viewport (0, a panel). */
      top: number;
      cssWidth: number;
      cssHeight: number;
      /** The image, base64. */
      data: string;
    }
  /** Everything the page was kept from, in place of what was told before. */
  | {
      type: "html.blocked";
      view: string;
      page: string;
      /** How many, those not in `targets` too; 10,000: that many or more. */
      count: Int;
      /** The first 50. */
      targets: HtmlBlocked[];
    }
  /** What has the focus in the page: where its caret is, or itself. Without `rect`, nothing has. */
  | { type: "html.focus"; view: string; page: string; editable: boolean; rect?: BrowserRect }
  /** The page in a card went to show this, at the person's input: the app moves the conversation. */
  | { type: "html.reveal"; view: string; page: string; rect: BrowserRect }
  | {
      type: "html.selection";
      view: string;
      requestId: string;
      page: string;
      /** "": nothing is selected, or in a password field. */
      text: string;
      /** More was selected: `text` is its start. */
      truncated?: true;
      error?: string;
    }
  /** The list of a <select> opened; without `list`, it closed. */
  | { type: "html.select"; view: string; page: string; id: string; list?: BrowserSelectList }
  /** Part of the page's HTML as it was put in the reply. Offsets and sizes in bytes of its UTF-8. */
  | {
      type: "html.source";
      view: string;
      requestId: string;
      page: string;
      offset: Int;
      /** Of the whole. */
      size: Int;
      /** 256 KB at most. */
      text: string;
      /** Where the next part starts; absent, this is the last. */
      next?: Int;
      error?: string;
    }
  | { type: "html.closed"; view: string; reason: HtmlEndReason; error: string }
  | HtmlRefused;

// アプリ -> gasho-hub（ClientToHub に足す）
//   HtmlViewCommand
//   | ({ type: "html.open"; requestId: string; machine: string; sessionId: string; ticket: string;
//        page?: string; theme: HtmlTheme } & HtmlLayout)

// gasho-hub -> gasho-daemon（HubToDaemon に足す）
//   HtmlViewCommand
//   | ({ type: "html.open"; view: string; sessionId: string; ticket: string;
//        page?: string; theme: HtmlTheme } & HtmlLayout)
//   | HtmlRefused

// gasho-daemon -> gasho-hub（DaemonToHub に足す）
//   HtmlViewEvent
//   | { type: "html.opened"; view: string; error?: string; reason?: HtmlEndReason }

// gasho-hub -> アプリ（HubToClient に足す）
//   HtmlViewEvent
//   | { type: "html.opened"; requestId: string; machine: string; view?: string; error?: string;
//       reason?: HtmlEndReason }
```

## 入れていないもの

どれも、あとから口を足せます。

- アプリの接続が切れたあと、つなぎ直して、入力途中の内容の残った同じページに戻ること
- 返答のカードから Chromium を取ってくること（`missing` のとき。IntegratedBrowser のパネルの `browser.install` で取ってこられる）
- `card` での横のホイール（横に長い表は、ページの中のスクロールバーかキーで動かすか、`panel` で見る）
- 外との通信を宛先ごとに許すこと、ページの Console、ダウンロード、印刷
- エージェントが返答の中のページを操作すること
