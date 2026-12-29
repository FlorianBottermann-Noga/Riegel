# Sicherheit

## Was aus dem Internet erreichbar ist

Wer Geräte unterwegs filtert, leitet im Router TCP 443 (und für Android TCP 853) an Riegel weiter, dort an TCP 8853. Darüber erreichbar sind nur:

- die verschlüsselte Namensauflösung für eingerichtete Geräte (DNS über HTTPS und DNS über TLS), jedes Gerät mit eigener geheimer Adresse,
- Einrichtungslinks für ein Gerät, die 15 Minuten gelten und nach dem ersten Laden nur noch zwei Minuten.

Alles andere beantwortet Riegel dort mit „404“. Die Verwaltung lauscht nur auf `127.0.0.1:8053` und ist von außen nicht erreichbar.

## Wie Riegel den Zugang schützt

- **Nur der eigene Name:** TLS gibt es nur für den DuckDNS-Namen und die Namen eingerichteter Android-Geräte, auch bei einer fortgesetzten TLS-Sitzung. Wer per IP-Adresse oder mit einem fremden Namen kommt, bekommt keine Verbindung.
- **Grenzen je Absender:** Je Adresse im Internet (bei IPv6 je /64-Netz) sind höchstens 8 Verbindungsaufbauten zugleich und 32 offene Verbindungen erlaubt, insgesamt 128 und 512. Anfragen aus dem Heimnetz zählen nur insgesamt, weil der Router sie oft unter seiner eigenen Adresse weiterleitet.
- **Grenzen je Gerät:** Ein Gerät bekommt höchstens 16 Antworten zugleich. Ein Android-Gerät hat höchstens 4 Verbindungen; eine weitere schließt die älteste.
- **Einrichtungslinks:** Nach 20 falschen Codes in zehn Minuten nimmt Riegel von dieser Adresse eine Weile gar keinen Code an, auch den richtigen nicht. Nach 1000 falschen Codes insgesamt gilt das für alle Adressen im Internet.
- **Kein Blick ins Heimnetz:** Namen aus dem Heimnetz (etwa `fritz.box` oder Rückwärtsauflösung privater Adressen) fragt Riegel nur für Geräte im Heimnetz beim Router nach. Nach draußen fragt Riegel immer mit Rekursion, damit niemand den Zwischenspeicher eines DNS-Servers im Heimnetz auslesen kann.

## Was bewusst so bleibt

