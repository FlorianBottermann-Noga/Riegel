package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
)

// Grenzen des öffentlichen Zugangs: Wenige Absender sollen ihn nicht für alle Geräte belegen,
// und wer ihn nur über das Internet erreicht, erfährt nichts über das Heimnetz.

func TestDoHGrenzenJeAdresse(t *testing.T) {
	for ip, want := range map[string]string{
		"203.0.113.9":            "203.0.113.9",
		"2001:db8:1:2:3:4:5:6":   "2001:db8:1:2::",
		"2001:db8:1:2:ffff::1":   "2001:db8:1:2::", // dasselbe /64-Netz zählt als eine Adresse
		"192.168.178.20":         "",               // Heimnetz zählt nur insgesamt
		"127.0.0.1":              "",
		"fd00::1":                "",
		"::ffff:198.51.100.4":    "198.51.100.4",
		"2001:db8:1:3::1":        "2001:db8:1:3::",
		"fe80::1":                "",
		"100.64.0.1":             "100.64.0.1",
		"2001:db8:aaaa:bbbb::17": "2001:db8:aaaa:bbbb::",
	} {
		if got := grenzAdresse(net.ParseIP(ip)); got != want {
			t.Errorf("grenzAdresse(%s) = %q, erwartet %q", ip, got, want)
		}
	}

	z := neuerZaehler()
	for i := range 3 {
		if !z.belege("a", 5, 3) {
			t.Fatalf("Platz %d für a abgelehnt", i)
		}
	}
	if z.belege("a", 5, 3) {
		t.Fatal("vierter Platz für dieselbe Adresse angenommen")
	}
	if !z.belege("b", 5, 3) || !z.belege("", 5, 3) {
		t.Fatal("andere Adresse oder Heimnetz abgelehnt")
	}
	if z.belege("c", 5, 3) || z.belege("", 5, 3) {
		t.Fatal("mehr als insgesamt erlaubt angenommen")
	}
	z.gibFrei("a")
	if !z.belege("a", 5, 3) {
		t.Fatal("frei gewordener Platz nicht wieder vergeben")
	}
	for _, adr := range []string{"a", "a", "a", "b", ""} {
		z.gibFrei(adr)
	}
	if z.gesamt != 0 || len(z.je) != 0 {
		t.Fatalf("Zähler nicht leer: %d %v", z.gesamt, z.je)
	}
}

func TestDoHVerteilerGibtPlaetzeFrei(t *testing.T) {
	v := &dohVerteiler{conns: make(chan net.Conn), ende: make(chan struct{}), offen: map[net.Conn]string{}, zaehler: neuerZaehler()}
	angenommen := make(chan net.Conn, dohVerbindungenJeAdr+1)
	go func() {
		for c := range v.conns {
			angenommen <- c
		}
	}()
	var offen []net.Conn
	for range dohVerbindungenJeAdr + 1 {
		a, b := net.Pipe()
		defer b.Close()
		v.uebergib(a, "203.0.113.9")
		offen = append(offen, a)
	}
	for ende := time.Now().Add(time.Second); len(angenommen) < dohVerbindungenJeAdr && time.Now().Before(ende); {
		time.Sleep(time.Millisecond)
	}
	if n := len(angenommen); n != dohVerbindungenJeAdr {
		t.Fatalf("%d Verbindungen von einer Adresse angenommen, erwartet %d", n, dohVerbindungenJeAdr)
	}
	// Die abgewiesene Verbindung ist zu.
	if _, err := offen[dohVerbindungenJeAdr].Write([]byte{1}); err == nil {
		t.Fatal("abgewiesene Verbindung offen")
	}
	// Schließt der HTTP-Server eine Verbindung, ist ihr Platz wieder frei.
	v.gibFrei(<-angenommen)
	a, b := net.Pipe()
	defer b.Close()
	v.uebergib(a, "203.0.113.9")
	select {
	case <-angenommen:
	case <-time.After(time.Second):
		t.Fatal("frei gewordener Platz nicht wieder vergeben")
	}
}

func TestDoHPlaetzeJeGeraet(t *testing.T) {
	_, d, g := dohTestUmgebung(t, false, 0)
	platz := d.geraetPlatz(g.ID)
	for range dohJeGeraet {
		platz <- struct{}{}
	}
	frage := func() int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, dohPfad+g.Token, bytes.NewReader(dohFrage(t, "example.org")))
		req.Header.Set("Content-Type", "application/dns-message")
		req.RemoteAddr = "203.0.113.9:4000"
		d.ServeHTTP(rec, req)
		return rec.Code
	}
	if c := frage(); c != http.StatusServiceUnavailable {
		t.Fatalf("Gerät mit allen Plätzen belegt: %d", c)
	}
	<-platz
	if c := frage(); c != http.StatusOK {
		t.Fatalf("Gerät mit freiem Platz: %d", c)
	}
}

