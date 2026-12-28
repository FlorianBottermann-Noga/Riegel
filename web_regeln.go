package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type regelEingabe struct {
	Ziel
	Stand        *uint64 `json:"erwarteter_stand"`
	Vorschau     string  `json:"vorschau_hash"`
	Schutz       string  `json:"schutz"`
	Aktiv        *bool   `json:"aktiv"`
	Schluessel   string  `json:"schluessel"`
	Bestaetigt   bool    `json:"bestaetigt"`
	Idempotenz   string  `json:"idempotenz"`
	GruppeID     string  `json:"gruppe_id"`
	KatalogStand string  `json:"katalog_stand"`
	Ausnahmen    *[]Ziel `json:"ausnahmen,omitempty"`
	Bezeichnung  string  `json:"bezeichnung"`
	// Minuten am Tag für „Kurz erlauben“ (0 = nie); fehlt das Feld, bleibt der Wert.
	KurzMinuten *int `json:"kurz_minuten,omitempty"`
}

func (w *Web) regelRouten(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v2/ziele/pruefen", w.zielPruefen)
	mux.HandleFunc("GET /api/v2/regeln", w.regelnHolen)
	mux.HandleFunc("POST /api/v2/regeln", w.regelSchreiben)
	mux.HandleFunc("PATCH /api/v2/regeln/{id}", w.regelSchreiben)
	mux.HandleFunc("DELETE /api/v2/regeln/{id}", w.regelSchreiben)
	mux.HandleFunc("POST /api/v2/regeln/{id}/kurz", w.kurzOeffnen)
	mux.HandleFunc("DELETE /api/v2/regeln/{id}/kurz", w.kurzSchliessen)
	mux.HandleFunc("POST /api/v2/entscheidung", w.entscheidung)
	mux.HandleFunc("GET /api/v2/katalog", w.katalogHolen)
	mux.HandleFunc("POST /api/v2/katalog/freigaben", w.katalogFreigabe)
	mux.HandleFunc("GET /api/v2/gruppen", w.gruppenHolen)
	mux.HandleFunc("POST /api/v2/gruppen", w.gruppeSchreiben)
	mux.HandleFunc("PATCH /api/v2/gruppen/{id}", w.gruppeSchreiben)
	mux.HandleFunc("POST /api/v2/gruppen/vorschau", w.gruppePruefen)
	mux.HandleFunc("POST /api/v2/gruppensperren", w.regelSchreiben)
}

func liesStrikt(rw http.ResponseWriter, r *http.Request, ziel any) bool {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(ziel); err != nil {
		fehler(rw, http.StatusUnprocessableEntity, "Ungültige Anfrage oder unbekanntes Feld.")
		return false
	}
	var rest any
	if err := d.Decode(&rest); err != io.EOF {
		fehler(rw, http.StatusUnprocessableEntity, "Genau ein JSON-Objekt ist zulässig.")
		return false
	}
	return true
}

func regelFehler(rw http.ResponseWriter, err error) {
	code := http.StatusUnprocessableEntity
	switch {
	case errors.Is(err, ErrKonflikt):
		code = http.StatusConflict
	case errors.Is(err, ErrMaster):
		code = http.StatusForbidden
	case errors.Is(err, ErrNichtGefunden):
		code = http.StatusNotFound
	}
	fehler(rw, code, err.Error())
}

func (w *Web) zielPruefen(rw http.ResponseWriter, r *http.Request) {
	var in Ziel
	if !liesStrikt(rw, r, &in) {
		return
	}
	z, err := NormalisiereZiel(in)
	if err != nil {
		regelFehler(rw, err)
		return
	}
	stand := w.sp.Stand()
	warnungen := []string{"Schon offene Seiten bleiben offen, bis du sie schließt. VPN-Apps umgehen die Sperre."}
	faehigkeit := "dns"
	if z.Typ == "url" {
		faehigkeit = "browser_erforderlich"
		warnungen = []string{"Eine einzelne Adresse sperrt nur ein Browser mit der Riegel-Erweiterung. Andere Browser und Geräte öffnen sie weiter."}
	}
	if z.Subdomains {
		warnungen = append(warnungen, "Gilt auch für alle Subdomains wie www. Andere Endungen, etwa .de statt .com, sperrst du einzeln.")
	}
	antwort := map[string]any{"ziel": z, "stand": stand, "vorschau_hash": zielHash(stand, z),
		"warnungen": warnungen, "faehigkeit": faehigkeit}
	if w.filterAnsichtOffen(r) {
		antwort["entscheidung"] = w.sp.Entscheide(z.Wert)
	}
	json200(rw, antwort)
}

