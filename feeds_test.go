package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func feedFixture(lines string, count int) []byte {
	return []byte("# License: https://github.com/hagezi/dns-blocklists/blob/main/LICENSE\n# Version: test\n# Number of entries: " + fmtInt(count) + "\n" + lines)
}

func fmtInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestFeedSyntaxUndQuarantaene(t *testing.T) {
	q := feedQuellen[0]
	f, err := ParseFeed(q, feedFixture("*.example.org\n*.cloudfront.net\n||bad.example^$third-party\n*.example.org\n", 4))
	if err != nil || len(f.Ziele) != 1 || !f.Ziele[0].Subdomains || f.Verworfen != 2 {
		t.Fatal(f, err)
	}
	for _, b := range [][]byte{nil, feedFixture("", 0), feedFixture("*.example.org\n", 2), feedFixture("*.example.org", 1), []byte("*.example.org\n")} {
		if _, err := ParseFeed(q, b); err == nil {
			t.Fatal("incomplete feed accepted")
		}
	}
	q.Format = "hosts"
	f, err = ParseFeed(q, feedFixture("0.0.0.0 www.example.org\n", 1))
	if err != nil || f.Ziele[0].Subdomains || f.Ziele[0].Wert != "www.example.org" {
		t.Fatal("hosts semantics broadened", err)
	}
}

func TestFeedNetzgrenzen(t *testing.T) {
	for _, addr := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "::1", "fd00::1", "fe80::1", "::ffff:127.0.0.1", "64:ff9b::7f00:1"} {
		if oeffentlicheIP(net.ParseIP(addr)) {
			t.Fatal(addr)
		}
	}
	client := feedHTTPClient()
	req, _ := http.NewRequest("GET", "https://127.0.0.1/private", nil)
	if err := client.CheckRedirect(req, nil); err == nil {
		t.Fatal("private redirect allowed")
	}
	q := feedQuellen[0]
	q.URL = "https://127.0.0.1/"
	if _, err := LadeFeed(context.Background(), q); err == nil {
		t.Fatal("unconfigured URL allowed")
	}
}

