package main

import (
	"errors"
	"log"
	"net/http"
	"strings"
)

func (w *Web) anschlussRouten(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/anschluss", w.anschlussHolen)
	mux.HandleFunc("POST /api/anschluss", w.anschlussSpeichern)
}

func (w *Web) anschlussAnsicht() map[string]any {
	a := w.sp.Anschluss()
	return map[string]any{
		"endpunkt": a.Endpunkt,
		"duckdns":  map[string]any{"name": duckdnsName(a.Endpunkt), "token_gesetzt": a.DuckDNSToken != "", "stand": w.anschluss.DuckDNS()},
	}
}

func (w *Web) anschlussHolen(rw http.ResponseWriter, r *http.Request) {
	json200(rw, w.anschlussAnsicht())
}

func (w *Web) anschlussSpeichern(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpunkt     string  `json:"endpunkt"`
		DuckDNSToken *string `json:"duckdns_token"` // fehlt = unverändert, "" = entfernen
	}
	if !liesStrikt(rw, r, &in) {
		return
	}
	_, err := w.sp.AendereAnschluss(func(a *AnschlussEinstellung) error {
		e, err := pruefeEndpunkt(in.Endpunkt)
		if err != nil {
			return err
		}
		a.Endpunkt = e
		if in.DuckDNSToken != nil {
			t := strings.ToLower(strings.TrimSpace(*in.DuckDNSToken))
			if t != "" && !reDuckToken.MatchString(t) {
				return errors.New("Der DuckDNS-Token hat das Format xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx.")
			}
			a.DuckDNSToken = t
		}
		return nil
	})
	if err != nil {
		fehler(rw, http.StatusBadRequest, err.Error())
		return
	}
	w.anschluss.Anwenden()
	if w.doh != nil {
		w.doh.ZertifikatNeuVersuchen() // Name oder Token können sich geändert haben
	}
	log.Printf("Anschluss gespeichert (von %s)", remoteIP(r))
	json200(rw, w.anschlussAnsicht())
}