func seitenBereich(r *http.Request, n int) (int, int) {
	start, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if start < 0 {
		start = 0
	}
	if start > n {
		start = n
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}
	ende := min(n, start+limit)
	return start, ende
}

func (w *Web) regelnHolen(rw http.ResponseWriter, r *http.Request) {
	p := w.sp.policy.Load()
	type ansicht struct {
		Eintrag
		ZieleAnzahl int `json:"ziele_anzahl"`
		// „Kurz erlauben“: heute noch verfügbare Sekunden und, solange geöffnet, das Ende.
		KurzRest *int      `json:"kurz_rest_s,omitempty"`
		KurzBis  time.Time `json:"kurz_bis,omitzero"`
	}
	kurz, jetzt := w.sp.KurzStaende(), time.Now()
	out := []ansicht{}
	for _, e := range p.regeln {
		q := r.URL.Query()
		if q.Get("schutz") != "" && q.Get("schutz") != e.Schutz {
			continue
		}
		if q.Get("aktiv") != "" && q.Get("aktiv") != strconv.FormatBool(e.Aktiv) {
			continue
		}
		if q.Get("art") != "" && q.Get("art") != e.Art {
			continue
		}
		if !strings.Contains(strings.ToLower(e.Wert+" "+e.Bezeichnung), strings.ToLower(q.Get("suche"))) {
			continue
		}
		anzahl := len(e.Ziele)
		e.Ziele = e.Ziele[:min(200, anzahl)]
		a := ansicht{Eintrag: e, ZieleAnzahl: anzahl}
		if kurzMoeglich(e) {
			rest, bis := kurzRest(e, kurz[e.ID], jetzt)
			a.KurzRest, a.KurzBis = &rest, bis
		}
		out = append(out, a)
	}
	start, ende := seitenBereich(r, len(out))
	json200(rw, map[string]any{"regeln": out[start:ende], "gesamt": len(out), "stand": p.Stand,
		"faehigkeiten": map[string]any{"dns": w.dns.aktiv.Load(), "hosts": "teilweise", "browser": "bestaetigung_pro_geraet_erforderlich"}})
}

