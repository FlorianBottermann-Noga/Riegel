# Riegel installieren, aktualisieren und entfernen

Riegel läuft auf einem Rechner, der zu Hause immer an ist. Von dort steuerst du die Sperren für alle Geräte der Familie. Für Windows und Linux gibt es je einen Installer. Er richtet Riegel neu ein, bringt eine vorhandene Installation auf einen neueren Stand und nimmt Riegel auf Wunsch wieder vom Rechner.

Die übrigen Geräte bekommen keinen Installer. iPhone und iPad, Android-Geräte, Windows-PCs, Linux-Laptops und Chromebooks richtest du in Riegel unter **Geräte** ein, siehe [iPhone und iPad](iphone-und-ipad.md), [Android](android.md), [Windows-PC](windows-pc.md), [Linux-Laptop](linux-laptop.md) und [Chromebook](chromebook.md).

## Mit einem Befehl

Der Befehl lädt die neueste Version von GitHub, vergleicht ihre Prüfsumme (SHA-256) mit der Angabe von GitHub und startet den Installer. **Für ein Update** genügt ab Version 5.5.0 ein Klick, siehe [In Riegel aktualisieren](#in-riegel-aktualisieren). Derselbe Befehl geht auch. Beides sichert vorher den bisherigen Stand.

**Windows**, in einer PowerShell als Administrator (Rechtsklick auf **Start** › **Terminal (Administrator)**):

```powershell
irm https://raw.githubusercontent.com/FlorianBottermann-Noga/Riegel/main/installieren.ps1 | iex
```

**Linux** mit systemd, im Terminal:

```sh
curl -fsSL https://raw.githubusercontent.com/FlorianBottermann-Noga/Riegel/main/installieren.sh | sudo sh
```

Ein Konto bei GitHub brauchst du dafür nicht. Stimmt die Prüfsumme nicht oder ist GitHub nicht erreichbar, ändert der Befehl nichts. Wer vorher lesen will, was er tut: Die beiden Skripte [installieren.ps1](https://github.com/FlorianBottermann-Noga/Riegel/blob/main/installieren.ps1) und [installieren.sh](https://github.com/FlorianBottermann-Noga/Riegel/blob/main/installieren.sh) sind kurz.

## In Riegel aktualisieren

**Einstellungen › Aktualisieren › Jetzt aktualisieren.** Riegel fragt GitHub nach der neuesten Version und fragt dich, bevor es sie installiert. Es dauert ein bis zwei Minuten. So lange laden eingerichtete Geräte keine Seiten.

- Riegel lädt dasselbe Paket wie der Befehl und vergleicht seine Prüfsumme mit der Angabe von GitHub. Stimmt sie nicht, ändert sich nichts.
- Startet die neue Version nicht, stellt der Installer die bisherige wieder her. Riegel zeigt dann den Fehler. Einzelheiten stehen in `protokoll.txt` im Ordner `Aktualisierung` neben den Daten, lesbar nur für Administratoren.
- Von selbst sucht Riegel nie nach Updates.
- Das geht unter Windows und Linux mit Intel oder AMD, wenn Riegel mit dem Installer eingerichtet ist.

## Pakete zum Herunterladen

Die fertigen Pakete liegen auf GitHub unter [**Releases**](https://github.com/FlorianBottermann-Noga/Riegel/releases/latest):

- **Windows:** `Riegel-<Version>-Windows.zip`
- **Linux mit Intel oder AMD:** `Riegel-<Version>-Linux.tar.gz`

Die Prüfsumme (SHA-256) jeder Datei steht auf der Release-Seite neben ihr. Jedes Paket nennt in `BUILD-INFO.json` seinen vollständigen Quellcommit. Ein Release entsteht nur von Hand über den Ablauf „Riegel veröffentlichen“. Er übernimmt genau diese beiden Dateien aus einem vollständig grünen Lauf von Riegel CI.

Die Pakete sind nicht code-signiert, siehe [Entscheidungen](entscheidungen.md#keine-code-signatur). Wie die Installation trotzdem ohne Warnfenster gelingt, steht unten.

Pakete für Raspberry Pi, macOS und Windows auf ARM sowie die Browser-Erweiterung gibt es nicht als Release, nur als Ergebnis von Riegel CI: GitHub › Actions › Riegel CI › Lauf › „Artifacts“ › `riegel-pakete-…`, 30 Tage lang und nur mit einem Konto bei GitHub.

## Windows

### Installieren oder aktualisieren

Am einfachsten [mit einem Befehl](#mit-einem-befehl). Das geht ohne Warnfenster.

**Aus dem heruntergeladenen Paket:** die ZIP-Datei zuerst freigeben (Rechtsklick › Eigenschaften › „Zulassen“ › OK), dann in einen neuen, leeren Ordner entpacken. Dort auf **`Riegel installieren.cmd`** doppelklicken und die Frage nach Administratorrechten mit „Ja“ beantworten. Ein Fenster zeigt den Fortschritt und wartet am Ende auf Enter. Ohne Freigabe fragt Windows vorher einmal, ob die Datei starten darf.

Die Prüfsumme zeigt in der PowerShell `Get-FileHash "$HOME\Downloads\Riegel-*-Windows.zip"`.

Der Installer entfernt die Download-Markierung von allem, was er installiert. Riegel startet danach ohne Rückfrage.

**Auf einem neuen Rechner** richtet der Installer ein:

- das Programm unter `%ProgramFiles%\SlowAutomatics Infrastructure`
- die Daten unter `%ProgramData%\SlowAutomatics Infrastructure`, nur für SYSTEM, Administratoren und den Webfilter lesbar
- die Dienste `SAInfraCore` (Webfilter und Oberfläche, eigenes Dienstkonto) und `SAInfraAgent` (leitet gesperrte Namen dieses Rechners über eine Namensauflösungsregel an den Webfilter)
- Firewall-Regeln für den Zugang deiner Geräte (TCP 8853; dorthin leitet der Router auch Port 853 für Android) und für das Heimnetz (Port 53, nur aus dem eigenen Netz)
- Riegel im Infobereich mit Startmenü-Eintrag, siehe [Riegel im Infobereich](infobereich.md)
- einen Eintrag „Riegel“ unter **Einstellungen › Apps**

Der Ordnername ist der frühere Projektname, siehe [Entscheidungen](entscheidungen.md#technische-namen).

Danach öffnet sich Riegel. Beim ersten Öffnen legst du das Adminpasswort fest.

**Ist Riegel schon installiert**, bringt der Installer es auf den Stand des Pakets. Vorher hält er die Dienste an und sichert Programm, Daten und Einstellungen. Startet das neue Riegel nicht innerhalb von zwei Minuten, stellt er den vorigen Stand selbst wieder her. Während der ein bis zwei Minuten beantwortet Riegel keine Namensanfragen, auch nicht für das Heimnetz und die Geräte unterwegs.

Ist genau dieser Stand schon installiert, ändert der Installer nichts.

### Zurück zur vorigen Version

In einer PowerShell als Administrator:

```powershell
powershell -ExecutionPolicy Bypass -File "$env:ProgramFiles\SlowAutomatics Infrastructure\riegel-installieren.ps1" -Zurueck
```

Das Skript stellt den Stand aus der letzten Sicherung wieder her. Vorher fragt es nach. Änderungen seit der Aktualisierung gehen dabei verloren.

### Entfernen

Unter **Einstellungen › Apps › Riegel › Deinstallieren**. Alternativ:

```powershell
powershell -ExecutionPolicy Bypass -File "$env:ProgramFiles\SlowAutomatics Infrastructure\riegel-installieren.ps1" -Entfernen
```

Das Skript fragt nach. Dann entfernt es die Dienste, die Namensauflösungsregeln, den Abschnitt von Riegel in der Hosts-Datei, die Firewall-Regeln, Riegel im Infobereich, den Programmordner und den Eintrag unter Apps.

- **Die Daten bleiben:** Sperrliste, Konto, Geräte, Zertifikat und Sicherungen. Eine neue Installation übernimmt sie, und die Geräte müssen nicht neu eingerichtet werden.
- **Auch die Daten löschen:** zusätzlich `-DatenLoeschen` angeben.

### Sicherung

- **Ort:** `%ProgramData%\SlowAutomatics Infrastructure\Altbestand\Riegel-Aktualisierung-<Datum>-<Uhrzeit>`.
- **Inhalt:** das vorige Programm samt `Riegel.exe`, die Datenordner `Core` und `Agent`, eine Kopie des Skripts und `zustand.json` mit den Einstellungen der Dienste.
- **Zugriff:** nur SYSTEM und Administratoren. Die Sicherung enthält Schlüssel.
- **Löschen:** erst, wenn das neue Riegel eine Weile zuverlässig läuft.

## Linux

Riegel braucht systemd. Geprüft ist Ubuntu 24.04. Andere Verteilungen mit systemd sollten gehen, sind aber nicht geprüft.

### Installieren oder aktualisieren

Am einfachsten [mit einem Befehl](#mit-einem-befehl).

**Aus dem heruntergeladenen Paket:** `Riegel-…-Linux.tar.gz` laden, in einem neuen, leeren Ordner entpacken und dort den Installer starten:

```sh
mkdir riegel && cd riegel
tar xzf ~/Downloads/Riegel-*-Linux.tar.gz
sudo ./riegel-installieren.sh
```

`sha256sum ~/Downloads/Riegel-*-Linux.tar.gz` zeigt vorher die Prüfsumme. Sie muss mit dem Wert neben der Datei auf GitHub übereinstimmen.

**Auf einem neuen Rechner** richtet der Installer ein:

- das Programm unter `/opt/sainfra`
- die Daten unter `/var/lib/sainfra`, die des Webfilters nur für das eigene Konto `sainfra` lesbar
- die Systemdienste `sainfra-core` (Webfilter und Oberfläche, unter dem Konto `sainfra`, ohne Administratorrechte) und `sainfra-agent` (trägt gesperrte Namen für diesen Rechner in `/etc/hosts` ein)
- die Freigabe von TCP 8853 für deine Geräte, wenn ufw oder firewalld aktiv ist
- einen Eintrag „Riegel“ im Anwendungsmenü, der `http://127.0.0.1:8053` öffnet

Beim ersten Öffnen legst du das Adminpasswort fest.

**Ist Riegel schon installiert**, sichert das Skript Programm und Daten unter `/var/lib/sainfra/Altbestand/Riegel-Aktualisierung-<Datum>-<Uhrzeit>` und bringt Riegel auf den Stand des Pakets. Startet das neue Riegel nicht innerhalb von zwei Minuten, stellt es den vorigen Stand selbst wieder her.

**Zurück zur vorigen Version:** `sudo /opt/sainfra/riegel-installieren.sh --zurueck`

### Entfernen

```sh
sudo /opt/sainfra/riegel-installieren.sh --entfernen
```

Das Skript fragt nach. Dann entfernt es die Dienste, den Abschnitt in `/etc/hosts`, die Freigabe in der Firewall, den Eintrag im Anwendungsmenü und `/opt/sainfra`. Die Daten bleiben. Mit `--daten-loeschen` löscht es auch sie und das Konto `sainfra`.

### Dieser Rechner selbst

Gesperrte Namen stehen in `/etc/hosts`. Das deckt genau die gesperrten Namen ab, nicht ihre Unterseiten wie `m.beispiel.de`. Sollen auch die Browser dieses Rechners voll gefiltert werden, richtest du ihn in Riegel zusätzlich als Linux-Laptop ein, siehe [Linux-Laptop](linux-laptop.md).

## Umzug und Neuinstallation des Rechners

So kommen alle Daten von Riegel auf einen neuen oder frisch formatierten Rechner: Sperrliste, Passwort, Einrichtungsschlüssel, Geräte, Einstellungen und Verlauf. Das geht auch **von Windows nach Linux und zurück**. Deine Geräte richtest du danach nicht neu ein.

Auf beiden Rechnern brauchst du Riegel ab Version 5.4.0. Ist der alte Rechner auf einem älteren Stand, [aktualisiere ihn zuerst](#mit-einem-befehl).

### 1. Sicherung herunterladen

Am alten Rechner in Riegel **Einstellungen › Sicherung und Umzug** öffnen, dein Passwort eingeben und **Herunterladen** wählen. Du bekommst eine Datei `Riegel-Sicherung-<Datum>.riegel`. Leg sie dorthin, wo du sie auf dem neuen Rechner wiederfindest, etwa auf einen USB-Stick oder in deinen Cloudspeicher. **Auf dem Rechner, den du formatierst, geht sie verloren.**

- **Verschlüsselt:** Die Datei lässt sich nur mit dem Passwort öffnen, das beim Herunterladen galt. Vergisst du es, ist sie wertlos. Wähle ein starkes Passwort, wenn du sie außer Haus aufbewahrst: Sie enthält Schlüssel, Zugänge und den Verlauf.
- **Nur bis jetzt:** Was du danach in Riegel änderst, steht nicht darin.
- **Nur Riegel:** Alles andere auf dem Rechner sicherst du selbst.
- **Bleibt der alte Rechner in Betrieb,** entferne Riegel dort nach dem Umzug.

### 2. Solange Riegel aus ist

Deine Geräte fragen bei Riegel nach und laden so lange keine Seiten. Danach geht es von selbst weiter. Brauchst du ein Gerät zwischendurch:

| Gerät | Vorübergehend ohne Riegel |
| --- | --- |
| iPhone, iPad | Einstellungen › Allgemein › VPN und Geräteverwaltung › DNS › **Automatisch** |
| Android | „Privates DNS“ auf **Automatisch** |
| Chromebook | **Sicheres DNS verwenden** ausschalten |
| Linux-Laptop, Windows-PC | Browser zurücknehmen, siehe [Linux-Laptop](linux-laptop.md) und [Windows-PC](windows-pc.md); danach neu einrichten |

Bei iPhone, iPad, Android und Chromebook stellst du es nach dem Umzug wieder zurück. Ein Gerät in Riegel zu entfernen ist dafür nicht nötig.

### 3. Riegel installieren und die Datei hochladen

Riegel auf dem neuen Rechner [installieren](#mit-einem-befehl). Beim ersten Öffnen zeigt es einen neuen Einrichtungsschlüssel. Den brauchst du nicht: Wähle darunter **„Von einem anderen Rechner? Sicherung übernehmen“**, dann die Datei und gib ihr Passwort ein.

Riegel prüft die Datei, startet neu und läuft mit deinen Daten. Es gelten wieder das Passwort und der Einrichtungsschlüssel vom alten Rechner. Ist die Datei beschädigt oder stammt sie aus einer neueren Version, ändert sich nichts.

Ist Riegel auf dem Rechner schon eingerichtet, geht es unter **Einstellungen › Sicherung und Umzug**. Das ersetzt alle Daten dort und braucht den Einrichtungsschlüssel dieses Rechners, denn eine ältere Sicherung könnte erweiterte Sperren aufheben.

### 4. Router prüfen

- **Portfreigaben:** Außen 443 und, für Android, außen 853 müssen weiter auf Port 8853 dieses Rechners zeigen. Nach einer Neuinstallation kann ihn der Router als neues Gerät führen. Dann in beiden Freigaben das neue Gerät auswählen.
- **Heimnetz:** Nutzt du Riegel als DNS für das Heimnetz und hat der Rechner eine neue Adresse, trägst du sie unter **Geräte › Heimnetz** neu ein. Unter Linux gibt der Installer nur TCP 8853 frei; Port 53 gibst du bei aktiver Firewall selbst frei.

### Mit Befehlen und USB-Stick

Der Installer kann dasselbe ohne die Oberfläche, etwa wenn der Verlauf für eine Datei zu groß ist. Diese Sicherung ist **nicht verschlüsselt**. Das geht ab Version 5.2.0.

**Sichern.** Stick einstecken und am alten Rechner eingeben, hier mit dem Laufwerk `E:`:

**Windows**, in einer PowerShell als Administrator:

```powershell
powershell -ExecutionPolicy Bypass -File "$env:ProgramFiles\SlowAutomatics Infrastructure\riegel-installieren.ps1" -Sichern E:\
```

**Linux.** Den Ordner des Sticks kannst du aus der Dateiverwaltung ins Terminal ziehen, statt ihn zu tippen:

```sh
sudo /opt/sainfra/riegel-installieren.sh --sichern /media/NAME/STICK
```

Riegel hält kurz an, kopiert die Daten in den Ordner `Riegel-Sicherung-<Datum>-<Uhrzeit>`, prüft jede Datei und läuft weiter. Am Ende muss **„Fertig: … Dateien gesichert und geprüft.“** stehen.

- **Vertraulich:** Die Sicherung enthält Schlüssel, Zugänge und den Verlauf. Gib den Stick nicht aus der Hand, und lösche die Sicherung, wenn der neue Rechner eine Weile zuverlässig läuft.
- **Nur Riegel:** Alles andere auf dem Rechner sicherst du selbst.
- **Bleibt der alte Rechner in Betrieb,** entferne Riegel dort nach dem Umzug.

**Übernehmen.** Riegel auf dem neuen Rechner [installieren](#mit-einem-befehl). Das Adminpasswort musst du dabei nicht festlegen. Dann den Stick einstecken:

**Windows**, in einer PowerShell als Administrator:

```powershell
powershell -ExecutionPolicy Bypass -File "$env:ProgramFiles\SlowAutomatics Infrastructure\riegel-installieren.ps1" -Uebernehmen E:\
```

**Linux:**

```sh
sudo /opt/sainfra/riegel-installieren.sh --uebernehmen /media/NAME/STICK
```

Der Installer nimmt die neueste vollständige Sicherung auf dem Stick, prüft sie und fragt nach. Ist sie beschädigt oder stammt sie aus einer neueren Version, ändert er nichts. Startet Riegel mit ihr nicht, stellt er die bisherigen Daten des Rechners wieder her. Diese liegen danach unter `Altbestand` im Datenordner, im Ordner `Vor-Uebernahme-<Datum>-<Uhrzeit>`.

## Was geprüft ist

- **In der CI, Windows und Linux (Ubuntu 24.04 mit aktiver ufw):**
  - Neuinstallation, automatischer Rückweg nach einem Fehler, Aktualisierung, wiederholter Aufruf und der Weg zurück
  - Entfernen mit bleibenden Daten und eine Neuinstallation auf diesen Daten
  - Sichern auf einen USB-Stick, Entfernen samt Daten, Neuinstallation auf dem leeren Rechner und Übernehmen vom Stick
  - die Sicherung als Datei herunterladen, Entfernen samt Daten, Neuinstallation und Hochladen auf dem leeren Rechner
  - eine beschädigte Sicherung wird abgelehnt, und wenn Riegel mit ihr nicht startet, kommen die bisherigen Daten zurück
  - die Installation mit einem Befehl: Eine falsche oder fehlende Prüfsumme bricht ab, ein zweiter Aufruf ändert nichts
  - Aktualisieren über die Oberfläche: Eine falsche Prüfsumme und ein scheiternder Installer lassen die bisherige Version laufen und melden den Fehler
  - unter Windows außerdem, dass die installierten Dateien keine Download-Markierung mehr tragen
- **In der CI, Umzug über Kreuz:** Ein Linux-Rechner übernimmt die Sicherung vom Windows-Rechner und umgekehrt, als Datei und vom Stick. Danach stimmen Passwort, Sperren, Gerät, Verlauf und Google-Zugang.
- **Auf einem echten Rechner:** mehrere Aktualisierungen und das Sichern auf einen USB-Stick unter Windows 11.
- **Noch nicht geprüft:** das Aktualisieren über die Oberfläche auf einem echten Rechner und ob das Symbol im Infobereich danach von selbst wiederkommt, der Umzug mit der Datei auf echten Rechnern mit echten Geräten, Neuinstallation, Übernehmen und Entfernen auf einem echten Windows-Rechner, der Doppelklick auf `Riegel installieren.cmd`, die Nachfrage nach Administratorrechten beim Befehl, die Deinstallation über Einstellungen › Apps und jede Installation auf einem echten Linux-Rechner.
