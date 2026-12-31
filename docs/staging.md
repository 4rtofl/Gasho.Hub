<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 検証ステージで、人が触っているかを返す口（GET /staging/idle）

Epic の PR を CF の検証ステージに上げ、人が触って確かめられるようにするため（4rtofl/Gasho.Epic#614、4rtofl/Gasho.Hub#175）、gasho-hub は、検証ステージのときだけ、人が最後に触った時刻と、エージェントが作業しているセッションの数を返します。受付の Durable Object（Gasho.Epic の `infra/staging/`）が、これを見て枠を休ませるかを決めます。休ませるかの判断は、gasho-hub ではしません。

この文書と gasho-hub の実装（`go/internal/relay/staging.go`・`go/internal/serve/staging.go`）と試験（`go/internal/relay/staging_test.go`・`go/internal/serve/staging_test.go`・`go/internal/serve/webport_test.go`）が正です。

## 有効にする

環境変数 `GASHO_STAGING=1` で有効になります（`1` のほかの値は無効）。検証ステージでは、コンテナの中の gasho-hub・gasho-web・gasho-daemon に `GASHO_STAGING=1` と `GASHO_STAGING_PR=<PR の番号>` を渡します。gasho-hub が読むのは `GASHO_STAGING` だけです。

`GASHO_STAGING` が無いときは、`/staging/idle` は 404 です。

検証ステージでは、gasho-hub は gasho-web のポート（7740）を引き取りません（[install.md](install.md#gasho-web-が使っていたポート7740)）。gasho-hub のあとに gasho-web を 7740 で起動するからです。検証ステージを消すとき（4rtofl/Gasho.Epic#1021）に、この条件（`go/internal/serve/serve.go` の `takeWebPort`）も消せます。

ほかの動きは、`GASHO_STAGING` があっても無くても同じです。

## GET /staging/idle

```ts
interface StagingIdle {
  /** web のクライアントから、人の操作が最後に届いた時刻（RFC 3339、UTC、ミリ秒まで）。gasho-hub が起動してから無ければ null。 */
  lastUserInputAt: string | null;
  /** エージェントがターンを動かしているセッション（status が "busy"）の数。つながっている working server のものだけ。 */
  busySessions: number;
}
```

例：`{"busySessions":1,"lastUserInputAt":"2026-12-11T03:04:05.678Z"}`

- `GET` と `HEAD` だけを受けます（ほかは 405）。答えはキャッシュさせません（`Cache-Control: no-store`）
- 認証は求めません。届くかは、ほかの口と同じく `GASHO_ALLOW_NETS` で決まります。返すのは時刻と数だけです
- 時刻はメモリーにだけ持ちます。gasho-hub が起動し直すと null に戻ります
- 確認に答えるのを待っているセッション（status が "waiting"）は数えません。人を待っているので、人が触らなければ休ませてよいからです

## 人の操作に数えるもの

ブラウザーが送るメッセージのうち、人が画面で何かをしたときに送るものだけを数えます。拒まれたもの（中身が正しくない、working server がオフライン）も、人が送ったので数えます。

- セッションの操作：`session.launch`・`session.input`・`session.cancelInput`・`session.interrupt`・`session.stopTask`・`session.rename`・`session.fork`・`session.handoff`・`session.remove`・`session.resume`・`session.wake`・`session.end`
- 許可への答え：`permission.answer`
- フォルダー・リポジトリ・ファイル：`folder.create`・`repo.clone`・`repo.register`・`repo.unregister`・`file.write`・`worktree.remove`・`worktree.name`・`worktree.place`、見出しの `heading.add`・`heading.rename`・`heading.move`・`heading.remove`
- アカウント・自動処理・更新：`account.login.start`・`account.login.code`・`account.login.cancel`・`account.logout`・`account.default.set`・`account.api.add`・`account.cvp.set`・`automation.set`・`automation.create`・`automation.edit`・`automation.remove`・`automation.run`・`automation.chat`・`daemon.update`・`senju.update`・`hub.update`・`server.channel.set`
- 設定：`beta.set`・`defaultAgent.set`・`homeNotificationKinds.set`・`defaultEffort.set`・`defaultModel.set`・`agentDefault.set`・`orchestration.set`
- 端末：`terminal.open`・`terminal.input`・`terminal.close`・`terminal.end`
- プラグインの管理：`plugin.enable`・`plugin.setting`・`plugin.install`・`plugin.update`・`plugin.remove`

## 数えないもの

画面を開いたままにしているだけで、ページが自分で送るものは数えません。

- 接続の維持：`ping`、`presence`
- 購読と申告：`features`、`transcript.watch`、`push.subscribe`・`push.unsubscribe`
- 見せるものの読み込み：`machine.get`、`transcript.get`、`git.graph.get`、`dir.get`・`file.get`、`usage.get`、`token.days.get`、`plugin.catalog.get`、`latest.check`、一覧の `session.history`・`session.skills`・`automation.runs`・`repo.cloneable`、返答の Issue・PR を読む `github.refs` と文脈から推定する `github.refs.resolve`
- 見せた通知を既読にする：`notification.read`
- 端末の大きさ：`terminal.resize`
- プラグインが自分で送るもの：`plugin.request`、`plugin.shared`
- gasho-daemon からの知らせ（セッションの一覧、会話、通知など）すべて

読むだけの操作（会話をさかのぼる、ファイルを開く）は、ページが開いたときにも自分で送るので、人の操作と区別できず、数えません。読むだけの間が受付の DO の決めた時間（15 分）を超えると、検証ステージは休み、「再開する」で起きます。
