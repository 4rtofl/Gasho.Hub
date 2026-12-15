<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# C# 版の gasho-hub

Go 版の gasho-hub（`go/`）を、C# と NativeAOT に移したものです（4rtofl/Gasho.Epic#788）。まだリリースに入れていません（`release.yml` と `scripts/release.ts` は `go/` をビルドする）。

手本は Go 版のコードと試験で、基準のコミットは `e6c6433` です。そのあとの Go 版の変更は、`0b26329` まで入れてあります（4rtofl/Gasho.Hub#218）。Go 版にあるふるまい・文言・JSON のキーの並び・エラーの文はそのまま写し、Go 版に無いものは足しません。

## ビルドと試験

.NET の SDK は `global.json` の版（11.0.101 以降の 11.0）を使います。

```sh
dotnet build csharp                 # 警告はすべてエラー
dotnet test csharp                  # xUnit v3（Microsoft.Testing.Platform）
dotnet test csharp --filter-class 'Gasho.Hub.Tests.Store.*'   # 一部だけ
dotnet publish csharp/src/GashoHub -c Release -r linux-x64 -o out   # NativeAOT。clang と zlib1g-dev が要る
```

- NativeAOT の publish は、trim と AOT の警告が 0 であることを CI の `csharp` の job が確かめます。試作の測定は `csharp (probe)` の job が出します（失敗しても job は通る）。
- SQLite（e_sqlite3）は、バイナリに静的にリンクします。
  - Linux：SQLitePCLRaw.lib.e_sqlite3 の `libe_sqlite3.a` を使います。
  - macOS：そのパッケージには dylib しか無いので、`scripts/sqlite-static.sh` が同じ版・同じオプションでビルドし、`-p:SqliteStaticLibrary=<.a>` で渡します。
- `-p:GashoTargetFramework=net10.0` で、.NET 10 でもビルドできます（CI が 11 と比べるため）。
- 版は Go 版の `go/internal/version/version.go` の版、Beta 機能の一覧は Go 版の `go/internal/beta/features.json` を、ビルドのときに読みます。`-p:GoVersion=<版>` と `-p:BetaFeaturesFile=<ファイル>` で、ほかのものを渡せます（突き合わせの試験の `npm run parity:build-csharp` が使う）。
- 手元で `gasho-hub start` を試すときは、Go 版と同じく、`HOME`・`GASHO_DB`・`GASHO_HUB_PORT` を一時フォルダーと別のポートに向けます。

CI で使うスクリプト：

- `scripts/check-db.sh <Go 版> <C# 版>`：Go 版が作った hub.db を C# 版で開き、Go 版に戻しても開けるか。C# 版が作った hub.db を Go 版で開けるか。表・migrations・`user_version` が Go 版と同じか。
- `scripts/measure.py <名前>=<バイナリ> ...`：大きさ、起動から `/api/health` が答えるまでの時間、そのときのメモリ、`/api/health` の往復の時間。
- `scripts/sqlite-static.sh <フォルダー>`：macOS 用の `libe_sqlite3.a`。
- `scripts/probe-system.sh <名前> <バイナリ>`：つながるライブラリ、求める glibc の版、実行時に読むライブラリ（Linux の .NET は暗号に OpenSSL を読む）、`$DISTROS` のどのディストリで起動するか。
- `scripts/publish-in.sh <出し先> <publish の引数>`：コンテナーの中で、runner の bin・obj を使わずに publish する。

手元で流すスクリプト：

- `scripts/record-service-files.sh`：Go 版が書く常駐の設定（systemd の unit と launchd の plist）を、`tests/GashoHub.Tests/Service/testdata` に録る。C# 版の試験は、それと 1 バイトずつ比べる。`go test` の `-overlay` で、Go 版の試験として `scripts/record-service-files.go` を流すので、`go/` のファイルは変えない。Go 版の service が変わったら録り直す。

## リリースの形（tarball）

C# 版も、Go 版と同じ形の tarball・`manifest.json`・`install.sh` にできます。環境変数 `GASHO_HUB_IMPL=csharp` を付けると、`scripts/native.ts` が C# 版を NativeAOT で publish し（`-c Release`、そのマシン向けだけ。macOS は `GASHO_SQLITE_STATIC` に `libe_sqlite3.a` を渡す）、`scripts/pack.ts` と `scripts/next-release.ts` がそれを詰めます。リリース（`release.yml`）は、今までどおり Go 版だけを詰めます。

```sh
GASHO_HUB_IMPL=csharp node scripts/native.ts        # native/<マシン>/gasho-hub
GASHO_HUB_IMPL=csharp node scripts/pack.ts          # dist/release
GASHO_HUB_IMPL=csharp node scripts/next-release.ts 1.2.0 --platform linux-x64   # dist/releases/1.2.0
```

