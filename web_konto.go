package main

import (
	"errors"
	"fmt"
	_ "image/jpeg"
	_ "image/png"
	"log"
	"net/http"
	"time"
)

const sitzungsCookie = "sainfra_sitzung"

// oeffentlich sind die einzigen Schnittstellen, die ohne Anmeldung antworten.
var oeffentlich = map[string]bool{
	"GET /api/start":          true,
	"GET /api/bereit":         true,
	"GET /api/hinweise":       true,
	"POST /api/lokal/sitzung": true,
	// Prüft selbst den Einrichtungsschlüssel und antwortet nur auf diesem Rechner.
	"POST /api/konto/zuruecksetzen": true,
}

type anmeldeVersuch struct {
	fehler int
	ab     time.Time // nächster Versuch frühestens dann
}

func (w *Web) kontoRouten(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/start", w.start)
	mux.HandleFunc("POST /api/lokal/sitzung", w.lokaleSitzung)
	mux.HandleFunc("GET /api/konto", w.kontoHolen)
	mux.HandleFunc("POST /api/konto/passwort", w.passwortAendern)
	mux.HandleFunc("POST /api/konto/zuruecksetzen", w.passwortZuruecksetzen)
}

func sitzungsToken(r *http.Request) string {
	if c, err := r.Cookie(sitzungsCookie); err == nil {
		return c.Value
	}
	return ""
}

func (w *Web) angemeldet(r *http.Request) bool {
	if w.sp.appGesichert() {
		rolle, _ := w.appRolle(r)
		return rolle == appAdmin
	}
	return w.sp.KontoVorhanden() && w.sp.PruefeSitzung(sitzungsToken(r))
}

func (w *Web) meldeAn(rw http.ResponseWriter, r *http.Request, dauerhaft bool) error {
	token := neueID() + neueID() + neueID() + neueID()
	dauer := sitzungKurz
	if dauerhaft {
		dauer = sitzungLang
	}
	if err := w.sp.NeueSitzung(token, dauer, dauerhaft); err != nil {
		return err
	}
	c := &http.Cookie{
		Name: sitzungsCookie, Value: token, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil,
	}
	if dauerhaft {
		c.MaxAge = int(sitzungLang / time.Second)
	}
	http.SetCookie(rw, c)
	return nil
}

// start sagt der Oberfläche, welcher Bildschirm dran ist: Einrichtung, Anmeldung oder Anwendung.
func (w *Web) start(rw http.ResponseWriter, r *http.Request) {
	if w.sp.appGesichert() {
		rolle, _ := w.appRolle(r)
		json200(rw, map[string]any{"konto": true, "angemeldet": rolle != "gesperrt", "eingerichtet": w.sp.Eingerichtet(), "version": version})
		return
	}
	k, konto := w.sp.Konto()
	json200(rw, map[string]any{
		"konto":               konto,
		"eingerichtet":        w.sp.Eingerichtet(),
		"angemeldet":          w.angemeldet(r),
		"version":             version,
		"passwort_festgelegt": konto && !k.LokalerStart,
	})
}

// anmeldeBremse: nach jedem Fehlversuch wächst die Wartezeit (1, 2, 4 … höchstens 60 Sekunden).
func (w *Web) anmeldeBremse(rw http.ResponseWriter, ip string) bool {
	w.anmeldeMu.Lock()
	defer w.anmeldeMu.Unlock()
	if v, ok := w.anmeldeFehl[ip]; ok && time.Now().Before(v.ab) {
		rest := int(time.Until(v.ab).Seconds()) + 1
		fehler(rw, http.StatusTooManyRequests, fmt.Sprintf("Zu viele Versuche – bitte %d Sekunden warten.", rest))
		return false
	}
	return true
}

func (w *Web) anmeldeFehler(ip string) {
	w.anmeldeMu.Lock()
	defer w.anmeldeMu.Unlock()
	v := w.anmeldeFehl[ip]
	v.fehler++
	warte := time.Second << min(v.fehler-1, 6)
	if warte > time.Minute {
		warte = time.Minute
	}
	v.ab = time.Now().Add(warte)
	if len(w.anmeldeFehl) > 1024 {
		w.anmeldeFehl = map[string]anmeldeVersuch{}
	}
	w.anmeldeFehl[ip] = v
}

func (w *Web) kontoHolen(rw http.ResponseWriter, r *http.Request) {
	k, _ := w.sp.Konto()
	json200(rw, map[string]any{"erstellt": k.Erstellt, "passwort_festgelegt": !k.LokalerStart})
}

