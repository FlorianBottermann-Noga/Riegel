# Verlauf

Riegel kann festhalten, welche Websites die Geräte unter „Meine Geräte“ aufrufen: welches Gerät, welche Website, wann und ungefähr wie lange. Du siehst den Verlauf je Tag und je Gerät.

## Einschalten

1. Oben **Verlauf** wählen (am Handy unten) und dann **Verlauf einstellen**.
2. Den Hinweis zur Privatsphäre lesen, die Zusicherung anhaken und **Verlauf einschalten** wählen. Ohne den Haken geht es nicht. Nutzen andere Menschen eines der Geräte, hole vorher ihre ausdrückliche Einwilligung ein.
3. Bei **Automatisch löschen nach** 3, 6, 9 oder 12 Monate wählen. Die Frist gilt für alle Geräte.

Der Verlauf ist anfangs aus. Riegel zeichnet erst ab dem Einschalten auf. **Verlauf ausschalten** hält die Aufzeichnung an; was schon gespeichert ist, bleibt bis zum Ende der Frist oder bis du es löschst.

## Ansehen

1. Oben **Verlauf** wählen, am Handy in der Leiste unten.
2. Mit deinem Passwort öffnen. Wie die Sperrliste bleibt der Verlauf höchstens fünf Minuten sichtbar und schließt sich, wenn du die Seite oder das Fenster verlässt.
3. Oben Tag und Gerät wählen. Die Pfeile blättern zum vorigen oder nächsten Tag mit Einträgen.

Die Seite zeigt:

- **Am meisten besucht:** die fünf Websites mit der längsten geschätzten Dauer.
- **Besuche:** jeder Besuch mit Uhrzeit, Gerät, Website, geschätzter Dauer und ob das Gerät zu Hause oder unterwegs war. Gesperrte Versuche stehen ohne Dauer für sich, Besuche während „Kurz erlauben“ mit „kurz geöffnet“. Ein Klick auf den Besuch zeigt Zeitraum, Zahl der Anfragen und die angefragten Namen, etwa `www.youtube.com` und `i.ytimg.com`.
- **Rechts in jeder Zeile** steht, ob die Website **jetzt** gesperrt ist: „Erweitert gesperrt“ oder „Gesperrt“. Steht sie unter „Immer erlauben“, steht dort „Immer erlaubt“; dann hilft keine Sperre, sondern nur der Eintrag in dieser Liste. Das gilt nur für Sperren der ganzen Website mit allen Subdomains, und es bleibt auch nach dem Neuladen und auf anderen Geräten richtig. Ist die Website nicht gesperrt, steht dort der Knopf **Erweitert sperren**, am Handy als Schild-Symbol.
- **Erweitert sperren:** Der Knopf sperrt die Website nach einer Rückfrage auf allen Geräten, mit allen Subdomains und ohne „Kurz erlauben“. Aufheben geht wie bei jeder erweiterten Sperre nur mit dem Einrichtungsschlüssel. Eine normale Sperre machst du im aufgeklappten Besuch zur erweiterten. Ist die Website inzwischen schon erweitert gesperrt, sagt Riegel das und legt keine zweite Sperre an. Riegel lässt Geräte erlaubte Namen höchstens eine Minute zwischenspeichern, eine neue Sperre wirkt also nach spätestens einer Minute. Hat ein Gerät die Website gerade offen, kann es bestehende Verbindungen noch eine Weile weiter nutzen; dann den Tab oder die App einmal ganz schließen. Unter Inhaltsnetzen wie `cloudfront.net` zeigt der Verlauf einzelne Namen. Vorsicht beim Sperren: Über denselben Namen können auch andere Websites laden.
- **Auch Dienste im Hintergrund zeigen:** Geräte fragen ständig nach Diensten von Apple, Google, Microsoft, Werbe- und Zählnetzen und Inhaltsnetzen (CDN). Diese blendet Riegel aus, bis du den Haken setzt.

**Ganzen Verlauf löschen** entfernt nach einer Rückfrage alle gespeicherten Tage aller Geräte.

## Was Riegel sieht und was nicht

Riegel ist ein DNS-Filter. Es sieht, welchen Namen ein Gerät auflösen will, nicht was es danach lädt.