func (w *Web) regelSchreiben(rw http.ResponseWriter, r *http.Request) {
	if !w.eingerichtetOderFehler(rw) {
		return
	}
	var in regelEingabe
	if !liesStrikt(rw, r, &in) {
		return
	}
	if in.Stand == nil {
		regelFehler(rw, ErrKonflikt)
		return
	}
	if !w.filterAnsichtOffen(r) && in.GruppeID != "" {
		filterPrivatFehler(rw)
		return
	}
	id := r.PathValue("id")
	anfrageHash := ""
	if id == "" && in.Idempotenz != "" {
		if len(in.Idempotenz) > 128 {
			regelFehler(rw, errors.New("Idempotenzkennung ist zu lang."))
			return
		}
		ohneGeheimnis := in
		ohneGeheimnis.Schluessel = ""
		b, _ := json.Marshal(ohneGeheimnis)
		hash := sha256.Sum256(b)
		anfrageHash = hex.EncodeToString(hash[:])
		for _, e := range w.sp.Eintraege() {
			if e.Idempotenz == in.Idempotenz {
				if e.AnfrageHash != anfrageHash {
					regelFehler(rw, ErrKonflikt)
					return
				}
				w.regelAntwort(rw, r, e, true)
				return
			}
		}
	}
	neu := Eintrag{Aktiv: true, Schutz: in.Schutz}
	alt := Eintrag{}
	if id != "" {
		gefunden := false
		for _, e := range w.sp.Eintraege() {
			if e.ID == id {
				neu, alt, gefunden = e, e, true
				break
			}
		}
		if !gefunden {
			regelFehler(rw, ErrNichtGefunden)
			return
		}
	}
	if in.Schutz != "" {
		neu.Schutz = in.Schutz
	}
	if neu.Schutz != "normal" && neu.Schutz != "key" {
		regelFehler(rw, errors.New("Bitte die Schutzart ausdrücklich auswählen."))
		return
	}
	if in.Aktiv != nil {
		neu.Aktiv = *in.Aktiv
	}
	if in.Bezeichnung != "" {
		if len(in.Bezeichnung) > 120 {
			regelFehler(rw, errors.New("Bezeichnung ist zu lang."))
			return
		}
		neu.Bezeichnung = in.Bezeichnung
	}
	loeschen := r.Method == http.MethodDelete
	if !loeschen && (id == "" || in.Typ != "" || in.Wert != "") {
		if in.GruppeID != "" {
			p, err := w.sp.GruppenVorschau(in.GruppeID)
			if err != nil {
				regelFehler(rw, err)
				return
			}
			if p.Stand != *in.Stand || p.KatalogStand != in.KatalogStand {
				regelFehler(rw, ErrKonflikt)
				return
			}
			if len(p.Ziele) == 0 {
				regelFehler(rw, errors.New("Diese Gruppe enthält noch keine freigegebenen Ziele. Bitte Dienste zuerst prüfen oder eigene Domains ergänzen."))
				return
			}
			neu.Art, neu.Wert, neu.Ziele = "gruppe", in.GruppeID, p.Ziele
			neu.Subdomains, neu.KatalogStand = true, p.KatalogStand
		} else {
			z, err := NormalisiereZiel(in.Ziel)
			if err != nil {
				regelFehler(rw, err)
				return
			}
			if in.Vorschau != zielHash(*in.Stand, z) {
				regelFehler(rw, errors.New("Bitte das Ziel vor dem Speichern erneut prüfen."))
				return
			}
			if z.Typ == "url" && neu.Aktiv && !w.browserBereit() {
				regelFehler(rw, errors.New("Aktive URL-Sperren benötigen eine gekoppelte Browserkomponente. Du kannst die Regel zunächst deaktiviert speichern."))
				return
			}
			neu.Art, neu.Wert, neu.Subdomains = z.Typ, z.Wert, z.Subdomains
			neu.PfadModus, neu.QueryModus = z.PfadModus, z.QueryModus
		}
	}
	if !loeschen && neu.Art == "url" && neu.Aktiv && !w.browserBereit() {
		regelFehler(rw, errors.New("URL-Durchsetzung noch nicht bestätigt."))
		return
	}
	if in.KurzMinuten != nil {
		neu.KurzMinuten = *in.KurzMinuten
	}
	if in.Ausnahmen != nil {
		neu.Ausnahmen = nil
		if len(*in.Ausnahmen) > 100 {
			regelFehler(rw, errors.New("Höchstens 100 Ausnahmen je Ursprung."))
			return
		}
		for _, x := range *in.Ausnahmen {
			n, err := NormalisiereZiel(x)
			if err != nil {
				regelFehler(rw, err)
				return
			}
			neu.Ausnahmen = append(neu.Ausnahmen, n)
		}
	}
	if neu.Art == "url" {
		count := 0
		for _, e := range w.sp.Eintraege() {
			if e.Art == "url" && e.ID != neu.ID {
				count++
			}
		}
		if count >= 500 || len(neu.Wert) > 1500 {
			regelFehler(rw, errors.New("Browserregeln sind auf 500 URLs und 1500 Zeichen je URL begrenzt."))
			return
		}
		for _, x := range neu.Ausnahmen {
			if x.Typ != "domain" || !x.Subdomains {
				regelFehler(rw, errors.New("URL-Ausnahmen müssen Domainbäume sein; andere Ausnahmen kann diese Browserversion nicht exakt durchsetzen."))
				return
			}
		}
	}
	if id == "" || (alt.Schutz != "key" && neu.Schutz == "key") || (!alt.Aktiv && neu.Aktiv && neu.Schutz == "key") {
		if neu.Schutz == "key" && !in.Bestaetigt {
			regelFehler(rw, errors.New("Erweiterte Sperre bitte ausdrücklich bestätigen: Aufheben benötigt den Einrichtungsschlüssel."))
			return
		}
	}
	master := false
	if schwaechtRegel(alt, neu, loeschen) {
		if !w.masterKorrekt(rw, r, in.Schluessel) {
			return
		}
		master = true
	}
	if id == "" {
		neu.Idempotenz, neu.AnfrageHash = in.Idempotenz, anfrageHash
	}
	e, err := w.sp.RegelAendern(*in.Stand, neu, loeschen, master)
	if err != nil {
		regelFehler(rw, err)
		return
	}
	w.regelAntwort(rw, r, e, false)
}

