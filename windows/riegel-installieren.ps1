# =====================================================================
#  Riegel für Windows installieren, aktualisieren oder entfernen
#
#  Am einfachsten über „Riegel installieren.cmd“ im selben Ordner (Doppelklick).
#
#  Ohne Schalter:
#    - Neu: richtet Riegel auf diesem Rechner ein. Programm unter
#      %ProgramFiles%\SlowAutomatics Infrastructure, Daten unter
#      %ProgramData%\SlowAutomatics Infrastructure, Dienste SAInfraCore (Webfilter) und
#      SAInfraAgent (Namensauflösungsregel für diesen Rechner), Firewall-Regeln für das Heimnetz
#      und für deine Geräte, Riegel im Infobereich und ein Eintrag unter
#      Einstellungen › Apps.
#    - Vorhanden: aktualisiert Riegel. Vorher sichert es Programm, Daten und Einstellungen
#      unter %ProgramData%\SlowAutomatics Infrastructure\Altbestand. Startet das neue Riegel
#      nicht, stellt es den vorigen Stand selbst wieder her.
#
#  -Entfernen       nimmt Riegel wieder vom Rechner. Die Daten (Sperrliste, Einstellungen,
#                   Schlüssel) bleiben, außer mit -DatenLoeschen.
#  -Zurueck         stellt den Stand vor der letzten Aktualisierung wieder her.
#  -Sichern E:\     Umzug: legt auf dem Stick E: einen Ordner „Riegel-Sicherung-…“ mit allen Daten an.
#  -Uebernehmen E:\ Umzug: ersetzt die Daten von Riegel auf diesem Rechner durch die neueste
#                   Sicherung vom Stick E:, auch wenn sie von einem Linux-Rechner stammt.
# =====================================================================
[CmdletBinding()]
param(
    [switch]$Entfernen,
    [switch]$DatenLoeschen,
    [switch]$Zurueck,
    [string]$Sicherung,
    [string]$Sichern,
    [string]$Uebernehmen,
    [switch]$Bestaetigt,
    # Im eigenen Fenster gestartet: am Ende auf Enter warten.
    [switch]$Fenster,
    # Nur für die CI: löst nach dem Austausch einen Fehler aus, um den Rückweg zu prüfen.
    [switch]$TestFehlerNachTausch
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

# Ohne Administratorrechte (etwa beim Deinstallieren über Einstellungen › Apps) fragt Windows nach.
$ich = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
if (-not $ich.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    $weiter = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', ('"' + $PSCommandPath + '"'), '-Fenster')
    foreach ($eintrag in $PSBoundParameters.GetEnumerator()) {
        if ($eintrag.Value -is [System.Management.Automation.SwitchParameter]) {
            if ($eintrag.Value.IsPresent) { $weiter += '-' + $eintrag.Key }
        } else {
            # Ein Backslash am Ende (E:\) würde sonst das schließende Anführungszeichen schlucken.
            $weiter += @('-' + $eintrag.Key, ('"' + ($eintrag.Value -replace '(\\+)$', '$1$1') + '"'))
        }
    }
    Start-Process -FilePath 'powershell.exe' -Verb RunAs -ArgumentList $weiter
    return
}
# Im eigenen Fenster (Doppelklick, Einstellungen › Apps): Meldungen stehen lassen, bis Enter kommt.
if ($Fenster) {
    $weiter = @{}
    foreach ($eintrag in $PSBoundParameters.GetEnumerator()) { if ($eintrag.Key -ne 'Fenster') { $weiter[$eintrag.Key] = $eintrag.Value } }
    try {
        & $PSCommandPath @weiter
    } catch {
        Write-Host ''
        Write-Host "Fehler: $($_.Exception.Message)" -ForegroundColor Red
    }
    Write-Host ''
    Read-Host 'Enter drücken zum Schließen' | Out-Null
    return
}

# Technische Kennungen bleiben bis zu einer Umbenennung mit Migrationsweg.
$produkt = 'SlowAutomatics Infrastructure'
$programme = if ($env:ProgramW6432) { $env:ProgramW6432 } else { $env:ProgramFiles }
$programmOrdner = Join-Path $programme $produkt
$programm = Join-Path $programmOrdner 'sainfra.exe'
$datenOrdner = Join-Path $env:ProgramData $produkt
$altbestand = Join-Path $datenOrdner 'Altbestand'
# Riegel im Infobereich (seit 5.0): ein kleines Fensterprogramm je angemeldetem Benutzer.
$infobereichExe = Join-Path $programmOrdner 'Riegel.exe'
$infobereichSymbol = Join-Path $programmOrdner 'riegel.ico'
$infobereichLink = Join-Path ([Environment]::GetFolderPath('CommonPrograms')) 'Riegel.lnk'
$autostartSchluessel = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Run'
$autostartName = 'Riegel'
$datenTeile = @('Core', 'Agent')
$coreOrdner = Join-Path $datenOrdner 'Core'
$agentOrdner = Join-Path $datenOrdner 'Agent'
$kopplungDatei = Join-Path $coreOrdner 'lokal-agent.json'
$filterAdresse = '127.0.0.53'
$installiertesSkript = Join-Path $programmOrdner 'riegel-installieren.ps1'
$appSchluessel = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\Riegel'
$firewallGruppe = "$produkt Webfilter"
$nrptSchluessel = "HKLM:\SOFTWARE\$produkt"
$erlaubteSchalter = @{
    SAInfraCore  = @('--daten', '--dns', '--web', '--upstream', '--agent-kopplung')
    SAInfraAgent = @('--kopplung', '--kopplung-folgen', '--daten', '--nrpt', '--intervall', '--hosts-datei')
}

function Melde([string]$Text) { Write-Host $Text }

# Windows PowerShell 5.1 wertet stderr nativer Programme bei 'Stop' als Fehler; daher hier lockern.
function Starte-Programm([string]$Datei, [string[]]$Argumente) {
    $vorher = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        $ausgabe = & $Datei @Argumente 2>$null
        return @{ Code = $LASTEXITCODE; Ausgabe = ($ausgabe | Out-String) }
    } finally {
        $ErrorActionPreference = $vorher
    }
}

function Lies-Build([string]$Datei) {
    $r = Starte-Programm $Datei @('version', '--json')
    if ($r.Code -ne 0) { throw "$Datei meldet keine Version." }
    $b = $r.Ausgabe | ConvertFrom-Json
    if (-not $b.version -or -not $b.commit) { throw "$Datei meldet keine vollständige Version." }
    return $b
}

function Lies-Dienst([string]$Name) {
    return Get-CimInstance Win32_Service -Filter "Name='$Name'"
}

function Web-Adresse {
    $d = Lies-Dienst 'SAInfraCore'
    if ($d -and $d.PathName -match '--web\s+"?([0-9.]+:[0-9]+)"?') { return $Matches[1] }
    return '127.0.0.1:8053'
}

