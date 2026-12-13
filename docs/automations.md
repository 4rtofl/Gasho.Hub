# GitHub の出来事で起動する自動処理（protocol）

PR にレビューが付いた・CI が終わった・コメントが付いた・決まった時刻になったときに、gasho-daemon がフォルダーで新しいセッションを起動して文を送る「自動処理」を足しました（4rtofl/Gasho.Epic#251、4rtofl/Gasho.Hub#114）。PR にレビューを頼まれたときの出来事 `reviewRequest`（CLI では `--on review-request`）と、セッションを Claude in Chrome つきで起動する `chrome` は、あとから足しました（4rtofl/Gasho.Epic#730）。自動処理は gasho-daemon が持ち、会話から gasho-daemon の CLI（`gasho-daemon automation`）で作ります。画面は、その一覧と起動の記録を見て、止める・再開するだけです。

どれも Beta 機能 `github-automations`（[beta-features.md](beta-features.md)）のもので、gasho-daemon は、その機能が有効なときだけ GitHub を読んで起動し、一覧を送り、止める・再開と記録の要求に答えます。出来事 `reviewRequest` の自動処理は、さらに Beta 機能 `review-request-automations` も有効なときだけ起動します。有効でないあいだは起動せず、gasho-daemon の `automation.list` の答えの `reviewRequestActive`（`false`）と `gasho-daemon automation list` に、そうと出ます（一覧には残り、画面にも送ります）。

この文書と gasho-hub の実装（`go/internal/relay/automations.go`・`check.go`・`client.go`・`daemon.go`）と試験（`relay_test.go` の `TestTheAutomationsOfAWorkingServerAreListedPausedAndTheirRunsRead`、`check_test.go` の `TestCommands`）が、gasho-hub の中継の正です。型は Gasho.Daemon の `protocol/schema/protocol.ts` にあり、Gasho.Web の `packages/protocol` は同じ形を写します。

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
  /** PR にレビューを頼まれた（頼み直されたときも、別の出来事として）。reviewer は頼まれた人の login のものだけ（チームへの依頼は含まない）。"@me" は解決せずに持ち、gasho-daemon が見回りのたびに gh でログインしている人に解決する。author は PR を立てた人。Beta 機能 review-request-automations が有効なときだけ起動する。 */
  | { type: "reviewRequest"; repo: string; reviewer?: string; author?: string }
  /** 毎日 at（"HH:MM"、working server の時刻）に。days があれば、その曜日だけ。 */
  | { type: "schedule"; at: string; days?: ("sun" | "mon" | "tue" | "wed" | "thu" | "fri" | "sat")[] };

/** どこで起動するか：PR のブランチを checkout している worktree（working server に登録したリポジトリのもの。MachineInfo.repos）か、決めたフォルダー。 */
type AutomationFolder = { type: "worktree" } | { type: "path"; path: string };

interface Automation {
  id: string;
  /** 1〜80 文字。その working server の中で重ならない。 */
  name: string;
  trigger: AutomationTrigger;
  folder: AutomationFolder;
  /** 送る文。{number}・{repo}・{branch}・{url}・{author}・{title} を出来事の値で埋める。 */
  prompt: string;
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
  kind: "review" | "checks" | "comment" | "schedule" | "reviewRequest";
  /** レビュー・コメントを付けた時刻、最後のチェックが終わった時刻、決まった時刻、レビューを頼んだ時刻。 */
  at: Int;
  repo?: string;
  /** PR の番号（コメントでは Issue の番号のこともある）。 */
  number?: Int;
  title?: string;
  /** レビュー・コメント・PR の GitHub のページ。 */
  url?: string;
  /** レビュー・コメントを付けた人。レビューの依頼では PR を立てた人。 */
  author?: string;
  /** レビューの依頼で、頼まれた人。 */
  reviewer?: string;
  /** レビューの判定か、チェックの結果。 */
  state?: string;
  /** PR のブランチ。 */
  branch?: string;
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
  /** 見送った理由：PR のブランチの worktree が無い、1 日の上限に当たった、起動に失敗した。 */
  skipped?: "noWorktree" | "dailyLimit" | "launchFailed";
  /** 失敗の中身、worktree が無い理由。 */
  error?: string;
}