CI の `install.sh (csharp, linux-x64)` の job は、この tarball を `scripts/check-release.ts` で確かめ、`scripts/check-install.sh` で入れます。`update (csharp, linux-x64)` の job は、Go 版の 1.1.0 から、この C# 版（1.2.0 として作る）への更新を `scripts/check-update.sh` で確かめます。

## フォルダーと名前空間

- Go のパッケージごとに、フォルダーを分けます。
  - 本体：`src/GashoHub/<Package>/`。名前空間は `Gasho.Hub.<Package>`。
  - 試験：`tests/GashoHub.Tests/<Package>/`。名前空間は `Gasho.Hub.Tests.<Package>`。
  - `<Package>` は Go のパッケージ名を Pascal にしたものです（`hubdb` は `HubDb`、`ws` は `Ws`）。
  - 例：`go/internal/store/relay.go` は `src/GashoHub/Store/Relay.cs` に、`relay_test.go` は `tests/GashoHub.Tests/Store/RelayTests.cs` に写します。
- ファイルの先頭のコメントに、写した元の Go のファイルを書きます。
- Go 版が使う外のパッケージは、同じ形で写します。
  - Go の標準ライブラリ：`Go/`（名前空間 `Gasho.Hub.Go`。`Directory.Build.props` が、すべてのファイルに読み込む）。`errors`・`strings`・`strconv`・`filepath`・`os`・`utf8`・`slog`・`fmt`・`http`・`runtime`・`syscall` があります。`syscall` は libc を呼び、バイナリはそれをリンクのときに結びます（DirectPInvoke）。
  - `encoding/json`：`Json/`。Go 1.27 の v2 と同じ文字の escape と数の書き方にします。
  - `go.laravel.com/db`：`Db/`。
  - `github.com/coder/websocket`：`WebSocket/`。

## 型の写し方

- Go のパッケージは、パッケージと同じ名前の、小文字の static class にします（`store`、`config`、`ws`、`db`）。関数はその static のメンバーに、型はその中に入れ子にします。こうすると、呼び出しが Go と同じ形で読めます（`store.CreateDevice(ctx, ...)`、`config.Config`、`db.DB`、`json.RawMessage`）。CS8981（小文字の型の名前）は `Directory.Build.props` で抑えています。
- 名前は Go のままにします。公開するものは Go と同じく大文字で、パッケージの中だけのものは小文字の `internal` にします。
- Go の型は、次のように写します。

| Go | C# |
|---|---|
| `type X string`（`const` の値を持つ） | `readonly record struct X(string Value)` と、`static readonly` の値（`store.Browser`、`channel.Beta`） |
| `type X int` と `iota` | `enum` と、`const` の別名（`ws.Daemon`） |
| `struct`（値で渡す） | `record struct`。JSON にするものは、キーを `[JsonPropertyName]` で Go の名前と並びにする |
| `(T, bool)` | `T?`（無ければ `null`） |
| `(T, error)` | `T` を返し、失敗は投げる |
| `error`（`errors.New` の sentinel や、エラーの型） | `GoError` を継ぐ、入れ子の例外の型。`errors.Is` と `errors.As` で見分ける |
| `interface` | `interface`。関数 1 つなら `delegate` |

- JSON は、reflection を使いません（NativeAOT）。`JsonSerializerContext` を作るか、`json.Marshaler` を実装します。

## ctx とエラー

- Go の `ctx` には、2 つの役があります。C# では分けて渡します。
  - データベース：DB を使う関数は `db.DB ctx` を受けます（hub.db、またはトランザクションの中の DB）。
  - 止める知らせ：ネットワークの処理は `CancellationToken` を受けます。
- エラーは、Go の文と同じ文の例外にします。Go 版が返すエラーの文を、そのまま `Message` にします。

## ほかの作業の受け持ち（stub）

ほかの作業が中身を書くものは、公開の型と関数の形だけを置き、中身を `NotImplementedException` にしています。

```cs
/// <summary>Keeps the channel in hub.db.</summary>
public static void Set(db.DB ctx, Channel c) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");
```

- 例外の文は、受け持ちの sub-issue です。`grep -rn 'Gasho.Hub#209' csharp/src` で、受け持ちの残りが見つかります。
- 中身を書くときは、形を Go 版に合わせて直してかまいません。形を変えたら、呼ぶ側も同じ PR で直します。

## 中継（relay）の骨組み

中継の骨組み（4rtofl/Gasho.Hub#221）は、`src/GashoHub/Relay/` の次のファイルです。中継の機能（#208・#214・#215 など）は、ほかのファイルに触れずに、自分のファイルで足します。

- `Relay.cs`：閉じるときのコード、Sources、中継の状態、イベントを 1 つずつ順に受けるループ、送るもの（send・broadcast・close と flush）。
- `Conn.cs`：接続と、接続ごとの writer（1 つのメッセージを待つのは 200 ms まで）、読み取り（parse）。
- `Daemon.cs`：gasho-daemon のメッセージの受け口、hello と welcome、閉じたとき。
- `Client.cs`：ブラウザーのメッセージの受け口、snapshot、閉じたとき、取り消した端末。
- `Table.cs`：登録の表。

