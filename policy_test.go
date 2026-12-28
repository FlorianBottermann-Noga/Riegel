package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestV2Ziele(t *testing.T) {
	for _, input := range []string{"www.Example.COM.", "bücher.de", "*.example.com", "tenant.github.io"} {
		z, err := NormalisiereZiel(Ziel{Typ: "domain", Wert: input})
		if err != nil {
			t.Errorf("%s: %v", input, err)
		}
		if input == "www.Example.COM." && z.Wert != "www.example.com" {
			t.Fatal("www must be preserved")
		}
	}
	for _, input := range []string{"github.io", "co.uk", "127.1", "2130706433", "0x7f000001", "127.0.0.1", "example..com", "-bad.com", "bad-.com", "https://example.com/shop", "user@example.com", "fritz.box", "x.home.arpa", "a\n.com", "foo*.com", "*.github.io", "example.com:443"} {
		if z, err := NormalisiereZiel(Ziel{Typ: "domain", Wert: input}); err == nil {
			t.Errorf("unsafe domain accepted %q: %+v", input, z)
		}
	}
	exact := Ziel{Typ: "domain", Wert: "example.com"}
	tree := exact
	tree.Subdomains = true
	for _, test := range []struct {
		host  string
		exact bool
		tree  bool
	}{{"example.com", true, true}, {"www.example.com", false, true}, {"a.b.example.com", false, true}, {"evil-example.com", false, false}, {"example.com.evil.test", false, false}} {
		if zielPasst(exact, test.host) != test.exact || zielPasst(tree, test.host) != test.tree {
			t.Error(test.host)
		}
	}
}

func TestV2URLVertrag(t *testing.T) {
	z, err := NormalisiereZiel(Ziel{Typ: "url", Wert: "https://WWW.example.com:443/shop?a=1&b=2", PfadModus: "unterpfade"})
	if err != nil || z.Wert != "https://www.example.com/shop?a=1&b=2" {
		t.Fatalf("%+v %v", z, err)
	}
	for _, u := range []string{"https://www.example.com/shop?a=1&b=2", "https://www.example.com/shop/one?a=1&b=2"} {
		if !zielPasst(z, u) {
			t.Error(u)
		}
	}
	for _, u := range []string{"https://www.example.com/shopping?a=1&b=2", "https://www.example.com/shop?b=2&a=1", "http://www.example.com/shop?a=1&b=2", "https://example.com/shop?a=1&b=2"} {
		if zielPasst(z, u) {
			t.Error(u)
		}
	}
	for _, u := range []string{"ftp://example.com/a", "https://user:pass@example.com", "https://example.com/a#x", "https://example.com/a/../b", "https://example.com/%2e%2e/b", "https://example.com:99999/a"} {
		if _, err := NormalisiereZiel(Ziel{Typ: "url", Wert: u}); err == nil {
			t.Errorf("invalid URL accepted: %s", u)
		}
	}
}

