package main

import (
	"net/http"
	"time"
)

// Schnittstelle für „Kurz erlauben“. Beide Wege liegen hinter der geöffneten Sperrliste
// (filterPrivatGrenze), brauchen aber keinen Einrichtungsschlüssel: Sie verbrauchen nur die
// Minuten, die die Sperre selbst erlaubt.

type kurzEingabe struct {
	Stand *uint64 `json:"erwarteter_stand"`
}

func (w *Web) kurzOeffnen(rw http.ResponseWriter, r *http.Request) {
	w.kurzAendern(rw, r, w.sp.KurzOeffnen)
}

func (w *Web) kurzSchliessen(rw http.ResponseWriter, r *http.Request) {
	w.kurzAendern(rw, r, w.sp.KurzSchliessen)
}

func (w *Web) kurzAendern(rw http.ResponseWriter, r *http.Request, aendern func(uint64, string, time.Time) (KurzStand, error)) {
	if !w.eingerichtetOderFehler(rw) {
		return
	}
	var in kurzEingabe
	if !liesStrikt(rw, r, &in) {
		return
	}
	if in.Stand == nil {
		regelFehler(rw, ErrKonflikt)
		return
	}
	jetzt := time.Now()
	id := r.PathValue("id")
	if _, err := aendern(*in.Stand, id, jetzt); err != nil {
		regelFehler(rw, err)
		return
	}
	var e Eintrag
	for _, x := range w.sp.Eintraege() {
		if x.ID == id {
			e = x
		}
	}
	rest, bis := kurzRest(e, w.sp.KurzStaende()[id], jetzt)
	kurz := map[string]any{"rest_s": rest}
	if !bis.IsZero() {
		kurz["bis"] = bis
	}
	json200(rw, map[string]any{"kurz": kurz, "stand": w.sp.Stand(),
		"entscheidung": w.sp.Entscheide(e.Wert)})
}
