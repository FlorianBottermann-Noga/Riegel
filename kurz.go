package main

import (
	"errors"
	"time"
)

// „Kurz erlauben“: Eine Sperre für eine ganze Website darf jeden Tag ein paar Minuten
// geöffnet werden, etwa für eine Anmeldung. Die Minuten pro Tag gehören zur Sperre; sie zu
// erhöhen schwächt eine erweiterte Sperre und braucht den Einrichtungsschlüssel. Das Öffnen
// selbst verbraucht nur die Minuten des Tages und endet von allein.

// KurzStand hält fest, wie lange eine Sperre heute schon geöffnet war.
type KurzStand struct {
	// Bis: offen bis zu diesem Zeitpunkt. Nullwert oder vorbei heißt zu.
	Bis time.Time `json:"bis,omitempty"`
	// Tag des Verbrauchs in der Ortszeit dieses Rechners, JJJJ-MM-TT.
	Tag string `json:"tag"`
	// Genutzt: heute verbrauchte Sekunden; ein offenes Fenster zählt ganz mit.
	Genutzt int `json:"genutzt_s"`
}

// kurzStufen sind die wählbaren Minuten pro Tag.
var kurzStufen = []int{0, 5, 10, 15, 30, 60}

var (
	ErrKurzNichtErlaubt = errors.New("Diese Sperre lässt sich nicht kurz öffnen.")
	ErrKurzVerbraucht   = errors.New("Die Minuten für heute sind verbraucht. Morgen geht es wieder.")
)

func kurzStufeGueltig(m int) bool {
	for _, s := range kurzStufen {
		if m == s {
			return true
		}
	}
	return false
}

func kurzTag(t time.Time) string { return t.Local().Format("2006-01-02") }

// kurzMoeglich meldet, ob eine Sperre überhaupt kurz geöffnet werden darf.
func kurzMoeglich(e Eintrag) bool { return e.Art == "domain" && e.Aktiv && e.KurzMinuten > 0 }

// kurzGenutzt liefert die am Tag von jetzt schon verbrauchten Sekunden. Ein Fenster, das an
// einem früheren Tag geöffnet wurde und über Mitternacht reicht, bleibt wie zugesagt offen;
// der Teil seit Mitternacht zählt aber schon für den neuen Tag. Sonst gäbe es rund um
// Mitternacht bis zum Doppelten der Tagesminuten am Stück.
func kurzGenutzt(st KurzStand, jetzt time.Time) int {
	heute := kurzTag(jetzt)
	if st.Tag == heute {
		return st.Genutzt
	}
	l := jetzt.Local()
	mitternacht := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, l.Location())
	if st.Tag < heute && st.Bis.After(mitternacht) {
		return int((st.Bis.Sub(mitternacht) + time.Second - 1) / time.Second)
	}
	return 0
}

// kurzRest liefert die heute noch verfügbaren Sekunden und, solange geöffnet, das Ende.
func kurzRest(e Eintrag, st KurzStand, jetzt time.Time) (rest int, bis time.Time) {
	if jetzt.Before(st.Bis) {
		bis = st.Bis
	}
	return max(0, e.KurzMinuten*60-kurzGenutzt(st, jetzt)), bis
}

func (s *Speicher) kurzKopie() map[string]KurzStand {
	m := make(map[string]KurzStand, len(s.z.Kurz)+1)
	for k, v := range s.z.Kurz {
		m[k] = v
	}
	return m
}

// KurzStaende liefert die Zeitfenster aller Sperren.
func (s *Speicher) KurzStaende() map[string]KurzStand {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.kurzKopie()
}

func (s *Speicher) kurzRegel(id string) (Eintrag, bool) {
	for _, e := range s.z.Eintraege {
		if e.ID == id {
			return e, true
		}
	}
	return Eintrag{}, false
}

