# Herkunft und Lizenzen

Riegel ist eigenständig geschrieben, zu einem großen Teil mit Unterstützung von KI-Werkzeugen, nach dokumentierten Schnittstellen und Standards. Es enthält keinen kopierten Code aus anderen Projekten. Namen von API-Funktionen, Protokollfeldern und Betriebssystemkonstanten sind notwendige Schnittstellenbezeichner.

## Riegel

Riegel steht unter der [PolyForm Noncommercial License 1.0.0](../LICENSE), auch in jedem Paket. Inhaber der Rechte ist Florian Bottermann-Noga. Kommerzielle Nutzung braucht eine eigene Erlaubnis, siehe [README](../README.md#lizenz).

## Bausteine im Programm

Sie behalten ihre eigenen Lizenzen. Die Texte liegen unter [lizenzen](../lizenzen) und kommen in jedes Paket. Die Seite „Lizenzen“ in den Einstellungen nennt sie ebenfalls.

| Baustein | Lizenz | Wofür |
| --- | --- | --- |
| Go und seine Standardbibliothek, `golang.org/x` | BSD-3-Clause | Programmiersprache, Passwort-Prüfwerte, Zertifikate von Let's Encrypt |
| `github.com/miekg/dns` | BSD-3-Clause | Namensauflösung |
| `github.com/kardianos/service` | zlib | Dienste unter Windows und Linux |
| `rsc.io/qr` | BSD-3-Clause | QR-Codes für die Einrichtung der Geräte |

Die genauen Versionen stehen in `go.mod`.

## Daten

- **Dienste und Gruppen** (`katalog/`): Namen bekannter Dienste und ihre Hauptdomains, selbst zusammengestellt, mit Quellenangabe je Eintrag. Es ist keine übernommene Filterliste.
- **Filterlisten** von HaGeZi (GPL-3.0) sind kein Teil von Riegel. Riegel lädt sie nur, wenn du sie einschaltest, direkt vom Herausgeber. Siehe [Filterlisten](feeds.md).

## Gestaltung

Zeichen und Symbole der Oberfläche sind für Riegel gezeichnet (siehe [Gestaltung](gestaltung.md)). Schriften liefert das Betriebssystem.

## Keine Zusagen

Riegel ist nicht zertifiziert. Es gibt keine Zusage, wie viel es sperrt oder dass es alles sperrt.
