# Weitere Windows-PCs filtern

So gelten die Sperren von Riegel auch in den Browsern weiterer Windows-PCs im Haushalt, zu Hause und unterwegs. Auf dem PC läuft dafür kein Riegel und kein eigenes Programm. Gesteuert wird alles vom Rechner zu Hause.

## Wie es funktioniert

- Der PC nutzt denselben Zugang wie [iPhone und iPad](iphone-und-ipad.md) und der [Linux-Laptop](linux-laptop.md): DNS über HTTPS über den DuckDNS-Namen, im Router außen TCP-Port 443.
- Ein Befehl schreibt verbindliche Richtlinien in die Registry, mit der geheimen Adresse dieses PCs:
  - **Edge, Chrome, Brave, Chromium:** `DnsOverHttpsMode = secure` und `DnsOverHttpsTemplates`.
  - **Firefox:** `DNSOverHTTPS` mit `Locked` und ohne Ausweichen (`Fallback = 0`).
- Die Einstellung ist im Browser gesperrt. Ändern kann sie nur ein Administrator des PCs.
- Andere Programme auf dem PC nutzen weiter die normale Namensauflösung.

## Was du brauchst

- Den eingeschalteten Zugang unter **Geräte › Zugang von unterwegs**, wie in [iPhone und iPad filtern](iphone-und-ipad.md) beschrieben.
- Am PC ein Konto mit Administratorrechten, Windows 10 oder 11.

## Einrichten

1. In Riegel unter **Geräte › Gerät hinzufügen** als Art **Windows-PC** wählen, einen Namen eingeben und **Hinzufügen** drücken. Riegel öffnet danach die Seite des Geräts.
2. Riegel zeigt einen Befehl, zum Beispiel:

   ```powershell
   [Net.ServicePointManager]::SecurityProtocol='Tls12'; irm https://<name>.duckdns.org/windows/<code> | iex
   ```

   - Der Code hat zehn Zeichen und gilt 15 Minuten, nach dem ersten Laden nur noch zwei Minuten, nur für dieses Gerät. **Befehl zeigen** auf der Seite des Geräts zeigt einen neuen an.
   - Der erste Teil sorgt dafür, dass Windows PowerShell 5.1 eine sichere Verbindung (TLS 1.2) aufbaut.
3. Am PC mit der rechten Maustaste auf **Start** klicken und **Terminal (Administrator)** wählen, unter Windows 10 **Windows PowerShell (Administrator)**. Den Befehl eingeben.
4. Das Fenster meldet am Ende:
   - „Edge, Chrome, Brave und Firefox fragen Namen jetzt bei Riegel zu Hause nach, auch unterwegs.“
   - „Prüfung: Riegel ist von diesem Rechner aus erreichbar.“
5. Die Browser einmal ganz schließen und wieder öffnen.
6. In Riegel die Seite des Geräts öffnen. Dort steht „Einrichtung: Geladen …“ und nach der Prüfung „Zuletzt: …, zu Hause“.

## Prüfen

- **Edge:** `edge://policy` zeigt `DnsOverHttpsMode` und `DnsOverHttpsTemplates` mit Status „OK“.
- **Chrome:** `chrome://policy` ebenso. Chrome und Edge zeigen dann „Wird von Ihrer Organisation verwaltet“. Das ist bei Richtlinien so und hier gewollt.
- **Firefox:** `about:policies` zeigt `DNSOverHTTPS` als aktiv.
- Eine gesperrte Seite öffnen. Der Browser findet sie nicht. In Riegel steigt beim Gerät die Zahl der Anfragen.

## Was der Befehl schreibt

| Ort | Für |
| --- | --- |
| `HKLM\SOFTWARE\Policies\Microsoft\Edge` | Microsoft Edge |
| `HKLM\SOFTWARE\Policies\Google\Chrome` | Google Chrome |
| `HKLM\SOFTWARE\Policies\BraveSoftware\Brave` | Brave |
| `HKLM\SOFTWARE\Policies\Chromium` | Chromium |
| `HKLM\SOFTWARE\Policies\Mozilla\Firefox\DNSOverHTTPS` | Firefox |
| `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\RiegelBrowser` | Eintrag „Riegel für Browser“ unter Einstellungen › Apps |
| `C:\Program Files\Riegel Browser\` | `entfernen.ps1` und `stand.json` mit den vorher vorhandenen Werten; ändern dürfen hier nur Administratoren |

Die Richtlinien für Chrome, Brave und Chromium schreibt der Befehl auch, wenn der Browser noch fehlt. Ein später installierter Browser ist dann gleich eingerichtet. Andere Richtlinien in diesen Zweigen bleiben unberührt. Den Befehl erneut auszuführen schadet nicht.

Riegel bis 5.1 legte die beiden Dateien unter `C:\ProgramData\Riegel\Browser\` ab. Dort darf jeder Benutzer Ordner anlegen. Der Befehl übernimmt `stand.json` von dort nur, wenn ein Administrator den Ordner angelegt hat und nur Administratoren ihn ändern dürfen, und löscht ihn danach.

## Zurücknehmen

Am PC unter **Einstellungen › Apps › Installierte Apps** bei **Riegel für Browser** auf **Deinstallieren** klicken und die Rückfrage von Windows bestätigen. Oder in einer PowerShell als Administrator:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File "$env:ProgramFiles\Riegel Browser\entfernen.ps1"
```

Das stellt die Werte wieder her, die vorher dort standen, und entfernt den Rest. Danach die Browser neu starten. Erst dann das Gerät in Riegel entfernen. Andersherum laden die Browser bis zum Zurücknehmen keine Seiten mehr.

## Wenn die Browser nichts mehr laden

Die Browser weichen absichtlich nicht auf die normale Namensauflösung aus. Ist der Rechner zu Hause aus oder nicht erreichbar, laden sie keine Seiten. Andere Programme laufen weiter. Ist Riegel wieder erreichbar, geht es von selbst weiter. Sonst wie oben zurücknehmen.

## Grenzen

- **Nur diese Browser:** Edge, Chrome, Brave, Chromium und Firefox. Andere Browser und Programme nehmen den normalen Weg.
- **Ohne Administratorrechte installierbare Browser umgehen die Sperre**, wenn sie die Richtlinien nicht lesen, etwa portable Browser.
- **Administratorrechte:** Wer Administrator ist, kann die Einrichtung zurücknehmen. Für Kinder gehört der PC deshalb in ein Standardkonto.
- **Keine vollständige Sperre:** DNS-Sperren sind keine vollständigen Zugangssperren. VPN, Proxys, Caches und feste IP-Adressen umgehen sie.
- **Geheime Adresse lesbar:** Die Richtlinien sind für alle Konten des PCs lesbar. Die geheime Adresse des PCs steht darin.
- **Befehl:** Wer den Befehl innerhalb von 15 Minuten abschreibt und ausführt, richtet seinen Rechner mit der Adresse dieses PCs ein. Den Befehl also nur zeigen, wenn niemand Fremdes zusieht.

## Noch nicht geprüft

Die Go-Tests laden das Skript unter Windows wie am echten PC mit `irm … | iex` und schreiben in einen Testzweig der Registry: Einrichten, Wiederholen, Zurücknehmen und Wiederherstellen vorhandener Werte. Auf einem echten PC ist noch nicht geprüft:

- jeder Browser einzeln,
- die Deinstallation über Einstellungen › Apps,
- das Verhalten, wenn der Rechner zu Hause aus ist.