func (w *Web) entscheidung(rw http.ResponseWriter, r *http.Request) {
	var in Ziel
	if !liesStrikt(rw, r, &in) {
		return
	}
	z, err := NormalisiereZiel(in)
	if err != nil {
		regelFehler(rw, err)
		return
	}
	out := w.sp.Entscheide(z.Wert)
	json200(rw, out)
}

func (w *Web) katalogHolen(rw http.ResponseWriter, r *http.Request) {
	w.sp.mu.Lock()
	freigaben := make(map[string]KatalogFreigabe, len(w.sp.z.Freigaben))
	for id, f := range w.sp.z.Freigaben {
		freigaben[id] = f
	}
	stand := w.sp.z.Stand
	w.sp.mu.Unlock()
	dienste := []Dienst{}
	q := r.URL.Query()
	for _, d := range dienstKatalog.Dienste {
		if q.Get("id") != "" && q.Get("id") != d.ID {
			continue
		}
		if !strings.Contains(strings.ToLower(d.Name+" "+strings.Join(d.Domains, " ")), strings.ToLower(q.Get("suche"))) {
			continue
		}
		dienste = append(dienste, d)
	}
	start, ende := seitenBereich(r, len(dienste))
	json200(rw, map[string]any{"dienste": dienste[start:ende], "gesamt": len(dienste), "kategorien": dienstKatalog.Kategorien,
		"profile": dienstKatalog.Profile, "katalog_stand": katalogStand(), "stand": stand, "freigaben": freigaben,
		"funktionen": funktionsRegeln,
		"hinweis":    "Recherchekatalog: keine vollständige App-/CDN-Abdeckung. Freigabe benötigt technische Prüfung."})
}

func (w *Web) katalogFreigabe(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		KatalogFreigabe
		Stand uint64 `json:"erwarteter_stand"`
	}
	if !liesStrikt(rw, r, &in) {
		return
	}
	if err := w.sp.KatalogFreigeben(in.Stand, in.KatalogFreigabe); err != nil {
		regelFehler(rw, err)
		return
	}
	json200(rw, map[string]any{"ok": true, "stand": w.sp.Stand()})
}

func (w *Web) gruppenHolen(rw http.ResponseWriter, r *http.Request) {
	w.sp.mu.Lock()
	defer w.sp.mu.Unlock()
	json200(rw, map[string]any{"gruppen": w.sp.z.Gruppen, "stand": w.sp.z.Stand})
}

func (w *Web) gruppePruefen(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"gruppe_id"`
	}
	if !liesStrikt(rw, r, &in) {
		return
	}
	p, err := w.sp.GruppenVorschau(in.ID)
	if err != nil {
		regelFehler(rw, err)
		return
	}
	anzahl := len(p.Ziele)
	domains := map[string]bool{}
	for _, z := range p.Ziele {
		if z.Typ == "domain" {
			domains[z.Wert] = true
		}
	}
	json200(rw, map[string]any{"ziele": p.Ziele[:min(200, anzahl)], "anzahl": anzahl, "domains_gesamt": len(domains),
		"ausstehend": p.Ausstehend, "stand": p.Stand, "katalog_stand": p.KatalogStand})
}

func (w *Web) gruppeSchreiben(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Gruppe
		Stand      uint64 `json:"erwarteter_stand"`
		Schluessel string `json:"schluessel"`
	}
	if !liesStrikt(rw, r, &in) {
		return
	}
	in.ID = r.PathValue("id")
	master := false
	if in.Schluessel != "" {
		if !w.masterKorrekt(rw, r, in.Schluessel) {
			return
		}
		master = true
	}
	g, err := w.sp.GruppeSpeichern(in.Stand, in.Gruppe, master)
	if err != nil {
		regelFehler(rw, err)
		return
	}
	json200(rw, map[string]any{"gruppe": g, "stand": w.sp.Stand()})
}
