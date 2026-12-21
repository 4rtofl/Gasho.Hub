import ael
import ael.ref

# 今のコンポーネントの境界を決めた理由。決めた Issue を description に書く。

ael.Decision("net_http_beside_laravel_go") {
    title = "Laravel Go の外の net/http"
    statement = "WebSocket の受け口・ファイルの配信・タイマー・設定と登録の秘密は、Laravel Go に依らない素の net/http と Go で書く。"
    description = "決めた Issue：4rtofl/Gasho.Hub#13（gasho-hub を Laravel Go で作る）。Laravel Go のアプリは DB・マイグレーション・/api/・コマンドだけを持ち、ほかは server がその前か横に置く。"
    rationale = "Laravel Go は WebSocket を Reverb（Pusher の protocol）でしか出さず、自前の WebSocket のコードは内部にある。Ticks は App.Serve の中でしか動かない。中継の protocol と、TypeScript 版・Rust 版と同じふるまいを保つには、そこを Laravel Go の外に置くしかない。"
    governs = [
        ref.component("websocket")
        ref.component("served_files")
        ref.component("access")
        ref.component("foundation")
        ref.component("application")
    ]
    motivated_by = [ref.requirement("relay_between_devices")]
    rejected_alternatives = {
        laravel_reverb = "中継の protocol は Pusher の protocol ではなく、gasho-daemon・gasho-web・Senju を作り直すことになる。"
        laravel_ticks = "Ticks は App.Serve の中でしか始まらず（startTicks は外に出ていない）、gasho-hub は自前の http.Server で動かすので、タイマーが動かない。"
    }
}

ael.Decision("serve_composes_the_server") {
    title = "組み立ては server だけ"
    statement = "Laravel Go のアプリ・中継・ファイルの配信・タイマーを 1 つの http.Server に組むのは server だけで、server を動かすのは cli だけにする。"
    description = "決めた Issue：4rtofl/Gasho.Hub#13。Rust 版の src/serve.rs の形を移した。アプリ・中継・データ・プラグインは、自分の前に何があるかを知らない。"
    rationale = "App.Serve はアプリだけを持つサーバーを自分で作り、中継とファイルの配信を前に置けない。組み立てを 1 か所に集めれば、入口の順（送り元の許可・Origin・中継・API・ファイル）を 1 か所で読める。"
    governs = [
        ref.component("server")
        ref.component("application")
        ref.component("relay")
        ref.component("hub_data")
        ref.component("plugins")
        ref.component("served_files")
        ref.component("access")
    ]
    rejected_alternatives = {
        laravel_app_serve = "App.Serve はアプリを唯一のハンドラーにしたサーバーを作り、Laravel Go 自身の Ticks も動かすので、中継とファイルの配信を前に置けない。"
    }
}

ael.Decision("features_below_the_relay") {
    title = "中継は機能の上に立つ"
    statement = "中継は、hub.db のデータ・プラグイン・設定と登録の上に立ち、それらは中継を import しない。"
    description = "決めた Issue：4rtofl/Gasho.Epic#1200（AEL の初稿で、今のコードの依存の向きを決まりにした）。中継が持つ行（machines・events・notifications など）の読み書きも、store に置く。"
    rationale = "hub.db のデータとプラグインは、中継と API の両方から使う。下の層が中継を知ると、protocol を変えるたびに、データやプラグインの変更が要るようになる。"
    governs = [ref.component("relay"), ref.component("hub_data"), ref.component("plugins"), ref.component("access")]
    motivated_by = [ref.requirement("relay_between_devices"), ref.requirement("hub_db_across_versions")]
}

ael.Decision("websocket_is_transport_only") {
    title = "WebSocket は運ぶだけ"
    statement = "WebSocket の受け口は、接続を受けて閉じるまで回すだけにし、何を話すかは中継に任せる。"
    description = "決めた Issue：4rtofl/Gasho.Hub#13。ライブラリーは github.com/coder/websocket。"
    rationale = "受け口が中継を知ると、protocol と接続の扱いが混ざり、接続の扱い（読み書きの待ち・閉じ方）を中継と別に確かめられなくなる。"
    governs = [ref.component("websocket"), ref.component("relay")]
}

ael.Decision("foundation_is_a_leaf") {
    title = "下回りは葉"
    statement = "ログ・版・タイマー・ポート・自分の印は、Gasho サーバーのほかのパッケージを import しない葉にする。"
    description = "決めた Issue：4rtofl/Gasho.Epic#1200（AEL の初稿で、今のコードの形を決まりにした）。"
    rationale = "どのパッケージも使う下回りが上の層を import すると、Go の import の循環になるか、上の層の状態（hub.db・中継）を下回りに持ち込むことになる。"
    governs = [ref.component("foundation")]
}
