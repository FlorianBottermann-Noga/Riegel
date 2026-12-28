package main

import (
	"errors"
	"net/http"
	"strings"
	"time"
)

type Korrektur struct {
	ID          string    `json:"id"`
	RegelID     string    `json:"regel_id"`
	Ursprung    string    `json:"ursprung"`
	Ziel        string    `json:"ziel"`
	Begruendung string    `json:"begruendung"`
	Erstellt    time.Time `json:"erstellt"`
	Erledigt    bool      `json:"erledigt"`
}

func (s *Speicher) KorrekturSpeichern(k Korrektur) (Korrektur, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.z.Korrekturen) >= 1000 || len(strings.TrimSpace(k.Begruendung)) < 10 || len(k.Begruendung) > 2000 {
		return k, errors.New("Bitte 10–2000 Zeichen Begründung angeben; höchstens 1000 lokale Meldungen.")
	}
	gefunden := false
	for _, e := range s.z.Eintraege {
		if e.ID == k.RegelID {
			k.Ursprung = e.Bezeichnung
			if k.Ursprung == "" {
				k.Ursprung = e.Wert
			}
			gefunden = true
		}
	}
	if !gefunden {
		return k, ErrNichtGefunden
	}
	z, err := NormalisiereZiel(Ziel{Typ: "domain", Wert: k.Ziel})
	if err != nil {
		return k, err
	}
	k.Ziel, k.ID, k.Erstellt, k.Erledigt = z.Wert, neueID(), time.Now().UTC(), false
	alt := s.z.Korrekturen
	s.z.Korrekturen = append(append([]Korrektur(nil), alt...), k)
	if err := s.sichern(); err != nil {
		s.z.Korrekturen = alt
		return k, err
	}
	return k, nil
}

func (w *Web) korrekturRouten(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v2/korrekturen", func(rw http.ResponseWriter, r *http.Request) {
		w.sp.mu.Lock()
		defer w.sp.mu.Unlock()
		a, b := seitenBereich(r, len(w.sp.z.Korrekturen))
		out := append([]Korrektur{}, w.sp.z.Korrekturen[a:b]...)
		json200(rw, map[string]any{"meldungen": out, "gesamt": len(w.sp.z.Korrekturen)})
	})
	mux.HandleFunc("POST /api/v2/korrekturen", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			RegelID     string `json:"regel_id"`
			Ziel        string `json:"ziel"`
			Begruendung string `json:"begruendung"`
		}
		if !liesStrikt(rw, r, &in) {
			return
		}
		k, err := w.sp.KorrekturSpeichern(Korrektur{RegelID: in.RegelID, Ziel: in.Ziel, Begruendung: in.Begruendung})
		if err != nil {
			regelFehler(rw, err)
			return
		}
		json200(rw, k)
	})
	mux.HandleFunc("PATCH /api/v2/korrekturen/{id}", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Erledigt bool `json:"erledigt"`
		}
		if !liesStrikt(rw, r, &in) {
			return
		}
		w.sp.mu.Lock()
		defer w.sp.mu.Unlock()
		alt := w.sp.z.Korrekturen
		neu := append([]Korrektur(nil), alt...)
		for i, k := range neu {
			if k.ID != r.PathValue("id") {
				continue
			}
			neu[i].Erledigt = in.Erledigt
			w.sp.z.Korrekturen = neu
			if err := w.sp.sichern(); err != nil {
				w.sp.z.Korrekturen = alt
				regelFehler(rw, err)
				return
			}
			json200(rw, map[string]bool{"ok": true})
			return
		}
		regelFehler(rw, ErrNichtGefunden)
	})
}
