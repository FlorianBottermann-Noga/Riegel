package main

import (
	"errors"
	"net/url"
	"strings"
	"time"
)

// Höchstzahl der Einträge in „Immer erlauben“.
const erlaubnisGrenze = 200

var (
	ErrErlaubnisDoppelt = errors.New("Diese Adresse ist schon erlaubt.")
	ErrUmgehung         = errors.New("Diese Adresse kann den Filter umgehen. Riegel sperrt sie immer.")
)

// baumUeberschneidet meldet, ob es einen Namen gibt, den beide Ziele erfassen:
// a (Domain, auf Wunsch mit Subdomains) und t (Domain, auf Wunsch mit Subdomains).
func baumUeberschneidet(a string, aSub bool, t string, tSub bool) bool {
	return a == t || (aSub && strings.HasSuffix(t, "."+a)) || (tSub && strings.HasSuffix(a, "."+t))
}

// erlaubnisTrifft meldet, ob die Erlaubnis a einen Namen freigibt, den das Sperrziel t erfasst.
// Funktionsregeln (etwa eingeschränkte Modi) sind keine Sperren; „Immer erlauben“ lässt sie aktiv.
func erlaubnisTrifft(a, t Ziel) bool {
	switch t.Typ {
	case "domain":
		return baumUeberschneidet(a.Wert, a.Subdomains, t.Wert, t.Subdomains)
	case "url":
		u, err := url.Parse(t.Wert)
		if err != nil {
			return true
		}
		return baumUeberschneidet(a.Wert, a.Subdomains, strings.ToLower(u.Hostname()), t.Subdomains)
	case "muster":
		if passtMuster(t.Wert, a.Wert) {
			return true
		}
		if !a.Subdomains {
			return false
		}
		// Ein altes Muster mit * kann viele Subdomains erfassen: lieber zu vorsichtig.
		return strings.Contains(t.Wert, "*") || baumUeberschneidet(a.Wert, true, t.Wert, true)
	}
	return false
}

// Erlaubnisse liefert eine Kopie der Liste „Immer erlauben“.
func (s *Speicher) Erlaubnisse() []Erlaubnis {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Erlaubnis{}, s.z.Erlaubnisse...)
}

// erlaubnisWirkung nennt die aktiven Sperren, die a ganz oder teilweise aufhebt, und ob dafür
// der Einrichtungsschlüssel nötig ist. Den braucht es, sobald a ein Ziel einer erweiterten
// Sperre erfasst, auch einer gerade ausgeschalteten: Sonst ließe sie sich vorab aushebeln.
// Mit regelID zählt nur diese eine Sperre (Ausnahme einer Sperre).
func erlaubnisWirkung(regeln []Eintrag, a Ziel, regelID string) (betroffen []Treffer, key bool) {
	betroffen = []Treffer{}
	for _, e := range regeln {
		if regelID != "" && e.ID != regelID {
			continue
		}
		for _, t := range e.RegelZiele() {
			if !erlaubnisTrifft(a, t) {
				continue
			}
			if e.Schutz == "key" {
				key = true
			}
			if e.Aktiv {
				betroffen = append(betroffen, Treffer{ID: e.ID, Name: regelName(e), Schutz: e.Schutz, Ziel: t})
			}
			break
		}
	}
	return betroffen, key
}

// ErlaubnisWirkung: siehe erlaubnisWirkung. gefunden ist false, wenn regelID unbekannt ist.
func (s *Speicher) ErlaubnisWirkung(a Ziel, regelID string) (betroffen []Treffer, key, gefunden bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	gefunden = regelID == ""
	for _, e := range s.z.Eintraege {
		gefunden = gefunden || e.ID == regelID
	}
	betroffen, key = erlaubnisWirkung(s.z.Eintraege, a, regelID)
	return betroffen, key, gefunden
}

// normalisiereErlaubnis lässt nur Domains zu, keine Adressen aus dem Umgehungsschutz.
func normalisiereErlaubnis(z Ziel) (Ziel, error) {
	if z.Typ == "" {
		z.Typ = "domain"
	}
	if z.Typ != "domain" {
		return Ziel{}, errors.New("Erlauben lassen sich nur Domains, etwa beispiel.de.")
	}
	n, err := NormalisiereZiel(z)
	if err != nil {
		return Ziel{}, err
	}
	if umgehungsschutz.Enthaelt(n.Wert) {
		return Ziel{}, ErrUmgehung
	}
	return n, nil
}

// ErlaubnisHinzufuegen nimmt z in „Immer erlauben“ auf. Hebt z eine erweiterte Sperre auf,
// braucht es den Einrichtungsschlüssel (master).
func (s *Speicher) ErlaubnisHinzufuegen(stand uint64, z Ziel, master bool) (Erlaubnis, error) {
	z, err := normalisiereErlaubnis(z)
	if err != nil {
		return Erlaubnis{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if stand != s.z.Stand {
		return Erlaubnis{}, ErrKonflikt
	}
	for _, e := range s.z.Erlaubnisse {
		if e.Wert == z.Wert && e.Subdomains == z.Subdomains {
			return Erlaubnis{}, ErrErlaubnisDoppelt
		}
	}
	if len(s.z.Erlaubnisse) >= erlaubnisGrenze {
		return Erlaubnis{}, errors.New("Höchstens 200 Einträge in „Immer erlauben“.")
	}
	if _, key := erlaubnisWirkung(s.z.Eintraege, z, ""); key && !master {
		return Erlaubnis{}, ErrMaster
	}
	neu := Erlaubnis{ID: neueID(), Wert: z.Wert, Subdomains: z.Subdomains, Erstellt: time.Now().UTC()}
	alt := s.z
	s.z.Erlaubnisse = append(append([]Erlaubnis{}, alt.Erlaubnisse...), neu)
	s.z.Stand++
	if err := s.sichern(); err != nil {
		s.z = alt
		return Erlaubnis{}, err
	}
	s.neuAufbauen()
	return neu, nil
}

// ErlaubnisEntfernen streicht einen Eintrag. Das macht Sperren nur strenger: ohne Schlüssel.
func (s *Speicher) ErlaubnisEntfernen(stand uint64, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if stand != s.z.Stand {
		return ErrKonflikt
	}
	index := -1
	for i, e := range s.z.Erlaubnisse {
		if e.ID == id {
			index = i
		}
	}
	if index < 0 {
		return ErrNichtGefunden
	}
	alt := s.z
	liste := append([]Erlaubnis{}, alt.Erlaubnisse[:index]...)
	s.z.Erlaubnisse = append(liste, alt.Erlaubnisse[index+1:]...)
	s.z.Stand++
	if err := s.sichern(); err != nil {
		s.z = alt
		return err
	}
	s.neuAufbauen()
	return nil
}
