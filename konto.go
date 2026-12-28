package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"time"
	"unicode/utf8"
)

// Konto ist das eine Adminkonto. Riegel legt es beim ersten Öffnen auf diesem Rechner an; das
// Passwort legt man danach unter Einstellungen fest. Einen Benutzernamen gibt es nicht.
type Konto struct {
	PasswortHash string    `json:"passwort_hash"`
	LokalerStart bool      `json:"lokaler_start,omitempty"` // noch kein selbst gewaehltes Listenpasswort
	Erstellt     time.Time `json:"erstellt"`
}

// SitzungEintrag speichert nur den Hash des Sitzungsschlüssels – wer die Datei liest,
// kann sich damit nicht anmelden.
type SitzungEintrag struct {
	Hash      string    `json:"hash"`
	Ablauf    time.Time `json:"ablauf"`
	Dauerhaft bool      `json:"dauerhaft,omitempty"`
}

const (
	minPasswort  = 10
	maxSitzungen = 20
)

var errPasswortGeaendert = errors.New("Das Passwort wurde zwischenzeitlich geaendert. Bitte erneut versuchen.")

// Compare-and-swap verhindert, dass zwei erste Passwortfestlegungen einander
// ueberschreiben oder dabei gleichzeitig geaenderte Profilangaben verlieren.
func (s *Speicher) ErsetzePasswort(altHash, neuHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.z.Konto == nil || s.z.Konto.PasswortHash != altHash {
		return errPasswortGeaendert
	}
	alt := s.z.Konto
	kopie := *alt
	kopie.PasswortHash = neuHash
	kopie.LokalerStart = false
	s.z.Konto = &kopie
	if err := s.sichern(); err != nil {
		s.z.Konto = alt
		return err
	}
	return nil
}

func sitzungsHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func PruefePasswortRegeln(passwort string) error {
	if utf8.RuneCountInString(passwort) < minPasswort {
		return errors.New("Das Passwort braucht mindestens 10 Zeichen.")
	}
	if utf8.RuneCountInString(passwort) > 200 {
		return errors.New("Das Passwort ist zu lang.")
	}
	return nil
}

// --- Speicher: Konto, Sitzungen, Pause, Verlauf-Schalter ---

func (s *Speicher) Konto() (Konto, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.z.Konto == nil {
		return Konto{}, false
	}
	return *s.z.Konto, true
}

func (s *Speicher) KontoVorhanden() bool {
	_, ok := s.Konto()
	return ok
}

// SetzeKonto legt das Konto an oder ändert es. Mit nurWennLeer schlägt es fehl,
// falls schon ein Konto existiert (Wettlauf zweier Browser beim Einrichten).
func (s *Speicher) SetzeKonto(k Konto, nurWennLeer bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if nurWennLeer && s.z.Konto != nil {
		return errors.New("Es gibt bereits ein Adminkonto.")
	}
	alt := s.z.Konto
	kopie := k
	s.z.Konto = &kopie
	if err := s.sichern(); err != nil {
		s.z.Konto = alt
		return err
	}
	return nil
}

func (s *Speicher) NeueSitzung(token string, dauer time.Duration, dauerhaft bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	jetzt := time.Now()
	behalten := s.z.Sitzungen[:0:0]
	for _, e := range s.z.Sitzungen {
		if e.Ablauf.After(jetzt) {
			behalten = append(behalten, e)
		}
	}
	if len(behalten) >= maxSitzungen {
		behalten = behalten[len(behalten)-maxSitzungen+1:]
	}
	alt := s.z.Sitzungen
	s.z.Sitzungen = append(behalten, SitzungEintrag{Hash: sitzungsHash(token), Ablauf: jetzt.Add(dauer), Dauerhaft: dauerhaft})
	if err := s.sichern(); err != nil {
		s.z.Sitzungen = alt
		return err
	}
	return nil
}

// PruefeSitzung liefert, ob der Sitzungsschlüssel gilt, und verlängert ihn bei Bedarf.
func (s *Speicher) PruefeSitzung(token string) bool {
	if token == "" {
		return false
	}
	h := sitzungsHash(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	jetzt := time.Now()
	for i, e := range s.z.Sitzungen {
		if e.Hash != h {
			continue
		}
		if !e.Ablauf.After(jetzt) {
			return false
		}
		// Gleitend verlängern, aber höchstens einmal am Tag schreiben.
		dauer := sitzungKurz
		if e.Dauerhaft {
			dauer = sitzungLang
		}
		if e.Ablauf.Sub(jetzt) < dauer-24*time.Hour || (!e.Dauerhaft && e.Ablauf.Sub(jetzt) < dauer/2) {
			s.z.Sitzungen[i].Ablauf = jetzt.Add(dauer)
			_ = s.sichern()
		}
		return true
	}
	return false
}

// BeendeAndereSitzungen meldet alle Geräte ab außer dem genannten (z. B. nach Passwortwechsel).
func (s *Speicher) BeendeAndereSitzungen(ausser string) {
	h := sitzungsHash(ausser)
	s.mu.Lock()
	defer s.mu.Unlock()
	var behalten []SitzungEintrag
	for _, e := range s.z.Sitzungen {
		if ausser != "" && e.Hash == h {
			behalten = append(behalten, e)
		}
	}
	s.z.Sitzungen = behalten
	_ = s.sichern()
}

func (s *Speicher) PauseBis() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.z.PauseBis
}

// SetzeRegelPause lässt die Sperren bis bis ruhen (Nullwert: Pause beenden). Eine neue Pause
// ersetzt die laufende. erweitert schließt die erweiterten Sperren ein und braucht den
// Einrichtungsschlüssel; den prüft der Aufrufer. Ohne erweitert bleibt eine laufende Pause
// der erweiterten Sperren höchstens so lang wie die neue: kürzen ja, verlängern nie. Sonst
// liefe sie unsichtbar weiter, nachdem die Oberfläche das Ende der Pause meldet.
func (s *Speicher) SetzeRegelPause(bis time.Time, erweitert bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	alt := s.z
	s.z.PauseBis = bis
	if erweitert || bis.IsZero() || s.z.KeyPauseBis.After(bis) {
		s.z.KeyPauseBis = bis
	}
	s.z.Stand++
	if err := s.sichern(); err != nil {
		s.z = alt
		return err
	}
	s.neuAufbauen()
	return nil
}

const (
	sitzungKurz = 12 * time.Hour
	sitzungLang = 30 * 24 * time.Hour
)

// Ordner ist der Datenordner (sainfra.json und weitere Zustandsdateien).
func (s *Speicher) Ordner() string { return filepath.Dir(s.pfad) }
