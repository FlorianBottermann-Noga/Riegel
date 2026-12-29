#requires -RunAsAdministrator
# CI: prüft windows/riegel-installieren.ps1 wie auf einem echten Rechner. Neuinstallation einer
# älteren Riegel-Version, Rückweg nach Fehler, Aktualisierung, Wiederholung, Zurück, erneute
# Aktualisierung, Entfernen mit bleibenden Daten, Neuinstallation auf diesen Daten, Sichern auf
# einen USB-Stick (exFAT), Entfernen samt Daten, Neuinstallation auf einem leeren Rechner und
# Übernehmen vom Stick, dazu denselben Umzug mit der Datei aus der Oberfläche. Dazu gehören Riegel im Infobereich (Riegel.exe, Startmenü, Autostart,
# Selbsttest), Firewall-Regeln und der Eintrag unter Einstellungen › Apps. Eine Kopie der Sicherung
# bleibt im Ordner „umzug“.
# Mit -UmzugVon ORDNER prüft der Test nur, ob Riegel die Sicherung aus ORDNER übernimmt; so prüft
# die CI den Umzug von Linux.
# Die ältere Version ist derselbe Quellstand mit anderer Kennung; der Installer vergleicht nur den Commit.
# Nur für GitHub-Runner gedacht; verändert Dienste und Programmordner des Rechners.
param(
    [Parameter(Mandatory = $true)][string]$AltExe,
    [Parameter(Mandatory = $true)][string]$NeuExe,
    [Parameter(Mandatory = $true)][string]$InfobereichExe,
    [Parameter(Mandatory = $true)][string]$AltCommit,
    [Parameter(Mandatory = $true)][string]$NeuCommit,
    [string]$UmzugVon
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if (-not $env:CI) { throw 'Dieser Test verändert Dienste und läuft nur in der CI.' }

$produkt = 'SlowAutomatics Infrastructure'
$programmOrdner = Join-Path $env:ProgramFiles $produkt
$programm = Join-Path $programmOrdner 'sainfra.exe'
$daten = Join-Path $env:ProgramData $produkt
$core = Join-Path $daten 'Core'
$agent = Join-Path $daten 'Agent'
$kopplung = Join-Path $core 'lokal-agent.json'
$infobereich = Join-Path $programmOrdner 'Riegel.exe'
$infobereichLink = Join-Path ([Environment]::GetFolderPath('CommonPrograms')) 'Riegel.lnk'
$autostartSchluessel = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Run'
$umzug = Join-Path (Get-Location).Path 'umzug'
$merke = Join-Path $(if ($UmzugVon) { $UmzugVon } else { $umzug }) 'merke.json'
$stick = 'R:\'
$stickDatei = Join-Path $env:RUNNER_TEMP 'stick.vhdx'
$paketAlt = Join-Path $env:RUNNER_TEMP 'paket-alt'
$paketNeu = Join-Path $env:RUNNER_TEMP 'paket-neu'
$appSchluessel = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\Riegel'
$firewallGruppe = "$produkt Webfilter"
$ps51 = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'

function Pruefe([bool]$Bedingung, [string]$Text) {
    if (-not $Bedingung) { throw "Prüfung fehlgeschlagen: $Text" }
    Write-Host "ok: $Text"
}

function Nativ([string]$Datei, [string[]]$Argumente) {
    $vorher = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try { & $Datei @Argumente 2>&1 | ForEach-Object { Write-Host "  $_" } } finally { $ErrorActionPreference = $vorher }
    return $LASTEXITCODE
}

function Installierter-Commit { return (& $programm version --json | ConvertFrom-Json).commit }
function Dienst([string]$Name) { return Get-CimInstance Win32_Service -Filter "Name='$Name'" }
function Autostart { $k = Get-Item -LiteralPath $autostartSchluessel; return $k.GetValue('Riegel', $null) }
function Hash([string]$Pfad) { return (Get-FileHash -LiteralPath $Pfad -Algorithm SHA256).Hash }
# Download-Markierung, wie sie ein Browser setzt. Mit ihr fragt SmartScreen beim Start nach.
function Markiert([string]$Pfad) { return [bool](Get-Item -LiteralPath $Pfad -Stream 'Zone.Identifier' -ErrorAction SilentlyContinue) }
function Sicherungen { return @(Get-ChildItem -LiteralPath (Join-Path $daten 'Altbestand') -Directory -Filter 'Riegel-Aktualisierung-*') }
function Firewall-Regeln { return @(Get-NetFirewallRule -Group $firewallGruppe -ErrorAction SilentlyContinue | ForEach-Object { $_.Name } | Sort-Object) -join ',' }

function Daten([string]$Modus) {
    $argumente = @('werkzeuge/testdaten.py', $Modus, '--merke', $merke)
    if ($Modus -eq 'ergaenzen') { $argumente += @('--core', $core) }
    if ($Modus -eq 'anlegen') { $argumente += '--heimnetz' }
    if ((Nativ 'python' $argumente) -ne 0) { throw "Testbestand ($Modus) nicht wie erwartet." }
}

function Sicherung-Datei([string]$Modus, [string]$Datei) {
    if ((Nativ 'python' @('werkzeuge/testdaten.py', $Modus, '--merke', $merke, '--datei', $Datei)) -ne 0) { throw "Sicherung als Datei ($Modus) nicht gelungen." }
}

function Installer([string]$Paket, [string[]]$Argumente) {
    return Nativ $ps51 (@('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', (Join-Path $Paket 'riegel-installieren.ps1')) + $Argumente)
}

# Der Agent setzt die Regeln für gesperrte Namen spätestens nach seinem ersten Abruf.
function Pruefe-Sperre([string]$Anlass) {
    for ($i = 0; $i -lt 90; $i++) {
        $namen = @(Get-DnsClientNrptRule | Where-Object { $_.Comment -ceq $produkt } | ForEach-Object { $_.Namespace })
        if ($namen -contains '.testdaten-normal.example') { break }
        Start-Sleep -Seconds 1
    }
    Pruefe ($namen -contains '.testdaten-normal.example') "${Anlass}: gesperrte Namen gehen an den Webfilter"
}

function Diskpart([string[]]$Befehle) {
    $skript = Join-Path $env:RUNNER_TEMP 'diskpart.txt'
    [IO.File]::WriteAllLines($skript, $Befehle)
    if ((Nativ 'diskpart.exe' @('/s', $skript)) -ne 0) { throw 'diskpart meldet einen Fehler.' }
}

function Paket([string]$Ordner, [string]$Exe) {
    New-Item -ItemType Directory -Force -Path $Ordner | Out-Null
    Copy-Item -LiteralPath $Exe -Destination (Join-Path $Ordner 'sainfra.exe')
    Copy-Item -LiteralPath $InfobereichExe -Destination (Join-Path $Ordner 'Riegel.exe')
    Copy-Item -LiteralPath 'infobereich/riegel.ico' -Destination (Join-Path $Ordner 'riegel.ico')
    Copy-Item -LiteralPath 'windows/riegel-installieren.ps1' -Destination (Join-Path $Ordner 'riegel-installieren.ps1')
    # Wie aus dem Internet geladen: Der Installer muss die Markierung selbst entfernen.
    foreach ($f in @(Get-ChildItem -LiteralPath $Ordner -File)) {
        Set-Content -LiteralPath $f.FullName -Stream 'Zone.Identifier' -Value "[ZoneTransfer]`r`nZoneId=3"
    }
}

# Was jede Installation von Riegel ausmacht, ob aktualisiert oder neu eingerichtet.
function Pruefe-Riegel([string]$Anlass, [string]$Commit, [string]$Paket) {
    Pruefe ((Installierter-Commit) -eq $Commit) "${Anlass}: Stand $($Commit.Substring(0, 12))"
    foreach ($n in @('SAInfraCore', 'SAInfraAgent')) {
        $d = Dienst $n
        Pruefe ($d.State -eq 'Running' -and $d.StartMode -eq 'Auto') "${Anlass}: $n läuft und startet automatisch"
    }
    Pruefe ((Dienst 'SAInfraCore').StartName -eq 'NT SERVICE\SAInfraCore') "${Anlass}: Webfilter unter eigenem Dienstkonto"
    Pruefe (Test-Path -LiteralPath $kopplung) "${Anlass}: Kopplung für die Durchsetzung vorhanden"
    Pruefe ((Firewall-Regeln) -eq 'SAInfra-DoH-TCP,SAInfra-Heimnetz-DNS-TCP,SAInfra-Heimnetz-DNS-UDP') "${Anlass}: Firewall-Regeln für Heimnetz und Geräte"
    $app = Get-ItemProperty -LiteralPath $appSchluessel
    Pruefe ($app.DisplayName -eq 'Riegel' -and $app.UninstallString -like '*riegel-installieren.ps1" -Entfernen -Fenster') "${Anlass}: Eintrag unter Einstellungen › Apps"
    Pruefe ((Hash (Join-Path $programmOrdner 'riegel-installieren.ps1')) -eq (Hash (Join-Path $Paket 'riegel-installieren.ps1'))) "${Anlass}: Skript zum Entfernen im Programmordner"
    Pruefe ((Test-Path -LiteralPath $infobereich) -and (Hash $infobereich) -eq (Hash $InfobereichExe)) "${Anlass}: Riegel.exe installiert"
    foreach ($f in @($programm, $infobereich, (Join-Path $programmOrdner 'riegel-installieren.ps1'))) {
        Pruefe (-not (Markiert $f)) "${Anlass}: $(Split-Path -Leaf $f) ohne Download-Markierung"
    }
    Pruefe ((Autostart) -eq ('"' + $infobereich + '" --hintergrund')) "${Anlass}: Riegel startet bei der Anmeldung im Infobereich"
    Pruefe (Test-Path -LiteralPath (Join-Path $programmOrdner 'riegel.ico')) "${Anlass}: Symbol für das Startmenü"
    $link = (New-Object -ComObject WScript.Shell).CreateShortcut($infobereichLink)
    Pruefe ((Test-Path -LiteralPath $infobereichLink) -and $link.TargetPath -ieq $infobereich -and $link.IconLocation -like '*riegel.ico*') "${Anlass}: Startmenü-Eintrag Riegel"
    $bereit = Invoke-RestMethod -Uri 'http://127.0.0.1:8053/api/bereit' -TimeoutSec 5
    Pruefe ($bereit.bereit -and $bereit.dns -eq 'bereit') "${Anlass}: Webfilter bereit"
}

function Pruefe-Entfernt([string]$Anlass) {
    foreach ($n in @('SAInfraCore', 'SAInfraAgent')) { Pruefe (-not (Dienst $n)) "${Anlass}: Dienst $n entfernt" }
    Pruefe (-not (Test-Path -LiteralPath $programmOrdner)) "${Anlass}: Programmordner entfernt"
    Pruefe (-not (Test-Path -LiteralPath $appSchluessel)) "${Anlass}: Eintrag unter Einstellungen › Apps entfernt"
    Pruefe ((Firewall-Regeln) -eq '') "${Anlass}: Firewall-Regeln entfernt"
    Pruefe (@(Get-DnsClientNrptRule | Where-Object { $_.Comment -ceq $produkt }).Count -eq 0) "${Anlass}: Namensauflösungsregeln entfernt"
    Pruefe (-not (Select-String -LiteralPath (Join-Path $env:SystemRoot 'System32\drivers\etc\hosts') -Pattern '# >>> SlowAutomatics Infrastructure' -Quiet)) "${Anlass}: Hosts-Datei ohne Riegel-Abschnitt"
    Pruefe (-not (Test-Path -LiteralPath $infobereichLink)) "${Anlass}: Startmenü-Eintrag Riegel entfernt"
    Pruefe ($null -eq (Autostart)) "${Anlass}: kein Autostart für Riegel"
    Pruefe ($null -eq (Get-NetUDPEndpoint -LocalAddress 127.0.0.53 -LocalPort 53 -ErrorAction SilentlyContinue)) "${Anlass}: Port 53 auf 127.0.0.53 frei"
}

# Umzug mit der Datei aus der Oberfläche: auf einem leeren Rechner hochladen, dann wieder leeren.
function Umzug-Als-Datei([string]$Datei) {
    Pruefe ((Installer $paketNeu @()) -eq 0) 'Neuinstallation auf leerem Rechner gelingt'
    Sicherung-Datei 'hochladen' $Datei
    Pruefe-Riegel 'Nach dem Hochladen der Sicherung' $NeuCommit $paketNeu
    Daten 'pruefen'
    Pruefe-Sperre 'Nach dem Hochladen der Sicherung'
    Pruefe (-not (Test-Path -LiteralPath (Join-Path $core 'uebernahme'))) 'Keine Reste der Übernahme'
    Pruefe ((Installer $paketNeu @('-Entfernen', '-DatenLoeschen', '-Bestaetigt')) -eq 0) 'Entfernen samt Daten gelingt'
}

try {
    Write-Host '--- Pakete vorbereiten'
    Paket $paketAlt $AltExe
    Paket $paketNeu $NeuExe
    Pruefe (Markiert (Join-Path $paketNeu 'riegel-installieren.ps1')) 'Paket trägt die Download-Markierung'

    if ($UmzugVon) {
        Write-Host '--- Umzug: Datei von einem anderen System hochladen'
        Umzug-Als-Datei (Join-Path $UmzugVon 'umzug.riegel')
        Write-Host '--- Umzug: Sicherung von einem anderen System übernehmen'
        Pruefe ((Installer $paketNeu @()) -eq 0) 'Neuinstallation gelingt'
        Pruefe ((Installer $programmOrdner @('-Uebernehmen', $UmzugVon, '-Bestaetigt')) -eq 0) 'Übernehmen gelingt'
        Pruefe-Riegel 'Nach dem Umzug' $NeuCommit $paketNeu
        Daten 'pruefen'
        Pruefe-Sperre 'Nach dem Umzug'
        Pruefe ((Installer $paketNeu @('-Entfernen', '-DatenLoeschen', '-Bestaetigt')) -eq 0) 'Abschließendes Entfernen gelingt'
        Write-Host 'Umzug nach Windows geprüft.'
        exit 0
    }
    New-Item -ItemType Directory -Force -Path $umzug | Out-Null

    Write-Host '--- Neuinstallation der älteren Version'
    Pruefe ((Installer $paketAlt @()) -eq 0) 'Neuinstallation gelingt'
    Pruefe-Riegel 'Nach der Neuinstallation' $AltCommit $paketAlt
    $acl = Get-Acl -LiteralPath $core
    $sids = @($acl.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier]) | ForEach-Object { $_.IdentityReference.Value } | Sort-Object -Unique)
    $dienstSid = (New-Object Security.Principal.NTAccount 'NT SERVICE\SAInfraCore').Translate([Security.Principal.SecurityIdentifier]).Value
    Pruefe ($acl.AreAccessRulesProtected -and ($sids -join ',') -eq ((@('S-1-5-18', 'S-1-5-32-544', $dienstSid) | Sort-Object) -join ',')) 'Datenordner nur für SYSTEM, Administratoren und den Webfilter'
    Daten 'anlegen'
    Pruefe ((Installer $paketAlt @()) -eq 0) 'Wiederholung meldet bereits installiert'

    Write-Host '--- Fehler nach dem Austausch: automatischer Rückweg'
    Pruefe ((Installer $paketNeu @('-TestFehlerNachTausch')) -ne 0) 'Aktualisierung meldet den Fehler'
    Pruefe-Riegel 'Nach automatischem Rückweg' $AltCommit $paketAlt
    Daten 'pruefen'

    Write-Host '--- Aktualisierung'
    Pruefe ((Installer $paketNeu @()) -eq 0) 'Aktualisierung gelingt'
    Pruefe-Riegel 'Nach der Aktualisierung' $NeuCommit $paketNeu
    Daten 'pruefen'
    # Über .NET statt Start-Process -Wait: Das meldet bei schnell endenden Programmen manchmal
    # „process has exited“, obwohl alles gelaufen ist.
    $start = [Diagnostics.ProcessStartInfo]::new($infobereich, '--pruefen')
    $start.UseShellExecute = $false
    $start.RedirectStandardError = $true
    $p = [Diagnostics.Process]::Start($start)
    $ausgabe = $p.StandardError.ReadToEnd()
    $p.WaitForExit()
    $ausgabe -split "`r?`n" | Where-Object { $_ } | ForEach-Object { Write-Host "  $_" }
    Pruefe ($p.ExitCode -eq 0) 'Selbsttest von Riegel.exe (Symbole, Fenster, Menü)'
    Pruefe ((Sicherungen).Count -eq 2) 'je Versuch eine Sicherung'
    $acl = Get-Acl -LiteralPath (Sicherungen)[-1].FullName
    $sids = @($acl.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier]) | ForEach-Object { $_.IdentityReference.Value } | Sort-Object -Unique)
    Pruefe ($acl.AreAccessRulesProtected -and ($sids -join ',') -eq 'S-1-5-18,S-1-5-32-544') 'Sicherung nur für SYSTEM und Administratoren'
    Pruefe ((Installer $paketNeu @()) -eq 0) 'Wiederholung meldet bereits installiert'
    Pruefe ((Sicherungen).Count -eq 2) 'keine weitere Sicherung'

    Write-Host '--- Zurück zur vorigen Version'
    Pruefe ((Installer $paketNeu @('-Zurueck', '-Bestaetigt')) -eq 0) 'Zurück gelingt'
    Pruefe-Riegel 'Nach dem Zurückgehen' $AltCommit $paketAlt
    Daten 'pruefen'
    Pruefe ((Installer $paketNeu @()) -eq 0) 'Erneute Aktualisierung gelingt'
    Pruefe-Riegel 'Nach erneuter Aktualisierung' $NeuCommit $paketNeu

    Write-Host '--- Entfernen, Daten bleiben'
    Pruefe ((Installer $paketNeu @('-Entfernen', '-Bestaetigt')) -eq 0) 'Entfernen gelingt'
    Pruefe-Entfernt 'Nach dem Entfernen'
    Pruefe ((Test-Path -LiteralPath (Join-Path $core 'sainfra.json')) -and (Test-Path -LiteralPath (Join-Path $daten 'Altbestand'))) 'Nach dem Entfernen: Daten und Sicherungen bleiben'
    Pruefe ((Installer $paketNeu @('-Entfernen', '-Bestaetigt')) -eq 0) 'Zweites Entfernen meldet nicht installiert'

    Write-Host '--- Neu installieren auf den vorhandenen Daten'
    Pruefe ((Installer $paketNeu @()) -eq 0) 'Neuinstallation gelingt'
    Pruefe-Riegel 'Nach der Neuinstallation auf vorhandenen Daten' $NeuCommit $paketNeu
    Daten 'pruefen'

    Write-Host '--- Umzug: Sichern auf einen USB-Stick'
    foreach ($n in @('SAInfraAgent', 'SAInfraCore')) { Stop-Service -Name $n -Force }
    Daten 'ergaenzen'
    foreach ($n in @('SAInfraCore', 'SAInfraAgent')) { Start-Service -Name $n }
    Daten 'pruefen'
    Diskpart @("create vdisk file=`"$stickDatei`" maximum=128 type=expandable", "select vdisk file=`"$stickDatei`"", 'attach vdisk',
        'create partition primary', 'format fs=exfat quick label=STICK', 'assign letter=R')
    Pruefe ((Installer $programmOrdner @('-Sichern', $stick)) -eq 0) 'Sichern gelingt'
    Pruefe-Riegel 'Nach dem Sichern' $NeuCommit $paketNeu
    Daten 'pruefen'
    $kopie = Get-ChildItem -LiteralPath $stick -Directory -Filter 'Riegel-Sicherung-*'
    Copy-Item -LiteralPath $kopie.FullName -Destination $umzug -Recurse
    Sicherung-Datei 'herunterladen' (Join-Path $umzug 'umzug.riegel')

    Write-Host '--- Entfernen samt Daten'
    Pruefe ((Installer $paketNeu @('-Entfernen', '-DatenLoeschen', '-Bestaetigt')) -eq 0) 'Entfernen samt Daten gelingt'
    Pruefe-Entfernt 'Nach dem Entfernen samt Daten'
    Pruefe (-not (Test-Path -LiteralPath $daten)) 'Nach dem Entfernen samt Daten: Datenordner gelöscht'

    Write-Host '--- Umzug: Datei aus der Oberfläche auf einem leeren Rechner hochladen'
    Umzug-Als-Datei (Join-Path $umzug 'umzug.riegel')

    Write-Host '--- Neu installieren auf einem leeren Rechner'
    Pruefe ((Installer $paketNeu @()) -eq 0) 'Neuinstallation ohne Daten gelingt'
    Pruefe-Riegel 'Neu auf leerem Rechner' $NeuCommit $paketNeu
    $status = Invoke-WebRequest -Uri 'http://127.0.0.1:8053/' -UseBasicParsing -TimeoutSec 5
    Pruefe ($status.StatusCode -eq 200) 'Neu auf leerem Rechner: Oberfläche erreichbar'

    Write-Host '--- Umzug: Übernehmen vom USB-Stick'
    Pruefe ((Installer $programmOrdner @('-Uebernehmen', $stick, '-Bestaetigt')) -eq 0) 'Übernehmen gelingt'
    Pruefe-Riegel 'Nach dem Übernehmen' $NeuCommit $paketNeu
    Daten 'pruefen'
    Pruefe-Sperre 'Nach dem Übernehmen'
    $kaputt = Join-Path $kopie.FullName 'Core\sainfra.json'
    $summen = Join-Path $kopie.FullName 'SHA256SUMS'
    $vorher = (Hash $kaputt).ToLowerInvariant()
    [IO.File]::WriteAllText($kaputt, 'kaputt')
    Pruefe ((Installer $programmOrdner @('-Uebernehmen', $stick, '-Bestaetigt')) -ne 0) 'Beschädigte Sicherung wird abgelehnt'
    [IO.File]::WriteAllText($summen, [IO.File]::ReadAllText($summen).Replace($vorher, (Hash $kaputt).ToLowerInvariant()))
    Pruefe ((Installer $programmOrdner @('-Uebernehmen', $stick, '-Bestaetigt')) -ne 0) 'Riegel startet mit der Sicherung nicht'
    Pruefe-Riegel 'Nach misslungenem Übernehmen' $NeuCommit $paketNeu
    Daten 'pruefen'
    Diskpart @("select vdisk file=`"$stickDatei`"", 'detach vdisk')

    Pruefe ((Installer $paketNeu @('-Entfernen', '-DatenLoeschen', '-Bestaetigt')) -eq 0) 'Abschließendes Entfernen gelingt'
    Pruefe-Entfernt 'Zum Schluss'
    Write-Host 'Installer unter Windows geprüft.'
} catch {
    Write-Host "FEHLER: $($_.Exception.Message)"
    foreach ($log in @((Join-Path $core 'sainfra.log'), (Join-Path $agent 'sainfra.log'))) {
        if (Test-Path -LiteralPath $log) { Write-Host "--- $log"; Get-Content -LiteralPath $log -Tail 40 | ForEach-Object { Write-Host "  $_" } }
    }
    Get-CimInstance Win32_Service -Filter "Name like 'SAInfra%'" | Format-List Name, State, StartMode, PathName | Out-Host
    exit 1
}
