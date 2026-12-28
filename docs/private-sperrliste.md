# Private Sperrliste

Die Anmeldung und die Ansicht der Sperrliste sind getrennt: Auch wer angemeldet ist, sieht die Liste erst mit dem Passwort.

## Benutzung

Eine Website oder einen kopierten HTTP-/HTTPS-Link eingeben. Im Standardmodus wird nur der Host als Domain übernommen; die Vorschau nennt ihn vor dem Speichern. Die Regel gilt zunächst exakt. Über das Linksymbol im Adressfeld kannst du „Auch alle Subdomains sperren“ wählen. Einzelne URL-Pfade benötigen die erweiterte URL-Auswahl und einen gekoppelten Browser. Eine **erweiterte Sperre** wählst du über den Pfeil rechts am Knopf „Website sperren“; Aufheben, Löschen und Abschwächen brauchen dann den Einrichtungsschlüssel.

Mit **Website sperren** wird der Eintrag gespeichert, ohne vorhandene Sperren abzurufen. Die gespeicherte Liste wird dadurch nicht geöffnet. Ihr Umfang und ihre Namen stehen weder im geschlossenen Listenbereich noch in der normalen Statusantwort.

Gib im Feld **Passwort** dein Listenpasswort ein und wähle **Liste anzeigen**. Die Uhr zeigt die verbleibende Zeit. Das Passwort zum Öffnen ist nicht der Einrichtungsschlüssel. Der Einrichtungsschlüssel bleibt zusätzlich für das Abschwächen erweiterter Regeln erforderlich.

Die Ansicht schließt nach spätestens fünf Minuten, beim Ausblenden der App, beim Programmwechsel, beim Verlassen/Neuladen der Seite oder über „Liste ausblenden“. Die neuen Sperren wirken weiter. Ein noch nicht gesendeter eigener Website-Entwurf bleibt erhalten; er gehört nicht zur gespeicherten Liste.

## Durchsetzung

Der Server benötigt für die private Verwaltung einen zufälligen, kurzlebigen Ansichtsschlüssel im Header X-SAInfra-Ansicht. Er ist an die bestehende Kontositzung und den aktuellen Passwort-Hash gebunden. Schlüssel liegen nur gehasht und nur bis zum Ablauf im Server-Arbeitsspeicher. Im Browser hält ausschließlich die geöffnete Seite ihren Schlüssel im Arbeitsspeicher; er wird nicht in Cookies oder Browser-Speichern abgelegt. Das eingegebene Passwort wird nicht protokolliert oder gespeichert.

Falsche Passwortversuche verwenden dieselbe Begrenzung wie die Anmeldung. Ein Dienstneustart verwirft Freigaben; eine andere Sitzung, ein Passwortwechsel oder eine explizite Sperre machen sie unbrauchbar. Die normale dauerhafte Anmeldung reicht nicht als Freigabe.

Verwaltungsrouten sind grundsätzlich geschützt. Wenige ausdrücklich benannte Wege für Anmeldung, Einrichtung, allgemeinen Status, Netzwerk-/Heimnetz-Einstellungen und das Hinzufügen bleiben verfügbar. Die Zielvorschau enthält im geschlossenen Zustand keine bestehenden Treffer. Die Antwort auf das Hinzufügen gibt dann weder andere Regeln noch Sperrursachen zurück. Ändern, Löschen, Gerätekopplung, Listen, Verlauf und Exporte verlangen die private Freigabe.

„Pausieren“ steht oben rechts im Kopf der Startseite. Eine Pause der normalen Sperren verlangt die geöffnete Liste oder das Passwort im Pause-Fenster; falsche Passwörter bremst dieselbe Begrenzung. Alle Sperren pausiert nur der Einrichtungsschlüssel. Eine neue Pause ersetzt die laufende; eine normale Pause kürzt dabei eine länger laufende Pause aller Sperren auf ihr eigenes Ende. Wieder einschalten braucht keine Freigabe, denn es macht den Schutz nur stärker.

Gekoppelte Hosts- und Browser-Agenten behalten ihren begrenzten, authentifizierten Zugriff auf die Regeln. Die Freigabe der Oberfläche ist kein Geräteschlüssel und umgekehrt. Fällt ein Agent aus, bleibt sein letzter gültiger Stand in Kraft.

Beim Sperren wird die sichtbare Ansicht neu aufgebaut und ihr privater Cache geleert. Antworten alter Abrufe dürfen keine geschlossene Ansicht erneut füllen. Der serverseitige Ablauf gilt zusätzlich; das Verbergen eines HTML-Bereichs allein wäre kein Zugriffsschutz.

## Grenze

Das ist ein Zugriffsschutz der App und ihrer Web-API. Windows-Administratoren, SYSTEM und ein bereits kompromittiertes Betriebssystem können lokale Konfigurationsdateien, DNS-/NRPT-/Hosts-Regeln oder Agentendaten auslesen. Auch die Wirkung einer DNS-Sperre lässt sich durch gezielte DNS-Anfragen prüfen. Für andere Menschen auf demselben Rechner sind getrennte Windows-Konten und passende Dateirechte notwendig. Es wird keine Geheimhaltung vor dem lokalen Administrator versprochen.

## Nachweise

Automatisiert geprüft werden direkte API-Zugriffe ohne Freigabe, Vorschau- und Antwortdaten, Passwortfehler und Versuchsbremse, Sitzungsbindung, Ablauf, Widerruf, Passwortwechsel, Dienstneustart sowie der fortlaufende Zugriff gekoppelter Agenten. Der Browserlauf prüft das Hinzufügen ohne Listenabruf, die Passwortabfrage, Bearbeiten nach Freigabe, erneutes Sperren und schmale Fenster.

## Siehe auch

Adressen, die trotz einer Sperre erreichbar bleiben sollen, stehen in „Immer erlauben“ oder als Ausnahme der Sperre. Beides gehört zur privaten Sperrliste. Siehe [Ausnahmen und Erlaubnisliste](ausnahmen.md).
