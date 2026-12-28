package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func privateUmgebung(t *testing.T) (*Speicher, *Web, http.Handler) {
	t.Helper()
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	glasLeeren()
	web := NeuesWeb(sp, NeuerDNSFilter(sp, nil), nil)
	h := web.Handler()
	legeKontoAn(t, h)
	glasMu.Lock()
	glasAnsicht = "" // die private Liste bleibt in diesen Tests zunächst geschlossen
	glasMu.Unlock()
	_, j := anfrage(t, h, "GET", "/api/einrichtung", nil, nil)
	if c, j := anfrage(t, h, "POST", "/api/einrichtung", map[string]any{"schluessel": j["schluessel"]}, nil); c != 200 {
		t.Fatal(c, j)
	}
	neueV2Regel(t, sp, "private.example.org", "normal", true)
	return sp, web, h
}

func TestPrivateFilterAPIGrenzen(t *testing.T) {
	sp, _, h := privateUmgebung(t)
	for _, path := range []string{"/api/sperrliste?format=exact", "/api/v2/regeln", "/api/v2/gruppen", "/api/v2/katalog", "/api/v2/browser", "/api/v2/feeds", "/api/v2/erlaubnisse", "/api/verlauf"} {
		c, j := anfrage(t, h, "GET", path, nil, nil)
		if c != 403 || j["code"] != "privat_gesperrt" {
			t.Errorf("%s: %d %v", path, c, j)
		}
	}
	// Die früheren Wege zur Sperrliste, zur signierten Liste ohne Gerät und zum Protokoll der
	// DNS-Fragen gibt es nicht mehr, mit und ohne geöffnete Ansicht.
	alteWege := []string{"/api/liste", "/api/v2/policy", "/api/protokoll", "/api/pruefen?wert=private.example.org"}
	for _, path := range alteWege {
		if c, j := anfrage(t, h, "GET", path, nil, nil); c == 200 || strings.Contains(jsonText(j), "private.example.org") {
			t.Errorf("%s ohne Ansicht: %d %v", path, c, j)
		}
	}
	if c, _ := anfrage(t, h, "GET", "/api/sperrliste?format=exact", nil, map[string]string{"Cookie": ""}); c != 401 {
		t.Fatal("anonymous signed export", c)
	}
	_, status := anfrage(t, h, "GET", "/api/status", nil, nil)
	if _, da := status["eintraege"]; da || strings.Contains(jsonText(status), "private.example.org") {
		t.Fatal("locked count or target disclosed", status)
	}
	target := map[string]any{"ziel_typ": "domain", "wert": "private.example.org", "subdomains": true}
	c, preview := anfrage(t, h, "POST", "/api/v2/ziele/pruefen", target, nil)
	if c != 200 || preview["entscheidung"] != nil || preview["ziel"] == nil {
		t.Fatal("preview discloses existing causes", c, preview)
	}
	c, created := anfrage(t, h, "POST", "/api/v2/regeln", map[string]any{
		"ziel_typ": "domain", "wert": "private.example.org", "subdomains": true, "schutz": "normal", "aktiv": true,
		"erwarteter_stand": preview["stand"], "vorschau_hash": preview["vorschau_hash"], "idempotenz": "privacy-create",
	}, nil)
	if c != 200 || created["regel"] != nil || created["entscheidung"] != nil || created["ok"] != true {
		t.Fatal("blind creation", c, created)
	}
	if !sp.Entscheide("www.private.example.org").Gesperrt {
		t.Fatal("locked creation did not reach filter")
	}
	token := oeffneTestAnsicht(t, h, testPasswort)
	if c, j := anfrage(t, h, "GET", "/api/v2/regeln", nil, nil); c != 200 || j["gesamt"] != float64(2) {
		t.Fatal(c, j)
	}
	for _, path := range alteWege {
		if c, _ := anfrage(t, h, "GET", path, nil, nil); c != 404 {
			t.Errorf("%s mit Ansicht: %d", path, c)
		}
	}
	for _, alt := range [][2]string{{"/api/sperren", `{"wert":"example.org"}`}, {"/api/entsperren", `{"id":"x","schluessel":"y"}`}} {
		if c, _ := anfrage(t, h, "POST", alt[0], json.RawMessage(alt[1]), nil); c != 404 && c != 405 {
			t.Errorf("%s: %d", alt[0], c)
		}
	}
	// A normal remembered login and a desktop query flag grant no private-view authority.
	if c, _ := anfrage(t, h, "GET", "/api/v2/regeln?desktop=1", nil, map[string]string{filterAnsichtHeader: ""}); c != 403 {
		t.Fatal(c)
	}
	c, _ = anfrage(t, h, "POST", "/api/filteransicht/sperren", map[string]any{}, nil)
	if c != 200 {
		t.Fatal(c)
	}
	if c, _ := anfrage(t, h, "GET", "/api/v2/regeln", nil, map[string]string{filterAnsichtHeader: token}); c != 403 {
		t.Fatal("revoked token accepted", c)
	}
	raw, _ := os.ReadFile(filepath.Join(sp.Ordner(), "sainfra.json"))
	if bytes.Contains(raw, []byte(token)) {
		t.Fatal("private grant persisted")
	}
}

