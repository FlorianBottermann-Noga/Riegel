package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func hinweisArten(h []Hinweis) string {
	var arten []string
	for _, x := range h {
		arten = append(arten, x.Art)
		if x.Text == "" || len(x.Text) > 110 || strings.ContainsAny(x.Text, "\n<>") {
			panic("Hinweis taugt nicht für Tooltip und Mitteilung: " + x.Text)
		}
	}
	return strings.Join(arten, ",")
}

// Hinweise erscheinen nur für eingeschaltete Teile und erst, wenn ein Fehler nicht nur kurz ist.
func TestHinweise(t *testing.T) {
	sp, w, _ := lokaleSitzungTest(t)
	w.dns.dnsAus.Store(true)
	jetzt := time.Now()
	ctx := context.Background()
	if got := hinweisArten(w.hinweise(ctx, jetzt, true)); got != "" {
		t.Fatalf("Ohne Zugang und Heimnetz: %q", got)
	}

	w.heimnetz = &Heimnetz{adresse: "192.0.2.10:53"}
	w.heimnetz.fehler.Store("Port 53 ist belegt.")
	w.doh = &DoH{}
	w.anschluss = &Anschluss{}
	if got := hinweisArten(w.hinweise(ctx, jetzt, false)); got != "heimnetz" {
		t.Fatalf("Heimnetz mit Fehler, Zugang aus: %q", got)
	}
	w.heimnetz.fehler.Store("")

	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error { e.Aktiv = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.AendereAnschluss(func(e *AnschlussEinstellung) error {
		e.Endpunkt, e.DuckDNSToken = "riegeltest.duckdns.org", "token-nur-fuer-den-test"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Noch kein Versuch und während der ersten Beantragung: kein Hinweis.
	if got := hinweisArten(w.hinweise(ctx, jetzt, false)); got != "" {
		t.Fatalf("Vor dem ersten Zertifikatsantrag: %q", got)
	}
	w.doh.setzeZertStand("Zertifikat wird bei Let's Encrypt beantragt.", true)
	if got := hinweisArten(w.hinweise(ctx, jetzt, false)); got != "" {
		t.Fatalf("Während der Beantragung: %q", got)
	}
	w.doh.setzeZertStand("Zertifikat nicht erhalten: abgelehnt", false)
	w.doh.fehler.Store("TCP-Port 8853 ist schon belegt.")
	if got := hinweisArten(w.hinweise(ctx, jetzt, false)); got != "zugang,zertifikat" {
		t.Fatalf("Zugang aus und kein Zertifikat: %q", got)
	}
	w.doh.fehler.Store("")

	for _, c := range []struct {
		rest time.Duration
		text string
	}{
		{60 * 24 * time.Hour, ""},
		{15 * 24 * time.Hour, ""},
		{9*24*time.Hour + time.Hour, "läuft in 10 Tagen ab."},
		{5 * time.Hour, "läuft in einem Tag ab."},
		{-time.Hour, "ist abgelaufen."},
	} {
		w.doh.zert.Store(&tls.Certificate{Leaf: &x509.Certificate{NotAfter: jetzt.Add(c.rest)}})
		h := w.hinweise(ctx, jetzt, false)
		if c.text == "" {
			if len(h) != 0 {
				t.Fatalf("%v Restlaufzeit: %v", c.rest, h)
			}
			continue
		}
		if len(h) != 1 || h[0].Art != "zertifikat" || !strings.HasSuffix(h[0].Text, c.text) || h[0].Ziel != "geraete/zugang" {
			t.Fatalf("%v Restlaufzeit: %v", c.rest, h)
		}
	}
	w.doh.zert.Store(&tls.Certificate{Leaf: &x509.Certificate{NotAfter: jetzt.Add(60 * 24 * time.Hour)}})

	w.anschluss.duck = duckdnsStand{Zeit: jetzt, Ergebnis: "DuckDNS nicht erreichbar", FehlerSeit: jetzt.Add(-30 * time.Minute)}
	if got := hinweisArten(w.hinweise(ctx, jetzt, false)); got != "" {
		t.Fatalf("DuckDNS seit 30 Minuten gestört: %q", got)
	}
	w.anschluss.duck.FehlerSeit = jetzt.Add(-61 * time.Minute)
	if got := hinweisArten(w.hinweise(ctx, jetzt, false)); got != "duckdns" {
		t.Fatalf("DuckDNS seit über einer Stunde gestört: %q", got)
	}
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error { e.Aktiv = false; return nil }); err != nil {
		t.Fatal(err)
	}
	if got := hinweisArten(w.hinweise(ctx, jetzt, false)); got != "" {
		t.Fatalf("Zugang ausgeschaltet: %q", got)
	}

	// Der Webfilter selbst: nur für das Symbol im Infobereich geprüft.
	w.dns.dnsAus.Store(false)
	if got := hinweisArten(w.hinweise(ctx, jetzt, true)); got != "filter" {
		t.Fatalf("Webfilter antwortet nicht: %q", got)
	}
	if got := hinweisArten(w.hinweise(ctx, jetzt, false)); got != "" {
		t.Fatalf("Übersicht prüft den Webfilter nicht doppelt: %q", got)
	}
}

// Die Schnittstelle antwortet ohne Anmeldung und bei gesperrter App, aber nur auf diesem Rechner.
func TestHinweiseSchnittstelle(t *testing.T) {
	sp, w, h := lokaleSitzungTest(t)
	w.dns.dnsAus.Store(true)
	lesen := func(headers map[string]string) (int, []Hinweis) {
		t.Helper()
		r := lokalAnfrage(t, h, "GET", "/api/hinweise", nil, nil, headers)
		var j struct {
			Hinweise []Hinweis `json:"hinweise"`
		}
		if r.Code == 200 {
			if err := json.Unmarshal(r.Body.Bytes(), &j); err != nil || j.Hinweise == nil {
				t.Fatalf("Antwort: %s", r.Body.String())
			}
		}
		return r.Code, j.Hinweise
	}
	if c, l := lesen(nil); c != 200 || len(l) != 0 {
		t.Fatalf("Ohne Anmeldung: %d %v", c, l)
	}
	if c, _ := lesen(map[string]string{"Host": "192.168.1.20:8053"}); c == 200 {
		t.Fatal("Hinweise über einen fremden Host")
	}
	sitzung := lokalAnfrage(t, h, "POST", "/api/lokal/sitzung", struct{}{}, nil, nil).Result().Cookies()
	appHTTPTestOK(t, lokalAnfrage(t, h, "POST", "/api/konto/passwort", map[string]string{"alt": "", "neu": "ein-langes-passwort"}, sitzung, nil))
	appHTTPTestOK(t, lokalAnfrage(t, h, "POST", "/api/app/sperren", struct{}{}, sitzung, nil))
	if !sp.appGesichert() {
		t.Fatal("App nicht gesperrt")
	}
	if c, _ := lesen(nil); c != 200 {
		t.Fatalf("Bei gesperrter App: %d", c)
	}
}

// Ein einzelner Fehlschlag setzt FehlerSeit, weitere behalten den Beginn, ein Erfolg löscht ihn.
func TestDuckDNSFehlerSeit(t *testing.T) {
	var ok atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		if ok.Load() {
			_, _ = io.WriteString(rw, "OK")
			return
		}
		_, _ = io.WriteString(rw, "KO")
	}))
	defer srv.Close()
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error { e.Aktiv = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.AendereAnschluss(func(e *AnschlussEinstellung) error {
		e.Endpunkt, e.DuckDNSToken = "riegeltest.duckdns.org", "token-nur-fuer-den-test"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	alt := duckdnsURL
	duckdnsURL = srv.URL
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := NeuerAnschluss(ctx, sp)
	duckdnsURL = alt
	warte := func(nach time.Time) duckdnsStand {
		t.Helper()
		for i := 0; i < 200; i++ {
			if s := a.DuckDNS(); s.Zeit.After(nach) {
				return s
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("DuckDNS wurde nicht aufgerufen")
		return duckdnsStand{}
	}
	erster := warte(time.Time{})
	if erster.FehlerSeit.IsZero() || erster.Ergebnis == "aktuell" {
		t.Fatalf("Erster Fehlschlag: %+v", erster)
	}
	time.Sleep(5 * time.Millisecond)
	a.Anwenden()
	zweiter := warte(erster.Zeit)
	if !zweiter.FehlerSeit.Equal(erster.FehlerSeit) {
		t.Fatalf("Beginn der Störung verschoben: %v → %v", erster.FehlerSeit, zweiter.FehlerSeit)
	}
	ok.Store(true)
	time.Sleep(5 * time.Millisecond)
	a.Anwenden()
	if s := warte(zweiter.Zeit); s.Ergebnis != "aktuell" || !s.FehlerSeit.IsZero() {
		t.Fatalf("Nach Erfolg: %+v", s)
	}
}
