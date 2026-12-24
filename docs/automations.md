<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# GitHub の出来事やセッションが止まったことで起動する自動処理（protocol）

PR にレビューが付いた・CI が終わった・コメントが付いた・決まった時刻になったときに、gasho-daemon がフォルダーで新しいセッションを起動して文を送る「自動処理」を足しました（4rtofl/Gasho.Epic#251、4rtofl/Gasho.Hub#114）。PR にレビューを頼まれたときの出来事 `reviewRequest`（CLI では `--on review-request`）と、セッションを Claude in Chrome つきで起動する `chrome` は、あとから足しました（4rtofl/Gasho.Epic#730）。Gasho が起動した Claude Code のセッションが、質問や確認で止まったときの出来事 `session`（4rtofl/Gasho.Epic#1251、4rtofl/Gasho.Hub#346）も足しました。自動処理は gasho-daemon が持ち、会話から gasho-daemon の CLI（`gasho-daemon automation`）で作ります。画面は、その一覧と起動の記録を見て、止める・再開するだけです。

画面では、自動処理を「Reactions」（1 件ずつを「Reaction」）と呼びます（4rtofl/Gasho.Epic#823、4rtofl/Gasho.Hub#248）。Reaction は名前と任意の絵文字を持ち、Reaction ごとの会話（gasho-daemon が起動する Claude のセッション）で定義します。画面から作る・名前と絵文字を変える・消す・今すぐ動かす・会話を起動し直すメッセージと、起動の記録が足されたことを知らせるメッセージを足しました（下の「Reactions」）。改めたのは画面の言葉だけで、CLI（`gasho-daemon automation`）・スキル・protocol の型とメッセージの名前（`Automation`・`automation.*`）は変えていません。Beta 機能 `reactions` として足しました（今は On/Off が無い。[compatibility.md](compatibility.md)）。gasho-hub は、下のメッセージをいつも中継します（使わない画面は送りません）。

この文書と gasho-hub の実装（`go/internal/relay/automations.go`・`check.go`・`client.go`・`daemon.go`）と試験（`relay_test.go` の `TestTheAutomationsOfAWorkingServerAreListedPausedAndTheirRunsRead`・`TestReactionsAreMadeChangedRemovedRunAndTheirRunsTold`、`check_test.go` の `TestCommands`・`TestEmoji`）が、gasho-hub の中継の正です。型は Gasho.Daemon の `protocol/schema/protocol.ts` にあり、Gasho.Web の `packages/protocol` は同じ形を写します。

## 型

