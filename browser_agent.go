package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type BrowserGeraet struct {
	Art       string    `json:"art,omitempty"`
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	TokenHash string    `json:"token_hash"`
	Erstellt  time.Time `json:"erstellt"`
}

type BrowserStatus struct {
	DNSProbe     *bool     `json:"dns_probe,omitempty"`
	NRPT         *bool     `json:"nrpt,omitempty"`
	NRPTZeit     time.Time `json:"nrpt_zeit,omitempty"`
	Stand        uint64    `json:"stand"`
	Hash         string    `json:"hash"`
	Faehigkeiten []string  `json:"faehigkeiten"`
	Fehler       string    `json:"fehler,omitempty"`
	Unterwegs    string    `json:"unterwegs,omitempty"` // nur noch angenommen: meldeten Agenten mit WireGuard-Tunnel (bis 5.0.0-dev)
	Zeit         time.Time `json:"zeit"`
}

type BrowserKonfig struct {
	URL      string `json:"url"`
	ID       string `json:"id"`
	Token    string `json:"token"`
	Zentrale string `json:"zentrale"`
}

func (s *Speicher) GeraetKoppeln(name, art string) (BrowserGeraet, string, error) {
	if art != "browser" && art != "hosts" {
		return BrowserGeraet{}, "", errors.New("Unbekannte Geräteart.")
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return BrowserGeraet{}, "", errors.New("Bitte einen Gerätenamen mit höchstens 100 Zeichen angeben.")
	}
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return BrowserGeraet{}, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(tokenBytes)
	g := BrowserGeraet{Art: art, ID: neueID(), Name: name, TokenHash: sitzungsHash(token), Erstellt: time.Now().UTC()}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.z.BrowserGeraete) >= 100 {
		return BrowserGeraet{}, "", errors.New("Höchstens 100 gekoppelte Browsergeräte.")
	}
	alt := s.z
	s.z.BrowserGeraete = append(append([]BrowserGeraet(nil), alt.BrowserGeraete...), g)
	if err := s.sichern(); err != nil {
		s.z = alt
		return BrowserGeraet{}, "", err
	}
	return g, token, nil
}

