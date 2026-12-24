import ael
import ael.impl
import ael.ref

# gasho-hub が何を果たし、何を必ず守るか。

ael.Requirement("relay_between_devices") {
    title = "機器の間の中継"
    statement = "登録した gasho-daemon・ブラウザー・Senju は、Gasho サーバーを通して、セッションとイベントと画面の指示を受け渡せる。"
}

ael.Requirement("hub_db_across_versions") {
    title = "版をまたぐ hub.db"
    statement = "新しい版の gasho-hub は、前の版（TypeScript 版・Rust 版も含む）が書いた hub.db を、行を失わずに開いて使い続けられる。"
}

ael.Requirement("plugins_from_the_catalog") {
    title = "目録からのプラグイン"
    statement = "利用者は、GashoPlugins の目録にあるプラグインを、画面から入れ、更新し、外せる。"
}

ael.Requirement("updates_itself") {
    title = "自分で更新する"
    statement = "install.sh で入れた gasho-hub は、新しい版に切り替わり、だめなら前の版に戻る。"
}

ael.Invariant("hub_db_opens_only_where_safe") {
    title = "hub.db を壊さずに開く"
    category = "consistency"
    statement = "マイグレーションは user_version を 7 より下げず、自分の schema より新しい min_schema の hub.db は、変えずに開くのを断る。"
    description = "user_version が 2 より下だと、TypeScript 版の gasho-hub が machines・events・notifications を捨てる（4rtofl/Gasho.Hub#4）。表や列を消す・変える変更は、min_schema を上げる。"
    scope = [ref.component("hub_data")]
}

impl.Bind(ref.invariant("hub_db_opens_only_where_safe")) {
    verified_by = [
        impl.symbol("TestNoMigrationLeavesUserVersionBelow7OrLowersIt", file = "go/internal/hubdb/hubdb_test.go", purpose = "空の hub.db と schema 7 の hub.db に、マイグレーションを 1 つずつ当て、user_version が 7 より下にも、前より下にもならないことを確かめる。")
        impl.symbol("TestADatabaseOnlyANewerGashoHubMayOpenIsRefusedAndLeftAsItWas", file = "go/internal/hubdb/hubdb_test.go", purpose = "min_schema を自分の schema より上にした hub.db が、エラーで断られ、表と行の数が変わらないことを確かめる。")
        impl.symbol("TestATableOrColumnGoneOrChangedNeedsMinSchemaRaised", file = "go/internal/hubdb/hubdb_test.go", purpose = "tests/schema の各リリースの schema と比べ、表や列が消えた・変わったときに min_schema が上がっていることを確かめる。")
    ]
    unverified = [impl.Gap {reason = "Go 版が移した hub.db を、古い TypeScript 版・Rust 版の gasho-hub が実際に開く試験は無い。開けるかは、user_version と min_schema の決まりから推すだけ。"}]
}

ael.Invariant("plugin_archive_stays_contained") {
    title = "プラグインの書庫を外へ広げない"
    category = "security"
    statement = "絶対パス・..・リンク・ふつうでないファイルを含むか、上限を超えるプラグインの書庫は、一部も読まずに丸ごと断る。"
    scope = [ref.component("plugins")]
}

impl.Bind(ref.invariant("plugin_archive_stays_contained")) {
    verified_by = [
        impl.symbol("TestReadReadsFilesAndFoldersAndRefusesLinksOddPathsAndArchivesOverTheLimits", file = "go/internal/tgz/tgz_test.go", purpose = "/etc/passwd・../up.js・シンボリックリンク・ハードリンク・FIFO・同じ名前・大きすぎ・多すぎの書庫が、それぞれエラーになることを確かめる。")
    ]
    unverified = [impl.Gap {reason = "この試験は tgz.Read が断ることだけを見る。plugins が受け取ったファイルを、入れる先のフォルダーの中だけに書くことは、ここでは確かめない。"}]
}

ael.Invariant("session_files_never_run_on_the_hub_origin") {
    title = "セッションのファイルを走らせない"
    category = "security"
    statement = "/media/ は、画像と動画のほかを attachment で返し、セッションの HTML などのページが Gasho サーバーの origin で動かないようにする。"
    description = "4rtofl/Gasho.Epic#73 で決めた。attachment のときは Content-Security-Policy を default-src 'none'; sandbox にし、X-Content-Type-Options を nosniff にする。"
    scope = [ref.component("served_files")]
}

impl.Bind(ref.invariant("session_files_never_run_on_the_hub_origin")) {
    verified_by = [
        impl.symbol("TestDispositionIsInlineOnlyForImagesAndVideosNotToBeDownloaded", file = "go/internal/media/media_test.go", purpose = "text/html を含む画像・動画でないファイルが attachment と sandbox の CSP で返り、画像と動画だけが inline になることを確かめる。")
    ]
}

ael.Invariant("plugin_files_for_registered_browsers") {
    title = "プラグインのファイルは登録した機器だけに"
    category = "security"
    statement = "/plugins/ のファイルは、登録したブラウザーにだけ返し、登録の無い要求には 401 を返す。"
    scope = [ref.component("served_files"), ref.component("server")]
}

impl.Bind(ref.invariant("plugin_files_for_registered_browsers")) {
    verified_by = [
        impl.symbol("TestAPluginsFilesGoToRegisteredBrowsersOnly", file = "go/internal/files/plugins_test.go", purpose = "登録の判定を差し替えて、component を求める要求が、cookie の無いとき 401、判定の失敗のとき 500、パスの外へ出るとき 404 になり、前に web.js があった所も、登録の無い要求には 401、登録したブラウザーには 404 になることを確かめる。")
        impl.symbol("TestABrowserThatOpensTheGashoServerIsShownWhereGashoWebIs", file = "go/internal/serve/serve_test.go", purpose = "組み上げたサーバーで、cookie の無い /plugins/ の要求が、component でも、前に web.js があった所でも 401 になることを確かめる。")
    ]
}

