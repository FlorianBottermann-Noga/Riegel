package main

import "strings"

// Anbieter sind die wählbaren DNS-Server für erlaubte Anfragen.
type Anbieter struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Beschreibung string   `json:"beschreibung"`
	Server       []string `json:"server"`
}

var anbieterListe = []Anbieter{
	{ID: "quad9", Name: "Quad9", Beschreibung: "Schweiz, datenschutzfreundlich, blockt zusätzlich Schadseiten (empfohlen)", Server: []string{"9.9.9.9:53", "149.112.112.112:53"}},
	{ID: "cloudflare", Name: "Cloudflare", Beschreibung: "sehr schnell", Server: []string{"1.1.1.1:53", "1.0.0.1:53"}},
	{ID: "google", Name: "Google", Beschreibung: "weit verbreitet", Server: []string{"8.8.8.8:53", "8.8.4.4:53"}},
}

func findeAnbieter(id string) (Anbieter, bool) {
	for _, a := range anbieterListe {
		if a.ID == id {
			return a, true
		}
	}
	return Anbieter{}, false
}

// Grundwerte kommen aus den Startoptionen.
type Grundwerte struct {
	Upstream []string
}

// Wirksam sind die tatsächlich verwendeten Werte.
type Wirksam struct {
	Adresse  string   `json:"adresse"`
	Router   string   `json:"router"`
	Anbieter string   `json:"anbieter"`
	Upstream []string `json:"upstream"`
}

// Konfig verbindet gespeicherte Einstellungen und Grundwerte und wendet sie an.
type Konfig struct {
	sp    *Speicher
	f     *DNSFilter
	grund Grundwerte
}

func NeueKonfig(sp *Speicher, f *DNSFilter, g Grundwerte) *Konfig {
	k := &Konfig{sp: sp, f: f, grund: g}
	k.Anwenden()
	return k
}

func (k *Konfig) Wirksam() Wirksam {
	e := k.sp.Einstellungen()
	// Riegel antwortet auf diesem Rechner; lokale Namen wie fritz.box gehen nur bei
	// eingeschaltetem Heimnetz-Anschluss an den dort eingetragenen Router.
	w := Wirksam{Adresse: "127.0.0.1"}
	if h := k.sp.Heimnetz(); h.Adresse != "" {
		w.Router = h.Router
	}
	switch a, ok := findeAnbieter(e.Anbieter); {
	case ok:
		w.Anbieter, w.Upstream = a.ID, a.Server
	case e.Anbieter == "eigener" && len(e.Upstream) > 0:
		w.Anbieter, w.Upstream = "eigener", e.Upstream
	default:
		w.Upstream = k.grund.Upstream
		w.Anbieter = "eigener"
		for _, a := range anbieterListe {
			if strings.Join(a.Server, ",") == strings.Join(w.Upstream, ",") {
				w.Anbieter = a.ID
			}
		}
	}
	return w
}

func (k *Konfig) Anwenden() {
	w := k.Wirksam()
	if w.Adresse != "" {
		k.f.SetzePruefAdresse(w.Adresse)
	}
	k.f.SetzeRouter(w.Router)
	k.f.SetzeUpstreams(w.Upstream)
}
