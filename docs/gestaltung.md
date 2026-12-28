# Gestaltung

Riegel hat ein eigenes, ruhiges Gestaltungssystem: neutrale Grautöne, ein Akzent in Riegel-Blau und eine klare Ordnung, wie man sie von aktuellen Apps für Router, Passwörter oder Familienfilter kennt. Die ganze Gestaltung steht in einer Datei: `web/riegel.css`. Neue Oberflächen nutzen nur deren Variablen und Bausteine, keine eigenen Farben.

## Grundsätze

- **Alles zu einer Sache an einem Ort.** Geräte richtet man unter „Geräte“ ein, nicht in den Einstellungen. Die Verlaufseinstellungen stehen beim Verlauf. In den Einstellungen bleibt nur, was zu Riegel selbst gehört.
- **Eine Spalte, eine Achse.** Jede Seite steht in einer Spalte in der Mitte (`--inhalt`, 800 Pixel). Seitenkopf, Tafeln und Listen haben dieselbe Breite und Kante.
- **Ein Hauptknopf je Bereich.** Blau ist die wichtigste Handlung. Alles andere ist ein ruhiger Knopf. Gefährliches steht ganz unten in einer eigenen Tafel mit rotem Rand.
- **Knöpfe in der Zeile ihrer Felder.** Ein Knopf steht rechts neben den Feldern, die er abschickt, auf ihrer Höhe. Wird es zu eng, rutscht er rechtsbündig darunter. Knöpfe ohne Felder stehen ebenfalls rechts.
- **Listen statt Aufklapper.** Eine Übersicht zeigt Zeilen mit Symbol, Name, einem kurzen Satz und dem Zustand als Pille. Ein Klick führt auf eine eigene Seite mit „‹ Zurück“. Jede Seite hat eine eigene Adresse.
- **Kurze Sätze, du-Form.** Ein Titel und höchstens ein Satz Erklärung.
- **Ein Wort für eine Sache.** Eine Sperre ist „Normal“ oder „Erweitert“, überall. Das Feld für das Passwort heißt immer „Passwort“.
- **Erfolg kurz, Fehler am Ort.** Was geklappt hat, meldet eine kurze Einblendung unten (`toast`). Ein Fehler steht unter dem Formular, das ihn ausgelöst hat, und bleibt stehen.
- **Schalter gelten sofort, Formulare mit „Speichern“.** Ein einzelner Schalter oder eine Auswahl wirkt beim Umlegen. Wo Textfelder dazugehören, gilt erst der Knopf.
- **Rückfragen nur, wo etwas verloren geht oder fest wird.** Entfernen, Löschen und Aufheben fragen mit rotem Knopf; der Fokus steht auf „Abbrechen“. „Erweitert sperren“ fragt mit blauem Knopf, weil es sich danach nur mit dem Schlüssel ändern lässt.

## Farben

- **Flächen:** ein heller, kühler Grund (`--bg`) und weiße Tafeln (`--surface`). Im Dunkeln dieselbe Ordnung in dunklem Grau.
- **Akzent:** Riegel-Blau (`--accent`, `#2f5be0`) für den Hauptknopf, Verweise, den gewählten Reiter und das Zeichen.
- **Zustände:** Grün (`--safe`) nur für „Schutz aktiv“, Bernstein (`--warn`) für Vorsicht und Pausen, Rot (`--danger`) für „aus“ und Gefahr. Jede hat eine zarte Fläche (`--safe-soft` usw.) für Pillen und Hinweise.
- Hell und dunkel folgen dem Betriebssystem (`prefers-color-scheme`). Es gibt keinen eigenen Umschalter.

## Aufbau

- **Kopfleiste** (oben, bleibt beim Scrollen stehen): links das Zeichen auf der blauen Kachel und „Riegel“. Daneben die vier Reiter **Webfilter**, **Geräte**, **Verlauf** und **Einstellungen**; der gewählte ist unterstrichen. Rechts:
  - die **Zustandspille**: grün „Schutz aktiv“, Bernstein „Pausiert bis 14:30 Uhr“, rot „Filter aus“. Ein Klick führt zu „Dieser Rechner“.
  - **Pausieren** oder **Pause beenden**, auf jeder Seite.
  - das Schloss **Riegel sperren**.