function Ist-Bereit([string]$Adresse) {
    try {
        $anfrage = [Net.HttpWebRequest]::Create("http://$Adresse/api/bereit")
        $anfrage.Proxy = $null
        $anfrage.Timeout = 3000
        $anfrage.ReadWriteTimeout = 3000
        $anfrage.Headers.Add('X-SAInfra', '1')
        $antwort = $anfrage.GetResponse()
        try {
            $text = (New-Object IO.StreamReader($antwort.GetResponseStream())).ReadToEnd()
        } finally {
            $antwort.Close()
        }
        return [bool](($text | ConvertFrom-Json).bereit)
    } catch {
        return $false
    }
}

function Warte-Bereit([int]$Sekunden) {
    $adresse = Web-Adresse
    $ende = (Get-Date).AddSeconds($Sekunden)
    while ((Get-Date) -lt $ende) {
        if (Ist-Bereit $adresse) { return }
        Start-Sleep -Milliseconds 500
    }
    throw "Riegel antwortet nach $Sekunden Sekunden nicht unter http://$adresse."
}

function Halte-Dienste-An {
    foreach ($name in @('SAInfraAgent', 'SAInfraCore')) {
        $s = Get-Service -Name $name -ErrorAction SilentlyContinue
        if ($s -and $s.Status -ne 'Stopped') {
            Stop-Service -Name $name -Force
            $s.WaitForStatus('Stopped', [TimeSpan]::FromSeconds(60))
        }
    }
}

function Starte-Dienst([string]$Name) {
    Start-Service -Name $Name
    (Get-Service -Name $Name).WaitForStatus('Running', [TimeSpan]::FromSeconds(60))
}

function Neuer-Sicherungsordner {
    if (-not (Test-Path -LiteralPath $altbestand)) { New-Item -ItemType Directory -Path $altbestand | Out-Null }
    $ziel = Join-Path $altbestand ('Riegel-Aktualisierung-' + (Get-Date -Format 'yyyyMMdd-HHmmss'))
    New-Item -ItemType Directory -Path $ziel | Out-Null
    # Die Sicherung enthält Schlüssel: nur SYSTEM und Administratoren.
    $acl = New-Object Security.AccessControl.DirectorySecurity
    $acl.SetAccessRuleProtection($true, $false)
    $acl.SetOwner((New-Object Security.Principal.SecurityIdentifier 'S-1-5-32-544'))
    foreach ($sid in @('S-1-5-18', 'S-1-5-32-544')) {
        $acl.AddAccessRule((New-Object Security.AccessControl.FileSystemAccessRule(
            (New-Object Security.Principal.SecurityIdentifier $sid), 'FullControl', 'ContainerInherit,ObjectInherit', 'None', 'Allow')))
    }
    Set-Acl -LiteralPath $ziel -AclObject $acl
    return $ziel
}

# robocopy kommt mit langen Pfaden zurecht. /COPY:DAT: Zieldateien erben die Rechte ihres Ordners.
function Spiegele([string]$Von, [string]$Nach) {
    if (-not (Test-Path -LiteralPath $Nach)) { New-Item -ItemType Directory -Path $Nach | Out-Null }
    $r = Starte-Programm 'robocopy.exe' @($Von, $Nach, '/MIR', '/COPY:DAT', '/DCOPY:DAT', '/R:2', '/W:1', '/NFL', '/NDL', '/NJH', '/NJS', '/NP')
    if ($r.Code -ge 8) { throw "Kopieren von $Von nach $Nach fehlgeschlagen (robocopy $($r.Code))." }
}

function Ersetze-Datei([string]$Quelle, [string]$Ziel) {
    $acl = Get-Acl -LiteralPath $Ziel
    for ($versuch = 1; ; $versuch++) {
        try {
            Copy-Item -LiteralPath $Quelle -Destination ($Ziel + '.neu') -Force
            Move-Item -LiteralPath ($Ziel + '.neu') -Destination $Ziel -Force
            break
        } catch {
            if ($versuch -ge 10) { throw }
            Start-Sleep -Seconds 1
        }
    }
    Set-Acl -LiteralPath $Ziel -AclObject $acl
    # Ohne Download-Markierung startet Windows die Datei ohne SmartScreen-Rückfrage.
    Unblock-File -LiteralPath $Ziel -ErrorAction SilentlyContinue
    if ((Get-FileHash -LiteralPath $Ziel -Algorithm SHA256).Hash -ne (Get-FileHash -LiteralPath $Quelle -Algorithm SHA256).Hash) {
        throw "$Ziel wurde nicht vollständig ersetzt."
    }
}

# ------------------------- Riegel im Infobereich -------------------------
function Beende-Infobereich {
    Get-Process -Name 'Riegel' -ErrorAction SilentlyContinue |
        Where-Object { $_.Path -and $_.Path -ieq $infobereichExe } | Stop-Process -Force -ErrorAction SilentlyContinue
}

function Lies-Autostart {
    $k = Get-Item -LiteralPath $autostartSchluessel -ErrorAction SilentlyContinue
    if (-not $k) { return $null }
    return $k.GetValue($autostartName, $null)
}

function Entferne-Infobereich {
    Beende-Infobereich
    if ($null -ne (Lies-Autostart)) { Remove-ItemProperty -Path $autostartSchluessel -Name $autostartName }
    foreach ($p in @($infobereichLink, $infobereichExe, $infobereichSymbol)) {
        if (Test-Path -LiteralPath $p) { Remove-Item -LiteralPath $p -Force }
    }
}

