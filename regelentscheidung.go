package main

import (
	"net/url"
	"sort"
	"strings"
	"time"
)

type Treffer struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Schutz string `json:"schutz"`
	Ziel   Ziel   `json:"ziel"`
}

type Entscheidung struct {
	Umleitung string    `json:"dns_umleitung,omitempty"`
	Gesperrt  bool      `json:"gesperrt"`
	Stand     uint64    `json:"stand"`
	Treffer   []Treffer `json:"treffende_regeln"`
	Bereich   string    `json:"wirksamkeitsbereich"`
	// Erlaubnis nennt den Eintrag aus „Immer erlauben“, der gegriffen hat.
	Erlaubnis *Erlaubnis `json:"erlaubnis,omitempty"`
	// Aufgehoben nennt die Sperren, die ohne diese Erlaubnis gegriffen hätten.
	Aufgehoben []Treffer `json:"aufgehobene_regeln,omitempty"`
	// Ausnahmen nennt Sperren, die hier wegen ihrer eigenen Ausnahme nicht greifen.
	Ausnahmen []AusnahmeTreffer `json:"ausnahmen,omitempty"`
	// Kurz nennt Sperren, die gerade mit „Kurz erlauben“ geöffnet sind.
	Kurz []KurzTreffer `json:"kurz_offen,omitempty"`
	// ausgenommen: Eine Erlaubnis, Ausnahme oder kurze Öffnung hat gegriffen. Dann prüft der
	// DNS-Filter auch die Weiterleitungen (CNAME) der Antwort nicht gegen die Sperren.
	ausgenommen bool
	// kurzBis: frühestes Ende einer kurzen Öffnung, die hier gegriffen hat (für die TTL).
	kurzBis time.Time
}

// KurzTreffer: Die Sperre hätte gegriffen, ist aber bis Bis kurz geöffnet.
type KurzTreffer struct {
	Treffer
	Bis time.Time `json:"bis"`
}

// AusnahmeTreffer: Die Sperre hätte gegriffen, ihre eigene Ausnahme nimmt den Namen aus.
type AusnahmeTreffer struct {
	Treffer
	Ausnahme Ziel `json:"ausnahme"`
}

type policyZiel struct {
	regel int
	ziel  Ziel
}

// PolicySnapshot is immutable after publication. DNS lookup visits suffixes only.
type PolicySnapshot struct {
	Stand         uint64
	regeln        []Eintrag
	exakt         map[string][]policyZiel
	suffix        map[string][]policyZiel
	muster        []policyZiel
	urls          []policyZiel
	funktionen    []policyZiel
	erlaubtExakt  map[string]Erlaubnis
	erlaubtSuffix map[string]Erlaubnis
	kurzBis       map[string]time.Time // Regel-ID → kurz geöffnet bis
	pause         time.Time
	keyPause      time.Time
}

func bauePolicy(z zustand) *PolicySnapshot {
	p := &PolicySnapshot{
		Stand: z.Stand, regeln: append([]Eintrag(nil), z.Eintraege...),
		exakt: map[string][]policyZiel{}, suffix: map[string][]policyZiel{},
		erlaubtExakt: map[string]Erlaubnis{}, erlaubtSuffix: map[string]Erlaubnis{},
		kurzBis: kurzFenster(z), pause: z.PauseBis, keyPause: z.KeyPauseBis,
	}
	for _, e := range z.Erlaubnisse {
		if e.Subdomains {
			p.erlaubtSuffix[e.Wert] = e
		} else {
			p.erlaubtExakt[e.Wert] = e
		}
	}
	for i, e := range p.regeln {
		if !e.Aktiv {
			continue
		}
		for _, ziel := range e.RegelZiele() {
			t := policyZiel{regel: i, ziel: ziel}
			switch ziel.Typ {
			case "funktion":
				p.funktionen = append(p.funktionen, t)
			case "url":
				p.urls = append(p.urls, t)
			case "muster":
				p.muster = append(p.muster, t)
			case "domain":
				if ziel.Subdomains {
					p.suffix[ziel.Wert] = append(p.suffix[ziel.Wert], t)
				} else {
					p.exakt[ziel.Wert] = append(p.exakt[ziel.Wert], t)
				}
			}
		}
	}
	return p
}