```ts
/** 何で起動するか。repo は GitHub のリポジトリ（"owner/name"）。author はその login のものだけ。body は本文にその文字を含むものだけ（大文字と小文字も区別する）。 */
type AutomationTrigger =
  /** PR にレビューが付いた。state はその判定のものだけ。 */
  | { type: "review"; repo: string; author?: string; state?: "approved" | "changes_requested" | "commented"; body?: string }
  /** PR の head のコミットのチェックが、すべて終わった。conclusion はその結果のものだけ。 */
  | { type: "checks"; repo: string; conclusion?: "success" | "failure" }
  /** Issue か PR の会話にコメントが付いた（レビューの中のコメントは含まない）。on はそちらのものだけ。 */
  | { type: "comment"; repo: string; on?: "issue" | "pr"; author?: string; body?: string }
  /** PR にレビューを頼まれた（頼み直されたときも、別の出来事として）。reviewer は頼まれた人の login のものだけ（チームへの依頼は含まない）。"@me" は解決せずに持ち、gasho-daemon が見回りのたびに gh でログインしている人に解決する。author は PR を立てた人。 */
  | { type: "reviewRequest"; repo: string; reviewer?: string; author?: string }
  /** 毎日 at（"HH:MM"、working server の時刻）に。days があれば、その曜日だけ。 */
  | { type: "schedule"; at: string; days?: ("sun" | "mon" | "tue" | "wed" | "thu" | "fri" | "sat")[] }
  /** gasho-daemon が起動した Claude Code のセッションのうち、フォルダー in（絶対パス）かその下のものが止まった。state はその止まり方のものだけ。body は、質問の文か最後の返答にその文字を含むものだけ。権限の確認で止まったもの、自動処理が起動したセッション、自動処理の会話のセッションは含まない。 */
  | { type: "session"; in: string; state?: AutomationSessionState; body?: string };

/** セッションの止まり方。question は、Gasho から答えられる質問を出して答えを待っている。ended は、ターンを終えた（あとで自分から続けると知らせたもの（SessionInfo.awaiting）は除く）。 */
type AutomationSessionState = "question" | "ended";

/** どこで起動するか：PR のブランチを checkout している worktree（working server に登録したリポジトリのもの。MachineInfo.repos）、session の出来事では止まったセッションのフォルダー。または、決めたフォルダー。 */
type AutomationFolder = { type: "worktree" } | { type: "path"; path: string };

interface Automation {
  id: string;
  /** 1〜80 文字。その working server の中で重ならない。 */
  name: string;
  /** 画面に出す絵文字 1 つ（32 文字まで）。無ければ、画面は名前の頭文字（2 語までの頭の字）を出す。 */
  emoji?: string;
  /** true なら作りかけ（画面の「新しい Reaction」で作り、出来事をまだ決めていない）。trigger・folder・prompt が無く、enabled は false。automation edit で出来事を決めると、無くなって有効になる。 */
  draft?: true;
  /** 作りかけのあいだは無い。 */
  trigger?: AutomationTrigger;
  /** 作りかけのあいだは無い。 */
  folder?: AutomationFolder;
  /** 送る文。{number}・{repo}・{branch}・{url}・{author}・{title} を出来事の値で埋める。session の出来事では {session}（止まったセッションの ID）・{cwd}（そのフォルダー）・{title}（その名前）。▷ で動かしたときは空で埋める。作りかけのあいだは無い。 */
  prompt?: string;
  /** その Reaction の会話のセッション（SessionInfo.automationId がこの id のもの）。automation.create で一緒に作る。無いもの（automation add で作ったもの）と、セッションが無くなったものは、画面が会話を開くときに automation.chat で起動する（そのとき変わる）。セッションが無くなっていても、残っていることがある。 */
  chatSessionId?: string;
  /** false なら止めている。 */
  enabled: boolean;
  /** true なら、セッションを Claude in Chrome つきで起動する（session launch の --chrome と同じ）。無ければ付けない。 */
  chrome?: boolean;
  createdAt: Int;
  /** この時刻より後の出来事だけで起動する。作った・変えた・再開した時刻。 */
  activeSince: Int;
  /** 最後に起動した、または見送った時刻。 */
  lastRunAt?: Int;
  /** 前に GitHub を読めなかった理由。読めたら消える。 */
  error?: string;
}

interface AutomationEvent {
  /** manual は、画面の ▷（automation.run）で今すぐ動かしたもの。 */
  kind: "review" | "checks" | "comment" | "schedule" | "reviewRequest" | "session" | "manual";
  /** レビュー・コメントを付けた時刻、最後のチェックが終わった時刻、決まった時刻、レビューを頼んだ時刻、セッションが止まった時刻、▷ を押した時刻。 */
  at: Int;
  repo?: string;
  /** PR の番号（コメントでは Issue の番号のこともある）。 */
  number?: Int;
  /** PR か Issue の題。止まったセッションでは、その名前。 */
  title?: string;
  /** レビュー・コメント・PR の GitHub のページ。 */
  url?: string;
  /** レビュー・コメントを付けた人。レビューの依頼では PR を立てた人。 */
  author?: string;
  /** レビューの依頼で、頼まれた人。 */
  reviewer?: string;
  /** レビューの判定、チェックの結果、セッションの止まり方（"question"・"ended"）。 */
  state?: string;
  /** PR のブランチ。 */
  branch?: string;
  /** 止まったセッションの ID と、そのフォルダー。 */
  sessionId?: string;
  cwd?: string;
}

/** 起動の記録 1 件。 */
interface AutomationRun {
  id: string;
  automationId: string;
  /** そのときの自動処理の名前。 */
  name: string;
  at: Int;
  event: AutomationEvent;
  /** 起動したフォルダー。 */
  cwd?: string;
  /** 起動したセッション。 */
  sessionId?: string;
  /** 見送った理由：PR のブランチの worktree か、止まったセッションのフォルダーが無い、1 日の上限に当たった、起動に失敗した。 */
  skipped?: "noWorktree" | "dailyLimit" | "launchFailed";
  /** 失敗の中身、worktree が無い理由。 */
  error?: string;
  /** 起動したセッションの、送った文への最後の返答（4000 文字まで。超えた分は「…」で切る）。そのターンを終えたときに gasho-daemon が埋める。返答に文が無いとき、何も起動しなかったときは無い。 */
  summary?: string;
  /** 起動したセッションが送った文へのターンを終えた時刻（summary と一緒に埋める）。その前にセッションが終わったか消されたときは、その時刻（summary は無い）。動いているあいだは無い。 */
  finishedAt?: Int;
}

interface SessionInfo {
  /** Reaction の会話のセッションなら、その Reaction（Automation.id）。画面は、このセッションを Reactions に出し、ホームと worktree の一覧には出さない。休止して戻っても、automation.chat で起動し直しても残る。 */
  automationId?: string;
}

interface MachineInfo {
  /** automation.set・automation.runs に答える gasho-daemon。 */
  canAutomations?: boolean;
  /** automation.create・automation.edit・automation.remove・automation.run・automation.chat に答え、automationRun を送る gasho-daemon。 */
  canReactions?: true;
  /** 自動処理の一覧（作った順）。gasho-daemon が送るまでは無い。 */
  automations?: Automation[];
}

interface CommandResult {
  /** automation.runs：記録。新しい順。 */
  automationRuns?: AutomationRun[];
  /** automation.create：作った Reaction。 */
  automationId?: string;
  /** automation.create・automation.chat：その Reaction の会話のセッション。automation.run：起動したセッション。 */
  sessionId?: string;
}
```

