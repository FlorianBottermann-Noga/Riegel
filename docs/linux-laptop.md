# Linux-Laptop filtern

So gelten die Sperren von Riegel auch in den Browsern eines Linux-Laptops, zu Hause und unterwegs. Auf dem Laptop läuft dafür kein Riegel und kein eigenes Programm.

## Wie es funktioniert

- Der Laptop nutzt denselben Zugang wie [iPhone und iPad](iphone-und-ipad.md): DNS über HTTPS über den DuckDNS-Namen, im Router außen TCP-Port 443.
- Ein Befehl richtet Firefox und die Chromium-Browser so ein, dass sie Namen nur noch bei Riegel nachfragen. Dazu schreibt er verbindliche Richtlinien (Enterprise Policies) mit der geheimen Adresse dieses Laptops.
  - **Firefox:** `DNSOverHTTPS` mit `Locked` und ohne Ausweichen (`Fallback: false`).
  - **Chrome, Chromium, Brave, Edge:** `DnsOverHttpsMode: secure` und `DnsOverHttpsTemplates`.
- Die Einstellung ist im Browser gesperrt. Ändern kann sie nur, wer das Administratorpasswort des Laptops kennt.
- Andere Programme auf dem Laptop nutzen weiter die normale Namensauflösung.

## Was du brauchst

- Den eingeschalteten Zugang unter **Geräte › Zugang von unterwegs**, wie in [iPhone und iPad filtern](iphone-und-ipad.md) beschrieben: DuckDNS-Name, Zertifikat, Port-Umleitung im Router und Firewall.
- Am Laptop ein Konto, das `sudo` nutzen darf, und `curl` oder `wget`.
- `python3` nur dann, wenn es für Firefox schon eine `policies.json` unter `/etc/firefox/policies` gibt. Riegel ergänzt sie dann.

## Einrichten

1. In Riegel unter **Geräte › Gerät hinzufügen** als Art **Linux-Laptop** wählen, einen Namen eingeben und **Hinzufügen** drücken. Riegel öffnet danach die Seite des Geräts.
2. Riegel zeigt einen Befehl, zum Beispiel:

   ```sh
   curl -fsSL https://<name>.duckdns.org/linux/<code> | sudo sh
   ```

   - Der Code hat zehn Zeichen und gilt 15 Minuten, nach dem ersten Laden nur noch zwei Minuten, nur für dieses Gerät. **Befehl zeigen** auf der Seite des Geräts zeigt einen neuen an; der vorige gilt dann nicht mehr.
   - **Befehl kopieren** legt ihn in die Zwischenablage. Du kannst ihn auch am Laptop abtippen.
   - Fehlt `curl`, zeigt Riegel denselben Befehl mit `wget`.
3. Am Laptop ein Terminal öffnen, den Befehl eingeben und das Passwort des Laptops eingeben.
   - Manche Terminals hängen beim Einfügen ein `~` an, die Zeile endet dann auf `sudo sh~`. Das `~` vor Enter mit der Rücktaste löschen. Sonst meldet `sudo` „sh~: Befehl nicht gefunden“, und es passiert nichts.
4. Das Terminal meldet am Ende:
   - „Firefox und Chrome fragen Namen jetzt bei Riegel zu Hause nach, auch unterwegs.“
   - „Prüfung: Riegel ist von diesem Rechner aus erreichbar.“ Dafür stellt der Befehl selbst eine Anfrage an Riegel.
5. Firefox und Chrome einmal ganz schließen und wieder öffnen.
6. In Riegel die Seite des Geräts öffnen. Dort steht „Einrichtung: Geladen …“ und nach der Prüfung „Zuletzt: …, zu Hause“.

## Prüfen

- **Firefox:** `about:policies` zeigt `DNSOverHTTPS` als aktiv. In den Einstellungen unter „DNS über HTTPS“ ist der Schalter gesperrt.
- **Chrome:** `chrome://policy` zeigt `DnsOverHttpsMode` und `DnsOverHttpsTemplates` mit Status „OK“.
- Eine gesperrte Seite öffnen. Der Browser findet sie nicht. In Riegel steigt beim Gerät die Zahl der Anfragen.
- Dasselbe unterwegs, etwa über den Hotspot des Handys.

## Was der Befehl schreibt

