package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

var (
	ErrKonflikt = errors.New("Der Stand hat sich geändert. Bitte Vorschau neu laden.")
	ErrMaster   = errors.New("Diese Änderung benötigt den Einrichtungsschlüssel.")
	ErrZiel     = errors.New("Ungültiges Ziel.")
)

// Ziel bewahrt die Reichweite. URL-Queries bleiben geordnet und unverändert.
type Ziel struct {
	Typ        string   `json:"ziel_typ"`
	Wert       string   `json:"wert"`
	Subdomains bool     `json:"subdomains"`
	PfadModus  string   `json:"pfad_modus,omitempty"`
	QueryModus string   `json:"query_modus,omitempty"`
	Pfad       []string `json:"gruppenpfad,omitempty"`
}

func NormalisiereZiel(z Ziel) (Ziel, error) {
	if strings.IndexFunc(z.Wert, unicode.IsControl) >= 0 {
		return Ziel{}, errors.New("Steuerzeichen sind nicht zulässig.")
	}
	s := strings.TrimSpace(z.Wert)
	if len(s) == 0 || len(s) > 4096 || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return Ziel{}, errors.New("Bitte eine Adresse ohne Steuerzeichen eingeben (maximal 4096 Zeichen).")
	}
	if z.Typ == "funktion" {
		if _, ok := findeFunktion(s); !ok || z.Subdomains || z.PfadModus != "" || z.QueryModus != "" {
			return Ziel{}, errors.New("Unbekannte Funktionsregel oder ungültige Optionen.")
		}
		z.Wert, z.Pfad = s, nil
		return z, nil
	}
	if z.Typ != "domain" && z.Typ != "url" {
		return Ziel{}, errors.New("Erlaubte Zieltypen: domain oder url.")
	}
	if z.PfadModus != "" && z.PfadModus != "exakt" && z.PfadModus != "unterpfade" {
		return Ziel{}, errors.New("Unbekannter Pfadmodus.")
	}
	if z.QueryModus != "" && z.QueryModus != "exakt" {
		return Ziel{}, errors.New("Queries werden ausschließlich exakt verglichen.")
	}
	z.Pfad = nil
	if strings.HasPrefix(s, "*.") && z.Typ == "domain" {
		z.Subdomains = true
		s = strings.TrimPrefix(s, "*.")
	}
	if strings.Contains(s, "*") {
		return Ziel{}, errors.New("Nur *.domain ist zulässig; bestehende Muster bleiben erhalten.")
	}
	if z.Typ == "domain" {
		if strings.ContainsAny(s, "/?#:@\\") || z.PfadModus != "" || z.QueryModus != "" {
			return Ziel{}, errors.New("Eine Domain enthält weder Schema noch Pfad oder Port. Für ganze URLs bitte URL wählen.")
		}
		host, err := normalisiereHost(s)
		if err != nil {
			return Ziel{}, err
		}
		z.Wert = host
		return z, nil
	}
	u, err := url.Parse(s)
	if err == nil {
		u.Scheme = strings.ToLower(u.Scheme)
	}
	if err != nil || u.Opaque != "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Ziel{}, errors.New("Nur vollständige HTTP-/HTTPS-URLs ohne Zugangsdaten sind zulässig.")
	}
	if strings.Contains(s, "#") || strings.Contains(s, "\\") {
		return Ziel{}, errors.New("Fragmente und Rückstriche sind keine unterstützten Netzwerkziele.")
	}
	host, err := normalisiereHost(u.Hostname())
	if err != nil {
		return Ziel{}, err
	}
	if strings.HasSuffix(u.Host, ":") {
		return Ziel{}, errors.New("Leere Ports sind nicht zulässig.")
	}
	port := u.Port()
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return Ziel{}, errors.New("Ungültiger Port.")
		}
		if (u.Scheme == "https" && n == 443) || (u.Scheme == "http" && n == 80) {
			port = ""
		} else {
			port = strconv.Itoa(n)
		}
	}
	if _, err := url.QueryUnescape(u.RawQuery); err != nil {
		return Ziel{}, errors.New("Ungültige Prozentkodierung in der Query.")
	}
	for _, c := range u.RawQuery {
		if c <= 32 || c >= 127 || strings.ContainsRune("\"'<>"+string(rune(96)), c) {
			return Ziel{}, errors.New("Bitte Sonderzeichen in der Query prozentkodieren.")
		}
	}
	u.Host = host
	if port != "" {
		u.Host = net.JoinHostPort(host, port)
	}
	if u.Path == "" {
		u.Path = "/"
	}
	// Dot-segments are rejected until an identical browser normal form is proven.
	for _, part := range strings.Split(u.Path, "/") {
		if part == "." || part == ".." {
			return Ziel{}, errors.New("Bitte eine URL ohne . oder .. im Pfad eingeben.")
		}
	}
	z.Wert = u.String()
	if z.PfadModus == "" {
		z.PfadModus = "exakt"
	}
	z.QueryModus = "exakt"
	return z, nil
}

