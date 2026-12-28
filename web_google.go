package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Google Drive in der Oberfläche (Verlauf › Verlauf einstellen). Status, Zugang und Ordner verraten
// keine Website und gehen ohne geschützte Ansicht. Verbinden und Trennen verlangen das Passwort,
// denn wer verbindet, bekommt den ganzen Verlauf.

type googleAnmeldung struct {
	state, verifier, redirect, clientID, sitzung string
	aktiv                                        bool // Suchen und Chrome-Verlauf statt Google Drive
	bis                                          time.Time
}

func (w *Web) googleRouten(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/google", w.googleHolen)
	mux.HandleFunc("POST /api/google/zugang", w.googleZugang)
	mux.HandleFunc("POST /api/google/ordner", w.googleOrdner)
	mux.HandleFunc("POST /api/google/verbinden", w.googleVerbinden)
	mux.HandleFunc("POST /api/google/rueckruf", w.googleRueckruf)
	mux.HandleFunc("POST /api/google/trennen", w.googleTrennen)
	mux.HandleFunc("POST /api/google/hochladen", w.googleHochladen)
	mux.HandleFunc("POST /api/google/aktivitaeten/trennen", w.googleAktivTrennen)
}

func (w *Web) googleBereit(rw http.ResponseWriter) bool {
	if w.google == nil {
		fehler(rw, http.StatusServiceUnavailable, "Google Drive ist hier nicht verfügbar.")
		return false
	}
	return true
}

func (w *Web) googleAntwort(rw http.ResponseWriter) {
	e, st := w.sp.Google(), w.google.Stand()
	a := map[string]any{
		"zugang": e.ClientID != "", "client_id": e.ClientID, "verbunden": e.RefreshToken != "",
		"konto": e.Konto, "ordner": e.Ordner, "dateien": len(e.Dateien),
		"laeuft": st.Laeuft, "fehler": st.Fehler, "verlauf_an": w.sp.VerlaufEinstellungen().An,
	}
	if e.OrdnerID != "" {
		a["ordner_url"] = "https://drive.google.com/drive/folders/" + url.PathEscape(e.OrdnerID)
	}
	if !st.Zuletzt.IsZero() {
		a["zuletzt"] = st.Zuletzt
	}
	if e.RefreshToken == "" && !e.Beendet.IsZero() && st.Fehler == "" { // etwa nach einem Neustart
		a["fehler"] = googleFehlerText(errGoogleAbgemeldet)
	}
	x, ast := e.Aktiv, w.google.AktivStand()
	aktiv := map[string]any{
		"verbunden": x.RefreshToken != "", "ressourcen": x.Ressourcen, "einmalig": x.Einmalig,
		"laeuft": x.Job != "" || ast.Laeuft, "neu": x.Neu, "verschluesselt": x.Verschluesselt, "fehler": ast.Fehler,
	}
	if x.Ressourcen == nil {
		aktiv["ressourcen"] = []string{}
	}
	for k, t := range map[string]time.Time{"bis": x.Bis, "geholt": x.Geholt, "zuletzt": x.Zuletzt} {
		if !t.IsZero() {
			aktiv[k] = t
		}
	}
	if x.RefreshToken == "" && !x.Beendet.IsZero() && ast.Fehler == "" {
		if x.Einmalig {
			aktiv["fehler"] = googleAktivFehlerText(errGoogleAktivVerbraucht)
		} else {
			aktiv["fehler"] = googleAktivFehlerText(errGoogleAbgemeldet)
		}
	}
	a["aktivitaeten"] = aktiv
	json200(rw, a)
}

func (w *Web) googleHolen(rw http.ResponseWriter, r *http.Request) {
	if w.googleBereit(rw) {
		w.googleAntwort(rw)
	}
}

func (w *Web) googleZugang(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientID   string `json:"client_id"`
		Schluessel string `json:"client_secret"`
	}
	if !w.googleBereit(rw) || !liesStrikt(rw, r, &in) {
		return
	}
	in.ClientID, in.Schluessel = strings.TrimSpace(in.ClientID), strings.TrimSpace(in.Schluessel)
	if !reGoogleClientID.MatchString(in.ClientID) {
		fehler(rw, http.StatusBadRequest, "Die Client-ID endet auf „.apps.googleusercontent.com“. Bitte vollständig einfügen.")
		return
	}
	if !reGoogleSchluessel.MatchString(in.Schluessel) {
		fehler(rw, http.StatusBadRequest, "Bitte den Clientschlüssel vollständig einfügen.")
		return
	}
	if _, err := w.sp.AendereGoogle(func(e *GoogleEinstellung) error {
		if e.RefreshToken != "" || e.Aktiv.RefreshToken != "" {
			return errors.New("Bitte erst trennen, dann den Zugang ändern.")
		}
		if e.ClientID != in.ClientID {
			// Ein anderes Google-Projekt sieht die Dateien des alten nicht.
			e.OrdnerID, e.Dateien, e.Aktiv = "", nil, GoogleAktivEinstellung{}
		}
		e.ClientID, e.Schluessel, e.Beendet = in.ClientID, in.Schluessel, time.Time{}
		return nil
	}); err != nil {
		fehler(rw, http.StatusConflict, err.Error())
		return
	}
	w.googleMu.Lock()
	w.googleStart = nil
	w.googleMu.Unlock()
	w.googleAntwort(rw)
}

