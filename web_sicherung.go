package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"
)

const uebernehmenPfad = "/api/sicherung/uebernehmen"

// maxAnfrage begrenzt den Inhalt einer Anfrage. Nur eine hochgeladene Sicherung darf groß sein
// (Base64 braucht ein Drittel mehr).
func maxAnfrage(r *http.Request) int64 {
	if r.URL.Path == uebernehmenPfad {
		return maxSicherung/3*4 + 16<<10
	}
	return 16 << 10
}

func (w *Web) sicherungRouten(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/sicherung", w.sicherungErstellen)
	mux.HandleFunc("POST "+uebernehmenPfad, w.sicherungUebernehmen)
}

// sicherungErstellen liefert alle Daten von Riegel als Datei, verschlüsselt mit dem Adminpasswort.
func (w *Web) sicherungErstellen(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Passwort string `json:"passwort"`
	}
	if !liesStrikt(rw, r, &in) || !w.eingerichtetOderFehler(rw) {
		return
	}
	if k, _ := w.sp.Konto(); k.LokalerStart {
		fehler(rw, http.StatusConflict, "Lege zuerst unter Einstellungen dein Passwort fest. Damit verschlüsselt Riegel die Datei.")
		return
	}
	if _, ok := w.passwortRichtig(rw, r, in.Passwort); !ok {
		return
	}
	jetzt := time.Now()
	w.pruefMu.Lock() // Argon2 läuft immer nur einmal gleichzeitig
	datei, err := ErstelleSicherung(w.sp, w.verlauf, in.Passwort, jetzt)
	w.pruefMu.Unlock()
	if errors.Is(err, errSicherungZuGross) {
		fehler(rw, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		log.Printf("Sicherung: %v", err)
		fehler(rw, http.StatusInternalServerError, "Die Sicherung konnte nicht erstellt werden.")
		return
	}
	log.Printf("Sicherung als Datei erstellt (von %s).", remoteIP(r))
	h := rw.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.Itoa(len(datei)))
	h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="Riegel-Sicherung-%s.riegel"`, jetzt.Format("2006-01-02")))
	_, _ = rw.Write(datei)
}

// sicherungUebernehmen ersetzt alle Daten durch die aus der Datei und startet Riegel neu. Auf einem
// frischen Rechner genügt das Passwort der Sicherung. Ist Riegel schon eingerichtet, braucht es
// auch dessen Einrichtungsschlüssel: Eine ältere Sicherung hebt sonst erweiterte Sperren auf.
func (w *Web) sicherungUebernehmen(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Datei      []byte `json:"datei"`
		Passwort   string `json:"passwort"`
		Schluessel string `json:"schluessel"`
	}
	if !liesStrikt(rw, r, &in) {
		return
	}
	// Der Wechsel sperrt andere Anfragen aus; deshalb hier noch einmal unter der Sperre prüfen.
	if !w.angemeldet(r) {
		fehler(rw, http.StatusUnauthorized, "Bitte melde dich an.")
		return
	}
	if w.sp.Eingerichtet() && !w.masterKorrekt(rw, r, in.Schluessel) {
		return
	}
	w.pruefMu.Lock()
	err := legeUebernahmeBereit(w.sp, in.Datei, in.Passwort)
	w.pruefMu.Unlock()
	if err != nil {
		log.Printf("Sicherung nicht übernommen: %v", err)
		fehler(rw, http.StatusUnprocessableEntity, err.Error())
		return
	}
	log.Printf("Sicherung geprüft (von %s). Riegel startet mit ihr neu.", remoteIP(r))
	json200(rw, map[string]bool{"ok": true})
	if w.neustart != nil {
		w.neustart()
	}
}
