package main

import (
	"errors"
	"net/http"
	"strings"
)

// Windows-Rechner im Haushalt bekommen wie Linux-Rechner ein kurzes Skript statt eines Profils.
// Es stellt Edge, Chrome, Brave, Chromium und Firefox per Richtlinie in der Registry auf die
// geheime Adresse des Geräts um, gesperrt und ohne Ausweichen auf die normale Namensauflösung.
// Andere Programme bleiben unberührt. Zurücknehmen lässt es sich unter Einstellungen › Apps
// („Riegel für Browser“) oder mit dem Befehl, den das Skript anzeigt.

// dohWindowsName steht in der Liste der installierten Apps.
const dohWindowsName = "Riegel für Browser"

// dohWindowsEntfernen ist der Befehl zum Zurücknehmen in einer PowerShell als Administrator.
const dohWindowsEntfernen = `powershell -NoProfile -ExecutionPolicy Bypass -File "$env:ProgramFiles\Riegel Browser\entfernen.ps1"`

// dohWindowsAdresse ist die kurzlebige Adresse im Befehl, unter der der Rechner sein Skript lädt.
func dohWindowsAdresse(host string, port int, code string) string {
	return dohBasis(host, port) + dohWindowsPfad + code
}

// dohWindowsBefehl ist der Befehl zum Abtippen in einer PowerShell als Administrator. Windows
// PowerShell 5.1 spricht ohne die erste Anweisung nicht immer TLS 1.2.
func dohWindowsBefehl(adresse string) string {
	return "[Net.ServicePointManager]::SecurityProtocol='Tls12'; irm " + adresse + " | iex"
}

// dohWindowsSkript erzeugt das Einrichtungsskript für einen Windows-Rechner.
func dohWindowsSkript(host string, port int, g DoHGeraet) ([]byte, error) {
	adresse := dohAdresse(host, port, g)
	if !reSichereDoHAdresse.MatchString(adresse) {
		return nil, errors.New("unerwartete Adresse")
	}
	s := strings.ReplaceAll(dohWindowsVorlage, "@ADRESSE@", adresse)
	s = strings.ReplaceAll(s, "@ENTFERNEN_SKRIPT@", dohWindowsEntfernenVorlage)
	s = strings.ReplaceAll(s, "@NAME@", dohWindowsName)
	s = strings.ReplaceAll(s, "@ENTFERNEN@", dohWindowsEntfernen)
	return []byte(strings.ReplaceAll(s, "\n", "\r\n")), nil
}

func schreibeWindowsSkript(rw http.ResponseWriter, host string, port int, g DoHGeraet) error {
	skript, err := dohWindowsSkript(host, port, g)
	if err != nil {
		return err
	}
	rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
	rw.Header().Set("Cache-Control", "no-store")
	rw.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = rw.Write(skript)
	return nil
}

