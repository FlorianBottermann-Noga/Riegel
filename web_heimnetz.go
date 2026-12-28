package main

import (
	"log"
	"net/http"
)

// heimnetzHolen zeigt Einstellung, Zustand und die Adressen dieses Rechners. Ist Port 53 an der
// bevorzugten Adresse belegt (z. B. von einem DNS-Container), schlägt die Oberfläche einen
// anderen Port vor, an den der vorhandene DNS-Server weiterleiten kann.
func (w *Web) heimnetzHolen(rw http.ResponseWriter, r *http.Request) {
	adressen := heimnetzAdressen()
	if adressen == nil {
		adressen = []string{}
	}
	empfohlen := bevorzugteHeimnetzAdresse(adressen)
	gespeichert := w.sp.Heimnetz()
	status := w.heimnetz.Status()
	port53 := false
	if empfohlen != "" {
		// Der eigene Listener belegt Port 53 natürlich selbst – dann gilt er als frei.
		port53 = status.Aktiv && status.Adresse == empfohlen+":53" || portFrei(empfohlen, 53)
	}
	json200(rw, map[string]any{
		"gespeichert": gespeichert,
		"status":      status,
		"adressen":    adressen,
		"empfohlen":   empfohlen,
		"port53_frei": port53,
	})
}

func (w *Web) heimnetzSpeichern(rw http.ResponseWriter, r *http.Request) {
	var in HeimnetzEinstellung
	if !liesStrikt(rw, r, &in) {
		return
	}
	e, err := PruefeHeimnetz(in, heimnetzAdressen())
	if err != nil {
		fehler(rw, http.StatusBadRequest, err.Error())
		return
	}
	if err := w.sp.SetzeHeimnetz(e); err != nil {
		log.Printf("Heimnetz: %v", err)
		fehler(rw, http.StatusInternalServerError, "Speichern fehlgeschlagen.")
		return
	}
	w.heimnetz.Setze(e.Adresse)
	w.konfig.Anwenden()
	if e.Adresse == "" {
		log.Print("Heimnetz-Anschluss ausgeschaltet.")
	} else {
		log.Printf("Heimnetz-Anschluss: %s (Router für lokale Namen: %s)", e.Adresse, e.Router)
	}
	json200(rw, map[string]any{"ok": true, "gespeichert": e, "status": w.heimnetz.Status()})
}
