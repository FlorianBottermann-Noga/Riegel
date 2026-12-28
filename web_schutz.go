package main

import (
	"log"
	"net/http"
	"time"
)

func (w *Web) schutzRouten(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/pause", w.pauseStarten)
	mux.HandleFunc("POST /api/pause/beenden", w.pauseBeenden)
}

// pauseEnde berechnet, bis wann die Sperren ruhen. Höchstens bis zum nächsten Morgen –
// „vorübergehend“ heißt, dass Riegel sich von selbst wieder einschaltet.
func pauseEnde(dauer string, jetzt time.Time) (time.Time, bool) {
	switch dauer {
	case "15m":
		return jetzt.Add(15 * time.Minute), true
	case "1h":
		return jetzt.Add(time.Hour), true
	case "4h":
		return jetzt.Add(4 * time.Hour), true
	case "morgen":
		morgen := time.Date(jetzt.Year(), jetzt.Month(), jetzt.Day(), 6, 0, 0, 0, jetzt.Location())
		if !morgen.After(jetzt) {
			morgen = morgen.AddDate(0, 0, 1)
		}
		return morgen, true
	}
	return time.Time{}, false
}

// pauseStarten: Sperren vorübergehend aus. Normale Sperren pausiert, wer die Sperrliste
// geöffnet hat oder das Passwort angibt; erweiterte nur mit dem Einrichtungsschlüssel.
// Umgehungsschutz und Verlauf laufen weiter.
func (w *Web) pauseStarten(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Dauer      string `json:"dauer"`
		Schluessel string `json:"schluessel"`
		Umfang     string `json:"umfang"`
		Passwort   string `json:"passwort"`
	}
	if !lies(rw, r, &in) || !w.eingerichtetOderFehler(rw) {
		return
	}
	bis, ok := pauseEnde(in.Dauer, time.Now())
	if !ok {
		fehler(rw, http.StatusBadRequest, "Unbekannte Dauer.")
		return
	}
	erweitert := in.Umfang == "" || in.Umfang == "alle"
	if in.Umfang != "" && in.Umfang != "alle" && in.Umfang != "normal" {
		fehler(rw, http.StatusUnprocessableEntity, "Unbekannter Pausenumfang.")
		return
	}
	if erweitert && !w.masterKorrekt(rw, r, in.Schluessel) {
		return
	}
	if !erweitert && !w.filterAnsichtOffen(r) {
		if _, ok := w.passwortRichtig(rw, r, in.Passwort); !ok {
			return
		}
		w.anmeldeMu.Lock()
		delete(w.anmeldeFehl, normIP(remoteIP(r)))
		w.anmeldeMu.Unlock()
	}
	if err := w.sp.SetzeRegelPause(bis, erweitert); err != nil {
		fehler(rw, http.StatusInternalServerError, "Speichern fehlgeschlagen.")
		return
	}
	w.dns.SetzePause(bis)
	log.Printf("Sperren pausiert bis %s (von %s).", bis.Format("02.01.2006 15:04"), remoteIP(r))
	json200(rw, map[string]any{"ok": true, "bis": bis})
}

// pauseBeenden schaltet die Sperren wieder ein. Das macht den Schutz nur stärker und braucht
// deshalb weder Passwort noch Schlüssel.
func (w *Web) pauseBeenden(rw http.ResponseWriter, r *http.Request) {
	if err := w.sp.SetzeRegelPause(time.Time{}, true); err != nil {
		fehler(rw, http.StatusInternalServerError, "Speichern fehlgeschlagen.")
		return
	}
	w.dns.SetzePause(time.Time{})
	log.Printf("Pause beendet, Sperren wieder aktiv (von %s).", remoteIP(r))
	json200(rw, map[string]bool{"ok": true})
}
