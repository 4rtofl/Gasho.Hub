<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# サイドバーの項目の並びと隠した項目（protocol）

サイドバーの上の項目（ホーム・プラグインが足した項目・端末・プラグイン・自動処理・Beta 機能）を設定 › サイドバーで並べ替え、プラグインが足した項目を「その他のツール」にしまえるようにするため（4rtofl/Gasho.Epic#768、4rtofl/Gasho.Hub#198）、並びと隠した項目を gasho-hub が hub.db に持ち、すべての画面（Web・GPUI）に配ります。どのブラウザ・どの画面でも、同じ並びになります。

この文書と gasho-hub の実装（`go/internal/sidebaritems`・`go/internal/relay/sidebaritems.go`）と試験（`sidebaritems_test.go`）が、このメッセージの正です。Gasho.Web の `packages/protocol` は、これに合わせて同じ形を足します。

Beta 機能 `sidebar-items`（[beta-features.md](beta-features.md)）として足しています。有効かは画面ごとに決まるので、gasho-hub はチャネルや On/Off にかかわらず並びを保存して配り、`sidebarItems.set` を受けます。機能が有効でない画面（Off・Stable・古い画面）は、`sidebarItems.set` を送らず、`sidebarItems` を読まずに、今までのサイドバーを出します。

## 型

```ts
interface ServerInfo {
  /** サイドバーの項目の並びと隠した項目。誰も変えていなければ無い（画面は既定の並び）。古い gasho-hub にも無い。 */
  sidebarItems?: {
    /** 項目の ID の並び。 */
    order: string[];
    /** 隠した項目の ID。どれも `plugin:` で始まる。 */
    hidden: string[];
  };
}
```

- 項目の ID の形は画面が決める：`home`・`devices`・`plugins`・`automations`・`beta`、プラグインが足した項目は `plugin:<プラグインの ID>:<項目の ID>`（Just Chat の Chat は `plugin:just-chat:chat`）
- gasho-hub は ID の中身を読まない。知らない ID（外したプラグインの項目、ほかの画面だけの項目）も、そのまま残して配る
- `order` に無い項目をどこに出すか、`order` にあって今ない項目をどう扱うかは、画面が決める（4rtofl/Gasho.Epic#768）

## メッセージ

### ブラウザー → gasho-hub

`requestId`（1〜100 文字）を付け、`server.result` で答えます（`{ ok: true }`、または `{ ok: false, error }`）。答えは、すべての画面に配ったあとに送ります。

| type | フィールド | 意味 |
|---|---|---|
| `sidebarItems.set` | `order`（ID の配列）・`hidden`（ID の配列） | 並びと隠した項目を、送ったものに置き換える。`order` と `hidden` の両方が `[]` なら既定に戻す（`sidebarItems` を送らない状態） |

- どちらの配列も要る。配列でない・無いものは断る
- ID は空でない文字列で、200 文字（UTF-16 の数）まで。合わない ID が 1 つでもあれば断る
- 配列は 200 個まで。数えるのは、重なりを除く前の、送られた数
- 同じ ID が重なれば、はじめのものだけを残して 1 つにする
- `hidden` に入れられるのは、`plugin:` で始まる ID だけ（Gasho の項目は隠せない）
- 断ったときは、何も保存せず、`server` も送り直さない
- hub.db に書き込めないときは、`{ ok: false, error: "サイドバーの項目を保存できませんでした（hub.db に書き込めません：<hub.db のエラー>）。" }` で答える。このときも `server` を送り直さない

古い gasho-hub は、`sidebarItems.set` を読み飛ばして答えません。

### gasho-hub → ブラウザー

- 並びか隠した項目が変わると、`server`（`ServerInfo` の全体）を送り直す

## hub.db

hub.db の移行（`2026_12_15_000000_sidebar_items`、schema 11）で、次の表を足します。

```sql
CREATE TABLE sidebar_items (list TEXT NOT NULL, position INTEGER NOT NULL, id TEXT NOT NULL, PRIMARY KEY (list, id));
```

`list` は `order` か `hidden`、`position` は配列の中の位置です。行が 1 つも無ければ、誰も変えていない（既定の並び）とみなします。
