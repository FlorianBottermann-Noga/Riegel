# Riegel

Riegel sperrt Websites, die du nicht aufrufen willst, auf allen deinen Geräten: auf Windows-Rechnern, auf iPhone und iPad, auf Android-Smartphones und -Tablets, auf dem Chromebook, auf Linux-Laptops und im Heimnetz. Auch unterwegs. Ein Rechner zu Hause steuert alles, ohne Clouddienst und ohne App auf dem Handy.

![Die Startseite von Riegel mit einer Sperrliste](docs/bilder/webfilter.png)

*Riegel is a self-hosted website blocker for your own devices, controlled from one computer at home. The interface and the documentation are in German.*

## Installieren

Auf dem Rechner, der zu Hause immer läuft. Danach aktualisierst du Riegel in der Oberfläche unter **Einstellungen › Aktualisieren** oder mit demselben Befehl.

**Windows**, in einer PowerShell als Administrator (Rechtsklick auf **Start** › **Terminal (Administrator)**):

```powershell
irm https://raw.githubusercontent.com/FlorianBottermann-Noga/Riegel/main/installieren.ps1 | iex
```

**Linux** mit systemd (Intel oder AMD), im Terminal:

```sh
curl -fsSL https://raw.githubusercontent.com/FlorianBottermann-Noga/Riegel/main/installieren.sh | sudo sh
```

Der Befehl lädt die neueste Version, vergleicht ihre Prüfsumme mit der Angabe von GitHub und startet den Installer. Danach öffnest du Riegel über das Startmenü oder unter `http://127.0.0.1:8053` und legst ein Passwort fest.

Pakete zum Herunterladen, Zurückgehen, Entfernen und der Umzug auf einen anderen Rechner: [Installieren, aktualisieren und entfernen](docs/installation.md).

## Was du brauchst

