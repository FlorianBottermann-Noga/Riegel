"use strict";

/*
 * Rechtliches und Hinweise: eigene Seiten unter Einstellungen › Info und › Rechtliches.
 * Inhaltlich gilt: Riegel läuft auf dem eigenen Rechner, ohne Clouddienst. Neue
 * Verbindungen ins Internet oder neue gespeicherte Daten gehören hier hinein.
 */

const RECHTSSTAND = "29. Dezember 2026";
const PROJEKTSEITE = "github.com/FlorianBottermann-Noga/Riegel";

function lesetext(...inhalt) {
  return h("article", { class: "lesetext" }, inhalt);
}
const absatz = (...t) => h("p", {}, t);
const titel = (t) => h("h3", { text: t });
const punkte = (...li) => h("ul", {}, li.map((x) => h("li", {}, x)));
const stand = () => h("p", { class: "stand", text: "Stand: " + RECHTSSTAND });
const projektLink = () => h("a", { href: "https://" + PROJEKTSEITE, target: "_blank", rel: "noopener noreferrer", text: PROJEKTSEITE });

function hinweiseText() {
  return lesetext(
    titel("Was Riegel kann"),
    absatz("Riegel antwortet, wenn ein Gerät nach einer Website fragt. Ist sie gesperrt, bekommt das Gerät keine Adresse. Die Seite lädt nicht."),
    titel("Was Riegel nicht kann"),
    absatz("Eine DNS-Sperre ist keine vollständige Zugangssperre. Sie wirkt nicht bei:"),
    punkte(
      "VPN-Apps, iCloud Privat-Relay und fremden DNS-Servern.",
      "„Connectivity Assist“ auf dem iPhone (ab iOS 27).",
      "Seiten, die schon offen sind. Erst schließen, dann neu öffnen.",
      "anderen Browsern als Edge, Chrome, Chromium, Brave und Firefox auf Linux- und Windows-Rechnern.",
      "einem Chromebook, an dem jemand „Sicheres DNS verwenden“ zurückstellt. Mit Family Link geht es dort gar nicht.",
      "einem Android-Gerät, an dem jemand „Privates DNS“ zurückstellt.",
      "einzelnen Webadressen. Die sperrt nur die Browser-Erweiterung."),
    absatz("Im Heimnetz erkennt Riegel Geräte an der IP-Adresse. Gastnetze, NAT und wechselnde Adressen verwischen das."),
    titel("Verlauf"),
    absatz("Der Verlauf zeigt Websites, keine einzelnen Seiten. Die Dauer ist geschätzt. Bei Windows-PCs und dem Linux-Laptop erfasst er nur die Browser."),
    titel("Wenn dieser Rechner aus ist"),
    absatz("Dann laden eingerichtete Geräte keine Seiten. So nimmst du die Einrichtung zurück:"),
    punkte(
      "iPhone und iPad: Einstellungen › Allgemein › VPN und Geräteverwaltung › DNS › „Automatisch“.",
      "Android: Einstellungen › „Privates DNS“ › „Automatisch“.",
      "Linux-Laptop: sudo riegel-browser-entfernen",
      "Windows-PC: Einstellungen › Apps › „Riegel für Browser“ deinstallieren.",
      "Chromebook: „Sicheres DNS verwenden“ ausschalten."),
    titel("Schlüssel und Passwort"),
    absatz("Bewahre den Einrichtungsschlüssel getrennt von diesem Rechner auf, gedruckt oder im Passwort-Manager. Ohne ihn lässt sich keine erweiterte Sperre aufheben."),
    absatz("Schlüssel vergessen? Unter Einstellungen › Einrichtungsschlüssel zeigt Riegel einmal in 30 Tagen einen neuen. Er erscheint nur einmal."),
    absatz("Passwort vergessen? Auf dem Sperrbildschirm oder unter Einstellungen › Passwort „Passwort vergessen?“ wählen und mit dem Einrichtungsschlüssel ein neues festlegen."),
    absatz("Neuer Rechner? Unter Einstellungen › Sicherung und Umzug lädst du alle Daten als eine Datei herunter und auf dem neuen Rechner wieder hoch."),
    titel("Was von außen erreichbar ist"),
    absatz("Die Verwaltung öffnet sich nur auf diesem Rechner. Von außen antwortet Riegel nur dem Filter eingerichteter Geräte, jedes mit eigener geheimer Adresse. Ein entferntes Gerät verliert seine sofort."),
    titel("Filterlisten"),
    absatz("Fertige Listen pflegen andere Menschen. Sie können Seiten übersehen oder zu viel sperren. Riegel prüft jeden neuen Stand vor der Übernahme."));
}

