<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# worktree の見出しと入れた先（protocol）

サイドバーの worktree の一覧の分け方「手で決めた状態」の、見出し（進行中・レビュー待ちなど）と、worktree を入れた見出しを、gasho-hub が hub.db に持ち、すべての画面に配ります（4rtofl/Gasho.Epic#221、4rtofl/Gasho.Hub#99）。プラグイン Worktree Status（`worktree-status` 1.0.0）を本体に取り込んだもので、見出しの ID・並び・「その他」の意味はプラグインと同じです。

この文書と gasho-hub の実装（`go/internal/headings`・`go/internal/relay/headings.go`）と試験（`headings_test.go`）が、このメッセージの正です。Gasho.Web の `packages/protocol` と Gasho.Daemon の `protocol/schema/protocol.ts` は、これに合わせて同じ形を足します。

## 型

```ts
/** 「手で決めた状態」の見出し。 */
interface WorktreeHeading {
  /** 名前を変えても変わらない。画面は、並べ替えた順と畳んだ状態をこの ID で覚える。 */
  id: string;
  /** 前後の空白を除いた 1〜80 文字。 */
  title: string;
}

interface ServerInfo {
  /** 見出し。並びが見出しの順。古い gasho-hub には無い。 */
  headings?: WorktreeHeading[];
}

interface CommandResult {
  /** heading.add：足した見出しの ID。 */
  headingId?: string;
}

interface MachineInfo {
  /** worktree のフォルダー（worktreeNames と同じ、worktree の最上位の絶対パス）→ 入れた見出しの ID。どこにも入れていなければ無い。 */
  worktreeHeadings?: Record<string, string>;
}
```

- はじめの見出しは `{ id: "in-progress", title: "進行中" }`・`{ id: "in-review", title: "レビュー待ち" }`（プラグインの既定と同じ ID）。見出しをすべて消すと、空の配列になる（既定には戻らない）
- どの見出しにも入れていない worktree は、画面が最後に足す「その他」に並べる。`worktreeHeadings` の値は、いつも `headings` にある ID
- 件数で古いものを忘れることはしない。worktree をディスクから消しても、入れた先は残る（working server の登録を外すと、そのマシンの分は消える）

## メッセージ

### ブラウザー → gasho-hub

どれも `requestId`（1〜100 文字）を付け、`server.result` で答えます（`{ ok: true }`、または `{ ok: false, error }`）。答えは、すべての画面に配ったあとに送ります。

| type | フィールド | 意味 |
|---|---|---|
| `heading.add` | `title` | 見出しを最後に足す。答えは `{ ok: true, headingId }`（gasho-hub が作った新しい ID。`CommandResult.headingId`）。見出しは 100 個まで |
| `heading.rename` | `id`・`title` | 名前を変える。ID は変わらない |
| `heading.move` | `id`・`delta`（`-1` か `1`） | 1 つ上・下へ動かす。端より先へは動かず、そのまま `ok` |
| `heading.remove` | `id` | 見出しを消す。そこに入れていた worktree は、どこにも入っていない状態（「その他」）になる |
| `worktree.place` | `machine`・`path`・`heading`（ID。無いか `null` で外す） | worktree を見出しに入れる、または外す |

`title` は前後の空白を除き、空・80 文字を超える・改行や制御文字を含むものは断ります。無い見出しの ID、知らない `machine`、絶対パスでない `path` も断ります。古い gasho-hub は、どれも読み飛ばして答えません。

hub.db に書き込めないときは、`{ ok: false, error: "見出しを保存できませんでした（hub.db に書き込めません：<hub.db のエラー>）。" }` で答えます（`worktree.place` は「worktree を入れた見出しを保存できませんでした…」）。このときは何も変わらず、画面にも配りません。

### gasho-hub → ブラウザー

- 見出しが変わると、`server`（`ServerInfo` の全体）を送り直す
- worktree を入れた先が変わると、そのマシンの `machine` を送り直す。`heading.remove` で外れた worktree があれば、そのマシンの分も送る

## プラグインの値からの移行

- hub.db の移行（`2026_12_08_120000_worktree_headings`、schema 9）で、`plugin_shared` の `worktree-status` の `headings`・`placed` を、見出しの ID を変えずに移す。`placed` の key（`<machine>\u001f<path>`）は、マシンとフォルダーに分ける。読めないもの（ID や名前の無い見出し、重なった ID、無い見出しに入れた worktree）は移さない
- プラグインの値（`plugin_shared`）は消さず、`plugin.shared` の読み書きは今までどおり動く
- 画面がまだプラグインを動かしているあいだ（gasho-hub を先に更新したとき）も、プラグインが `headings`・`placed` を書くたびに、同じように移し直してすべての画面に配る。どこかの画面が上の 5 つのメッセージのどれかで変えたあと（meta の `worktree_headings_own`）は、移し直さない

## hub.db

```sql
CREATE TABLE headings (id TEXT PRIMARY KEY, title TEXT NOT NULL, position INTEGER NOT NULL);
CREATE TABLE worktree_headings (machine TEXT NOT NULL, path TEXT NOT NULL, heading TEXT NOT NULL, PRIMARY KEY (machine, path));
```

`worktree_headings` は、`worktree_names` と同じく worktree（マシンとフォルダー）の属性です。のちに、ヘッダー・ホーム・ほかのプラグインから worktree の状態として読むときは、この表と `MachineInfo.worktreeHeadings` を使います。