// LokaleAgentKopplung legt für den Durchsetzungsdienst dieses Rechners einmalig eine
// Gerätekopplung an und schreibt sie in eine nur für System und Administratoren lesbare
// Datei. Eine gültige vorhandene Kopplung bleibt unverändert.
func (s *Speicher) LokaleAgentKopplung(pfad, url string) error {
	if b, err := os.ReadFile(pfad); err == nil {
		var k BrowserKonfig
		if json.Unmarshal(b, &k) == nil && k.URL == url && k.Zentrale == s.OeffentlicherSchluessel() && s.geraetGekoppelt(k.ID, k.Token, "hosts") {
			s.lokalerAgent.Store(k.ID)
			return nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	g, token, err := s.GeraetKoppeln("Dieser Rechner (Durchsetzung)", "hosts")
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(BrowserKonfig{URL: url, ID: g.ID, Token: token, Zentrale: s.OeffentlicherSchluessel()}, "", "  ")
	if err != nil {
		return err
	}
	if err := browserDateiSchreiben(pfad, b); err != nil {
		return err
	}
	s.lokalerAgent.Store(g.ID)
	return nil
}

func (s *Speicher) geraetGekoppelt(id, token, art string) bool {
	if id == "" || token == "" {
		return false
	}
	hash := sitzungsHash(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.z.BrowserGeraete {
		if g.ID == id && g.Art == art && gleich(g.TokenHash, hash) {
			return true
		}
	}
	return false
}

func (w *Web) browserAuth(r *http.Request) string {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return ""
	}
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "" || len(token) > 100 {
		return ""
	}
	hash := sitzungsHash(token)
	w.sp.mu.Lock()
	defer w.sp.mu.Unlock()
	for _, g := range w.sp.z.BrowserGeraete {
		if gleich(g.TokenHash, hash) {
			if (g.Art == "hosts") != strings.Contains(r.URL.Path, "/agent/") {
				return ""
			}
			return g.ID
		}
	}
	return ""
}

func browserAgentPfad(p string) bool {
	return p == "/api/v2/browser/policy" || p == "/api/v2/browser/status" || p == "/api/v2/agent/policy" || p == "/api/v2/agent/status" ||
		p == "/api/v2/agent/auftrag" || p == "/api/v2/agent/ergebnis"
}

func (w *Web) browserRouten(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v2/browser/koppeln", w.browserKoppeln)
	mux.HandleFunc("GET /api/v2/browser", w.browserListe)
	mux.HandleFunc("GET /api/v2/browser/policy", w.browserPolicy)
	mux.HandleFunc("POST /api/v2/browser/status", w.browserStatus)
	mux.HandleFunc("GET /api/v2/agent/policy", w.agentPolicy)
	mux.HandleFunc("POST /api/v2/agent/status", w.browserStatus)
}

func (w *Web) browserKoppeln(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Art  string `json:"art"`
	}
	if !liesStrikt(rw, r, &in) || !w.eingerichtetOderFehler(rw) {
		return
	}
	if in.Art == "" {
		in.Art = "browser"
	}
	g, token, err := w.sp.GeraetKoppeln(in.Name, in.Art)
	if err != nil {
		regelFehler(rw, err)
		return
	}
	schema := "http"
	if r.TLS != nil {
		schema = "https"
	}
	json200(rw, BrowserKonfig{URL: schema + "://" + r.Host, ID: g.ID, Token: token, Zentrale: w.sp.OeffentlicherSchluessel()})
}

func (s *Speicher) SignierteBrowserPolicy(id string) SigniertePolicy {
	s.mu.Lock()
	defer s.mu.Unlock()
	regeln := []Eintrag{}
	for _, e := range s.z.Eintraege {
		if e.Art != "url" {
			continue
		}
		if e, ok := urlRegelMitErlaubnissen(e, s.z.Erlaubnisse); ok {
			regeln = append(regeln, e)
		}
	}
	p := PolicyV2{Version: 2, Stand: s.z.Stand, GeraetID: id, Regeln: regeln, PauseBis: s.z.PauseBis, KeyPauseBis: s.z.KeyPauseBis,
		Faehigkeiten: []string{"dnr_url_v1", "domain_exceptions_v1", "scheduled_pause", "spa_navigation"}}
	return signierePolicy(p, s.privaterSchluessel())
}

func (w *Web) browserPolicy(rw http.ResponseWriter, r *http.Request) {
	id := w.browserAuth(r)
	if id == "" {
		fehler(rw, http.StatusUnauthorized, "Gerätekopplung erforderlich.")
		return
	}
	json200(rw, w.sp.SignierteBrowserPolicy(id))
}

func (w *Web) browserStatus(rw http.ResponseWriter, r *http.Request) {
	id := w.browserAuth(r)
	if id == "" {
		fehler(rw, http.StatusUnauthorized, "Gerätekopplung erforderlich.")
		return
	}
	var in BrowserStatus
	if !liesStrikt(rw, r, &in) {
		return
	}
	if len(in.Fehler) > 300 || len(in.Unterwegs) > 300 || len(in.Faehigkeiten) > 10 || len(in.Hash) > 64 {
		fehler(rw, 422, "Ungültiger Browserstatus.")
		return
	}
	p := w.sp.SignierteBrowserPolicy(id)
	if strings.Contains(r.URL.Path, "/agent/") {
		p = w.sp.SignierteGeraetePolicy(id)
	}
	if in.Fehler == "" && (in.Hash != p.Hash || in.Stand != w.sp.Stand()) {
		fehler(rw, 409, "Bitte aktuellen Browserstand anwenden.")
		return
	}
	in.Zeit = time.Now().UTC()
	w.browserMu.Lock()
	if w.browserStaende == nil {
		w.browserStaende = map[string]BrowserStatus{}
	}
	w.browserStaende[id] = in
	w.browserMu.Unlock()
	json200(rw, map[string]bool{"ok": true})
}

func hatFaehigkeit(s BrowserStatus, wert string) bool {
	for _, f := range s.Faehigkeiten {
		if f == wert {
			return true
		}
	}
	return false
}

func (w *Web) browserBereit() bool {
	w.browserMu.Lock()
	staende := make(map[string]BrowserStatus, len(w.browserStaende))
	for id, s := range w.browserStaende {
		staende[id] = s
	}
	w.browserMu.Unlock()
	for id, s := range staende {
		if time.Since(s.Zeit) < 2*time.Minute && s.Fehler == "" && hatFaehigkeit(s, "dnr_url_v1") && hatFaehigkeit(s, "domain_exceptions_v1") && s.Hash == w.sp.SignierteBrowserPolicy(id).Hash {
			return true
		}
	}
	return false
}

func (w *Web) browserListe(rw http.ResponseWriter, r *http.Request) {
	w.sp.mu.Lock()
	geraete := append([]BrowserGeraet(nil), w.sp.z.BrowserGeraete...)
	w.sp.mu.Unlock()
	w.browserMu.Lock()
	staende := make(map[string]BrowserStatus, len(w.browserStaende))
	for id, s := range w.browserStaende {
		staende[id] = s
	}
	w.browserMu.Unlock()
	out := []map[string]any{}
	for _, g := range geraete {
		s := staende[g.ID]
		policy := w.sp.SignierteBrowserPolicy(g.ID)
		if g.Art == "hosts" {
			policy = w.sp.SignierteGeraetePolicy(g.ID)
		}
		aktuell := s.Hash != "" && s.Hash == policy.Hash
		out = append(out, map[string]any{"id": g.ID, "name": g.Name, "art": g.Art, "status": s,
			"online":    !s.Zeit.IsZero() && time.Since(s.Zeit) < 2*time.Minute,
			"angewandt": aktuell && s.Stand == w.sp.Stand() && time.Since(s.Zeit) < 2*time.Minute && s.Fehler == "", "soll_stand": w.sp.Stand()})
	}
	json200(rw, map[string]any{"geraete": out, "hinweis": "Nur gekoppelte aktive Browserprofile sind abgedeckt. Inkognito, Gastprofile, andere Browser und deaktivierte Erweiterungen sind gesondert zu prüfen."})
}

func (s *Speicher) SignierteGeraetePolicy(id string) SigniertePolicy {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := PolicyV2{Version: 2, Stand: s.z.Stand, GeraetID: id, Regeln: s.z.Eintraege, Erlaubnisse: s.z.Erlaubnisse, KurzBis: kurzFenster(s.z), PauseBis: s.z.PauseBis,
		KeyPauseBis: s.z.KeyPauseBis, Faehigkeiten: []string{"exact_host", "domain_tree_partial", "origin_exceptions", "global_allow", "short_open", "scheduled_pause"}}
	return signierePolicy(p, s.privaterSchluessel())
}

func (w *Web) agentPolicy(rw http.ResponseWriter, r *http.Request) {
	id := w.browserAuth(r)
	if id == "" {
		fehler(rw, http.StatusUnauthorized, "Gerätekopplung erforderlich.")
		return
	}
	p := w.sp.SignierteGeraetePolicy(id)
	if len(p.Inhalt) > 40<<20 {
		fehler(rw, 422, "Policy überschreitet das Hosts-Agent-Budget. DNS-Filter verwenden.")
		return
	}
	json200(rw, p)
}

// urlRegelMitErlaubnissen überträgt „Immer erlauben“ auf eine URL-Sperre für die Erweiterung,
// die nur Ausnahmen mit Subdomains kennt. Erfasst eine Erlaubnis alle Namen der Sperre, fällt
// sie weg (ok = false). Eine Erlaubnis für eine tiefere Subdomain wird zur Ausnahme der Sperre.
// Eine Erlaubnis ohne Subdomains für einen Teil einer Sperre mit Subdomains lässt sich dort
// nicht genau abbilden; dann bleibt die Erweiterung strenger als der DNS-Filter.
func urlRegelMitErlaubnissen(e Eintrag, erlaubnisse []Erlaubnis) (Eintrag, bool) {
	u, err := url.Parse(e.Wert)
	if err != nil {
		return e, true
	}
	host := strings.ToLower(u.Hostname())
	ausnahmen := append([]Ziel(nil), e.Ausnahmen...)
	for _, a := range erlaubnisse {
		switch {
		case a.Subdomains && (host == a.Wert || strings.HasSuffix(host, "."+a.Wert)):
			return e, false
		case !a.Subdomains && host == a.Wert && !e.Subdomains:
			return e, false
		case a.Subdomains && e.Subdomains && strings.HasSuffix(a.Wert, "."+host):
			ausnahmen = append(ausnahmen, a.Ziel())
		}
	}
	if len(ausnahmen) > 100 {
		ausnahmen = ausnahmen[:100]
	}
	e.Ausnahmen = ausnahmen
	return e, true
}