func neueV2Regel(t *testing.T, s *Speicher, wert, schutz string, sub bool) Eintrag {
	t.Helper()
	e, err := s.RegelAendern(s.Stand(), Eintrag{Art: "domain", Wert: wert, Schutz: schutz, Subdomains: sub, Aktiv: true}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestV2UrspruengePauseUndMaster(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	normal := neueV2Regel(t, sp, "dundle.com", "normal", false)
	key := neueV2Regel(t, sp, "dundle.com", "key", true)
	if n := len(sp.Entscheide("dundle.com").Treffer); n != 2 {
		t.Fatal(n)
	}
	normal.Aktiv = false
	if _, err := sp.RegelAendern(sp.Stand(), normal, false, false); err != nil {
		t.Fatal(err)
	}
	if !sp.Entscheide("www.dundle.com").Gesperrt {
		t.Fatal("independent protected origin lost")
	}
	key.Aktiv = false
	if _, err := sp.RegelAendern(sp.Stand(), key, false, false); !errors.Is(err, ErrMaster) {
		t.Fatal(err)
	}
	key.Aktiv = true
	key.Ausnahmen = []Ziel{{Typ: "domain", Wert: "dundle.com", Subdomains: true}}
	if _, err := sp.RegelAendern(sp.Stand(), key, false, false); !errors.Is(err, ErrMaster) {
		t.Fatal("unauthorized exception")
	}
	if err := sp.SetzeRegelPause(time.Now().Add(time.Minute), false); err != nil {
		t.Fatal(err)
	}
	if !sp.Entscheide("dundle.com").Gesperrt {
		t.Fatal("normal pause bypassed key")
	}
	if err := sp.SetzeRegelPause(time.Now().Add(time.Minute), true); err != nil {
		t.Fatal(err)
	}
	if sp.Entscheide("dundle.com").Gesperrt || len(sp.policy.Load().hosts(time.Now())) != 0 {
		t.Fatal("all-pause inconsistent with hosts")
	}
	_ = sp.SetzeRegelPause(time.Time{}, true)
	if !sp.Entscheide("dundle.com").Gesperrt {
		t.Fatal("resume failed")
	}
}

// Die Einstellung „protokoll“ (Liste der letzten DNS-Fragen) gibt es nicht mehr. Dateien
// aus älteren Versionen, die sie noch enthalten, laden weiter; beim nächsten Speichern fällt
// die Angabe weg, alles andere bleibt.
func TestAlteDateiMitProtokollEinstellung(t *testing.T) {
	// Eine Datei, wie Riegel sie schreibt, ergänzt um die alte Angabe.
	vorlage, _ := LadeSpeicher(t.TempDir())
	setzeTestEinstellungen(vorlage, Einstellungen{Anbieter: "cloudflare", Router: "192.168.178.1"})
	neueV2Regel(t, vorlage, "example.org", "key", true)
	roh, _ := os.ReadFile(vorlage.pfad)
	var v2 map[string]any
	if err := json.Unmarshal(roh, &v2); err != nil {
		t.Fatal(err)
	}
	v2["einstellungen"].(map[string]any)["protokoll"] = false
	mitProtokoll, _ := json.Marshal(v2)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sainfra.json"), mitProtokoll, 0o600); err != nil {
		t.Fatal(err)
	}
	sp, err := LadeSpeicher(dir)
	if err != nil {
		t.Fatal("alte Datei lädt nicht:", err)
	}
	if e := sp.Einstellungen(); e.Anbieter != "cloudflare" || e.Router != "192.168.178.1" {
		t.Fatalf("Einstellungen verloren: %+v", e)
	}
	if !sp.Entscheide("www.example.org").Gesperrt || len(sp.Eintraege()) != 1 || sp.Eintraege()[0].Schutz != "key" {
		t.Fatal("Sperre aus der alten Datei verloren")
	}
	f := NeuerDNSFilter(sp, nil)
	if w := NeueKonfig(sp, f, Grundwerte{Upstream: []string{"9.9.9.9:53"}}).Wirksam(); w.Anbieter != "cloudflare" || f.Upstreams()[0] != "1.1.1.1:53" {
		t.Fatalf("Einstellungen nicht angewendet: %+v", w)
	}
	neueV2Regel(t, sp, "example.net", "normal", true)
	roh, err = os.ReadFile(sp.pfad)
	if err != nil || bytes.Contains(roh, []byte("protokoll")) || !bytes.Contains(roh, []byte(`"anbieter": "cloudflare"`)) {
		t.Fatalf("nach dem Speichern: %v\n%s", err, roh)
	}
	if neu, err := LadeSpeicher(dir); err != nil || !neu.Entscheide("example.org").Gesperrt || !neu.Entscheide("example.net").Gesperrt {
		t.Fatal("erneutes Laden:", err)
	}
}

func TestV2AtomarUndParallel(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	e := neueV2Regel(t, sp, "example.org", "normal", false)
	stand := sp.Stand()
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Go(func() { _, err := sp.RegelAendern(stand, e, false, false); results <- err })
	}
	wg.Wait()
	close(results)
	conflicts := 0
	for err := range results {
		if errors.Is(err, ErrKonflikt) {
			conflicts++
		}
	}
	if conflicts != 1 {
		t.Fatal(conflicts)
	}
	original := sp.pfad
	sp.pfad = filepath.Join(t.TempDir(), "missing", "sainfra.json")
	e.Aktiv = false
	before := sp.Stand()
	if _, err := sp.RegelAendern(before, e, false, false); err == nil {
		t.Fatal("expected persistence error")
	}
	if sp.Stand() != before || !sp.Entscheide("example.org").Gesperrt {
		t.Fatal("failed persistence changed policy")
	}
	sp.pfad = original
}

