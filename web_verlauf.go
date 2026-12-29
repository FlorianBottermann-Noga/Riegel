package main

import (
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Verlauf in der Oberfläche. Die Besuche zeigt Riegel nur in der geschützten Ansicht (Passwort);
// Einschalten, Frist und den gespeicherten Umfang auch ohne, denn sie verraten keine Website.
func (w *Web) verlaufRouten(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/verlauf", w.verlaufHolen)
	mux.HandleFunc("POST /api/verlauf/loeschen", w.verlaufLoeschen)
	mux.HandleFunc("GET /api/verlauf/einstellungen", w.verlaufEinstellungenHolen)
	mux.HandleFunc("POST /api/verlauf/einstellungen", w.verlaufEinstellungenSetzen)
}

type verlaufAnsicht struct {
	Geraet      string    `json:"geraet"`
	Website     string    `json:"website"`
	Von         time.Time `json:"von"`
	Bis         time.Time `json:"bis"`
	DauerS      int64     `json:"dauer_s"`
	Anfragen    int       `json:"anfragen"`
	Gesperrt    bool      `json:"gesperrt,omitempty"`
	Kurz        bool      `json:"kurz,omitempty"`
	Unterwegs   bool      `json:"unterwegs,omitempty"`
	Namen       []string  `json:"namen,omitempty"`
	Hintergrund bool      `json:"hintergrund,omitempty"`
	// Sperre sagt, ob die Website jetzt gesperrt ist, mit genau einem Wert: "" (nicht gesperrt),
	// "normal", "key" (erweitert), "erlaubt" (ein Eintrag in „Immer erlauben“ erfasst sie, sie
	// ist deshalb nicht gesperrt) oder "schutz" (eingebauter Umgehungsschutz, immer gesperrt).
	// Gesperrt dagegen meint den Zeitpunkt des Besuchs.
	Sperre string `json:"sperre"`
}

type verlaufGeraet struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Art  string `json:"art"`
}

func (w *Web) verlaufBereit(rw http.ResponseWriter) bool {
	if w.verlauf == nil {
		fehler(rw, http.StatusServiceUnavailable, "Der Verlauf ist hier nicht verfügbar.")
		return false
	}
	return true
}

// verlaufAktivAnsicht ist eine Aktivität aus Google für die Oberfläche.
type verlaufAktivAnsicht struct {
	Zeit    time.Time `json:"zeit"`
	Art     string    `json:"art"`
	Quelle  string    `json:"quelle"`
	Text    string    `json:"text,omitempty"`
	URL     string    `json:"url,omitempty"`
	Website string    `json:"website,omitempty"`
}

func (w *Web) verlaufHolen(rw http.ResponseWriter, r *http.Request) {
	if !w.verlaufBereit(rw) {
		return
	}
	heute := verlaufTag(time.Now())
	tag := r.URL.Query().Get("tag")
	if tag == "" {
		tag = heute
	}
	if t, err := time.ParseInLocation(verlaufTagFormat, tag, time.Local); err != nil || t.Format(verlaufTagFormat) != tag {
		fehler(rw, http.StatusBadRequest, "Ungültiger Tag.")
		return
	}
	geraet := r.URL.Query().Get("geraet")
	if len(geraet) > 64 {
		fehler(rw, http.StatusBadRequest, "Ungültiges Gerät.")
		return
	}
	besuche, err := w.verlauf.Tag(tag)
	if err != nil {
		fehler(rw, http.StatusInternalServerError, "Der Verlauf konnte nicht gelesen werden.")
		return
	}
	out := make([]verlaufAnsicht, 0, len(besuche))
	p, sperren := w.sp.policy.Load(), map[string]string{}
	for _, b := range besuche {
		if geraet != "" && b.Geraet != geraet {
			continue
		}
		a := verlaufAnsichtVon(b)
		s, ok := sperren[b.Website]
		if !ok {
			s = verlaufSperre(p, b.Website)
			sperren[b.Website] = s
		}
		a.Sperre = s
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Von.After(out[j].Von) })
	aktiv, err := w.verlauf.Aktivitaeten(tag)
	if err != nil {
		fehler(rw, http.StatusInternalServerError, "Der Verlauf konnte nicht gelesen werden.")
		return
	}
	aus := make([]verlaufAktivAnsicht, 0, len(aktiv))
	for i := len(aktiv) - 1; i >= 0; i-- { // neueste zuerst
		a := aktiv[i]
		x := verlaufAktivAnsicht{Zeit: a.Zeit, Art: a.Art, Quelle: a.Quelle, Text: a.Text, URL: a.URL}
		if u, err := url.Parse(a.URL); err == nil {
			x.Website = verlaufWebsite(strings.ToLower(u.Hostname()))
		}
		aus = append(aus, x)
	}
	json200(rw, map[string]any{
		"einstellung": w.sp.VerlaufEinstellungen(), "tag": tag, "heute": heute, "tage": w.verlauf.Tage(),
		"geraete": verlaufGeraeteVon(w.sp), "besuche": out, "aktivitaeten": aus,
		"google": w.sp.Google().Aktiv.RefreshToken != "",
	})
}

// verlaufSperre sagt, welche Sperre eine Website jetzt erfasst, siehe verlaufAnsicht.Sperre.
func verlaufSperre(p *PolicySnapshot, website string) string {
	if umgehungsschutz.Enthaelt(website) {
		return "schutz"
	}
	return p.sperrArt(website)
}

func (w *Web) verlaufLoeschen(rw http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !w.verlaufBereit(rw) || !liesStrikt(rw, r, &in) {
		return
	}
	if err := w.verlauf.Loeschen(); err != nil {
		fehler(rw, http.StatusInternalServerError, "Der Verlauf konnte nicht ganz gelöscht werden: "+err.Error())
		return
	}
	w.google.Anstossen() // auch in Google Drive löschen
	json200(rw, map[string]any{"ok": true, "stand": w.verlauf.Stand()})
}

func (w *Web) verlaufEinstellungenAntwort(rw http.ResponseWriter) {
	e := w.sp.VerlaufEinstellungen()
	json200(rw, map[string]any{
		"an": e.An, "monate": e.Monate, "fristen": verlaufFristen, "stand": w.verlauf.Stand(),
	})
}

func (w *Web) verlaufEinstellungenHolen(rw http.ResponseWriter, r *http.Request) {
	if w.verlaufBereit(rw) {
		w.verlaufEinstellungenAntwort(rw)
	}
}

func (w *Web) verlaufEinstellungenSetzen(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		An          *bool `json:"an"`
		Monate      *int  `json:"monate"`
		Zusicherung bool  `json:"zusicherung"`
	}
	if !w.verlaufBereit(rw) || !liesStrikt(rw, r, &in) {
		return
	}
	e := w.sp.VerlaufEinstellungen()
	if in.An != nil && *in.An && !e.An && !in.Zusicherung {
		fehler(rw, http.StatusUnprocessableEntity, "Der Verlauf lässt sich nur mit der Zusicherung zum Schutz der Privatsphäre einschalten.")
		return
	}
	if in.An != nil {
		e.An = *in.An
	}
	if in.Monate != nil {
		e.Monate = *in.Monate
	}
	if err := w.sp.SetzeVerlaufEinstellungen(e); err != nil {
		fehler(rw, http.StatusUnprocessableEntity, err.Error())
		return
	}
	w.verlauf.Anwenden()
	w.verlauf.Aufraeumen()
	w.google.Anstossen() // neue Frist oder eingeschaltet: Google Drive nachziehen
	w.verlaufEinstellungenAntwort(rw)
}
