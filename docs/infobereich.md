# Riegel im Infobereich (Windows)

Auf Windows zeigt sich Riegel als kleines Symbol rechts unten in der Taskleiste, im Infobereich. Von dort öffnest du die Oberfläche.

## Bedienung

- **Klick auf das Symbol:** öffnet Riegel. Ist das Fenster schon offen, holt Riegel es nach vorn.
- **Rechtsklick auf das Symbol:**
  - **Riegel öffnen**
  - **Riegel beenden:** Das Symbol verschwindet. Der Schutz läuft weiter, denn er steckt in den Windows-Diensten `SAInfraCore` und `SAInfraAgent`. Diese laufen unabhängig vom Symbol.
- **Fenster mit X schließen:** Nur das Fenster geht zu. Das Symbol bleibt im Infobereich.
- **Startmenü › Riegel:** bringt Symbol und Fenster zurück, etwa nach „Riegel beenden“.
- **Bei jeder Anmeldung** startet Riegel im Infobereich von selbst, ohne Fenster. Abschalten lässt sich das im Task-Manager unter „Autostart-Apps“.

Das Symbol folgt dem Design der Taskleiste: dunkle Linie bei heller Taskleiste, helle Linie bei dunkler. Windows blendet neue Symbole manchmal hinter dem Pfeil „^“ aus. Dann ziehst du das Symbol mit der Maus in die Taskleiste.

## Warnpunkt

Braucht etwas deine Aufmerksamkeit, bekommt das Symbol oben rechts einen kleinen Punkt in Warnfarbe. Fährst du mit der Maus darüber, steht dort der Grund. Kommt ein neuer Grund dazu, zeigt Windows einmal eine Mitteilung. Ein Klick darauf öffnet Riegel auf der passenden Seite. Dieselben Hinweise stehen in der Oberfläche oben auf jeder Seite.

Riegel warnt, bevor Geräte keine Seiten mehr laden:

| Hinweis | Wann |
| --- | --- |
| Riegel antwortet nicht. | Der Webfilter-Dienst antwortet seit drei Minuten nicht. |
| Der Webfilter auf diesem Rechner antwortet nicht. | Der Dienst läuft, aber der DNS-Filter beantwortet keine Fragen. |
| Der Filter für das Heimnetz läuft nicht. | Das Heimnetz ist eingeschaltet, aber sein Port lässt sich nicht öffnen. |
| Der Zugang für deine Geräte läuft nicht. | Der Zugang ist eingeschaltet, aber sein Port lässt sich nicht öffnen. |
| Das Zertifikat … fehlt, läuft bald ab oder ist abgelaufen. | Riegel erneuert es etwa 30 Tage vor Ablauf. Der Hinweis kommt, wenn weniger als 14 Tage bleiben oder gar keines da ist. |
| Riegel kann deinen DuckDNS-Namen seit über einer Stunde nicht aktualisieren. | DuckDNS lehnt ab oder ist nicht erreichbar. |
| Google hat die Verbindung zu Google Drive beendet. Bitte neu verbinden. | Google hat den Zugang von Riegel nicht mehr angenommen, etwa nach 7 Tagen, solange die App in der Google Cloud Console im Teststatus ist. Der Hinweis bleibt, bis du neu verbindest oder trennst. |
| Riegel kann den Verlauf seit über 6 Stunden nicht in Google Drive hochladen. | Riegel ist verbunden und der Verlauf an, aber jeder Abgleich scheitert, etwa ohne Internet oder bei abgeschalteter Google Drive API. |
| Google hat den Zugriff auf Suchen und Chrome-Verlauf beendet. Bitte neu verbinden. | Wie bei Google Drive, für die zweite Verbindung unter Verlauf › Verlauf einstellen › Suchen und Chrome-Verlauf. |
| Riegel kann Suchen und Chrome-Verlauf seit über einem Tag nicht von Google holen. | Riegel ist verbunden und der Verlauf an, aber das tägliche Holen scheitert, etwa bei abgeschalteter Data Portability API. |

Kurze Störungen, etwa beim Start des Rechners oder während eines Updates, lösen keine Warnung aus: Ein Hinweis muss bei zwei Abfragen hintereinander bestehen. Ist alles wieder in Ordnung, verschwindet der Punkt von selbst.

## Das Fenster

Riegel öffnet die Oberfläche `http://127.0.0.1:8053` als eigenes Fenster in Microsoft Edge, ohne Adressleiste und Tabs. Fehlt Edge, nimmt Riegel Google Chrome und sonst den Standardbrowser. Die Oberfläche ist nur auf diesem Rechner erreichbar und mit dem Adminpasswort gesperrt.

## Technik

- `Riegel.exe` liegt neben `sainfra.exe` im Programmordner. Es ist ein kleines Fensterprogramm ohne Konsole und läuft mit den Rechten des angemeldeten Benutzers, nicht als Administrator. Es ändert keine Einstellungen und hat keinen Einfluss auf die Sperren.
- Je Anmeldung läuft es nur einmal. Ein zweiter Start öffnet nur das Fenster.
- Das Update-Skript richtet es ein: den Startmenü-Eintrag „Riegel“ für alle Benutzer und den Start bei der Anmeldung (`HKLM\…\Run`, Wert `Riegel`, mit `--hintergrund`). `-Zurueck` entfernt beides wieder, wenn es vor dem Update nicht da war.
- Verwendet werden nur dokumentierte Windows-Schnittstellen (`Shell_NotifyIcon`, Kontextmenü, `ShellExecute`), ohne zusätzliche Bibliotheken.
- Für den Warnpunkt fragt es jede Minute `GET http://127.0.0.1:8053/api/hinweise` ab, die erste Abfrage 15 Sekunden nach dem Start. Die Schnittstelle antwortet ohne Anmeldung, auch bei gesperrter Verwaltung, aber nur auf diesem Rechner. Sie nennt kurze Sätze ohne Namen, Adressen oder Schlüssel.
- `Riegel.exe --pruefen` legt Symbole, Fenster und Menü an, ohne etwas anzuzeigen. Die CI nutzt das als Selbsttest.

Unter macOS und Linux gibt es kein Symbol. Dort öffnest du die Oberfläche im Browser.
