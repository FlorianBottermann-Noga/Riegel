package main

import (
	"net"
	"time"

	"github.com/miekg/dns"
)

// dnsFilterAntwortet prüft, ob der lokale DNS-Filter unter server:53 antwortet. Gefragt wird
// der Prüfname, den nur Riegel beantwortet; er zählt nicht als Nutzung.
func dnsFilterAntwortet(server string) bool {
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(pruefName), dns.TypeA)
	c := &dns.Client{Net: "udp", Timeout: 1500 * time.Millisecond}
	antwort, _, err := c.Exchange(m, net.JoinHostPort(server, "53"))
	return err == nil && antwort != nil && antwort.Rcode == dns.RcodeSuccess && len(antwort.Answer) > 0
}
