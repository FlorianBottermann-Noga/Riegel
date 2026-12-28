package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
)

//go:embed katalog/recherche-2026-10-05.json
var katalogDaten []byte

type Dienst struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Kategorien  []string `json:"category_ids"`
	Domains     []string `json:"seed_domains"`
	Quellen     []string `json:"source_urls"`
	Beleg       string   `json:"evidence"`
	Datum       *string  `json:"verification_date"`
	Getestet    bool     `json:"network_tested"`
	Freigegeben bool     `json:"approved_for_activation"`
	Umfang      string   `json:"scope"`
}

type Kategorie struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Beschreibung string `json:"description"`
}

type Profil struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Kategorien []string `json:"category_ids"`
	Optional   []string `json:"optional_category_ids"`
	Features   []string `json:"features"`
}

type Katalog struct {
	Dienste    []Dienst    `json:"services"`
	Kategorien []Kategorie `json:"categories"`
	Profile    []Profil    `json:"profiles"`
}

type KatalogFreigabe struct {
	DienstID     string    `json:"dienst_id"`
	KatalogStand string    `json:"katalog_stand"`
	Dossier      string    `json:"pruefdossier"`
	NetzGetestet bool      `json:"netz_getestet"`
	Datum        time.Time `json:"datum"`
}

func leseKatalog() Katalog {
	var k Katalog
	if err := json.Unmarshal(katalogDaten, &k); err != nil {
		panic(err)
	}
	return k
}

var dienstKatalog = leseKatalog()

func katalogStand() string {
	h := sha256.Sum256(katalogDaten)
	return hex.EncodeToString(h[:])
}

// katalogStandVorher ist der Katalog bis Riegel 5.2. Seitdem änderten sich nur Angaben zur
// Herkunft, keine Domain. Freigaben für diesen Stand gelten deshalb weiter; sonst verlören
// Gruppen beim nächsten Neuberechnen ihre Ziele.
const katalogStandVorher = "ac2c66df1fc6757b318494a7da43e5f6e5fad9d0045a7035896874cd4d6d0518"

func (f KatalogFreigabe) gilt() bool {
	return f.NetzGetestet && (f.KatalogStand == katalogStand() || f.KatalogStand == katalogStandVorher)
}

func findeDienst(id string) (Dienst, bool) {
	for _, d := range dienstKatalog.Dienste {
		if d.ID == id {
			return d, true
		}
	}
	return Dienst{}, false
}

func (s *Speicher) KatalogFreigeben(stand uint64, f KatalogFreigabe) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if stand != s.z.Stand || f.KatalogStand != katalogStand() {
		return ErrKonflikt
	}
	d, ok := findeDienst(f.DienstID)
	if !ok || d.Beleg == "verification_pending" {
		return errors.New("Für diesen Kandidaten fehlt ein ausreichender Quellenbeleg.")
	}
	if !f.NetzGetestet || len(strings.TrimSpace(f.Dossier)) < 30 || len(f.Dossier) > 4000 {
		return errors.New("Freigabe benötigt ein Prüfdossier: Website/App, beobachtete Endpunkte und Negativtest benachbarter Dienste.")
	}
	for _, domain := range d.Domains {
		if _, err := NormalisiereZiel(Ziel{Typ: "domain", Wert: domain, Subdomains: true}); err != nil {
			return err
		}
	}
	alt := s.z
	s.z.Freigaben = map[string]KatalogFreigabe{}
	for id, f := range alt.Freigaben {
		s.z.Freigaben[id] = f
	}
	f.Datum = time.Now().UTC()
	s.z.Freigaben[f.DienstID] = f
	s.z.Eintraege = append([]Eintrag(nil), alt.Eintraege...)
	for i, e := range s.z.Eintraege {
		if e.Art != "gruppe" {
			continue
		}
		p, err := loeseGruppe(s.z, e.Wert)
		if err != nil {
			s.z = alt
			return err
		}
		if e.Schutz == "key" {
			e.Ziele, e.Festgehalten = erhalteZiele(e.Ziele, p.Ziele)
		} else {
			e.Ziele = p.Ziele
		}
		s.z.Eintraege[i] = e
	}
	s.z.Stand++
	if err := s.sichern(); err != nil {
		s.z = alt
		return err
	}
	s.neuAufbauen()
	return nil
}