| Datei | Für |
| --- | --- |
| `/etc/firefox/policies/policies.json` | Firefox als Paket, Snap oder von Mozilla |
| `/etc/firefox-esr/policies/policies.json` | Firefox ESR, wenn vorhanden |
| `/var/lib/flatpak/extension/org.mozilla.firefox.systemconfig/<arch>/<zweig>/policies/policies.json` | Firefox als Flatpak für alle Nutzer, wenn vorhanden |
| `/etc/opt/chrome/policies/managed/riegel.json` | Google Chrome |
| `/etc/chromium/policies/managed/riegel.json` | Chromium |
| `/etc/chromium-browser/policies/managed/riegel.json` | ältere Chromium-Pakete, wenn vorhanden |
| `/var/snap/chromium/current/policies/managed/riegel.json` | Chromium als Snap, wenn vorhanden |
| `/etc/brave/policies/managed/riegel.json` | Brave |
| `/etc/opt/edge/policies/managed/riegel.json` | Microsoft Edge |
| `/usr/local/sbin/riegel-browser-entfernen` | Zurücknehmen |
| `/var/lib/riegel/` | Liste der Dateien und Sicherung einer vorhandenen Firefox-Datei |

Die Ordner für Chrome, Chromium, Brave und Edge legt der Befehl auch an, wenn der Browser noch fehlt. Ein später installierter Browser ist dann gleich eingerichtet. Den Befehl erneut auszuführen schadet nicht.

## Zurücknehmen

Am Laptop:

```sh
sudo riegel-browser-entfernen
```

Der Befehl löscht die Dateien von Riegel und stellt eine vorher vorhandene Firefox-Datei wieder her. Danach die Browser neu starten. Erst dann das Gerät in Riegel entfernen. Andersherum laden Firefox und Chrome bis zum Zurücknehmen keine Seiten mehr, denn die geheime Adresse gilt dann nicht mehr.

## Wenn die Browser nichts mehr laden

Die Browser weichen absichtlich nicht auf die normale Namensauflösung aus. Ist der Rechner zu Hause aus oder nicht erreichbar, laden Firefox und Chrome keine Seiten. Andere Programme laufen weiter.

- Ist Riegel wieder erreichbar, geht es von selbst weiter.
- Sonst am Laptop `sudo riegel-browser-entfernen` ausführen.
- WLANs mit Anmeldeseite, etwa im Hotel, öffnen diese Seite in Firefox und Chrome möglicherweise nicht. Ob das so ist, ist noch nicht geprüft.

## Grenzen

- **Nur diese Browser:** Die Sperre gilt für Firefox, Chrome, Chromium, Brave und Edge. Andere Browser und andere Programme nehmen den normalen Weg.
- **Ohne Administratorrechte installierbare Browser umgehen die Sperre:** etwa Flatpak-Browser „nur für mich“ (`flatpak install --user`), AppImages oder entpackte Browser im eigenen Ordner, wenn sie die Richtlinien nicht lesen.
- **Administratorrechte:** Wer das Passwort für `sudo` kennt, kann die Einrichtung zurücknehmen. Für Kinder gehört der Laptop deshalb in ein Konto ohne `sudo`.
- **Keine vollständige Sperre:** DNS-Sperren sind keine vollständigen Zugangssperren. VPN, Proxys, Caches und feste IP-Adressen umgehen sie.
- **Geheime Adresse lesbar:** Die Richtlinien müssen für alle Nutzer lesbar sein, damit die Browser sie lesen. Die geheime Adresse des Laptops steht darin.
- **Befehl:** Wer den Befehl innerhalb von 15 Minuten abschreibt und ausführt, richtet seinen Rechner mit der Adresse dieses Laptops ein. Den Befehl also nur zeigen, wenn niemand Fremdes zusieht.

## Noch nicht geprüft

Auf einem echten Linux-Laptop geprüft sind das Einrichten mit `curl` und die Sperren im Heim-WLAN und über den Hotspot eines Handys. Die Go-Tests führen den Befehl mit `sh`, `dash` und `bash` in einem Testordner aus, auch Wiederholen und Zurücknehmen. Auf einem echten Laptop ist noch nicht geprüft:

- jeder der Browser einzeln (Firefox, Chrome, Chromium, Brave, Edge),
- das Verhalten, wenn der Rechner zu Hause aus ist, und in WLANs mit Anmeldeseite,
- Firefox als Flatpak und Chromium als Snap,
- `sudo riegel-browser-entfernen` auf dem Laptop.
