# URL-Schutz für Chrome und Edge

Der Browseragent ergänzt den DNS-Filter um einzelne HTTP-/HTTPS-URLs und Pfade. Er arbeitet pro Browserprofil. In der Zentrale wird ein Stand erst nach der Rückmeldung des Browsers als angewandt angezeigt; ein offline angezeigtes Gerät ist derzeit nicht bestätigt.

## Einrichtung

1. Das zum geprüften Main-Commit gehörende Plattformpaket und `Riegel-…-Browser-Erweiterung.zip` aus dem erfolgreichen Lauf von Riegel CI herunterladen (Artifact `riegel-pakete-…`) und mit `SHA256SUMS` prüfen. Riegel dauerhaft an einen festen Ort entpacken.
2. In der Sperrverwaltung unter **URL-Schutz im Browser** einen Namen vergeben und die Kopplungsdatei laden.
3. Auf dem betreffenden Rechner ausführen: `sainfra browser-installieren --konfig sainfra-browser-kopplung.json`. Unter Windows gegebenenfalls `.\sainfra.exe` verwenden. Der Befehl registriert den Native-Messaging-Host für das angemeldete Betriebssystemkonto; er benötigt keine Administratorrechte.
4. Browser-ZIP entpacken. Unter `chrome://extensions` beziehungsweise `edge://extensions` den Entwicklermodus einschalten, **Entpackte Erweiterung laden** wählen und den enthaltenen Ordner `browser` auswählen. Die feste Erweiterungs-ID lautet `hogpdpppnnlehpjcflbihopbjdhdnghj`.
5. In der Erweiterung **Jetzt abgleichen** wählen. In der Zentrale den Browserstatus aktualisieren. Danach können URL-Regeln aktiviert werden.
6. Die heruntergeladene Kopplungsdatei aus Downloads entfernen. Sie enthält ein gerätespezifisches Zugriffstoken, jedoch keinen Einrichtungsschlüssel.

Bei Zugriff über das Heimnetz benötigt die Zentrale HTTPS mit einem vom Betriebssystem des Geräts anerkannten Zertifikat. Zertifikatsprüfungen werden nicht abgeschaltet. HTTP ist ausschließlich mit einer numerischen Loopbackadresse zulässig.

Die installierte Kopplung liegt im Unterordner sainfra des Benutzer-Konfigurationsverzeichnisses (`browser-agent.json`); der benachbarte Cache enthält ausschließlich die letzte signierte Policy. Eine bestehende fremde Kopplung wird nicht überschrieben. Ein bewusster Wechsel erfordert das Entfernen dieser beiden Dateien und das Zurücksetzen der Erweiterung.

## Regelwirkung

- Schema, Host, Port, Groß-/Kleinschreibung des Pfads und Query werden beachtet. Query-Reihenfolge bleibt relevant. Fragmente sind keine Netzwerkziele.
- Subdomains und Unterpfade werden ausdrücklich gewählt. Unterpfade gelten an Slash-Grenzen: `/shop` erfasst `/shop/produkt`, jedoch nicht `/shopping`.
- Ausnahmen an URL-Regeln sind Domainbäume und gelten ausschließlich für diesen Ursprung. Eine andere passende Regel kann weiterhin sperren.
- Höchstens 500 URL-Regeln mit je 1500 Zeichen. Der Browser prüft zusätzlich, ob er jede Regex darstellen kann. Unzulässige oder zu große Updates ersetzen den bisherigen Stand nicht.
- Signatur, Zentralschlüssel, Geräte-ID und monotoner Stand werden vom Native Host und nochmals von der Erweiterung geprüft. Das Token bleibt im Native Host.
- DNR-Regeln werden atomar ersetzt und bleiben nach einem Neustart gespeichert. Der signierte Cache erlaubt die Wiederherstellung und das Auslaufen einer Pause ohne erreichbare Zentrale. Abgleich normalerweise alle 30 Sekunden; der Browser kann Hintergrundereignisse verzögern.
- Netzwerkanfragen einschließlich Unterressourcen werden gefiltert. Zusätzliche Navigationsprüfungen erfassen History-API-Navigationen und bereits offene passende Tabs.

## Grenzen und Prüfstatus

Diese Erweiterung ist eine kontrollierte Pilotversion aus dem Repository, noch keine Veröffentlichung in Chrome Web Store oder Edge Add-ons. Die CI prüft Chromium mit tatsächlichem Native Messaging und DNR; produktive Chrome-/Edge-Versionen und Betriebssystemrichtlinien müssen im Gerätepilot bestätigt werden.

Andere Browser, Gastprofile, Inkognito ohne ausdrücklich aktivierte Erweiterung, mobile Browser und deaktivierte oder entfernte Erweiterungen sind nicht abgedeckt. Nutzer mit Kontrolle über das Betriebssystem/Browserprofil können die Erweiterung entfernen; erweiterte Regeln ersetzen keine administrativen Geräteschutzrichtlinien.

Browserinterne Seiten, bestehende Verbindungen, Inhalte aus Service-Worker-Caches und rein interne SPA-Zustände ohne URL-Wechsel können außerhalb der Netzwerkfilterung liegen. Die Navigationskontrolle verhindert nicht rückwirkend bereits angezeigte Inhalte. Vollständige URLs werden weder an die Zentrale übertragen noch dort gespeichert.

Nach einem Update die Erweiterung auf ihrer Verwaltungsseite neu laden und den neuen Stand bestätigen lassen. Die Zentrale zeigt Fähigkeit, letzten Kontakt, Zielstand und Fehler getrennt an.

## V2-Hosts-Agent

In der Zentrale die Geräteart **Hosts-Agent** wählen. Die Kopplungsdatei einmalig mit `sainfra agent --kopplung sainfra-hosts-kopplung.json --daten <geschützter Ordner>` einlesen. Bei später fehlender Download-Datei verwendet der Agent die geschützt gespeicherte Kopie. Für die echte Hosts-Datei benötigt er Administratorrechte. `--hosts-datei` erlaubt einen ausdrücklich angegebenen alternativen Pfad für Tests.

Der Agent prüft Signatur, Gerätebindung und Stand, speichert einen signierten Offlinecache und bestätigt erst nach Schreiben der Hosts-Datei. Ablaufende Pausen werden auch ohne Zentrale alle fünf Sekunden neu ausgewertet. Das Budget beträgt 200.000 Ziele und begrenzte Übertragungsgrößen. Größere oder ungültige Policies erhalten den alten Stand und melden einen Fehler. URL-Regeln, Funktionsregeln und beliebige Subdomains kann die Hosts-Datei nicht vollständig ausdrücken; die Anzeige bleibt daher **teilweise**. Alte Textagenten werden nicht als aktuell bestätigte V2-Geräte gezählt.
