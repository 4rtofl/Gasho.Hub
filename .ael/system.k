import ael
import ael.impl
import ael.ref

# gasho-hub（Gasho サーバー）のコンポーネントと、その間の依存。
# Go のパッケージ（go/internal/*）を、役割ごとにまとめる。試験のファイルは kcl.mod の ignore で外す。

ael.Component("cli") {
    title = "コマンドライン"
    statement = "gasho-hub のコマンド（start・version・check-db・pair・plugin・install・service など）を受け、それぞれの仕事に渡す。"
    uses = [
        ael.Use(ref.component("server")) {purpose = "start（既定）で Gasho サーバーを動かす。"}
        ael.Use(ref.component("application")) {purpose = "hub.db を扱うコマンドを、Laravel Go の console で流す。"}
        ref.component("installation")
        ref.component("updates")
        ref.component("plugins")
        ref.component("access")
        ref.component("foundation")
        ref.component("laravel_go")
    ]
}

impl.Bind(ref.component("cli")) {
    owns = [impl.glob("go/cmd/gasho-hub/**")]
}

ael.Component("server") {
    title = "サーバーの組み立て"
    statement = "ポートを取り、hub.db を開いて移し、Laravel Go のアプリ・中継・ファイル・タイマーを 1 つの net/http のサーバーに組む。"
    preserves = [
        ref.invariant("only_allowed_networks_connect")
        ref.invariant("plugin_files_for_registered_browsers")
        ref.invariant("self_mark_is_never_told")
    ]
    uses = [
        ref.component("application")
        ref.component("relay")
        ref.component("websocket")
        ref.component("served_files")
        ref.component("notifications")
        ref.component("plugins")
        ref.component("hub_data")
        ref.component("updates")
        ref.component("installation")
        ref.component("access")
        ref.component("foundation")
        ref.component("laravel_go")
    ]
}

impl.Bind(ref.component("server")) {
    owns = [impl.glob("go/internal/serve/**")]
}

ael.Component("application") {
    title = "Laravel Go のアプリ"
    statement = "hub.db の接続とマイグレーション、HTTP の API（/api/...）、hub.db を扱うコマンドを、Laravel Go のアプリとして持つ。"
    uses = [
        ref.component("hub_data")
        ref.component("access")
        ref.component("updates")
        ref.component("foundation")
        ael.Use(ref.component("websocket")) {purpose = "Origin の host を ws.URLHost で読むだけ。WebSocket の接続は扱わない。"}
        ref.component("laravel_go")
    ]
    forbids = [
        ael.Forbid(ref.component("relay")) {per = [ref.decision("serve_composes_the_server")]}
        ael.Forbid(ref.component("served_files")) {per = [ref.decision("serve_composes_the_server")]}
        ael.Forbid(ref.component("server")) {per = [ref.decision("serve_composes_the_server")]}
        ael.Forbid(ref.component("cli")) {per = [ref.decision("serve_composes_the_server")]}
    ]
}

impl.Bind(ref.component("application")) {
    owns = [impl.glob("go/internal/app/**")]
}

ael.Component("relay") {
    title = "中継"
    statement = "gasho-daemon・ブラウザー・Senju の間で、セッションやイベントや画面の指示を、protocol の形で受け渡す。"
    satisfies = [ref.requirement("relay_between_devices")]
    preserves = [ref.invariant("slow_screen_is_cut_not_waited_for")]
    uses = [
        ael.Use(ref.component("websocket")) {purpose = "/ws/daemon・/ws/client・/ws/senju の接続の上で話す。"}
        ref.component("hub_data")
        ref.component("plugins")
        ael.Use(ref.component("updates")) {purpose = "更新の系列（Beta・Stable）を読み、画面と gasho-daemon に伝える。"}
        ref.component("access")
        ref.component("foundation")
        ref.component("laravel_go")
    ]
    forbids = [
        ael.Forbid(ref.component("application")) {per = [ref.decision("serve_composes_the_server")]}
        ael.Forbid(ref.component("server")) {per = [ref.decision("serve_composes_the_server")]}
        ael.Forbid(ref.component("cli")) {per = [ref.decision("serve_composes_the_server")]}
    ]
}

impl.Bind(ref.component("relay")) {
    owns = [impl.glob("go/internal/relay/**")]
}

ael.Component("websocket") {
    title = "WebSocket の受け口"
    statement = "/ws/daemon・/ws/client・/ws/senju の WebSocket の接続を受け、閉じるまで回す。何を話すかは中継が決める。"
    forbids = [
        ael.Forbid(ref.component("laravel_go")) {per = [ref.decision("net_http_beside_laravel_go")]}
        ael.Forbid(ref.component("relay")) {per = [ref.decision("websocket_is_transport_only")]}
        ael.Forbid(ref.component("application")) {per = [ref.decision("net_http_beside_laravel_go")]}
    ]
}

