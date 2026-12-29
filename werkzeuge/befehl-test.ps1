#requires -RunAsAdministrator
# CI: prüft die Installation mit einem Befehl unter Windows (installieren.ps1): Ein Paket mit falscher
# oder fehlender Prüfsumme wird abgelehnt, das richtige installiert, ein zweiter Aufruf ändert nichts.
# Danach dasselbe über die Oberfläche: Ein installiertes älteres Riegel aktualisiert sich selbst.
# GitHub spielt werkzeuge/release-attrappe.py nach.
# Nur für GitHub-Runner gedacht; verändert Dienste und Programmordner des Rechners.
param(
    [Parameter(Mandatory = $true)][string]$Exe,
    [Parameter(Mandatory = $true)][string]$InfobereichExe,
    [Parameter(Mandatory = $true)][string]$Commit,
    [Parameter(Mandatory = $true)][string]$AltExe,
    [Parameter(Mandatory = $true)][string]$AltCommit
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if (-not $env:CI) { throw 'Dieser Test verändert Dienste und läuft nur in der CI.' }

$programmOrdner = Join-Path $env:ProgramFiles 'SlowAutomatics Infrastructure'
$basis = 'http://127.0.0.1:8099'
$paket = Join-Path $env:RUNNER_TEMP 'paket-befehl'
New-Item -ItemType Directory -Force -Path $paket | Out-Null
Copy-Item -LiteralPath $Exe -Destination (Join-Path $paket 'sainfra.exe')
Copy-Item -LiteralPath $InfobereichExe -Destination (Join-Path $paket 'Riegel.exe')
Copy-Item -LiteralPath 'infobereich/riegel.ico', 'windows/riegel-installieren.ps1' -Destination $paket

function Pruefe([bool]$Bedingung, [string]$Text) {
    if (-not $Bedingung) { throw "Prüfung fehlgeschlagen: $Text" }
    Write-Host "ok: $Text"
}
# So wie in der Anleitung: irm ADRESSE | iex, in einem neuen Fenster.
function Befehl([string]$Fall) {
    $env:RIEGEL_QUELLE = "$basis/$Fall"
    $vorher = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        & (Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe') -NoProfile -Command "irm $basis/installieren.ps1 | iex" 2>&1 |
            ForEach-Object { Write-Host "  $_" }
        return $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $vorher
        Remove-Item Env:RIEGEL_QUELLE
    }
}
# Die Dienste fragen die Attrappe statt GitHub.
function Quelle([string]$Fall) {
    foreach ($n in @('SAInfraCore', 'SAInfraAgent')) {
        New-ItemProperty -LiteralPath "HKLM:\SYSTEM\CurrentControlSet\Services\$n" -Name Environment -PropertyType MultiString -Value @("RIEGEL_QUELLE=$basis/$Fall") -Force | Out-Null
    }
    foreach ($n in @('SAInfraAgent', 'SAInfraCore')) { Stop-Service -Name $n -Force }
    foreach ($n in @('SAInfraCore', 'SAInfraAgent')) { Start-Service -Name $n }
}
function Knopf([string[]]$Argumente) {
    $vorher = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    $env:PYTHONIOENCODING = 'utf-8'
    try {
        & python 'werkzeuge/aktualisierung-test.py' '--programm' (Join-Path $programmOrdner 'sainfra.exe') @Argumente 2>&1 | ForEach-Object { Write-Host "  $_" }
        return $LASTEXITCODE
    } finally { $ErrorActionPreference = $vorher }
}
function Stand { return (& (Join-Path $programmOrdner 'sainfra.exe') version --json | ConvertFrom-Json).commit }

$server = Start-Process -FilePath 'python' -PassThru -WindowStyle Hidden -ArgumentList @(
    'werkzeuge/release-attrappe.py', '--paket', "`"$paket`"", '--art', 'Windows', '--port', '8099')
try {
    for ($i = 0; $i -lt 30; $i++) {
        try { Invoke-WebRequest -Uri "$basis/gut" -UseBasicParsing -TimeoutSec 2 | Out-Null; break } catch { Start-Sleep -Seconds 1 }
    }
    foreach ($fall in @('falsch', 'ohne', 'leer', 'fehlt')) {
        Pruefe ((Befehl $fall) -ne 0) "$fall abgelehnt"
        Pruefe (-not (Test-Path -LiteralPath $programmOrdner)) "${fall}: nichts installiert"
    }
    Pruefe ((Befehl 'gut') -eq 0) 'Installation mit einem Befehl gelingt'
    Pruefe ((Stand) -eq $Commit) 'Installiert ist der Stand aus dem Paket'
    Pruefe ((Invoke-RestMethod -Uri 'http://127.0.0.1:8053/api/bereit' -TimeoutSec 5).bereit) 'Webfilter bereit'
    Pruefe ((Befehl 'gut') -eq 0) 'Zweiter Aufruf gelingt'
    Pruefe ((Stand) -eq $Commit) 'Der Stand bleibt'
    Pruefe (@(Get-ChildItem -LiteralPath ([IO.Path]::GetTempPath()) -Directory -Filter 'riegel-*').Count -eq 0) 'Keine Reste im temporären Ordner'
    & (Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe') -NoProfile -ExecutionPolicy Bypass `
        -File (Join-Path $programmOrdner 'riegel-installieren.ps1') -Entfernen -DatenLoeschen -Bestaetigt
    Pruefe ($LASTEXITCODE -eq 0) 'Entfernen gelingt'

    $daten = Join-Path $env:ProgramData 'SlowAutomatics Infrastructure'
    $arbeit = Join-Path $daten 'Aktualisierung'
    $alt = Join-Path $env:RUNNER_TEMP 'paket-befehl-alt'
    Copy-Item -LiteralPath $paket -Destination $alt -Recurse
    Copy-Item -LiteralPath $AltExe -Destination (Join-Path $alt 'sainfra.exe') -Force
    $ps51 = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
    & $ps51 -NoProfile -ExecutionPolicy Bypass -File (Join-Path $alt 'riegel-installieren.ps1')
    Pruefe ($LASTEXITCODE -eq 0 -and (Stand) -eq $AltCommit) 'Ältere Version installiert'
    Quelle 'falsch'
    Pruefe ((Knopf @('--erwartet', 'fehler', '--text', 'stimmt nicht')) -eq 0) 'Oberfläche: falsche Prüfsumme abgelehnt'
    Quelle 'defekt'
    Pruefe ((Knopf @('--erwartet', 'fehler', '--text', 'nicht gelungen')) -eq 0) 'Oberfläche: Fehler des Installers gemeldet'
    Pruefe ([bool](Select-String -LiteralPath (Join-Path $arbeit 'protokoll.txt') -Pattern 'Testfehler' -Quiet)) 'Oberfläche: Protokoll des Installers bleibt liegen'
    Pruefe ((Stand) -eq $AltCommit) 'Oberfläche: die ältere Version läuft weiter'
    Quelle 'gut'
    Pruefe ((Knopf @('--erwartet', $Commit)) -eq 0) 'Oberfläche: aktualisiert'
    for ($i = 0; $i -lt 90 -and (Test-Path -LiteralPath $arbeit); $i++) { Start-Sleep -Seconds 1 }
    Pruefe (-not (Test-Path -LiteralPath $arbeit)) 'Oberfläche: keine Reste der Aktualisierung'
    Pruefe (@(Get-Service -Name 'SAInfraCore', 'SAInfraAgent' | Where-Object { $_.Status -eq 'Running' }).Count -eq 2) 'Oberfläche: beide Dienste laufen'
    Pruefe (-not (Get-ScheduledTask -TaskName 'Riegel im Infobereich starten' -ErrorAction SilentlyContinue)) 'Oberfläche: keine Aufgabe bleibt zurück'
    & $ps51 -NoProfile -ExecutionPolicy Bypass -File (Join-Path $programmOrdner 'riegel-installieren.ps1') -Entfernen -DatenLoeschen -Bestaetigt
    Pruefe ($LASTEXITCODE -eq 0) 'Entfernen gelingt noch einmal'
} catch {
    Write-Host "FEHLER: $($_.Exception.Message)"
    $wurzel = Join-Path $env:ProgramData 'SlowAutomatics Infrastructure'
    foreach ($log in @('Aktualisierung\protokoll.txt', 'Agent\sainfra.log', 'Core\sainfra.log')) {
        $pfad = Join-Path $wurzel $log
        if (Test-Path -LiteralPath $pfad) { Write-Host "--- $log"; Get-Content -LiteralPath $pfad -Tail 40 | ForEach-Object { Write-Host "  $_" } }
    }
    exit 1
} finally {
    Stop-Process -Id $server.Id -Force -ErrorAction SilentlyContinue
}
Write-Host 'Installation mit einem Befehl unter Windows geprüft.'
exit 0
