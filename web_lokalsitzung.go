package main

import (
	"net/http"
	"time"
)

// Die lokale App hat keinen Anmeldebildschirm. Eine Sitzung bleibt erforderlich:
// Die kurzlebige Freigabe der privaten Sperrliste ist weiterhin an sie gebunden.
// Die globale HTTP-Grenze prueft Host, Port, Loopback, Origin und JSON-Header.
func (w *Web) lokaleSitzung(rw http.ResponseWriter, r *http.Request) {
	if !remoteIP(r).IsLoopback() {
		fehler(rw, http.StatusNotFound, "Nur in der lokalen App verfuegbar.")
		return
	}
	var in struct{}
	if !liesStrikt(rw, r, &in) {
		return
	}
	w.pruefMu.Lock()
	if !w.sp.KontoVorhanden() {
		// Kein bekanntes oder leeres Standardpasswort. Die erste bewusste Festlegung
		// erfolgt in Einstellungen; bis dahin bleibt die private Liste geschlossen.
		hash, err := HashPasswort(neueID() + neueID() + neueID() + neueID())
		if err == nil {
			err = w.sp.SetzeKonto(Konto{PasswortHash: hash,
				LokalerStart: true, Erstellt: time.Now().UTC().Truncate(time.Second)}, true)
		}
		if err != nil && !w.sp.KontoVorhanden() {
			w.pruefMu.Unlock()
			fehler(rw, http.StatusInternalServerError, "Die lokale Sitzung konnte nicht vorbereitet werden.")
			return
		}
	}
	w.pruefMu.Unlock()
	if !w.angemeldet(r) {
		if err := w.meldeAn(rw, r, true); err != nil {
			fehler(rw, http.StatusInternalServerError, "Die lokale Sitzung konnte nicht geoeffnet werden.")
			return
		}
	}
	k, _ := w.sp.Konto()
	json200(rw, map[string]any{"ok": true, "passwort_festgelegt": !k.LokalerStart})
}
