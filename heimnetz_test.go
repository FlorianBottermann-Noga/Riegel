package main

import (
	"context"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestHeimnetzEinstellungPruefung(t *testing.T) {
	adressen := []string{"10.20.30.40", "10.0.0.5"}
	for _, falsch := range []HeimnetzEinstellung{
		{Adresse: "10.20.30.40"},                            // Port fehlt
		{Adresse: "10.20.30.40:0"},                          // Port ungültig
		{Adresse: "127.0.0.1:53"},                           // Loopback ist kein Heimnetz
		{Adresse: "8.8.8.8:53"},                             // öffentlich
		{Adresse: "10.20.30.99:53"},                         // gehört nicht zu diesem Rechner
		{Adresse: "[fd00::1]:53"},                           // nur IPv4
		{Adresse: "10.20.30.40:53", Router: "9.9.9.9"},      // Router öffentlich
		{Adresse: "10.20.30.40:53", Router: "10.20.30.40"},  // Router = dieser Rechner
		{Adresse: "10.20.30.40:53", Router: "speedport.ip"}, // Router als Name
	} {
		if _, err := PruefeHeimnetz(falsch, adressen); err == nil {
			t.Errorf("%+v angenommen", falsch)
		}
	}
	e, err := PruefeHeimnetz(HeimnetzEinstellung{Adresse: " 10.20.30.40:5300 ", Router: "10.20.30.1"}, adressen)
	if err != nil || e.Adresse != "10.20.30.40:5300" || e.Router != "10.20.30.1" {
		t.Fatalf("gültige Einstellung: %+v %v", e, err)
	}
	if e, err := PruefeHeimnetz(HeimnetzEinstellung{Router: "10.20.30.1"}, adressen); err != nil || e != (HeimnetzEinstellung{}) {
		t.Fatalf("Ausschalten muss alles leeren: %+v %v", e, err)
	}
}

func frageDNS(t *testing.T, adresse, name string) (*dns.Msg, error) {
	t.Helper()
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), dns.TypeA)
	a, _, err := (&dns.Client{Net: "udp", Timeout: 500 * time.Millisecond}).Exchange(m, adresse)
	return a, err
}

