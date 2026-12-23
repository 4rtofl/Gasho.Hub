<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# IntegratedBrowser（protocol）

セッションの working server で動く画面なしの Chromium を、アプリのパネルから見て操作するための経路です（4rtofl/Gasho.Epic#1554、4rtofl/Gasho.Hub#378）。gasho-daemon が Chromium を動かし、gasho-hub が、画面と入力を、開いたアプリの接続と gasho-daemon のあいだでだけ中継します。利用者とエージェントは、同じタブを見て操作します。

この文書と gasho-hub の実装（`go/internal/relay/browser.go`）と試験（`browser_test.go`）が、IntegratedBrowser のメッセージの正です。Gasho.Daemon の `protocol/schema/protocol.ts` は、下の「型」を写します。形を変えるときは、先にこの文書を変えます。

この文書の「アプリ」は `/ws/client` の接続、`Int` は整数、「文字」は UTF-16 の単位で数えた長さです。

## ことば

- **ブラウザー**：セッションごとに 1 つの Chromium と、そのタブ。見る人がいなくても、エージェントが使うあいだ動き続ける
- **タブ**（`tab`）：gasho-daemon が付ける ID。ブラウザーが動いているあいだ変わらず、使い回さない。セッションを開くすべてのアプリとエージェントで同じ
- **見る口**（`view`）：1 回の `browser.open` ごとに gasho-hub が作る UUID。どのタブを見ているか、画面の番号、要素の印は、見る口ごとに持つ。同じセッションを 2 つのアプリで開くと、ブラウザーは 1 つ、見る口は 2 つになる

見る口を使えるのは、それを開いた接続だけです。画面も状態も、ほかの接続には送りません。

## 座標

座標は 2 種類あります。混ぜると、パネルの幅や画面の細かさが変わったときに、違う所を押します。

| 種類 | 単位と原点 | 使う欄 |
|---|---|---|
| **ページの座標** | CSS の px。ページの**見えている範囲**（viewport）の左上が `0, 0`。スクロールした量は入らない。小数でよい | `browser.open`・`browser.resize` の `width`・`height`、`browser.frame` の `cssWidth`・`cssHeight`、入力の `x`・`y`・`dx`・`dy`、要素・印・入力欄・`<select>` の枠（`BrowserRect`）、エージェントのカーソルの `x`・`y` |
| **画像の大きさ** | 画像の画素 | `browser.frame` の `width`・`height` **だけ** |

- 送る座標は、すべてページの座標です。画像の画素で座標を送るメッセージはありません
- アプリは、画面を描いた枠の中の位置を、割合でページの座標に直します：`x = 枠の中の横の位置 ÷ 枠の幅 × cssWidth`、`y = 枠の中の縦の位置 ÷ 枠の高さ × cssHeight`。`cssWidth`・`cssHeight` は、今描いている画面のものを使います。頼んだ大きさ（`browser.resize`）は、まだ届いていないことがあるので使いません
- 要素の枠やカーソルを描くときは、逆に `枠の中の横の位置 = x ÷ cssWidth × 枠の幅` です
- 要素のまわりの画像を切り出すときは、`画像の横の位置 = x × width ÷ cssWidth` です
- `width ÷ cssWidth` が、頼んだ `scale` と同じとは限りません。gasho-daemon は、動きの多いあいだ、細かさを下げてよいためです

## 流れ

1. アプリが `browser.open` を送る。gasho-hub が確かめ、`view` を付けて gasho-daemon に送る
2. gasho-daemon は、Chromium の起動を**待たずに** `browser.opened` で答え、続けて `browser.state` を送る
3. 見せる画面ができたら、`browser.frame` を送る。アプリは、受けた画面ごとに `browser.frame.ack` を返す
4. パネルが見えなくなったら `browser.show`（`shown: false`）か `browser.close`。どちらでも画面は止まる

`browser.opened` の前に、その見る口のほかのメッセージは届きません。`browser.closed` のあとも届きません。

## アプリ → gasho-hub → gasho-daemon

`browser.open` のほかは、gasho-hub が見る口の持ち主と形を確かめ、下の欄だけを同じ `type` で gasho-daemon に送ります（型に無い欄は落とします）。

