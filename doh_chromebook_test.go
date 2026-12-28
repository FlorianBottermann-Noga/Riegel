package main

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestDoHChromebookSeite(t *testing.T) {
	g := DoHGeraet{ID: "abc123", Name: `Chromebook <Anna>`, Art: dohArtChromebook, Token: "geheim_TOKEN-1"}
	s, err := dohChromebookSeite(dohTestName, 443, g)
	if err != nil {
		t.Fatal(err)
	}
	seite := string(s)
	for _, muss := range []string{
		`value="https://` + dohTestName + `/dns-query/geheim_TOKEN-1"`, "„Chromebook &lt;Anna&gt;“",
		"Sicheres DNS verwenden", "Benutzerdefiniert", `<html lang="de">`,
	} {
		if !strings.Contains(seite, muss) {
			t.Fatalf("Seite ohne %q", muss)
		}
	}
	if strings.Contains(seite, "@ADRESSE@") || strings.Contains(seite, "@NAME@") || strings.Contains(seite, "@STIL@") ||
		strings.Contains(seite, "@SKRIPT@") || strings.Contains(seite, "<Anna>") {
		t.Fatal("Platzhalter oder ungeschützter Gerätename in der Seite")
	}
	// Keine fremden Quellen: kein Link, kein Bild, kein externes Skript oder Stylesheet.
	if regexp.MustCompile(`(?i)<(link|img|iframe)\b|\ssrc=|\shref=|url\(`).MatchString(seite) {
		t.Fatal("Seite lädt fremde Inhalte")
	}
	for _, schlecht := range []DoHGeraet{{Token: "a'b"}, {Token: `a"b`}, {Token: "a b"}, {Token: "<x>"}, {Token: ""}} {
		if _, err := dohChromebookSeite(dohTestName, 443, schlecht); err == nil {
			t.Errorf("Token %q angenommen", schlecht.Token)
		}
	}
	// Nur das eingebettete Stylesheet und Skript dürfen laufen.
	if !strings.Contains(dohSeiteCSP, "default-src 'none'") || !strings.Contains(dohSeiteCSP, cspHash(dohSeiteSkript)) ||
		!strings.Contains(seite, "<script>"+dohSeiteSkript+"</script>") || !strings.Contains(seite, "<style>"+dohSeiteStil+"</style>") {
		t.Fatal("CSP passt nicht zur Seite")
	}
	// Der Link beginnt immer mit „https://“: Ohne versucht Chrome in einem fremden Netz sonst
	// auch HTTP, und der Code ginge unverschlüsselt hinaus.
	if a := dohChromebookAdresse(dohTestName, 443, "code"); a != "https://"+dohTestName+"/c/code" {
		t.Fatalf("Link: %q", a)
	}
}

func TestDoHChromebookSeiteNurFuerChromebooks(t *testing.T) {
	sp, d, ios := dohTestUmgebung(t, false, 0)
	cb := DoHGeraet{ID: "geraet2", Name: "Chromebook", Art: dohArtChromebook, Token: "chromebook_TOKEN-2"}
	pc := DoHGeraet{ID: "geraet3", Name: "PC", Art: dohArtWindows, Token: "windows_TOKEN-3"}
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error { e.Geraete = append(e.Geraete, cb, pc); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.AendereAnschluss(func(u *AnschlussEinstellung) error { u.Endpunkt = dohTestName; return nil }); err != nil {
		t.Fatal(err)
	}
	laden := func(methode, pfad string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(methode, pfad, nil)
		req.RemoteAddr = "203.0.113.50:40000"
		d.ServeHTTP(rec, req)
		return rec
	}
	code, _, err := d.ProfilCode(cb.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, falsch := range []string{dohProfilPfad, dohLinuxPfad, dohWindowsPfad} {
		if rec := laden(http.MethodGet, falsch+code); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), cb.Token) {
			t.Fatalf("%s für Chromebook: %d", falsch, rec.Code)
		}
	}
	vorher := d.abgewiesen.Load()
	if rec := laden(http.MethodHead, dohChromebookPfad+code); rec.Code != http.StatusNotFound {
		t.Fatalf("HEAD: %d", rec.Code)
	}
	if d.abgewiesen.Load() != vorher+1 {
		t.Fatal("abgewiesene Anfrage nicht gezählt")
	}
	rec := laden(http.MethodGet, dohChromebookPfad+strings.ToUpper(code))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" || rec.Header().Get("Content-Security-Policy") != dohSeiteCSP ||
		rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Referrer-Policy") != "no-referrer" ||
		!strings.Contains(rec.Body.String(), "https://"+dohTestName+"/dns-query/"+cb.Token) {
		t.Fatalf("Seite: %d %v", rec.Code, rec.Header())
	}
	if s, ok := d.GeraetStand(cb.ID); !ok || s.Profil.IsZero() {
		t.Fatalf("Stand nach dem Laden: %+v", s)
	}
	for _, g := range []DoHGeraet{ios, pc} {
		c, _, _ := d.ProfilCode(g.ID)
		if rec := laden(http.MethodGet, dohChromebookPfad+c); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), g.Token) {
			t.Fatalf("Chromebook-Seite für %s: %d", g.Name, rec.Code)
		}
	}
	if rec := laden(http.MethodGet, dohChromebookPfad+"falsch"); rec.Code != http.StatusNotFound {
		t.Fatalf("falscher Code: %d", rec.Code)
	}
}
