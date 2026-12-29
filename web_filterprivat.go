package main

import (
	"net/http"
	"strings"
	"time"
)

const filterAnsichtHeader = "X-SAInfra-Ansicht"
const filterAnsichtDauer = 5 * time.Minute

type filterFreigabe struct {
	Sitzung string
	Konto   string
	Bis     time.Time
}

func (w *Web) filterPrivatRouten(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/filteransicht/oeffnen", w.filterAnsichtOeffnen)
	mux.HandleFunc("POST /api/filteransicht/sperren", w.filterAnsichtSperren)
}

// The grant is held only in this page's memory, never in a cookie or persisted browser storage.
func (w *Web) filterAnsichtOffen(r *http.Request) bool {
	token := r.Header.Get(filterAnsichtHeader)
	if token == "" || len(token) > 128 || sitzungsToken(r) == "" {
		return false
	}
	konto, ok := w.sp.Konto()
	if !ok {
		return false
	}
	w.filterMu.Lock()
	defer w.filterMu.Unlock()
	key := sitzungsHash(token)
	f, ok := w.filterFreigaben[key]
	if !ok || !time.Now().Before(f.Bis) || f.Sitzung != sitzungsHash(sitzungsToken(r)) || f.Konto != konto.PasswortHash {
		delete(w.filterFreigaben, key)
		return false
	}
	return true
}

func (w *Web) filterAnsichtOeffnen(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Passwort string `json:"passwort"`
	}
	if !liesStrikt(rw, r, &in) {
		return
	}
	konto, ok := w.passwortRichtig(rw, r, in.Passwort)
	if !ok {
		return
	}
	token := neueID() + neueID()
	bis := time.Now().Add(filterAnsichtDauer)
	w.filterMu.Lock()
	if w.filterFreigaben == nil {
		w.filterFreigaben = map[string]filterFreigabe{}
	}
	for k, f := range w.filterFreigaben {
		if !time.Now().Before(f.Bis) {
			delete(w.filterFreigaben, k)
		}
	}
	if len(w.filterFreigaben) >= 64 {
		w.filterMu.Unlock()
		fehler(rw, http.StatusTooManyRequests, "Zu viele offene Ansichten. Bitte später erneut versuchen.")
		return
	}
	w.filterFreigaben[sitzungsHash(token)] = filterFreigabe{
		Sitzung: sitzungsHash(sitzungsToken(r)), Konto: konto.PasswortHash, Bis: bis,
	}
	w.filterMu.Unlock()
	w.anmeldeMu.Lock()
	delete(w.anmeldeFehl, normIP(remoteIP(r)))
	w.anmeldeMu.Unlock()
	json200(rw, map[string]any{"token": token, "bis": bis})
}

func (w *Web) filterAnsichtSperren(rw http.ResponseWriter, r *http.Request) {
	w.filterMu.Lock()
	delete(w.filterFreigaben, sitzungsHash(r.Header.Get(filterAnsichtHeader)))
	w.filterMu.Unlock()
	json200(rw, map[string]bool{"ok": true})
}

func filterPrivatFehler(rw http.ResponseWriter) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(http.StatusForbidden)
	_, _ = rw.Write([]byte(`{"fehler":"Bitte die geschützte Ansicht mit deinem Passwort öffnen.","code":"privat_gesperrt"}`))
}

// New management endpoints are private by default. These exceptions contain no stored target lists.
func filterOhneAnsicht(r *http.Request) bool {
	if oeffentlich[r.Method+" "+r.URL.Path] {
		return true
	}
	p := r.URL.Path
	if strings.HasPrefix(p, "/api/app/") || strings.HasPrefix(p, "/api/konto/") || p == "/api/konto" ||
		strings.HasPrefix(p, "/api/filteransicht/") ||
		strings.HasPrefix(p, "/api/heimnetz") || strings.HasPrefix(p, "/api/anschluss") || strings.HasPrefix(p, "/api/doh") ||
		strings.HasPrefix(p, "/api/aktualisierung") ||
		strings.HasPrefix(p, "/api/sicherung") || // prüft Passwort und Einrichtungsschlüssel selbst
		strings.HasPrefix(p, "/api/google") { // Verbinden und Trennen prüfen das Passwort selbst
		return true
	}
	switch p {
	case "/api/status", "/api/einrichtung", "/api/einstellungen",
		"/api/schluessel", "/api/schluessel/neu", "/api/schluessel/bestaetigen",
		"/api/pause", "/api/pause/beenden":
		return true
	case "/api/v2/ziele/pruefen", "/api/v2/regeln":
		return r.Method == http.MethodPost
	case "/api/verlauf/einstellungen":
		// Ein, aus, Frist und Umfang verraten keine Website; die Besuche selbst sind privat.
		return true
	}
	return false
}

func (w *Web) filterPrivatGrenze(rw http.ResponseWriter, r *http.Request) bool {
	if filterOhneAnsicht(r) || (browserAgentPfad(r.URL.Path) && w.browserAuth(r) != "") || w.filterAnsichtOffen(r) {
		return true
	}
	filterPrivatFehler(rw)
	return false
}

// Locked creation returns neither an old rule nor other causes matching the submitted target.
func (w *Web) regelAntwort(rw http.ResponseWriter, r *http.Request, e Eintrag, wiederholt bool) {
	if !w.filterAnsichtOffen(r) {
		json200(rw, map[string]any{"ok": true, "stand": w.sp.Stand()})
		return
	}
	json200(rw, map[string]any{"regel": e, "stand": w.sp.Stand(), "entscheidung": w.sp.Entscheide(e.Wert),
		"wiederholt": wiederholt, "hinweis": "Andere aktive Ursprünge bleiben wirksam."})
}