// dohWindowsVorlage läuft über „irm … | iex“ in Windows PowerShell 5.1 als Administrator. Alles
// steht in einem Skriptblock, damit „return“ das Fenster nicht schließt. RIEGEL_TEST_REG,
// RIEGEL_TEST_DATEN und RIEGEL_TEST_FRUEHER dienen nur den Tests: Dann schreibt das Skript unter
// diesen Registry-Pfad und Ordner, sieht im früheren Ordner nach und prüft weder
// Administratorrechte noch die Erreichbarkeit.
const dohWindowsVorlage = `# Riegel: Edge, Chrome, Brave und Firefox auf diesem Windows-Rechner über den Webfilter zu Hause leiten.
# Erzeugt von Riegel für genau ein Gerät. Das Skript enthält dessen geheime Adresse.
& {
$ErrorActionPreference = 'Stop'
$adresse = '@ADRESSE@'
$test = [bool]$env:RIEGEL_TEST_REG
$reg = if ($test) { $env:RIEGEL_TEST_REG } else { 'HKLM:' }
$daten = if ($test) { $env:RIEGEL_TEST_DATEN } else { Join-Path $env:ProgramFiles 'Riegel Browser' }
$frueher = if ($test) { $env:RIEGEL_TEST_FRUEHER } else { Join-Path $env:ProgramData 'Riegel\Browser' }
if (-not $test) {
	$ich = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
	if (-not $ich.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
		Write-Host 'Bitte PowerShell als Administrator öffnen und den Befehl dort eingeben.' -ForegroundColor Yellow
		return
	}
}

# Nur Administratoren und das System dürfen hier etwas ändern; das Zurücknehmen läuft mit ihren Rechten.
New-Item -ItemType Directory -Path $daten -Force | Out-Null
& icacls.exe $daten /setowner '*S-1-5-32-544' /T /C /Q | Out-Null
& icacls.exe $daten /inheritance:r /grant:r '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-545:(OI)(CI)RX' | Out-Null
if ($LASTEXITCODE -ne 0) { Write-Warning "Die Rechte für $daten ließen sich nicht setzen." }

# Riegel bis 5.1 legte seine Dateien unter ProgramData ab, wo jeder Benutzer Ordner anlegen kann.
# stand.json von dort gilt nur aus einem Ordner, den ein Administrator angelegt und abgesichert hat.
function Ist-Abgesichert([string]$pfad) {
	foreach ($p in $pfad, (Split-Path -Parent $pfad)) {
		if ((Get-Item -LiteralPath $p -Force).Attributes -band [IO.FileAttributes]::ReparsePoint) { return $false }
	}
	$acl = Get-Acl -LiteralPath $pfad
	$sicher = @('S-1-5-32-544', 'S-1-5-18', [Security.Principal.WindowsIdentity]::GetCurrent().User.Value)
	if ($sicher -notcontains $acl.GetOwner([Security.Principal.SecurityIdentifier]).Value) { return $false }
	if (-not $acl.AreAccessRulesProtected) { return $false }
	foreach ($r in $acl.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier])) {
		# Schreiben, Anhängen, Löschen, Rechte oder Besitz ändern, auch als allgemeines Recht
		if ($r.AccessControlType -eq 'Allow' -and $sicher -notcontains $r.IdentityReference.Value -and ([int64]$r.FileSystemRights -band 0x500D0156)) { return $false }
	}
	return $true
}

# Was vorher in der Registry stand, merkt sich stand.json beim ersten Lauf; das Zurücknehmen stellt es wieder her.
$standDatei = Join-Path $daten 'stand.json'
if ($frueher -and (Test-Path -LiteralPath $frueher)) {
	if (Ist-Abgesichert $frueher) {
		$alt = Join-Path $frueher 'stand.json'
		if ((Test-Path -LiteralPath $alt) -and -not (Test-Path -LiteralPath $standDatei)) { Copy-Item -LiteralPath $alt -Destination $standDatei }
		Remove-Item -LiteralPath $frueher -Recurse -Force
		$eltern = Split-Path -Parent $frueher
		if (-not (Get-ChildItem -LiteralPath $eltern -Force)) { Remove-Item -LiteralPath $eltern -Force }
	} else {
		Write-Warning "$frueher stammt nicht sicher von Riegel und bleibt unbenutzt."
	}
}
$stand = [pscustomobject]@{ Werte = @(); Schluessel = @() }
if (Test-Path -LiteralPath $standDatei) {
	$alt = Get-Content -LiteralPath $standDatei -Raw -Encoding UTF8 | ConvertFrom-Json
	$stand.Werte = @($alt.Werte | Where-Object { $_ })
	$stand.Schluessel = @($alt.Schluessel | Where-Object { $_ })
}

function Lege-Schluessel-An([string]$pfad) {
	$aktuell = $reg
	foreach ($teil in ($pfad -split '\\')) {
		$aktuell = "$aktuell\$teil"
		$relativ = $aktuell.Substring($reg.Length + 1)
		if (-not (Test-Path -LiteralPath $aktuell)) {
			New-Item -Path $aktuell -Force | Out-Null
			if ($stand.Schluessel -notcontains $relativ) { $stand.Schluessel = @($stand.Schluessel) + $relativ }
		}
	}
}

function Setze([string]$pfad, [string]$name, [string]$art, $wert) {
	Lege-Schluessel-An $pfad
	$schluessel = "$reg\$pfad"
	if (-not ($stand.Werte | Where-Object { $_.Pfad -eq $pfad -and $_.Name -eq $name })) {
		$vorher = Get-Item -LiteralPath $schluessel
		$eintrag = [pscustomobject]@{ Pfad = $pfad; Name = $name; War = $false; Art = ''; Wert = $null }
		if ($vorher.GetValueNames() -contains $name) {
			$eintrag.War = $true
			$eintrag.Art = $vorher.GetValueKind($name).ToString()
			$eintrag.Wert = $vorher.GetValue($name, $null, 'DoNotExpandEnvironmentNames')
		}
		$stand.Werte = @($stand.Werte) + $eintrag
	}
	New-ItemProperty -LiteralPath $schluessel -Name $name -PropertyType $art -Value $wert -Force | Out-Null
}

foreach ($pfad in 'SOFTWARE\Policies\Microsoft\Edge', 'SOFTWARE\Policies\Google\Chrome', 'SOFTWARE\Policies\BraveSoftware\Brave', 'SOFTWARE\Policies\Chromium') {
	Setze $pfad 'DnsOverHttpsMode' 'String' 'secure'
	Setze $pfad 'DnsOverHttpsTemplates' 'String' $adresse
}
$firefox = 'SOFTWARE\Policies\Mozilla\Firefox\DNSOverHTTPS'
Setze $firefox 'Enabled' 'DWord' 1
Setze $firefox 'ProviderURL' 'String' $adresse
Setze $firefox 'Locked' 'DWord' 1
Setze $firefox 'Fallback' 'DWord' 0

$utf8 = New-Object Text.UTF8Encoding $true
[IO.File]::WriteAllText($standDatei, ($stand | ConvertTo-Json -Depth 5), $utf8)
$entfernen = Join-Path $daten 'entfernen.ps1'
[IO.File]::WriteAllText($entfernen, @'
@ENTFERNEN_SKRIPT@
'@, $utf8)

# Eintrag unter Einstellungen › Apps, damit sich die Einrichtung ohne Befehl zurücknehmen lässt.
$app = "$reg\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\RiegelBrowser"
New-Item -Path $app -Force | Out-Null
New-ItemProperty -LiteralPath $app -Name DisplayName -PropertyType String -Value '@NAME@' -Force | Out-Null
New-ItemProperty -LiteralPath $app -Name Publisher -PropertyType String -Value 'Riegel' -Force | Out-Null
New-ItemProperty -LiteralPath $app -Name UninstallString -PropertyType String -Value ('powershell.exe -NoProfile -ExecutionPolicy Bypass -File "' + $entfernen + '"') -Force | Out-Null
New-ItemProperty -LiteralPath $app -Name NoModify -PropertyType DWord -Value 1 -Force | Out-Null
New-ItemProperty -LiteralPath $app -Name NoRepair -PropertyType DWord -Value 1 -Force | Out-Null

$erreichbar = ''
if (-not $test) {
	try {
		Invoke-WebRequest -UseBasicParsing -TimeoutSec 15 -Uri ($adresse + '?dns=AAABAAABAAAAAAAAA3d3dwdleGFtcGxlA2NvbQAAAQAB') | Out-Null
		$erreichbar = 'ja'
	} catch {
		$erreichbar = 'nein'
	}
}

Write-Host ''
Write-Host 'Riegel: Edge, Chrome, Brave und Firefox fragen Namen jetzt bei Riegel zu Hause nach, auch unterwegs.'
Write-Host 'Bitte die Browser einmal ganz schließen und wieder öffnen.'
if ($erreichbar -eq 'ja') {
	Write-Host 'Prüfung: Riegel ist von diesem Rechner aus erreichbar.'
} elseif ($erreichbar -eq 'nein') {
	Write-Host 'Achtung: Riegel ist von diesem Rechner aus gerade nicht erreichbar. Solange laden diese Browser keine Seiten.' -ForegroundColor Yellow
}
Write-Host 'Zurücknehmen: Einstellungen › Apps › „@NAME@“ deinstallieren, oder als Administrator:'
Write-Host '  @ENTFERNEN@'
}
`