func TestDoHEinrichtungFehlversucheUndFrist(t *testing.T) {
	sp, d, g := dohTestUmgebung(t, false, 0)
	if _, err := sp.AendereAnschluss(func(u *AnschlussEinstellung) error { u.Endpunkt = dohTestName; return nil }); err != nil {
		t.Fatal(err)
	}
	laden := func(code, von string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, dohProfilPfad+code, nil)
		req.RemoteAddr = von
		d.ServeHTTP(rec, req)
		return rec.Code
	}
	code, bis, err := d.ProfilCode(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(bis) < dohProfilGueltig-time.Minute {
		t.Fatalf("Code gilt nur bis %v", bis)
	}
	// Nach dem ersten Laden gilt der Code nur noch kurz.
	if c := laden(code, "203.0.113.50:4000"); c != http.StatusOK {
		t.Fatalf("erstes Laden: %d", c)
	}
	d.statMu.Lock()
	for _, c := range d.codes {
		if time.Until(c.bis) > dohNachLaden+time.Second {
			t.Errorf("nach dem Laden gilt der Code noch bis %v", c.bis)
		}
	}
	d.statMu.Unlock()
	if c := laden(code, "203.0.113.50:4000"); c != http.StatusOK {
		t.Fatalf("zweites Laden in der kurzen Frist: %d", c)
	}

	// Zu viele falsche Codes von einer Adresse: Dort gilt eine Weile auch der richtige nicht.
	code, _, _ = d.ProfilCode(g.ID)
	for range dohFehlJeAdr {
		if c := laden("falsch12345", "198.51.100.7:5000"); c != http.StatusNotFound {
			t.Fatalf("falscher Code: %d", c)
		}
	}
	if c := laden(code, "198.51.100.7:5001"); c != http.StatusNotFound {
		t.Fatalf("richtiger Code nach zu vielen Fehlversuchen: %d", c)
	}
	if c := laden(code, "203.0.113.51:4000"); c != http.StatusOK {
		t.Fatalf("richtiger Code von einer anderen Adresse: %d", c)
	}
	// Das Heimnetz zählt nicht.
	for range dohFehlJeAdr + 5 {
		laden("falsch12345", "192.168.178.30:5000")
	}
	if c := laden(code, "192.168.178.30:5001"); c != http.StatusOK {
		t.Fatalf("richtiger Code aus dem Heimnetz: %d", c)
	}
	// Zu viele Fehlversuche insgesamt: aus dem Internet eine Weile keine Einrichtung mehr.
	d.statMu.Lock()
	d.fehlAlle = dohFehl{anzahl: dohFehlGesamt, seit: time.Now()}
	d.statMu.Unlock()
	if c := laden(code, "203.0.113.52:4000"); c != http.StatusNotFound {
		t.Fatalf("richtiger Code nach zu vielen Fehlversuchen insgesamt: %d", c)
	}
	if c := laden(code, "192.168.178.31:4000"); c != http.StatusOK {
		t.Fatalf("aus dem Heimnetz nach zu vielen Fehlversuchen insgesamt: %d", c)
	}
	d.statMu.Lock()
	d.fehlAlle.seit = time.Now().Add(-dohFehlFenster)
	d.statMu.Unlock()
	if c := laden(code, "203.0.113.52:4000"); c != http.StatusOK {
		t.Fatalf("nach Ablauf der Sperrzeit: %d", c)
	}
}