function datenschutzText() {
  return lesetext(
    stand(),
    titel("Kurz gesagt"),
    absatz("Riegel läuft auf deinem Rechner. Weder der Herausgeber noch ein Clouddienst bekommen deine Sperrliste, deine Anfragen oder Angaben über deine Geräte. Riegel hat keine Werbung, keine Nutzungsstatistik und sendet keine Fehlerberichte."),
    titel("Wer verantwortlich ist"),
    absatz("Wer Riegel einrichtet und betreibt, entscheidet, welche Geräte gefiltert werden, und ist dafür verantwortlich. Sag den Menschen, deren Geräte du filterst, dass Riegel ihre Namensanfragen beantwortet und was es dabei sieht."),
    titel("Was auf diesem Rechner gespeichert wird"),
    punkte(
      "Deine Sperrliste mit Regeln, Ausnahmen und Einstellungen.",
      "Das Adminpasswort und der Einrichtungsschlüssel. Beide liegen nur als Prüfwert vor, nicht im Klartext.",
      "Eingerichtete Geräte mit Name, Art und geheimer Adresse.",
      "Dein DuckDNS-Name und -Token sowie das Zertifikat für den Zugang von unterwegs.",
      "Der Verlauf, wenn du ihn einschaltest (siehe unten).",
      "Ein Protokoll des Riegel-Dienstes: Start, Fehler, Pausen, geänderte Einstellungen und eingerichtete Geräte. Welche Websites gesperrt sind oder aufgerufen werden, steht nicht darin. Es bleibt klein, Altes fällt weg."),
    absatz("Alles liegt im Datenordner von Riegel: unter Windows in „C:\\ProgramData\\SlowAutomatics Infrastructure“, unter Linux in „/var/lib/sainfra“."),
    absatz("Unter Einstellungen › Sicherung und Umzug lädst du all das auf Wunsch als eine Datei herunter, ohne das Protokoll. Sie ist mit deinem Passwort verschlüsselt. Wo du sie aufbewahrst, entscheidest du; Riegel schickt sie nirgendwohin."),
    titel("Was nur im Arbeitsspeicher liegt"),
    absatz("Diese Angaben verschwinden, wenn Riegel neu startet:"),
    punkte(
      "Zähler: wie viele Anfragen kamen und wie viele gesperrt wurden.",
      "Für eingerichtete Geräte: wann die letzte Anfrage kam, ob über das Heimnetz oder von unterwegs, und wie viele."),
    titel("Verbindungen ins Internet"),
    punkte(
      h("span", {}, h("strong", { text: "DNS-Anbieter." }), " Erlaubte Namen fragt Riegel bei einem DNS-Anbieter nach, voreingestellt Quad9 (Schweiz). Der Anbieter sieht den Namen und die Adresse deines Anschlusses, nicht die einzelner Geräte."),
      h("span", {}, h("strong", { text: "DuckDNS," }), " nur wenn du es einträgst. Riegel meldet dort mit deinem Token die aktuelle Adresse deines Anschlusses und für das Zertifikat kurz einen Prüfeintrag."),
      h("span", {}, h("strong", { text: "Let's Encrypt," }), " nur wenn der Zugang von unterwegs an ist. Riegel beantragt dort ein Zertifikat für deinen DuckDNS-Namen. Zertifikate werden öffentlich protokolliert; dein DuckDNS-Name ist dadurch einsehbar, deine Geräte und Sperren nicht."),
      h("span", {}, h("strong", { text: "Filterlisten," }), " nur wenn du sie nutzt. Riegel lädt sie von GitHub (raw.githubusercontent.com)."),
      h("span", {}, h("strong", { text: "Google Drive," }), " nur wenn du Riegel unter Verlauf › Verlauf einstellen mit Google verbindest. Riegel lädt dann den Verlauf in einen Ordner deines Google Drive (oauth2.googleapis.com, www.googleapis.com)."),
      h("span", {}, h("strong", { text: "Google-Konto," }), " nur wenn du dort „Suchen und Chrome-Verlauf“ verbindest. Riegel holt dann einmal am Tag deine Suchen, deinen YouTube-Verlauf und deinen Chrome-Verlauf (dataportability.googleapis.com, storage.googleapis.com)."),
      "Im Heimnetz fragt Riegel deinen Router nach Modell und Adresse, um lokale Namen wie fritz.box weiterzuleiten. Das bleibt im Heimnetz."),
    absatz("Klickst du unter Einstellungen › Aktualisieren auf „Jetzt aktualisieren“, fragt Riegel GitHub nach der neuesten Version und lädt sie auf Wunsch von dort (api.github.com, github.com). GitHub sieht dabei die Adresse deines Anschlusses und deine Version von Riegel."),
    absatz("Von selbst sucht Riegel nicht nach Updates und baut keine weiteren Verbindungen auf."),
    titel("Meine Geräte"),
    absatz("Mit Profil oder Einrichtung fragen diese Geräte Namen verschlüsselt bei deinem Rechner nach, auch unterwegs. Riegel sieht dabei die angefragten Namen und die Internetadresse, von der das Gerät gerade kommt, und behandelt sie wie oben beschrieben."),
    absatz("Android-Geräte nennen beim Verbindungsaufbau ihren eigenen Namen unverschlüsselt. Wer das Netz mitliest, kann ihn sehen. Der Name öffnet nur den Filter, nicht die Verwaltung. Im Zertifikat steht er nicht."),
    titel("Verlauf"),
    absatz("Der Verlauf ist anfangs aus. Schaltest du ihn unter Verlauf › Verlauf einstellen ein, speichert Riegel für jedes Gerät unter „Meine Geräte“, welche Websites es wann aufgerufen hat: Website, Anfang und Ende eines Besuchs, Zahl der Anfragen, ob gesperrt und ob unterwegs. Einzelne Seiten, Titel, Suchbegriffe und Inhalte sieht Riegel nicht."),
    absatz("Er liegt nur auf diesem Rechner, eine Datei je Tag im Ordner „verlauf“. Was älter als die gewählte Frist von 3, 6, 9 oder 12 Monaten ist, löscht Riegel von selbst. „Ganzen Verlauf löschen“ entfernt alles sofort. Ansehen lässt er sich nur mit deinem Passwort."),
    absatz("Verbindest du Riegel mit Google, lädt Riegel den Verlauf aller Geräte alle 10 Minuten als Textdatei je Tag in einen Ordner deines Google Drive. Riegel sieht dort nur die Dateien, die es selbst angelegt hat. Für die Verbindung speichert Riegel deinen Zugang bei Google und die E-Mail-Adresse deines Kontos im Datenordner. Was durch die Frist oder das Löschen wegfällt, löscht Riegel auch in Google Drive. Nach dem Trennen bleiben die Dateien dort, bis du sie löschst."),
    absatz("Verbindest du außerdem „Suchen und Chrome-Verlauf“, holt Riegel einmal am Tag aus deinem Google-Konto, wonach du bei Google und YouTube gesucht hast, welche Videos du angesehen und welche Seiten du in Chrome geöffnet hast: Zeit, Suchbegriff oder Titel und Adresse. Von Adressen behält Riegel nur Suchbegriffe und Video-Kennungen. Das steht im Verlauf, auch in Google Drive, und folgt derselben Frist. Nach dem Trennen bleibt, was schon geholt ist, bis du den Verlauf löschst."),
    absatz("Für die Dateien in Google Drive gelten die Bedingungen von Google. Gibst du sie an ein anderes Programm weiter, löschst du sie auch dort."),
    absatz("Nutzen andere Menschen eines dieser Geräte, hole vorher ihre ausdrückliche Einwilligung ein. Riegel fragt beim Einschalten danach, prüfen kann es das nicht."),
    titel("Browser-Erweiterung"),
    absatz("Die Erweiterung holt nur die Regeln von deinem Riegel-Rechner und speichert sie im Browser. Besuchte Seiten meldet sie nicht."),
    titel("Löschen"),
    absatz("Ein entferntes Gerät verliert seine geheime Adresse sofort. Den Verlauf löschst du unter Verlauf › Verlauf einstellen › „Ganzen Verlauf löschen“. Wer Riegel deinstalliert und den Datenordner löscht, entfernt alle gespeicherten Daten."),
    titel("Fragen"),
    absatz("Zu deinen gespeicherten Daten kann nur Auskunft geben, wer dieses Riegel betreibt. Der Herausgeber hat keinen Zugriff darauf. Fragen zum Programm: ", projektLink(), "."));
}

