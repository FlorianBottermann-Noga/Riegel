package main

import (
	"log"
	"net/http"
	"runtime"
	"sync"
	"time"
)

// aktualisierungStand hält Wunsch und Ausgang nur im Arbeitsspeicher; nach einem Neustart meldet
// der Agent das Ergebnis des Installers noch einmal.
type aktualisierungStand struct {
	mu       sync.Mutex
	gewollt  bool
	laeuft   time.Time // seit wann; Nullwert: nicht
	fehler   string
	gefragt  time.Time // letzte Frage des Agenten
	suchLauf sync.Mutex
}

// agentDa: Der Agent dieses Rechners fragt alle fünf Sekunden. Ohne ihn geht es nicht.
func (a *aktualisierungStand) agentDa(jetzt time.Time) bool {
	return jetzt.Sub(a.gefragt) < 30*time.Second
}

func (w *Web) aktualisierungRouten(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/aktualisierung", w.aktualisierungHolen)
	mux.HandleFunc("POST /api/aktualisierung/suchen", w.aktualisierungSuchen)
	mux.HandleFunc("POST /api/aktualisierung/starten", w.aktualisierungStarten)
	mux.HandleFunc("GET /api/v2/agent/auftrag", w.agentAuftrag)
	mux.HandleFunc("POST /api/v2/agent/ergebnis", w.agentErgebnis)
}

func (w *Web) aktualisierungHolen(rw http.ResponseWriter, r *http.Request) {
	a, jetzt := &w.aktualisierung, time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	json200(rw, map[string]any{"version": version, "moeglich": a.agentDa(jetzt), "laeuft": a.gewollt || jetzt.Sub(a.laeuft) < aktualisierungZeit, "fehler": a.fehler})
}

// aktualisierungSuchen fragt GitHub, aber nur, wenn jemand darauf klickt.
func (w *Web) aktualisierungSuchen(rw http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !liesStrikt(rw, r, &in) {
		return
	}
	if !w.aktualisierung.suchLauf.TryLock() {
		fehler(rw, http.StatusTooManyRequests, "Die Suche läuft schon.")
		return
	}
	defer w.aktualisierung.suchLauf.Unlock()
	neu, err := neuestesRelease(r.Context(), runtime.GOOS+"/"+runtime.GOARCH)
	if err != nil {
		fehler(rw, http.StatusBadGateway, err.Error())
		return
	}
	json200(rw, map[string]any{"version": version, "neueste": neu.Version, "neuer": versionNeuer(neu.Version, version)})
}

func (w *Web) aktualisierungStarten(rw http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !liesStrikt(rw, r, &in) {
		return
	}
	a, jetzt := &w.aktualisierung, time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.agentDa(jetzt) {
		fehler(rw, http.StatusConflict, "Auf diesem Rechner geht das nur mit dem Installationsbefehl aus der Anleitung.")
		return
	}
	if !a.gewollt && jetzt.Sub(a.laeuft) >= aktualisierungZeit {
		a.gewollt, a.fehler = true, ""
		log.Printf("Aktualisierung angefordert (von %s).", remoteIP(r))
	}
	json200(rw, map[string]bool{"ok": true})
}

// nurLokalerAgent lässt nur den Agenten dieses Rechners durch, keine anderen gekoppelten Geräte.
func (w *Web) nurLokalerAgent(rw http.ResponseWriter, r *http.Request) bool {
	if id := w.browserAuth(r); id == "" || id != w.sp.LokalerAgent() {
		fehler(rw, http.StatusForbidden, "Nur für den Agenten dieses Rechners.")
		return false
	}
	return true
}

func (w *Web) agentAuftrag(rw http.ResponseWriter, r *http.Request) {
	if !w.nurLokalerAgent(rw, r) {
		return
	}
	a, jetzt := &w.aktualisierung, time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.gefragt = jetzt
	antwort := agentAuftrag{Aktualisieren: a.gewollt}
	if a.gewollt {
		a.gewollt, a.laeuft = false, jetzt
	}
	json200(rw, antwort)
}

func (w *Web) agentErgebnis(rw http.ResponseWriter, r *http.Request) {
	var in agentMeldung
	if !w.nurLokalerAgent(rw, r) || !liesStrikt(rw, r, &in) {
		return
	}
	if len(in.Fehler) > 500 {
		fehler(rw, http.StatusUnprocessableEntity, "Meldung zu lang.")
		return
	}
	a := &w.aktualisierung
	a.mu.Lock()
	a.laeuft, a.fehler = time.Time{}, in.Fehler
	a.mu.Unlock()
	json200(rw, map[string]bool{"ok": true})
}
