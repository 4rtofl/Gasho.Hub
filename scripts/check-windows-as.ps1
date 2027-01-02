# SPDX-FileCopyrightText: 2027 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# Runs check-windows.ps1 on a runner as a new user without the rights of an administrator, in a home folder of its own,
# with the release in dist\release, the next version in dist\releases and the tests' hub part in dist\plugin-host, and
# another new user who is to be refused its files. CI's job "install (windows-x64)" runs it; the users live as long as the
# runner. Gasho.Daemon's script of this name does the same for gasho-daemon.
$ErrorActionPreference = 'Stop'
$from = (Get-Content -Raw dist\release\manifest.json | ConvertFrom-Json).version
$to = (Get-ChildItem dist\releases -Directory).Name
if (@($to).Count -ne 1) { throw "dist\releases has not one version: $to" }
function New-User([string]$name) {
    $password = 'Aa1!' + [guid]::NewGuid().ToString('N')
    Write-Host "::add-mask::$password"
    New-LocalUser -Name $name -Password (ConvertTo-SecureString $password -AsPlainText -Force) | Out-Null
    $password
}
$password = New-User 'gasho-check'
$other = New-User 'gasho-refused'
# Where those users may read.
$shared = "$env:SystemDrive\gasho-check"
New-Item -ItemType Directory "$shared\releases", "$shared\scripts", "$shared\node_modules", "$shared\refused" | Out-Null
# The two users talk there.
icacls "$shared\refused" /grant '*S-1-5-11:(OI)(CI)M' | Out-Null
Copy-Item -Recurse dist\release "$shared\releases\$from"
Copy-Item -Recurse "dist\releases\$to" "$shared\releases\$to"
Copy-Item scripts\check-windows.ps1, scripts\check-windows-refused.ps1, scripts\serve-releases.ts, scripts\hub-client.ts "$shared\scripts"
Copy-Item -Recurse node_modules\ws "$shared\node_modules\ws"
Copy-Item package.json, dist\plugin-host\hub-probe.wasm $shared
Set-Content "$shared\run.ps1" @"
`$ErrorActionPreference = 'Stop'
# What the process that started this left is another user's.
foreach (`$v in 'USERPROFILE', 'HOME', 'LOCALAPPDATA', 'APPDATA', 'TEMP', 'TMP', 'HOMEPATH') { Remove-Item "Env:`$v" -ErrorAction SilentlyContinue }
`$home_ = [Environment]::GetFolderPath('UserProfile')
`$env:USERPROFILE = `$home_
`$env:LOCALAPPDATA = "`$home_\AppData\Local"
`$env:APPDATA = "`$home_\AppData\Roaming"
`$env:TEMP = `$env:TMP = "`$home_\AppData\Local\Temp"
Set-Variable HOME `$home_ -Force
if ((whoami /groups) -match 'S-1-5-32-544') { throw 'this user is an administrator' }
New-Item -ItemType Directory -Force `$env:TEMP | Out-Null
`$env:GASHO_OTHER_USER = '$shared\refused'
& '$shared\scripts\check-windows.ps1' '$shared\releases' '$from' '$to' '$shared\hub-probe.wasm'
"@
$as = [pscredential]::new('gasho-check', (ConvertTo-SecureString $password -AsPlainText -Force))
# From here, and not from gasho-check's process: a user without the rights of an administrator has no desktop to share.
$refused = Start-Process pwsh -Credential ([pscredential]::new('gasho-refused', (ConvertTo-SecureString $other -AsPlainText -Force))) `
    -LoadUserProfile -WorkingDirectory $shared -PassThru -RedirectStandardOutput "$env:RUNNER_TEMP\refused.out" -RedirectStandardError "$env:RUNNER_TEMP\refused.err" `
    -ArgumentList '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', "$shared\scripts\check-windows-refused.ps1", "$shared\refused"
# The output of another user's process is read from files: it has no console of this one's.
$out = "$env:RUNNER_TEMP\check.out"; $err = "$env:RUNNER_TEMP\check.err"
$p = Start-Process pwsh -Credential $as -LoadUserProfile -WorkingDirectory $shared -PassThru -RedirectStandardOutput $out -RedirectStandardError $err `
    -ArgumentList '-NoProfile', '-ExecutionPolicy', 'Bypass', '-Command', "& '$shared\run.ps1'; if (-not `$?) { exit 1 }"
$null = $p.Handle
# Before the time of CI's step is over, which would show nothing of what it said.
$ended = $p.WaitForExit(780000)
if (-not $ended) { 'it took more than 13 minutes'; Stop-Process -Id $p.Id -Force }
Stop-Process -Id $refused.Id -Force -ErrorAction SilentlyContinue
Get-Content $out, $err, "$env:RUNNER_TEMP\refused.out", "$env:RUNNER_TEMP\refused.err" -Encoding utf8 -ErrorAction SilentlyContinue
if (-not $ended -or $p.ExitCode -ne 0) {
    Get-Content "$env:SystemDrive\Users\gasho-check\AppData\Local\gasho\hub\gasho-hub.log" -Tail 80 -ErrorAction SilentlyContinue
    throw "check-windows.ps1 ended with $($p.ExitCode)"
}