// erlaubnisFuer sucht den Eintrag aus „Immer erlauben“, der host erfasst: zuerst genau,
// dann über die übergeordneten Domains mit Subdomains.
func (p *PolicySnapshot) erlaubnisFuer(host string) (Erlaubnis, bool) {
	if len(p.erlaubtExakt) == 0 && len(p.erlaubtSuffix) == 0 {
		return Erlaubnis{}, false
	}
	if e, ok := p.erlaubtExakt[host]; ok {
		return e, true
	}
	for name := host; name != ""; {
		if e, ok := p.erlaubtSuffix[name]; ok {
			return e, true
		}
		i := strings.IndexByte(name, '.')
		if i < 0 {
			break
		}
		name = name[i+1:]
	}
	return Erlaubnis{}, false
}

func regelName(e Eintrag) string {
	if e.Bezeichnung != "" {
		return e.Bezeichnung
	}
	return e.Wert
}

// entscheide prüft in dieser Reihenfolge: 1. „Immer erlauben“ (gilt vor jeder Sperre),
// 2. die Sperren mit ihren eigenen Ausnahmen. kurz bricht beim ersten Ergebnis ab.
func (p *PolicySnapshot) entscheide(wert string, pauseNormal bool, jetzt time.Time, kurz bool) Entscheidung {
	out := Entscheidung{Stand: p.Stand, Treffer: []Treffer{}, Bereich: "dns"}
	host := strings.ToLower(strings.TrimSuffix(wert, "."))
	urlZiel := strings.Contains(wert, "://")
	if urlZiel {
		out.Bereich = "browser"
		u, err := url.Parse(wert)
		if err != nil {
			return out
		}
		host = strings.ToLower(u.Hostname())
	}
	if e, ok := p.erlaubnisFuer(host); ok {
		out.ausgenommen = true
		if kurz {
			return out
		}
		ohne := p.sperren(wert, host, urlZiel, pauseNormal, jetzt, false)
		out.Erlaubnis = &e
		out.Aufgehoben = ohne.Treffer
		out.Ausnahmen = ohne.Ausnahmen
		return out
	}
	d := p.sperren(wert, host, urlZiel, pauseNormal, jetzt, kurz)
	d.Bereich = out.Bereich
	return d
}

// sperren wendet die Sperren samt ihren eigenen Ausnahmen an, ohne „Immer erlauben“.
func (p *PolicySnapshot) sperren(wert, host string, urlZiel, pauseNormal bool, jetzt time.Time, kurz bool) Entscheidung {
	out := Entscheidung{Stand: p.Stand, Treffer: []Treffer{}, Bereich: "dns"}
	gesehen := map[string]bool{}
	ausgenommen := map[string]bool{}
	pruefe := func(t policyZiel) bool {
		e := p.regeln[t.regel]
		if gesehen[e.ID] || (e.Schutz == "normal" && (pauseNormal || jetzt.Before(p.pause))) || (e.Schutz == "key" && jetzt.Before(p.keyPause)) {
			return false
		}
		if bis := p.kurzBis[e.ID]; jetzt.Before(bis) {
			out.ausgenommen = true
			if out.kurzBis.IsZero() || bis.Before(out.kurzBis) {
				out.kurzBis = bis
			}
			if !kurz && !ausgenommen[e.ID] {
				ausgenommen[e.ID] = true
				out.Kurz = append(out.Kurz, KurzTreffer{Treffer: Treffer{ID: e.ID, Name: regelName(e), Schutz: e.Schutz, Ziel: t.ziel}, Bis: bis})
			}
			return false
		}
		for _, x := range e.Ausnahmen {
			if zielPasst(x, wert) {
				out.ausgenommen = true
				if !kurz && !ausgenommen[e.ID] {
					ausgenommen[e.ID] = true
					out.Ausnahmen = append(out.Ausnahmen, AusnahmeTreffer{
						Treffer: Treffer{ID: e.ID, Name: regelName(e), Schutz: e.Schutz, Ziel: t.ziel}, Ausnahme: x})
				}
				return false
			}
		}
		gesehen[e.ID] = true
		out.Gesperrt = true
		if !kurz {
			out.Treffer = append(out.Treffer, Treffer{ID: e.ID, Name: regelName(e), Schutz: e.Schutz, Ziel: t.ziel})
		}
		return kurz
	}
	for _, t := range p.exakt[host] {
		if pruefe(t) {
			return out
		}
	}
	for name := host; name != ""; {
		for _, t := range p.suffix[name] {
			if pruefe(t) {
				return out
			}
		}
		i := strings.IndexByte(name, '.')
		if i < 0 {
			break
		}
		name = name[i+1:]
	}
	for _, t := range p.muster {
		if passtMuster(t.ziel.Wert, host) && pruefe(t) {
			return out
		}
	}
	if urlZiel {
		for _, t := range p.urls {
			if zielPasst(t.ziel, wert) && pruefe(t) {
				return out
			}
		}
	}
	return out
}

