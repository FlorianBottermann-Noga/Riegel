package main

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func verlaufTestSpeicher(t *testing.T, an bool, monate int) (*Speicher, *Verlauf) {
	t.Helper()
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := sp.SetzeVerlaufEinstellungen(VerlaufEinstellung{An: an, Monate: monate}); err != nil {
		t.Fatal(err)
	}
	return sp, NeuerVerlauf(sp)
}

func besuchZu(besuche []VerlaufBesuch, website string, gesperrt bool) []VerlaufBesuch {
	var out []VerlaufBesuch
	for _, b := range besuche {
		if b.Website == website && b.Gesperrt == gesperrt {
			out = append(out, b)
		}
	}
	return out
}

// Anfragen werden zu Besuchen je Gerät und Website: Unterseiten zählen zur Website, nach zehn
// Minuten Ruhe beginnt ein neuer Besuch, gesperrte Versuche stehen für sich.
func TestVerlaufFasstAnfragenZuBesuchenZusammen(t *testing.T) {
	_, v := verlaufTestSpeicher(t, true, 3)
	t0 := time.Date(2026, 12, 22, 20, 0, 0, 0, time.Local)
	uhr := t0
	v.jetzt = func() time.Time { return uhr }
	tag := verlaufTag(t0)

	v.Anfrage("g1", "www.youtube.com.", dns.TypeA, false, false, false)
	uhr = t0.Add(2 * time.Minute)
	v.Anfrage("g1", "m.YouTube.com.", dns.TypeAAAA, false, false, true)
	v.Anfrage("g1", "www.youtube.com.", dns.TypeTXT, false, false, false) // keine Adressfrage
	v.Anfrage("g1", "drucker.fritz.box.", dns.TypeA, false, false, false) // lokal
	v.Anfrage("g1", "1.2.168.192.in-addr.arpa.", dns.TypeA, false, false, false)
	v.Anfrage("g1", "localhost.", dns.TypeA, false, false, false)
	v.Anfrage("", "example.org.", dns.TypeA, false, false, false) // ohne Gerät
	v.Anfrage("g1", "www.instagram.com.", dns.TypeA, true, false, false)
	v.Anfrage("g2", "www.youtube.com.", dns.TypeHTTPS, false, true, false)

	besuche, err := v.Tag(tag)
	if err != nil {
		t.Fatal(err)
	}
	if len(besuche) != 3 {
		t.Fatalf("%d Besuche statt 3: %+v", len(besuche), besuche)
	}
	yt := besuchZu(besuche, "youtube.com", false)
	var g1 VerlaufBesuch
	for _, b := range yt {
		if b.Geraet == "g1" {
			g1 = b
		}
	}
	if g1.Anfragen != 2 || g1.Bis.Sub(g1.Von) != 2*time.Minute || len(g1.Namen) != 2 || g1.Unterwegs || g1.Kurz {
		t.Fatalf("Besuch falsch zusammengefasst: %+v", g1)
	}
	if ig := besuchZu(besuche, "instagram.com", true); len(ig) != 1 || ig[0].Anfragen != 1 {
		t.Fatalf("gesperrter Versuch fehlt: %+v", besuche)
	}
	for _, b := range yt {
		if b.Geraet == "g2" && !b.Kurz {
			t.Fatal("„Kurz erlauben“ nicht vermerkt:", b)
		}
	}

	// Nach mehr als zehn Minuten Ruhe: neuer Besuch, der alte steht in der Datei des Tages.
	uhr = t0.Add(20 * time.Minute)
	v.Anfrage("g1", "www.youtube.com.", dns.TypeA, false, false, false)
	daten, err := os.ReadFile(v.datei(tag))
	if err != nil || strings.Count(string(daten), "\n") != 1 || !strings.Contains(string(daten), `"w":"youtube.com"`) {
		t.Fatalf("abgeschlossener Besuch nicht geschrieben: %v %q", err, daten)
	}
	if besuche, _ = v.Tag(tag); len(besuchZu(besuche, "youtube.com", false)) != 3 {
		t.Fatalf("Datei und offene Besuche nicht zusammengeführt: %+v", besuche)
	}

	// Ruhige Besuche schließt die Pflege; Sichern schreibt den Rest.
	uhr = t0.Add(40 * time.Minute)
	v.schliesseAlte()
	v.Sichern()
	if besuche, _ = v.Tag(tag); len(besuche) != 4 {
		t.Fatalf("nach dem Schreiben %d statt 4 Besuche", len(besuche))
	}
	if tage := v.Tage(); len(tage) != 1 || tage[0] != tag {
		t.Fatal("Tage:", tage)
	}

	// Ausgeschaltet kommt nichts dazu.
	if err := v.sp.SetzeVerlaufEinstellungen(VerlaufEinstellung{An: false, Monate: 3}); err != nil {
		t.Fatal(err)
	}
	v.Anwenden()
	v.Anfrage("g1", "www.example.org.", dns.TypeA, false, false, false)
	v.Sichern()
	if besuche, _ = v.Tag(tag); len(besuche) != 4 {
		t.Fatal("ausgeschaltet trotzdem aufgezeichnet")
	}
}

