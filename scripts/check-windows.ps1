# SPDX-FileCopyrightText: 2027 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# Checks gasho-hub on Windows as a machine has it, with the files of two releases (4rtofl/Gasho.Hub#469): what
# check-install.sh and check-update.sh check on Linux and macOS. CI runs it (.github/workflows/ci.yml, the job
# "install (windows-x64)"); it installs into the folders, the registry and the PATH of the user who runs it. A runner
# cannot sign out and in again: what the sign-in starts is read from the registry, and started as it stands there.
#
#   1  the release's .exe, run: versions\<from>\, current, the PATH, what the sign-in starts; the service answers, on
#      this machine and on its address of the LAN, and it is said how to get a registration code
#   2  everything of gasho-hub ended, and the registry's command started: it answers again, once however often it is run
#   3  a screen registers, as Gasho.GPUI does; it stays registered through 4-9
#   4  a plugin with a hub part, from a folder with a space and Japanese in its name: the part runs and answers
#   5  another user of the machine who reads what holds the registrations, or the run log, is refused
#   6  update from Gasho to a release that does not match its manifest.json: nothing changes
#   7  update to <to>, told to fail as it starts: <from> runs again, and says why
#   8  update to <to>: confirmed, with the registration, the plugin and the database from before
#   9  uninstall: what starts with the sign-in and the files are gone, the database, the plugins and the run log are not;
#      installed again, the screen is registered still
#   10 installed in a folder of the user's that others use too (GASHO_HUB_HOME): who may open it and its files stays as it
#      is, another user can neither read nor change what gasho-hub puts there, and uninstalled, only that is gone
#
#   pwsh scripts/check-windows.ps1 <releases> <from> <to> <hub part>
#
# <releases> holds <version>\ with the files of pack.ts; <hub part> is the tests' hub part (plugin-host.ts probe). With
# GASHO_OTHER_USER, a folder where a process of that user answers what it can do with a file (check-windows-refused.ps1),
# 5 and 10 are done by that user.
param([Parameter(Mandatory)][string]$Releases, [Parameter(Mandatory)][string]$From, [Parameter(Mandatory)][string]$To, [Parameter(Mandatory)][string]$HubPart)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 3
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)

$config = Join-Path $HOME '.config\gasho'
$data = Join-Path $env:LOCALAPPDATA 'gasho'
$db = Join-Path $data 'hub.db'
$root = Join-Path $data 'hub'
$bin = Join-Path $root 'current\gasho-hub.exe'
$log = Join-Path $root 'gasho-hub.log'
$runLog = Join-Path $data 'logs\gasho-hub'
$runKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
$runName = 'GashoHub'
$url = 'http://127.0.0.1:7742'

function Fail([string]$why) {
    if (Test-Path $log) { Get-Content $log -Tail 80 | Write-Host }
    throw "✗ $why"
}
function Wait-For([string]$what, [scriptblock]$is, [int]$seconds = 60) {
    $end = (Get-Date).AddSeconds($seconds)
    while (-not (& $is)) {
        if ((Get-Date) -gt $end) { Fail "waited $seconds s for $what" }
        Start-Sleep -Milliseconds 250
    }
}
function Processes([string]$name = 'gasho-%') { @(Get-CimInstance Win32_Process -Filter "Name like '$name'" | Where-Object ExecutablePath -Like "$root\*") }
function Current { Split-Path -Leaf ([string](Get-Item (Join-Path $root 'current')).Target) }
# A user who never signed in has no such key yet.
function Registered { if (Test-Path $runKey) { (Get-Item $runKey).GetValue($runName) } }
function OnPath { @([Environment]::GetEnvironmentVariable('Path', 'User') -split ';') -contains (Join-Path $root 'current') }
function Answers([string]$at = $url) { try { (Invoke-WebRequest "$at/api/health" -TimeoutSec 5 -SkipHttpErrorCheck).StatusCode -eq 200 } catch { $false } }
function Said { [string](& $bin version) }
function Client { node "$PSScriptRoot\hub-client.ts" @args; if ($LASTEXITCODE -ne 0) { Fail "hub-client.ts $($args[0]) failed" } }
function Info { Client server $url $cookie }
function Install([string]$version) {
    # As when it is opened, but with nobody to ask.
    $said = '' | & (Join-Path $work "$version\gasho-hub-windows-x64.exe") | Out-String
    Write-Host $said
    if ($LASTEXITCODE -ne 0) { Fail "the .exe of $version ended with $LASTEXITCODE" }
    $said
}

