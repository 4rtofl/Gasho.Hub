# SPDX-FileCopyrightText: 2027 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# The other user of check-windows.ps1's 5 and 10: does each line of <folder>\ask.txt ("read <file>", "write <file>",
# "rename <path>", put back at once), and says in <folder>\answer.txt the line when it could, "refused <line>" when it
# was refused, or why it could not otherwise. check-windows-as.ps1 starts it, and ends it.
param([Parameter(Mandatory)][string]$Folder)
$ErrorActionPreference = 'Stop'
while ($true) {
    while (-not (Test-Path "$Folder\ask.txt")) { Start-Sleep -Milliseconds 200 }
    $answer = foreach ($line in Get-Content "$Folder\ask.txt") {
        $what, $path = $line -split ' ', 2
        try {
            switch ($what) {
                'read' { [IO.File]::Open($path, 'Open', 'Read', 'ReadWrite, Delete').Close() }
                'write' { [IO.File]::Open($path, 'Open', 'Write', 'ReadWrite, Delete').Close() }
                'rename' { [IO.Directory]::Move($path, "$path.moved"); [IO.Directory]::Move("$path.moved", $path) }
            }
            $line
        }
        catch {
            $why = $_.Exception.GetBaseException()
            # E_ACCESSDENIED.
            if ($why.HResult -eq -2147024891) { "refused $line" } else { "$($why.GetType().Name) $line" }
        }
    }
    Remove-Item "$Folder\ask.txt"
    Set-Content "$Folder\answer.tmp" $answer
    Move-Item "$Folder\answer.tmp" "$Folder\answer.txt"
}