- **Websites, keine Seiten.** Riegel fasst alle Namen einer Website zusammen, etwa `m.youtube.com` und `www.youtube.com` zu `youtube.com`. Welches Video, welcher Artikel, welche Suche: Das sieht Riegel nicht, auch keine Seitentitel und keine Inhalte. Suchen und Seiten aus Chrome kann Riegel aber aus deinem Google-Konto holen, siehe [unten](#suchen-und-seiten-aus-deinem-google-konto).
- **Die Dauer ist geschätzt.** Ein Besuch beginnt mit der ersten Anfrage zu einer Website und endet, wenn das Gerät zehn Minuten lang nichts mehr zu ihr gefragt hat. Geräte und Browser merken sich Antworten eine Weile; wer lange auf einer Seite bleibt, ohne etwas Neues zu laden, bekommt weniger Zeit angerechnet. Wer eine Seite nur kurz offen hatte, bekommt „unter 1 Min.“.
- **Nur Geräte unter „Meine Geräte“.** iPhone, iPad, Android und Chromebook erfasst Riegel vollständig. Bei Windows-PCs und dem Linux-Laptop fragen nur die Browser bei Riegel nach, andere Programme nicht. Geräte im Heimnetz ohne eigene geheime Adresse und der Rechner, auf dem Riegel läuft, erscheinen nicht im Verlauf.
- **Umgehen lässt sich das wie die Sperren:** mit einem VPN, anderen DNS-Einstellungen oder einem Browser ohne die Richtlinie. Was Riegel nicht beantwortet, sieht es nicht.

## Wo der Verlauf liegt

- Nur auf dem Rechner mit Riegel, im Datenordner unter `verlauf`, eine Datei je Tag (`JJJJ-MM-TT.jsonl`), dazu mit Google verbunden eine für Suchen und Seiten (`JJJJ-MM-TT.google.jsonl`). Unter Windows ist das `C:\ProgramData\SlowAutomatics Infrastructure\Core\verlauf`, unter Linux `/var/lib/sainfra/Core/verlauf`. Lesen dürfen sie nur der Dienst und Administratoren.
- Eine Zeile je Besuch: Kennung des Geräts, Website, Anfang, Ende, Zahl der Anfragen, gesperrt, kurz geöffnet, unterwegs und bis zu acht angefragte Namen. Keine IP-Adressen.
- Laufende Besuche hält Riegel im Arbeitsspeicher und schreibt sie, sobald sie enden, spätestens beim Beenden.
- Was älter als die Frist ist, löscht Riegel beim Start und danach stündlich. Die Frist zählt in Kalendermonaten ab heute.
- Wer Riegel entfernt und den Datenordner löscht, löscht auch den Verlauf. Ein entferntes Gerät bleibt im Verlauf als „Entferntes Gerät“ stehen, bis die Frist abläuft oder du ihn löschst.

## In Google Drive

Unter **Verlauf › Verlauf einstellen › Google Drive** verbindest du Riegel mit deinem Google-Konto. Danach lädt Riegel den Verlauf aller Geräte alle 10 Minuten als Textdatei je Tag in einen Ordner deines Google Drive. So hast du ihn auf jedem Gerät und kannst ihn mit anderen Programmen auswerten; der [Aufbau](#aufbau-der-datei) ist einfach gehalten.

### Einmal einrichten: dein Zugang bei Google

Riegel bringt keinen Zugang zu Google mit. Du legst einmal einen eigenen an, das dauert etwa 10 Minuten:

1. [console.cloud.google.com](https://console.cloud.google.com/) öffnen, mit deinem Google-Konto anmelden und ein neues Projekt „Riegel“ anlegen.
2. Oben in der Suche „Google Drive API“ eingeben und **Aktivieren** klicken.
3. **Google Auth Platform** öffnen (früher „OAuth-Zustimmungsbildschirm“) und **Jetzt starten** klicken: App-Name „Riegel“, deine E-Mail als Support- und Kontaktadresse, Zielgruppe **Extern**.
4. Unter **Zielgruppe** auf **App veröffentlichen** klicken und bestätigen. Der Status heißt dann „In Produktion“. Ohne diesen Schritt beendet Google die Verbindung nach 7 Tagen. Riegel fragt nur nach Dateien, die es selbst anlegt; dafür prüft Google die App nicht.
5. Unter **Clients** auf **Client erstellen** klicken: Anwendungstyp **Desktop-App**, Name „Riegel“. Client-ID und Clientschlüssel kopieren. Den Schlüssel zeigt Google nur einmal.
6. In Riegel unter **Verlauf › Verlauf einstellen › Google Drive** Client-ID und Clientschlüssel einfügen und **Speichern**.
7. Den Namen des Ordners wählen (Vorgabe „Verlauf“), dein Passwort eingeben und **Mit Google verbinden** klicken. Bei Google dein Konto wählen und den Zugriff auf Google Drive erlauben. Danach bist du zurück in Riegel, und die Karte zeigt Konto, Ordner und den letzten Abgleich.

Die Dateien heißen `riegel-verlauf-JJJJ-MM-TT.txt`.

### Was du wissen solltest

- **Nur eigene Dateien:** Riegel darf nur Dateien und Ordner sehen und ändern, die es selbst angelegt hat. Den Rest deines Google Drive sieht es nicht. Deshalb legt Riegel den Ordner selbst an; einen vorhandenen kann es nicht nutzen.
- **Wann Riegel hochlädt:** kurz nach dem Start, danach alle 10 Minuten und auf **Jetzt hochladen**. Heute und gestern jedes Mal, ältere Tage nur, wenn sie sich geändert haben. Den Ordner benennst du in Riegel um. Liegt er im Papierkorb, legt Riegel einen neuen an und lädt alle Tage neu hoch.
- **Löschen:** Google Drive folgt dem Verlauf in Riegel. Was durch die Frist oder „Ganzen Verlauf löschen“ wegfällt, löscht Riegel beim nächsten Abgleich auch dort. Ist der Verlauf aus, kommt nichts Neues dazu. Was ein anderes Programm schon übernommen hat, löschst du dort.
- **Trennen** verlangt dein Passwort. Die Dateien bleiben dann in Google Drive, und Riegel ändert dort nichts mehr. Den Zugang widerruft Riegel bei Google. Ein anderes Google-Konto verbindest du, indem du trennst und neu verbindest.
- **Gespeichert** werden Client-ID, Clientschlüssel und der dauerhafte Zugang im Datenordner von Riegel, lesbar nur für SYSTEM, Administratoren und den Webfilter. Die Oberfläche zeigt sie nicht.
- **Ins Internet:** Solange Riegel verbunden ist, spricht es mit `oauth2.googleapis.com` und `www.googleapis.com`. Sonst schickt Riegel den Verlauf nirgendwohin.
- **Fehler** zeigt die Karte, etwa wenn die Google Drive API nicht aktiviert ist oder Google die Verbindung beendet hat. Dann neu verbinden. Beendet Google die Verbindung oder scheitert das Hochladen seit über 6 Stunden, warnt Riegel auch mit dem roten Punkt im Infobereich und oben auf der Startseite.
- **Teststatus:** Lässt sich die App in der Google Cloud Console nicht veröffentlichen, trag dich unter **Zielgruppe** als Testnutzer ein. Riegel funktioniert dann genauso, aber Google beendet die Verbindung nach 7 Tagen, und beim Verbinden zeigt Google „Google hat diese App nicht überprüft“; dort auf **Weiter** klicken.

## Suchen und Seiten aus deinem Google-Konto

Google weiß, wonach du bei Google und YouTube gesucht hast, welche Videos du angesehen hast und, wenn Chrome synchronisiert, welche Seiten du in Chrome geöffnet hast, auf allen Geräten. Unter **Verlauf › Verlauf einstellen › Suchen und Chrome-Verlauf** holt Riegel das einmal am Tag aus deinem Google-Konto. Es steht dann auf der Seite **Verlauf** beim jeweiligen Tag unter „Aus deinem Google-Konto“ und in der Datei in Google Drive.

### Einmal einrichten

Das setzt den Zugang bei Google aus dem Abschnitt [oben](#einmal-einrichten-dein-zugang-bei-google) voraus.

1. In der Google Cloud Console im Projekt „Riegel“ die **Data Portability API** suchen und **Aktivieren** klicken.
2. **Google Auth Platform › Datenzugriff › Bereiche hinzufügen:** unten bei „Bereiche manuell hinzufügen“ diese drei eintragen, hinzufügen und speichern:
   - `https://www.googleapis.com/auth/dataportability.myactivity.search`
   - `https://www.googleapis.com/auth/dataportability.myactivity.youtube`
   - `https://www.googleapis.com/auth/dataportability.chrome.history`
3. In Chrome auf jedem Gerät mit deinem Google-Konto anmelden und die Synchronisierung einschalten, **ohne eigene Passphrase**. Sonst kann Google den Chrome-Verlauf nicht herausgeben.
4. In deinem Google-Konto unter „Daten und Datenschutz“ die **Web- & App-Aktivitäten** und den **YouTube-Verlauf** eingeschaltet lassen.
5. In Riegel dein Passwort eingeben und **Mit Google verbinden** klicken. Bei Google alle Häkchen setzen und, falls Google fragt, „180 Tage“ wählen. Zeigt Google „Google hat diese App nicht überprüft“, auf **Weiter** klicken.

Das ist eine zweite Anmeldung bei Google neben Google Drive: Google erlaubt diese Daten nicht zusammen mit anderen.

### Was du wissen solltest

- **Wann Riegel holt:** gleich nach dem Verbinden für die letzten 7 Tage, danach einmal am Tag zwischen 1 und 6 Uhr nachts. Google erlaubt nur einen Abruf je 24 Stunden. Neues steht deshalb am nächsten Morgen im Verlauf; erst dann gilt ein Tag in der Datei als vollständig.
- **Was dazukommt:** Suchbegriffe bei Google und YouTube, angesehene Videos mit Kanal, Seiten aus Chrome mit Titel und Adresse, Links, die du aus der Google-Suche geöffnet hast. Von Adressen behält Riegel nur Suchbegriffe und Video-Kennungen; Anmelde- oder Rücksetz-Codes fallen weg.
- **Was fehlt:** Seiten in Safari und Apps wie Instagram oder WhatsApp. Google-Suchen in Safari kommen nur dazu, wenn du dort bei Google angemeldet bist. Eingaben in Formularen holt Riegel nie.
- **Gerät:** Google sagt nicht, auf welchem Gerät du gesucht hast. Die Einträge gelten für dein Konto, über alle Geräte.
- **Löschen und Frist** gelten wie für den übrigen Verlauf. **Trennen** verlangt dein Passwort, setzt die Erlaubnis bei Google zurück und widerruft den Zugang. Was schon geholt ist, bleibt im Verlauf, bis du ihn löschst.
- **Ins Internet:** Riegel spricht dafür mit `dataportability.googleapis.com` und lädt die Daten von `storage.googleapis.com`.
- **Teststatus:** Ist die App in der Google Cloud Console nicht veröffentlicht, endet der Zugriff nach 7 Tagen. Riegel warnt dann mit dem roten Punkt im Infobereich, ebenso wenn das Holen seit über einem Tag scheitert.
- **Noch nicht mit einem echten Konto geprüft.** Google stuft diese Daten als „eingeschränkt“ ein. Für deinen eigenen Zugang mit dir als Testnutzer sollte das gehen. Lehnt Google ab oder liefert Daten, die Riegel nicht lesen kann, sagt es die Karte.

## Aufbau der Datei

Aufbau einer Datei `riegel-verlauf-JJJJ-MM-TT.txt` (UTF-8, Felder durch Tabulator getrennt, Zeiten in Ortszeit des Rechners mit Riegel):

```text
Riegel-Verlauf 1
# Erklärungen
tag	2026-12-22
erstellt	2026-12-22T21:10:00+01:00
vollstaendig	nein
geraet	3f2a…	iPhone Beispiel	ios
besuch	08:14:03	08:31:10	3f2a…	youtube.com	42	u
besuch	08:20:00	08:20:02	3f2a…	instagram.com	3	s
google	08:22:41	suche	google	wetter morgen	-
google	08:23:05	seite	chrome	Wetter Berlin – Beispiel	https://wetter.example/berlin
```

| Zeile | Bedeutung |
| --- | --- |
| `tag` | der Tag |
| `erstellt` | wann Riegel die Datei geschrieben hat, mit Zeitzone |
| `vollstaendig` | `ja`, wenn der Tag vorbei ist, kein Besuch mehr läuft und, falls verbunden, die Daten aus Google für den Tag geholt sind |
| `geraet` | Kennung, Name und Art jedes Geräts unter „Meine Geräte“, ohne geheime Adresse |
| `besuch` | von, bis, Kennung des Geräts, Website, Zahl der Anfragen, Merkmale: `s` gesperrt, `k` kurz geöffnet, `u` unterwegs, `h` Hintergrunddienst, `-` keine. Ist „bis“ kleiner als „von“, endet der Besuch am nächsten Tag. |
| `google` | aus dem Google-Konto: Zeit, Art (`suche`, `youtube-suche`, `video`, `seite`, `aktivitaet`), Quelle (`google`, `youtube`, `chrome`), Suchbegriff oder Titel, Adresse (`-` wenn keine) |

Die angefragten Namen innerhalb einer Website stehen nur in Riegel, nicht in der Datei. Ein Besuch, dessen Gerät nicht mehr unter `geraet` steht, stammt von einem entfernten Gerät.

## Wem du es sagen solltest

Ein Verlauf zeigt viel Privates. Zeichne nur Geräte auf, die du selbst nutzt, oder sag den Menschen, die sie nutzen, dass Riegel festhält, welche Websites sie aufrufen.