type Gruppe struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Mitglieder   []string `json:"mitglieder"`
	EigeneRegeln []Ziel   `json:"eigene_regeln"`
}

type GruppenVorschau struct {
	Ziele        []Ziel   `json:"ziele"`
	Ausstehend   []string `json:"ausstehend"`
	KatalogStand string   `json:"katalog_stand"`
	Stand        uint64   `json:"stand"`
}

func loeseGruppe(z zustand, referenz string) (GruppenVorschau, error) {
	out := GruppenVorschau{Ziele: []Ziel{}, Ausstehend: []string{}, KatalogStand: katalogStand(), Stand: z.Stand}
	aktiv := map[string]bool{}
	besucht := 0
	var besuche func(string, []string) error
	besuche = func(ref string, pfad []string) error {
		besucht++
		if besucht > 10000 || len(pfad) > 24 {
			return errors.New("Die Gruppe überschreitet die zulässige Größe oder Tiefe.")
		}
		if aktiv[ref] {
			return errors.New("Gruppen dürfen keine Zyklen enthalten.")
		}
		aktiv[ref] = true
		defer delete(aktiv, ref)
		pfad = append(append([]string(nil), pfad...), ref)
		teile := strings.SplitN(ref, ":", 2)
		if len(teile) != 2 {
			return errors.New("Mitglied muss dienst:, kategorie:, profil: oder gruppe: verwenden.")
		}
		typ, id := teile[0], teile[1]
		switch typ {
		case "dienst":
			d, ok := findeDienst(id)
			if !ok {
				return ErrNichtGefunden
			}
			f, frei := z.Freigaben[id]
			if !frei || !f.gilt() || d.Beleg == "verification_pending" {
				out.Ausstehend = append(out.Ausstehend, d.ID)
				return nil
			}
			for _, domain := range d.Domains {
				if len(out.Ziele) >= 1000000 {
					return errors.New("Gruppen dürfen höchstens eine Million Ziele enthalten.")
				}
				out.Ziele = append(out.Ziele, Ziel{Typ: "domain", Wert: domain, Subdomains: true, Pfad: pfad})
			}
		case "kategorie":
			existiert := false
			for _, k := range dienstKatalog.Kategorien {
				existiert = existiert || k.ID == id
			}
			if !existiert {
				return ErrNichtGefunden
			}
			for _, d := range dienstKatalog.Dienste {
				for _, k := range d.Kategorien {
					if k == id {
						if err := besuche("dienst:"+d.ID, pfad); err != nil {
							return err
						}
					}
				}
			}
		case "profil":
			for _, p := range dienstKatalog.Profile {
				if p.ID == id {
					for _, k := range p.Kategorien {
						if err := besuche("kategorie:"+k, pfad); err != nil {
							return err
						}
					}
					for _, id := range p.Features {
						if _, ok := findeFunktion(id); ok {
							out.Ziele = append(out.Ziele, Ziel{Typ: "funktion", Wert: id, Pfad: pfad})
						}
					}
					return nil
				}
			}
			return ErrNichtGefunden
		case "feed":
			for _, f := range z.Feeds {
				if f.QuelleID == id {
					for _, ziel := range f.Ziele {
						ziel.Pfad = pfad
						if len(out.Ziele) >= 1000000 {
							return errors.New("Gruppen dürfen höchstens eine Million Ziele enthalten.")
						}
						out.Ziele = append(out.Ziele, ziel)
					}
					return nil
				}
			}
			return errors.New("Feed noch nicht geprüft und übernommen.")
		case "gruppe":
			for _, g := range z.Gruppen {
				if g.ID != id {
					continue
				}
				for _, member := range g.Mitglieder {
					if err := besuche(member, pfad); err != nil {
						return err
					}
				}
				for _, ziel := range g.EigeneRegeln {
					ziel.Subdomains = true
					ziel.Pfad = pfad
					if len(out.Ziele) >= 1000000 {
						return errors.New("Gruppen dürfen höchstens eine Million Ziele enthalten.")
					}
					out.Ziele = append(out.Ziele, ziel)
				}
				return nil
			}
			return ErrNichtGefunden
		default:
			return errors.New("Unbekannter Mitgliedstyp.")
		}
		return nil
	}
	if err := besuche(referenz, nil); err != nil {
		return out, err
	}
	sort.Strings(out.Ausstehend)
	return out, nil
}