function nutzungsText() {
  return lesetext(
    stand(),
    absatz("Riegel ist ein Webfilter für die eigenen Geräte. Herausgeber ist Florian Bottermann-Noga, erreichbar über ", projektLink(), ". Welche Rechte du hast, regelt die Lizenz (Punkt 7). Diese Seite erklärt, was bei der Nutzung zu beachten ist."),
    titel("1. Was Riegel ist"),
    absatz("Riegel ist ein Programm, das du selbst auf deinem Rechner betreibst. Es beantwortet Namensanfragen deiner Geräte und sperrt dabei die Websites, die du festlegst. Riegel ist kein Onlinedienst; der Herausgeber betreibt keine Server dafür."),
    titel("2. Grenzen des Filters"),
    absatz("Eine DNS-Sperre ist keine vollständige Zugangssperre. VPN-Apps, andere DNS-Server, direkte IP-Adressen und zwischengespeicherte Adressen können sie umgehen. Was sie im Einzelnen nicht kann, steht unter „Hinweise“. Riegel ersetzt nicht, mit den Menschen zu reden, deren Geräte du filterst."),
    titel("3. Deine Verantwortung"),
    punkte(
      "Du entscheidest, was gesperrt wird und für wen.",
      "Filtere nur Geräte und Netze, für die du zuständig bist, und sag den Betroffenen Bescheid.",
      "Schalte den Verlauf nur mit ausdrücklicher Einwilligung aller Betroffenen ein. Heimliche Überwachung kann strafbar sein.",
      "Bewahre Passwort und Schlüssel sicher auf. Ohne Einrichtungsschlüssel lassen sich erweiterte Sperren nicht aufheben. Einen neuen gibt es höchstens alle 30 Tage.",
      "Halte den Rechner, auf dem Riegel läuft, auf aktuellem Stand."),
    titel("4. Dienste anderer"),
    absatz("Für einzelne Funktionen nutzt Riegel Dienste anderer Anbieter: deinen DNS-Anbieter, DuckDNS, Let's Encrypt, GitHub für Filterlisten und, wenn du es verbindest, Google. Für sie gelten deren Bedingungen. Wenn du den Zugang von unterwegs einschaltest, stimmst du der Vereinbarung von Let's Encrypt für Zertifikatsinhaber zu."),
    titel("5. Gewährleistung und Haftung"),
    absatz("Riegel wird kostenlos und ohne Gewähr bereitgestellt. Es gibt keine Zusage, dass jede gewünschte Seite gesperrt wird oder jede erlaubte erreichbar bleibt. Soweit gesetzlich zulässig, ist die Haftung ausgeschlossen. Unberührt bleibt die Haftung für Vorsatz und grobe Fahrlässigkeit, für Schäden an Leben, Körper oder Gesundheit und nach dem Produkthaftungsgesetz."),
    titel("6. Deine Daten"),
    absatz("Riegel speichert alles auf deinem Rechner. Was genau, steht unter „Datenschutz“."),
    titel("7. Rechte und Lizenz"),
    absatz("Riegel steht unter der PolyForm Noncommercial License 1.0.0. Verbindlich ist ihr englischer Text in der Datei „LICENSE“. Kurz gesagt:"),
    punkte(
      "Erlaubt sind private Nutzung, gemeinnützige Organisationen, Schulen, Hochschulen und Behörden. Sie dürfen Riegel nutzen, ändern und unter derselben Lizenz weitergeben.",
      "Nicht erlaubt ist kommerzielle Nutzung, etwa Riegel zu verkaufen, in ein bezahltes Angebot einzubauen oder in einem Unternehmen einzusetzen. Dafür braucht es vorher eine eigene Erlaubnis des Herausgebers. Anfragen an mail@bottermann-noga.com."),
    absatz("Bausteine anderer gelten unter ihren eigenen Lizenzen, siehe „Lizenzen“."),
    titel("8. Änderungen"),
    absatz("Mit einer neuen Version von Riegel können sich diese Hinweise und die Lizenz ändern. Es gilt der Stand, der in deiner Version oben angegeben ist."));
}