## メッセージ

### gasho-daemon → gasho-hub

- `capabilities` に `canAutomations: true` を足す
- `{ type: "automations", automations: Automation[] }`：つながったときと、一覧が変わるたびに送る（作った・変えた・止めた・消した・起動や見送りをした・GitHub を読めなかった）

gasho-hub は、受けた一覧を `MachineInfo.automations` に入れ、すべての画面に `machine` を送ります。オブジェクトでないものと、`id`（1〜100 文字）の無いものは外し、ほかはそのまま渡します（`repos` と同じ）。hub.db には書かず、gasho-hub を起動し直すと、gasho-daemon がもう一度送るまでは無くなります。gasho-daemon が外れても、一覧は残します。

### 画面 → gasho-hub → gasho-daemon

`machine` を付けて送り、gasho-hub が持ち主の gasho-daemon に中継します。答えは `command.result` です。`canAutomations` の無い gasho-daemon には送らず、「この working server の gasho-daemon は古いため、自動処理を扱えません。gasho-daemon を更新してください。」と答えます。

| type | フィールド | 意味 |
|---|---|---|
| `automation.set` | `id`（1〜100 文字）・`enabled`（真偽） | 止める（`false`）・再開する（`true`）。gasho-daemon は保存して一覧を送り直してから答える。再開すると、`activeSince` がその時刻になり、止めていた間の出来事では起動しない。操作の記録に、自動処理の名前を残す（`[pause] <名前> (<id>)`、`[resume] …`） |
| `automation.runs` | `id`（無ければすべて）・`limit`（1〜500 の整数。無ければ 100） | 起動の記録を新しい順に返す（`automationRuns`）。読むだけなので、操作の記録に残さず、gasho-hub の更新を待つあいだも通す |

gasho-daemon は、知らない `id` を断ります。

### Reactions

画面の Reactions（4rtofl/Gasho.Epic#823）が使うメッセージです。どれも `machine` を付けて送り、gasho-hub が持ち主の gasho-daemon に中継して、`command.result` で答えます。`canReactions` の無い gasho-daemon（古いもの）には送らず、「この working server の gasho-daemon は古いため、Reactions を扱えません。gasho-daemon を更新してください。」と答えます。中身が正しくないものは中継せずに、下の理由で答えます。

| type | フィールド | 意味 |
|---|---|---|
| `automation.create` | `name`（1〜80 文字。空白だけ・制御文字は断る）・`emoji?`（絵文字 1 つ） | 作りかけの Reaction（`draft: true`）と、その会話のセッションを作る。セッションを起動できなければ、何も作らない。答えは `automationId` と `sessionId`。操作の記録は `[create] <名前> [emoji: <絵文字>]` |
| `automation.edit` | `id`・`name?`・`emoji?`（絵文字 1 つ。`null` で外す） | 名前と絵文字を変える。無いものは変えない。出来事などの定義は変わらない。操作の記録は `[edit] <今の名前> (<id>) [name: <新しい名前>] [emoji: <絵文字>\|none]` |
| `automation.remove` | `id` | Reaction を消し、会話のセッションを終了して Gasho から外す。起動の記録は残る。操作の記録は `[remove] <名前> (<id>)` |
| `automation.run` | `id` | 今すぐ動かす（止めているものも）。出来事は `manual`（`at` だけ）で、送る文の `{number}` などは空で埋め、1 日の上限に数える。作りかけのものと、フォルダーが PR のブランチの worktree か、止まったセッションのフォルダーのものは断る。答えは起動したセッションの `sessionId`。起動しなかったときは記録に見送り（`skipped`）を残し、`ok: false` と理由で答える。操作の記録は `[run] <名前> (<id>)` |
| `automation.chat` | `id` | その Reaction の会話のセッションを答える（`sessionId`）。無ければ（`gasho-daemon automation add` で作ったもの）起動し、無くなっていれば（gasho-daemon・working server の起動し直し）続きから起動し直して `chatSessionId` を変える。gasho-daemon は、これを受けずに会話のセッションを起動しない。操作の記録は `[chat] <名前> (<id>)` |