func (s *Speicher) GruppenVorschau(ref string) (GruppenVorschau, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return loeseGruppe(s.z, ref)
}

func (s *Speicher) GruppeSpeichern(stand uint64, g Gruppe, master bool) (Gruppe, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if stand != s.z.Stand {
		return Gruppe{}, ErrKonflikt
	}
	g.Name = strings.TrimSpace(g.Name)
	if len(g.Name) == 0 || len(g.Name) > 120 || len(g.Mitglieder)+len(g.EigeneRegeln) == 0 || len(g.Mitglieder)+len(g.EigeneRegeln) > 500 {
		return Gruppe{}, errors.New("Gruppe benötigt einen Namen und 1–500 Mitglieder oder Domains.")
	}
	for i, ziel := range g.EigeneRegeln {
		ziel.Subdomains = true
		n, err := NormalisiereZiel(ziel)
		if err != nil || n.Typ != "domain" {
			return Gruppe{}, errors.New("Eigene Gruppenziele müssen gültige Domains sein.")
		}
		g.EigeneRegeln[i] = n
	}
	alt := s.z
	neu := s.z
	neu.Gruppen = append([]Gruppe(nil), alt.Gruppen...)
	neu.Eintraege = append([]Eintrag(nil), alt.Eintraege...)
	if g.ID == "" {
		g.ID = neueID()
		neu.Gruppen = append(neu.Gruppen, g)
	} else {
		gefunden := false
		for i, v := range neu.Gruppen {
			if v.ID == g.ID {
				neu.Gruppen[i] = g
				gefunden = true
			}
		}
		if !gefunden {
			return Gruppe{}, ErrNichtGefunden
		}
	}
	if _, err := loeseGruppe(neu, "gruppe:"+g.ID); err != nil {
		return Gruppe{}, err
	}
	for i, e := range neu.Eintraege {
		if e.Art != "gruppe" {
			continue
		}
		p, err := loeseGruppe(neu, e.Wert)
		if err != nil {
			return Gruppe{}, err
		}
		n := e
		n.Ziele, n.Festgehalten = p.Ziele, 0
		if e.Schutz == "key" {
			// Maßstab ist die Gruppe vor und nach dieser Änderung, nicht der Bestand der Sperre:
			// Was eine erweiterte Sperre aus einem früheren Feed- oder Katalogstand festhält,
			// gehört nicht zu dieser Änderung und bleibt, mit und ohne Schlüssel.
			vorher, err := loeseGruppe(alt, e.Wert)
			if err != nil {
				return Gruppe{}, err
			}
			bestand, entfernt := ohneEntfernte(e.Ziele, vorher.Ziele, p.Ziele)
			if entfernt && !master {
				return Gruppe{}, ErrMaster
			}
			n.Ziele, n.Festgehalten = erhalteZiele(bestand, p.Ziele)
		}
		neu.Eintraege[i] = n
	}
	neu.Stand++
	s.z = neu
	if err := s.sichern(); err != nil {
		s.z = alt
		return Gruppe{}, err
	}
	s.neuAufbauen()
	return g, nil
}

// ohneEntfernte nimmt aus bestand die Ziele heraus, die vorher zur Gruppe gehörten und nachher
// fehlen, und meldet, ob es solche gibt.
func ohneEntfernte(bestand, vorher, nachher []Ziel) ([]Ziel, bool) {
	bleibt := make(map[string]bool, len(nachher))
	for _, z := range nachher {
		bleibt[zielKennung(z)] = true
	}
	var weg map[string]bool
	for _, z := range vorher {
		if k := zielKennung(z); !bleibt[k] {
			if weg == nil {
				weg = map[string]bool{}
			}
			weg[k] = true
		}
	}
	if weg == nil {
		return bestand, false
	}
	out := make([]Ziel, 0, len(bestand))
	for _, z := range bestand {
		if !weg[zielKennung(z)] {
			out = append(out, z)
		}
	}
	return out, true
}
