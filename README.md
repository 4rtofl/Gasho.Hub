<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

<p align="center">
  <a href="https://gasho.app">
    <img src="./assets/readme/logo.svg" width="76" height="76" alt="Gasho ロゴ" />
  </a>
</p>

<h1 align="center">Gasho サーバー（gasho-hub）</h1>

<p align="center">
  <strong>Gasho アプリと各マシンの gasho-daemon をつなぐ、セルフホスト型の中継サーバー</strong>
</p>

<p align="center">
  <a href="https://github.com/4rtofl/Gasho.Hub/releases"><img src="https://img.shields.io/github/v/release/4rtofl/Gasho.Hub?label=release&color=08C" alt="最新リリース" /></a>
  <img src="https://img.shields.io/badge/license-MPL--2.0-08C" alt="License: MPL-2.0" />
  <img src="https://img.shields.io/badge/macOS%20%7C%20Linux%20%7C%20Windows-4493F8" alt="対応 OS: macOS, Linux, Windows" />
  <a href="https://github.com/4rtofl/Gasho.Hub"><img src="https://img.shields.io/github/stars/4rtofl/Gasho.Hub?style=flat&label=%E2%98%85&color=08C" alt="GitHub stars" /></a>
</p>

<p align="center">
  <sub><strong>日本語</strong> · <a href="./README.en.md">English</a></sub>
</p>

<p align="center">
  <a href="https://gasho.app/download/"><strong>ダウンロード</strong></a> ·
  <a href="https://gasho.app/docs/hub-setup/">セットアップ</a> ·
  <a href="https://gasho.app/docs/">ドキュメント</a> ·
  <a href="https://gasho.app">公式サイト</a> ·
  <a href="https://github.com/4rtofl/Gasho.Epic/issues">Issues</a>
</p>

```mermaid
flowchart LR
  app["Gasho アプリ / ブラウザー"]
  subgraph own["自分で用意するマシン"]
    hub["Gasho サーバー<br/>gasho-hub（ポート 7742）"]
    d1["マシン A<br/>gasho-daemon"]
    d2["マシン B<br/>gasho-daemon"]
  end
  app <-->|"LAN / Tailscale"| hub
  hub <--> d1
  hub <--> d2
```

