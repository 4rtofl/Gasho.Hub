<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# Senju（protocol）

Gasho.Senju（gasho-senju）は、デスクトップのある機械に常駐し、Gasho サーバーにつないで、その機械の画面を撮り、入力を送ります。セッションの画面の道具の命令は、gasho-daemon → Gasho サーバー → gasho-senju と進み、答えが同じ道を戻ります（4rtofl/Gasho.Epic#782、4rtofl/Gasho.Hub#246）。Beta 機能 `senju` として足しましたが、4rtofl/Gasho.Hub#333 で Beta 機能の On/Off をやめたので、Gasho サーバーはいつも Senju を受けます（下の「Senju を受けるか」）。

型の正本は Gasho.Daemon の `protocol/schema/protocol.ts` の Senju の節（`// ---- Senju:` から）です。この文書と gasho-hub の実装（`go/internal/relay/senju.go`・`go/internal/store/senju.go`）と試験（`go/internal/relay/senju_test.go`）が、Gasho サーバーの中継の正です。gasho-senju と gasho-daemon は、ここに書いた道・close のコード・時間・記録を持つ間に合わせて作ります。

## 端末の種類

- `DeviceKind` に `senju` があります。gasho-senju は、working server と同じように、登録のコードで `POST /api/pair` に `{"code", "kind": "senju", "name"}` を送り、答えの `token` を受け取ります
- 端末の一覧（`GET /api/devices`）に `kind: "senju"` で出ます。外すのも名前を変えるのも、ほかの端末と同じです。外すと、つながっている gasho-senju を 4001 で閉じ、その端末の設定と許可の記録を消します

## 口