// KurzOeffnen öffnet eine Sperre für die heute noch verfügbaren Minuten.
func (s *Speicher) KurzOeffnen(stand uint64, id string, jetzt time.Time) (KurzStand, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if stand != s.z.Stand {
		return KurzStand{}, ErrKonflikt
	}
	e, ok := s.kurzRegel(id)
	if !ok {
		return KurzStand{}, ErrNichtGefunden
	}
	if !kurzMoeglich(e) {
		return KurzStand{}, ErrKurzNichtErlaubt
	}
	st := s.z.Kurz[id]
	if jetzt.Before(st.Bis) {
		return st, nil
	}
	if st.Tag != kurzTag(jetzt) {
		st = KurzStand{Tag: kurzTag(jetzt), Genutzt: kurzGenutzt(st, jetzt)}
	}
	rest := e.KurzMinuten*60 - st.Genutzt
	if rest <= 0 {
		return st, ErrKurzVerbraucht
	}
	st.Bis = jetzt.Add(time.Duration(rest) * time.Second).UTC()
	st.Genutzt += rest
	return st, s.kurzSichern(id, st)
}

// KurzSchliessen sperrt eine geöffnete Sperre sofort wieder; die übrigen Minuten bleiben für heute.
func (s *Speicher) KurzSchliessen(stand uint64, id string, jetzt time.Time) (KurzStand, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if stand != s.z.Stand {
		return KurzStand{}, ErrKonflikt
	}
	if _, ok := s.kurzRegel(id); !ok {
		return KurzStand{}, ErrNichtGefunden
	}
	st := s.z.Kurz[id]
	if !jetzt.Before(st.Bis) {
		return st, nil
	}
	st = kurzZu(st, jetzt)
	return st, s.kurzSichern(id, st)
}

// kurzZu schließt ein offenes Fenster und schreibt die nicht genutzte Zeit gut.
func kurzZu(st KurzStand, jetzt time.Time) KurzStand {
	if !jetzt.Before(st.Bis) {
		return st
	}
	if st.Tag == kurzTag(jetzt) {
		st.Genutzt = max(0, st.Genutzt-int(st.Bis.Sub(jetzt)/time.Second))
	}
	st.Bis = jetzt.UTC()
	return st
}

func (s *Speicher) kurzSichern(id string, st KurzStand) error {
	alt := s.z
	s.z.Kurz = s.kurzKopie()
	s.z.Kurz[id] = st
	s.z.Stand++
	if err := s.sichern(); err != nil {
		s.z = alt
		return err
	}
	s.neuAufbauen()
	return nil
}

// kurzNachAenderung passt das Zeitfenster an, wenn sich eine Sperre ändert: Wird sie gelöscht
// oder kann sie nicht mehr kurz geöffnet werden, verschwindet der Eintrag; ändern sich die
// Minuten, schließt ein offenes Fenster. Aufrufer halten s.mu und sichern selbst.
func (s *Speicher) kurzNachAenderung(alt, neu Eintrag, loeschen bool, jetzt time.Time) {
	st, ok := s.z.Kurz[alt.ID]
	if !ok {
		return
	}
	s.z.Kurz = s.kurzKopie()
	switch {
	case loeschen || !kurzMoeglich(neu):
		delete(s.z.Kurz, alt.ID)
	case neu.KurzMinuten != alt.KurzMinuten || neu.Wert != alt.Wert || neu.Subdomains != alt.Subdomains:
		s.z.Kurz[alt.ID] = kurzZu(st, jetzt)
	}
	if len(s.z.Kurz) == 0 {
		s.z.Kurz = nil
	}
}

// kurzFenster liefert die Zeitfenster für die signierte Richtlinie der Agenten.
func kurzFenster(z zustand) map[string]time.Time {
	var m map[string]time.Time
	for _, e := range z.Eintraege {
		if st, ok := z.Kurz[e.ID]; ok && kurzMoeglich(e) && !st.Bis.IsZero() {
			if m == nil {
				m = map[string]time.Time{}
			}
			m[e.ID] = st.Bis
		}
	}
	return m
}
