// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"bytes"
	"regexp"
	"slices"
)

// ---- what is left of the Beta features (docs/compatibility.md) ----
//
// The Gasho server has no Beta features any more (4rtofl/Gasho.Hub#333): no list, no On/Off (beta.set), no release
// channel. What the apps of before still read of them is answered as it was, frozen: every feature that was on trial
// then, always On and enabled, on the Beta channel, nothing missing.
//
//   - A browser is given them in its snapshot (beta). A page that says the ids it knows (features: beta), as
//     Gasho.Mobile does, is sent them (beta) too. They never change, so they are not sent again.
//   - A gasho-daemon that says the ids it knows (capabilities: betaFeatures), as one of before does, is told every one
//     of them that was on trial enabled (beta: enabled). A newer one says none and is told nothing.
//
// When no app or gasho-daemon that reads them is left, they may go (docs/compatibility.md).

// formerFeature is a Beta feature as it was on trial when they were taken away.
type formerFeature struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Epic        string `json:"epic"`
	Status      string `json:"status"`
	Default     bool   `json:"default"`
	// Requires is the least version of each part (web, daemon) it needed: told as it was, not judged any more.
	Requires map[string]string `json:"requires"`
	On       bool              `json:"on"`
	Chosen   bool              `json:"chosen"`
	Enabled  bool              `json:"enabled"`
	Missing  []any             `json:"missing"`
}