interface MachineInfo {
  /** automation.set・automation.runs に答える gasho-daemon。 */
  canAutomations?: boolean;
  /** 自動処理の一覧（作った順）。gasho-daemon が送るまでは無い。 */
  automations?: Automation[];
}

interface CommandResult {
  /** automation.runs：記録。新しい順。 */
  automationRuns?: AutomationRun[];
}
```

## メッセージ

### gasho-daemon → gasho-hub

- `capabilities` に `canAutomations: true` を足す
- `{ type: "automations", automations: Automation[] }`：Beta 機能が有効になったとき（つながり直して有効と知らされたときも）と、有効なあいだに一覧が変わるたびに送る（作った・変えた・止めた・消した・起動や見送りをした・GitHub を読めなかった）

gasho-hub は、受けた一覧を `MachineInfo.automations` に入れ、すべての画面に `machine` を送ります。オブジェクトでないものと、`id`（1〜100 文字）の無いものは外し、ほかはそのまま渡します（`repos` と同じ）。hub.db には書かず、gasho-hub を起動し直すと、gasho-daemon がもう一度送るまでは無くなります。gasho-daemon が外れても、一覧は残します。

### 画面 → gasho-hub → gasho-daemon

`machine` を付けて送り、gasho-hub が持ち主の gasho-daemon に中継します。答えは `command.result` です。`canAutomations` の無い gasho-daemon には送らず、「この working server の gasho-daemon は古いため、自動処理を扱えません。gasho-daemon を更新してください。」と答えます。

| type | フィールド | 意味 |
|---|---|---|
| `automation.set` | `id`（1〜100 文字）・`enabled`（真偽） | 止める（`false`）・再開する（`true`）。gasho-daemon は保存して一覧を送り直してから答える。再開すると、`activeSince` がその時刻になり、止めていた間の出来事では起動しない。操作の記録に、自動処理の名前を残す（`[pause] <名前> (<id>)`、`[resume] …`） |
| `automation.runs` | `id`（無ければすべて）・`limit`（1〜500 の整数。無ければ 100） | 起動の記録を新しい順に返す（`automationRuns`）。読むだけなので、操作の記録に残さず、gasho-hub の更新を待つあいだも通す |

gasho-daemon は、Beta 機能が有効でないときは、どちらも「自動処理は、Beta 機能「GitHub の出来事で起動する自動処理」が有効なときだけ使えます。」で断ります。知らない `id` も断ります。

## gasho-daemon の動き

- 自動処理は state のフォルダーの `automations.json` に、起動の記録は `automation-runs.json`（新しい 500 件）に、処理した出来事とリポジトリごとの読んだ時刻は `automation-events.json` に持つ
- GitHub は、Beta 機能が有効なあいだ、1 分おきに、自動処理のあるリポジトリごとに `gh api graphql` で読む。読むのは、前に読んだ時刻（無ければ自動処理を作った時刻）の 5 分前から後に更新された Issue と PR（レビュー・コメント）と、開いている PR の head のコミットのチェック。決まった時刻は、同じ 1 分おきに見る
- 同じ出来事では、自動処理ごとに 1 度だけ起動する。起動する前に、処理したことを保存する。gasho-daemon を起動し直しても、同じ出来事では起動しない
- gasho-daemon が止まっていた間（Beta 機能が有効でなかった間も）の出来事は、次に読んだときに処理する。決まった時刻は、過ぎた分のうち最後の 1 回だけ起動する
- フォルダーが worktree のときは、登録したリポジトリ（`MachineInfo.repos`）のうち GitHub のリポジトリが同じものの worktree から、PR のブランチを checkout しているものを探す。無ければ worktree を作らずに見送り（`noWorktree`）、記録に残す。fork の PR も見送る
- 1 日（working server の時刻の 0 時から）に起動するセッションは、すべての自動処理で 20 まで。超えた出来事は見送り（`dailyLimit`）、記録に残す
- 起動したセッションの名前は `<自動処理の名前> #<番号>`（番号の無い出来事では自動処理の名前）。文は `gasho-daemon session launch` と同じく、セッションが入力を受けられるようになってから送る
- レビューの依頼（`reviewRequest`）は、ほかの PR の出来事と同じ 1 分おきの見回りで、PR にレビューを頼んだ出来事を読む。同じ人に頼み直したものは、別の出来事として数え、もう一度起動する。チームへの依頼では起動しない。`{author}` は PR を立てた人で埋める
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