# Fails when one of files lets in another than this user and the system.
function Alone([string[]]$files) {
    foreach ($f in $files) {
        $who = (Get-Acl $f).Access | ForEach-Object { $_.IdentityReference.Translate([Security.Principal.SecurityIdentifier]).Value } | Sort-Object -Unique
        $mine = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
        $others = @($who | Where-Object { $_ -notin $mine, 'S-1-5-18' })
        if ($others) { Fail "$f lets in $($others -join ', ')" }
    }
}
# The files of the run log (docs/logs.md), and the texts of the lines of those not compressed.
function Run-Log-Files { @(Get-ChildItem $runLog -Filter '*.jsonl*' | ForEach-Object FullName) }
function Run-Log { @(Run-Log-Files | Where-Object { $_ -like '*.jsonl' } | ForEach-Object { Get-Content $_ -Encoding utf8 } | Where-Object { $_ } | ForEach-Object { ($_ | ConvertFrom-Json).text }) }
# Has the other user do each of may, which goes, and each of not, which is refused.
function Other-User([string[]]$may, [string[]]$not) {
    if (-not $env:GASHO_OTHER_USER) { return }
    Remove-Item "$env:GASHO_OTHER_USER\answer.txt" -ErrorAction SilentlyContinue
    Set-Content "$env:GASHO_OTHER_USER\ask.tmp" ($may + $not)
    Move-Item "$env:GASHO_OTHER_USER\ask.tmp" "$env:GASHO_OTHER_USER\ask.txt"
    Wait-For 'the other user' { Test-Path "$env:GASHO_OTHER_USER\answer.txt" }
    $answer = @(Get-Content "$env:GASHO_OTHER_USER\answer.txt")
    $answer | Write-Host
    $want = $may + @($not | ForEach-Object { "refused $_" })
    if (($answer -join "`n") -ne ($want -join "`n")) { Fail "the other user is to be refused all but: $($may -join ', ')" }
}

if (Test-Path $root) { Fail "$root is there already: run this on a machine without gasho-hub" }