// formerBeta are the Beta features on trial when they were taken away (go/internal/beta/features.json at 9efc336),
// in their order; but wasm-plugins, which no app that reads this knows (gasho-daemon tells plugin.status wasmApi).
var formerBeta = func() []formerFeature {
	list := []formerFeature{
		{
			ID:          "sidebar-items",
			Name:        "サイドバーの項目の並べ替えとその他のツール",
			Description: "設定 › サイドバーで、サイドバーの項目を並べ替えます。プラグインが足した項目を隠すと、「設定」の上の「その他のツール」から開けます。並びはどのブラウザでも同じです。",
			Epic:        "4rtofl/Gasho.Epic#768",
			Requires:    map[string]string{"web": "1.89.0"},
		},
		{
			ID:          "unified-accounts",
			Name:        "機械ごとのアカウントの一覧と＋からの登録",
			Description: "アカウントを機械ごとの 1 つの一覧にし、＋からプロバイダを選んで登録します。Claude Code・Codex・Antigravity・API 接続を同じ一覧に並べ、行の「…」から既定にする・ログアウト（API 接続は消す）ができます。Antigravity もアカウントを機械ごとに複数保存して既定を切り替えられ、API 接続は端末を開かずに名前・URL・モデル名・API キーを入れて登録できます。API キーは Gasho サーバーに残さず、working server にだけ置きます。",
			Epic:        "4rtofl/Gasho.Epic#777",
			Requires:    map[string]string{"web": "1.89.0", "daemon": "1.89.0"},
		},
		{
			ID:          "prompt-tools",
			Name:        "入力欄のツールのボタン（Ultracode と Fast）",
			Description: "Claude Code のセッションの入力欄で、Effort のボタンの右にツールのボタンを出します。押すと、Ultracode と Fast をスイッチで切り替えられ、次に送るときに切り替わります。Fast は、そのセッションだけ出力を速くし、使用量のクレジットを使います。モデルが Sonnet か Haiku のときは Fast を出しません。Off のときは、今までどおり Effort のメニューの中で Ultracode を切り替えます。",
			Epic:        "4rtofl/Gasho.Epic#780",
			Requires:    map[string]string{"web": "1.89.0"},
		},
		{
			ID:          "qwen-code",
			Name:        "Qwen Code のセッション",
			Description: "エージェントに Qwen Code を足します。＋や起動の画面から Qwen Code のセッションを起動でき、Effort で思考の強さ（思考なしを含む）を選べます。つなぐモデルは、working server の Qwen Code の設定ファイル（~/.qwen/settings.json）に書きます。Gasho は接続先と API キーを読みも保存もしません。",
			Epic:        "4rtofl/Gasho.Epic#793",
			Requires:    map[string]string{"web": "1.90.0", "daemon": "1.90.0"},
		},
		{
			ID:          "worktree-remove-background",
			Name:        "worktree の削除を裏で進める",
			Description: "worktree の削除の確認の画面で「削除する」を押すと、確認の画面をすぐ閉じ、削除を裏で進めます。削除が終わるまでのあいだも、ほかの worktree やセッションを操作できます。サイドバーの worktree の行に「削除中」と出し、終わると行が消えます。消せなかったときは画面の上に理由を出し、commit していない変更が残っていたときは、確認の画面を「変更を捨てて削除」の形で開き直します。複数の worktree を選んで消すときも同じです。Off のときは、今までどおり削除が終わるまで確認の画面が開いたままです。",
			Epic:        "4rtofl/Gasho.Epic#804",
			Requires:    map[string]string{"web": "1.90.0"},
		},
		{
			ID:          "session-tab-pin",
			Name:        "セッションのタブの固定",
			Description: "セッションのタブを右クリック（スマホのアプリは長押し）して、タブを固定します。固定したタブは左端にまとまり、状態の点とエージェントの印だけを出し、×を出しません。名前は、マウスを乗せたときとメニューに出ます。どのタブを固定したかは gasho-daemon が保存するので、どの端末で開いても同じタブが固定されています。",
			Epic:        "4rtofl/Gasho.Epic#800",
			Requires:    map[string]string{"web": "1.90.1", "daemon": "1.90.1"},
		},
		{
			ID:          "reactions",
			Name:        "Reactions",
			Description: "自動処理を画面では Reactions と呼び、1 件ずつに名前と絵文字と会話を持たせます。サイドバーの「自動処理」の代わりに、上の項目と worktree の一覧のあいだに Reaction の絵文字を動いた順に並べます。「新しい Reaction」で名前と絵文字を決めて作ると、その Reaction の会話が開き、会話で頼むと出来事・条件・フォルダー・送る文が決まります。Reaction が動くと、起動したセッションの最後の返答をその会話に投稿し、見送ったときも理由を投稿します。▷ で今すぐ動かせます。Off のときは、今までどおりサイドバーの「自動処理」と自動処理の画面です。",
			Epic:        "4rtofl/Gasho.Epic#823",
			Requires:    map[string]string{"web": "1.91.0", "daemon": "1.91.0"},
		},
		{
			ID:          "senju",
			Name:        "Senju で画面を見て操作する",
			Description: "Gasho.Senju（gasho-senju）を入れた機械を端末として登録し、セッションがその機械の画面を撮り、押し、文字を打てるようにします。端末ごとに、使わせない・毎回聞く・見るのは聞かない・聞かずに操作させる、を選べます。毎回聞くときは、最初に見るときと操作するときに、確認のカードで聞きます。Gasho サーバーは、端末の設定か人の許可が認めた命令だけを Senju に渡します。Senju の止めるスイッチを入れると、すべての命令を断り、その端末の許可を消します。",
			Epic:        "4rtofl/Gasho.Epic#782",
			Requires:    map[string]string{"web": "1.91.0", "daemon": "1.91.0"},
		},
		{
			ID:          "reply-data-table",
			Name:        "返答の中の表",
			Description: "エージェントが、返答の中の表を、並べ替えと検索のできる表の部品で出します。列には、文字・数のほか、数の推移（小さな折れ線）と増減（良いほうは緑、悪いほうは赤）を出せます。行が 10 を超えると検索の欄を、20 を超えると「さらに表示」を出し、狭い画面ではカードの形で並べます。Mobile と GPUI では、題と表で出します。On のあいだ、gasho-daemon がエージェントの決まりの文に段落を足し、表にするものは Markdown の表より先にこの部品を使うよう伝えます。Off のときは、今までどおり Markdown の表で書きます。",
			Epic:        "4rtofl/Gasho.Epic#851",
			Requires:    map[string]string{"web": "1.91.0", "daemon": "1.91.0"},
		},
		{
			ID:          "ctrl-enter-send",
			Name:        "Ctrl+Enter で送信する設定",
			Description: "設定 › 一般 に「Ctrl+Enter で送信する」のスイッチを出します。オンにすると、入力欄で Enter は改行になり、Ctrl+Enter（macOS は ⌘+Enter）で送信します。オフ（初期値）のときは今までどおり、Enter で送信、Shift+Enter で改行です（タッチ端末では Enter で改行）。設定は端末ごとに保存し、Web と GPUI の入力欄に効きます。IME で変換中の Enter は、どちらでも送信しません。",
			Epic:        "4rtofl/Gasho.Epic#1035",
			Requires:    map[string]string{"web": "1.99.0"},
		},
		{
			ID:          "chat-attachments",
			Name:        "プラグインの Chat からの添付",
			Description: "プラグインの Chat（Just Chat など）の入力欄から、セッションの画面と同じように、ボタン・ドロップ・貼り付けでファイルを添付して送れるようにします。Claude Code のチャットは、そのチャットに添付されたファイルだけを読めます。ほかのファイルは、今までどおり読めません。Antigravity のチャットに添付できるのは画像だけです。前から開いているチャットは、次に休止から戻ったときから使えます。Off のときは、Chat の入力欄では添付できません。",
			Epic:        "4rtofl/Gasho.Epic#1002",
			Requires:    map[string]string{"web": "1.102.0", "daemon": "1.102.0"},
		},
		{
			ID:          "session-account-switch",
			Name:        "セッションのアカウントの切り替え",
			Description: "Claude Code のセッションの入力欄の「＋」に「アカウントを切り替え」を出します。ログインしているアカウントから 1 つ選ぶと、同じセッションを、そのアカウントで続けます。会話はそのまま残りますが、プロンプトキャッシュが切れるので、次のターンは入力のトークンを多く使います。ターンの最中、待っている指示・バックグラウンドの作業・セッションの中の予約があるときは切り替えられません。API 接続で動いている会話は、ほかのアカウントへ切り替えられません。",
			Epic:        "4rtofl/Gasho.Epic#994",
			Requires:    map[string]string{"web": "1.99.0", "daemon": "1.99.0"},
		},
		{
			ID:          "scheduled-messages",
			Name:        "メッセージの予約",
			Description: "セッションの入力欄の「＋」に「メッセージを予約」を出します。日付と 15 分刻みの時刻を選んで送ると、そのメッセージは今は送られず、選んだ日時に gasho-daemon がセッションへ送ります。最初は、使用量の上限がリセットされる時刻が選ばれています。画面を閉じていても送られ、待つあいだに AI は使いません。gasho-daemon が止まっていたあいだに時刻を過ぎた予約と、時刻に送り先のセッションが無かった予約は、送らずに「失敗」として理由を出します。",
			Epic:        "4rtofl/Gasho.Epic#849",
			Requires:    map[string]string{"web": "1.99.0", "daemon": "1.99.0"},
		},
		{
			ID:          "tab-question-bubble",
			Name:        "回答待ちのタブの吹き出し",
			Description: "セッションが質問や権限の確認で回答待ちになったとき、そのセッションのタブから「✋質問」の吹き出しを 5 秒出します。タブが行の外に隠れているときや、別の worktree のセッションのときは、そのタブが見えたときに出します。",
			Epic:        "4rtofl/Gasho.Epic#958",
			Requires:    map[string]string{"web": "1.93.0"},
		},
		{
			ID:          "plugin-session-run",
			Name:        "プラグインがセッションの環境でエージェントを動かす",
			Description: "プラグインが、セッションと同じアカウント・接続先の環境で、そのセッションのエージェント（Claude Code・Codex・Antigravity）を 1 回だけ動かせるようにします。KAIMAMI の「覗く」は、これで home 以外のアカウントや API 接続のセッションでも、そのセッションの環境でフォークを動かします。API キーなどの環境は gasho-daemon の中に置き、プラグインには見せません。Off のときは、今までどおりプラグインはセッションの環境でエージェントを動かせません。",
			Epic:        "4rtofl/Gasho.Epic#1043",
			Requires:    map[string]string{"daemon": "1.101.0"},
		},
		{
			ID:          "antigravity-usage",
			Name:        "Antigravity のプランの使用量",
			Description: "Antigravity（agy）のアカウントの 5 時間と週の使用率を、モデルのグループ（Gemini の枠、Claude と GPT の枠）ごとに、アカウントの画面と Antigravity のセッションのフッターに出します。gasho-daemon が、画面が求めたときだけ working server の agy usage を読みます。agy が無い、またはログインしていない working server では、使用量を出しません。",
			Epic:        "4rtofl/Gasho.Epic#1053",
			Requires:    map[string]string{"web": "1.102.0", "daemon": "1.102.0"},
		},
		{
			ID:          "cvp-model-label",
			Name:        "CVP のアカウントのモデル名に CVP と出す",
			Description: "設定のアカウントの一覧で、Claude Code のアカウントごとに CVP（Cyber Verification Program）が有効かを切り替えます。On のアカウントで動く Opus・Sonnet・Mythos のセッションでは、ホームのカードのモデルのチップ・返答カードのモデルのバッジ・入力欄のモデルのピッカーで、モデル名の後ろに「CVP」と出します（「Opus 5.5 CVP」）。Fable と Haiku には出しません。",
			Epic:        "4rtofl/Gasho.Epic#1069",
			Requires:    map[string]string{"web": "1.102.0", "daemon": "1.102.0"},
		},
		{
			ID:          "tab-shortcuts",
			Name:        "Gasho.GPUI のタブを移るキーと画面を開くキー",
			Description: "Gasho.GPUI（ネイティブアプリ）で、Ctrl+Tab・Ctrl+Shift+Tab でセッションのタブを並んだ順に次・前へ移り（端では反対の端に戻ります）、⌘1〜⌘8 で n 番目のタブ、⌘9 で最後のタブを開きます。⌘N で新しいセッションを始める画面を、⌘, で設定を開きます（Windows・Linux は ⌘ の代わりに Ctrl）。入力欄にカーソルがあるときも働き、パレット・ダイアログ・メニューが開いているあいだは働きません。ターミナルにカーソルがあるときは、⌘ の付かないキーをターミナルが受けます。gasho-web の画面と Gasho.Mobile では何も変わりません。",
			Epic:        "4rtofl/Gasho.Epic#1097",
			Requires:    map[string]string{},
		},
		{
			ID:          "model-catalog",
			Name:        "Claude Code が選べるモデルをすべて出す",
			Description: "Claude Code のセッションのモデルの一覧に、そのアカウントで Claude Code が選べるモデルをすべて出します。gasho-daemon が、Claude Code の初期化の返事からアカウントごとの一覧を読みます（モデルへの問い合わせはしません）。Opus・Sonnet などの今の並びに加え、並びに無い系統（Mythos など）はいちばん新しい版を同じ並びに出し、残り（Opus 4.8 など前の版）は「その他のモデル」にまとめます。選んだモデルでセッションを始め、途中で切り替えられます。Effort と Fast は、そのモデルが受けるものだけを出します。Off のときは、今までどおり 5 つのモデルから選びます。",
			Epic:        "4rtofl/Gasho.Epic#1159",
			Requires:    map[string]string{"web": "1.109.0", "daemon": "1.109.0"},
		},
		{
			ID:          "github-ref-cards",
			Name:        "返答の中の Issue・PR のカード",
			Description: "Gasho.GPUI（ネイティブアプリ）のセッション画面で、エージェントの返答の中の Issue・PR の番号（#123・Gasho.Web#123・owner/repo#123・GitHub の URL）をリンクにし、ポインターを置くと、題・状態・作者・ラベル・sub-issue の進み（PR は追加と削除の行数・ファイル数・ブランチ）のカードを出します。中身は、セッションの working server の gasho-daemon が、その機械の GitHub CLI（gh）のログインで読みます。コードの中の番号と、ユーザーの発言の中の番号は読みません。Off のときは、今までどおり番号はただの文字です。",
			Epic:        "4rtofl/Gasho.Epic#1156",
			Requires:    map[string]string{"daemon": "1.109.0"},
		}}
	for i := range list {
		f := &list[i]
		f.Status, f.Default, f.On, f.Enabled, f.Missing = "trial", true, true, true, []any{}
	}
	return list
}()