func TestPrivateFilterBindungUndAblauf(t *testing.T) {
	_, web, h := privateUmgebung(t)
	token := oeffneTestAnsicht(t, h, testPasswort)
	firstCookie := keks(sitzungsCookie)
	if c, j := anfrage(t, h, "POST", "/api/lokal/sitzung", map[string]any{}, map[string]string{"Cookie": ""}); c != 200 {
		t.Fatal(c, j)
	}
	if c, _ := anfrage(t, h, "GET", "/api/v2/regeln", nil, map[string]string{filterAnsichtHeader: token}); c != 403 {
		t.Fatal("grant moved to another session", c)
	}
	token = oeffneTestAnsicht(t, h, testPasswort)
	web.filterMu.Lock()
	f := web.filterFreigaben[sitzungsHash(token)]
	f.Bis = time.Now().Add(-time.Second)
	web.filterFreigaben[sitzungsHash(token)] = f
	web.filterMu.Unlock()
	if c, _ := anfrage(t, h, "GET", "/api/v2/regeln", nil, nil); c != 403 {
		t.Fatal("expired grant", c)
	}
	token = oeffneTestAnsicht(t, h, testPasswort)
	if c, _ := anfrage(t, h, "POST", "/api/konto/passwort", map[string]string{"alt": testPasswort, "neu": "ein-neues-gutes-passwort"}, nil); c != 200 {
		t.Fatal(c)
	}
	if c, _ := anfrage(t, h, "GET", "/api/v2/regeln", nil, map[string]string{filterAnsichtHeader: token}); c != 403 {
		t.Fatal("grant survives password change", c)
	}
	if c, _ := anfrage(t, h, "GET", "/api/v2/regeln", nil, map[string]string{"Cookie": firstCookie, filterAnsichtHeader: token}); c != 401 {
		t.Fatal("old session remains", c)
	}
}

func TestPrivateFilterFalschesPasswortUndNeustart(t *testing.T) {
	sp, _, h := privateUmgebung(t)
	if c, j := anfrage(t, h, "POST", "/api/filteransicht/oeffnen", map[string]string{"passwort": "falsch"}, nil); c != 403 || j["token"] != nil {
		t.Fatal(c, j)
	}
	if c, _ := anfrage(t, h, "POST", "/api/filteransicht/oeffnen", map[string]string{"passwort": testPasswort}, nil); c != 429 {
		t.Fatal("password attempts unthrottled", c)
	}
	time.Sleep(1100 * time.Millisecond)
	token := oeffneTestAnsicht(t, h, testPasswort)
	fresh := NeuesWeb(sp, NeuerDNSFilter(sp, nil), nil).Handler()
	if c, _ := anfrage(t, fresh, "GET", "/api/v2/regeln", nil, map[string]string{filterAnsichtHeader: token}); c != 403 {
		t.Fatal("grant survives restart", c)
	}
}

func TestPrivateFilterRawExportUndAgent(t *testing.T) {
	sp, _, h := privateUmgebung(t)
	// Even plain-text exports contain no target without a private-view grant.
	r := httptest.NewRequest("GET", "http://127.0.0.1/api/sperrliste?format=exact", nil)
	r.Header.Set("Cookie", keks(sitzungsCookie))
	r.RemoteAddr = "127.0.0.1:123"
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	if out.Code != 403 || strings.Contains(out.Body.String(), "private.example.org") {
		t.Fatal(out.Code, out.Body.String())
	}
	_, token, err := sp.GeraetKoppeln("Privacy-Agent", "hosts")
	if err != nil {
		t.Fatal(err)
	}
	r = httptest.NewRequest("GET", "http://127.0.0.1:8053/api/v2/agent/policy", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	r.RemoteAddr = "127.0.0.1:123"
	out = httptest.NewRecorder()
	h.ServeHTTP(out, r)
	var signed SigniertePolicy
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &signed) != nil {
		t.Fatal("paired enforcement stopped", out.Code)
	}
	policy, err := PruefePolicy(signed, sp.OeffentlicherSchluessel(), 0)
	if err != nil || len(policy.Regeln) != 1 || policy.Regeln[0].Wert != "private.example.org" {
		t.Fatal("paired enforcement policy", err)
	}
}

// Routes of removed features must not answer, even with an open private view.
func TestEntfernteFunktionenAntwortenNicht(t *testing.T) {
	_, _, h := privateUmgebung(t)
	oeffneTestAnsicht(t, h, testPasswort)
	for _, path := range []string{"/api/verlauf/monate", "/api/geraete", "/api/netz", "/api/netzwerk", "/api/lokal/status", "/api/konto/profilbild"} {
		if c, _ := anfrage(t, h, "GET", path, nil, nil); c != 404 {
			t.Errorf("%s: %d", path, c)
		}
	}
	for _, path := range []string{"/api/aktualisierung/aktiv", "/api/netz/sperren", "/api/konto/profilbild"} {
		// The static file handler owns GET /, so other methods on unknown paths answer 405.
		if c, _ := anfrage(t, h, "POST", path, map[string]any{}, nil); c != 404 && c != 405 {
			t.Errorf("%s: %d", path, c)
		}
	}
}