// dohWindowsEntfernenVorlage wird als entfernen.ps1 (UTF-8 mit BOM) abgelegt. Es fordert bei
// Bedarf selbst Administratorrechte an, etwa wenn Windows es über Einstellungen › Apps startet.
const dohWindowsEntfernenVorlage = `# Riegel: nimmt die Einstellungen für Edge, Chrome, Brave und Firefox zurück, die die Einrichtung geschrieben hat.
$ErrorActionPreference = 'Stop'
$test = [bool]$env:RIEGEL_TEST_REG
$reg = if ($test) { $env:RIEGEL_TEST_REG } else { 'HKLM:' }
$daten = $PSScriptRoot
if (-not $test) {
	$ich = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
	if (-not $ich.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
		Start-Process powershell.exe -Verb RunAs -ArgumentList '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', ('"' + $PSCommandPath + '"')
		return
	}
}
$standDatei = Join-Path $daten 'stand.json'
if (Test-Path -LiteralPath $standDatei) {
	$stand = Get-Content -LiteralPath $standDatei -Raw -Encoding UTF8 | ConvertFrom-Json
	foreach ($w in @($stand.Werte | Where-Object { $_ })) {
		$schluessel = "$reg\$($w.Pfad)"
		if (-not (Test-Path -LiteralPath $schluessel)) { continue }
		if ($w.War) {
			$wert = $w.Wert
			switch ($w.Art) {
				'Binary' { $wert = [byte[]]@($w.Wert) }
				'MultiString' { $wert = [string[]]@($w.Wert) }
			}
			New-ItemProperty -LiteralPath $schluessel -Name $w.Name -PropertyType $w.Art -Value $wert -Force | Out-Null
		} else {
			Remove-ItemProperty -LiteralPath $schluessel -Name $w.Name -ErrorAction SilentlyContinue
		}
	}
	# Schlüssel, die erst die Einrichtung angelegt hat, verschwinden wieder, sofern sie leer sind.
	foreach ($relativ in (@($stand.Schluessel | Where-Object { $_ }) | Sort-Object { $_.Length } -Descending)) {
		$schluessel = "$reg\$relativ"
		if (-not (Test-Path -LiteralPath $schluessel)) { continue }
		$k = Get-Item -LiteralPath $schluessel
		if ($k.ValueCount -eq 0 -and $k.SubKeyCount -eq 0) { Remove-Item -LiteralPath $schluessel -Force }
	}
}
$app = "$reg\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\RiegelBrowser"
if (Test-Path -LiteralPath $app) { Remove-Item -LiteralPath $app -Recurse -Force }
Remove-Item -LiteralPath $daten -Recurse -Force
Write-Host 'Riegel: Die Browser fragen wieder ohne Riegel nach. Bitte die Browser neu starten.'`