- `id` は `automation.set` と同じく 1〜100 文字。正しくなければ「自動処理の指定が正しくありません。」
- `name` が正しくなければ「名前は 1〜80 文字で入れてください。」。名前が working server の中で重なるかは、gasho-daemon が見る
- `emoji` は、文字列で 1〜32 文字（UTF-16）、空白と制御文字を含まず、1 つの絵文字のまとまり（国旗の 2 文字、キーキャップ、または ZWJ でつないだ絵文字。それぞれに異体字セレクター・肌の色・タグが付いてよい。もとの字は ©・®・‼・⁉・U+2100〜U+2BFF・〰・〽・㊗・㊙・U+1F000〜U+1FAFF のもの。ゼロ幅の空白などの見えない字は断る）であること。正しくなければ「絵文字の指定が正しくありません。」。`automation.create` では `null` も `""` も断る（絵文字なしは、`emoji` を付けない）。`automation.edit` では `null` で外し、`""` は断る
- `automation.create`・`automation.run`・`automation.chat` はセッションを起動するので、答えを 45 秒（`session.launch` と同じ）、`automation.remove` はセッションを終了するので 30 秒（`session.remove` と同じ）、`automation.edit` は 15 秒待つ
- どれも人の操作で、gasho-hub の更新を待つあいだは断る（[staging.md](staging.md) の人の操作にも数える）

#### gasho-daemon → gasho-hub → 画面

- `capabilities` に `canReactions: true` を足す。gasho-hub は `MachineInfo.canReactions` として画面に渡す
- `{ type: "automationRun", run: AutomationRun }`：起動の記録を足したとき（起動・見送り）と、あとから `summary`・`finishedAt` を埋めたときに送る。gasho-hub は記録を持たず、すべての画面に `{ type: "automationRun", machine: <working server の ID>, run }` を送る（`machine.memory` と同じ）。オブジェクトでないもの、`id` と `automationId`（どちらも 1〜100 文字）の無いものは送らない。`summary` が 4000 文字を超えていたら、4000 文字で切る。ほかはそのまま渡す。Beta 機能のフラグは見ない
- 今の `automations`・`sessions`・`automation.runs` の答えは、今までどおり中身を変えずに渡すので、`emoji`・`draft`・`chatSessionId`・`automationId`・`summary`・`finishedAt` もそのまま届く

## gasho-daemon の動き

- 自動処理は state のフォルダーの `automations.json` に、起動の記録は `automation-runs.json`（新しい 500 件）に、処理した出来事とリポジトリごとの読んだ時刻は `automation-events.json` に持つ
- GitHub は、1 分おきに、自動処理のあるリポジトリごとに `gh api graphql` で読む。読むのは、前に読んだ時刻（無ければ自動処理を作った時刻）の 5 分前から後に更新された Issue と PR（レビュー・コメント）と、開いている PR の head のコミットのチェック。決まった時刻は、同じ 1 分おきに見る
- 同じ出来事では、自動処理ごとに 1 度だけ起動する。起動する前に、処理したことを保存する。gasho-daemon を起動し直しても、同じ出来事では起動しない
- gasho-daemon が止まっていた間の出来事は、次に読んだときに処理する。決まった時刻は、過ぎた分のうち最後の 1 回だけ起動する
- フォルダーが worktree のときは、登録したリポジトリ（`MachineInfo.repos`）のうち GitHub のリポジトリが同じものの worktree から、PR のブランチを checkout しているものを探す。無ければ worktree を作らずに見送り（`noWorktree`）、記録に残す。fork の PR も見送る
- 1 日（working server の時刻の 0 時から）に起動するセッションは、すべての自動処理で 20 まで。超えた出来事は見送り（`dailyLimit`）、記録に残す
- 起動したセッションの名前は `<自動処理の名前> #<番号>`（番号の無い出来事では自動処理の名前）。文は `gasho-daemon session launch` と同じく、セッションが入力を受けられるようになってから送る
- レビューの依頼（`reviewRequest`）は、ほかの PR の出来事と同じ 1 分おきの見回りで、PR にレビューを頼んだ出来事を読む。同じ人に頼み直したものは、別の出来事として数え、もう一度起動する。チームへの依頼では起動しない。`{author}` は PR を立てた人で埋める
- セッションが止まった出来事（`session`）は、GitHub の見回りとは別に、1 分おきに見る。`question` は、画面が答えを待つものとして出している質問から、`ended` は、ターンを終えたときの hook（Stop）から知る
  - 起動するのは、質問ごと・ターンごとに 1 度だけ。次の質問か次のターンで止まると、もう一度起動する。Stop の hook で Claude が続けたターンは、続きを終えるまで起動せず、1 つのターンとして数える
  - 起動の直前にもう一度確かめ、利用者が答えていたか、次のターンが始まっていたら起動しない（記録も残さない）
  - 起動しないもの：権限の確認と計画の承認、`gasho-daemon session wait` で後で続けると知らせて終えたターン、自動処理が起動したセッション、自動処理の会話のセッション、Gasho が起動していないセッション、Claude Code でないセッション
  - フォルダーが `{ type: "worktree" }` なら、止まったセッションのフォルダーで起動する。無くなっていれば見送り（`noWorktree`）、記録に残す
  - `automation-events.json` には、止まったセッションの ID・時刻・合う自動処理の ID と、質問の文を持つ。最後の返答の文は残さない
