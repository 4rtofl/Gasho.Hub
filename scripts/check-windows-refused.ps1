# SPDX-FileCopyrightText: 2027 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# The other user of check-windows.ps1's 5: says of each file in <folder>\ask.txt, in <folder>\answer.txt, whether it
# could open it ("read <file>"), was refused ("refused <file>"), or why it could not otherwise. check-windows-as.ps1
# starts it.
param([Parameter(Mandatory)][string]$Folder)
$ErrorActionPreference = 'Stop'
while (-not (Test-Path "$Folder\ask.txt")) { Start-Sleep -Milliseconds 200 }
$answer = foreach ($f in Get-Content "$Folder\ask.txt") {
    try {
        [IO.File]::Open($f, 'Open', 'Read', 'ReadWrite, Delete').Close()
        "read $f"
    }
    catch {
        $why = $_.Exception.GetBaseException()
        if ($why -is [UnauthorizedAccessException]) { "refused $f" } else { "$($why.GetType().Name) $f" }
    }
}
Set-Content "$Folder\answer.tmp" $answer
Move-Item "$Folder\answer.tmp" "$Folder\answer.txt"