impl.Bind(ref.component("websocket")) {
    owns = [impl.glob("go/internal/ws/**")]
}

ael.Component("access") {
    title = "設定と、つなげてよい相手"
    statement = "環境変数の設定、機器の登録の秘密（ペアリングの番号・トークン・cookie）、つないでよい送り元と Origin を決める。"
    preserves = [ref.invariant("only_allowed_networks_connect")]
    uses = [
        ael.Use(ref.component("websocket")) {purpose = "origins が Origin の host を ws.URLHost で読む。"}
    ]
    forbids = [
        ael.Forbid(ref.component("laravel_go")) {per = [ref.decision("net_http_beside_laravel_go")]}
        ael.Forbid(ref.component("application")) {per = [ref.decision("serve_composes_the_server")]}
        ael.Forbid(ref.component("relay")) {per = [ref.decision("features_below_the_relay")]}
        ael.Forbid(ref.component("server")) {per = [ref.decision("serve_composes_the_server")]}
    ]
}

impl.Bind(ref.component("access")) {
    owns = [
        impl.glob("go/internal/auth/**")
        impl.glob("go/internal/config/**")
        impl.glob("go/internal/netallow/**")
        impl.glob("go/internal/origins/**")
    ]
}

ael.Component("foundation") {
    title = "下回り"
    statement = "ログ・版・タイマー・ポートの取り方・自分の見分け方の印を、Gasho サーバーのほかの部分に依らずに与える。"
    preserves = [ref.invariant("self_mark_is_never_told")]
    forbids = [
        ael.Forbid(ref.component("laravel_go")) {per = [ref.decision("net_http_beside_laravel_go")]}
        ael.Forbid(ref.component("application")) {per = [ref.decision("foundation_is_a_leaf")]}
        ael.Forbid(ref.component("relay")) {per = [ref.decision("foundation_is_a_leaf")]}
        ael.Forbid(ref.component("hub_data")) {per = [ref.decision("foundation_is_a_leaf")]}
        ael.Forbid(ref.component("server")) {per = [ref.decision("foundation_is_a_leaf")]}
        ael.Forbid(ref.component("cli")) {per = [ref.decision("foundation_is_a_leaf")]}
    ]
}

impl.Bind(ref.component("foundation")) {
    owns = [
        impl.glob("go/internal/hublog/**")
        impl.glob("go/internal/version/**")
        impl.glob("go/internal/timers/**")
        impl.glob("go/internal/port/**")
        impl.glob("go/internal/hubself/**")
    ]
}

ael.Component("hub_data") {
    title = "hub.db のデータ"
    statement = "hub.db の表とマイグレーション、機器・meta・見出し・サイドバー・Beta 機能の選択の読み書きを持つ。"
    satisfies = [ref.requirement("hub_db_across_versions")]
    preserves = [ref.invariant("hub_db_opens_only_where_safe")]
    uses = [
        ael.Use(ref.component("access")) {purpose = "store が機器のトークンを auth で作り、確かめる。"}
        ref.component("laravel_go")
    ]
    forbids = [
        ael.Forbid(ref.component("relay")) {per = [ref.decision("features_below_the_relay")]}
        ael.Forbid(ref.component("application")) {per = [ref.decision("serve_composes_the_server")]}
        ael.Forbid(ref.component("server")) {per = [ref.decision("serve_composes_the_server")]}
        ael.Forbid(ref.component("cli")) {per = [ref.decision("serve_composes_the_server")]}
    ]
}

impl.Bind(ref.component("hub_data")) {
    owns = [
        impl.glob("go/internal/store/**")
        impl.glob("go/internal/hubdb/**")
        impl.glob("go/internal/migrations/**")
        impl.glob("go/internal/headings/**")
        impl.glob("go/internal/sidebaritems/**")
        impl.glob("go/internal/beta/**")
    ]
}

ael.Component("plugins") {
    title = "プラグイン"
    statement = "プラグインの目録を読み、リリースのファイルを確かめて入れ、入れたプラグインの状態と設定を持つ。hub の part を動かす gasho-plugin-host を、子のプロセスとして起こして話す。"
    satisfies = [ref.requirement("plugins_from_the_catalog")]
    preserves = [ref.invariant("plugin_archive_stays_contained")]
    uses = [
        ref.component("access")
        ref.component("foundation")
        ref.component("laravel_go")
    ]
    forbids = [
        ael.Forbid(ref.component("relay")) {per = [ref.decision("features_below_the_relay")]}
        ael.Forbid(ref.component("application")) {per = [ref.decision("serve_composes_the_server")]}
        ael.Forbid(ref.component("server")) {per = [ref.decision("serve_composes_the_server")]}
        ael.Forbid(ref.component("cli")) {per = [ref.decision("serve_composes_the_server")]}
    ]
}

