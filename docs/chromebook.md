# Chromebook filtern

So gelten die Sperren von Riegel auch auf einem Chromebook, zu Hause und unterwegs. Auf dem Chromebook läuft dafür keine App und kein Skript. ChromeOS bringt die Einstellung „Sicheres DNS verwenden“ selbst mit. Gesteuert wird alles vom Rechner zu Hause.

## Wie es funktioniert

- Das Chromebook nutzt denselben Zugang wie [iPhone und iPad](iphone-und-ipad.md), der [Linux-Laptop](linux-laptop.md) und [weitere Windows-PCs](windows-pc.md): DNS über HTTPS über den DuckDNS-Namen, im Router außen TCP-Port 443.
- In den Einstellungen des Chromebooks steht unter „Sicheres DNS verwenden“ die geheime Adresse dieses Chromebooks als benutzerdefinierter Anbieter.
- Riegel zeigt dafür einen kurzen Link. Er öffnet eine Seite mit der Adresse zum Kopieren und den Schritten in den Einstellungen.

## Was du brauchst

- Den eingeschalteten Zugang unter **Geräte › Zugang von unterwegs**, wie in [iPhone und iPad filtern](iphone-und-ipad.md) beschrieben.
- Ein Chromebook ohne Jugendschutz über Family Link und ohne Verwaltung durch eine Schule oder Firma. Dort lässt Google „Sicheres DNS verwenden“ nicht einstellen.

## Einrichten

1. In Riegel unter **Geräte › Gerät hinzufügen** als Art **Chromebook** wählen, einen Namen eingeben und **Hinzufügen** drücken. Riegel öffnet danach die Seite des Geräts.
2. Riegel zeigt einen Link, zum Beispiel `https://<name>.duckdns.org/c/<code>`.
   - Der Code hat zehn Zeichen und gilt 15 Minuten, nur für dieses Gerät. **Link zeigen** auf der Seite des Geräts zeigt einen neuen an.
   - Nach dem ersten Öffnen gilt er nur noch zwei Minuten.
3. Am Chromebook Chrome öffnen und den ganzen Link oben in die Adresszeile eingeben, mit `https://`. Ohne würde Chrome in einem fremden WLAN auch unverschlüsselt anfragen.
4. Die Seite zeigt die Adresse des Chromebooks. **Kopieren** drücken.
5. Einstellungen öffnen: unten rechts auf die Uhr klicken, dann auf das Zahnrad.
6. Oben ins Suchfeld `DNS` eingeben und **Sicheres DNS verwenden** öffnen.
7. „Sicheres DNS verwenden“ einschalten, **Benutzerdefiniert** wählen und die Adresse mit Strg + V einfügen.
8. Eine Seite öffnen, etwa `wikipedia.org`. Lädt sie, ist das Chromebook eingerichtet.
9. In Riegel die Seite des Geräts öffnen. Dort steht „Einrichtung: Geladen …“ und danach „Zuletzt: …, zu Hause“.

## Prüfen

- Eine gesperrte Seite öffnen. Chrome findet sie nicht. In Riegel steigt beim Gerät die Zahl der Anfragen.
- Unterwegs, etwa über einen Handy-Hotspot, steht beim Gerät „über Mobilfunk oder ein fremdes WLAN“.
- Nach verschiedenen Anleitungen gilt die Einstellung auf dem Chromebook für das ganze Gerät, also auch für Android-Apps. Das ist noch nicht geprüft. Dazu eine gesperrte Seite in einer Android-App öffnen, etwa über einen Link in einer Mail-App.

## Zurücknehmen

Am Chromebook in den Einstellungen **Sicheres DNS verwenden** ausschalten. Erst dann das Gerät in Riegel entfernen. Andersherum lädt das Chromebook bis zum Ausschalten keine Seiten mehr.

## Wenn das Chromebook nichts mehr lädt

Mit einem benutzerdefinierten Anbieter weicht ChromeOS nicht auf die normale Namensauflösung aus. Ist der Rechner zu Hause aus oder nicht erreichbar, lädt das Chromebook keine Seiten. Ist Riegel wieder erreichbar, geht es von selbst weiter. Sonst „Sicheres DNS verwenden“ ausschalten.

## Grenzen

- **Nicht festsetzbar:** Auf einem privaten Chromebook kann jeder die Einstellung zurückstellen. Festsetzen lässt sie sich nur über die kostenpflichtige Geräteverwaltung von Google (Chrome Enterprise). Für Kinder taugt der Weg deshalb nur, wenn sie die Einstellung nicht ändern.
- **Family Link:** Mit Jugendschutz über Family Link lässt Google „Sicheres DNS verwenden“ nicht einstellen.
- **Keine vollständige Sperre:** DNS-Sperren sind keine vollständigen Zugangssperren. VPN-Apps, Proxys, Caches und feste IP-Adressen umgehen sie.
- **Link:** Wer den Link innerhalb von 15 Minuten öffnet, sieht die geheime Adresse dieses Chromebooks. Den Link also nicht über Dienste schicken, die Links vorab öffnen, und nur zeigen, wenn niemand Fremdes zusieht.
- **Gerätetest:** Ein Test an einem echten Chromebook steht aus. Die Bezeichnungen in den Einstellungen können je nach Version von ChromeOS leicht abweichen; das Suchfeld findet die Einstellung trotzdem.
