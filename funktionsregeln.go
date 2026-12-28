package main

import (
	"strings"
	"time"

	"github.com/miekg/dns"
)

type FunktionsRegel struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Ziel   string   `json:"ziel"`
	Hosts  []string `json:"hosts"`
	Quelle string   `json:"quelle"`
}

var funktionsRegeln = []FunktionsRegel{
	{ID: "google_safesearch", Name: "Google SafeSearch", Ziel: "forcesafesearch.google.com",
		Hosts:  []string{"www.google.com", "www.google.de", "www.google.fr", "www.google.co.uk", "www.google.it", "www.google.es", "www.google.nl", "www.google.at", "www.google.ch"},
		Quelle: "https://support.google.com/websearch/answer/186669"},
	{ID: "bing_safesearch", Name: "Bing SafeSearch", Ziel: "strict.bing.com",
		Hosts:  []string{"www.bing.com", "edgeservices.bing.com"},
		Quelle: "https://support.microsoft.com/en-us/bing/blocking-explicit-content-with-safesearch"},
	{ID: "youtube_restricted", Name: "YouTube Restricted Mode (streng)", Ziel: "restrict.youtube.com",
		Hosts:  []string{"www.youtube.com", "m.youtube.com", "youtubei.googleapis.com", "youtube.googleapis.com", "www.youtube-nocookie.com"},
		Quelle: "https://knowledge.workspace.google.com/admin/youtube/control-youtube-content-available-to-users"},
}

func findeFunktion(id string) (FunktionsRegel, bool) {
	for _, f := range funktionsRegeln {
		if f.ID == id {
			return f, true
		}
	}
	return FunktionsRegel{}, false
}

func (p *PolicySnapshot) funktionsZiel(host string, jetzt time.Time) string {
	for _, t := range p.funktionen {
		e := p.regeln[t.regel]
		if (e.Schutz == "normal" && jetzt.Before(p.pause)) || (e.Schutz == "key" && jetzt.Before(p.keyPause)) {
			continue
		}
		f, ok := findeFunktion(t.ziel.Wert)
		if !ok {
			continue
		}
		for _, name := range f.Hosts {
			if name != host {
				continue
			}
			ausgenommen := false
			for _, x := range e.Ausnahmen {
				ausgenommen = ausgenommen || zielPasst(x, host)
			}
			if !ausgenommen {
				return f.Ziel
			}
		}
	}
	return ""
}

func (f *DNSFilter) funktionsAntwort(r *dns.Msg, client *dns.Client) *dns.Msg {
	name := strings.ToLower(strings.TrimSuffix(r.Question[0].Name, "."))
	ziel := f.speicher.policy.Load().funktionsZiel(name, time.Now())
	if ziel == "" {
		return nil
	}
	if f.Gesperrt(ziel) {
		return sperrAntwort(r)
	}
	m := new(dns.Msg)
	m.SetReply(r)
	m.RecursionAvailable = true
	alias := &dns.CNAME{Hdr: dns.RR_Header{Name: r.Question[0].Name, Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: 60}, Target: dns.Fqdn(ziel)}
	if r.Question[0].Qtype != dns.TypeA && r.Question[0].Qtype != dns.TypeAAAA {
		m.Answer = []dns.RR{alias}
		return m
	}
	q := new(dns.Msg)
	q.SetQuestion(dns.Fqdn(ziel), r.Question[0].Qtype)
	for _, up := range f.Upstreams() {
		answer, _, err := client.Exchange(q, up)
		if err == nil && answer != nil && answer.Rcode == dns.RcodeSuccess {
			if f.cnameGesperrt(answer) != "" {
				return sperrAntwort(r)
			}
			m.Answer = append([]dns.RR{alias}, answer.Answer...)
			return m
		}
	}
	m.Rcode = dns.RcodeServerFailure // never silently fall back to unrestricted search
	return m
}
