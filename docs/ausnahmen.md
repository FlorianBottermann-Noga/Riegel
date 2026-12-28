# Ausnahmen und Erlaubnisliste

Manchmal muss eine einzelne Adresse erreichbar bleiben, obwohl eine Sperre sie erfasst. Dafür gibt es zwei Wege. Beide stehen auf der Startseite, sobald die Sperrliste mit dem Passwort geöffnet ist. Braucht eine Anmeldung die gesperrte Website selbst, hilft der dritte Weg: [Kurz erlauben](#kurz-erlauben).

## Immer erlauben

Die Liste **„Immer erlauben“** gilt vor allen Sperren, egal ob eine einzelne Sperre, eine Gruppe oder eine Filterliste die Adresse erfasst.

- Adresse eingeben, zum Beispiel `accountscenter.meta.com`. Ein eingefügter Link wird zu seiner Domain.
- **Mit allen Subdomains** erlaubt auch `www.accountscenter.meta.com` und tiefere Namen. Ohne das Häkchen gilt die Erlaubnis nur für genau diesen Namen. `*.beispiel.de` setzt das Häkchen gleich mit.
- Vor dem Speichern zeigt Riegel, welche Sperren die Erlaubnis aufhebt. Erfasst keine Sperre die Adresse, steht das dort auch.
- Erfasst die Adresse eine **erweiterte Sperre**, fragt Riegel nach dem Einrichtungsschlüssel. Das gilt auch für eine gerade ausgeschaltete erweiterte Sperre. Sonst ließe sie sich vorab aushebeln.
- Entfernen braucht keinen Schlüssel, denn danach sperrt Riegel wieder mehr.

### Beispiel: Anmelden, ohne den Dienst zu öffnen

`instagram.com` ist gesperrt, eine Gruppe sperrt außerdem `meta.com` mit allen Subdomains. Die Anmeldung bei einem anderen Dienst läuft über `accountscenter.meta.com`.

1. Unter „Immer erlauben“ `accountscenter.meta.com` eingeben, ohne „Mit allen Subdomains“.
2. Die Vorschau sagt: „Hebt die Sperre „Meta“ für diese Adresse auf.“ Auf **Erlauben** klicken.

Danach klappt die Anmeldung. `instagram.com`, `www.instagram.com`, `meta.com` und alle anderen Subdomains von `meta.com` bleiben gesperrt.

Hängt die Anmeldung weiter, ist meist noch eine Adresse gesperrt. Welche Sperre eine Adresse erfasst, zeigt „Warum ist eine Website gesperrt?“ unter den weiteren Werkzeugen der Sperrliste (Knopf mit drei Punkten). Jede Erlaubnis öffnet ein Stück des Dienstes: nur so viel erlauben wie nötig.

Manche Anmeldungen führen über die gesperrte Website selbst. Bei Meta-Diensten wie meta.ai springt die Anmeldung zum Beispiel über `www.instagram.com/aymh/…`. Eine DNS-Sperre sieht nur den Namen, nicht den Pfad: `www.instagram.com` zu erlauben hieße, Instagram ganz zu öffnen. Dafür gibt es [Kurz erlauben](#kurz-erlauben).

## Ausnahmen einer Sperre

Eine **Ausnahme** gibt eine Adresse nur in ihrer eigenen Sperre frei. Andere Sperren, die dieselbe Adresse erfassen, gelten weiter.

- In der Sperrliste auf den Namen der Sperre klicken, dann **Ausnahmen**.
- Adresse eingeben, auf Wunsch mit allen Subdomains, dann **Hinzufügen**. Die Vorschau warnt, wenn die Sperre die Adresse gar nicht erfasst.
- Ausnahmen in einer erweiterten Sperre brauchen den Einrichtungsschlüssel, Entfernen nicht.
- Sperren für einzelne Adressen im Browser kennen nur Ausnahmen mit allen Subdomains.

## Kurz erlauben

Eine Sperre für eine ganze Website lässt sich jeden Tag ein paar Minuten lang öffnen, etwa für eine Anmeldung. Danach sperrt Riegel von selbst wieder.

- **Einstellen:** Beim Sperren oder unter Sperrliste › Name der Sperre › Bearbeiten in den Optionen **Kurz erlauben** wählen: Nein, 5, 10, 15, 30 oder 60 Minuten am Tag. Neue und bisherige Sperren stehen auf „Nein“.
- **Öffnen:** Sperrliste › Name der Sperre › **Kurz öffnen**. Die Website ist dann auf allen Geräten erreichbar, bis die Minuten für heute verbraucht sind. In der Sperrliste steht „Offen bis …“.
- **Früher zu:** **Wieder sperren** schließt sofort. Die übrigen Minuten bleiben für heute.
- **Neuer Tag:** Um Mitternacht (Uhr des Rechners mit Riegel) gibt es die Minuten neu. Läuft ein geöffnetes Fenster über Mitternacht, bleibt es wie zugesagt offen; der Teil nach Mitternacht zählt aber schon für den neuen Tag.
- **Schutz:** Mehr Minuten für eine erweiterte Sperre brauchen den Einrichtungsschlüssel, weniger Minuten nicht. Öffnen und Wieder sperren brauchen nur die geöffnete Sperrliste.
- Nur für ganze Websites, nicht für Gruppen, Filterlisten oder einzelne Adressen im Browser.

### Beispiel: Täglich anmelden, ohne den Dienst offen zu lassen

`instagram.com` ist mit allen Subdomains gesperrt. Die Anmeldung bei meta.ai läuft über `www.instagram.com`.

1. In der Sperrliste auf `instagram.com` klicken, **Bearbeiten**, bei **Kurz erlauben** „5 Minuten am Tag“ wählen und speichern.
2. Zum Anmelden: `instagram.com` › **Kurz öffnen**, anmelden, dann **Wieder sperren**.

`meta.ai` sperrt Riegel ohnehin nicht. Erfasst es doch eine Gruppe oder Filterliste, gehört es unter „Immer erlauben“, mit allen Subdomains.

**Geprüft** ist dieses Beispiel am Rechner mit Riegel, noch nicht an anderen Geräten.

**Grenzen:** Riegel sperrt nur die Namensauflösung. Eine schon offene Seite bleibt nach dem Ende manchmal noch kurz erreichbar, bis der Browser die Verbindung schließt. Antworten gelten höchstens bis zum Ende des Fensters, Browser merken sich Namen aber manchmal etwa eine Minute. Agenten mit Hosts-Datei holen die Richtlinie alle paar Minuten und öffnen deshalb manchmal später.

## Woran du siehst, was gilt

„Warum ist eine Website gesperrt?“ (weitere Werkzeuge der Sperrliste) zeigt für eine Adresse:

- welche Sperren sie erfassen,
- ob ein Eintrag aus „Immer erlauben“ gegriffen hat und welche Sperren er aufhebt,
- welche Sperre sie über ihre eigene Ausnahme freigibt,
- welche Sperre gerade kurz geöffnet ist und bis wann.

## Wie Riegel entscheidet

1. Der **Umgehungsschutz** gilt immer. Adressen, über die sich der Filter umgehen lässt, etwa fremde DNS-Dienste, nimmt „Immer erlauben“ nicht an.
2. **Immer erlauben:** Trifft ein Eintrag zu, ist die Adresse nicht gesperrt.
3. **Sperren mit ihren Ausnahmen:** Eine Sperre greift, wenn sie die Adresse erfasst, keine ihrer Ausnahmen passt und sie nicht gerade kurz geöffnet ist. Eine kurz geöffnete Sperre öffnet nur sich selbst: Erfasst eine andere Sperre dieselbe Adresse, bleibt sie gesperrt.
4. **Weiterleitungen (CNAME):** Zeigt die Antwort eines erlaubten Namens auf eine gesperrte Domain, sperrt Riegel sonst auch den Namen. Bei ausdrücklich erlaubten Namen und Ausnahmen lässt Riegel das. Sonst bliebe zum Beispiel `accountscenter.meta.com` gesperrt, wenn es auf eine Adresse von Facebook zeigt.

Funktionsregeln wie ein eingeschränkter Modus sind keine Sperren. „Immer erlauben“ lässt sie aktiv.

## Wo es wirkt

- **DNS-Filter** für diesen Rechner, das Heimnetz, iPhone, iPad, Android, Chromebook, Linux-Laptop und weitere Windows-PCs.
- **Hosts-Agent** und **NRPT** unter Windows: Riegel überträgt die Liste signiert. Ältere Agenten kennen sie nicht und sperren dann strenger.
- **Browser-Erweiterung:** Sie kennt nur Ausnahmen mit allen Subdomains. Erfasst eine Erlaubnis alle Namen einer Sperre für einzelne Adressen, fällt die Sperre dort weg. Eine Erlaubnis für genau einen Namen in einer Sperre mit Subdomains lässt sich dort nicht genau abbilden. Dann bleibt die Erweiterung strenger als der DNS-Filter.

„Immer erlauben“ gehört zur privaten Sperrliste: Ansehen und Ändern geht nur mit geöffneter Liste. Höchstens 200 Einträge. Wie jede DNS-Sperre ist das keine vollständige Zugangssperre.