- **Seitenkopf:** Titel (`h1`) und ein Satz, rechts höchstens eine Handlung, etwa „Gerät hinzufügen“. Unterseiten haben darüber „‹ Geräte“, „‹ Verlauf“ oder „‹ Einstellungen“ und auf Geräteseiten ein großes Symbol.
- **Webfilter** (Startseite): Tafel „Website sperren“ mit geteiltem Knopf (der Pfeil öffnet „Erweiterte Sperre“) und „Optionen“, darunter die Sperrliste. Ist sie offen, folgen „Immer erlauben“ und „Weitere Werkzeuge“ (Dienste und Gruppen, „Warum ist eine Website gesperrt?“, Filterlisten, Browser-Erweiterung, Korrekturen), jede Zeile klappt an Ort und Stelle auf. Ein Klick auf den Namen einer Sperre öffnet „Sperre verwalten“ mit allen Handlungen als Liste.
- **Geräte:** oben „Meine Geräte“ als Liste, darunter „Zu Hause und unterwegs“ mit „Dieser Rechner“, „Heimnetz“ und „Zugang von unterwegs“. Unterseiten:
  - `#/geraete/neu` Gerät hinzufügen (Art als Kachel, dann Name und Knopf),
  - `#/geraete/<id>` ein Gerät mit Zustand, Einrichtung (QR-Code, Befehl oder Link) und „Gerät entfernen“,
  - `#/geraete/rechner`, `#/geraete/heimnetz`, `#/geraete/zugang`.
- **Verlauf:** Tag und Gerät, darunter vier Kennzahlen, die meistbesuchten Websites, „Aus deinem Google-Konto“ und die Besuche. `#/verlauf/einstellungen` enthält Aufzeichnen, Frist, Google und „Ganzen Verlauf löschen“.
- **Einstellungen:** eine gruppierte Liste (Sicherheit, Geräte und Verlauf, Info, Rechtliches) mit Unterseiten. Ganz unten stehen Version und Commit.
- **Handy (unter 760 Pixel):** Die Reiter wandern in eine Leiste unten mit Symbol und Wort. Knöpfe der Kopfleiste zeigen nur ihr Symbol. Unter 420 Pixel zeigt die Zustandspille nur die Farbe; der Satz steht im Titel. Felder haben 16 Pixel Schrift, damit das iPhone beim Antippen nicht vergrößert.
- **Alte Adressen** wie `#/einstellungen/unterwegs` führen auf die neuen Seiten (`ALTE_WEGE` in `web/app.js`). Das Symbol im Infobereich älterer Versionen öffnet sie weiter.

## Schrift

- Text: „Segoe UI Variable Text“, sonst die Systemschrift (San Francisco, Roboto).
- Überschriften und Wortmarke: „Segoe UI Variable Display“ in halbfetter Stärke.
- Befehle und Schlüssel: „Cascadia Mono“, sonst die Festbreitenschrift des Systems.
- Riegel liefert keine Schriften mit.

## Zeichen und Symbole

- **Das Zeichen** ist eine schmale, gewölbte Tür. Aus ihrer Kante ragt ein Schiebe-Riegel. In der App steht es als weiße Linie auf einer blauen Kachel (`.logo-kachel`). Die Quelle ist `web/icon.svg`.
- `werkzeuge/symbole.mjs` erzeugt daraus die App-Symbole (weiß auf Blau, randlos für iPhone und Android), das Symbol der Browser-Erweiterung, das Startmenü-Symbol und die Symbole für den Infobereich. Im Infobereich bleibt das Zeichen eine Linie ohne Grund in Graustufen, wie die Symbole von Windows. Braucht etwas Aufmerksamkeit, trägt es dort oben rechts einen Punkt in der Warnfarbe.
- **Symbole** stehen im 24er-Raster mit einer Linie von 1,5, runden Enden und ohne Flächen. Sie sind für Riegel gezeichnet und stehen in `IKONEN` in `web/app.js`. Jede Geräteart hat ihr Symbol (`ART_SYMBOL`).

## Bausteine

