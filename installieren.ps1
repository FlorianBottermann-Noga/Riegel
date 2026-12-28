# =====================================================================
#  Riegel mit einem Befehl installieren oder aktualisieren (Windows)
#
#    irm https://raw.githubusercontent.com/FlorianBottermann-Noga/Riegel/main/installieren.ps1 | iex
#
#  Holt die neueste Version von GitHub, vergleicht ihre SHA-256-Summe mit der Angabe von
#  GitHub und startet den Installer aus dem Paket. Ist Riegel schon installiert, sichert er den
#  bisherigen Stand und aktualisiert ihn. Alles Weitere steht in docs/installation.md.
#
#  Diese Datei bleibt reines ASCII ohne BOM, damit "irm | iex" sie in jeder PowerShell richtig
#  liest. Umlaute in Meldungen entstehen deshalb aus Zeichennummern.
# =====================================================================
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    $ue = [string][char]0xFC
    $adresse = 'https://raw.githubusercontent.com/FlorianBottermann-Noga/Riegel/main/installieren.ps1'
    # RIEGEL_QUELLE nutzt nur die automatische Pruefung.
    $quelle = if ($env:RIEGEL_QUELLE) { $env:RIEGEL_QUELLE } else { 'https://api.github.com/repos/FlorianBottermann-Noga/Riegel/releases/latest' }

    if ([Environment]::OSVersion.Platform -ne 'Win32NT') { throw "Dieser Befehl ist f${ue}r Windows. F${ue}r Linux steht einer in der Anleitung." }
    if (-not [Environment]::Is64BitOperatingSystem) { throw 'Riegel braucht ein Windows mit 64 Bit.' }
    # Windows PowerShell 5.1 bietet je nach Einstellung kein TLS 1.2 an; GitHub verlangt es.
    if ($PSVersionTable.PSVersion.Major -lt 6) { [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12 }

    # Ohne Administratorrechte: denselben Befehl in einem neuen Fenster mit Administratorrechten starten.
    # Es holt alles selbst, statt Dateien aus einem Ordner des Benutzers zu uebernehmen.
    $ich = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
    if (-not $ich.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        'Riegel braucht Administratorrechte. Bitte die Frage von Windows mit "Ja" beantworten; es geht in einem neuen Fenster weiter.'
        $befehl = "[Net.ServicePointManager]::SecurityProtocol='Tls12'; try { irm $adresse | iex } catch { Write-Host `$_ -ForegroundColor Red }; Read-Host 'Zum Beenden Enter' | Out-Null"
        try {
            Start-Process -FilePath 'powershell.exe' -Verb RunAs -ArgumentList '-NoProfile', '-ExecutionPolicy', 'Bypass', '-Command', "`"$befehl`""
        } catch {
            throw 'Ohne Administratorrechte geht es nicht. Es wurde nichts installiert.'
        }
        return
    }

    try {
        $version = Invoke-RestMethod -Uri $quelle -UseBasicParsing -Headers @{ 'User-Agent' = 'Riegel-Installer' }
    } catch {
        throw "GitHub ist nicht erreichbar oder nimmt gerade keine Anfragen an. Bitte sp$([char]0xE4)ter noch einmal versuchen. ($($_.Exception.Message))"
    }
    $datei = @($version.assets | Where-Object { $_.name -match '^Riegel-[0-9][0-9.]*-Windows\.zip$' }) | Select-Object -First 1
    if (-not $datei) { throw "Keine ver$([char]0xF6)ffentlichte Version f${ue}r Windows gefunden." }
    if ($datei.digest -notmatch '^sha256:[0-9a-f]{64}$') { throw "GitHub nennt keine Pr${ue}fsumme f${ue}r $($datei.name). Es wurde nichts installiert." }

    $ordner = Join-Path ([IO.Path]::GetTempPath()) ('riegel-' + [Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $ordner | Out-Null
    try {
        "Lade $($datei.name) ..."
        $zip = Join-Path $ordner 'paket.zip'
        Invoke-WebRequest -Uri $datei.browser_download_url -OutFile $zip -UseBasicParsing
        if ('sha256:' + (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLower() -ne $datei.digest) {
            throw "Die Pr${ue}fsumme stimmt nicht. Es wurde nichts installiert."
        }
        "Pr${ue}fsumme stimmt."
        $paket = Join-Path $ordner 'paket'
        Expand-Archive -LiteralPath $zip -DestinationPath $paket
        & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $paket 'riegel-installieren.ps1')
        if ($LASTEXITCODE -ne 0) { throw 'Der Installer hat einen Fehler gemeldet, siehe oben.' }
    } finally {
        Remove-Item -LiteralPath $ordner -Recurse -Force -ErrorAction SilentlyContinue
    }
}