中継の芯（4rtofl/Gasho.Hub#208）は、骨組みの `Daemon.cs`・`Client.cs` に Go の daemon.go・client.go の残りを足したものと、`Sessions.cs`・`Follow.cs`・`Watch.cs`・`Notify.cs`・`Writes.cs`（Go の同じ名前のファイル）です。登録の表に無いブラウザーのメッセージは、Go の `default` と同じく、`Client.cs` の `clientCommand` がコマンドとして確かめ、gasho-daemon へ中継します。

機能を足すときの決まりは、次のとおりです。書き方の例は `Table.cs` の頭のコメントにあります。

- **メッセージの種類**は、登録の表に足します。自分のファイルで `internal static readonly bool <名前>Taken = Daemon(static (h, d) => ..., "<種類>");`（ブラウザーからのものは `Client`）と書きます。同じ種類を 2 度登録すると、Hub を最初に使うときに例外になります。
- **骨組みの決まった段**（New・hello・snapshot・接続が閉じたとき・端末を取り消したとき）でする処理は、骨組みが Go と同じ順に呼ぶ部分メソッド（`partial void helloChannel(conn c);` など）の中身として、自分のファイルに書きます。書かないうちは何もしません。どの部分メソッドも、doc コメントに、Go のどの関数か、どの作業が書くかがあります。
- 機能が持つ状態（Go の Hub や conn のフィールド）は、自分のファイルの `partial class Hub`・`partial class conn` に置きます。
- Go の関数・定数・フィールドは、Go でそれがあるファイルを写した C# のファイルに、1 か所だけ書きます。

## 試験

- Go 版の試験は、名前もそのまま写します（`TestTheRecordsOfOperationsAreReadThroughTheirIndex` は `[Fact] public void TestTheRecordsOfOperationsAreReadThroughTheirIndex()`）。表で回す試験は `[Theory]` にします。
- 試験の部品は `tests/GashoHub.Tests/` の直下にあります。
  - `Testing.cs`：Go の `testing.T` の代わり（`t.TempDir()`、`t.Setenv()`）。環境変数を変える試験は `[Collection(EnvCollection.Name)]` を付け、並べて流しません。
  - `Servers.cs`：Go の `httptest.Server` の代わり。`serve.server` と同じ Kestrel で動かします。
- 待つ処理には、`TestContext.Current.CancellationToken` を渡します（xUnit1051）。
- 常駐の試験（`Service/`）は、本物の `systemctl --user` を呼びません。unit は `scripts/fake-systemd/`（Node.js 24 以上）で動かし、その前に PATH の `systemctl` が fake-systemd のものかを確かめます。Node.js 24 が無いと、手元では飛ばし、CI（`CI` の環境変数があるとき）では落ちます。

## Go 版と違うところ

.NET か Kestrel が先に答えるところで、Go 版と違います。

- WebSocket のテキストのメッセージで、.NET は UTF-8 として正しいかを確かめます（Go 版は確かめない）。
- Kestrel は、パスの `..` や `.` を、ハンドラーに渡す前に正規化します。
- ポートを開けないときのエラーの文は、Go の `net.Listen` ではなく、.NET の `SocketException` の文です。
- 命令がシグナルで終わったとき、Go 版は「signal: 15」と書きますが、C# 版は「exit status: 143」と書きます。.NET は、シグナルで終わったことを、終了コード（128 にシグナルの番号を足したもの）と分けて伝えません。
- ファイルのエラーの文（Go の `*os.PathError` の後ろの文）は、.NET が errno を残さないものだけ違います。ファイルを開くときの ENOTDIR は「no such file or directory」に、フォルダーをファイルとして開いたときは「permission denied」になります（`syscall.ErrorText`）。
- プラグインのフォルダーを読むとき、リンクでもフォルダーでもないもの（FIFO・ソケット・デバイス）も普通のファイルとして読みます（Go 版は普通のファイルだけを読む）。.NET がそれらを普通のファイルと見分けないためです。長さ 0 のものは開かずに空のファイルとして読むので、FIFO を開いて止まることはありません。
- リリースや gasho-web に尋ねて届かなかったときの文（release・latest・webrelease）は、Go の `Get "…": dial tcp …: connect: connection refused` の終わりの、システムの文（`connection refused`）だけです。ほかの失敗は .NET の `HttpRequestException` の文です。時間切れは、Go と同じ `context deadline exceeded` です。
- webrelease・selfupdate が動かす子のプロセス（gasho-web・入れた版の gasho-hub）がシグナルで終わったとき、Go は `signal: killed` と言いますが、.NET は終了コード（128 ＋ シグナルの番号）しか知らないので、`exit status 137` のようになります。時間切れでこちらが止めたときは、Go と同じ文です。