impl.Bind(ref.component("plugins")) {
    owns = [
        impl.glob("go/internal/plugins/**")
        impl.glob("go/internal/pluginhost/**")
        impl.glob("go/internal/catalog/**")
        impl.glob("go/internal/tgz/**")
    ]
}

ael.Component("served_files") {
    title = "ファイルの配信"
    statement = "入れたプラグインのファイル（/plugins/）と、セッションのファイル（/media/）を、登録したブラウザーに配る。"
    preserves = [
        ref.invariant("plugin_files_for_registered_browsers")
        ref.invariant("session_files_never_run_on_the_hub_origin")
    ]
    uses = [
        ref.component("access")
        ref.component("foundation")
        ael.Use(ref.component("relay")) {purpose = "media が、作業のサーバーにファイルを少しずつ求める（media.get）。"}
        ref.component("hub_data")
    ]
    forbids = [
        ael.Forbid(ref.component("laravel_go")) {per = [ref.decision("net_http_beside_laravel_go")]}
        ael.Forbid(ref.component("application")) {per = [ref.decision("serve_composes_the_server")]}
    ]
}

impl.Bind(ref.component("served_files")) {
    owns = [
        impl.glob("go/internal/files/**")
        impl.glob("go/internal/media/**")
    ]
}

ael.Component("updates") {
    title = "版の更新"
    statement = "更新の系列に沿って新しい版を調べ、リリースを確かめて入れ、試しの期間を経て切り替えるか、前の版に戻す。"
    satisfies = [ref.requirement("updates_itself")]
    preserves = [
        ref.invariant("releases_are_checked_before_use")
        ref.invariant("failed_update_goes_back")
    ]
    uses = [
        ref.component("hub_data")
        ref.component("access")
        ref.component("foundation")
        ref.component("installation")
        ael.Use(ref.component("relay")) {purpose = "更新の途中であることと、ついて来られない gasho-daemon の一覧を、中継の型で受け渡す。"}
        ref.component("laravel_go")
    ]
}

impl.Bind(ref.component("updates")) {
    owns = [
        impl.glob("go/internal/channel/**")
        impl.glob("go/internal/latest/**")
        impl.glob("go/internal/release/**")
        impl.glob("go/internal/selfupdate/**")
        impl.glob("go/internal/webrelease/**")
    ]
}

ael.Component("installation") {
    title = "入れ方とサービス"
    statement = "版ごとのフォルダーの置き方、install.sh からの gasho-hub install、systemd・launchd のサービスを扱う。"
    satisfies = [ref.requirement("updates_itself")]
    uses = [
        ref.component("updates")
        ael.Use(ref.component("application")) {purpose = "更新の前に、hub.db を読み取り専用で開いて写しを取る（DatabaseCopier）。"}
        ref.component("access")
        ref.component("foundation")
    ]
}

impl.Bind(ref.component("installation")) {
    owns = [
        impl.glob("go/internal/install/**")
        impl.glob("go/internal/installer/**")
        impl.glob("go/internal/service/**")
    ]
}

ael.Component("notifications") {
    title = "Web Push"
    statement = "Web Push を求めたブラウザーの購読と VAPID の鍵を hub.db に持ち、通知を送る。"
    uses = [
        ref.component("access")
        ref.component("foundation")
        ref.component("laravel_go")
    ]
}

impl.Bind(ref.component("notifications")) {
    owns = [impl.glob("go/internal/push/**")]
}

ael.Component("release_tooling") {
    title = "ビルドとリリースの道具"
    statement = "CI とリリースで使う TypeScript の道具（tarball の作成・署名・次の版の算出・確かめ）を持つ。"
}

impl.Bind(ref.component("release_tooling")) {
    owns = [impl.glob("scripts/**")]
}

ael.Component("install_worker") {
    title = "install.sh の配信"
    statement = "Cloudflare Workers で install.sh と最新の版の置き場所を配り、gasho-hub を入れる入口になる。"
    satisfies = [ref.requirement("updates_itself")]
}

impl.Bind(ref.component("install_worker")) {
    owns = [impl.glob("infra/install/**")]
}

ael.Component("laravel_go") {
    title = "Laravel Go"
    statement = "Gasho サーバーのアプリの土台で、DB・マイグレーション・ルーティング・console・HTTP のクライアントを与える。"
    external = True
}

impl.Bind(ref.component("laravel_go")) {packages = ["go.laravel.com"]}