func normalisiereHost(s string) (string, error) {
	s = strings.TrimSuffix(strings.ToLower(s), ".")
	if net.ParseIP(s) != nil || strings.Contains(s, ":") {
		return "", errors.New("IP-Adressen sind keine DNS-Sperrziele.")
	}
	host, err := idna.Lookup.ToASCII(s)
	if err != nil || len(host) > 253 || !strings.Contains(host, ".") {
		return "", ErrZiel
	}
	labels := strings.Split(host, ".")
	// Browsers also accept shortened, decimal, octal and hexadecimal IP forms.
	last := labels[len(labels)-1]
	if last == "" {
		return "", ErrZiel
	}
	if _, err := strconv.ParseUint(last, 0, 64); err == nil || (last[0] >= '0' && last[0] <= '9') {
		return "", errors.New("Numerische IP-Schreibweisen sind nicht zulässig.")
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", ErrZiel
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return "", ErrZiel
			}
		}
	}
	if suffix, _ := publicsuffix.PublicSuffix(host); suffix == host {
		return "", errors.New("Ganze öffentliche und private Domain-Endungen dürfen nicht gesperrt werden.")
	}
	if istLokal(host) || host == "localhost" || host == "router" {
		return "", errors.New("Lokale Verwaltungsadressen dürfen nicht gesperrt werden.")
	}
	for _, suffix := range lokaleEndungen {
		if host == strings.TrimPrefix(suffix, ".") || strings.HasSuffix(host, suffix) {
			return "", errors.New("Lokale Verwaltungsadressen dürfen nicht gesperrt werden.")
		}
	}
	return host, nil
}

func zielPasst(z Ziel, wert string) bool {
	if z.Typ == "muster" {
		return passtMuster(z.Wert, wert)
	}
	host := wert
	if z.Typ == "url" {
		u, e1 := url.Parse(z.Wert)
		v, e2 := url.Parse(wert)
		if e1 != nil || e2 != nil || u.Scheme != v.Scheme || u.Port() != v.Port() || u.RawQuery != v.RawQuery || u.ForceQuery != v.ForceQuery {
			return false
		}
		p, q := u.EscapedPath(), v.EscapedPath()
		if p != q && !(z.PfadModus == "unterpfade" && strings.HasPrefix(q, strings.TrimSuffix(p, "/")+"/")) {
			return false
		}
		host = strings.ToLower(v.Hostname())
		return host == u.Hostname() || (z.Subdomains && strings.HasSuffix(host, "."+u.Hostname()))
	}
	if strings.Contains(wert, "://") {
		u, err := url.Parse(wert)
		if err != nil {
			return false
		}
		host = u.Hostname()
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return host == z.Wert || (z.Subdomains && strings.HasSuffix(host, "."+z.Wert))
}

func zielHash(stand uint64, z Ziel) string {
	b, _ := json.Marshal(struct {
		Stand uint64
		Ziel  Ziel
	}{stand, z})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func (e Eintrag) Ziel() Ziel {
	return Ziel{Typ: e.Art, Wert: e.Wert, Subdomains: e.Subdomains, PfadModus: e.PfadModus, QueryModus: e.QueryModus}
}

func (e Eintrag) RegelZiele() []Ziel {
	if e.Art == "app" || e.Art == "gruppe" {
		return e.Ziele
	}
	return []Ziel{e.Ziel()}
}

func schwaechtRegel(alt, neu Eintrag, loeschen bool) bool {
	if alt.Schutz != "key" {
		return false
	}
	if loeschen || neu.Schutz != "key" || (alt.Aktiv && !neu.Aktiv) {
		return true
	}
	// Index containment so protected feed updates remain linear at one million targets.
	type zielSchluessel struct {
		typ, wert, pfad, query string
	}
	index := make(map[zielSchluessel]uint8, len(neu.RegelZiele()))
	for _, b := range neu.RegelZiele() {
		k := zielSchluessel{b.Typ, b.Wert, b.PfadModus, b.QueryModus}
		if b.Subdomains {
			index[k] |= 2
		} else {
			index[k] |= 1
		}
	}
	entfernt := false
	for _, a := range alt.RegelZiele() {
		bits := index[zielSchluessel{a.Typ, a.Wert, a.PfadModus, a.QueryModus}]
		if bits == 0 || (a.Subdomains && bits&2 == 0) {
			entfernt = true
			break
		}
	}
	// Mehr Minuten für „Kurz erlauben“ schwächen die Sperre ebenso.
	return entfernt || neueAusnahme(alt.Ausnahmen, neu.Ausnahmen) || neu.KurzMinuten > alt.KurzMinuten
}

// neueAusnahme meldet, ob neu eine Ausnahme enthält, die alt nicht hatte. Nur hinzugefügte
// oder erweiterte Ausnahmen schwächen eine Sperre; entfernte machen sie strenger.
func neueAusnahme(alt, neu []Ziel) bool {
	bisher := map[string]bool{}
	for _, x := range alt {
		b, _ := json.Marshal(x)
		bisher[string(b)] = true
	}
	for _, x := range neu {
		b, _ := json.Marshal(x)
		if !bisher[string(b)] {
			return true
		}
	}
	return false
}

func (s *Speicher) Stand() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.z.Stand
}

func (s *Speicher) MasterHash() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.z.MasterHash
}