| type | 欄 | 意味 |
|---|---|---|
| `browser.open` | アプリから：`requestId`・`machine`・`sessionId`・`width`・`height`・`scale`・`url?`。gasho-daemon へ：`view`・`sessionId`・`width`・`height`・`scale`・`url?` | 見る口を開く。ブラウザーが動いていなければ起動する。`url` があれば、そのアドレスのタブを足して選ぶ（同じアドレスのタブがあれば、それを選ぶ）。無ければ、今のタブを見る。答えは `browser.opened` |
| `browser.close` | `view` | 見る口を閉じる。ブラウザーとタブは残る。答えは無い |
| `browser.show` | `view`・`shown`（真偽値） | パネルが見えるか。開いたときは見えている。`false` のあいだ、画面とカーソルを送らない（`browser.state` は送る）。`true` にすると、ページが変わっていなくても今の画面を 1 枚送る |
| `browser.resize` | `view`・`width`・`height`・`scale` | 見える範囲の大きさ（ページの座標）と、画面の細かさ（2 なら縦横 2 倍の画像）。下の「大きさ」 |
| `browser.tab.add` | `view`・`url?` | タブを足して選ぶ。`url` が無ければ空のタブ |
| `browser.tab.close` | `view`・`tab` | タブを閉じる。最後の 1 つを閉じたら、`tabs` は空になる |
| `browser.tab.select` | `view`・`tab` | この見る口で見るタブを変える |
| `browser.navigate` | `view`・`tab`・`url` | アドレスへ移る |
| `browser.history` | `view`・`tab`・`action`（`back`・`forward`・`reload`・`stop`） | 戻る・進む・読み直す・読み込みを止める |
| `browser.input` | `view`・`tab`・`input`（`BrowserInput`） | マウス・ホイール・キー・文字。下の「入力」 |
| `browser.frame.ack` | `view`・`seq` | `seq` までの画面を受け取った。下の「画面」 |
| `browser.element.get` | `view`・`requestId`・`tab`・`x`・`y` | その位置にある要素を尋ねる。答えは `browser.element`。ページには何も起きない（マウスも動かない） |
| `browser.element.reveal` | `view`・`tab`・`selector` | 要素が見える所までスクロールする。無ければ何もしない |
| `browser.marks.set` | `view`・`tab`・`marks`（`BrowserMark` の配列、100 まで） | 画面と一緒に枠を送ってほしい要素。前の一覧を置き換える。下の「要素と印」 |
| `browser.console.get` | `view`・`requestId`・`tab` | Console の中身を尋ねる。答えは `browser.console` |
| `browser.selection.get` | `view`・`requestId`・`tab` | ページで選ばれている文字を尋ねる（コピーのため）。答えは `browser.selection` |
| `browser.select.choose` | `view`・`tab`・`id`・`selected?` | `<select>` の一覧（`id`）で選んだものの番号の配列。`selected` が無ければ、選ばずにやめた。答えは無い。下の「`<select>` の一覧」 |
| `browser.ports.get` | `view`・`requestId` | working server で待ち受けているポートを尋ねる。答えは `browser.ports` |
| `browser.data.clear` | `view`・`requestId` | このセッションのブラウザーの cookie と保存したデータを消す。答えは `browser.data.cleared` |
| `browser.control` | `view`・`to`（`user`・`agent`） | エージェントの操作を代わる・返す。下の「エージェントの操作」 |
| `browser.install` | `view` | Chromium を取ってくる。`status` が `missing` のときだけ効く。利用者が押したときだけ送る |

`url` は、`http://` か `https://` で始まる 8,192 文字までのアドレスです。「5173」のような略した入力は、アプリが直してから送ります。

## gasho-daemon → gasho-hub → アプリ

| type | 欄 | 意味 |
|---|---|---|
| `browser.opened` | gasho-daemon から：`view`・`error?`・`reason?`。アプリへ：`requestId`・`machine`・`view?`・`error?`・`reason?` | 開けたら `view`、断られたら `error`（利用者に見せる文）と `reason`（下の「断る理由」） |
| `browser.state` | `view`・`status`・`tabs`・`tab?`・`agent?`・`install?`・`error?` | ブラウザーとタブの状態の**全部**。前のものを置き換える。変わるたびに送る（続けて変わるときは 50ms ほどまとめてよい） |
| `browser.frame` | `view`・`tab`・`seq`・`mime`・`width`・`height`・`cssWidth`・`cssHeight`・`marks?`・`data` | 画面 1 枚。下の「画面」 |
| `browser.element` | `view`・`requestId`・`tab`・`element?`・`error?` | 要素。その位置に無ければ、`element` も `error` も無い |
| `browser.console` | `view`・`requestId`・`tab`・`entries`・`error?` | Console の中身。古い順に、新しいほうから 200 件まで |
| `browser.selection` | `view`・`requestId`・`tab`・`text`・`truncated?`・`error?` | 選ばれている文字。下の「コピー・ポート・データ」 |
| `browser.ports` | `view`・`requestId`・`ports`（`BrowserPort` の配列）・`error?` | 待ち受けているポート。番号の小さい順 |
| `browser.data.cleared` | `view`・`requestId`・`error?` | 消し終わった。`error` があれば、消せなかったわけ |
| `browser.cursor` | `view`・`tab`・`action`・`inMs`・`x?`・`y?`・`name?` | エージェントがこれからする動作。下の「エージェントの操作」 |
| `browser.focus` | `view`・`tab`・`editable`・`rect?` | ページの文字の欄に入った・出た・カーソルが動いた。`rect` は文字のカーソルの枠（分からなければ欄の枠）で、変換の候補の窓を出す位置に使う |
| `browser.select` | `view`・`tab`・`id`・`list?` | `<select>` の一覧（`id`）が開いた。`list` が無ければ、その一覧が閉じた。下の「`<select>` の一覧」 |
| `browser.closed` | `view`・`error` | 見る口が終わった（セッションが消えた、gasho-daemon が切れたなど）。開き直すには `browser.open` から |
| `browser.refused` | `view?`・`message`・`requestId?`・`seq?`・`error` | メッセージを断った。`message` は断ったメッセージの `type`。見る口は、そのまま使える |

`browser.refused` は、gasho-hub が gasho-daemon に送ることもあります（下の「形の違うメッセージ」）。

## 画面

- `data` は base64 の画像で、`mime` は `image/jpeg`・`image/webp`・`image/png` のどれかです。いつも画面の全体で、差分ではありません
- `seq` は、見る口ごとに 1 から増える番号です。タブや大きさを変えても戻しません。アプリは、描いた画面より小さい `seq` の画面と、`browser.state` の `tab` と違うタブの画面を捨てます
- アプリは、描かずに捨てた画面にも `browser.frame.ack` を返します。`ack` は「`seq` まで全部」の意味です。途中の番号は、gasho-hub が捨てたために届かないことがあります
- gasho-daemon は、`ack` の無い画面を **3 枚まで**にします。超えるあいだに変わった分は溜めず、`ack` を受けたときに、そのときの画面を送ります。止まったときの最後の画面は、必ず頼まれた細かさで送ります
- 見えている見る口（`shown`）が無いタブと、変わらないページでは、送りません。ただし、次のときは、変わっていなくても 1 枚送ります：開いた、`shown` を `true` にした、大きさを変えた、見るタブを変えた、`browser.marks.set` を受けた

### 遅い接続と、ほかの中継