func TestFeedUpdateHaeltGeschuetzteZiele(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	f, _ := ParseFeed(feedQuellen[0], feedFixture("*.example.org\n", 1))
	if err := sp.FeedUebernehmen(sp.Stand(), f, false, false); err != nil {
		t.Fatal(err)
	}
	p, _ := sp.GruppenVorschau("feed:" + f.QuelleID)
	_, err := sp.RegelAendern(sp.Stand(), Eintrag{Art: "gruppe", Wert: "feed:" + f.QuelleID, Ziele: p.Ziele, Aktiv: true, Schutz: "key"}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	f, _ = ParseFeed(feedQuellen[0], feedFixture("*.example.com\n", 1))
	if err := sp.FeedUebernehmen(sp.Stand(), f, false, false); err != nil {
		t.Fatal(err)
	}
	if !sp.Entscheide("a.example.org").Gesperrt || !sp.Entscheide("a.example.com").Gesperrt {
		t.Fatal("feed update silently unblocked protected target")
	}
	reloaded, err := LadeSpeicher(sp.Ordner())
	if err != nil || !reloaded.Entscheide("a.example.org").Gesperrt {
		t.Fatal("held target lost at restart", err)
	}
	if err := sp.FeedUebernehmen(sp.Stand(), f, true, false); err == nil {
		t.Fatal("removal without master accepted")
	}
	if err := sp.FeedUebernehmen(sp.Stand(), f, true, true); err != nil || sp.Entscheide("a.example.org").Gesperrt {
		t.Fatal("authorized correction failed", err)
	}
}

// Was eine erweiterte Sperre aus einem früheren Feedstand festhält, gehört nicht zu einer
// Änderung an Gruppen: Fremde Gruppen und Ergänzungen brauchen keinen Schlüssel, und die
// festgehaltenen Ziele bleiben auch dann, wenn der Schlüssel eine andere Entfernung erlaubt.
func TestGruppeAendernHaeltFestgehalteneZiele(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	f, _ := ParseFeed(feedQuellen[0], feedFixture("*.example.org\n", 1))
	if err := sp.FeedUebernehmen(sp.Stand(), f, false, false); err != nil {
		t.Fatal(err)
	}
	g, err := sp.GruppeSpeichern(sp.Stand(), Gruppe{Name: "Feed und eigene", Mitglieder: []string{"feed:" + f.QuelleID},
		EigeneRegeln: []Ziel{{Typ: "domain", Wert: "eigene.example.net"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := sp.GruppenVorschau("gruppe:" + g.ID)
	regel, err := sp.RegelAendern(sp.Stand(), Eintrag{Art: "gruppe", Wert: "gruppe:" + g.ID, Ziele: p.Ziele, Aktiv: true, Schutz: "key"}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	f, _ = ParseFeed(feedQuellen[0], feedFixture("*.example.com\n", 1))
	if err := sp.FeedUebernehmen(sp.Stand(), f, false, false); err != nil {
		t.Fatal(err)
	}
	festgehalten := func() int {
		for _, e := range sp.Eintraege() {
			if e.ID == regel.ID {
				return e.Festgehalten
			}
		}
		t.Fatal("Sperre fehlt")
		return 0
	}
	gesperrt := func(namen ...string) {
		t.Helper()
		for _, n := range namen {
			if !sp.Entscheide(n).Gesperrt {
				t.Fatalf("%s ist nicht mehr gesperrt", n)
			}
		}
	}
	gesperrt("a.example.org", "a.example.com", "eigene.example.net")
	if festgehalten() != 1 {
		t.Fatalf("festgehalten: %d", festgehalten())
	}

	// Eine fremde Gruppe anlegen: ohne Schlüssel, nichts fällt weg.
	if _, err := sp.GruppeSpeichern(sp.Stand(), Gruppe{Name: "Fremd", EigeneRegeln: []Ziel{{Typ: "domain", Wert: "fremd.example.net"}}}, false); err != nil {
		t.Fatalf("fremde Gruppe ohne Schlüssel: %v", err)
	}
	gesperrt("a.example.org", "a.example.com", "eigene.example.net")
	if festgehalten() != 1 {
		t.Fatalf("festgehalten nach fremder Gruppe: %d", festgehalten())
	}

	// Die gesperrte Gruppe ergänzen: ohne Schlüssel.
	g.EigeneRegeln = append(g.EigeneRegeln, Ziel{Typ: "domain", Wert: "zweite.example.net"})
	if _, err := sp.GruppeSpeichern(sp.Stand(), g, false); err != nil {
		t.Fatalf("Gruppe ergänzen ohne Schlüssel: %v", err)
	}
	gesperrt("a.example.org", "a.example.com", "eigene.example.net", "zweite.example.net")

	// Ein Ziel aus der gesperrten Gruppe nehmen: nur mit Schlüssel.
	g.EigeneRegeln = []Ziel{{Typ: "domain", Wert: "zweite.example.net"}}
	stand := sp.Stand()
	if _, err := sp.GruppeSpeichern(stand, g, false); !errors.Is(err, ErrMaster) {
		t.Fatalf("Ziel entfernen ohne Schlüssel: %v", err)
	}
	if sp.Stand() != stand {
		t.Fatal("abgelehnte Änderung hat den Stand verändert")
	}
	gesperrt("eigene.example.net")
	if _, err := sp.GruppeSpeichern(sp.Stand(), g, true); err != nil {
		t.Fatal(err)
	}
	if sp.Entscheide("eigene.example.net").Gesperrt {
		t.Fatal("mit Schlüssel entferntes Ziel ist noch gesperrt")
	}
	gesperrt("a.example.org", "a.example.com", "zweite.example.net")
	if festgehalten() != 1 {
		t.Fatalf("festgehalten nach Änderung mit Schlüssel: %d", festgehalten())
	}
	neu, err := LadeSpeicher(sp.Ordner())
	if err != nil || !neu.Entscheide("a.example.org").Gesperrt || neu.Entscheide("eigene.example.net").Gesperrt {
		t.Fatal("Stand nach Neustart", err)
	}
}

func TestPolicySignaturUndTransport(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	neueV2Regel(t, sp, "example.org", "key", false)
	e := sp.SignierteGeraetePolicy("")
	p, err := PruefePolicy(e, sp.OeffentlicherSchluessel(), 0)
	if err != nil || len(p.Regeln) != 1 || p.Regeln[0].Subdomains {
		t.Fatal("typed policy lost exact scope", err)
	}
	if _, err := PruefePolicy(e, sp.OeffentlicherSchluessel(), p.Stand+1); err == nil {
		t.Fatal("old policy accepted")
	}
	e.Hash = strings.Repeat("0", 64)
	if _, err := PruefePolicy(e, sp.OeffentlicherSchluessel(), 0); err == nil {
		t.Fatal("bad hash accepted")
	}
	web := NeuesWeb(sp, NeuerDNSFilter(sp, nil), nil).Handler()
	r := httptest.NewRequest("POST", "/api/lokal/sitzung", strings.NewReader("{}"))
	r.RemoteAddr = "192.168.1.20:12345"
	r.Host = "192.168.1.10"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-SAInfra", "1")
	out := httptest.NewRecorder()
	web.ServeHTTP(out, r)
	if out.Code != http.StatusForbidden {
		t.Fatal("management from the home network allowed", out.Code)
	}
}

func TestSafeSearchEigenstaendigUndGeschuetzt(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	e, err := sp.RegelAendern(sp.Stand(), Eintrag{Art: "funktion", Wert: "google_safesearch", Aktiv: true, Schutz: "key"}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	p := sp.policy.Load()
	if p.funktionsZiel("www.google.de", time.Now()) != "forcesafesearch.google.com" || p.entscheide("www.google.de", false, time.Now(), true).Gesperrt {
		t.Fatal("SafeSearch was treated as whole-service block")
	}
	if p.funktionsZiel("www.example.org", time.Now()) != "" {
		t.Fatal("unrelated service rewritten")
	}
	_ = sp.SetzeRegelPause(time.Now().Add(time.Minute), false)
	if sp.policy.Load().funktionsZiel("www.google.com", time.Now()) == "" {
		t.Fatal("normal pause disabled protected SafeSearch")
	}
	e.Aktiv = false
	if _, err := sp.RegelAendern(sp.Stand(), e, false, false); err == nil {
		t.Fatal("SafeSearch weakened without master")
	}
}