- **Der Name eines Android-Geräts ist sein Schlüssel.** Android schickt ihn beim Verbindungsaufbau unverschlüsselt (SNI), ein fremdes WLAN kann ihn also mitlesen. Wer ihn kennt, kann Riegel als DNS-Server nutzen und ausprobieren, ob ein Name gesperrt ist. Einen neuen Namen bekommt das Gerät, indem man es in Riegel entfernt und neu hinzufügt.
- **Erlaubt ist erlaubt.** Ein Name aus „Immer erlauben“ oder aus der Ausnahme einer Sperre bleibt erreichbar, auch wenn seine DNS-Antwort per CNAME auf eine gesperrte Domain zeigt. Sonst ließen sich viele Anmeldeseiten nicht freigeben. Eine Erlaubnis, die eine erweiterte Sperre aufheben würde, braucht den Einrichtungsschlüssel; Adressen des Umgehungsschutzes nimmt die Liste gar nicht an. Siehe [Ausnahmen und Erlaubnisliste](docs/ausnahmen.md).
- **Kurz erlauben öffnet ohne Schlüssel.** Wer die Sperrliste mit dem Passwort öffnet, kann eine Sperre mit „Kurz erlauben“ für die heute übrigen Minuten öffnen, auch eine erweiterte. Wie viele Minuten das sind, legt die Sperre fest; mehr Minuten für eine erweiterte Sperre brauchen den Einrichtungsschlüssel. Der Tageswechsel folgt der Uhr des Rechners mit Riegel: Wer sie verstellen kann, bekommt die Minuten früher neu.
- **Der Verlauf liegt im Klartext im Datenordner.** Ist er eingeschaltet, steht dort je Tag, welche Websites die Geräte unter „Meine Geräte“ aufgerufen haben. Die Oberfläche zeigt ihn nur mit Passwort; wer aber Administratorrechte auf dem Rechner mit Riegel hat, kann die Dateien lesen. Siehe [Verlauf](docs/verlauf.md).
- **Mit Google verbunden, lädt Riegel den Verlauf in Google Drive.** Dafür liegen Clientschlüssel und ein dauerhaftes Zugangs-Token im Datenordner, lesbar für SYSTEM, Administratoren und den Webfilter. Das Token erlaubt nur Dateien, die Riegel selbst angelegt hat (`drive.file`). Verbinden und Trennen verlangen das Passwort; die Anmeldung bei Google ist mit PKCE und einem einmaligen `state` an die Sitzung gebunden. Siehe [Verlauf](docs/verlauf.md#in-google-drive).
- **Mit Google verbunden, holt Riegel Suchen und Chrome-Verlauf.** Dafür liegt ein zweites Zugangs-Token im Datenordner. Es erlaubt, Suchen, YouTube-Verlauf und Chrome-Verlauf des Google-Kontos abzurufen, nichts zu ändern. Die Archive lädt Riegel nur über `https` und ohne Token, begrenzt in der Größe; Adressen kürzt es auf Suchbegriffe und Video-Kennungen. Siehe [Verlauf](docs/verlauf.md#suchen-und-seiten-aus-deinem-google-konto).
- **Aktualisieren geht aus der Oberfläche, ohne dass der Webfilter Administratorrechte bekommt.** Er merkt sich nur den Klick. Der Agent, der mit Administratorrechten läuft, holt ihn ab und lädt die neueste Version selbst von der fest eingebauten Adresse bei GitHub. Er nimmt nur eine neuere Version an und startet den Installer nur, wenn die Prüfsumme stimmt. Prüfsumme und Paket kommen beide von GitHub: Wer das Repository übernimmt, kann also eine falsche Version verteilen, wie beim Installationsbefehl auch.
- **Die Sicherung als Datei ist so stark wie dein Passwort.** Sie enthält alles, auch Schlüssel, Zugänge und den Verlauf, und ist mit AES-256-GCM verschlüsselt. Den Schlüssel dafür leitet Riegel mit Argon2id aus dem Adminpasswort ab. Wer die Datei hat, kann Passwörter ausprobieren, ohne dass Riegel ihn bremst. Auf einem eingerichteten Rechner verlangt das Übernehmen dessen Einrichtungsschlüssel. Siehe [Umzug](docs/installation.md#umzug-und-neuinstallation-des-rechners).
- **DuckDNS ist die Wurzel des Vertrauens.** Wer den DuckDNS-Token hat, kann den Namen umleiten und ein eigenes Zertifikat dafür holen. Der Token liegt nur im Datenordner von Riegel, lesbar nur für SYSTEM, Administratoren und den Webfilter.

## Eine Lücke melden

Bitte nicht als öffentliches Issue, sondern vertraulich über GitHub: [**Security › Report a vulnerability**](https://github.com/FlorianBottermann-Noga/Riegel/security/advisories/new). Die Meldung sieht nur der Herausgeber. Hilfreich sind:

- die Version mit Commit (Einstellungen › Über Riegel, oder `sainfra version`),
- was du gemacht hast und was passiert ist,
- was ein Angreifer damit erreichen könnte.

Bitte keine echten Schlüssel, Token oder Geräteadressen mitschicken. Riegel entsteht in der Freizeit: Es gibt keine Belohnung und keine festen Fristen, aber jede ernsthafte Meldung wird geprüft. Behoben wird in der jeweils neuesten Version; ältere Versionen bekommen keine Korrekturen.

## Keine Lücken, sondern Grenzen

DNS-Sperren sind keine vollständigen Zugangssperren. VPN-Apps, fest eingetragene fremde DNS-Server, iCloud Privat-Relay, Caches, NAT und feste IP-Adressen umgehen oder schwächen sie. Wer Administratorrechte auf dem Rechner mit Riegel hat, kann Riegel abschalten. Diese Grenzen stehen in Riegel unter Einstellungen › Hinweise.
