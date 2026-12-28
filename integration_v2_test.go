package main

import (
	"net"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestAliasTypenUndIPv6Transport(t *testing.T) {
	s, _ := LadeSpeicher(t.TempDir())
	neueV2Regel(t, s, "blocked.example.org", "key", true)
	f := NeuerDNSFilter(s, nil)
	for _, line := range []string{
		"alias.example.org. 60 IN CNAME blocked.example.org.",
		"alias.example.org. 60 IN HTTPS 0 blocked.example.org.",
		"alias.example.org. 60 IN SVCB 0 blocked.example.org.",
	} {
		rr, err := dns.NewRR(line)
		if err != nil {
			t.Fatal(err)
		}
		if f.cnameGesperrt(&dns.Msg{Answer: []dns.RR{rr}}) != "blocked.example.org" {
			t.Fatal("alias target bypassed block", line)
		}
	}
	conn, err := net.ListenPacket("udp6", "[::1]:0")
	if err != nil {
		t.Skipf("Runner unterstützt keinen IPv6-Loopback: %v", err)
	}
	server := &dns.Server{PacketConn: conn, Handler: f}
	go func() { _ = server.ActivateAndServe() }()
	defer server.Shutdown()
	for _, typ := range []uint16{dns.TypeA, dns.TypeAAAA} {
		q := new(dns.Msg)
		q.SetQuestion("blocked.example.org.", typ)
		answer, _, err := (&dns.Client{Net: "udp6", Timeout: 2 * time.Second}).Exchange(q, conn.LocalAddr().String())
		if err != nil || answer == nil || len(answer.Answer) != 1 {
			t.Fatal(typ, answer, err)
		}
		switch rr := answer.Answer[0].(type) {
		case *dns.A:
			if !rr.A.IsUnspecified() {
				t.Fatal(rr)
			}
		case *dns.AAAA:
			if !rr.AAAA.IsUnspecified() {
				t.Fatal(rr)
			}
		default:
			t.Fatal(rr)
		}
	}
}

func TestLokaleKorrekturAendertKeineSperre(t *testing.T) {
	s, _ := LadeSpeicher(t.TempDir())
	e := neueV2Regel(t, s, "example.org", "key", true)
	stand := s.Stand()
	k, err := s.KorrekturSpeichern(Korrektur{RegelID: e.ID, Ziel: "www.example.org", Begruendung: "Erlaubtes Hilfsangebot als konkreter Testfall."})
	if err != nil || k.ID == "" || s.Stand() != stand || !s.Entscheide("www.example.org").Gesperrt {
		t.Fatal(k, err)
	}
	reload, err := LadeSpeicher(s.Ordner())
	if err != nil || len(reload.z.Korrekturen) != 1 || !reload.Entscheide("www.example.org").Gesperrt {
		t.Fatal("correction or protection lost at restart", err)
	}
}
