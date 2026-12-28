// Riegel im Infobereich der Windows-Taskleiste: ein kleines Symbol mit „Riegel öffnen“
// und „Riegel beenden“. Der Schutz läuft unabhängig davon in den Diensten SAInfraCore und
// SAInfraAgent; dieses Programm öffnet nur die Oberfläche (docs/infobereich.md).
//
// Diese Datei enthält die Teile ohne Windows-Aufrufe, damit die Tests überall laufen.
package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf16"
)

const standardAdresse = "127.0.0.1:8053"

type optionen struct {
	hintergrund bool   // bei der Anmeldung: nur das Symbol, kein Fenster
	pruefen     bool   // Selbsttest für die CI: Symbole und Fenster anlegen, nichts anzeigen
	web         string // Adresse der lokalen Oberfläche
}

func liesOptionen(args []string) (optionen, error) {
	o := optionen{web: standardAdresse}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--hintergrund":
			o.hintergrund = true
		case "--pruefen":
			o.pruefen = true
		case "--web":
			if i+1 >= len(args) {
				return o, errors.New("--web braucht eine Adresse")
			}
			i++
			o.web = args[i]
		default:
			return o, fmt.Errorf("unbekannte Angabe %q", args[i])
		}
	}
	host, port, err := net.SplitHostPort(o.web)
	if err != nil || port == "" || (host != "localhost" && !istLoopback(host)) {
		return o, fmt.Errorf("--web %q: nur eine Adresse auf diesem Rechner ist erlaubt", o.web)
	}
	return o, nil
}

func istLoopback(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// istRiegelTitel erkennt ein Fenster der Oberfläche am Titel, den web/app.js setzt:
// „Riegel“ oder „… · Riegel“. Browserfenster mit Tabs hängen den Browsernamen an und
// zählen nicht; für sie öffnet „Riegel öffnen“ ein eigenes Fenster.
func istRiegelTitel(t string) bool {
	return t == "Riegel" || strings.HasSuffix(t, " · Riegel")
}

// waehleBild sucht in einer ICO-Datei das kleinste Bild, das mindestens groesse Pixel
// breit ist, sonst das größte. Die Bilder sind PNG-Daten, wie sie CreateIconFromResourceEx
// seit Windows Vista annimmt.
func waehleBild(ico []byte, groesse int) ([]byte, error) {
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[0:]) != 0 || binary.LittleEndian.Uint16(ico[2:]) != 1 {
		return nil, errors.New("keine ICO-Datei")
	}
	anzahl := int(binary.LittleEndian.Uint16(ico[4:]))
	if anzahl == 0 || len(ico) < 6+16*anzahl {
		return nil, errors.New("ICO-Verzeichnis unvollständig")
	}
	beste, besteBreite := -1, 0
	for i := 0; i < anzahl; i++ {
		e := ico[6+16*i:]
		breite := int(e[0])
		if breite == 0 {
			breite = 256
		}
		passt := breite >= groesse
		bestePasst := besteBreite >= groesse
		switch {
		case beste < 0,
			passt && (!bestePasst || breite < besteBreite),
			!passt && !bestePasst && breite > besteBreite:
			beste, besteBreite = i, breite
		}
	}
	e := ico[6+16*beste:]
	laenge := int(binary.LittleEndian.Uint32(e[8:]))
	beginn := int(binary.LittleEndian.Uint32(e[12:]))
	if laenge <= 0 || beginn < 6+16*anzahl || beginn+laenge > len(ico) || beginn+laenge < beginn {
		return nil, errors.New("ICO-Bild liegt außerhalb der Datei")
	}
	return ico[beginn : beginn+laenge], nil
}

// --- Hinweise am Symbol ---

// hinweis ist ein Eintrag aus GET /api/hinweise des Webfilters auf diesem Rechner.
type hinweis struct {
	Art  string `json:"art"`
	Text string `json:"text"`
	Ziel string `json:"ziel"`
}

var hinweisClient = &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{Proxy: nil}}