ael.Invariant("only_allowed_networks_connect") {
    title = "許した送り元だけがつなぐ"
    category = "security"
    statement = "GASHO_ALLOW_NETS で許したネットワーク（既定は LAN）の外からの要求は、どの入口でも 403 で断る。"
    scope = [ref.component("access"), ref.component("server")]
}

impl.Bind(ref.invariant("only_allowed_networks_connect")) {
    verified_by = [
        impl.symbol("TestOnlyTheAllowedNetworksMayConnect", file = "go/internal/serve/allow_test.go", purpose = "既定の許可で、ループバック・LAN・リンクローカルが通り、8.8.8.8・2001:db8::1・読めない送り元が 403 になることを確かめる。")
        impl.symbol("TestAllowListLanByDefaultTailscaleOnRequestPublicAddressesRefused", file = "go/internal/netallow/netallow_test.go", purpose = "許可の一覧が、既定で LAN、求めたときだけ Tailscale を含み、公のアドレスを含まないことを確かめる。")
    ]
    unverified = [impl.Gap {reason = "試験は Allow で包んだハンドラーを直に呼ぶ。serve.go で Allow がサーバーのハンドラー全体（/api/・/ws/・/plugins/・/media/）を包むことは、試験で確かめない。"}]
}

ael.Invariant("self_mark_is_never_told") {
    title = "自分の印を明かさない"
    category = "security"
    statement = "自分を見分ける印は起動ごとに作ってメモリーだけに置き、印つきの問いへの /api/health の答えにも出さない。"
    description = "4rtofl/Gasho.Hub#36 で決めた。印を持たない相手は、答えから、推した印が違ったことしか分からない。"
    scope = [ref.component("foundation"), ref.component("server")]
}

impl.Bind(ref.invariant("self_mark_is_never_told")) {
    verified_by = [
        impl.symbol("TestTheMarkIsRandomAndAskedWithOnly", file = "go/internal/hubself/hubself_test.go", purpose = "印が 64 文字で、同じ印のときだけ自分への問いと見なすことを確かめる。")
        impl.symbol("TestThisGashoServerIsToldItIsItselfOnlyWithItsMark", file = "go/internal/serve/allow_test.go", purpose = "許していない送り元でも印つきの /api/health だけが self を答え、その答えに印が含まれないことを確かめる。")
    ]
}

ael.Invariant("slow_screen_is_cut_not_waited_for") {
    title = "遅れた画面を待たない"
    category = "liveness"
    statement = "書き出しが大きく遅れたブラウザーの接続は切り、ほかの画面への中継を止めない。切られた画面は、つなぎ直すと snapshot で追いつく。"
    scope = [ref.component("relay")]
}

impl.Bind(ref.invariant("slow_screen_is_cut_not_waited_for")) {
    verified_by = [
        impl.symbol("TestAScreenFarBehindIsCutAndCatchesUpFromItsSnapshot", file = "go/internal/relay/slow_test.go", purpose = "読まない画面が切られ、その間もほかの画面に一覧が届き、つなぎ直した画面が最新の一覧を snapshot で受けることを確かめる。")
        impl.symbol("TestAScreenReadingALargePageSlowlyIsNotCut", file = "go/internal/relay/slow_test.go", purpose = "大きなページをゆっくり読む画面は、切られないことを確かめる。")
    ]
}

ael.Invariant("releases_are_checked_before_use") {
    title = "確かめてから使うリリース"
    category = "security"
    statement = "落としたリリースは、manifest の大きさと SHA-256 に合い、全部がそろうまで、current を切り替えない。"
    scope = [ref.component("updates")]
}

impl.Bind(ref.invariant("releases_are_checked_before_use")) {
    verified_by = [
        impl.symbol("TestADownloadIsCheckedAgainstItsSizeAndSHA256", file = "go/internal/release/release_test.go", purpose = "大きさが多い・少ない、SHA-256 が違う tarball が、それぞれエラーになることを確かめる。")
        impl.symbol("TestAnUnpackStaysInItsFolder", file = "go/internal/release/release_test.go", purpose = "../x・/x・外を指すリンク・FIFO、作ったリンクを通って外へ出る書庫を、開かずに断ることを確かめる。")
        impl.symbol("TestCurrentIsNeverSwitchedToAVersionThatIsNotWhole", file = "go/internal/selfupdate/selfupdate_test.go", purpose = "そろっていない版には current を切り替えないことを確かめる。")
    ]
    unverified = [impl.Gap {reason = "大きさや SHA-256 が合わなかったとき、落とした途中のファイルが置き場所に残らないことは、試験で確かめない。"}]
}

ael.Invariant("failed_update_goes_back") {
    title = "だめな更新は前の版に戻る"
    category = "safety"
    statement = "試しの期間に確かめを終えずに終わった版は、次の起動で current を前の版に戻し、その理由を残す。"
    scope = [ref.component("updates")]
}

impl.Bind(ref.invariant("failed_update_goes_back")) {
    verified_by = [
        impl.symbol("TestAStartCountsOnceOnTrialAndGoesBackAfterThat", file = "go/internal/selfupdate/selfupdate_test.go", purpose = "試しの版の 1 回目の起動は数え、2 回目の起動で戻すと判断することを確かめる。")
        impl.symbol("TestAVersionOnTrialThatEndedGoesBackToTheTypeScriptOneWithWhy", file = "go/internal/selfupdate/selfupdate_test.go", purpose = "試しの版が終わったあとの起動で current が前の版になり、rollback.json に理由が残ることを確かめる。")
    ]
}