// TestDoHLokaleNamenUndRekursion: Namen aus dem Heimnetz fragt Riegel nur für Geräte im Heimnetz
// beim Router nach. Nach draußen fragt es immer mit Rekursion.
func TestDoHLokaleNamenUndRekursion(t *testing.T) {
	var routerFragen atomic.Int32
	router := testDNSServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
		routerFragen.Add(1)
		m := new(dns.Msg)
		m.SetReply(r)
		rr, _ := dns.NewRR(r.Question[0].Name + " 60 IN A 192.168.178.1")
		m.Answer = append(m.Answer, rr)
		_ = w.WriteMsg(m)
	})
	var mu sync.Mutex
	var rekursion []bool
	upstream := testDNSServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
		mu.Lock()
		rekursion = append(rekursion, r.RecursionDesired)
		mu.Unlock()
		m := new(dns.Msg)
		m.SetReply(r)
		rr, _ := dns.NewRR(r.Question[0].Name + " 60 IN A 203.0.113.7")
		m.Answer = append(m.Answer, rr)
		_ = w.WriteMsg(m)
	})
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := NeuerDNSFilter(sp, []string{upstream})
	_, port, _ := net.SplitHostPort(router)
	f.routerPort = port
	f.SetzeRouter("127.0.0.1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := NeuerDoH(ctx, sp, f)

	frage := func(name string, rd bool) *dns.Msg {
		m := new(dns.Msg)
		m.SetQuestion(dns.Fqdn(name), dns.TypeA)
		m.RecursionDesired = rd
		return m
	}
	if a := dohAntwort(d, frage("drucker.fritz.box", true), net.ParseIP("203.0.113.9")); a.Rcode != dns.RcodeNameError || routerFragen.Load() != 0 {
		t.Fatalf("Name aus dem Heimnetz für ein Gerät im Internet: %v, Router gefragt: %d", a, routerFragen.Load())
	}
	if a := dohAntwort(d, frage("drucker.fritz.box", true), net.ParseIP("192.168.178.30")); len(a.Answer) != 1 || routerFragen.Load() != 1 {
		t.Fatalf("Name aus dem Heimnetz für ein Gerät zu Hause: %v", a)
	}
	a := dohAntwort(d, frage("example.org", false), net.ParseIP("203.0.113.9"))
	mu.Lock()
	defer mu.Unlock()
	if len(rekursion) != 1 || !rekursion[0] {
		t.Fatalf("nach draußen ohne Rekursion gefragt: %v", rekursion)
	}
	if len(a.Answer) != 1 || a.RecursionDesired {
		t.Fatalf("Antwort ohne Rekursionswunsch: %v", a)
	}
}

// Die Kennung des Geräts geht nie nach draußen, weder zum DNS-Server noch zum Router: Über
// DNS über HTTPS ist sie meist 0 und damit vorhersagbar. Die Antwort an das Gerät trägt
// wieder dessen Kennung.
func TestDNSKennungNachDraussenZufaellig(t *testing.T) {
	var mu sync.Mutex
	gesehen := map[string][]uint16{}
	server := func(wer, adresse string) string {
		return testDNSServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
			mu.Lock()
			gesehen[wer] = append(gesehen[wer], r.Id)
			mu.Unlock()
			m := new(dns.Msg)
			m.SetReply(r)
			rr, _ := dns.NewRR(r.Question[0].Name + " 60 IN A " + adresse)
			m.Answer = append(m.Answer, rr)
			_ = w.WriteMsg(m)
		})
	}
	router, upstream := server("router", "192.168.178.1"), server("upstream", "203.0.113.7")
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := NeuerDNSFilter(sp, []string{upstream})
	_, port, _ := net.SplitHostPort(router)
	f.routerPort = port
	f.SetzeRouter("127.0.0.1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := NeuerDoH(ctx, sp, f)

	const runden = 8
	for _, fall := range []struct {
		wer, name string
		kennung   uint16
		ip        string
	}{
		{"upstream", "example.org", 0, "203.0.113.9"},
		{"upstream", "example.net", 0x1234, "203.0.113.9"},
		{"router", "drucker.fritz.box", 0, "192.168.178.30"},
	} {
		mu.Lock()
		clear(gesehen)
		mu.Unlock()
		for range runden {
			m := new(dns.Msg)
			m.SetQuestion(dns.Fqdn(fall.name), dns.TypeA)
			m.Id = fall.kennung
			a, _ := d.beantworteMit(m, net.ParseIP(fall.ip))
			if a.Id != fall.kennung || len(a.Answer) != 1 {
				t.Fatalf("%s: Antwort mit Kennung %d statt %d: %v", fall.name, a.Id, fall.kennung, a)
			}
			if m.Id != fall.kennung {
				t.Fatalf("%s: Frage des Geräts verändert", fall.name)
			}
		}
		mu.Lock()
		kennungen := gesehen[fall.wer]
		mu.Unlock()
		verschieden := map[uint16]bool{}
		gleich := 0
		for _, k := range kennungen {
			verschieden[k] = true
			if k == fall.kennung {
				gleich++
			}
		}
		// Acht zufällige Kennungen sind praktisch nie alle gleich und nie alle die des Geräts.
		if len(kennungen) != runden || len(verschieden) < 2 || gleich > 1 {
			t.Fatalf("%s: Kennungen bei %s: %v", fall.name, fall.wer, kennungen)
		}
	}
}

// dohAntwort beantwortet eine Frage wie der Zugang für Geräte, ohne Gerät und Verlauf.
func dohAntwort(d *DoH, frage *dns.Msg, ip net.IP) *dns.Msg {
	m, _ := d.beantworteMit(frage, ip)
	return m
}

func testDNSServer(t *testing.T, h dns.HandlerFunc) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &dns.Server{PacketConn: pc, Handler: h}
	go func() { _ = s.ActivateAndServe() }()
	t.Cleanup(func() { _ = s.Shutdown() })
	return pc.LocalAddr().String()
}