func TestV2KatalogUndGruppen(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	if len(dienstKatalog.Dienste) != 181 {
		t.Fatal("catalogue truncated")
	}
	p, err := sp.GruppenVorschau("profil:konsum_kern")
	if err != nil || len(p.Ziele) != 0 || len(p.Ausstehend) == 0 {
		t.Fatal("research seeds activated automatically", err)
	}
	g, err := sp.GruppeSpeichern(sp.Stand(), Gruppe{Name: "Konsum Test", EigeneRegeln: []Ziel{{Typ: "domain", Wert: "dundle.com"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	p, _ = sp.GruppenVorschau("gruppe:" + g.ID)
	e, err := sp.RegelAendern(sp.Stand(), Eintrag{Art: "gruppe", Wert: "gruppe:" + g.ID, Ziele: p.Ziele, Schutz: "key", Aktiv: true}, false, false)
	if err != nil || !sp.Entscheide("a.b.dundle.com").Gesperrt || sp.Entscheide("tenant.amazonaws.com").Gesperrt || sp.Entscheide("tenant.cloudfront.net").Gesperrt {
		t.Fatal("group or collateral guard failed", err)
	}
	g.Mitglieder = []string{"gruppe:" + g.ID}
	if _, err := sp.GruppeSpeichern(sp.Stand(), g, true); err == nil {
		t.Fatal("cycle accepted")
	}
	g.Mitglieder = nil
	g.EigeneRegeln = []Ziel{{Typ: "domain", Wert: "example.org"}}
	if _, err := sp.GruppeSpeichern(sp.Stand(), g, false); !errors.Is(err, ErrMaster) {
		t.Fatal("protected dependency weakened", err, e)
	}
}

func TestV2APIUndHosts(t *testing.T) {
	sp, h := neueTestumgebung(t)
	key := einrichten(t, h)
	c, p := anfrage(t, h, "POST", "/api/v2/ziele/pruefen", map[string]any{"ziel_typ": "domain", "wert": "www.example.org", "subdomains": false}, nil)
	if c != 200 {
		t.Fatal(c, p)
	}
	body := map[string]any{"ziel_typ": "domain", "wert": "www.example.org", "schutz": "normal", "aktiv": true, "erwarteter_stand": p["stand"], "vorschau_hash": p["vorschau_hash"]}
	c, result := anfrage(t, h, "POST", "/api/v2/regeln", body, nil)
	if c != 200 {
		t.Fatal(c, result)
	}
	id := result["regel"].(map[string]any)["id"].(string)
	if sp.Entscheide("m.www.example.org").Gesperrt || !sp.Entscheide("www.example.org").Gesperrt {
		t.Fatal("exact semantics")
	}
	hosts := MischeHosts("", sp.policy.Load().hosts(time.Now()))
	if strings.Contains(hosts, "m.www") || strings.Contains(hosts, "www.www") {
		t.Fatal("hosts broadened exact target")
	}
	if c, j := anfrage(t, h, "PATCH", "/api/v2/regeln/"+id, map[string]any{"erwarteter_stand": sp.Stand(), "aktiv": false}, nil); c != 200 {
		t.Fatal(c, j)
	}
	hash := sp.MasterHash()
	other, _ := HashSchluessel("OTHER-KEY")
	_ = sp.SetzeHash(other)
	if sp.MasterHash() != hash {
		t.Fatal("rotation replaced master")
	}
	ok, _ := PruefeSchluessel(key, sp.MasterHash())
	if !ok {
		t.Fatal("initial key lost")
	}
	if c, _ := anfrage(t, h, "POST", "/api/v2/ziele/pruefen", map[string]any{"ziel_typ": "domain", "wert": "example.org", "unknown": true}, nil); c != 422 {
		t.Fatal("unknown safety field accepted", c)
	}
}

func BenchmarkPolicyDomains(b *testing.B) {
	for _, n := range []int{100000, 1000000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			z := zustand{}
			for i := range n {
				id := fmt.Sprint(i)
				z.Eintraege = append(z.Eintraege, Eintrag{ID: id, Art: "domain", Wert: id + ".example.org", Schutz: "normal", Aktiv: true, Subdomains: true})
			}
			p := bauePolicy(z)
			b.ResetTimer()
			for b.Loop() {
				p.entscheide("deep.12345.example.org", false, time.Now(), true)
			}
		})
	}
}

func TestV2IdempotenteWiederholung(t *testing.T) {
	sp, h := neueTestumgebung(t)
	einrichten(t, h)
	c, p := anfrage(t, h, "POST", "/api/v2/ziele/pruefen", map[string]any{"ziel_typ": "domain", "wert": "example.org"}, nil)
	if c != 200 {
		t.Fatal(c, p)
	}
	body := map[string]any{"ziel_typ": "domain", "wert": "example.org", "schutz": "normal", "aktiv": true,
		"erwarteter_stand": p["stand"], "vorschau_hash": p["vorschau_hash"], "idempotenz": "retry-test"}
	c, first := anfrage(t, h, "POST", "/api/v2/regeln", body, nil)
	if c != 200 {
		t.Fatal(c, first)
	}
	stand := sp.Stand()
	c, retry := anfrage(t, h, "POST", "/api/v2/regeln", body, nil)
	if c != 200 || sp.Stand() != stand || len(sp.Eintraege()) != 1 || retry["wiederholt"] != true {
		t.Fatal("retry changed policy", c, retry)
	}
	body["aktiv"] = false
	if c, _ := anfrage(t, h, "POST", "/api/v2/regeln", body, nil); c != 409 {
		t.Fatal("different request reused idempotency key", c)
	}
}

func TestV2DefekterAltbestandBleibtUnveraendert(t *testing.T) {
	// Weder ältere noch neuere Zustandsversionen: Riegel startet nicht und lässt die Datei stehen.
	for _, fixture := range []string{`{"version":1,"eintraege":[{"id":"a","art":"domain","wert":"example.org"}]}`, `{"version":99}`} {
		dir := t.TempDir()
		pfad := filepath.Join(dir, "sainfra.json")
		if err := os.WriteFile(pfad, []byte(fixture), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LadeSpeicher(dir); err == nil {
			t.Fatal("unsupported version accepted", fixture)
		}
		if nachher, _ := os.ReadFile(pfad); string(nachher) != fixture {
			t.Fatal("rejected file replaced", fixture)
		}
	}
	var z zustand
	bad := []byte(`{"version":2,"regeln_v2":[{"id":"a","art":"domain","wert":"example.org","aktiv":null,"subdomains":true,"schutz":"key","ursprung_id":"a","schluessel_ref":"master"}]}`)
	if dekodiereZustand(bad, &z) == nil {
		t.Fatal("null active flag could deactivate protection")
	}
}

func TestV2AbgelaufenePauseImKompatibilitaetsindex(t *testing.T) {
	s, _ := LadeSpeicher(t.TempDir())
	neueV2Regel(t, s, "example.org", "normal", true)
	if err := s.SetzeRegelPause(time.Now().Add(-time.Minute), true); err != nil {
		t.Fatal(err)
	}
	if !s.Entscheide("www.example.org").Gesperrt {
		t.Fatal("expired pause still lifts the rule")
	}
	if !globPasst("example.org", "example.org") || globPasst("example.org", "other.org") {
		t.Fatal("literal legacy pattern mismatch")
	}
}

// Der Katalog änderte nach Riegel 5.2 nur Herkunftsangaben: Eine Freigabe für den vorigen
// Stand gilt weiter, eine für einen fremden Stand nicht.
func TestKatalogFreigabeGiltNachHerkunftsaenderung(t *testing.T) {
	for stand, gilt := range map[string]bool{katalogStand(): true, katalogStandVorher: true, "fremd": false} {
		z := zustand{Freigaben: map[string]KatalogFreigabe{"instagram": {DienstID: "instagram", KatalogStand: stand, NetzGetestet: true}}}
		p, err := loeseGruppe(z, "dienst:instagram")
		if err != nil || (len(p.Ziele) > 0) != gilt || (len(p.Ausstehend) == 0) != gilt {
			t.Fatalf("Stand %q: %+v %v", stand, p, err)
		}
	}
}
