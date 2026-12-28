package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/miekg/dns"
)

const gesundheitsName = "sainfra-gesundheit.home.arpa"

type dnsPruefZiele struct {
	UDP string
	TCP string
}

// Nur die eigene Instanz kann mit dem bei ihrem Start erzeugten Token antworten.
// Die Probe ist unabhängig vom Internet und umgeht absichtliche DNS-Sperren.
func (f *DNSFilter) gesundheitsAntwort(r *dns.Msg) *dns.Msg {
	m := new(dns.Msg)
	m.SetReply(r)
	m.Authoritative = true
	if r.Question[0].Qtype == dns.TypeTXT && r.Question[0].Qclass == dns.ClassINET {
		m.Answer = []dns.RR{&dns.TXT{
			Hdr: dns.RR_Header{Name: r.Question[0].Name, Rrtype: dns.TypeTXT, Class: dns.ClassINET, Ttl: 0},
			Txt: []string{f.gesundheitsToken},
		}}
	}
	return m
}

func lokalePruefAdresse(adresse string) string {
	host, port, err := net.SplitHostPort(adresse)
	if err != nil {
		return adresse
	}
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	} else if host == "::" {
		host = "::1"
	}
	return net.JoinHostPort(host, port)
}

func (f *DNSFilter) bereit(ctx context.Context) error {
	if f.dnsAus.Load() {
		return nil // bewusst gewählter Betrieb nur mit Weboberfläche/Hosts-Agent
	}
	ziele := f.pruefZiele.Load()
	if !f.aktiv.Load() || ziele == nil {
		return fmt.Errorf("DNS-Filter ist nicht bereit")
	}
	for _, probe := range []struct{ netz, adresse string }{{"udp", ziele.UDP}, {"tcp", ziele.TCP}} {
		m := new(dns.Msg)
		m.SetQuestion(dns.Fqdn(gesundheitsName), dns.TypeTXT)
		client := &dns.Client{Net: probe.netz, Timeout: time.Second}
		a, _, err := client.ExchangeContext(ctx, m, probe.adresse)
		if err != nil {
			return fmt.Errorf("DNS-%s nicht bereit: %w", strings.ToUpper(probe.netz), err)
		}
		if a == nil || a.Rcode != dns.RcodeSuccess || len(a.Answer) != 1 {
			return fmt.Errorf("DNS-%s liefert keine gültige Bereitschaftsantwort", probe.netz)
		}
		txt, ok := a.Answer[0].(*dns.TXT)
		if !ok || len(txt.Txt) != 1 || txt.Txt[0] != f.gesundheitsToken {
			return fmt.Errorf("DNS-%s antwortet nicht als diese Riegel-Instanz", probe.netz)
		}
	}
	return nil
}

// Öffentlich, aber ohne Konto-, Netzwerk- oder Builddetails. Der bestehende
// Host-/CSRF-Schutz gilt weiterhin. HTTP 200 bedeutet: alle gewählten Dienste bereit.
func (w *Web) bereitschaft(rw http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2500*time.Millisecond)
	defer cancel()
	err := w.dns.bereit(ctx)
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		rw.WriteHeader(http.StatusServiceUnavailable)
		json200(rw, map[string]any{"bereit": false, "dns": "nicht bereit"})
		return
	}
	dnsStand := "bereit"
	if w.dns.dnsAus.Load() {
		dnsStand = "aus"
	}
	result := map[string]any{"bereit": true, "dns": dnsStand}
	if remoteIP(r).IsLoopback() && r.URL.Query().Get("filter") == "1" {
		h := w.filterHealth(time.Now())
		paused, _ := w.dns.Pausiert()
		result["domainfilter"] = h.Angewandt != nil && !paused && dnsStand == "bereit"
	}
	json200(rw, result)
}