- `chrome` の付いた自動処理は、セッションを Claude in Chrome つきで起動する（`gasho-daemon session launch`・`session fork` の `--chrome` と同じ）。付いていないものは、今までどおり Chrome を付けない

## CLI

自動処理は、会話から `gasho-daemon automation` で作ります。レビューの依頼の出来事は `--on review-request` で、条件は次のとおりです。置き換え・`--worktree`・`--cwd` は、ほかの PR の出来事と同じに使えます。

| オプション | 意味 |
|---|---|
| `--reviewer LOGIN` | 頼まれた人。`@me` は `gh` でログインしている人（見回りのたびに解決する）。無ければ、だれへの依頼でも |
| `--author LOGIN` | PR を立てた人（bot の PR だけに絞るときなど）。無ければ、だれの PR でも |
| `--chrome` | セッションを Claude in Chrome つきで起動する。どの出来事の自動処理にも付けられ、`edit` で付け外しできる（`--chrome=false` で外す） |

```sh
gasho-daemon automation add --name epic-review --on review-request --repo 4rtofl/Gasho.Epic \
  --reviewer @me --cwd ~/repos/Gasho.Epic --chrome --prompt '/epic-review {number}'
```

セッションが止まった出来事は `--on session` で、条件は次のとおりです。`--repo` は付けられません。`--worktree` は、止まったセッションのフォルダーで起動します。

| オプション | 意味 |
|---|---|
| `--in DIR` | 必須。このフォルダーか、その下で動いているセッションだけ |
| `--state question\|ended` | その止まり方のものだけ。無ければ、どちらでも |
| `--body TEXT` | 質問の文か最後の返答に、この文字を含むものだけ |

```sh
gasho-daemon automation add --name answer --on session --state question --in ~/repos/Gasho.Epic --worktree \
  --prompt 'セッション {session} の質問を読み、答えを決めて送って'
```

起動したセッションは、`gasho-daemon session answer <名前|ID>` で質問の `id`・問い・選択肢を JSON で読み、`--answer` を問いの順に 1 つずつ付けて答えます（選択肢の `label` と同じ文なら、その選択肢。違えば、その文）。`--id <質問の id>` を付けると、別の質問へ変わっていたときは答えずにエラーになります。権限の確認と計画の承認には答えず、エラーになります。どちらも working server の中（control socket）で済み、gasho-hub は通りません。

## 古い gasho-daemon・アプリと組んだとき

出来事 `session` を足した前と後の版が混ざっても、gasho-hub は中身を見ずに中継するので、gasho-hub の版は問いません。

- gasho-daemon が古いと、`gasho-daemon automation add --on session` と `gasho-daemon session answer` はエラーになります。画面には何も変わりません
- `session` の自動処理を作ったあとで gasho-daemon を前の版に戻すと、その自動処理は読めずに一覧から外れ、次に保存したときに `automations.json` からも消えます。`session` の出来事の記録があると、`automation-runs.json` も読めず、記録は空から始まります。ほかの自動処理は残ります
- 出来事 `session` を知らないアプリでも、一覧と記録は読め、止める・再開する・消すも使えます。Gasho.GPUI（古い版と、Gasho Canary でない Gasho）は、きっかけを「この版の Gasho では読めないきっかけ」と出し、起動の記録には `session` とセッションの名前・止まり方をそのまま出します。Gasho.Web はきっかけの文を出さず、起動の記録にはセッションの名前だけを出します