func (s *Speicher) RegelAendern(stand uint64, neu Eintrag, loeschen, master bool) (Eintrag, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if neu.ID == "" && neu.Idempotenz != "" {
		for _, e := range s.z.Eintraege {
			if e.Idempotenz == neu.Idempotenz {
				if neu.AnfrageHash != "" && neu.AnfrageHash == e.AnfrageHash {
					return e, nil
				}
				return Eintrag{}, ErrKonflikt
			}
		}
	}
	if stand != s.z.Stand {
		return Eintrag{}, ErrKonflikt
	}
	if neu.Schutz != "normal" && neu.Schutz != "key" {
		return Eintrag{}, errors.New("Schutzart muss normal oder key sein.")
	}
	if !kurzStufeGueltig(neu.KurzMinuten) {
		return Eintrag{}, errors.New("Kurz erlauben: bitte 5, 10, 15, 30 oder 60 Minuten am Tag wählen.")
	}
	if neu.KurzMinuten > 0 && neu.Art != "domain" {
		return Eintrag{}, errors.New("Kurz erlauben gibt es nur für ganze Websites.")
	}
	alt := s.z
	s.z.Eintraege = append([]Eintrag(nil), alt.Eintraege...)
	index := -1
	var vorher Eintrag
	for i, e := range s.z.Eintraege {
		if e.ID == neu.ID && neu.ID != "" {
			index, vorher = i, e
			if schwaechtRegel(e, neu, loeschen) && !master {
				return Eintrag{}, ErrMaster
			}
			neu.Erstellt = e.Erstellt
			break
		}
	}
	if index < 0 && (neu.ID != "" || loeschen) {
		return Eintrag{}, ErrNichtGefunden
	}
	if index < 0 {
		neu.ID = neueID()
		neu.UrsprungID = neu.ID
		neu.Erstellt = time.Now().UTC()
	}
	neu.Geaendert = time.Now().UTC()
	neu.SchluesselRef = ""
	if neu.Schutz == "key" {
		neu.SchluesselRef = "master"
	}
	switch {
	case loeschen:
		s.z.Eintraege = append(s.z.Eintraege[:index], s.z.Eintraege[index+1:]...)
	case index < 0:
		s.z.Eintraege = append(s.z.Eintraege, neu)
	default:
		s.z.Eintraege[index] = neu
	}
	if index >= 0 {
		s.kurzNachAenderung(vorher, neu, loeschen, time.Now())
	}
	s.z.Stand++
	if err := s.sichern(); err != nil {
		s.z = alt
		return Eintrag{}, err
	}
	s.neuAufbauen()
	return neu, nil
}