# Startet Riegel im Infobereich über den Startmenü-Eintrag. explorer.exe öffnet ihn in der
# Sitzung des angemeldeten Benutzers und ohne Administratorrechte, auch wenn dieses Skript
# als Administrator läuft. Riegel öffnet dabei auch sein Fenster.
# Beim Aktualisieren über die Oberfläche läuft dieses Skript als SYSTEM, ohne Sitzung am Bildschirm.
# Dann startet eine einmalige Aufgabe das Symbol beim angemeldeten Benutzer, ohne Fenster.
function Starte-Infobereich {
    if ($env:CI -or -not (Test-Path -LiteralPath $infobereichLink)) { return }
    if ([Security.Principal.WindowsIdentity]::GetCurrent().IsSystem) {
        $aufgabe = 'Riegel im Infobereich starten'
        try {
            $befehl = (Lies-Autostart)
            if (-not $befehl) { return }
            $argumente = $befehl.Substring($befehl.IndexOf('"', 1) + 1).Trim()
            Register-ScheduledTask -TaskName $aufgabe -Force `
                -Action (New-ScheduledTaskAction -Execute ('"' + $infobereichExe + '"') -Argument $argumente) `
                -Principal (New-ScheduledTaskPrincipal -GroupId 'S-1-5-32-545' -RunLevel Limited) `
                -Settings (New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero)) | Out-Null
            Start-ScheduledTask -TaskName $aufgabe
            Start-Sleep -Seconds 3
        } catch {
            Write-Warning "Das Symbol im Infobereich startet erst bei der nächsten Anmeldung: $($_.Exception.Message)"
        } finally {
            Unregister-ScheduledTask -TaskName $aufgabe -Confirm:$false -ErrorAction SilentlyContinue
        }
        return
    }
    Start-Process -FilePath (Join-Path $env:SystemRoot 'explorer.exe') -ArgumentList ('"' + $infobereichLink + '"')
}

# Richtet Riegel.exe aus dem Paket ein. Ist alles schon so, bleibt das laufende Programm stehen.
function Richte-Infobereich-Ein {
    $quelle = Join-Path $PSScriptRoot 'Riegel.exe'
    $symbol = Join-Path $PSScriptRoot 'riegel.ico'
    if (-not (Test-Path -LiteralPath $quelle)) { return 'nicht im Paket' }
    $adresse = Web-Adresse
    $argumente = ''
    if ($adresse -ne '127.0.0.1:8053') { $argumente = "--web $adresse" }
    $autostart = ('"' + $infobereichExe + '" --hintergrund ' + $argumente).Trim()
    if ((Test-Path -LiteralPath $infobereichExe) -and (Test-Path -LiteralPath $infobereichLink) -and
        (Lies-Autostart) -eq $autostart -and
        (Get-FileHash -LiteralPath $infobereichExe -Algorithm SHA256).Hash -eq (Get-FileHash -LiteralPath $quelle -Algorithm SHA256).Hash) {
        return 'unverändert'
    }
    Beende-Infobereich
    for ($versuch = 1; ; $versuch++) {
        try {
            Copy-Item -LiteralPath $quelle -Destination $infobereichExe -Force
            break
        } catch {
            if ($versuch -ge 10) { throw }
            Start-Sleep -Seconds 1
        }
    }
    if (Test-Path -LiteralPath $symbol) { Copy-Item -LiteralPath $symbol -Destination $infobereichSymbol -Force }
    Unblock-File -LiteralPath $infobereichExe -ErrorAction SilentlyContinue
    $link = (New-Object -ComObject WScript.Shell).CreateShortcut($infobereichLink)
    $link.TargetPath = $infobereichExe
    $link.Arguments = $argumente
    $link.WorkingDirectory = $programmOrdner
    $link.Description = 'Riegel öffnen'
    if (Test-Path -LiteralPath $infobereichSymbol) { $link.IconLocation = "$infobereichSymbol,0" }
    $link.Save()
    New-ItemProperty -Path $autostartSchluessel -Name $autostartName -Value $autostart -PropertyType String -Force | Out-Null
    return 'eingerichtet'
}

function Stelle-Wieder-Her([string]$Ordner) {
    $z = [IO.File]::ReadAllText((Join-Path $Ordner 'zustand.json')) | ConvertFrom-Json
    if ([int]($z.alt.version -split '\.')[0] -lt 5) {
        throw "Diese Sicherung enthält Version $($z.alt.version). Dorthin führt kein Weg zurück."
    }
    Melde "Stelle den Stand vom $($z.erstellt) wieder her (Version $($z.alt.version)) …"
    Halte-Dienste-An
    Ersetze-Datei (Join-Path $Ordner 'programm\sainfra.exe') $programm
    foreach ($teil in $datenTeile) {
        $gesichert = Join-Path $Ordner "daten\$teil"
        if (Test-Path -LiteralPath $gesichert) { Spiegele $gesichert (Join-Path $datenOrdner $teil) }
    }
    # Riegel im Infobereich: so, wie es vor der Aktualisierung war. Ältere Sicherungen kennen es nicht.
    $vorher = $z.PSObject.Properties['infobereich']
    $gesichert = Join-Path $Ordner 'programm\Riegel.exe'
    $infobereichVorher = $vorher -and $vorher.Value -eq 'vorhanden' -and (Test-Path -LiteralPath $gesichert)
    if ($infobereichVorher) {
        Beende-Infobereich
        Copy-Item -LiteralPath $gesichert -Destination $infobereichExe -Force
    } else {
        Entferne-Infobereich
    }
    $dienste = @(@($z.dienste) | Where-Object { $_.name -eq 'SAInfraCore' -or $_.name -eq 'SAInfraAgent' })
    foreach ($d in $dienste) {
        $art = @{ Auto = 'Automatic'; Manual = 'Manual'; Disabled = 'Disabled' }[[string]$d.startMode]
        if ($art) { Set-Service -Name $d.name -StartupType $art }
    }
    foreach ($name in @('SAInfraCore', 'SAInfraAgent')) {
        $d = $dienste | Where-Object { $_.name -eq $name }
        if ($d -and $d.state -eq 'Running') {
            if ($name -eq 'SAInfraAgent') { Warte-Bereit 120 }
            Starte-Dienst $name
        }
    }
    Melde "Wiederhergestellt: $((Lies-Build $programm).version)."
    if ($infobereichVorher) { Starte-Infobereich }
}

function Neueste-Sicherung {
    if (-not (Test-Path -LiteralPath $altbestand)) { return $null }
    $kandidat = Get-ChildItem -LiteralPath $altbestand -Directory |
        Where-Object { $_.Name -match '^Riegel-Aktualisierung-\d{8}-\d{6}$' -and (Test-Path -LiteralPath (Join-Path $_.FullName 'zustand.json')) } |
        Sort-Object Name -Descending | Select-Object -First 1
    if ($kandidat) { return $kandidat.FullName }
    return $null
}

# --------------------- Neu einrichten, App-Eintrag, Entfernen ---------------------
# Nur SYSTEM, Administratoren und auf Wunsch das Dienstkonto des Webfilters dürfen hinein.
function Privater-Ordner([string]$Pfad, [string]$Dienstname) {
    New-Item -ItemType Directory -Force -Path $Pfad | Out-Null
    $acl = New-Object Security.AccessControl.DirectorySecurity
    $acl.SetAccessRuleProtection($true, $false)
    $acl.SetOwner((New-Object Security.Principal.SecurityIdentifier 'S-1-5-32-544'))
    $ids = @('S-1-5-18', 'S-1-5-32-544')
    if ($Dienstname) { $ids += (New-Object Security.Principal.NTAccount "NT SERVICE\$Dienstname").Translate([Security.Principal.SecurityIdentifier]).Value }
    foreach ($id in $ids) {
        $acl.AddAccessRule((New-Object Security.AccessControl.FileSystemAccessRule(
            (New-Object Security.Principal.SecurityIdentifier $id), 'FullControl', 'ContainerInherit,ObjectInherit', 'None', 'Allow')))
    }
    Set-Acl -LiteralPath $Pfad -AclObject $acl
}

# Startet beide Dienste. Der Agent braucht die Kopplung, die der Webfilter beim Start schreibt.
function Starte-Riegel {
    Starte-Dienst 'SAInfraCore'
    Warte-Bereit 120
    for ($i = 0; $i -lt 60 -and -not (Test-Path -LiteralPath $kopplungDatei); $i++) { Start-Sleep -Milliseconds 500 }
    if (-not (Test-Path -LiteralPath $kopplungDatei)) { throw 'Der Webfilter hat keine Kopplung für die Durchsetzung geschrieben.' }
    Starte-Dienst 'SAInfraAgent'
}

function Pruefe-Sc([string[]]$Argumente) {
    $r = Starte-Programm 'sc.exe' $Argumente
    if ($r.Code -ne 0) { throw "sc.exe $($Argumente[0]) $($Argumente[1]) meldet Code $($r.Code)." }
}

function Richte-Dienst-Ein([string]$Name, [string]$Befehl, [string]$Konto, [string]$Beschreibung) {
    # Virtuelle Dienstkonten (NT SERVICE\…) brauchen kein Passwort.
    $r = Invoke-CimMethod -ClassName Win32_Service -MethodName Create -Arguments @{
        Name = $Name; DisplayName = $Name; PathName = $Befehl; ServiceType = [byte]16
        ErrorControl = [byte]1; StartMode = 'Automatic'; StartName = $Konto; DesktopInteract = $false
    }
    if ($r.ReturnValue -ne 0) { throw "Dienst $Name ließ sich nicht anlegen (Code $($r.ReturnValue))." }
    Pruefe-Sc @('description', $Name, $Beschreibung)
    Pruefe-Sc @('sidtype', $Name, 'unrestricted')
    Pruefe-Sc @('failure', $Name, 'reset=', '86400', 'actions=', 'restart/5000/restart/15000/restart/60000')
}

# Eingehend nur für den Webfilter-Dienst: Heimnetz (DNS, nur aus dem eigenen Teilnetz) und der
# Zugang für deine Geräte (TCP 8853, dorthin leitet der Router weiter, für Android auch von 853).
function Richte-Firewall-Ein([switch]$NurFehlende) {
    $regeln = @(
        @{ Name = 'SAInfra-DoH-TCP'; Anzeige = 'Riegel: iPhone, iPad und Computer'; Protokoll = 'TCP'; Port = '8853'; Fern = 'Any' },
        @{ Name = 'SAInfra-Heimnetz-DNS-UDP'; Anzeige = 'Riegel: Webfilter für das Heimnetz (UDP)'; Protokoll = 'UDP'; Port = '53'; Fern = 'LocalSubnet' },
        @{ Name = 'SAInfra-Heimnetz-DNS-TCP'; Anzeige = 'Riegel: Webfilter für das Heimnetz (TCP)'; Protokoll = 'TCP'; Port = '53'; Fern = 'LocalSubnet' }
    )
    $neu = 0
    foreach ($r in $regeln) {
        if (Get-NetFirewallRule -Name $r.Name -ErrorAction SilentlyContinue) {
            if ($NurFehlende) { continue }
            Remove-NetFirewallRule -Name $r.Name
        }
        New-NetFirewallRule -Name $r.Name -DisplayName $r.Anzeige -Group $firewallGruppe -Direction Inbound -Action Allow `
            -Protocol $r.Protokoll -LocalPort $r.Port -RemoteAddress $r.Fern -Program $programm -Service 'SAInfraCore' `
            -Profile Any -EdgeTraversalPolicy Block | Out-Null
        $neu++
    }
    return $neu
}

# Eintrag unter Einstellungen › Apps. Das Skript liegt dafür auch im Programmordner.
function Richte-App-Eintrag-Ein([string]$Version) {
    if ($PSCommandPath -ine $installiertesSkript) { Copy-Item -LiteralPath $PSCommandPath -Destination $installiertesSkript -Force }
    Unblock-File -LiteralPath $installiertesSkript -ErrorAction SilentlyContinue
    New-Item -Path $appSchluessel -Force | Out-Null
    $werte = [ordered]@{
        DisplayName     = 'Riegel'
        DisplayVersion  = $Version
        Publisher       = 'Florian Bottermann-Noga'
        InstallLocation = $programmOrdner
        UninstallString = 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File "' + $installiertesSkript + '" -Entfernen -Fenster'
    }
    if (Test-Path -LiteralPath $infobereichSymbol) { $werte['DisplayIcon'] = $infobereichSymbol }
    foreach ($w in $werte.GetEnumerator()) {
        New-ItemProperty -LiteralPath $appSchluessel -Name $w.Key -PropertyType String -Value $w.Value -Force | Out-Null
    }
    foreach ($n in @('NoModify', 'NoRepair')) { New-ItemProperty -LiteralPath $appSchluessel -Name $n -PropertyType DWord -Value 1 -Force | Out-Null }
}

# Wie MischeHosts im Programm: nur der eigene Abschnitt geht, fehlt die Endmarke, nur dessen erste Zeile.
function Entferne-Hosts-Abschnitt {
    $hosts = Join-Path $env:SystemRoot 'System32\drivers\etc\hosts'
    if (-not (Test-Path -LiteralPath $hosts)) { return $false }
    $zeilen = @([IO.File]::ReadAllLines($hosts))
    $behalten = New-Object System.Collections.Generic.List[string]
    $geaendert = $false
    for ($i = 0; $i -lt $zeilen.Count; $i++) {
        $z = $zeilen[$i].Trim()
        if ($z.StartsWith('# >>> SlowAutomatics Infrastructure') -or $z.StartsWith('# >>> Riegel')) {
            $geaendert = $true
            for ($j = $i + 1; $j -lt $zeilen.Count; $j++) {
                $e = $zeilen[$j].Trim()
                if ($e.StartsWith('# <<< SlowAutomatics Infrastructure') -or $e.StartsWith('# <<< Riegel')) { $i = $j; break }
            }
            continue
        }
        $behalten.Add($zeilen[$i])
    }
    if ($geaendert) { [IO.File]::WriteAllLines($hosts, $behalten) }
    # Einmalige Sicherung des Originals durch das Programm; nach dem Entfernen überflüssig.
    $sicherung = "$hosts.sainfra-sicherung"
    if (Test-Path -LiteralPath $sicherung) { Remove-Item -LiteralPath $sicherung -Force }
    return $geaendert
}

function Entferne-Riegel([switch]$Daten) {
    $teile = @()
    Entferne-Infobereich
    Halte-Dienste-An
    foreach ($name in @('SAInfraAgent', 'SAInfraCore')) {
        if (Lies-Dienst $name) {
            Pruefe-Sc @('delete', $name)
            $teile += "Dienst $name"
        }
    }
    $nrpt = @(Get-DnsClientNrptRule -ErrorAction SilentlyContinue | Where-Object { $_.Comment -ceq $produkt })
    foreach ($r in $nrpt) { Remove-DnsClientNrptRule -Name $r.Name -Force }
    if ($nrpt.Count -gt 0) { $teile += "$($nrpt.Count) Namensauflösungsregeln" }
    if (Test-Path -LiteralPath $nrptSchluessel) { Remove-Item -LiteralPath $nrptSchluessel -Recurse -Force }
    if (Entferne-Hosts-Abschnitt) { $teile += 'Einträge in der Hosts-Datei' }
    $regeln = @(Get-NetFirewallRule -Group $firewallGruppe -ErrorAction SilentlyContinue)
    $regeln += @(Get-NetFirewallRule -Name 'SAInfra-DoH-TCP' -ErrorAction SilentlyContinue | Where-Object { $_.Group -ne $firewallGruppe })
    foreach ($r in $regeln) { Remove-NetFirewallRule -Name $r.Name }
    if ($regeln.Count -gt 0) { $teile += "$($regeln.Count) Firewall-Regeln" }
    if (Test-Path -LiteralPath $programmOrdner) {
        # Das Programm gibt seine Datei kurz nach dem Anhalten des Dienstes frei.
        for ($versuch = 1; ; $versuch++) {
            try { Remove-Item -LiteralPath $programmOrdner -Recurse -Force; break } catch {
                if ($versuch -ge 10) { throw }
                Start-Sleep -Seconds 1
            }
        }
        $teile += 'Programmordner'
    }
    if (Test-Path -LiteralPath $appSchluessel) { Remove-Item -LiteralPath $appSchluessel -Recurse -Force }
    [void](Starte-Programm 'ipconfig.exe' @('/flushdns'))
    if ($Daten -and (Test-Path -LiteralPath $datenOrdner)) {
        Remove-Item -LiteralPath $datenOrdner -Recurse -Force
        $teile += 'Daten'
    }
    return $teile
}

function Neu-Installieren($Build) {
    $angefangen = $false
    $datenVorher = Test-Path -LiteralPath $datenOrdner
    $kontoVorher = Test-Path -LiteralPath (Join-Path $coreOrdner 'sainfra.json')
    try {
        Melde 'Richte Riegel neu ein …'
        $angefangen = $true
        New-Item -ItemType Directory -Force -Path $programmOrdner | Out-Null
        Copy-Item -LiteralPath $neu -Destination $programm -Force
        Unblock-File -LiteralPath $programm -ErrorAction SilentlyContinue
        $kern = '"' + $programm + '" core --daten "' + $coreOrdner + '" --dns ' + $filterAdresse + ':53 --agent-kopplung "' + $kopplungDatei + '"'
        $durchsetzung = '"' + $programm + '" agent --kopplung "' + $kopplungDatei + '" --kopplung-folgen --daten "' + $agentOrdner + '" --nrpt ' + $filterAdresse + ' --intervall 30s'
        Richte-Dienst-Ein 'SAInfraCore' $kern 'NT SERVICE\SAInfraCore' 'Riegel: Webfilter für die Geräte der Familie.'
        Richte-Dienst-Ein 'SAInfraAgent' $durchsetzung 'LocalSystem' 'Riegel: leitet gesperrte Namen auf diesem Rechner über eine Namensauflösungsregel an den Webfilter.'
        Privater-Ordner $datenOrdner ''
        Privater-Ordner $coreOrdner 'SAInfraCore'
        Privater-Ordner $agentOrdner ''
        # Der Webfilter muss den Datenordner durchqueren, ohne die anderen Ordner darin zu lesen.
        $wurzel = Get-Acl -LiteralPath $datenOrdner
        $wurzel.AddAccessRule((New-Object Security.AccessControl.FileSystemAccessRule(
            (New-Object Security.Principal.NTAccount 'NT SERVICE\SAInfraCore'), 'Traverse', 'None', 'None', 'Allow')))
        Set-Acl -LiteralPath $datenOrdner -AclObject $wurzel
        [void](Richte-Firewall-Ein)

        Melde 'Starte Riegel …'
        Starte-Riegel
        if ((Lies-Build $programm).commit -ne $Build.commit) { throw 'Das eingerichtete Programm meldet einen anderen Stand.' }
    } catch {
        $ursache = $_.Exception.Message
        Write-Warning "Einrichtung nicht gelungen: $ursache"
        if ($angefangen) {
            Melde 'Nehme die angefangene Einrichtung zurück …'
            try { [void](Entferne-Riegel -Daten:(-not $datenVorher)) } catch { Write-Warning "Zurücknehmen unvollständig: $($_.Exception.Message)" }
        }
        throw "Einrichtung nicht gelungen. Ursache: $ursache"
    }

    # Gesperrte Namen brauchen den Webfilter auf 127.0.0.53:53. Belegt ein anderes Programm den
    # Port, lösen sie gar nicht auf.
    $prozess = (Lies-Dienst 'SAInfraCore').ProcessId
    $lauscht = $null
    for ($i = 0; $i -lt 20 -and -not $lauscht; $i++) {
        $lauscht = Get-NetUDPEndpoint -LocalAddress $filterAdresse -LocalPort 53 -ErrorAction SilentlyContinue | Where-Object OwningProcess -eq $prozess
        if (-not $lauscht) { Start-Sleep -Milliseconds 500 }
    }
    if (-not $lauscht) { Write-Warning "Der Webfilter lauscht nicht auf ${filterAdresse}:53. Ist der Port von einem anderen Programm belegt?" }

    $infobereichText = 'nicht eingerichtet'
    try {
        if ((Richte-Infobereich-Ein) -eq 'eingerichtet') { $infobereichText = 'eingerichtet (Startmenü „Riegel“, startet bei jeder Anmeldung)' }
    } catch {
        $infobereichText = "nicht eingerichtet: $($_.Exception.Message)"
        Write-Warning "Riegel im Infobereich $infobereichText"
    }
    try { Richte-App-Eintrag-Ein $Build.version } catch { Write-Warning "Eintrag unter Einstellungen › Apps: $($_.Exception.Message)" }
    Starte-Infobereich

    Melde ''
    Melde "Fertig: Riegel $($Build.version) ist eingerichtet (Commit $($Build.commit.Substring(0, 12)))."
    Melde "  Oberfläche:  http://$(Web-Adresse) (nur auf diesem Rechner)"
    if ($kontoVorher) {
        Melde '  Passwort:    Die vorhandenen Daten sind übernommen, es gilt dein bisheriges Passwort.'
    } else {
        Melde '  Passwort:    Das Adminpasswort legst du in der Oberfläche fest.'
        Melde '  Umzug:       Eine Sicherung vom alten Rechner übernimmst du mit -Uebernehmen (siehe Anleitung).'
    }
    Melde "  Infobereich: $infobereichText"
    Melde "  Daten:       $datenOrdner"
    Melde '  Entfernen:   Einstellungen › Apps › Riegel, oder dieses Skript mit -Entfernen.'
}

# --------------------------- Umzug: Sichern und Übernehmen ---------------------------
# Eine Sicherung für den Umzug ist ein Ordner „Riegel-Sicherung-<Datum>-<Uhrzeit>“. Darin liegen der
# Datenordner Core, die Prüfsumme jeder Datei (SHA256SUMS) und sicherung.json mit Version und
# System. Der Installer für Linux schreibt und liest dasselbe Format. Der Ordner Agent fehlt mit
# Absicht: Er ist ein Zwischenspeicher, den Riegel auf dem neuen Rechner neu anlegt.
function Laufwerk-Oder-Ordner([string]$Pfad) {
    if ($Pfad -match '^[A-Za-z]:$') { $Pfad += '\' }
    if (-not (Test-Path -LiteralPath $Pfad -PathType Container)) { throw "$Pfad gibt es nicht. Steckt der Stick, und stimmt der Laufwerksbuchstabe?" }
    return (Get-Item -LiteralPath $Pfad).FullName
}

# Eine Zeile je Datei unter Core, wie sha256sum: Prüfsumme, zwei Leerzeichen, Pfad mit „/“.
function Lies-Pruefsummen([string]$Ordner) {
    $core = (Get-Item -LiteralPath (Join-Path $Ordner 'Core')).FullName
    return @(Get-ChildItem -LiteralPath $core -Recurse -File -Force | ForEach-Object {
        (Get-FileHash -LiteralPath $_.FullName -Algorithm SHA256).Hash.ToLowerInvariant() + '  Core' + $_.FullName.Substring($core.Length).Replace('\', '/')
    } | Sort-Object)
}

function Sind-Gleich([string[]]$A, [string[]]$B) {
    return (@($A | Sort-Object) -join "`n") -ceq (@($B | Sort-Object) -join "`n")
}

# Ersetzt die Daten des Webfilters durch die aus $Von und startet Riegel damit. Der Agent beginnt
# ohne Zwischenspeicher: Sonst lehnte er eine Sperrliste ab, die älter ist als seine letzte.
function Setze-Daten([string]$Von) {
    Halte-Dienste-An
    Spiegele $Von $coreOrdner
    foreach ($datei in @('geraet-v2.json', 'policy-v2.json')) {
        $pfad = Join-Path $agentOrdner $datei
        if (Test-Path -LiteralPath $pfad) { Remove-Item -LiteralPath $pfad -Force }
    }
}

function Sichere-Fuer-Umzug([string]$Ziel) {
    if (-not (Test-Path -LiteralPath $programm) -or -not (Test-Path -LiteralPath (Join-Path $coreOrdner 'sainfra.json'))) {
        throw 'Riegel ist auf diesem Rechner nicht installiert oder hat noch keine Daten.'
    }
    $Ziel = Laufwerk-Oder-Ordner $Ziel
    $build = Lies-Build $programm
    $ordner = Join-Path $Ziel ('Riegel-Sicherung-' + (Get-Date -Format 'yyyyMMdd-HHmmss'))
    $liefen = @(Get-Service -Name 'SAInfraCore', 'SAInfraAgent' -ErrorAction SilentlyContinue | Where-Object { $_.Status -eq 'Running' } | ForEach-Object { $_.Name })
    Melde 'Halte Riegel kurz an und kopiere die Daten …'
    try {
        Halte-Dienste-An
        New-Item -ItemType Directory -Path $ordner | Out-Null
        Spiegele $coreOrdner (Join-Path $ordner 'Core')
        $summen = @(Lies-Pruefsummen $datenOrdner)
        if (-not (Sind-Gleich $summen (Lies-Pruefsummen $ordner))) { throw 'Die Kopie stimmt nicht mit den Daten überein.' }
        $utf8 = New-Object Text.UTF8Encoding($false)
        [IO.File]::WriteAllText((Join-Path $ordner 'SHA256SUMS'), (($summen -join "`n") + "`n"), $utf8)
        $angaben = [ordered]@{ version = $build.version; commit = $build.commit; system = 'windows'; erstellt = (Get-Date).ToString('dd.MM.yyyy HH:mm') }
        # Zuletzt: Nur eine vollständige Sicherung hat sicherung.json.
        [IO.File]::WriteAllText((Join-Path $ordner 'sicherung.json'), (($angaben | ConvertTo-Json -Compress) + "`n"), $utf8)
    } catch {
        $ursache = $_.Exception.Message
        if (Test-Path -LiteralPath $ordner) { Remove-Item -LiteralPath $ordner -Recurse -Force -ErrorAction SilentlyContinue }
        throw "Sichern nicht gelungen. Ursache: $ursache"
    } finally {
        if ($liefen -contains 'SAInfraCore') { Starte-Dienst 'SAInfraCore' }
        if ($liefen -contains 'SAInfraAgent') { Warte-Bereit 120; Starte-Dienst 'SAInfraAgent' }
    }
    Melde ''
    Melde "Fertig: $($summen.Count) Dateien gesichert und geprüft."
    Melde "  Sicherung: $ordner"
    Melde '  Sie enthält Schlüssel, Zugänge und den Verlauf. Gib den Stick nicht aus der Hand.'
    Melde '  Was du ab jetzt in Riegel änderst, steht nicht darin.'
    if ($ordner.StartsWith($env:SystemDrive, [StringComparison]::OrdinalIgnoreCase)) {
        Write-Warning "Die Sicherung liegt auf Laufwerk $env:SystemDrive. Beim Formatieren dieses Rechners geht sie verloren. Nimm einen USB-Stick."
    }
}

function Finde-Umzugssicherung([string]$Pfad) {
    $Pfad = Laufwerk-Oder-Ordner $Pfad
    if (Test-Path -LiteralPath (Join-Path $Pfad 'sicherung.json')) { return $Pfad }
    $neueste = Get-ChildItem -LiteralPath $Pfad -Directory -Filter 'Riegel-Sicherung-*' |
        Where-Object { Test-Path -LiteralPath (Join-Path $_.FullName 'sicherung.json') } | Sort-Object Name -Descending | Select-Object -First 1
    if (-not $neueste) { throw "Keine vollständige Sicherung von Riegel in $Pfad gefunden." }
    return $neueste.FullName
}

function Uebernimm-Umzug([string]$Pfad) {
    if (-not (Test-Path -LiteralPath $programm) -or -not (Lies-Dienst 'SAInfraCore')) { throw 'Bitte zuerst Riegel auf diesem Rechner installieren.' }
    $ordner = Finde-Umzugssicherung $Pfad
    $angaben = [IO.File]::ReadAllText((Join-Path $ordner 'sicherung.json')) | ConvertFrom-Json
    $build = Lies-Build $programm
    # Eine ältere Version kennt neuere Einstellungen nicht und verlöre sie beim ersten Speichern.
    if ([version]($angaben.version -split '-')[0] -gt [version]($build.version -split '-')[0]) {
        throw "Die Sicherung stammt aus Riegel $($angaben.version), installiert ist $($build.version). Bitte zuerst Riegel aktualisieren."
    }
    $summen = @([IO.File]::ReadAllLines((Join-Path $ordner 'SHA256SUMS')) | Where-Object { $_ })
    if (-not (Test-Path -LiteralPath (Join-Path $ordner 'Core\sainfra.json')) -or -not (Sind-Gleich $summen (Lies-Pruefsummen $ordner))) {
        throw 'Die Sicherung ist unvollständig oder beschädigt. Es wurde nichts verändert.'
    }
    Melde "Sicherung: $ordner"
    Melde "  vom $($angaben.erstellt), Riegel $($angaben.version), $($summen.Count) Dateien, vollständig"
    Melde 'Sperrliste, Passwort, Geräte, Einstellungen und Verlauf auf diesem Rechner werden dadurch ersetzt.'
    if (-not $Bestaetigt -and (Read-Host 'Sicherung übernehmen? (j/n)') -notmatch '^[jJ]') {
        Melde 'Abgebrochen. Es wurde nichts verändert.'
        return
    }
    $bisher = Join-Path $altbestand ('Vor-Uebernahme-' + (Get-Date -Format 'yyyyMMdd-HHmmss'))
    try {
        Halte-Dienste-An
        New-Item -ItemType Directory -Force -Path $bisher | Out-Null
        Spiegele $coreOrdner (Join-Path $bisher 'Core')
    } catch {
        Starte-Riegel
        throw
    }
    try {
        Setze-Daten (Join-Path $ordner 'Core')
        if (-not (Sind-Gleich $summen (Lies-Pruefsummen $datenOrdner))) { throw 'Die Daten kamen nicht vollständig an.' }
        Melde 'Starte Riegel …'
        Starte-Riegel
    } catch {
        $ursache = $_.Exception.Message
        Write-Warning "Übernehmen nicht gelungen: $ursache"
        Melde 'Stelle die bisherigen Daten wieder her …'
        Setze-Daten (Join-Path $bisher 'Core')
        Starte-Riegel
        throw "Übernehmen nicht gelungen. Riegel läuft wieder mit den bisherigen Daten. Ursache: $ursache"
    }
    Melde ''
    Melde 'Fertig: Riegel läuft mit den Daten aus der Sicherung.'
    Melde "  Oberfläche: http://$(Web-Adresse) (nur auf diesem Rechner). Es gilt das Passwort aus der Sicherung."
    Melde '  Router:     Prüfe, ob die Portfreigaben (443, für Android auch 853) auf diesen Rechner zeigen.'
    Melde "  Bisherige Daten dieses Rechners: $bisher"
}

if ($Sichern) { Sichere-Fuer-Umzug $Sichern; return }
if ($Uebernehmen) { Uebernimm-Umzug $Uebernehmen; return }

# --------------------------- Zurück zur vorigen Version ---------------------------
if ($Zurueck) {
    if (-not $Sicherung) { $Sicherung = Neueste-Sicherung }
    if (-not $Sicherung -or -not (Test-Path -LiteralPath (Join-Path $Sicherung 'zustand.json'))) {
        throw 'Keine Sicherung einer Aktualisierung gefunden.'
    }
    Melde "Sicherung: $Sicherung"
    Melde 'Änderungen, die seit der Aktualisierung in Riegel gemacht wurden, gehen dabei verloren.'
    if (-not $Bestaetigt -and (Read-Host 'Vorige Version wiederherstellen? (j/n)') -notmatch '^[jJ]') {
        Melde 'Abgebrochen. Es wurde nichts verändert.'
        return
    }
    Stelle-Wieder-Her $Sicherung
    return
}

# --------------------------- Entfernen ---------------------------
if ($Entfernen) {
    if (-not (Test-Path -LiteralPath $programm) -and -not (Lies-Dienst 'SAInfraCore')) {
        Melde 'Riegel ist auf diesem Rechner nicht installiert.'
        return
    }
    Melde 'Riegel wird von diesem Rechner entfernt. Die Sperren gelten hier dann nicht mehr,'
    Melde 'und deine Geräte erreichen Riegel unterwegs nicht mehr.'
    if ($DatenLoeschen) { Melde 'Auch Sperrliste, Einstellungen, Schlüssel und Sicherungen werden gelöscht.' }
    if (-not $Bestaetigt -and (Read-Host 'Riegel entfernen? (j/n)') -notmatch '^[jJ]') {
        Melde 'Abgebrochen. Es wurde nichts verändert.'
        return
    }
    $entfernt = @(Entferne-Riegel -Daten:$DatenLoeschen)
    Melde ''
    Melde 'Fertig: Riegel ist entfernt.'
    if ($entfernt.Count -gt 0) { Melde ('  Entfernt: ' + ($entfernt -join ', ')) }
    if (-not $DatenLoeschen -and (Test-Path -LiteralPath $datenOrdner)) {
        Melde "  Die Daten liegen weiter unter $datenOrdner."
        Melde '  Eine neue Installation übernimmt sie. Ganz löschen: dieses Skript mit -Entfernen -DatenLoeschen.'
    }
    return
}

# --------------------------- Aktualisieren ---------------------------
$neu = Join-Path $PSScriptRoot 'sainfra.exe'
if (-not (Test-Path -LiteralPath $neu)) { throw "sainfra.exe fehlt neben diesem Skript ($PSScriptRoot). Bitte das Skript aus dem entpackten Paket starten." }
if ((Test-Path -LiteralPath $programm) -and (Resolve-Path -LiteralPath $neu).ProviderPath -eq (Resolve-Path -LiteralPath $programm).ProviderPath) {
    throw 'Bitte das Skript aus dem entpackten Paket starten, nicht aus dem Programmordner.'
}
$buildNeu = Lies-Build $neu
if ([int]($buildNeu.version -split '\.')[0] -lt 5 -or $buildNeu.arbeitsbaum -ne 'sauber') {
    throw "Dieses Paket ($($buildNeu.version), $($buildNeu.arbeitsbaum)) ist kein geprüfter Riegel-Build."
}
if (-not (Test-Path -LiteralPath $programm) -and -not (Lies-Dienst 'SAInfraCore')) {
    Neu-Installieren $buildNeu
    return
}
if (-not (Test-Path -LiteralPath $programm)) {
    throw "Unvollständige Installation: Dienst SAInfraCore vorhanden, aber $programm fehlt. Bitte zuerst dieses Skript mit -Entfernen starten."
}
$buildAlt = Lies-Build $programm
Melde "Installiert: $($buildAlt.version) (Commit $($buildAlt.commit.Substring(0, 12)))"
Melde "Paket:       $($buildNeu.version) (Commit $($buildNeu.commit.Substring(0, 12)))"
if ($buildAlt.commit -eq $buildNeu.commit) {
    # Nur Riegel im Infobereich nachholen, falls es beim letzten Mal nicht geklappt hat.
    $infobereich = 'unverändert'
    try { $infobereich = Richte-Infobereich-Ein } catch { Write-Warning "Riegel im Infobereich: $($_.Exception.Message)" }
    if (-not (Test-Path -LiteralPath $appSchluessel)) {
        try { Richte-App-Eintrag-Ein $buildNeu.version } catch { Write-Warning "Eintrag unter Einstellungen › Apps: $($_.Exception.Message)" }
    }
    if ($infobereich -eq 'eingerichtet') {
        Starte-Infobereich
        Melde 'Diese Version ist bereits installiert. Riegel im Infobereich wurde nachträglich eingerichtet.'
    } else {
        Melde 'Diese Version ist bereits installiert. Es wurde nichts verändert.'
    }
    return
}

$dienste = @()
foreach ($name in @('SAInfraCore', 'SAInfraAgent')) {
    $d = Lies-Dienst $name
    if (-not $d) {
        throw "Unvollständige Installation: Dienst $name fehlt. Bitte zuerst dieses Skript mit -Entfernen starten."
    }
    if (-not $d.PathName.StartsWith('"' + $programm + '" ', [StringComparison]::OrdinalIgnoreCase)) {
        throw "Dienst $name startet ein anderes Programm: $($d.PathName)"
    }
    foreach ($m in [regex]::Matches($d.PathName, '(?<=\s)--[a-z-]+')) {
        if ($erlaubteSchalter[$name] -notcontains $m.Value) { throw "Dienst $name nutzt die unbekannte Einstellung $($m.Value)." }
    }
    $dienste += [pscustomobject][ordered]@{ name = $name; startMode = [string]$d.StartMode; state = [string]$d.State; pathName = $d.PathName; startName = $d.StartName }
}
if ((@($dienste) | Where-Object { $_.name -eq 'SAInfraCore' }).state -ne 'Running') {
    Melde 'Hinweis: SAInfraCore lief vor der Aktualisierung nicht.'
}

# Läuft vor dem Austausch etwas schief, kehren die Dienste in ihren Zustand zurück.
function Setze-Lauf-Fort {
    foreach ($name in @('SAInfraCore', 'SAInfraAgent')) {
        $d = @($dienste) | Where-Object { $_.name -eq $name }
        if ($d -and $d.state -eq 'Running') { Start-Service -Name $name -ErrorAction SilentlyContinue }
    }
}

# Ab hier wird verändert.
try {
    Melde 'Halte die Dienste an …'
    Halte-Dienste-An

    Melde 'Sichere Programm, Daten und Einstellungen …'
    $ordner = Neuer-Sicherungsordner
    New-Item -ItemType Directory -Path (Join-Path $ordner 'programm') | Out-Null
    Copy-Item -LiteralPath $programm -Destination (Join-Path $ordner 'programm\sainfra.exe')
    foreach ($teil in $datenTeile) {
        $quelle = Join-Path $datenOrdner $teil
        if (Test-Path -LiteralPath $quelle) { Spiegele $quelle (Join-Path $ordner "daten\$teil") }
    }
    $infobereich = 'neu'
    if (Test-Path -LiteralPath $infobereichExe) {
        Copy-Item -LiteralPath $infobereichExe -Destination (Join-Path $ordner 'programm\Riegel.exe')
        $infobereich = 'vorhanden'
    }
    Copy-Item -LiteralPath $PSCommandPath -Destination (Join-Path $ordner 'riegel-installieren.ps1')
    $zustand = [ordered]@{
        erstellt    = (Get-Date).ToString('dd.MM.yyyy HH:mm:ss')
        alt         = $buildAlt
        neu         = $buildNeu
        dienste     = $dienste
        infobereich = $infobereich
    }
    [IO.File]::WriteAllText((Join-Path $ordner 'zustand.json'), ($zustand | ConvertTo-Json -Depth 6), (New-Object Text.UTF8Encoding($false)))
} catch {
    Write-Warning "Vorbereitung nicht gelungen: $($_.Exception.Message)"
    Setze-Lauf-Fort
    throw "Aktualisierung abgebrochen, bevor etwas ersetzt wurde. Die bisherige Version läuft weiter. Ursache: $($_.Exception.Message)"
}
Melde "Sicherung: $ordner"

try {
    Melde 'Ersetze das Programm …'
    Ersetze-Datei $neu $programm
    if ($TestFehlerNachTausch) { throw 'Testfehler nach dem Austausch (nur CI).' }

    Melde 'Starte Riegel …'
    Starte-Dienst 'SAInfraCore'
    Warte-Bereit 120
    Starte-Dienst 'SAInfraAgent'
    $jetzt = Lies-Build $programm
    if ($jetzt.commit -ne $buildNeu.commit) { throw 'Nach dem Austausch meldet das Programm einen anderen Stand.' }
} catch {
    Write-Warning "Aktualisierung nicht gelungen: $($_.Exception.Message)"
    Melde 'Stelle die bisherige Version wieder her …'
    Stelle-Wieder-Her $ordner
    throw "Aktualisierung nicht gelungen. Die bisherige Version läuft wieder. Ursache: $($_.Exception.Message)"
}

# Erst nach dem erfolgreichen Start: Ein Fehler hier lässt das neue Riegel laufen.
$infobereichText = 'nicht eingerichtet'
try {
    switch (Richte-Infobereich-Ein) {
        'eingerichtet' { $infobereichText = 'eingerichtet (Startmenü „Riegel“, startet bei jeder Anmeldung)'; Starte-Infobereich }
        'unverändert' { $infobereichText = 'unverändert' }
        default { $infobereichText = 'nicht im Paket' }
    }
} catch {
    $infobereichText = "nicht eingerichtet: $($_.Exception.Message)"
    Write-Warning "Riegel im Infobereich $infobereichText"
}
$firewallText = 'unverändert'
try {
    $n = Richte-Firewall-Ein -NurFehlende
    if ($n -gt 0) { $firewallText = "$n Regeln ergänzt" }
} catch {
    $firewallText = "nicht ergänzt: $($_.Exception.Message)"
    Write-Warning "Firewall $firewallText"
}
try { Richte-App-Eintrag-Ein $buildNeu.version } catch { Write-Warning "Eintrag unter Einstellungen › Apps: $($_.Exception.Message)" }

Melde ''
Melde "Fertig: Riegel $($buildNeu.version) läuft."
Melde "  Oberfläche:  http://$(Web-Adresse) (nur auf diesem Rechner)"
Melde "  Infobereich: $infobereichText"
Melde "  Firewall:    $firewallText"
Melde "  Sicherung:   $ordner"
Melde '  Zurück zur vorigen Version: dieses Skript mit -Zurueck starten.'
Melde '  Entfernen:   Einstellungen › Apps › Riegel, oder dieses Skript mit -Entfernen.'
