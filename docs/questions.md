<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# Gasho から答えられなくなった質問（protocol）

Claude の質問（AskUserQuestion）は、gasho-daemon が hook で受け取り、セッションの `permissionRequests` に載せて画面に出します。hook が時間切れで切れたり（timeout は 1 時間）、hook が質問を gasho-daemon に渡せなかったりすると、Claude Code は端末の中の自前の質問の画面で待ちます。そのあいだに画面のカードから答えても届きません（4rtofl/Gasho.Epic#228）。そこで gasho-daemon が、その質問は端末で答えるものになったことを画面へ伝えられるようにしました（4rtofl/Gasho.Hub#102）。

この文書と gasho-hub の実装（`go/internal/relay/client.go` の `unsupported`）と試験（`relay_test.go` の `TestAQuestionThatCanNoLongerBeAnsweredFromGashoIsToldAndItsAnswersAreRefused`）が、gasho-hub の中継の正です。型は Gasho.Daemon の `protocol/schema/protocol.ts` と Gasho.Web の `packages/protocol` に同じ形を足します（`docs/chat.md` の「protocol の置き場と反映の手順」）。

## 型

```ts
/** Why a question can no longer be answered from Gasho: Claude Code asks it in the terminal. */
export type QuestionUnanswerable = "expired" | "undelivered";

export interface PermissionRequestInfo {
  // …今までの項目…
  /**
   * The question can no longer be answered from Gasho, and why: "expired", its hook timed out and Claude Code
   * switched to its own dialog in the terminal; "undelivered", the hook could not pass it to gasho-daemon. Answer it
   * in the terminal. Absent while Gasho can answer it.
   */
  unanswerable?: QuestionUnanswerable;
}

export interface SessionInfo {
  // …今までの項目…
  /**
   * The name of the session's terminal, as `gasho-daemon attach` takes it: sessions started from Gasho only. Absent
   * for the rest, and from a gasho-daemon that does not send it.
   */
  terminal?: string;
}
```

| どこ | フィールド | 意味 |
|---|---|---|
| `PermissionRequestInfo`（gasho-daemon → gasho-hub → ブラウザー） | `unanswerable?: "expired" \| "undelivered"` | その質問は Gasho から答えられない。`"expired"`：hook が時間切れで切れ、Claude Code が端末の自前の画面に切り替えた。`"undelivered"`：hook が質問を gasho-daemon に渡せなかった。Gasho から答えられるあいだは付かない |
| `SessionInfo`（gasho-daemon → gasho-hub → ブラウザー） | `terminal?: string` | `gasho-daemon attach` に渡す、そのセッションの端末の名前。画面が「端末で答える」案内にコマンドを出すのに使う。Gasho から起動したセッションだけに付く |

新しいメッセージの type・知らせ・capabilities は足していません。答えられなくなった質問は、`permissionRequests` から消さずに、印を付けた状態として一覧に残ります。そのため、あとからつないだ画面や読み込み直した画面も、今の一覧（`machine`・`machine.sessions`）から同じカードを出せます。答えられたり取り消されたりした質問は、今までどおり gasho-daemon が一覧から消します。

`answerAsMessage`（hook を持たない質問を transcript から出し、答えを次のメッセージとして送る）で答えを届けられる質問には、gasho-daemon は `unanswerable` を付けません。両方が付いていれば `unanswerable` が勝ちます（gasho-hub は答えを断る）。

## gasho-hub のすること

- `unanswerable` と `terminal` は、ほかの項目と同じく手を加えずに `machine` と `machine.sessions` で流し、hub.db の写しにも残す
- `permission.answer` の相手の要求（`sessionId` と `permissionId` で、gasho-daemon が最後に送った一覧から探す）に `unanswerable` があれば、`decision` が `deny` でも gasho-daemon へ送らずに「この質問は Gasho から答えられなくなりました。ターミナルで答えてください。」で断る（`command.result` の `ok: false` と `error`）。gasho-hub の知らない理由でも、空でない文字列なら断る。断った答えは操作の記録に残さない

## 互換

- 古い gasho-daemon は `unanswerable`・`terminal` を送らないので、質問のやりとりは今までと同じ
- 古い画面（Gasho.Mobile・Gasho.GPUI を含む）は知らない項目を読み飛ばし、カードを今までどおり出す。そこから答えると、gasho-hub が上の文で断るので、黙って届かないことは無い
- 新しい gasho-daemon と古い gasho-hub では、答えが gasho-daemon まで届く。gasho-daemon も `unanswerable` の要求への `permission.answer` を断る（4rtofl/Gasho.Daemon#148）
- `/api/health` の `protocol` は上げていない