function lizenzenText() {
  const baustein = (name, lizenz, wofuer) => h("div", { class: "zeile" },
    h("div", { class: "zeile-text" }, h("strong", { text: name }), h("small", { text: wofuer })),
    h("div", { class: "zeile-wert", text: lizenz }));
  return lesetext(
    titel("Riegel"),
    h("div", { class: "zeilen" },
      baustein("Riegel", "PolyForm Noncommercial 1.0.0", "© 2026 Florian Bottermann-Noga")),
    titel("Im Programm enthalten"),
    h("div", { class: "zeilen" },
      baustein("Go und seine Standardbibliothek", "BSD-3-Clause", "Programmiersprache und Grundfunktionen"),
      baustein("github.com/miekg/dns", "BSD-3-Clause", "Namensauflösung"),
      baustein("github.com/kardianos/service", "zlib", "Windows-Dienst und Systemdienste"),
      baustein("golang.org/x/crypto", "BSD-3-Clause", "Passwort-Prüfwerte und Zertifikate von Let's Encrypt"),
      baustein("golang.org/x/net und golang.org/x/sys", "BSD-3-Clause", "Netzwerk und Betriebssystem"),
      baustein("rsc.io/qr", "BSD-3-Clause", "QR-Codes für die Einrichtung der Geräte")),
    titel("Nur wenn du sie nutzt"),
    h("div", { class: "zeilen" },
      baustein("HaGeZi DNS Blocklists", "GPL-3.0", "Fertige Filterlisten, von GitHub geladen")),
    absatz("Den Lizenztext von Riegel enthält das Programmpaket als Datei „LICENSE“, die der Bausteine im Ordner „lizenzen“. Schriften liefert dein Betriebssystem; Symbole und Zeichen sind für Riegel gezeichnet."));
}
