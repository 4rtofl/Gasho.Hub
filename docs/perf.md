<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

# 性能の測定の結果

Go 版と C# 版の gasho-hub を、`tests/perf` で同じマシンで測った結果です（4rtofl/Gasho.Epic#788、4rtofl/Gasho.Hub#219）。測り方と 12 の項目は [development.md](development.md) の「性能の測定」にあります。移すかどうかは、この結果を見て別の Issue で決めます。

<!-- 測った結果は、runner と手元で測ってから足す。 -->

## これまでの値

### 前回の Go 版（4rtofl/Gasho.Hub#13、2026-12-04）

Go に決めたときに、中継の芯だけを移した Go 版（`a6ab97d`、`-trimpath -ldflags='-s -w'`）を、8 コアの Linux で 5 回ずつ測った中央値です（[比べた結果](https://github.com/4rtofl/Gasho.Hub/issues/13#issuecomment-7408364024)）。測っているあいだの load average は中央値 1.54。そのときの `tests/perf` は 7 つの項目だけで、負荷の量と測り方も今とは違うので、今の値とはそのまま比べられません。

| 項目 | Go 版 |
|---|---:|
| `startMs` | 29 |
| `idleRssKb` | 29608 |
| `rttP50Ms` | 0.17 |
| `rttP99Ms` | 0.33 |
| `eventsPerSec` | 5946 |
| `bigP50Ms` | 117 |
| `peakRssKb` | 113168 |
| バイナリ（linux-x64） | 36.1 MB |

### Go 版どうしの揺れ（4rtofl/Gasho.Hub#207）

`--a` と `--b` に同じ Go 版（1.27.4、`e6c6433` と同じ `go/`）を渡して測ったものです（[4rtofl/Gasho.Epic#788 のコメント](https://github.com/4rtofl/Gasho.Epic/issues/788#issuecomment-7721743928)）。同じものどうしなので、5 回の幅と中央値の差が、そのマシンの揺れの目安になります。3 か所とも、揺れを越える差の印は付きませんでした。「幅 ÷ 中央値」は、5 回のいちばん大きい回と小さい回の差を中央値で割ったもの（a・b）です。

| 項目 | 手元（ほかのセッションあり） | runner linux-x64 | runner darwin-arm64 |
|---|---:|---:|---:|
| `startMs` | 55 %・58 % | 46 %・16 % | 107 %・100 % |
| `idleRssKb` | 1 %・1 % | 0 %・1 % | 5 %・6 % |
| `rttP50Ms` | 55 %・36 % | 9 %・9 % | 50 %・47 % |
| `rttP99Ms` | 87 %・46 % | 35 %・25 % | 129 %・114 % |
| `eventsPerSec` | 60 %・26 % | 7 %・4 % | 50 %・78 % |
| `bigP50Ms` | 39 %・10 % | 10 %・10 % | 71 %・62 % |
| `peakRssKb` | 8 %・21 % | 11 %・12 % | 23 %・9 % |
| `cpuMs` | 15 %・5 % | 5 %・5 % | 42 %・38 % |
| `connectP99Ms` | 67 %・19 % | 26 %・13 % | 331 %・67 % |
| `apiReqPerSec` | 81 %・37 % | 4 %・4 % | 75 %・27 % |

### C# 版の試作（4rtofl/Gasho.Hub#205）

中継やプラグインの中身がまだ無い C# 版の試作を、runner で測ったものです（[4rtofl/Gasho.Epic#788 のコメント](https://github.com/4rtofl/Gasho.Epic/issues/788#issuecomment-7722301697)）。起動は 7 回の中央値で、linux-x64 は 2 回の run の幅です。

| ビルド | 大きさ | 起動から `/api/health` まで | そのときのメモリ（RSS） | `/api/health` の往復（p50） |
|---|---:|---:|---:|---:|
| Go（linux-x64） | 37.5 MB | 17〜22 ms | 34.1〜34.2 MB | 0.227〜0.293 ms |
| C# .NET 11（linux-x64、glibc） | 9.4 MB | 22〜27 ms | 21.5〜21.8 MB | 0.145〜0.224 ms |
| C# .NET 11（linux-musl-x64、静的） | 15.0 MB | 21〜26 ms | 18.6〜18.7 MB | 0.144〜0.216 ms |
| Go（osx-arm64） | 35.5 MB | 31 ms | 32.0 MB | 0.135 ms |
| C# .NET 11（osx-arm64） | 9.3 MB | 23 ms | 15.9 MB | 0.217 ms |
