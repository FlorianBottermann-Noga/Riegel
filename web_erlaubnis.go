package main

import (
	"errors"
	"fmt"
	"net/http"
)

type erlaubnisEingabe struct {
	Typ        string  `json:"ziel_typ"`
	Wert       string  `json:"wert"`
	Subdomains bool    `json:"subdomains"`
	RegelID    string  `json:"regel_id"`
	Stand      *uint64 `json:"erwarteter_stand"`
	Vorschau   string  `json:"vorschau_hash"`
	Schluessel string  `json:"schluessel"`
}

// Alle Wege zur Liste „Immer erlauben“ brauchen die geschützte Ansicht (filterPrivatGrenze).
func (w *Web) erlaubnisRouten(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v2/erlaubnisse", w.erlaubnisseHolen)
	mux.HandleFunc("POST /api/v2/erlaubnisse/pruefen", w.erlaubnisPruefen)
	mux.HandleFunc("POST /api/v2/erlaubnisse", w.erlaubnisHinzufuegen)
	mux.HandleFunc("DELETE /api/v2/erlaubnisse/{id}", w.erlaubnisEntfernen)
}

func (w *Web) erlaubnisseHolen(rw http.ResponseWriter, r *http.Request) {
	type ansicht struct {
		Erlaubnis
		Betroffen []Treffer `json:"aufgehobene_regeln"`
	}
	out := []ansicht{}
	for _, e := range w.sp.Erlaubnisse() {
		betroffen, _, _ := w.sp.ErlaubnisWirkung(e.Ziel(), "")
		out = append(out, ansicht{Erlaubnis: e, Betroffen: betroffen})
	}
	json200(rw, map[string]any{"erlaubnisse": out, "stand": w.sp.Stand(), "grenze": erlaubnisGrenze})
}

// erlaubnisPruefen zeigt vor dem Speichern, welche Sperren eine Erlaubnis aufhebt. Mit regel_id
// gilt die Vorschau einer Ausnahme dieser einen Sperre.
func (w *Web) erlaubnisPruefen(rw http.ResponseWriter, r *http.Request) {
	var in erlaubnisEingabe
	if !liesStrikt(rw, r, &in) {
		return
	}
	z, err := normalisiereErlaubnis(Ziel{Typ: in.Typ, Wert: in.Wert, Subdomains: in.Subdomains})
	if err != nil {
		regelFehler(rw, err)
		return
	}
	betroffen, key, gefunden := w.sp.ErlaubnisWirkung(z, in.RegelID)
	if !gefunden {
		regelFehler(rw, ErrNichtGefunden)
		return
	}
	warnungen := []string{}
	switch {
	case len(betroffen) == 0 && in.RegelID != "":
		warnungen = append(warnungen, "Diese Sperre erfasst die Adresse nicht. Die Ausnahme ändert nichts.")
	case len(betroffen) == 0:
		warnungen = append(warnungen, "Keine Sperre erfasst diese Adresse. Die Erlaubnis wirkt erst, wenn eine Sperre sie erfasst.")
	case len(betroffen) == 1 && in.RegelID == "":
		warnungen = append(warnungen, fmt.Sprintf("Hebt die Sperre „%s“ für diese Adresse auf.", betroffen[0].Name))
	case in.RegelID == "":
		warnungen = append(warnungen, fmt.Sprintf("Hebt %d Sperren für diese Adresse auf.", len(betroffen)))
	}
	if key {
		warnungen = append(warnungen, "Betrifft eine erweiterte Sperre. Dafür braucht es den Einrichtungsschlüssel.")
	}
	stand := w.sp.Stand()
	json200(rw, map[string]any{"ziel": z, "stand": stand, "vorschau_hash": zielHash(stand, z),
		"aufgehobene_regeln": betroffen, "schluessel_noetig": key, "warnungen": warnungen})
}

func (w *Web) erlaubnisHinzufuegen(rw http.ResponseWriter, r *http.Request) {
	if !w.eingerichtetOderFehler(rw) {
		return
	}
	var in erlaubnisEingabe
	if !liesStrikt(rw, r, &in) {
		return
	}
	if in.Stand == nil || in.RegelID != "" {
		regelFehler(rw, ErrKonflikt)
		return
	}
	z, err := normalisiereErlaubnis(Ziel{Typ: in.Typ, Wert: in.Wert, Subdomains: in.Subdomains})
	if err != nil {
		regelFehler(rw, err)
		return
	}
	if in.Vorschau != zielHash(*in.Stand, z) {
		regelFehler(rw, errors.New("Bitte die Adresse vor dem Speichern erneut prüfen."))
		return
	}
	master := false
	if _, key, _ := w.sp.ErlaubnisWirkung(z, ""); key {
		if !w.masterKorrekt(rw, r, in.Schluessel) {
			return
		}
		master = true
	}
	e, err := w.sp.ErlaubnisHinzufuegen(*in.Stand, z, master)
	if err != nil {
		regelFehler(rw, err)
		return
	}
	json200(rw, map[string]any{"erlaubnis": e, "stand": w.sp.Stand(), "entscheidung": w.sp.Entscheide(e.Wert)})
}

func (w *Web) erlaubnisEntfernen(rw http.ResponseWriter, r *http.Request) {
	if !w.eingerichtetOderFehler(rw) {
		return
	}
	var in erlaubnisEingabe
	if !liesStrikt(rw, r, &in) {
		return
	}
	if in.Stand == nil {
		regelFehler(rw, ErrKonflikt)
		return
	}
	if err := w.sp.ErlaubnisEntfernen(*in.Stand, r.PathValue("id")); err != nil {
		regelFehler(rw, err)
		return
	}
	json200(rw, map[string]any{"ok": true, "stand": w.sp.Stand()})
}