- **Einen Rechner, der zu Hause immer läuft**, mit Windows 10 oder 11 oder mit Linux und systemd. Ist er aus, laden die Geräte, die Riegel nutzen, keine Seiten.
- **Für Geräte, die auch unterwegs gefiltert werden:** einen kostenlosen Namen bei [DuckDNS](https://www.duckdns.org/) und im Router eine Weiterleitung von TCP 443 (für Android zusätzlich TCP 853) an diesen Rechner.
  - Dein Anschluss braucht dafür eine eigene öffentliche IPv4-Adresse. Bei DS-Lite, wie bei vielen Kabel- und manchen Glasfaseranschlüssen, geht das nicht.
  - Damit es auch im eigenen WLAN klappt, muss der Router Anfragen an die eigene Adresse ins Heimnetz zurückleiten (NAT-Loopback). Die meisten können das.
- **Ohne beides** filtert Riegel diesen Rechner selbst und auf Wunsch Geräte im Heimnetz, die ihn als DNS-Server nutzen.

## Geräte

| Gerät | So wird es eingerichtet | Was gefiltert wird |
| --- | --- | --- |
| [iPhone und iPad](docs/iphone-und-ipad.md) | QR-Code scannen, Profil installieren | das ganze Gerät |
| [Android](docs/android.md) | QR-Code scannen, Namen bei „Privates DNS“ eintragen | das ganze Gerät |
| [Chromebook](docs/chromebook.md) | Link öffnen, Adresse bei „Sicheres DNS“ eintragen | das ganze Gerät |
| [Windows-PC](docs/windows-pc.md) | ein Befehl | Edge, Chrome, Brave, Chromium, Firefox |
| [Linux-Laptop](docs/linux-laptop.md) | ein Befehl | Firefox, Chrome, Chromium, Brave, Edge |

## Was Riegel kann

- **Sperren:** einzelne Websites, Dienste, Gruppen und fertige [Filterlisten](docs/feeds.md). Eine **erweiterte Sperre** lässt sich nur mit dem Einrichtungsschlüssel wieder aufheben.
- **Ausnahmen:** Adressen [immer erlauben](docs/ausnahmen.md) oder eine gesperrte Website ein paar Minuten am Tag öffnen, etwa für eine Anmeldung.
- **Private Liste:** Was gesperrt ist, zeigt Riegel nur mit Passwort und höchstens fünf Minuten lang. Siehe [Private Sperrliste](docs/private-sperrliste.md).
- **Verlauf**, wenn du ihn einschaltest: welche Website wann und ungefähr wie lange, je Tag und Gerät, gelöscht nach 3, 6, 9 oder 12 Monaten. Auf Wunsch auch in deinem Google Drive. Siehe [Verlauf](docs/verlauf.md).
- **Einzelne Webadressen** sperrt die [Browser-Erweiterung](docs/browser.md) für Chrome und Edge.
- **Warnungen:** Unter Windows zeigt ein Punkt am Symbol neben der Uhr, wenn etwas Aufmerksamkeit braucht. Siehe [Riegel im Infobereich](docs/infobereich.md).

## Was Riegel nicht kann

- **DNS-Sperren sind keine vollständigen Zugangssperren.** VPN-Apps, eigene DNS-Einstellungen, Caches und feste IP-Adressen umgehen sie. Am iPhone müssen iCloud Privat-Relay und „Connectivity Assist“ ausgeschaltet sein.
- Wer Administratorrechte auf einem Gerät hat, kann die Einrichtung dort zurücknehmen.
- Riegel wird von einer Person in der Freizeit entwickelt. Im täglichen Einsatz ist es unter Windows 11. Linux als Rechner für Riegel, Android und Chromebook sind bisher nur automatisch geprüft. Was genau, steht in jeder Anleitung.

**Fair bleiben:** Filtere nur Geräte, für die du zuständig bist, und sag den Menschen, die sie nutzen, Bescheid. Für den Verlauf brauchst du ihre ausdrückliche Einwilligung.

## Datenschutz und Sicherheit

Alle Daten bleiben auf deinem Rechner. Riegel hat keine Werbung, keine Nutzungsstatistik und sucht nicht von selbst nach Updates, sondern nur, wenn du darauf klickst. Die Verwaltung ist nur auf diesem Rechner erreichbar. Was von außen erreichbar ist, wie Riegel das schützt und wie du eine Lücke vertraulich meldest, steht in [SECURITY.md](SECURITY.md).

## Lizenz

© 2026 Florian Bottermann-Noga. Riegel steht unter der [PolyForm Noncommercial License 1.0.0](LICENSE).

- **Erlaubt und kostenlos:** private Nutzung, gemeinnützige Organisationen, Schulen, Hochschulen, öffentliche Forschung und Behörden. Sie dürfen Riegel nutzen, ändern und mit derselben Lizenz und dem Urheberhinweis weitergeben.
- **Nicht erlaubt ohne eigene Erlaubnis:** jede kommerzielle Nutzung. Dazu gehört, Riegel oder Teile davon zu verkaufen, in ein bezahltes Angebot einzubauen oder in einem Unternehmen einzusetzen.
- **Kommerzielle Nutzung: bitte vorher fragen.** Florian Bottermann-Noga steht einer kommerziellen Nutzung grundsätzlich offen gegenüber, möchte aber vorher ausdrücklich kontaktiert und um Einwilligung gebeten werden: per E-Mail an [mail@bottermann-noga.com](mailto:mail@bottermann-noga.com) oder öffentlich mit einem [Issue](https://github.com/FlorianBottermann-Noga/Riegel/issues/new/choose) „Kommerzielle Nutzung anfragen“. Dieser Hinweis ist noch keine Erlaubnis. Ohne ausdrückliche schriftliche Zusage gibt es keine.
- **Commercial use:** The author is open to it in principle, but asks to be contacted expressly beforehand and asked for consent: mail@bottermann-noga.com ([contact details](#kontakt)). This note is not a permission.

Diese Zusammenfassung ist keine Lizenz. Verbindlich ist der englische Text in [LICENSE](LICENSE). Bausteine anderer behalten ihre eigenen Lizenzen, siehe [Herkunft und Lizenzen](docs/herkunft.md).

## Privates Projekt

Riegel ist ein rein privates Projekt von Florian Bottermann-Noga. Es ist außerhalb seiner Arbeitszeit und ausschließlich mit privaten Ressourcen entstanden und hat nichts mit seiner beruflichen Tätigkeit in der öffentlichen Verwaltung zu tun.

*Riegel is a purely private project by Florian Bottermann-Noga. It was created outside his working hours, using private resources only, and has nothing to do with his professional work in public administration.*

## Haftungsausschluss

Florian Bottermann-Noga hat Riegel nach bestem Wissen und Gewissen entwickelt, getestet und optimiert, auch mit Hilfe von künstlicher Intelligenz. Trotzdem kann der Code Fehler enthalten. **Du nutzt Riegel auf eigenes Risiko.** Sichere deine Daten regelmäßig und prüfe wichtige Ergebnisse selbst.

Riegel wird kostenlos und ohne Gewähr bereitgestellt. Die Haftung für Schäden aus der Nutzung ist ausgeschlossen, soweit das Gesetz das zulässt, etwa für Schäden durch Fehler im Code, Datenverlust, Ausfälle oder falsche Ergebnisse.

Nicht ausgeschlossen ist die Haftung bei Vorsatz und grober Fahrlässigkeit, bei Verletzung von Leben, Körper oder Gesundheit, für arglistig verschwiegene Mängel sowie nach dem Produkthaftungsgesetz und anderen zwingenden Vorschriften.

Riegel gibt keine Zusage, dass jede gewünschte Seite gesperrt wird oder jede erlaubte erreichbar bleibt. Mehr dazu steht im Programm unter „Nutzungsbedingungen“.

### Disclaimer

Florian Bottermann-Noga has developed, tested and optimised Riegel to the best of his knowledge and belief, also with the help of artificial intelligence. The code may still contain errors. **You use Riegel at your own risk.** Back up your data regularly and check important results yourself.

Riegel is provided free of charge and without warranty. Liability for damage arising from its use is excluded as far as the law allows, for example for damage caused by errors in the code, data loss, outages or wrong results.

Liability is not excluded for intent and gross negligence, for injury to life, body or health, for defects that were fraudulently concealed, or under the German Product Liability Act and other mandatory law. If the language versions differ, the German one applies.

## Kontakt

Florian Bottermann-Noga<br>
Im Hufschmied 8<br>
45894 Gelsenkirchen<br>
Nordrhein-Westfalen, Deutschland

E-Mail: [mail@bottermann-noga.com](mailto:mail@bottermann-noga.com)<br>
Website: [bottermann-noga.com](https://bottermann-noga.com)

## Mitmachen

Fehler melden, Vorschläge machen, bauen und prüfen: [CONTRIBUTING.md](CONTRIBUTING.md). Warum Riegel so aufgebaut ist: [Entscheidungen](docs/entscheidungen.md). Was neu ist: [Neuerungen](NEUERUNGEN.md).

Riegel ist ein einziges Go-Programm für Windows, macOS und Linux, dazu unter Windows `Riegel.exe` für den Infobereich. `./build.sh` baut alle Plattformen.