func (w *Web) googleOrdner(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Ordner string `json:"ordner"`
	}
	if !w.googleBereit(rw) || !liesStrikt(rw, r, &in) {
		return
	}
	name, err := googleOrdnerName(in.Ordner)
	if err != nil {
		fehler(rw, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := w.sp.AendereGoogle(func(e *GoogleEinstellung) error {
		e.Ordner = name
		return nil
	}); err != nil {
		fehler(rw, http.StatusInternalServerError, err.Error())
		return
	}
	w.google.Anstossen()
	w.googleAntwort(rw)
}

// googleVerbinden prüft das Passwort und liefert die Adresse der Anmeldung bei Google. Google
// leitet danach an die Oberfläche zurück; die Oberfläche reicht Code und state weiter.
func (w *Web) googleVerbinden(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Passwort string `json:"passwort"`
		Art      string `json:"art"` // "" für Google Drive, "aktivitaeten" für Suchen und Chrome-Verlauf
	}
	if !w.googleBereit(rw) || !liesStrikt(rw, r, &in) {
		return
	}
	if in.Art != "" && in.Art != "aktivitaeten" {
		fehler(rw, http.StatusBadRequest, "Unbekannte Verbindung.")
		return
	}
	e := w.sp.Google()
	if e.ClientID == "" {
		fehler(rw, http.StatusConflict, "Bitte erst Client-ID und Clientschlüssel eintragen.")
		return
	}
	if _, ok := w.passwortRichtig(rw, r, in.Passwort); !ok {
		return
	}
	w.anmeldeMu.Lock()
	delete(w.anmeldeFehl, normIP(remoteIP(r)))
	w.anmeldeMu.Unlock()
	verifier, challenge := googlePKCE()
	a := &googleAnmeldung{
		state: googleZufall(24), verifier: verifier, redirect: "http://" + r.Host + "/",
		clientID: e.ClientID, sitzung: sitzungsHash(sitzungsToken(r)), bis: time.Now().Add(googleStartDauer),
		aktiv: in.Art == "aktivitaeten",
	}
	bereiche := []string{googleBereich}
	if a.aktiv {
		bereiche = nil
		for _, res := range googleAktivRessourcen {
			bereiche = append(bereiche, googleAktivBereich(res))
		}
	}
	w.googleMu.Lock()
	w.googleStart = a
	w.googleMu.Unlock()
	json200(rw, map[string]string{"url": googleAnmeldeAdresse(a.clientID, a.redirect, a.state, challenge, bereiche)})
}

// googleRueckruf nimmt Code und state entgegen, die Google an die Oberfläche angehängt hat.
// Der state ist nur einmal und nur in derselben Sitzung gültig.
func (w *Web) googleRueckruf(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		State  string `json:"state"`
		Code   string `json:"code"`
		Fehler string `json:"fehler"`
	}
	if !w.googleBereit(rw) || !liesStrikt(rw, r, &in) {
		return
	}
	w.googleMu.Lock()
	a := w.googleStart
	gueltig := a != nil && time.Now().Before(a.bis) && in.State != "" && gleich(in.State, a.state) &&
		gleich(a.sitzung, sitzungsHash(sitzungsToken(r)))
	if gueltig {
		w.googleStart = nil
	}
	w.googleMu.Unlock()
	switch {
	case !gueltig:
		fehler(rw, http.StatusBadRequest, "Die Anmeldung bei Google ist abgelaufen. Bitte erneut verbinden.")
		return
	case in.Fehler == "access_denied":
		fehler(rw, http.StatusBadRequest, "Die Anmeldung bei Google wurde abgebrochen.")
		return
	case in.Fehler != "" || in.Code == "" || len(in.Code) > 2048:
		fehler(rw, http.StatusBadRequest, "Google hat die Anmeldung nicht bestätigt: "+kuerze(in.Fehler, 80))
		return
	}
	ctx, ende := context.WithTimeout(r.Context(), 25*time.Second) // unter dem WriteTimeout der Oberfläche
	defer ende()
	var err error
	if a.aktiv {
		err = w.google.VerbindenAktiv(ctx, a.clientID, in.Code, a.verifier, a.redirect)
	} else {
		_, err = w.google.Verbinden(ctx, a.clientID, in.Code, a.verifier, a.redirect)
	}
	if err != nil {
		fehler(rw, http.StatusBadGateway, err.Error())
		return
	}
	w.googleAntwort(rw)
}

// googleAktivTrennen beendet den Zugriff auf Suchen und Chrome-Verlauf.
func (w *Web) googleAktivTrennen(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Passwort string `json:"passwort"`
	}
	if !w.googleBereit(rw) || !liesStrikt(rw, r, &in) {
		return
	}
	if _, ok := w.passwortRichtig(rw, r, in.Passwort); !ok {
		return
	}
	w.anmeldeMu.Lock()
	delete(w.anmeldeFehl, normIP(remoteIP(r)))
	w.anmeldeMu.Unlock()
	if err := w.google.TrennenAktiv(); err != nil {
		fehler(rw, http.StatusInternalServerError, err.Error())
		return
	}
	w.googleAntwort(rw)
}

func (w *Web) googleTrennen(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Passwort string `json:"passwort"`
	}
	if !w.googleBereit(rw) || !liesStrikt(rw, r, &in) {
		return
	}
	if _, ok := w.passwortRichtig(rw, r, in.Passwort); !ok {
		return
	}
	w.anmeldeMu.Lock()
	delete(w.anmeldeFehl, normIP(remoteIP(r)))
	w.anmeldeMu.Unlock()
	if err := w.google.Trennen(); err != nil {
		fehler(rw, http.StatusInternalServerError, err.Error())
		return
	}
	w.googleAntwort(rw)
}

func (w *Web) googleHochladen(rw http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !w.googleBereit(rw) || !liesStrikt(rw, r, &in) {
		return
	}
	if w.sp.Google().RefreshToken == "" {
		fehler(rw, http.StatusConflict, "Riegel ist nicht mit Google verbunden.")
		return
	}
	w.google.Anstossen()
	w.googleAntwort(rw)
}