gasho-hub は、すべての中継を 1 つのイベントループで順に処理します（[terminal.md](terminal.md#遅いブラウザーとほかの中継)）。画面は、次のように扱います。

- `browser.frame` の画像は JSON を解かずに中継し、書き終わりを待ちません。見る口を開いている接続へのほかのメッセージも、書き終わりを待ちません
- 見る口ごとに、まだ書き始めていない画面は 1 枚だけ持ちます。新しい画面が来たら、古いほうを捨てます。捨てたことは知らせません（次の `ack` で足りる）
- 1 つの接続の中では、ほかのメッセージを先に書き、画面は、ほかに書くものが無いときに書きます。そのため、画面は、あとから送ったメッセージに追い越されることがあります。先に送ったメッセージを追い越すことはありません
- 接続を切る上限（32MB）に、画面は数えません

## 大きさ

- `width` は 100〜4,096、`height` は 100〜4,096 の整数（ページの座標）、`scale` は 1〜4 の数です
- 大きさはタブが持ちます。2 つの見る口が同じタブを見ているときは、最後に送った（開いた・`browser.resize`・`browser.tab.select`・`shown: true` の）見る口の大きさに合わせ、どちらにも同じ画面を送ります。アプリは、`cssWidth`・`cssHeight` の縦横の比を保って描きます
- スマートフォンの幅などで見たいときは、アプリがその幅を `width` で頼み、縮めて描きます

## 入力

`browser.input` の `input` は、次のどれかです。

| type | 欄 | 意味 |
|---|---|---|
| `mouse` | `action`（`move`・`down`・`up`・`leave`）・`x`・`y`・`button?`・`clicks?`・`modifiers?` | `button` は `left`・`middle`・`right`。`down` と `up` には要る。`clicks` は続けて押した回数（1〜3、無ければ 1）。ドラッグは、`down`・`move`・`up` の順に送る（押しているボタンは gasho-daemon が覚える）。`leave` は、マウスがページの外へ出た |
| `wheel` | `x`・`y`・`dx`・`dy`・`modifiers?` | スクロールする量（ページの座標の px）。右と下が正 |
| `key` | `action`（`down`・`up`）・`key`・`code`・`text?`・`repeat?`・`modifiers?` | `key`・`code` は DOM の `KeyboardEvent` の値（`"a"` と `"KeyA"`、`"Enter"` と `"Enter"`）。`text` は、そのキーで入る文字（`down` のときだけ。文字の入らないキーと、`ctrl`・`meta` を押しているときは付けない） |
| `text` | `text` | 文字を入れる：変換の確定、貼り付け。変換の途中の文字があれば、それを置き換えて確定する |
| `compose` | `text`・`selectionStart`・`selectionEnd` | 変換の途中の文字の全部。続けて送ると置き換わる。`text` が空なら、変換をやめて途中の文字を消す。`selectionStart`・`selectionEnd` は、`text` の中のカーソルか選んだ範囲（UTF-16 の単位、0 から） |

- `modifiers` は `alt`・`ctrl`・`meta`・`shift` の配列です
- **1 つの文字は、1 つの道だけで送ります**。変換を使わない文字は `key` の `text`、変換の確定と貼り付けは `text` です。変換のあいだに押したキーは、`key` で送りません（二重に入るため）
- 入力は、送った順にページに届きます。`mouse` の `move` と `wheel` は、アプリが 1 コマに 1 つまでにまとめます。`dx`・`dy` は足し、`x`・`y` は最後のものを使います
- 入力は、`tab` のタブに届きます。見ているタブと違っても、別のタブには届きません。そのタブが無ければ捨てます
- 入力に答えはありません。結果は画面で分かります

## `<select>` の一覧

`<select>` を押すと開く一覧は、Chromium がページの外の窓に描くので、画面に写りません。gasho-daemon が中身を `browser.select` で送り、アプリがメニューとして描きます。

`list`（`BrowserSelectList`）：

- `rect` は、`<select>` の枠（ページの座標）です。アプリは、この枠に付けてメニューを出します
- `options` は、選べるものをページの順に並べたものです。隠してあるものは入れません。`label` は表示の文（空のこともある）、`group` はまとまり（`<optgroup>`）の名前、`disabled` は選べない印（まとまりごと選べないときも付ける）です。`value` は送りません
- **番号は、`options` の中の位置（0 から）です**。ページの `option` の番号とは、違うことがあります。gasho-daemon が、一覧の `id` ごとに対応を覚えます
- `selected` は、今選ばれているものの番号の配列です。無ければ空です
- `multiple` があれば、いくつでも選べます。無ければ 1 つだけです。今の gasho-daemon は `multiple` を送りません。いくつも選べる `<select>` と、`appearance: base-select` の `<select>` は、Chromium がページの中に描くので、画面に写り、そのまま押せるためです
- 5,000 件までで、メッセージの全体が 1MB を超えないところで切ります。切ったら `truncated: true` を付けます。アプリは、続きがあることを利用者に見せます

流れ：

1. 利用者の `browser.input` で一覧が開くと、gasho-daemon は、**その入力を送った見る口にだけ** `browser.select` を送ります。同じタブを見ているほかの見る口には送りません。エージェントの操作で開いた一覧は、どの見る口にも送りません
2. アプリは、メニューを出しているあいだ、メニューのためのキーとマウスを `browser.input` で送りません
3. 選んだら `browser.select.choose` に `selected` を付けて送ります。`multiple` のときは、選んだ状態の**全部**を送ります（空なら、全部外す）。`multiple` でないときは、ちょうど 1 つです。やめたら `selected` を付けずに送ります。どちらでも、アプリはすぐにメニューを閉じ、gasho-daemon は閉じた知らせを返しません
4. gasho-daemon は、選ばれたものをページに入れます。ページには `input` と `change` が届きます（`isTrusted` は `false`）。やめたとき、今と同じものを選んだときは、何も届きません

- 1 つの見る口で開いている一覧は 1 つまでです。別の `id` の `browser.select` が届いたら、アプリは前のメニューを閉じます
- ページの側で一覧が終わったら、gasho-daemon は `list` の無い `browser.select` を送ります：`<select>` が消えた・使えなくなった、選べるものが変わった、ページが移った・スクロールした、見る口が別のタブに移った、大きさが変わった、`shown` が `false` になった、その見る口から `<select>` の外を押す入力が届いた、エージェントがそのタブの操作を始めた。選べるものが変わったときは、閉じた知らせに続けて、新しい `id` で送り直します
- 終わった `id` への `browser.select.choose` は、gasho-daemon が黙って捨てます（行き違うため）。アプリも、出していない `id` の閉じた知らせを読み飛ばします
- 無い番号、`disabled` の番号、数の合わない `selected` と、選ぶ前に `<select>` がページから消えていたときは、gasho-daemon が何も選ばずに `browser.refused`（`message` は `browser.select.choose`）で断ります。一覧はそこで終わり、`list` の無い `browser.select` は送りません
- 別のサイトの `<iframe>` の中の `<select>` の一覧は送れません。画面にも写りませんが、押したあと、キー（矢印・選択肢の頭の文字・Enter）で選べます。変わった値は画面に写ります（Linux で確かめた。macOS ではまだ）
- 選べるものと選んだものは、gasho-hub にも gasho-daemon にも残しません。操作のログにも、選んだことを残しません

## タブと状態

- `status`
  - `starting`：Chromium を起動している
  - `ready`：使える
  - `missing`：working server に、使える Chromium が無い。`browser.install` で取ってこられる。前に取ってくるのに失敗したときは、`error` にわけがある
  - `installing`：取ってきている。`install` に進み具合がある
  - `failed`：起動できない、または途中で落ちた。`error` にわけがある。アプリが `browser.close` と `browser.open` を送ると、起動し直す。タブは、落ちる前のアドレスで開き直す
- `tab` は、この見る口が見ているタブです。`tabs` が空のときは無い
- 開いたときに見るタブは、エージェントが操作しているタブ、無ければ最後に見られていたタブです。タブが 1 つも無ければ、空のタブを 1 つ作ります
- 見る口が見るタブは、`browser.tab.add`・`browser.tab.select` のほか、次のときに gasho-daemon が変えます：見ているタブが閉じた、見ているタブで利用者が押したリンクが別のタブを開いた、エージェントが操作を始めた（`agent` が無い状態から付いた）、エージェントがタブを足した。それ以外では変えません（利用者がエージェントの操作中に別のタブを見ていれば、そのまま）
- 空のタブは `url` が空の文字列です。画面は送らず、アプリが自分で描きます
- `errors` は、今のページを開いてからの Console の誤りの数です。中身は `browser.console.get` で読みます
- ページを開けないときは、タブの `error` に入れます。`kind` は、つながらない `refused`、名前が引けない `dns`、時間切れ `timeout`、証明書の誤り `tls`、開けない種類のアドレス `blocked`、ページが落ちた `crashed`、ほか `failed` です。`text` は利用者に見せる文です
- ページの出す確認の窓（`alert`・`confirm`・`prompt`）は、gasho-daemon がすぐ閉じます（`alert` は OK、ほかはキャンセル、`beforeunload` は移るほう）。出た文は、Console に `info` で足します。ファイルを選ぶ窓は開きません

開けるのは `http`・`https` だけです（空のタブを除く）。利用者が送ったアドレスは gasho-hub と gasho-daemon の両方が、リンク・転送・別窓・`iframe` は gasho-daemon が確かめます。

## 要素と印

`browser.element` の `BrowserElement`：

- `label` は、タグとはじめのクラス（`button.btn`）。`role` と `name` は、アクセシビリティの役割と名前です。`name` に欄の値（打った文字、パスワード）は入れません
- `selector` は、その要素だけを指す CSS の選び方の配列です。ふつうは 1 つです。`iframe` か shadow root の中の要素は、外から順に、`iframe`（shadow root の持ち主）を指すものを並べ、最後に要素を指すものを置きます
- `rect` は、答えたときの枠（ページの座標）です。見えている範囲の外にはみ出すことがあります
- `url` は、要素のあるタブのアドレスです

要素を選ぶあいだ、アプリは、マウスを動かすたびに `browser.element.get` を送れます。答えを待つものは 1 つまでにし、待つあいだに動いた分は最後の位置だけを送ります。5 秒答えが無ければ、送り直してかまいません。gasho-hub は時間切れの答えを作りません。

印（コメントの番号や吹き出し）を要素に付けて動かすには、`browser.marks.set` を使います。

- gasho-daemon は、見る口の印の今の枠を、`browser.frame` の `marks` に入れます。枠と画像は同じときのものなので、スクロールしてもずれません
- `marks` には、頼まれた印が全部、`id` で入ります。要素が無い、または、タブのアドレス（`#` から後ろを除く）が印の `url` と違うときは、`rect` がありません
- 印は、見る口とタブごとに持ちます。空の配列を送ると外れます

## コピー・ポート・データ

どれも、答えは尋ねた見る口にだけ届きます。gasho-hub は時間切れの答えを作りません。アプリは、`browser.selection` と `browser.ports` は 5 秒、`browser.data.cleared` は 30 秒で諦めます。

**選んだ文字**（`browser.selection`）

- `text` は、`tab` のページか、文字の欄の中で選ばれている文字です。何も選ばれていない、またはパスワードの欄のときは、空の文字列です（`error` は付けない）
- 100,000 文字までです。超えたら、はじめの 100,000 文字にして `truncated: true` を付けます。アプリは、切れたことを利用者に知らせます
- エージェントが操作しているあいだ（`acting`）も尋ねられます。ページは変わりません
- 中身は、gasho-hub にも gasho-daemon にも残しません。操作のログにも、尋ねたことを残しません

**待ち受けているポート**（`browser.ports`）

- working server で、gasho-daemon と同じ利用者のプロセスが、TCP で待ち受けているポートだけです。100 まで、番号の小さい順で、同じ番号は 1 つにします。gasho-daemon 自身と、IntegratedBrowser の Chromium のものは入れません
- `process` は、プロセスの名前（`vite`、`node`）です。分からなければ付けません。引数は、秘密が入ることがあるので入れません
- gasho-daemon は、何のポートかを確かめるために、つなぎに行きません。Web のページでないポートも入ります
- Chromium が無い（`missing`）ときも答えます

**cookie と保存したデータ**（`browser.data.clear`）

- 消すのは、このセッションのブラウザーの分だけです：cookie、localStorage、IndexedDB、Service Worker、キャッシュ。タブと許しは残します。消したら、開いているページを読み直します
- エージェントが操作しているあいだ（`acting`）は、消さずに `error` で断ります。先に代わってもらいます
- 確かめの窓は、アプリが出します

## エージェントの操作

- エージェントがブラウザーの道具を使い始めると、`browser.state` に `agent` が付きます。`agent.tab` は操作しているタブです。ターンが終わる・中断されると外れます。`acting` のときは、最後の道具の結果を返してから 30 秒次が無いときも外れます。外れたら、アプリはカーソルと印を消します
- `agent.state` が `acting` のあいだ、`agent.tab` への利用者の入力・移動・タブを閉じる操作は、ページに届きません。gasho-daemon は、`browser.input` を黙って捨て、ほかは `browser.refused` で断ります。ほかのタブは、そのまま操作できます
- `browser.control` の `to: "user"` で、`held` になります。エージェントの道具は、返されるまで待ちます。`held` のあいだは、どの見る口からの入力も届きます。`to: "agent"` で `acting` に戻ります。`agent` が無いときは、何もしません
- `held` は、道具の間が 30 秒空いても外れません（外すと、返す前にエージェントが動けてしまうため）。終わるのは、`to: "agent"` で返したとき、ターンが終わった・中断されたとき、次の項のときだけです
- 代わった見る口が閉じた・切れたときは、30 秒のうちにどれかの見る口が `to: "user"` を送り直さなければ、エージェントに返します（アプリを閉じても、エージェントの操作は続く）
- `browser.cursor` は、動作の**前**に送ります。`inMs` は、その動作をするまでのミリ秒（0〜1,000）です。アプリは、この時間でカーソルを着けます。gasho-daemon は、見えている見る口が無ければ待ちません
- `x`・`y` は、押す・打つ・スクロールする位置（ページの座標）です。位置の無い動作（`navigate`・`read`・`console`・`screenshot`）には無く、カーソルはその場に残します
- `action` は `move`・`click`・`type`・`key`・`scroll`・`navigate`・`read`・`console`・`screenshot` です。`name` は、相手の要素の名前（100 文字まで）です。文（「借りる」を押す）は、アプリが作ります。打った文字は入れません
- 操作の途中で開いた見る口には、`browser.state` のあとに、最後の `browser.cursor` を `inMs: 0` で送ります

### 見る口を開いていないとき

`SessionInfo` に、省ける欄 `browser` を足します。gasho-daemon は、ブラウザーのあるセッションにだけ付け、変わったときに、ふつうのセッションの変更として送ります。

- `browser.tabs`：タブの数
- `browser.agent`：エージェントが操作しているとき `acting`、利用者が代わっているとき `held`

アプリは、これを見て「開いて見る」口を出します。勝手には開きません。

## 許しの問い

エージェントが許しの要るサイトを開く前に、gasho-daemon は、セッションの `permissionRequests` に、`browser` を付けた問いを足します。答えは、ほかの問いと同じ `permission.answer` です。そのため、見る口を開いていないアプリにも出て、どれかで答えると、すべてのアプリから消えます。

- `browser.site` は、開こうとしているサイト（`https://docs.example.com`、`http://192.0.2.1:8080`）です。スキーム・ホスト・ポートだけで、小文字にし、日本語などのホストは Punycode（`xn--`）で書きます。道と `?` から後ろは入れません
- `allow`：この 1 回だけ。そのタブがそのサイトにいるあいだ、読む・操作もできる
- `always`：このセッションのあいだ、そのサイト
- `deny`：開かない。`message` があれば、エージェントに伝える
- `localhost`・`127.0.0.1`・`[::1]` は、ポートによらず聞きません。それ以外の名前（`localhost.example.com` など）は聞きます
- ページの中の、許していない別のサイトの `iframe` は、中身をエージェントに返さず、サイトの名前だけを返します。中を押す・打つこともできず、撮った画像ではその枠の中を塗りつぶします。`iframe` を読み込むだけでは聞きません（ページを開くたびに問いが並ぶため）。利用者の画面には、そのまま出ます
- 今の gasho-daemon は、Chromium が別のプロセスで動かす `iframe` を、許したサイトのものでも同じに扱います（名前だけを返し、塗りつぶす）。中を使うには、エージェントがそのサイトをタブで開きます
- 利用者が自分で開くときは聞きません。利用者が開いたサイトも、エージェントが読む・操作するときは聞きます

gasho-hub は、`browser` のある問いを、`id`・`at`・`browser.site` だけを読んで組み立て直してから配ります（Senju の問いと同じ。[senju.md](senju.md#画面の操作の問い)）。gasho-daemon が付けたほかの文は配らないので、ページの中身は問いに入りません。

- `toolName`：「Gasho のブラウザーの道具」。`input`：空の文字列
- `summary`：「<サイト> をブラウザーで開いて操作する」
- `always`：「このセッションのあいだ、<サイト> をブラウザーで開いて操作する」
- `browser`：`{ site }`

`site` が上の形でない問いと、`id` が文字列でない問いは、配りません。

## できるか・起動で頼む

- gasho-daemon は、この経路を持つことを `capabilities` の `canBrowser: true` で、`session.launch` の `browser` を受けることを `canLaunchBrowser: true` で伝えます。gasho-hub は、どちらも `MachineInfo` に写します。経路（4rtofl/Gasho.Daemon#429）が先に入り、道具（4rtofl/Gasho.Daemon#430）が後から入るので、2 つに分けます
- `session.launch` の `browser`（真偽値）は、エージェントにブラウザーの道具を渡すかです。`true` のときだけ渡します。無ければ、今と同じです。冬眠から戻す・開き直す・フォークするときも引き継ぎます
- gasho-hub は、`browser` が真偽値でなければ「ブラウザーの道具の指定が正しくありません。」で断ります。`canLaunchBrowser` を言わない gasho-daemon に `browser` を頼むと、送らずに断ります。`browser` の無い `session.launch` は、今と同じ形で送ります
- `MachineInfo` に `canBrowser` があれば、gasho-hub もこの経路を持っています（古い gasho-hub は写さない）

## 断る理由

`browser.opened` の `reason` と、gasho-hub が作る `error`：

| `reason` | いつ | `error` |
|---|---|---|
| `invalid` | セッションの指定が違う | セッションの指定が正しくありません。 |
| `invalid` | 大きさが違う | ブラウザーの大きさの指定が正しくありません。 |
| `invalid` | アドレスが違う | 開けるのは、http か https のアドレスだけです。 |
| `offline` | working server がつながっていない | この working server はオフラインです。 |
| `offline` | 答える前に切れた | working server との接続が切れました。 |
| `unsupported` | `canBrowser` が無い | この working server の gasho-daemon は古いため、ブラウザーを開けません。gasho-daemon を更新してください。 |
| `limit` | 1 つの接続で 8 つを超えた | 1 つの画面で開けるブラウザーは 8 までです。 |
| `timeout` | 15 秒のあいだ `browser.opened` が無い | working server から応答がありません。 |

gasho-daemon は、セッションが無いとき `noSession`、同時に動かす数の上限のとき `limit`、ほかは `failed` を、文と一緒に返します。gasho-hub は、知らない `reason` を `failed` にします。Chromium が無い・起動できないのは、断る理由ではなく `status` で伝えます（取ってくる・開き直す操作に、見る口が要るため）。

時間切れのとき、gasho-hub は gasho-daemon に `browser.close` を送ります。

## 形の違うメッセージ

gasho-hub は、断るときも接続を切りません。

| 相手 | いつ | すること |
|---|---|---|
| アプリ | 見る口が無い、またはほかの接続のもの | `browser.refused`「このブラウザーは、この画面で開いたものではありません。」 |
| アプリ | まだ開いていない（`browser.opened` の前） | `browser.refused`「ブラウザーは、まだ開いていません。」。`browser.close` は受ける |
| アプリ | 欄が無い・型が違う・上限を超える | `browser.refused`「ブラウザーへの指定が正しくありません。」 |
| アプリ | `url` が `http`・`https` でない | `browser.refused`「開けるのは、http か https のアドレスだけです。」 |
| gasho-daemon | 画面の `data` が 4MB を超える | 中継せず、`browser.refused`（`message: "browser.frame"`・`seq`）「画面が大きすぎます。」 |
| gasho-daemon | 画面の欄が無い・型が違う | 中継せず、`browser.refused`（`seq` は読めたときだけ）「画面の形が正しくありません。」 |
| gasho-daemon | ほかのメッセージの形が違う | 中継せず、`browser.refused`「ブラウザーの知らせの形が正しくありません。」 |

- `browser.close` と `browser.frame.ack` は、見る口が無くても断らず、読み飛ばします（閉じるのと行き違うため）
- gasho-daemon は、画面を断られたら、その `seq` に `ack` があったものとして扱い、質か細かさを下げて送り直します
- gasho-hub が知らない見る口に gasho-daemon が送ったメッセージは、読み飛ばします
- gasho-daemon は、`browser.select` を断られたら、その一覧をやめたものとして扱います
- 1 つのメッセージが 16MB を超えると、これまでどおり接続が切れます（1009）

### 上限

| もの | 上限 |
|---|---|
| `requestId`・`sessionId`・`tab`・印の `id` | 1〜100 文字 |
| `url` | 8,192 文字 |
| 座標と `dx`・`dy` | 絶対値 100,000 まで |
| `text`（`text`・`compose`） | 64KB（UTF-8） |
| `key`・`code` | 1〜50 文字。`key` の `text` は 20 文字 |
| `selector` | 1〜8 個、1 つ 1〜1,000 文字 |
| 印 | 100 |
| `browser.select.choose` の `selected` | 5,000 個、番号は 0〜4,999 |
| 画面の `data` | 4MB（4,194,304。base64 の文字の数） |
| 画面の `width`・`height` | 1〜16,384 |
| 画面の `cssWidth`・`cssHeight` | 1〜100,000 |
| 画面の `marks` | 64KB（JSON） |
| 画面のほかの、gasho-daemon からの 1 つのメッセージ | 1MB |
| 選んだ文字の `text` | 100,000 文字 |
| `<select>` の `options` | 5,000 |
| `<select>` の `label`・`group` | 300 文字・100 文字 |
| 待ち受けているポート | 100 |
| 1 つのセッションのタブ | 20 |
| タブの `title`、要素の `name` | 300 文字 |
| 要素の `label`・`role`、ポートの `process` | 100 文字 |
| Console の 1 件の `text`・`source` | 2,000 文字・500 文字 |

「選んだ文字の `text`」から下は、gasho-daemon が守ります（長いものは切り詰める）。gasho-hub は確かめません。

## 切れたとき

- アプリの接続が切れたら、gasho-hub は、その接続の見る口をすべて gasho-daemon に `browser.close` で閉じます。アプリは、つなぎ直したら `browser.open` で開き直します。タブとページは残っています
- gasho-daemon が切れたら、gasho-hub は、開いている見る口に `browser.closed`「working server との接続が切れました。」、答えを待つものに `browser.opened`（`offline`）を送ります。登録が外れたときの文は「working server の登録が外されました。」です
- gasho-daemon は、gasho-hub との接続が切れたら、すべての見る口が閉じたものとして扱います。ブラウザーとエージェントの操作は続けます

## 操作のログ

- `Gasho:browser.open`・`Gasho:browser.close`・`Gasho:browser.control`・`Gasho:browser.install`・`Gasho:browser.data.clear` を残します。`summary` は、セッションのフォルダー、`browser.open` のアドレス、代わったか返したか、どの端末かです。切れたために閉じたときは残しません
- アドレスは、`?` と `#` から後ろと、`user:pass@` を落とします
- 許しの答えは、`Gasho:permission.answer` に、上の `summary` の形（サイトだけ）で残ります
- 打った文字（`browser.input`）、移った先（`browser.navigate`）、画面、要素、Console、選んだ文字、`<select>` の一覧と選んだものは、どこにも残しません。gasho-hub のログにも書きません

## 型

`protocol.ts` に写す形です。`MouseButton` は、Senju の節にあるものを使います。

```ts
/** A rectangle in the page's coordinates: CSS px from the top left of the viewport (what is seen, scrolled or not). */
export interface BrowserRect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export type BrowserModifier = "alt" | "ctrl" | "meta" | "shift";

/** x, y, dx, dy: the page's coordinates (CSS px of the viewport), never pixels of the image. */
export type BrowserInput =
  | {
      type: "mouse";
      action: "move" | "down" | "up" | "leave";
      x: number;
      y: number;
      /** Always there for down and up. */
      button?: MouseButton;
      clicks?: Int;
      modifiers?: BrowserModifier[];
    }
  | { type: "wheel"; x: number; y: number; dx: number; dy: number; modifiers?: BrowserModifier[] }
  | {
      type: "key";
      action: "down" | "up";
      /** KeyboardEvent.key and KeyboardEvent.code. */
      key: string;
      code: string;
      /** What it types (down only). */
      text?: string;
      repeat?: boolean;
      modifiers?: BrowserModifier[];
    }
  /** Commits text (an IME's, a paste), in place of what is being composed. */
  | { type: "text"; text: string }
  /** What an IME is composing, whole; "" gives it up. Offsets in UTF-16 units of `text`. */
  | { type: "compose"; text: string; selectionStart: Int; selectionEnd: Int };

export type BrowserStatus = "starting" | "ready" | "missing" | "installing" | "failed";

export type BrowserPageErrorKind = "refused" | "dns" | "timeout" | "tls" | "blocked" | "crashed" | "failed";

export interface BrowserTab {
  id: string;
  /** "": an empty tab, which the app draws. */
  url: string;
  title: string;
  loading?: boolean;
  canBack?: boolean;
  canForward?: boolean;
  /** Errors in the Console since the page was opened. */
  errors: Int;
  /** Why the page is not shown. */
  error?: { kind: BrowserPageErrorKind; text: string };
}

/** The agent is operating the tab (acting), or waits as the person took over (held). */
export interface BrowserAgent {
  tab: string;
  state: BrowserAgentState;
}
export type BrowserAgentState = "acting" | "held";

/** Bytes of Chromium fetched so far. */
export interface BrowserInstall {
  received: Int;
  total?: Int;
}

export interface BrowserElement {
  /** The tag and its first class ("button.btn"). */
  label: string;
  /** The accessible role and name; never a field's value. */
  role?: string;
  name?: string;
  /** CSS selectors: one, or one for each iframe or shadow host on the way in, from the outermost. */
  selector: string[];
  rect: BrowserRect;
  /** The address of its tab. */
  url: string;
}

/** An element whose rectangle the app wants with every frame. */
export interface BrowserMark {
  id: string;
  url: string;
  selector: string[];
}

export interface BrowserMarkRect {
  id: string;
  /** Absent: it is not in the page now. */
  rect?: BrowserRect;
}

export interface BrowserConsoleEntry {
  level: "error" | "warning" | "info";
  text: string;
  /** Where it came from ("items.tsx:24"). */
  source?: string;
  at: Int;
}

/** An option of a <select>'s list. Its number is its place in BrowserSelectList.options, from 0. */
export interface BrowserSelectOption {
  /** What the page shows for it; never its value. */
  label: string;
  /** The name of its <optgroup>. */
  group?: string;
  disabled?: true;
}

/** The list of a <select>, which the app draws: it is not in the frames. */
export interface BrowserSelectList {
  /** The <select>. */
  rect: BrowserRect;
  options: BrowserSelectOption[];
  /** The numbers of the options selected now. */
  selected: Int[];
  /** Any number of them may be selected. */
  multiple?: true;
  /** There are more options than these. */
  truncated?: true;
}

/** A TCP port a process of the person's listens on, on the working server. */
export interface BrowserPort {
  port: Int;
  /** The process's name ("vite"), without its arguments. */
  process?: string;
}

export type BrowserCursorAction =
  | "move"
  | "click"
  | "type"
  | "key"
  | "scroll"
  | "navigate"
  | "read"
  | "console"
  | "screenshot";

export type BrowserRefusalReason =
  | "invalid"
  | "offline"
  | "unsupported"
  | "limit"
  | "timeout"
  | "noSession"
  | "failed";

/** What a question with `browser` asks for (PermissionRequestInfo.browser). */
export interface BrowserAsk {
  /** Scheme, host (Punycode) and port only: "https://docs.example.com". */
  site: string;
}

/** SessionInfo.browser: the session has a browser. */
export interface SessionBrowser {
  tabs: Int;
  agent?: BrowserAgentState;
}

// 足す欄：
//   SessionInfo.browser?: SessionBrowser
//   PermissionRequestInfo.browser?: BrowserAsk
//   MachineInfo と DaemonToHub の capabilities に canBrowser?: boolean と canLaunchBrowser?: boolean
//   session.launch に browser?: boolean

/** The messages of a view that the Gasho server passes on as they are (an app's, once checked). */
export type BrowserViewCommand =
  | { type: "browser.close"; view: string }
  | { type: "browser.show"; view: string; shown: boolean }
  | { type: "browser.resize"; view: string; width: Int; height: Int; scale: number }
  | { type: "browser.tab.add"; view: string; url?: string }
  | { type: "browser.tab.close"; view: string; tab: string }
  | { type: "browser.tab.select"; view: string; tab: string }
  | { type: "browser.navigate"; view: string; tab: string; url: string }
  | { type: "browser.history"; view: string; tab: string; action: "back" | "forward" | "reload" | "stop" }
  | { type: "browser.input"; view: string; tab: string; input: BrowserInput }
  /** Every frame up to `seq` was taken. */
  | { type: "browser.frame.ack"; view: string; seq: Int }
  | { type: "browser.element.get"; view: string; requestId: string; tab: string; x: number; y: number }
  | { type: "browser.element.reveal"; view: string; tab: string; selector: string[] }
  | { type: "browser.marks.set"; view: string; tab: string; marks: BrowserMark[] }
  | { type: "browser.console.get"; view: string; requestId: string; tab: string }
  | { type: "browser.selection.get"; view: string; requestId: string; tab: string }
  /** The options chosen, all of them; without `selected`, the list was given up. */
  | { type: "browser.select.choose"; view: string; tab: string; id: string; selected?: Int[] }
  | { type: "browser.ports.get"; view: string; requestId: string }
  /** The cookies and data of the session's browser, no other's. */
  | { type: "browser.data.clear"; view: string; requestId: string }
  | { type: "browser.control"; view: string; to: "user" | "agent" }
  | { type: "browser.install"; view: string };

/** A message refused; the view goes on. `message`: its type. */
export interface BrowserRefused {
  type: "browser.refused";
  view?: string;
  message: string;
  requestId?: string;
  seq?: Int;
  error: string;
}

/** What gasho-daemon tells of a view, which the Gasho server passes on to the app that opened it. */
export type BrowserViewEvent =
  | {
      type: "browser.state";
      view: string;
      status: BrowserStatus;
      tabs: BrowserTab[];
      /** The tab this view shows. */
      tab?: string;
      agent?: BrowserAgent;
      install?: BrowserInstall;
      error?: string;
    }
  | {
      type: "browser.frame";
      view: string;
      tab: string;
      seq: Int;
      mime: "image/jpeg" | "image/webp" | "image/png";
      /** The size of the image, in its pixels. */
      width: Int;
      height: Int;
      /** The size of the viewport it shows, in CSS px: what every coordinate is in. */
      cssWidth: number;
      cssHeight: number;
      marks?: BrowserMarkRect[];
      /** The image, base64. */
      data: string;
    }
  | {
      type: "browser.element";
      view: string;
      requestId: string;
      tab: string;
      element?: BrowserElement;
      error?: string;
    }
  | {
      type: "browser.console";
      view: string;
      requestId: string;
      tab: string;
      entries: BrowserConsoleEntry[];
      error?: string;
    }
  | {
      type: "browser.selection";
      view: string;
      requestId: string;
      tab: string;
      /** "": nothing is selected, or in a password field. */
      text: string;
      /** More was selected: `text` is its start. */
      truncated?: true;
      error?: string;
    }
  | { type: "browser.ports"; view: string; requestId: string; ports: BrowserPort[]; error?: string }
  | { type: "browser.data.cleared"; view: string; requestId: string; error?: string }
  | {
      type: "browser.cursor";
      view: string;
      tab: string;
      action: BrowserCursorAction;
      /** How long until it is done, in ms. */
      inMs: Int;
      x?: number;
      y?: number;
      name?: string;
    }
  | { type: "browser.focus"; view: string; tab: string; editable: boolean; rect?: BrowserRect }
  /** The list of a <select> opened, by this view's input; without `list`, it closed. */
  | { type: "browser.select"; view: string; tab: string; id: string; list?: BrowserSelectList }
  | { type: "browser.closed"; view: string; error: string }
  | BrowserRefused;

// アプリ -> gasho-hub（ClientToHub に足す）
//   BrowserViewCommand
//   | { type: "browser.open"; requestId: string; machine: string; sessionId: string;
//       width: Int; height: Int; scale: number; url?: string }

// gasho-hub -> gasho-daemon（HubToDaemon に足す）
//   BrowserViewCommand
//   | { type: "browser.open"; view: string; sessionId: string;
//       width: Int; height: Int; scale: number; url?: string }
//   | BrowserRefused

// gasho-daemon -> gasho-hub（DaemonToHub に足す）
//   BrowserViewEvent
//   | { type: "browser.opened"; view: string; error?: string; reason?: BrowserRefusalReason }

// gasho-hub -> アプリ（HubToClient に足す）
//   BrowserViewEvent
//   | { type: "browser.opened"; requestId: string; machine: string; view?: string; error?: string;
//       reason?: BrowserRefusalReason }
```

`browser.frame` の `cssWidth`・`cssHeight` は、整数にならないことがあるので `number` です。

## 入れていないもの

どれも、あとから口を足せます。

- ファイルの選択、ダウンロード
- 日付・時刻・色を選ぶ窓（`<input type="date">` など）と、`<datalist>` の候補
- 最近開いたページ（アプリが自分で覚える。アドレスの `?` と `#` から後ろは残さない）
- 操作の録画