- 道は `/ws/senju` です。`/ws/daemon` と同じく、Origin は見ません
- gasho-senju は、つないだらまず `hello {deviceId, token, senjuVersion, platform, host?}` を送ります。Gasho サーバーは `welcome` で答えます。gasho-senju は、続けて `status` を送ります
- `status {stopped, needsHuman?, screens, commands?, update?, canReadLogs?}` は、`welcome` のあとと、状態が変わるたびに送ります。`status` を受けるまでは、命令を `offline` で断ります。`update` は、Gasho からの更新を知る gasho-senju が付けます（下の「Gasho から更新する」）。`canReadLogs` は、実行ログを頼まれたら返す gasho-senju が `true` で付けます（[logs.md](logs.md#画面から読む)）
- Gasho サーバーは、Senju の一覧を、アプリには `snapshot` の `senju` と `{type: "senju", devices}` で、gasho-daemon には `HubToDaemon` の `{type: "senju", devices}` で送ります。どれかの Senju が変わるたびに送り直します（同じ中身は送り直しません）。`SenjuInfo` の `update`・`canReadLogs` と `host`（動いているマシン。[compatibility.md](compatibility.md#マシンの印と-os-の種類)）はアプリにだけ送り、gasho-daemon に送る `devices` には付けません。この 3 つだけが変わったときは、gasho-daemon には送り直しません

### close のコード

| コード | いつ | gasho-senju がすること |
|---|---|---|
| 4001 | `hello` の端末か token が違う。`hello` の前にほかのメッセージを送った。1 つの接続で、前と違う端末の `hello` を送った（同じ端末の `hello` は、もう一度送ってよい）。端末を外された | 登録し直すまでつながない |
| 4002 | 同じ端末の別の接続に置き換えられた | つなぎ直さない（新しい接続が続く） |
| 4003 | 今の Gasho サーバーは送らない。4rtofl/Gasho.Hub#333 の前の Gasho サーバーが、Beta 機能 `senju` が有効でないときに送った | 長めに間を空けて、つなぎ直す |

## 中継

1. gasho-daemon が `DaemonToHub` の `screen.request {requestId, sessionId, device, command, permissionId?}` を送る
2. Gasho サーバーが、次の順に確かめる。通らなければ、`HubToDaemon` の `screen.result {requestId, result: {refused: {kind, reason}}}` で答え、gasho-senju には送らない
   1. 命令の種類が `ScreenAction` のどれでもない → `unsupported`
   2. 端末が登録されていない、つながっていない、`status` をまだ受けていない → `offline`
   3. 止めるスイッチが入っている（`stopped`）→ `stopped`
   4. 人の操作を待っている（`needsHuman`）→ `needsHuman`
   5. 端末の設定が `off` → `policy`
   6. 端末ができる命令（`commands`）に無い → `unsupported`
   7. 欄が読めない（値が違う、要る欄が無い）→ `unsupported`
   8. 許可が無い（下の「許可の記録と確かめ」）→ `notAllowed` または `held`
3. 通ったら、`HubToSenju` の `screen.request {requestId, session: {machine, sessionId, name?}, command}` にして、gasho-senju に送る。`requestId` は Gasho サーバーが新しく振る
4. gasho-senju の `screen.result {requestId, result}` を、頼んだ gasho-daemon に `screen.result`（gasho-daemon の `requestId`）で返す
5. 30 秒のあいだ答えが無いときは `failed` で答える。答えを待つあいだに Senju が切れたら `offline`、止まったら `stopped` で答える

`screenshot`・`zoom` は「見る」（`view`）、ほかの命令は「操作する」（`operate`）の段が要ります。

### 送る欄

gasho-daemon と gasho-senju は、知らない欄の付いたメッセージを落とします。そこで Gasho サーバーは、相手が知る欄だけを送ります。

- gasho-senju には、命令の欄のうち、`hello` の `senjuVersion` が知るものだけを送ります。欄ごとに、それを知る最初の版を `go/internal/relay/senju.go` の `screenCommandFields`・`screenSessionFields` に書きます。今はすべての欄が `0.0.0` からです。後で欄を足すときは、足した版をそこに書きます。gasho-daemon が送った、型に無い欄は落とします
- gasho-daemon に返す `screen.result` の `result` は、型にある欄だけにします：`image`（`mime`・`data`・`width`・`height`・`screen`）、`text`、`refused`（`kind`・`reason`）。`refused.kind` が型に無いときは `failed` にします

## 端末の設定

- `SenjuPolicy`（`off`・`ask`・`view`・`operate`）を、端末ごとに hub.db の `senju_policies` に置きます。既定は `ask` です
- アプリは `senju.policy.set {requestId, device, policy}` で変えます。Gasho サーバーは hub.db に残し、すべてのアプリと gasho-daemon に `senju` を送り直してから、`server.result` で答えます
- `off` にすると、その端末の許可の記録を消します

```sql
CREATE TABLE senju_policies (device_id TEXT PRIMARY KEY, policy TEXT NOT NULL);
```

migration `2026_12_15_120000_senju_policies`（schema 12）が足します。足すだけの変更です。

## Gasho から更新する

アプリから、Senju の gasho-senju を新しいバージョンに更新できます（4rtofl/Gasho.Epic#1979、4rtofl/Gasho.Hub#438）。Gasho サーバーは、最新のバージョンを調べ、アプリの命令を gasho-senju に渡し、進み具合をアプリに伝えます。落として確かめて置き換えるのは gasho-senju です。落とす先は gasho-senju が自分で決め、Gasho サーバーは URL を渡しません。

### 最新のバージョン

- gasho-senju の最新のバージョンを、gasho-daemon・Gasho サーバーのものと同じ間隔（30 分ごと）と、同じ「今すぐ調べる」（`latest.check`）で調べ、`LatestVersions` の `senju` に入れます（`snapshot` の `latest` と `{type: "latest", latest}`）
- 読むのは、`GASHO_SENJU_RELEASES`（既定 `https://gasho.4rtofl.org/senju`）の `latest.json` です
- 読めないとき（まだ公開されていない、エラー）は、前に読めた値を残し、一度も読めていなければ `senju` を付けません。`daemon`・`hub` と、その理由（`error`・`hubError`）は変わりません。`senju` の読めない理由は送りません
- `GASHO_LATEST_CHECK=off` のときは、ほかと同じく読みません（`latest` そのものを送りません）

### 進み具合（`SenjuInfo.update`）

- gasho-senju は、`status` に `update {canUpdate, reason?, progress?: {version, step, at}, failed?: {version, error, at}, rolledBack?: {from, to, error?, at}}` を付けます（`step` は `install`・`restart`）。Gasho サーバーは、それを覚え、`SenjuInfo.update` としてアプリに送ります。型にある欄だけにし、形の合わない欄（バージョンでない `version`、知らない `step` など）は落とします
- `update` を付けない `status` を送る gasho-senju（更新を知らない版）の `SenjuInfo` には、`update` を付けません。アプリは、`update` があり `canUpdate` が true の Senju にだけ、更新の操作を出します
- 覚えた `update` は、gasho-senju が切れても残し（動かし直すあいだも、最後の進み具合が見える）、つなぎ直した（`hello`）ときに消します。新しい `status` の `update` が、その代わりになります。新しいバージョンは、`hello` の `senjuVersion`（`SenjuInfo.version`）で分かります
- gasho-daemon に送る `senju` の `devices` には付けません（gasho-daemon は、知らない欄のあるメッセージを落とすため）

### 命令（`senju.update`）

1. アプリが `senju.update {requestId, device, version}` を送る。送れるのは、`senju.policy.set` と同じく、登録したアプリの接続（`/ws/client`）だけです。gasho-daemon や gasho-senju の接続から来たものは読み飛ばします
2. Gasho サーバーが、次の順に確かめる。通らなければ、gasho-senju には送らず、`server.result {requestId, result: {ok: false, error}}` で理由を返す
   1. 端末が Senju として登録されていない
   2. つながっていない、`status` をまだ受けていない
   3. `status` に `update` を付けていない（更新を知らない gasho-senju。知らない種類のメッセージには答えないので、送らない）
   4. `canUpdate` が false（理由は、gasho-senju の `reason`。無ければ Gasho サーバーの文）
   5. `version` が `x.y.z` の形でない
   6. その Senju に送った `update` の答えを、まだ待っている
3. 通ったら、`HubToSenju` の `update {requestId, version}` を gasho-senju に送る。`requestId` は Gasho サーバーが新しく振る
4. gasho-senju の `update.result {requestId, ok, error?}` を、頼んだアプリに `server.result`（アプリの `requestId`）で返す。`ok` が true は、更新を始めたという意味です。そのあとの進み具合は `SenjuInfo.update` で、終わりは、つなぎ直した gasho-senju の `version` で分かります
5. 答えの前に gasho-senju が切れた（別の接続に置き換わった、登録を外されたときも）ら、頼んだアプリに、そのことを `ok: false` で返します。60 秒のあいだ答えが無いときも、`ok: false` で返します。アプリを待たせたままにしません

今より古いバージョンかどうかは、gasho-senju が確かめて断ります。どの版から更新を知るかは、バージョンの表ではなく、`status` に `update` があるかで見分けます。

## 画面の操作の問い

gasho-daemon は、画面の道具を使う前の問いを、セッションの `permissionRequests` に `screen` を付けて送ります。Gasho サーバーは、`screen` のある問いを、自分の持つ情報で組み立ててから画面に配ります（4rtofl/Gasho.Hub#352）。`sessions` で全体を受けたときも、`sessions.changed` で変わった分だけを受けたときも同じです。

- 問いから読むのは、`id`・`at` と、`screen` の `device`・`level` だけです。ほかの欄は、次の値にします。ここに無い欄（`questions`・`plan`・`unanswerable`・`answerAsMessage` や、あとから足した欄）は入りません
  - `toolName`：「Gasho の画面の道具」。`input`：空の文字列
  - `summary`：「<端末>の画面を見る」か「<端末>の画面を操作する」。`always`：「このセッションのあいだ、画面を見る」か「このセッションのあいだ、画面を操作する」
  - `screen.deviceName`：端末の登録の名前
  - `screen.holder`：操作する問いで、ほかのセッションがいまの操作の持ち主（`SenjuInfo.operator`）のときだけ付けます。そのとき、`summary` の終わりに「（いまは「<セッション>」が操作できます）」、`always` の終わりに「（ほかのセッションから移す）」を足します
- `device` が登録に無い問い、`level` が `view`・`operate` のどちらでもない問い、`id` が文字列でない問いは、配りません
- 文は、gasho-daemon（`daemon/src/senju.rs`）の書く文と同じです。変えるときは、両方を変えます
- 同じ一覧からは、いつも同じ問いを作ります。操作の持ち主か端末の名前が変わったときは、その working server の一覧を次に受けたときに書き直します
- `screen` の無い問い（質問・計画・権限の確認）は、届いたまま配ります

同じ `sessionId` のセッションと、1 つのセッションの中の同じ `id` の問いは、`screen` の有る無しによらず、最初の 1 つだけを配ります。セッションが違えば、同じ `id` でも別の問いです（Codex の問いの `id` は、サーバーごとに数えるため）。

## 許可の記録と確かめ

Gasho サーバーは、gasho-daemon の言う許可（`SessionInfo.screenGrants`）を根拠にしません。daemon の資格を盗まれても、画面を操作されないようにするためです。Gasho サーバーは、自分が中継した人の操作だけから記録し、それと端末の設定で確かめます。

- 通すもの
  - 端末の設定が `operate`：すべて。`view`：見る命令
  - セッションの記録がその段を含む（`operate` は `view` を含む）
  - `permissionId` が、人が allow と答えた問いで、そのセッション・その端末・その段を含む。1 回使うと消す
- 記録するもの（アプリからの命令を gasho-daemon に中継するとき）
  - `screen` のある問いへの `permission.answer`。Gasho サーバーは、画面に配った問い（上の「画面の操作の問い」）の `screen`（端末と段）を記録する
    - 問いの `id` ごとに、その gasho-daemon の接続で最初に配ったときの端末と段を覚える。`screen` が無かったことも覚える。そのあとで一度でも変わった問いと、まだその接続で配っていない問いには、答えても記録しない。gasho-daemon は、命令が `notAllowed` で断られると、新しい `id` で聞き直す
    - 覚えるのは 1 つの接続で 1,000 件まで。超えるときは、いまの一覧に無い問いから忘れる
    - `allow`：その問いの id で 1 回だけ。`screen.holder` があるとき（allow を出さない問い）は記録しない
    - `always`：そのセッションのあいだ、その段
    - `deny`：記録しない（まだ使っていない allow があれば消す）
  - `screen.grant {sessionId, device, level}`：`always` と同じ
  - `screen.revoke {sessionId, device}`：そのセッションのその端末の記録と、使っていない allow を消す
- 操作の許可は、1 つの端末につき 1 つのセッションだけが持ちます（`SenjuInfo.operator`）
  - `operate` の `always` か `screen.grant` で、ほかのセッションから移します。前のセッションの記録は `view` に下げます。移ったら `senju` を送り直します
  - ほかのセッションが operator のとき、allow（1 回）の `operate` の命令は `held` で断ります
- 記録を消すとき
  - Senju が止まった（`status` の `stopped` が true になった）：その端末の記録をすべて消す。切れただけでは消さない
  - 端末の設定を `off` にした、端末を外した：その端末の記録をすべて消す
  - セッションが終わった（gasho-daemon の `sessions` から消えた）：そのセッションの記録を消す
  - gasho-daemon の接続が切れた、`hello` でつなぎ直した：その working server の記録をすべて消す。記録は、その接続が続くあいだだけ持ちます。gasho-daemon は、つなぎ直したあと `notAllowed` を受けたら、自分の許可を消して人に聞き直します
  - gasho-daemon が、Senju を扱えると言わなくなった（下の「Senju を受けるか」）：その working server の記録をすべて消す
- 記録は hub.db に置かず、メモリーだけに置きます。Gasho サーバーが起動し直すと消えます

アプリからの `screen.grant`・`screen.revoke` は、`senju` を送った gasho-daemon（下の「Senju を受けるか」）にだけ中継します。ほかの gasho-daemon には中継せず、理由を `command.result` で返します。登録されていない端末も断ります。どちらも操作の記録（`Gasho:screen.grant`・`Gasho:screen.revoke`）に残します。

問いへの答えで許可を記録したときは、操作の記録（`Gasho:permission.answer`）の `summary` を、`[allow] 画面の許可 <端末>の画面を操作する` の形にします（`always` は `[always]`、見る段は「見る」）。許可を記録しなかった答えには、「画面の許可」と書きません。

## Senju を受けるか

4rtofl/Gasho.Hub#333 から、Gasho サーバーはいつも Senju を受けます（Senju の接続、アプリへの `snapshot` の `senju` と `senju`、`senju.policy.set`・`senju.update`）。アプリは、`snapshot` に `senju` があるかで、Gasho サーバーが Senju を扱えるかを決めます（前の Gasho サーバーは、Beta 機能 `senju` が有効なときだけ入れた）。

- gasho-daemon に `senju` を送るのは、`capabilities` で Senju を扱えると言った gasho-daemon だけです。言うのは `canSenju: true`（4rtofl/Gasho.Daemon#343 から）か、それより前の gasho-daemon では `betaFeatures` の `senju` です（[compatibility.md](compatibility.md)）。`canSenju` は `MachineInfo` にも写すので、アプリは working server ごとに Senju を使えるかを読めます
- `screen.request` の中継と、`screen.grant`・`screen.revoke`・`permission.answer` の記録も、`senju` を送った gasho-daemon に限ります。ほかの gasho-daemon の `screen.request` は読み飛ばします
- `capabilities` を言い直して、どちらも言わなくなったら、`senju` を送るのをやめ、その working server の記録を消します