// betaInfo is what the browsers are told of the Beta features (BetaInfo): the same for every page.
var betaInfo = map[string]any{"channel": "beta", "features": formerBeta, "concluded": []any{}}

// maxBetaIDs is the most ids a part's list is taken with.
const maxBetaIDs = 500

var betaIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// betaIDsOf is the ids of a list a part said, those that may be ids, each once; nil when it is not a list.
func betaIDsOf(v any) []string {
	list, ok := array(v)
	if !ok {
		return nil
	}
	out := []string{}
	for _, x := range list {
		if s, ok := str(x); ok && betaIDPattern.MatchString(s) && !slices.Contains(out, s) && len(out) < maxBetaIDs {
			out = append(out, s)
		}
	}
	return out
}

// betaSaid takes what a page says of itself (features): one that says the ids it knows (beta) is sent the Beta
// features.
func (h *Hub) betaSaid(c *conn, msg map[string]any) {
	if betaIDsOf(get(msg, "beta")) == nil {
		return
	}
	h.send(c, map[string]any{"type": "beta", "beta": betaInfo})
}

// daemonBetaSaid takes the ids a gasho-daemon says in its capabilities (betaFeatures): it is told those that were on
// trial enabled, unless it was told that already.
func (h *Hub) daemonBetaSaid(c *conn, msg map[string]any) {
	c.betaFeatures = betaIDsOf(get(msg, "betaFeatures"))
	if c.betaFeatures == nil {
		c.betaSent = nil
		return
	}
	enabled := []string{}
	for _, f := range formerBeta {
		if slices.Contains(c.betaFeatures, f.ID) {
			enabled = append(enabled, f.ID)
		}
	}
	text := encode(map[string]any{"type": "beta", "enabled": enabled})
	if bytes.Equal(text, c.betaSent) {
		return
	}
	c.betaSent = text
	h.sendBytes(c, text)
}
