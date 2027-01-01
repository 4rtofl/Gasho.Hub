<!--
SPDX-FileCopyrightText: 2027 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 直接つないで使っていた gasho-daemon からの引き継ぎ

Gasho Canary は、同じマシンの gasho-daemon に、gasho-hub を通さずにつなげます（4rtofl/Gasho.Epic#2164）。そのあいだの見出しや設定は、gasho-daemon が持ちます。その gasho-daemon を gasho-hub に登録すると、持っていたものを gasho-hub が受け取り、hub.db に入れます。コードは `go/internal/handover`（受け取り）・`go/internal/app/handover.go`（API）・`go/internal/relay/handover.go`（画面への知らせ）です。

## API

`POST /api/handover`

- `Authorization: Bearer <machineId>.<token>`（登録で受け取ったもの。`hello` と同じ）
- `Content-Type: application/json`
- 本文は 8MB まで

```ts
interface HandoverRequest {
  /** 設定。hub.db の meta と同じキーと値の形 */
  meta: Record<string, string>;
  /** 見出し。並びが見出しの順。はじめの見出しのままでも入れる */
  headings: WorktreeHeading[];
  /** worktree のフォルダー → 見出しの ID */
  worktreeHeadings: Record<string, string>;
  /** worktree のフォルダー → 名前 */
  worktreeNames: Record<string, string>;
  /** サイドバーの並び。変えていなければ無い */
  sidebarItems?: { order: string[]; hidden: string[] };
}
```

| 答え | 意味 |
|---|---|
| 200 `{ ok: true }` | 全部を受け取った |
| 400 | 本文の形が正しくない |
| 401 | 登録された gasho-daemon でない |
| 413 | 本文が大きすぎる |
| 500 | hub.db に書けなかった。何も入れていない。もう一度受け取れる |
| 404 | この API の無い前の gasho-hub |

通知・出来事・操作の記録・トークンの数は引き継ぎません。

## ぶつかるとき

gasho-hub にあるものを残し、無いものだけを足します。

| もの | 扱い |
|---|---|
| 設定（`meta`） | キーが無いときだけ入れる。画面で一度でも変えた設定は、「なし」に戻したものも含めて、そのまま残す |
| サイドバーの並び | gasho-hub で誰も変えていないときだけ入れる |
| 見出し（gasho-hub の見出しがはじめのまま） | 受け取った見出しに、並びごと置き換える |
| 見出し（gasho-hub で変えたことがある） | 同じ ID の見出しは、gasho-hub のものを残す。同じ名前の見出しは、gasho-hub のものとまとめる。ほかは最後に足す（100 個まで） |
| worktree を入れた見出し・worktree の名前 | その working server のそのフォルダーに無いときだけ入れる |

「はじめのまま」は、画面で見出しを変えたことも worktree を入れたことも無く、見出しがはじめの 2 つのときです。

入れる `meta` のキーは、`default_agent`・`default_effort`・`default_model`・`default_model_<agent>`・`default_effort_<agent>`（codex・antigravity・qwen）・`home_notification_kinds`・`orchestration_settings` だけです。ほかのキーと、画面から設定できない形のもの（空の名前、長すぎる名前、絶対パスでないフォルダーなど）は、読み飛ばします。

## 決まり

- 1 つのトランザクションで入れる。途中で失敗したら、何も残さない
- 同じものを 2 回受け取っても、何も増えない。gasho-daemon は、200 を受け取るまで繰り返し送る
- 受け取ったら、つながっている画面に `server` と `machine` を、つながっている gasho-daemon に `launch.defaults`・`agent.defaults`・`orchestration.settings` を送る
- `hello` より前に受け取ってよい。そのあとの `hello` で、worktree の名前と見出しが付く