- **Seitenkopf:** `seitenkopf({ titel, text, zurueck, aktion, symbol })` in `web/app.js`.
- **Gruppen und Listen:** `gruppeTitel(text)` über einer `.tafel.tafel-liste`. Darin `ul.liste` mit `listenZeile({ href, symbol, titel, text, ende })`. Am Handy rutscht die Pille unter den Text.
- **Handlungen in einem Fenster:** dieselbe Zeile als Knopf (`button.listen-zeile` in `ul.aktions-liste`), mit Symbol, Name und einem Satz. Was etwas entfernt, steht unten in Rot (`.gefahr`).
- **Aufklappen an Ort und Stelle:** `details.werkzeug` für die Zeilen unter „Weitere Werkzeuge“, `details.filter-section` für eine Anleitung oder Einzelheiten innerhalb einer Tafel.
- **Pille:** `pille([text, art])` mit `data-art` `an`, `warn` oder `aus`. Die Zustandspille im Kopf ist `.status-pille`.
- **Tafeln:** `.tafel` mit `.tafel-kopf` (Symbol, Titel, ein Satz, rechts optional eine Handlung), gebaut mit `karte(...)` oder `tafelKopf(...)`. `.tafel-gefahr` für Entfernen und Löschen, `.tafel-verweis` für einen Verweis unten.
- **Kennzahlen:** `dl.kennzahlen` mit `.kennzahl` (Zahl groß, Wort klein), vier nebeneinander, am Handy zwei.
- **Leerer Zustand:** `.leer` mit Symbolkachel, kurzer Zeile und einem Knopf.
- **Knöpfe:** `.btn` (ruhig), `.btn-primary` (blau), `.btn-danger` (ruhig mit roter Schrift, öffnet eine Rückfrage), `.btn-gefahr` (rot gefüllt, bestätigt sie), `.btn-small`. Mit Symbol baut sie `knopfMit(text, symbol)`. Reine Symbolknöpfe nutzen `symbolKnopf` und tragen ihren Namen als `aria-label` und `title`. Ein Verweis, der etwas im selben Fenster tut, ist ein `.link-knopf` („Passwort vergessen?“).
- **Feldzeile:** `feldzeile(...)` hält Felder und den Knopf in einer Zeile; `.aktionen` steht immer rechtsbündig.
- **Hinweise:** `.notice` mit Punkt, dazu `.notice-warn` und `.notice-error`; mit Knopf als `.hinweis-zeile`. Fehler zeigt `.meldung` unter dem Formular, Bestätigungen `toast(...)`. Die Einblendung liegt als Popover über jedem Fenster.
- **Geteilter Knopf:** `.split` mit `.split-haupt` und `.split-pfeil`; das Menü schließt mit Escape, Klick daneben oder der Wahl.
- **Fenster:** `dialog.sheet`, am Handy als Blatt von unten. Abbrechen und Bestätigen stehen rechts. Rückfragen baut `frage({ titel, text, knopf, aktion, gefahr })`. Wer die Seite wechselt, schließt offene Fenster.
- **Erlaubnisliste, Ausnahmen, Kurz erlauben:** `erlaubnisEditor` in `web/erlaubnis.js` und die `.wf-*`-Bausteine der Sperrliste.

## Barrierefreiheit

- Jede Seite hat genau eine Hauptüberschrift (`#seitentitel`). Die Navigationen heißen „Hauptnavigation“ (Reiter), „Bereiche“ (Leiste unten) und „Einstellungsbereiche“. Der Fenstertitel nennt die Seite, etwa „Dieser Rechner · Geräte · Riegel“.
- Fokus ist immer sichtbar (blauer Ring). Ziele zum Antippen sind mindestens 36 Pixel hoch.
- Nach einem Seitenwechsel steht der Fokus auf dem Titel der Seite. Zeichnet sich eine Seite neu, bleibt er auf demselben Element (`ersetze` in `web/app.js`).
- `prefers-reduced-motion` schaltet Übergänge ab, `forced-colors` (hoher Kontrast unter Windows) zeigt Zustände in Systemfarben.
- Die Browserprüfungen der CI messen bei 320 bis 1920 Pixel Breite, ob eine Seite seitlich überläuft und ob die Leiste unten etwas verdeckt.