// holeHinweise fragt den Webfilter auf diesem Rechner. Nur wenn er gar nicht antwortet, kommt
// ein Fehler zurück. Jede andere Antwort, etwa von einer älteren Version ohne Hinweise, gilt
// als erreichbar ohne Hinweis.
func holeHinweise(web string) ([]hinweis, error) {
	res, err := hinweisClient.Get("http://" + web + "/api/hinweise")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	daten, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, nil
	}
	liste, err := liesHinweise(daten)
	if err != nil {
		return nil, nil
	}
	return liste, nil
}

func liesHinweise(daten []byte) ([]hinweis, error) {
	var antwort struct {
		Hinweise *[]hinweis `json:"hinweise"`
	}
	if err := json.Unmarshal(daten, &antwort); err != nil || antwort.Hinweise == nil {
		return nil, errors.New("unerwartete Antwort")
	}
	return *antwort.Hinweise, nil
}

const (
	// Antwortet der Webfilter so lange nicht, zeigt das Symbol eine Warnung. Kürzere Lücken
	// entstehen beim Start des Rechners oder bei einem Update.
	stilleGrenze = 3 * time.Minute
	// Tooltip im Infobereich: höchstens 127 UTF-16-Zeichen.
	tipLaenge = 127
)

// anzeige ist das, was das Symbol zeigen soll.
type anzeige struct {
	warnung bool
	tip     string
	ziel    string // Seite für einen Klick, etwa "geraete/zugang"
}

// waechter entscheidet aus aufeinanderfolgenden Abfragen, was das Symbol zeigt. Ein Hinweis
// erscheint erst, wenn er zweimal hintereinander gemeldet wird; jeder neue Hinweis wird genau
// einmal als Mitteilung gezeigt, bis er verschwindet.
type waechter struct {
	start    time.Time
	erreicht time.Time
	vorher   map[string]bool
	gemeldet map[string]bool
	aktuell  anzeige
}

func neuerWaechter(jetzt time.Time) *waechter {
	return &waechter{start: jetzt, vorher: map[string]bool{}, gemeldet: map[string]bool{}, aktuell: anzeige{tip: "Riegel"}}
}

// abfrage verarbeitet ein Ergebnis. Zurück kommen die neue Anzeige und der Text einer
// Mitteilung ("" für keine).
func (w *waechter) abfrage(jetzt time.Time, liste []hinweis, fehler error) (anzeige, string) {
	if fehler != nil {
		seit := w.start
		if w.erreicht.After(seit) {
			seit = w.erreicht
		}
		if jetzt.Sub(seit) < stilleGrenze {
			return w.aktuell, "" // kurz nicht erreichbar: alles bleibt, wie es ist
		}
		liste = []hinweis{{Art: "dienst", Text: "Riegel antwortet nicht. Ein Neustart des Rechners hilft meist."}}
		w.vorher["dienst"] = true // die Wartezeit ersetzt die zweite Abfrage
	} else {
		w.erreicht = jetzt
	}
	jetztDa := map[string]bool{}
	var zeigen []hinweis
	for _, h := range liste {
		if h.Art == "" || h.Text == "" || jetztDa[h.Art] {
			continue
		}
		jetztDa[h.Art] = true
		if w.vorher[h.Art] {
			zeigen = append(zeigen, h)
		}
	}
	w.vorher = jetztDa
	meldung := ""
	sichtbar := map[string]bool{}
	for _, h := range zeigen {
		sichtbar[h.Art] = true
		if !w.gemeldet[h.Art] && meldung == "" {
			meldung = h.Text
		}
	}
	w.gemeldet = sichtbar
	w.aktuell = anzeige{tip: "Riegel"}
	if len(zeigen) > 0 {
		w.aktuell = anzeige{warnung: true, tip: kuerzeTip("Riegel: " + zeigen[0].Text), ziel: zeigen[0].Ziel}
		if len(zeigen) > 1 {
			w.aktuell.tip = kuerzeTip(fmt.Sprintf("Riegel: %d Hinweise. %s", len(zeigen), zeigen[0].Text))
		}
	}
	return w.aktuell, meldung
}

// kuerzeTip passt einen Text in den Tooltip des Infobereichs.
func kuerzeTip(s string) string {
	if len(utf16.Encode([]rune(s))) <= tipLaenge {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && len(utf16.Encode(r))+1 > tipLaenge {
		r = r[:len(r)-1]
	}
	return strings.TrimRight(string(r), " .,") + "…"
}