**gasho-hub** は、[Gasho](https://github.com/4rtofl/Gasho.GPUI) のアプリと、AI コーディングエージェントを動かすマシンのあいだの通信を中継するサーバーです。自分のマシンのうち、いつも動いている 1 台に入れます。エージェントを動かすマシンと同じでも、別でもかまいません。

## 主な特徴

- **複数のマシンを 1 か所につなぐ。** 各マシンの [gasho-daemon](https://github.com/4rtofl/Gasho.Daemon) が gasho-hub に接続し、アプリからはどのマシンのセッションも操作できます。
- **登録した端末だけが使える。** アプリやマシンは、10 分間有効で 1 回だけ使える登録コードで登録します。登録は一覧で確かめ、いつでも取り消せます。
- **初期設定で受け付けるのは LAN からの接続だけ。** 外出先から使うときは、設定に 1 行足すと Tailscale からの接続も受け付けます。
- **通知と操作の履歴を残す。** エージェントからの通知を 30 日間、指示などの操作の記録を 7 日間、自分のサーバーに保存します。
- **アプリから更新できる。** 新しい版が起動に失敗すると、前の版に自動で戻ります。
- **プラグインで機能を足せる。** カタログから入れたプラグインを管理し、アプリと各マシンに配ります。

## インストール

macOS（Apple シリコン）・Linux（x86_64）・Windows（x64）で動きます。

アプリの中のセットアップで入れると、コマンドは要りません。[ダウンロードのページ](https://gasho.app/download/)から Gasho Canary を入れて開き、「セットアップの方法」で「サーバーセットアップ」を選びます。SSH でつないだ macOS・Linux のマシンに、gasho-hub（画面では「中継サーバー」）と gasho-daemon を入れて、アプリも登録します。1 台のコンピューターだけで使うときは「クイックセットアップ」を選びます。この場合、gasho-hub は要りません。

コマンドで入れるときは、次の手順で進めます。

### 1. gasho-hub を入れる

Gasho サーバーにするマシンで実行します。gasho-hub はホームフォルダーに入り、常駐を始めます。

```sh
curl -fsSL https://gasho.4rtofl.org/hub/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
```

Windows では、[最新のリリース](https://github.com/4rtofl/Gasho.Hub/releases/latest)の `gasho-hub-windows-x64.exe` を落として開きます。管理者の権限は要りません。くわしくは [docs/install.md](docs/install.md#windows) にあります。

既定のポートは 7742 です。ほかのマシンからつなぐときは、ファイアウォールでこのポートを通します。Linux でログアウト中も動かすには、`loginctl enable-linger <ユーザー>` を一度実行しておきます。

### 2. アプリとマシンを登録する

登録コードを発行します。1 つのコードで登録できるのは 1 台なので、アプリとマシンのそれぞれに発行します。

```sh
gasho-hub pair
```

- **アプリ。** [Gasho Canary](https://github.com/4rtofl/Gasho.GPUI) を開き、`http://<Gasho サーバー>:7742` と登録コードを入力します。
- **エージェントを動かすマシン。** 次のコマンドで gasho-daemon を入れ、登録します。

  ```sh
  curl -fsSL https://gasho.4rtofl.org/daemon/install.sh |
    sh -s -- --server http://<Gasho サーバー>:7742 --code <登録コード>
  gasho-daemon hooks install
  ```

同じマシンの中でつなぐときの URL は `http://127.0.0.1:7742` です。登録の一覧は `gasho-hub devices` で見られ、`gasho-hub revoke <ID>` で取り消せます。

### 3. Tailscale で外からつなぐ

Gasho サーバーと外で使う端末の両方に Tailscale を入れ、`~/.config/gasho/hub.env` に次の行を書きます。

```sh
GASHO_ALLOW_NETS=lan,tailscale
```

`gasho-hub service install` で起動し直すと、`http://<Tailscale のアドレス>:7742` でつなげます。

> [!IMPORTANT]
> `http://` の通信は暗号化されません。LAN の `http://` の URL は、自宅など信頼できるネットワークの中だけで使ってください。持ち出す端末は、Tailscale のアドレスか HTTPS の URL でつなぎます。HTTPS の設定は [docs/install.md](./docs/install.md#http-を使ってよい場面) にあります。

## プライバシー

指示・回答・コードは自分の gasho-hub を通り、Gasho の開発元には送られません。gasho-hub から開発元への通信は、更新の確認とダウンロードだけです。更新の確認は、`hub.env` に `GASHO_LATEST_CHECK=off` と書くと止まります。

会話の全文は、エージェントを動かすマシンに残ります。gasho-hub の通知と操作の記録に入る本文は、先頭の 300 文字までです。エージェントが使う AI サービスなど、開発元のほかに送られるデータは[仕組みとデータの流れ](https://gasho.app/how-it-works/)で説明しています。

## ドキュメント

- [クイックスタート](https://gasho.app/docs/)：導入から最初の指示まで
- [Gasho サーバー](https://gasho.app/docs/hub-setup/)：VPS・Tailscale・HTTPS での構成、更新、別のマシンへの移行
- [gasho-daemon](https://gasho.app/docs/daemon-setup/)：エージェントを動かすマシンの設定
- [よくある質問](https://gasho.app/faq/) / [トラブルシューティング](https://gasho.app/docs/troubleshooting/)
- [docs/install.md](./docs/install.md)：置かれるファイル、更新の仕組み、コマンドの一覧

## 開発・コントリビュート

Gasho はポリレポ構成です。Issue の管理と全リポジトリ共通の決まりは [4rtofl/Gasho.Epic](https://github.com/4rtofl/Gasho.Epic) にあります。

- 貢献のルール・必須のチェック：[CONTRIBUTING.md](./CONTRIBUTING.md)
- 実行ログの置き場と形：[docs/logs.md](./docs/logs.md)
- フォルダーの中身・ビルド・試験：[docs/development.md](./docs/development.md)
- リリース・署名・公証の運用：[docs/release.md](./docs/release.md)
- 古いアプリとの互換：[docs/compatibility.md](./docs/compatibility.md)

## ライセンス

[Mozilla Public License 2.0 (MPL-2.0)](./LICENSE) で公開しています。ロゴは Twemoji の絵文字を変更したもので、[CC BY 4.0](./LICENSES/CC-BY-4.0.txt) です。ファイルごとのライセンスは [REUSE.toml](./REUSE.toml) と `LICENSES/` を参照してください。