$work = Join-Path ([IO.Path]::GetTempPath()) "gasho check $PID"
New-Item -ItemType Directory $work | Out-Null
$server = $null
try {
    Copy-Item -Recurse (Join-Path $Releases $From), (Join-Path $Releases $To) $work
    # 1.999.999: the second release, with a SHA-256 that does not match its tarball.
    $bad = '1.999.999'
    New-Item -ItemType Directory (Join-Path $work $bad) | Out-Null
    Copy-Item (Join-Path $Releases "$To\*.tar.gz") (Join-Path $work $bad)
    $manifest = Get-Content -Raw (Join-Path $Releases "$To\manifest.json")
    $manifest = $manifest.Replace("`"version`": `"$To`"", "`"version`": `"$bad`"") -replace '"sha256": "[0-9a-f]*"', "`"sha256`": `"$('0' * 64)`""
    Set-Content (Join-Path $work "$bad\manifest.json") $manifest

    $said = Join-Path $work 'server.log'
    $server = Start-Process node -ArgumentList "`"$PSScriptRoot\serve-releases.ts`"", "`"$work`"", '--latest', $To -RedirectStandardOutput $said -NoNewWindow -PassThru
    Wait-For 'serve-releases.ts' { (Test-Path $said) -and (Get-Content $said -TotalCount 1) }
    $base = Get-Content $said -TotalCount 1
    New-Item -ItemType Directory -Force $config | Out-Null
    $envFile = Join-Path $config 'hub.env'
    $settings = "GASHO_HUB_RELEASES=$base", 'GASHO_HUB_PROBATION_MS=5000'
    Set-Content $envFile $settings

    "--- 1 the .exe of $From"
    $out = Install $From
    if ($out -notmatch 'gasho-hub pair') { Fail 'it does not say how to get a registration code' }
    if ($out -match 'registration code: ') { Fail 'it printed a registration code with nobody there' }
    if ((Current) -ne $From) { Fail "current is $(Current), not $From" }
    foreach ($f in 'gasho-hub.exe', 'gasho-hub-service.exe', 'gasho-plugin-host.exe') {
        if (-not (Test-Path (Join-Path $root "versions\$From\$f"))) { Fail "versions\$From\$f is not there" }
    }
    if (Get-ChildItem (Join-Path $root 'versions') -Filter '.*') { Fail 'something is left hidden in versions' }
    if ((Said) -ne $From) { Fail "gasho-hub version says $(Said), not $From" }
    if (-not (OnPath)) { Fail "$root\current is not on the user's PATH" }
    $starts = Registered
    $want = "`"$root\current\gasho-hub-service.exe`" `"$root\service.json`""
    if ($starts -ne $want) { Fail "the sign-in starts $starts, not $want" }
    Wait-For 'the service' { Answers }
    $lan = Get-NetIPAddress -AddressFamily IPv4 | Where-Object { $_.IPAddress -match '^(10|192\.168|172\.(1[6-9]|2\d|3[01]))\.' } | Select-Object -First 1
    if ($lan -and -not (Answers "http://$($lan.IPAddress):7742")) { Fail "it does not answer on $($lan.IPAddress)" }

    '--- 2 signed out and in again'
    Processes | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
    Wait-For 'the end of gasho-hub' { @(Processes).Count -eq 0 }
    if (Answers) { Fail 'something answers with every process of gasho-hub ended' }
    $shell = New-Object -ComObject WScript.Shell
    $shell.Run($starts, 0, $false) | Out-Null
    Wait-For 'the service, from the command of the registry' { Answers }
    $shell.Run($starts, 0, $false) | Out-Null
    Start-Sleep 3
    if (@(Processes 'gasho-hub-service.exe').Count -ne 1 -or @(Processes 'gasho-hub.exe').Count -ne 1) { Fail "more than one runs: $((Processes).Name -join ', ')" }

    '--- 3 a screen'
    $env:GASHO_HUB_BIN = $bin
    $cookie = Client pair $url
    Client wait $url $cookie $From 60 | Out-Null

    '--- 4 a plugin with a hub part'
    $folder = Join-Path $work '作業 フォルダー\probe'
    New-Item -ItemType Directory $folder | Out-Null
    Copy-Item $HubPart (Join-Path $folder 'hub.wasm')
    Set-Content (Join-Path $folder 'gasho-plugin.json') ('{"id":"probe","name":"Probe","version":"1.0.0","api":"2.2",' +
        '"methods":{"echo":{"kind":"read"},"info":{"kind":"read"},"write":{"kind":"write"}},"wasm":{"api":"2.2","hub":"hub.wasm"}}')
    & $bin plugin add $folder
    if ($LASTEXITCODE -ne 0) { Fail 'plugin add failed' }
    function Plugin-Answers {
        $r = Client call $url $cookie probe echo '{"text":"こんにちは"}' | ConvertFrom-Json
        if ($r.params.text -ne 'こんにちは' -or $r.caller -ne 'app') { Fail "the hub part answered $r" }
        if (@(Processes 'gasho-plugin-host.exe').Count -ne 1) { Fail 'gasho-plugin-host.exe does not run' }
    }
    Plugin-Answers
    $own = (Client call $url $cookie probe info 'null' | ConvertFrom-Json).dataDir
    $r = Client call $url $cookie probe write (@{ path = "$own/a.txt"; text = '印' } | ConvertTo-Json -Compress) | ConvertFrom-Json
    if ($r.text -ne '印') { Fail "the hub part cannot write in its folder: $r" }

    '--- 5 another user'
    $holds = $db, "$db-wal", $envFile, (Join-Path $root 'service.json'), $log
    if (-not (Run-Log-Files)) { Fail "there is no run log in $runLog" }
    $holds += Run-Log-Files
    Alone ($holds + (Join-Path $data 'logs') + $runLog)
    Other-User @("read $PSScriptRoot\hub-client.ts") @($holds | ForEach-Object { "read $_" })

    '--- 6 a release that does not match'
    Client update $url $cookie $bad | Out-Null
    Wait-For "the failure of the update to $bad" { (Info) -match "`"failed`":\{[^}]*`"version`":`"$([regex]::Escape($bad))`"" }
    if ((Info) -notmatch 'SHA-256') { Fail "the failure does not say SHA-256: $(Info)" }
    if ((Current) -ne $From) { Fail 'current changed with a release that does not match' }
    if (Test-Path (Join-Path $root "versions\$bad")) { Fail "versions\$bad is there" }

    "--- 7 $To, told to fail as it starts"
    Set-Content $envFile ($settings + "GASHO_HUB_FAIL_ON_START=$To")
    Client update $url $cookie $To | Out-Null
    Wait-For "$To to go back to $From" { Test-Path (Join-Path $root 'rollback.json') } 120
    Client wait $url $cookie $From 120 | Out-Null
    if ((Current) -ne $From) { Fail "current is $(Current), not $From again" }
    if ((Info) -notmatch '"rolledBack":\{[^}]*GASHO_HUB_FAIL_ON_START') { Fail "it does not say it went back, and why: $(Info)" }
    Plugin-Answers
    Set-Content $envFile $settings
    Remove-Item (Join-Path $root 'rollback.json')

    "--- 8 update to $To"
    Client update $url $cookie $To | Out-Null
    Client wait $url $cookie $To 240 | Out-Null
    if ((Current) -ne $To) { Fail "current is $(Current), not $To" }
    Wait-For "$To to be confirmed" { -not (Test-Path (Join-Path $root 'trial.json')) } 120
    if ((Said) -ne $To) { Fail "gasho-hub version says $(Said), not $To" }
    if (-not (Test-Path "$db.before-$To")) { Fail 'the database from before is not kept' }
    if ((Registered) -ne $starts) { Fail 'what the sign-in starts changed with the update' }
    Plugin-Answers
    if (-not (Test-Path (Join-Path $own 'a.txt'))) { Fail "what the hub part wrote is gone" }
    # Both versions wrote it, each time in a file that no other process had; what keeps them running wrote its own.
    foreach ($v in $From, $To) { if (-not ((Run-Log) -match "^gasho-hub $([regex]::Escape($v)) started \(pid ")) { Fail "the run log has no start of $v" } }
    if ((Run-Log) -match 'gasho-hub-service') { Fail 'the run log has lines of gasho-hub-service' }
    if ((Get-Content -Raw $log) -notmatch 'gasho-hub-service: gasho-hub ended with 75') { Fail "$log does not say that gasho-hub ended to be updated" }

    '--- 9 uninstall'
    $said = & $bin uninstall | Out-String
    Write-Host $said
    if ($LASTEXITCODE -ne 0) { Fail "uninstall ended with $LASTEXITCODE" }
    if (-not $said.Contains($runLog)) { Fail 'it does not say that the run log is kept' }
    if (-not (Run-Log-Files)) { Fail 'the run log is gone' }
    if (Registered) { Fail 'the sign-in still starts gasho-hub' }
    if (OnPath) { Fail 'the PATH still has gasho-hub' }
    Wait-For 'the end of every process of gasho-hub' { @(Processes).Count -eq 0 } 20
    if (Answers) { Fail 'it answers still' }
    if (Test-Path $root) { Fail "$root is left: $((Get-ChildItem -Recurse -Name $root) -join ', ')" }
    foreach ($d in 'hub-plugins', 'hub-plugin-host') { if (Test-Path (Join-Path $data $d)) { Fail "$d is left" } }
    foreach ($f in $db, $envFile, (Join-Path $data 'plugins\probe'), (Join-Path $own 'a.txt')) { if (-not (Test-Path $f)) { Fail "$f is gone" } }
    Install $To | Out-Null
    Wait-For 'the service, installed again' { Answers }
    Client wait $url $cookie $To 60 | Out-Null
    Plugin-Answers
    & $bin uninstall
    if ($LASTEXITCODE -ne 0 -or (Test-Path $root)) { Fail 'it was not taken away again' }

    '--- 10 a folder that others use'
    $chosen = Join-Path $work '共有 フォルダー'
    New-Item -ItemType Directory $chosen | Out-Null
    icacls $chosen /grant '*S-1-5-11:(OI)(CI)M' | Out-Null
    $theirs = (Join-Path $chosen 'notes.txt'), (Join-Path $chosen 'build.tmp')
    Set-Content $theirs 'of others'
    function Who { @($chosen) + $theirs | ForEach-Object { "$_ $((Get-Acl $_).Sddl)" } }
    $before = Who
    $env:GASHO_HUB_HOME = $root = $chosen
    $bin = Join-Path $root 'current\gasho-hub.exe'
    $log = Join-Path $root 'gasho-hub.log'
    Install $To | Out-Null
    Wait-For 'the service, in the folder chosen' { Answers }
    Client wait $url $cookie $To 60 | Out-Null
    if ((Registered) -notlike "*$chosen*") { Fail "the sign-in starts $(Registered)" }
    if (Compare-Object $before (Who)) { Fail "who may open $chosen changed: $((Who) -join ', '); it was $($before -join ', ')" }
    $ours = @('service.json', 'service.pid', 'gasho-hub.log', "versions\$To\gasho-hub.exe", "versions\$To\gasho-hub-service.exe" | ForEach-Object { Join-Path $chosen $_ })
    Alone $ours
    $not = @($ours | ForEach-Object { "read $_"; "write $_" }) + "rename $chosen\current" + "rename $chosen\service.json"
    Other-User @($theirs | ForEach-Object { "read $_"; "write $_" }) $not
    & $bin uninstall
    if ($LASTEXITCODE -ne 0) { Fail "uninstall ended with $LASTEXITCODE" }
    $left = @(Get-ChildItem -Force -Name $chosen | Sort-Object)
    if (($left -join ',') -ne 'build.tmp,notes.txt') { Fail "left in ${chosen}: $($left -join ', ')" }
    if (Compare-Object $before (Who)) { Fail "uninstall changed who may open $chosen" }
    if ((Registered) -or (OnPath)) { Fail 'the sign-in or the PATH still has gasho-hub' }
    "✓ gasho-hub ${From}: installed, started as the sign-in does, updated to $To and back, and taken away"
}
finally {
    if ($server) { Stop-Process -Id $server.Id -ErrorAction SilentlyContinue }
    Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
}
