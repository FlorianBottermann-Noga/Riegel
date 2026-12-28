package main

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"sync"
	"time"
)

const (
	appAdmin    = "admin"
	appGesperrt = "gesperrt"
)

type appSitzung struct {
	id      string
	kennung string
	ablauf  time.Time
	// Ändert sich das Passwort, verlieren auch bereits offene Sitzungen die Berechtigung.
	passwortHash string
}

type appZugang struct {
	// Anfragen unter der alten Identität müssen abgeschlossen sein, bevor die Sperre bestätigt wird.
	gate      sync.RWMutex
	mu        sync.Mutex
	sitzungen map[string]appSitzung
}

func zufallsHex(n int) string {
	b := make([]byte, n)
	rand.Read(b) // Go 1.26 beendet den Prozess, wenn kryptografischer Zufall nicht verfügbar ist.
	return hex.EncodeToString(b)
}

func (s *Speicher) appGesichert() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.z.AppGeschuetzt
}

func (s *Speicher) appSichern() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	alt := s.z
	s.z.AppGeschuetzt = true
	s.z.Sitzungen = nil // Alle früheren Sitzungen aus der automatischen Anmeldung widerrufen.
	if err := s.sichern(); err != nil {
		s.z = alt
		return err
	}
	return nil
}

func (w *Web) appIdentitaet(r *http.Request) (rolle, id, kennung string) {
	token := sitzungsToken(r)
	if token == "" {
		return appGesperrt, "", ""
	}
	k, vorhanden := w.sp.Konto()
	if !vorhanden {
		return appGesperrt, "", ""
	}
	if !w.sp.appGesichert() {
		if w.sp.PruefeSitzung(token) {
			return appAdmin, appAdmin, ""
		}
		return appGesperrt, "", ""
	}
	h := sitzungsHash(token)
	w.zugang.mu.Lock()
	s, ok := w.zugang.sitzungen[h]
	if ok {
		jetzt := time.Now()
		if !s.ablauf.After(jetzt) {
			delete(w.zugang.sitzungen, h)
			ok = false
		} else if s.ablauf.Sub(jetzt) < sitzungKurz/2 {
			s.ablauf = jetzt.Add(sitzungKurz)
			w.zugang.sitzungen[h] = s
		}
	}
	w.zugang.mu.Unlock()
	if ok && s.id == appAdmin && s.passwortHash == k.PasswortHash {
		return appAdmin, appAdmin, s.kennung
	}
	return appGesperrt, "", ""
}

func (w *Web) appRolle(r *http.Request) (rolle, id string) {
	rolle, id, _ = w.appIdentitaet(r)
	return
}

func (w *Web) appAntwort(rw http.ResponseWriter, r *http.Request) {
	rolle, id, kennung := w.appIdentitaet(r)
	k, ok := w.sp.Konto()
	json200(rw, map[string]any{"rolle": rolle, "konto_id": id, "sitzung": kennung, "gesichert": w.sp.appGesichert(), "passwort_festgelegt": ok && !k.LokalerStart})
}

func (w *Web) appZugangRouten(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/app/zugang", w.appAntwort)
	mux.HandleFunc("POST /api/app/sperren", w.appSperren)
	mux.HandleFunc("POST /api/app/entsperren", w.appEntsperren)
}

func (w *Web) appSperren(rw http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !liesStrikt(rw, r, &in) {
		return
	}
	rolle, _ := w.appRolle(r)
	if rolle == appGesperrt {
		fehler(rw, 401, "Bitte zuerst anmelden.")
		return
	}
	k, ok := w.sp.Konto()
	if !ok || k.LokalerStart {
		fehler(rw, 409, "Lege zuerst unter Einstellungen dein Adminpasswort fest.")
		return
	}
	if err := w.sp.appSichern(); err != nil {
		fehler(rw, 500, "Die App-Sperre konnte nicht gespeichert werden.")
		return
	}
	w.zugang.mu.Lock()
	clear(w.zugang.sitzungen)
	w.zugang.mu.Unlock()
	http.SetCookie(rw, &http.Cookie{Name: sitzungsCookie, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil})
	w.appAntwort(rw, r)
}

func (w *Web) appAnmelden(rw http.ResponseWriter, r *http.Request, id, passwortHash string) {
	token := zufallsHex(32)
	jetzt := time.Now()
	eintrag := appSitzung{id: id, kennung: zufallsHex(16), ablauf: jetzt.Add(sitzungKurz), passwortHash: passwortHash}
	w.zugang.mu.Lock()
	if w.zugang.sitzungen == nil {
		w.zugang.sitzungen = make(map[string]appSitzung)
	}
	delete(w.zugang.sitzungen, sitzungsHash(sitzungsToken(r)))
	var aelteste string
	var zeit time.Time
	for key, s := range w.zugang.sitzungen {
		if !s.ablauf.After(jetzt) {
			delete(w.zugang.sitzungen, key)
			continue
		}
		if aelteste == "" || s.ablauf.Before(zeit) {
			aelteste = key
			zeit = s.ablauf
		}
	}
	if len(w.zugang.sitzungen) >= maxSitzungen {
		delete(w.zugang.sitzungen, aelteste)
	}
	w.zugang.sitzungen[sitzungsHash(token)] = eintrag
	w.zugang.mu.Unlock()
	c := &http.Cookie{Name: sitzungsCookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil}
	http.SetCookie(rw, c)
	// Antwort zum frisch ausgegebenen Cookie ermitteln, ohne den bisherigen Request zu verändern.
	frisch := r.Clone(r.Context())
	frisch.Header.Del("Cookie")
	frisch.AddCookie(c)
	w.appAntwort(rw, frisch)
}

func (w *Web) appEntsperren(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Passwort string `json:"passwort"`
	}
	if !liesStrikt(rw, r, &in) {
		return
	}
	k, ok := w.sp.Konto()
	if !ok || k.LokalerStart || !w.sp.appGesichert() {
		fehler(rw, 409, "Der App-Zugang wurde noch nicht eingerichtet.")
		return
	}
	ip := normIP(remoteIP(r))
	if !w.anmeldeBremse(rw, ip) {
		return
	}
	w.pruefMu.Lock()
	passt, _ := PruefePasswort(in.Passwort, k.PasswortHash)
	w.pruefMu.Unlock()
	if !passt {
		w.anmeldeFehler(ip)
		fehler(rw, 401, "Das Passwort ist falsch.")
		return
	}
	w.anmeldeMu.Lock()
	delete(w.anmeldeFehl, ip)
	w.anmeldeMu.Unlock()
	w.appAnmelden(rw, r, appAdmin, k.PasswortHash)
}