func TestHeimnetzBeantwortetMitDenselbenRegeln(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	neueV2Regel(t, sp, "dundle.com", "key", true)
	f := NeuerDNSFilter(sp, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := NeuesHeimnetz(ctx, f)
	h.wiederholung = 20 * time.Millisecond

	// Port belegt (z. B. ein DNS-Container): Fehler melden, nach Freigabe selbst übernehmen.
	halter, adresse := belegeDNSPort(t, "127.0.0.1")
	h.Setze(adresse)
	for ende := time.Now().Add(2 * time.Second); h.Status().Fehler == "" && time.Now().Before(ende); {
		time.Sleep(5 * time.Millisecond)
	}
	if st := h.Status(); st.Aktiv || st.Fehler == "" || st.Adresse != adresse {
		t.Fatalf("belegter Port: %+v", st)
	}
	halter.Close()
	for ende := time.Now().Add(5 * time.Second); !h.Status().Aktiv && time.Now().Before(ende); {
		time.Sleep(10 * time.Millisecond)
	}
	if st := h.Status(); !st.Aktiv || st.Fehler != "" {
		t.Fatalf("nach Freigabe nicht aktiv: %+v", st)
	}

	// Andere Geräte bekommen 127.0.0.1 statt 0.0.0.0: iOS 27 fragt sonst über Mobilfunk nach.
	a, err := frageDNS(t, adresse, "www.dundle.com")
	if err != nil || len(a.Answer) != 1 || a.Answer[0].(*dns.A).A.String() != "127.0.0.1" {
		t.Fatalf("gesperrte Subdomain im Heimnetz: %v %v", a, err)
	}
	q := new(dns.Msg)
	q.SetQuestion("www.dundle.com.", dns.TypeAAAA)
	if a, _, err := (&dns.Client{Net: "udp", Timeout: 500 * time.Millisecond}).Exchange(q, adresse); err != nil || len(a.Answer) != 1 || a.Answer[0].(*dns.AAAA).AAAA.String() != "::1" {
		t.Fatalf("gesperrte Subdomain im Heimnetz (AAAA): %v %v", a, err)
	}
	if a, err := frageDNS(t, adresse, "dns.google"); err != nil || len(a.Answer) != 1 || a.Answer[0].(*dns.A).A.String() != "127.0.0.1" {
		t.Fatalf("DoH-Anbieter im Heimnetz: %v %v", a, err)
	}
	if a, err := frageDNS(t, adresse, "mask.icloud.com"); err != nil || a.Rcode != dns.RcodeNameError {
		t.Fatalf("Privat-Relay-Signal im Heimnetz: %v %v", a, err)
	}
	if n := h.Status().Anfragen; n < 2 {
		t.Fatalf("Heimnetz-Anfragen nicht gezählt: %d", n)
	}

	// Ausschalten schließt den Listener.
	h.Setze("")
	time.Sleep(50 * time.Millisecond)
	if _, err := frageDNS(t, adresse, "www.dundle.com"); err == nil {
		t.Fatal("Listener antwortet nach dem Ausschalten")
	}
	if st := h.Status(); st.Aktiv || st.Adresse != "" {
		t.Fatalf("Status nach dem Ausschalten: %+v", st)
	}
}

func TestHeimnetzAPI(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	glasLeeren()
	f := NeuerDNSFilter(sp, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	k := &Konfig{sp: sp, f: f}
	w := NeuesWeb(sp, f, k)
	w.localHost = "127.0.0.1:8053"
	w.heimnetz = NeuesHeimnetz(ctx, f)
	h := w.Handler()
	lokal := map[string]string{"Host": "127.0.0.1:8053"}

	if c, _ := anfrage(t, h, "GET", "/api/heimnetz", nil, lokal); c != 401 {
		t.Fatalf("ohne Anmeldung: %d", c)
	}
	legeKontoAn(t, h)
	if c, j := anfrage(t, h, "GET", "/api/heimnetz", nil, lokal); c != 200 || j["adressen"] == nil || j["status"] == nil {
		t.Fatalf("GET: %d %v", c, j)
	}
	if c, _ := anfrage(t, h, "POST", "/api/heimnetz", map[string]string{"adresse": "8.8.8.8:53"}, lokal); c != 400 {
		t.Fatalf("öffentliche Adresse: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/heimnetz", map[string]any{"adresse": "", "fremd": 1}, lokal); c != 422 {
		t.Fatalf("unbekanntes Feld: %d", c)
	}
	adressen := heimnetzAdressen()
	if len(adressen) == 0 {
		t.Skip("keine private Adresse auf diesem Testrechner")
	}
	portHolder, ziel := belegeDNSPort(t, adressen[0])
	portHolder.Close()
	if c, j := anfrage(t, h, "POST", "/api/heimnetz", map[string]string{"adresse": ziel, "router": ""}, lokal); c != 200 || sp.Heimnetz().Adresse != ziel {
		t.Fatalf("Einschalten: %d %v %+v", c, j, sp.Heimnetz())
	}
	for ende := time.Now().Add(3 * time.Second); !w.heimnetz.Status().Aktiv && time.Now().Before(ende); {
		time.Sleep(10 * time.Millisecond)
	}
	if !w.heimnetz.Status().Aktiv {
		t.Fatalf("Listener startet nicht: %+v", w.heimnetz.Status())
	}
	if c, _ := anfrage(t, h, "POST", "/api/heimnetz", map[string]string{"adresse": ""}, lokal); c != 200 || sp.Heimnetz().Adresse != "" {
		t.Fatalf("Ausschalten: %d", c)
	}
	if w.heimnetz.Status().Adresse != "" {
		t.Fatal("Listener bleibt nach dem Ausschalten eingetragen")
	}
}

func TestHeimnetzRouterNurMitAnschluss(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := NeuerDNSFilter(sp, nil)
	k := &Konfig{sp: sp, f: f}
	if err := sp.SetzeHeimnetz(HeimnetzEinstellung{Adresse: "10.20.30.40:5300", Router: "10.20.30.1"}); err != nil {
		t.Fatal(err)
	}
	k.Anwenden()
	if f.Router() != "10.20.30.1" {
		t.Fatalf("Router für lokale Namen fehlt: %q", f.Router())
	}
	if err := sp.SetzeHeimnetz(HeimnetzEinstellung{}); err != nil {
		t.Fatal(err)
	}
	k.Anwenden()
	if f.Router() != "" {
		t.Fatalf("Router bleibt ohne Heimnetz-Anschluss: %q", f.Router())
	}
}