// sperrArt sagt, welche aktive Sperre host samt allen Subdomains erfasst, unabhängig von Pausen
// und „Kurz erlauben“: "key" für eine erweiterte, "normal" für eine andere, "" für keine. Sperren
// nur genau dieser Adresse zählen nicht, die Ausnahmen einer Sperre gelten. "erlaubt" heißt: Ein
// Eintrag in „Immer erlauben“ erfasst host; er ist deshalb nicht gesperrt, welche Sperren es
// auch gibt, und eine weitere Sperre änderte daran nichts.
// Der Verlauf zeigt damit, ob eine Website jetzt gesperrt ist.
func (p *PolicySnapshot) sperrArt(host string) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if _, ok := p.erlaubnisFuer(host); ok {
		return "erlaubt"
	}
	art := ""
	pruefe := func(t policyZiel) bool {
		e := p.regeln[t.regel]
		for _, x := range e.Ausnahmen {
			if zielPasst(x, host) {
				return false
			}
		}
		if e.Schutz == "key" {
			art = "key"
			return true
		}
		art = "normal"
		return false
	}
	for name := host; name != ""; {
		for _, t := range p.suffix[name] {
			if pruefe(t) {
				return art
			}
		}
		i := strings.IndexByte(name, '.')
		if i < 0 {
			break
		}
		name = name[i+1:]
	}
	for _, t := range p.muster {
		if passtMuster(t.ziel.Wert, host) && pruefe(t) {
			return art
		}
	}
	return art
}

func (s *Speicher) Entscheide(wert string) Entscheidung {
	p := s.policy.Load()
	d := p.entscheide(wert, false, time.Now(), false)
	if !d.Gesperrt && !strings.Contains(wert, "://") {
		d.Umleitung = p.funktionsZiel(wert, time.Now())
	}
	return d
}

func (p *PolicySnapshot) hosts(jetzt time.Time) []string {
	set := map[string]bool{}
	for _, e := range p.regeln {
		if !e.Aktiv || (e.Schutz == "normal" && jetzt.Before(p.pause)) || (e.Schutz == "key" && jetzt.Before(p.keyPause)) || jetzt.Before(p.kurzBis[e.ID]) {
			continue
		}
		for _, z := range e.RegelZiele() {
			if z.Typ != "domain" {
				continue
			}
			// Only enumerable hosts; never invent www/m or broaden exact rules.
			if p.entscheide(z.Wert, false, jetzt, true).Gesperrt {
				set[z.Wert] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for d := range set {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// nrptGrenze begrenzt die Namensräume einer Windows-Namensauflösungsregel (NRPT).
const nrptGrenze = 10000

// nrptNamensraeume liefert die Namensräume, deren Auflösung an den lokalen DNS-Filter geht:
// je Domainziel einer aktiven, gerade nicht pausierten Regel die Domain selbst und alle
// Subdomains. Ob ein Name tatsächlich gesperrt ist (genauer Host, Ausnahmen), entscheidet
// weiterhin der Filter. Pausierte Regeln fallen heraus, damit eine Pause auch dann wirkt,
// wenn der Filter nicht erreichbar ist.
func (p *PolicySnapshot) nrptNamensraeume(jetzt time.Time) ([]string, bool) {
	set := map[string]bool{}
	for _, e := range p.regeln {
		if !e.Aktiv || (e.Schutz == "normal" && jetzt.Before(p.pause)) || (e.Schutz == "key" && jetzt.Before(p.keyPause)) {
			continue
		}
		for _, z := range e.RegelZiele() {
			if z.Typ != "domain" || z.Wert == "" || strings.ContainsAny(z.Wert, " \t\r\n*\"'`;,") {
				continue
			}
			set[z.Wert] = true
			set["."+z.Wert] = true
		}
	}
	out := make([]string, 0, len(set))
	for d := range set {
		out = append(out, d)
	}
	sort.Strings(out)
	if len(out) > nrptGrenze {
		return out[:nrptGrenze], false
	}
	return out, true
}