// passwortRichtig prüft das Adminpasswort. Bremse, Prüfung und das Zählen eines Fehlversuchs
// laufen unter einer Sperre: Gleichzeitige Anfragen kämen sonst alle an der Bremse vorbei,
// bevor der erste Fehlversuch zählt.
func (w *Web) passwortRichtig(rw http.ResponseWriter, r *http.Request, passwort string) (Konto, bool) {
	ip := normIP(remoteIP(r))
	w.pruefMu.Lock()
	k, _ := w.sp.Konto()
	if !w.anmeldeBremse(rw, ip) {
		w.pruefMu.Unlock()
		return k, false
	}
	ok, _ := PruefePasswort(passwort, k.PasswortHash)
	if !ok {
		w.anmeldeFehler(ip)
	}
	w.pruefMu.Unlock()
	if !ok {
		fehler(rw, http.StatusForbidden, "Das aktuelle Passwort ist falsch.")
		return k, false
	}
	return k, true
}

func (w *Web) passwortAendern(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Alt string `json:"alt"`
		Neu string `json:"neu"`
	}
	if !lies(rw, r, &in) {
		return
	}
	k, _ := w.sp.Konto()
	if !(remoteIP(r).IsLoopback() && k.LokalerStart) {
		var ok bool
		k, ok = w.passwortRichtig(rw, r, in.Alt)
		if !ok {
			return
		}
	}
	if err := PruefePasswortRegeln(in.Neu); err != nil {
		fehler(rw, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := HashPasswort(in.Neu)
	if err == nil {
		err = w.sp.ErsetzePasswort(k.PasswortHash, hash)
	}
	if err != nil {
		fehler(rw, http.StatusInternalServerError, "Speichern fehlgeschlagen.")
		return
	}
	w.sp.BeendeAndereSitzungen(sitzungsToken(r)) // andere Geräte abmelden
	log.Printf("Passwort geändert (von %s).", remoteIP(r))
	json200(rw, map[string]bool{"ok": true})
}

// passwortZuruecksetzen: Wer das Adminpasswort vergessen hat, legt hier am Rechner selbst mit
// dem Einrichtungsschlüssel ein neues fest. Erweiterte Sperren bleiben unberührt; sie brauchen
// weiter den Einrichtungsschlüssel. Alle bisherigen Sitzungen enden, die anfragende App ist
// danach angemeldet.
func (w *Web) passwortZuruecksetzen(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Schluessel string `json:"schluessel"`
		Neu        string `json:"neu"`
	}
	if !liesStrikt(rw, r, &in) {
		return
	}
	if !remoteIP(r).IsLoopback() {
		fehler(rw, http.StatusNotFound, "Nur auf diesem Rechner verfügbar.")
		return
	}
	k, ok := w.sp.Konto()
	if !ok || k.LokalerStart {
		fehler(rw, http.StatusConflict, "Es gibt noch kein Adminpasswort. Lege es unter Einstellungen fest.")
		return
	}
	if w.sp.MasterHash() == "" {
		fehler(rw, http.StatusConflict, "Ohne Einrichtungsschlüssel lässt sich das Passwort nicht zurücksetzen.")
		return
	}
	if err := PruefePasswortRegeln(in.Neu); err != nil {
		fehler(rw, http.StatusBadRequest, err.Error())
		return
	}
	if !w.masterKorrekt(rw, r, in.Schluessel) {
		return
	}
	hash, err := HashPasswort(in.Neu)
	if err == nil {
		err = w.sp.ErsetzePasswort(k.PasswortHash, hash)
	}
	if errors.Is(err, errPasswortGeaendert) {
		fehler(rw, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		fehler(rw, http.StatusInternalServerError, "Speichern fehlgeschlagen.")
		return
	}
	w.sp.BeendeAndereSitzungen("")
	w.zugang.mu.Lock()
	clear(w.zugang.sitzungen)
	w.zugang.mu.Unlock()
	log.Printf("Adminpasswort mit dem Einrichtungsschlüssel neu festgelegt (von %s).", remoteIP(r))
	if w.sp.appGesichert() {
		w.appAnmelden(rw, r, appAdmin, hash)
		return
	}
	if err := w.meldeAn(rw, r, true); err != nil {
		fehler(rw, http.StatusInternalServerError, "Anmeldung fehlgeschlagen.")
		return
	}
	json200(rw, map[string]bool{"ok": true})
}