// Was älter als die Frist ist, löscht Riegel; „Verlauf löschen“ entfernt alles.
func TestVerlaufFristUndLoeschen(t *testing.T) {
	_, v := verlaufTestSpeicher(t, true, 3)
	heute := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	v.jetzt = func() time.Time { return heute }
	if err := os.MkdirAll(v.ordner, 0o700); err != nil {
		t.Fatal(err)
	}
	zeile := `{"g":"g1","w":"example.org","von":"2026-01-01T10:00:00Z","bis":"2026-01-01T10:05:00Z","n":3}` + "\n"
	for _, tag := range []string{"2026-01-10", "2026-09-21", "2026-09-22", "2026-12-21"} {
		if err := os.WriteFile(v.datei(tag), []byte(zeile), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(v.ordner, "notiz.txt"), []byte("bleibt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, _ := v.Tag("2026-09-21"); len(b) != 0 {
		t.Fatal("Tag vor der Frist noch lesbar")
	}
	if n := v.Aufraeumen(); n != 2 {
		t.Fatalf("%d Tage gelöscht statt 2", n)
	}
	if got := strings.Join(v.Tage(), ","); got != "2026-09-22,2026-12-21" {
		t.Fatal("übrig:", got)
	}
	if b, _ := v.Tag("2026-09-22"); len(b) != 1 || b[0].Anfragen != 3 {
		t.Fatal("Tag in der Frist nicht lesbar:", b)
	}
	if s := v.Stand(); s.Tage != 2 || s.Aeltester != "2026-09-22" || s.Bytes != int64(2*len(zeile)) {
		t.Fatalf("Stand: %+v", s)
	}
	v.Anfrage("g1", "example.org.", dns.TypeA, false, false, false)
	if err := v.Loeschen(); err != nil {
		t.Fatal(err)
	}
	v.Sichern()
	if s := v.Stand(); s.Tage != 0 || v.Tage() == nil || len(v.Tage()) != 0 {
		t.Fatalf("nach dem Löschen: %+v", s)
	}
	if _, err := os.Stat(filepath.Join(v.ordner, "notiz.txt")); err != nil {
		t.Fatal("fremde Datei gelöscht")
	}
	if err := v.sp.SetzeVerlaufEinstellungen(VerlaufEinstellung{An: true, Monate: 4}); err == nil {
		t.Fatal("Frist von 4 Monaten angenommen")
	}
}

// Über den Zugang: Anfragen eines Geräts landen mit Gerät, Sperre und Weg im Verlauf.
func TestVerlaufUeberDenZugang(t *testing.T) {
	sp, d, g := dohTestUmgebung(t, false, 0)
	if err := sp.SetzeVerlaufEinstellungen(VerlaufEinstellung{An: true, Monate: 3}); err != nil {
		t.Fatal(err)
	}
	v := NeuerVerlauf(sp)
	d.SetzeVerlauf(v)
	for _, name := range []string{"www.dundle.com", "example.org"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, dohPfad+g.Token+"?dns="+base64.RawURLEncoding.EncodeToString(dohFrage(t, name)), nil)
		req.RemoteAddr = "203.0.113.50:40000"
		d.ServeHTTP(rec, req)
		dohAntwortLesen(t, rec)
	}
	m := new(dns.Msg)
	m.SetQuestion("ohne-geraet.example.", dns.TypeA)
	dohAntwort(d, m, nil)

	besuche, err := v.Tag(verlaufTag(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if len(besuche) != 2 {
		t.Fatalf("%d Besuche statt 2: %+v", len(besuche), besuche)
	}
	for _, b := range besuche {
		if b.Geraet != g.ID || !b.Unterwegs {
			t.Fatalf("Gerät oder Weg fehlt: %+v", b)
		}
	}
	if len(besuchZu(besuche, "dundle.com", true)) != 1 || len(besuchZu(besuche, "example.org", false)) != 1 {
		t.Fatalf("Sperre nicht vermerkt: %+v", besuche)
	}
}

// Die Besuche gibt es nur in der geschützten Ansicht; Ein, Aus und Frist auch ohne.
func TestVerlaufSchnittstelle(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	glasLeeren()
	web := NeuesWeb(sp, NeuerDNSFilter(sp, nil), nil)
	web.verlauf = NeuerVerlauf(sp)
	h := web.Handler()
	einrichten(t, h)
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error {
		e.Geraete = []DoHGeraet{{ID: "g1", Name: "iPhone Test", Token: "geheim-token-1", Erstellt: time.Now().UTC()}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	glasMu.Lock()
	glasAnsicht = ""
	glasMu.Unlock()

	if c, j := anfrage(t, h, "GET", "/api/verlauf", nil, nil); c != 403 || j["code"] != "privat_gesperrt" {
		t.Fatal("Besuche ohne geschützte Ansicht:", c, j)
	}
	if c, _ := anfrage(t, h, "POST", "/api/verlauf/loeschen", map[string]any{}, nil); c != 403 {
		t.Fatal("Löschen ohne geschützte Ansicht:", c)
	}
	if c, j := anfrage(t, h, "GET", "/api/verlauf/einstellungen", nil, nil); c != 200 || j["an"] != false || j["monate"] != float64(3) {
		t.Fatal(c, j)
	}
	if c, _ := anfrage(t, h, "POST", "/api/verlauf/einstellungen", map[string]any{"monate": 5}, nil); c != 422 {
		t.Fatal("ungültige Frist angenommen:", c)
	}
	// Einschalten nur mit der Zusicherung zum Schutz der Privatsphäre, jedes Mal neu.
	for _, ohne := range []map[string]any{{"an": true, "monate": 6}, {"an": true, "zusicherung": false}} {
		if c, _ := anfrage(t, h, "POST", "/api/verlauf/einstellungen", ohne, nil); c != 422 || sp.VerlaufEinstellungen().An {
			t.Fatal("ohne Zusicherung eingeschaltet:", c, ohne)
		}
	}
	for _, an := range []bool{true, false} {
		if c, j := anfrage(t, h, "POST", "/api/verlauf/einstellungen", map[string]any{"an": an, "zusicherung": an}, nil); c != 200 || j["an"] != an {
			t.Fatal(c, j)
		}
	}
	if c, _ := anfrage(t, h, "POST", "/api/verlauf/einstellungen", map[string]any{"an": true}, nil); c != 422 {
		t.Fatal("die frühere Zusicherung gilt weiter:", c)
	}
	if c, j := anfrage(t, h, "POST", "/api/verlauf/einstellungen", map[string]any{"an": true, "monate": 6, "zusicherung": true}, nil); c != 200 || j["an"] != true || j["monate"] != float64(6) {
		t.Fatal(c, j)
	}
	if e := sp.VerlaufEinstellungen(); !e.An || e.Monate != 6 {
		t.Fatal("nicht gespeichert:", e)
	}

	web.verlauf.Anfrage("g1", "www.example.org.", dns.TypeA, false, false, false)
	web.verlauf.Anfrage("g1", "www.googleapis.com.", dns.TypeA, false, false, false)
	web.verlauf.Anfrage("weg", "example.net.", dns.TypeA, true, false, true)

	neueV2Regel(t, sp, "example.org", "key", true)
	oeffneTestAnsicht(t, h, testPasswort)
	c, j := anfrage(t, h, "GET", "/api/verlauf", nil, nil)
	if c != 200 || j["tag"] != j["heute"] {
		t.Fatal(c, j)
	}
	besuche := j["besuche"].([]any)
	if len(besuche) != 3 {
		t.Fatalf("%d Besuche: %v", len(besuche), besuche)
	}
	for _, b := range besuche {
		m := b.(map[string]any)
		if soll := map[string]string{"example.org": "key"}[m["website"].(string)]; m["sperre"] != soll {
			t.Fatal("Sperre jetzt:", m)
		}
	}
	hintergrund := 0
	for _, b := range besuche {
		if b.(map[string]any)["hintergrund"] == true {
			hintergrund++
			if b.(map[string]any)["website"] != "www.googleapis.com" {
				t.Fatal("falsch als Hintergrund markiert:", b)
			}
		}
	}
	if hintergrund != 1 {
		t.Fatal("Hintergrunddienst nicht markiert:", besuche)
	}
	geraete := j["geraete"].([]any)
	if len(geraete) != 1 || strings.Contains(strings.ToLower(jsonText(geraete)), "token") || strings.Contains(jsonText(geraete), "geheim") {
		t.Fatal("Geräteliste falsch oder mit geheimer Adresse:", geraete)
	}
	if _, j := anfrage(t, h, "GET", "/api/verlauf?geraet=g1", nil, nil); len(j["besuche"].([]any)) != 2 {
		t.Fatal("Filter nach Gerät:", j["besuche"])
	}
	for _, tag := range []string{"2026-13-01", "gestern", "2026-1-1"} {
		if c, _ := anfrage(t, h, "GET", "/api/verlauf?tag="+tag, nil, nil); c != 400 {
			t.Fatalf("Tag %q angenommen: %d", tag, c)
		}
	}
	if c, j := anfrage(t, h, "POST", "/api/verlauf/loeschen", map[string]any{}, nil); c != 200 || j["ok"] != true {
		t.Fatal(c, j)
	}
	if _, j := anfrage(t, h, "GET", "/api/verlauf", nil, nil); len(j["besuche"].([]any)) != 0 {
		t.Fatal("nach dem Löschen noch Besuche:", j["besuche"])
	}
}

// Der Verlauf zeigt, ob eine Website jetzt gesperrt ist: erweitert vor normal, nur ganze
// Websites mit Subdomains, ohne Pause und „Kurz erlauben“, mit „Immer erlauben“ und
// Umgehungsschutz.
func TestVerlaufSperre(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	neueV2Regel(t, sp, "tiktok.com", "key", true)
	neueV2Regel(t, sp, "reddit.com", "normal", true)
	neueV2Regel(t, sp, "dundle.com", "normal", true)
	neueV2Regel(t, sp, "dundle.com", "key", true)
	neueV2Regel(t, sp, "nur.example", "normal", false)
	aus := neueV2Regel(t, sp, "aus.example", "normal", true)
	aus.Aktiv = false
	if _, err := sp.RegelAendern(sp.Stand(), aus, false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.ErlaubnisHinzufuegen(sp.Stand(), Ziel{Typ: "domain", Wert: "erlaubt.reddit.com"}, false); err != nil {
		t.Fatal(err)
	}
	if err := sp.SetzeRegelPause(time.Now().Add(time.Hour), true); err != nil {
		t.Fatal(err)
	}
	p := sp.policy.Load()
	for website, soll := range map[string]string{
		"tiktok.com": "key", "m.tiktok.com": "key", "reddit.com": "normal", "dundle.com": "key",
		"nur.example": "", "www.nur.example": "", "aus.example": "", "erlaubt.reddit.com": "erlaubt",
		"example.org": "", "use-application-dns.net": "schutz",
	} {
		if ist := verlaufSperre(p, website); ist != soll {
			t.Errorf("%s: %q, erwartet %q", website, ist, soll)
		}
	}
}

// „Immer erlauben“ gilt vor jeder Sperre. Der Verlauf nennt eine so erlaubte Website deshalb
// "erlaubt", auch wenn Sperren sie erfassen: Sonst böte die Oberfläche immer wieder
// „Erweitert sperren“ an, und jede neue Sperre bliebe ohne Wirkung.
func TestVerlaufSperreUnterImmerErlauben(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sp.ErlaubnisHinzufuegen(sp.Stand(), Ziel{Typ: "domain", Wert: "example.org", Subdomains: true}, false); err != nil {
		t.Fatal(err)
	}
	if ist := verlaufSperre(sp.policy.Load(), "example.org"); ist != "erlaubt" {
		t.Fatalf("ohne Sperre: %q", ist)
	}
	neueV2Regel(t, sp, "example.org", "key", true)
	neueV2Regel(t, sp, "example.org", "normal", true)
	if sp.Entscheide("www.example.org").Gesperrt {
		t.Fatal("„Immer erlauben“ gilt nicht mehr vor der Sperre")
	}
	for _, website := range []string{"example.org", "www.example.org"} {
		if ist := verlaufSperre(sp.policy.Load(), website); ist != "erlaubt" {
			t.Errorf("%s mit Sperren: %q, erwartet \"erlaubt\"", website, ist)
		}
	}
	// Erfasst „Immer erlauben“ nur einen Teil, bleibt die Website als Ganzes gesperrt.
	neueV2Regel(t, sp, "example.net", "key", true)
	if _, err := sp.ErlaubnisHinzufuegen(sp.Stand(), Ziel{Typ: "domain", Wert: "frei.example.net"}, true); err != nil {
		t.Fatal(err)
	}
	p := sp.policy.Load()
	if a, b := verlaufSperre(p, "example.net"), verlaufSperre(p, "frei.example.net"); a != "key" || b != "erlaubt" {
		t.Fatalf("Teil erlaubt: %q und %q", a, b)
	}
}

func TestVerlaufWebsite(t *testing.T) {
	for name, soll := range map[string]string{
		"www.youtube.com":         "youtube.com",
		"www.bbc.co.uk":           "bbc.co.uk",
		"foo.blogspot.co.uk":      "blogspot.co.uk",
		"tagesschau.de":           "tagesschau.de",
		"bucket.s3.amazonaws.com": "amazonaws.com",
		// Unter einer privaten Endung liegen fremde Websites: einzeln, nicht als Endung.
		"www.googleapis.com":         "www.googleapis.com",
		"d1234.cloudfront.net":       "d1234.cloudfront.net",
		"alice.github.io":            "alice.github.io",
		"www.alice.github.io":        "alice.github.io",
		"foo.blogspot.com":           "foo.blogspot.com",
		"meinprojekt.github.io":      "meinprojekt.github.io",
		"shop.myshopify.com":         "shop.myshopify.com",
		"x.web.app":                  "x.web.app",
		"a.pages.dev":                "a.pages.dev",
		"vorschau.zweig.a.pages.dev": "a.pages.dev",
		// Für den Namen der Endung selbst gibt es nichts Genaueres.
		"github.io":            "github.io",
		"de":                   "",
		"co.uk":                "",
		"drucker.fritz.box":    "",
		"203.0.113.5":          "",
		"4.3.2.1.in-addr.arpa": "",
		"router.speedport.ip":  "",
	} {
		got := verlaufWebsite(name)
		if got != soll {
			t.Errorf("%s: %q statt %q", name, got, soll)
		}
		// Was der Verlauf als Website zeigt, lässt sich von dort auch sperren.
		if got != "" && got != "github.io" {
			if z, err := NormalisiereZiel(Ziel{Typ: "domain", Wert: got, Subdomains: true}); err != nil || z.Wert != got {
				t.Errorf("%s: Website %q lässt sich nicht sperren: %v", name, got, err)
			}
		}
	}
}

// Hintergrunddienste bleiben erkannt, auch wenn Riegel ihre Websites einzeln zeigt, und auch
// in Dateien, die noch die Endung als Website nennen.
func TestVerlaufHintergrundUnterPrivaterEndung(t *testing.T) {
	for website, soll := range map[string]bool{
		"googleapis.com": true, "fonts.googleapis.com": true, "cloudfront.net": true, "d1234.cloudfront.net": true,
		"meinname.duckdns.org": true, "apple.com": true, "example.org": false, "alice.github.io": false, "": false,
	} {
		if ist := verlaufIstHintergrund(website); ist != soll {
			t.Errorf("%q: %v, erwartet %v", website, ist, soll)
		}
	}
}

// „Noch kein Ordner“ und „nicht lesbar“ sind verschieden, auf jedem System: Nur wenn der
// Datenordner da ist und an der Stelle des Verlaufsordners nichts liegt, gilt der Verlauf als leer.
func TestVerlaufOrdnerFehltOderIstNichtLesbar(t *testing.T) {
	_, v := verlaufTestSpeicher(t, true, 3)
	if tage, err := v.TageGelesen(); err != nil || len(tage) != 0 {
		t.Fatalf("Ordner noch nicht angelegt: %v, %v", tage, err)
	}
	// Eine Datei an der Stelle des Ordners.
	if err := os.WriteFile(v.ordner, []byte("kein Ordner"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := v.TageGelesen(); err == nil {
		t.Fatal("Datei statt Ordner: kein Fehler")
	}
	if err := os.Remove(v.ordner); err != nil {
		t.Fatal(err)
	}
	// Der Datenordner selbst ist weg, etwa weil sein Laufwerk fehlt.
	v.ordner = filepath.Join(t.TempDir(), "gibt-es-nicht", "verlauf")
	if _, err := v.TageGelesen(); err == nil {
		t.Fatal("Datenordner fehlt: kein Fehler")
	}
}
