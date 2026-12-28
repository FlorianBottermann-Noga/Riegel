package main

import (
	"errors"
	"html"
	"net/http"
	"regexp"
	"strings"
)

// Android-Smartphones und -Tablets bringen die Einstellung „Privates DNS“ mit: DNS über TLS
// (RFC 7858) auf Port 853 zu einem Namen, den man selbst einträgt. Jedes Android-Gerät bekommt
// dafür einen eigenen Namen <Kennung>.<DuckDNS-Name>. Den Namen sieht ein Netz unterwegs beim
// Verbindungsaufbau (SNI); er öffnet nur den Filter, nicht die Verwaltung, und ein entferntes Gerät
// verliert ihn sofort. Unter /a/<Code> zeigt Riegel kurzzeitig eine Seite mit dem Namen zum
// Kopieren. Wie beim Chromebook kann jeder die Einstellung am Gerät wieder zurückstellen.

// reSichererDoTName: nur Kleinbuchstaben, Ziffern und Punkte, damit der Name gefahrlos in der
// Seite steht.
var reSichererDoTName = regexp.MustCompile(`^[a-z0-9]{10}\.[a-z0-9-]+(\.[a-z0-9-]+)+$`)

// neueDoTKennung zieht den eigenen Teil des Namens, kurz genug zum Abtippen.
func neueDoTKennung() (string, error) { return neuerDoHCode() }

// dohAndroidAdresse ist der kurzlebige Link zur Einrichtungsseite, auch als QR-Code.
func dohAndroidAdresse(host string, port int, code string) string {
	return dohBasis(host, port) + dohAndroidPfad + code
}

// dohAndroidSeite erzeugt die Seite für genau ein Android-Gerät.
func dohAndroidSeite(host string, g DoHGeraet) ([]byte, error) {
	name := dohDoTName(host, g)
	if !g.istAndroid() || !reSichererDoTName.MatchString(name) {
		return nil, errors.New("unerwarteter Name")
	}
	s := strings.ReplaceAll(dohAndroidVorlage, "@DOTNAME@", name)
	s = strings.ReplaceAll(s, "@NAME@", html.EscapeString(g.Name))
	s = strings.ReplaceAll(s, "@STIL@", dohSeiteStil)
	return []byte(strings.ReplaceAll(s, "@SKRIPT@", dohSeiteSkript)), nil
}

func schreibeAndroidSeite(rw http.ResponseWriter, host string, g DoHGeraet) error {
	seite, err := dohAndroidSeite(host, g)
	if err != nil {
		return err
	}
	schreibeEinrichtungsseite(rw, seite)
	return nil
}

const dohAndroidVorlage = `<!DOCTYPE html>
<html lang="de">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<meta name="color-scheme" content="light dark">
<title>Riegel für dieses Gerät</title>
<style>@STIL@</style>
</head>
<body>
<main>
<p class="marke">Riegel</p>
<h1>Riegel für „@NAME@“</h1>
<p>Mit dieser Einstellung fragt das Gerät Namen bei Riegel zu Hause nach, im WLAN und unterwegs. Gesperrte Seiten lädt es dann nicht.</p>
<ol>
<li><strong>Namen kopieren</strong>
<div class="zeile"><input id="adresse" readonly value="@DOTNAME@" aria-label="Name für Privates DNS" spellcheck="false"><button id="kopieren" type="button">Kopieren</button></div>
<p id="kopiert" class="klein" role="status"></p></li>
<li><strong>Einstellungen öffnen</strong> und oben nach „Privates DNS“ suchen.</li>
<li><strong>„Hostname des privaten DNS-Anbieters“ wählen,</strong> den Namen einfügen und speichern.</li>
<li><strong>Prüfen:</strong> eine Seite öffnen, zum Beispiel wikipedia.org. Lädt sie, ist das Gerät eingerichtet.</li>
</ol>
<p class="klein">Lädt das Gerät keine Seiten mehr, etwa weil der Rechner zu Hause aus ist: „Privates DNS“ auf „Automatisch“ stellen.</p>
<p class="klein">Dieser Name gehört nur zu diesem Gerät. Bitte die Seite danach schließen.</p>
</main>
<script>@SKRIPT@</script>
</body>
</html>
`
