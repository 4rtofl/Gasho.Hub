<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# セッションのタブの固定（protocol）

セッションのタブを右クリック（Gasho.Mobile は長押し）して固定できるようにするため（4rtofl/Gasho.Epic#800、4rtofl/Gasho.Hub#226）、どのセッションを固定したかを gasho-daemon が持ち、セッションの一覧に載せます。gasho-daemon を起動し直しても残り、同じ Gasho を開くすべての画面で同じタブが固定されます。Beta 機能 `session-tab-pin`（[beta-features.md](beta-features.md)）です。

この文書と gasho-hub の実装（`go/internal/relay/check.go`・`client.go`・`daemon.go`）と試験（`check_test.go` の `TestCommands`、`relay_test.go` の `TestPinningASessionIsRelayed`）が、このメッセージの正です。Gasho.Daemon の `protocol/schema/protocol.ts`、Gasho.Web の `packages/protocol`、Gasho.Mobile の `core/protocol` は、これに合わせて同じ形を足します。

## 足したもの

| どこ | フィールド | 意味 |
|---|---|---|
| `SessionInfo`（gasho-daemon → gasho-hub → 画面） | `pinned?: boolean` | タブを固定している。固定していないときは載せない。Beta 機能が有効でない gasho-daemon と、古い gasho-daemon は載せない |
| `capabilities`（gasho-daemon → gasho-hub）と `MachineInfo` | `canPinSessions?: boolean` | `session.pin` を受け付けるか |

## メッセージ

### 画面 → gasho-hub → gasho-daemon

| type | フィールド | 意味 |
|---|---|---|
| `session.pin` | `requestId`・`machine`・`sessionId`・`pinned`（真偽値） | `true` で固定し、`false` で固定を解除する。答えは `command.result`（`{ ok: true }`、または `{ ok: false, error }`）。gasho-daemon は、変えたあとの一覧をすべての画面に送る |

## gasho-hub のすること

- `session.pin` は、`sessionId` が無ければ「セッションの指定が正しくありません。」、`pinned` が真偽値でなければ「固定の指定が正しくありません。」で断る
- `session.pin` は、そのマシンの `canPinSessions` が無ければ、gasho-daemon へ送らずに断る（「この working server の gasho-daemon は古いため、タブを固定できません。gasho-daemon を更新してください。」）。古い gasho-daemon は知らないコマンドに答えないため
- 通した `session.pin` は、ほかのコマンドと同じく操作の記録に残す。記録の文は、セッションの名前（無ければ題）と `[pin]`・`[unpin]`
- `capabilities` の `canPinSessions` は、`true` のときだけ `MachineInfo` へ写す
- `SessionInfo` の `pinned` は、手を加えずに流す。チャネルや On/Off は見ない（Beta 機能が有効かは gasho-daemon が決める）

## gasho-daemon と画面のすること

- gasho-daemon（4rtofl/Gasho.Daemon#238）：固定したセッションの ID を `pinned-sessions.json`（`managed.json` の隣）に、固定した順に残す。Gasho の外で起動したセッションも固定できる。Gasho から起動したセッションが /clear で別の ID になると、固定も新しい ID に移す。`session.remove` で消したセッションの固定は外す。Beta 機能が有効なときだけ、`pinned` を載せ、`session.pin` を受ける（有効でなければ「タブの固定は Beta 機能です。Beta 機能の画面で On にしてください。」で断る）。`canPinSessions` は、Beta 機能にかかわらず言う
- 画面（4rtofl/Gasho.Web#260・4rtofl/Gasho.Mobile#55）：Beta 機能が有効なときだけ、タブのメニューに「タブを固定」「固定を解除」を出し、`pinned` のタブを左端にまとめて、状態の点とエージェントの印だけを出し、×を出さない。固定していないタブのドラッグした順は、今までどおりブラウザーごとに残す
