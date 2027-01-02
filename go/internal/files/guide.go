// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package files

import (
	"html"
	"io"
	"net/http"
	"path"
	"strings"
)

// Guide is what a browser that opens gasho-hub is shown, on its own port and on the one gasho-web had: how to get the
// app, with the Gasho server's URL (hubURL of the request's Host) to enter there, and how to stop a gasho-web that is
// left (4rtofl/Gasho.Epic#1020). A path of a file (with an extension: the screen's assets, asked for by a page of
// before) is 404.
func Guide(hubURL func(host string) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			Text(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if strings.Contains(path.Base(r.URL.Path), ".") {
			Text(w, http.StatusNotFound, "not found")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		_, _ = io.WriteString(w, GuidePage(hubURL(r.Host)))
	})
}

// GuidePage is the page of Guide, for the Gasho server at hub.
func GuidePage(hub string) string {
	return strings.ReplaceAll(guidePage, "@HUB@", html.EscapeString(hub))
}

const guidePage = `<!doctype html>
<html lang="ja">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Gasho の中継サーバー</title>
<style>
  :root { color-scheme: light dark; --line: #d0d0d0; --code: #f3f3f3; }
  @media (prefers-color-scheme: dark) { :root { --line: #444; --code: #2a2a2a; } }
  body { font-family: system-ui, sans-serif; max-width: 40rem; margin: 3rem auto; padding: 0 1rem; line-height: 1.8; }
  h1 { font-size: 1.4rem; }
  h2 { font-size: 1.1rem; margin-top: 2.5rem; padding-top: 1.5rem; border-top: 1px solid var(--line); }
  li { margin: .5rem 0; }
  code { font-family: ui-monospace, monospace; font-size: .9em; background: var(--code); padding: .15em .35em; border-radius: 4px; overflow-wrap: anywhere; }
  pre { background: var(--code); padding: .75rem 1rem; border-radius: 6px; overflow-x: auto; }
  pre code { background: none; padding: 0; overflow-wrap: normal; }
</style>
<body>
<h1>Gasho の画面は、アプリで開きます</h1>
<p>ここは Gasho の中継サーバー（gasho-hub）です。ブラウザーの画面（gasho-web）の提供は終わりました。Gasho Canary のアプリからつないでください。</p>

<h2>Gasho Canary を入れる</h2>
<ol>
  <li>使うコンピューターで<a href="https://gasho.app/download/">ダウンロードのページ</a>を開き、Gasho Canary を入れます（macOS・Windows・Linux）。Windows の MSI にはまだ署名が無いので、開くと SmartScreen の「Windows によって PC が保護されました」が出ることがあります。「詳細情報」→「実行」の順に押すと進みます。</li>
  <li>中継サーバーのマシンで <code>gasho-hub pair --kind browser</code> を実行して、登録コードを出します。</li>
  <li>Gasho Canary を開き、「始める」→「Gasho サーバーを構築済み？」の順に押して、中継サーバーのアドレスに <code>@HUB@</code> を入れます。</li>
  <li>次の画面で登録コードを入れて、登録します。</li>
</ol>

<h2>残っている gasho-web を止める</h2>
<p>gasho-web を使っていたマシンでは、次のコマンドで止めます。止めなくても、中継サーバーは動きます。</p>
<p>Linux</p>
<pre><code>systemctl --user disable --now gasho-web</code></pre>
<p>macOS</p>
<pre><code>launchctl bootout gui/$(id -u)/local.gasho.web
launchctl disable gui/$(id -u)/local.gasho.web</code></pre>
<p>止めると、1 分ほどで gasho-hub が gasho-web のポートを引き継ぎ、そのポートで登録した gasho-daemon に新しいつなぎ先を教えます。</p>
<p><code>~/.config/gasho/web.env</code> に <code>GASHO_HUB_URL</code> の行があれば、web.env を消す前に、同じフォルダーの <code>hub.env</code> に写してください。</p>
</body>
</html>
`
