package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func gruppenRegel(t *testing.T, s *Speicher, wert, schutz string, ziele ...Ziel) Eintrag {
	t.Helper()
	e, err := s.RegelAendern(s.Stand(), Eintrag{Art: "gruppe", Wert: wert, Bezeichnung: wert, Schutz: schutz,
		Subdomains: true, Aktiv: true, Ziele: ziele}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func baum(wert string) Ziel { return Ziel{Typ: "domain", Wert: wert, Subdomains: true} }

// (a) Eine Ausnahme gilt nur für ihre eigene Sperre und wird in der Entscheidung genannt.
func TestAusnahmeInnerhalbEinerSperre(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	r := neueV2Regel(t, sp, "instagram.com", "normal", true)
	r.Ausnahmen = []Ziel{{Typ: "domain", Wert: "help.instagram.com"}}
	if _, err := sp.RegelAendern(sp.Stand(), r, false, false); err != nil {
		t.Fatal(err)
	}
	d := sp.Entscheide("help.instagram.com")
	if d.Gesperrt || len(d.Ausnahmen) != 1 || d.Ausnahmen[0].ID != r.ID || d.Ausnahmen[0].Ausnahme.Wert != "help.instagram.com" || d.Erlaubnis != nil {
		t.Fatalf("Ausnahme nicht wirksam oder nicht genannt: %+v", d)
	}
	for _, name := range []string{"instagram.com", "www.instagram.com", "a.help.instagram.com"} {
		if !sp.Entscheide(name).Gesperrt {
			t.Errorf("%s: ohne Subdomains darf die Ausnahme nur genau diesen Namen freigeben", name)
		}
	}
	// Eine zweite Sperre für denselben Namen kennt die Ausnahme nicht.
	neueV2Regel(t, sp, "help.instagram.com", "normal", false)
	if d := sp.Entscheide("help.instagram.com"); !d.Gesperrt || len(d.Treffer) != 1 || len(d.Ausnahmen) != 1 {
		t.Fatalf("Ausnahme wirkt über ihre Sperre hinaus: %+v", d)
	}
}

// (b) „Immer erlauben“ gilt vor Gruppen- und Feedsperren und nennt, was es aufhebt.
func TestImmerErlaubenGegenGruppeUndFeed(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	gruppe := gruppenRegel(t, sp, "Soziale Medien", "normal", baum("instagram.com"), baum("meta.com"))
	feed := Ziel{Typ: "domain", Wert: "meta.com", Subdomains: true, Pfad: []string{"feed:test"}}
	feedRegel := gruppenRegel(t, sp, "Feed", "normal", feed)
	if !sp.Entscheide("accountscenter.meta.com").Gesperrt {
		t.Fatal("Ausgangslage: Gruppe sperrt nicht")
	}
	e, err := sp.ErlaubnisHinzufuegen(sp.Stand(), Ziel{Typ: "domain", Wert: "AccountsCenter.Meta.com."}, false)
	if err != nil || e.Wert != "accountscenter.meta.com" || e.Subdomains {
		t.Fatal(e, err)
	}
	d := sp.Entscheide("accountscenter.meta.com")
	if d.Gesperrt || d.Erlaubnis == nil || d.Erlaubnis.ID != e.ID || len(d.Aufgehoben) != 2 || len(d.Treffer) != 0 {
		t.Fatalf("Erlaubnis nicht vorrangig oder nicht nachvollziehbar: %+v", d)
	}
	ids := map[string]bool{d.Aufgehoben[0].ID: true, d.Aufgehoben[1].ID: true}
	if !ids[gruppe.ID] || !ids[feedRegel.ID] {
		t.Fatalf("aufgehobene Sperren: %+v", d.Aufgehoben)
	}
	if sp.Entscheide("https://accountscenter.meta.com/login").Gesperrt {
		t.Fatal("Erlaubnis gilt nicht für Adressen im Browser")
	}
	for _, name := range []string{"instagram.com", "www.instagram.com", "meta.com", "www.meta.com"} {
		if !sp.Entscheide(name).Gesperrt {
			t.Errorf("%s: Die Erlaubnis darf den Dienst nicht öffnen", name)
		}
	}
	// Die Hosts-Datei und die NRPT-Namensräume bleiben unverändert: meta.com bleibt gesperrt.
	hosts := sp.policy.Load().hosts(time.Now())
	if len(hosts) != 2 || hosts[0] != "instagram.com" || hosts[1] != "meta.com" {
		t.Fatalf("Hosts: %v", hosts)
	}
	// Agenten bekommen die Liste signiert und wenden sie genauso an.
	k := BrowserKonfig{ID: "", Zentrale: sp.OeffentlicherSchluessel()}
	agent, err := pruefeHostsPolicy(sp.SignierteGeraetePolicy(""), k, 0)
	if err != nil {
		t.Fatal(err)
	}
	if agent.entscheide("accountscenter.meta.com", false, time.Now(), true).Gesperrt || !agent.entscheide("meta.com", false, time.Now(), true).Gesperrt {
		t.Fatal("Agent wendet „Immer erlauben“ anders an")
	}
	// Entfernen macht die Sperre wieder wirksam, ohne Schlüssel.
	if err := sp.ErlaubnisEntfernen(sp.Stand(), e.ID); err != nil {
		t.Fatal(err)
	}
	if !sp.Entscheide("accountscenter.meta.com").Gesperrt {
		t.Fatal("Sperre nach dem Entfernen nicht zurück")
	}
}

// (c) Eine Erlaubnis, die eine erweiterte Sperre aufheben würde, braucht den Einrichtungsschlüssel.
func TestImmerErlaubenSchuetztErweiterteSperren(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	gruppenRegel(t, sp, "Meta", "key", baum("instagram.com"), baum("meta.com"))
	neueV2Regel(t, sp, "spiele.example", "normal", true)
	for _, z := range []Ziel{
		{Wert: "accountscenter.meta.com"},             // Name in einer erweiterten Sperre
		{Wert: "meta.com", Subdomains: true},          // ganzer Baum der erweiterten Sperre
		{Wert: "com.meta.com"},                        // tiefer Name im Baum
		{Wert: "instagram.com", Subdomains: true},     // gleicher Baum
		{Wert: "cdn.instagram.com", Subdomains: true}, // Teilbaum
	} {
		if _, err := sp.ErlaubnisHinzufuegen(sp.Stand(), z, false); !errors.Is(err, ErrMaster) {
			t.Errorf("%+v: ohne Schlüssel angenommen (%v)", z, err)
		}
	}
	if len(sp.Erlaubnisse()) != 0 {
		t.Fatal("Liste trotz Ablehnung geändert")
	}
	// Normale Sperren und fremde Namen brauchen keinen Schlüssel.
	for _, z := range []Ziel{{Wert: "login.spiele.example"}, {Wert: "beispiel.org", Subdomains: true}} {
		if _, err := sp.ErlaubnisHinzufuegen(sp.Stand(), z, false); err != nil {
			t.Errorf("%+v: %v", z, err)
		}
	}
	if _, err := sp.ErlaubnisHinzufuegen(sp.Stand(), Ziel{Wert: "accountscenter.meta.com"}, true); err != nil {
		t.Fatal("mit Schlüssel abgelehnt:", err)
	}
	if sp.Entscheide("accountscenter.meta.com").Gesperrt || !sp.Entscheide("www.instagram.com").Gesperrt {
		t.Fatal("Erlaubnis mit Schlüssel falsch angewandt")
	}
	// Auch eine ausgeschaltete erweiterte Sperre lässt sich nicht vorab aushebeln.
	sp2, _ := LadeSpeicher(t.TempDir())
	aus := neueV2Regel(t, sp2, "tiktok.com", "key", true)
	aus.Aktiv = false
	if _, err := sp2.RegelAendern(sp2.Stand(), aus, false, true); err != nil {
		t.Fatal(err)
	}
	if _, err := sp2.ErlaubnisHinzufuegen(sp2.Stand(), Ziel{Wert: "tiktok.com", Subdomains: true}, false); !errors.Is(err, ErrMaster) {
		t.Fatal("ausgeschaltete erweiterte Sperre vorab ausgehebelt:", err)
	}
	// Doppelte Einträge, URLs und Umgehungswege lehnt Riegel ab.
	if _, err := sp.ErlaubnisHinzufuegen(sp.Stand(), Ziel{Wert: "beispiel.org", Subdomains: true}, false); !errors.Is(err, ErrErlaubnisDoppelt) {
		t.Error("doppelt:", err)
	}
	if _, err := sp.ErlaubnisHinzufuegen(sp.Stand(), Ziel{Typ: "url", Wert: "https://beispiel.org/a"}, false); err == nil {
		t.Error("URL als Erlaubnis angenommen")
	}
	if _, err := sp.ErlaubnisHinzufuegen(sp.Stand(), Ziel{Wert: "dns.google"}, false); !errors.Is(err, ErrUmgehung) {
		t.Error("Umgehungsweg erlaubt:", err)
	}
	if _, err := sp.ErlaubnisHinzufuegen(sp.Stand()-1, Ziel{Wert: "neu.example"}, false); !errors.Is(err, ErrKonflikt) {
		t.Error("veralteter Stand:", err)
	}
}

// Entfernte Ausnahmen machen eine erweiterte Sperre strenger und brauchen keinen Schlüssel.
func TestAusnahmeEntfernenOhneSchluessel(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	r := neueV2Regel(t, sp, "instagram.com", "key", true)
	r.Ausnahmen = []Ziel{{Typ: "domain", Wert: "help.instagram.com"}}
	if _, err := sp.RegelAendern(sp.Stand(), r, false, false); !errors.Is(err, ErrMaster) {
		t.Fatal("Ausnahme ohne Schlüssel:", err)
	}
	r, err := sp.RegelAendern(sp.Stand(), r, false, true)
	if err != nil {
		t.Fatal(err)
	}
	r.Ausnahmen = []Ziel{{Typ: "domain", Wert: "help.instagram.com", Subdomains: true}}
	if _, err := sp.RegelAendern(sp.Stand(), r, false, false); !errors.Is(err, ErrMaster) {
		t.Fatal("erweiterte Ausnahme ohne Schlüssel:", err)
	}
	r.Ausnahmen = nil
	if _, err := sp.RegelAendern(sp.Stand(), r, false, false); err != nil {
		t.Fatal("Entfernen braucht keinen Schlüssel:", err)
	}
}

// (d) Mit Subdomains gilt eine Erlaubnis für den ganzen Baum, ohne nur für genau den Namen.
func TestImmerErlaubenSubdomains(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	gruppenRegel(t, sp, "Meta", "normal", baum("meta.com"))
	if _, err := sp.ErlaubnisHinzufuegen(sp.Stand(), Ziel{Wert: "*.accountscenter.meta.com"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.ErlaubnisHinzufuegen(sp.Stand(), Ziel{Wert: "login.meta.com"}, false); err != nil {
		t.Fatal(err)
	}
	for name, gesperrt := range map[string]bool{
		"accountscenter.meta.com":         false,
		"www.accountscenter.meta.com":     false,
		"a.b.accountscenter.meta.com":     false,
		"login.meta.com":                  false,
		"x.login.meta.com":                true,
		"meta.com":                        true,
		"fakeaccountscenter.meta.com":     true,
		"accountscenter.meta.com.example": false, // gar nicht gesperrt
	} {
		if g := sp.Entscheide(name).Gesperrt; g != gesperrt {
			t.Errorf("%s: gesperrt=%v, erwartet %v", name, g, gesperrt)
		}
	}
	d := sp.Entscheide("www.accountscenter.meta.com")
	if d.Erlaubnis == nil || d.Erlaubnis.Wert != "accountscenter.meta.com" || !d.Erlaubnis.Subdomains {
		t.Fatalf("Erlaubnis nicht genannt: %+v", d)
	}
	// Die Vorschau nennt die Sperre, die eine Erlaubnis aufhebt.
	betroffen, key, _ := sp.ErlaubnisWirkung(Ziel{Typ: "domain", Wert: "cdn.meta.com", Subdomains: true}, "")
	if len(betroffen) != 1 || key {
		t.Fatal(betroffen, key)
	}
	if betroffen, _, _ := sp.ErlaubnisWirkung(Ziel{Typ: "domain", Wert: "andere.example"}, ""); len(betroffen) != 0 {
		t.Fatal(betroffen)
	}
}

// Ein erlaubter Name bleibt erlaubt, auch wenn seine Weiterleitung (CNAME) auf eine gesperrte
// Domain zeigt. Ohne Erlaubnis sperrt die CNAME-Prüfung ihn weiter.
func TestImmerErlaubenUndCNAME(t *testing.T) {
	up := testDNSServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		c, _ := dns.NewRR(r.Question[0].Name + " 300 IN CNAME star.c10r.facebook.com.")
		a, _ := dns.NewRR("star.c10r.facebook.com. 300 IN A 203.0.113.9")
		m.Answer = append(m.Answer, c, a)
		_ = w.WriteMsg(m)
	})
	sp, _ := LadeSpeicher(t.TempDir())
	gruppenRegel(t, sp, "Meta", "normal", baum("facebook.com"))
	f := NeuerDNSFilter(sp, []string{up})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := NeuerDoH(ctx, sp, f)
	frage := func(name string) *dns.Msg {
		m := new(dns.Msg)
		m.SetQuestion(dns.Fqdn(name), dns.TypeA)
		m.RecursionDesired = true
		return dohAntwort(d, m, nil)
	}
	gesperrt := func(m *dns.Msg) bool {
		for _, rr := range m.Answer {
			if a, ok := rr.(*dns.A); ok && a.A.String() == "203.0.113.9" {
				return false
			}
		}
		return true
	}
	if !gesperrt(frage("accountscenter.meta.com")) {
		t.Fatal("Ausgangslage: CNAME auf gesperrte Domain nicht gesperrt")
	}
	if _, err := sp.ErlaubnisHinzufuegen(sp.Stand(), Ziel{Wert: "accountscenter.meta.com"}, false); err != nil {
		t.Fatal(err)
	}
	if gesperrt(frage("accountscenter.meta.com")) {
		t.Fatal("erlaubter Name über seinen CNAME gesperrt")
	}
	if !gesperrt(frage("andere.meta.com")) {
		t.Fatal("CNAME-Prüfung für andere Namen ausgeschaltet")
	}
}

// Die Schnittstelle für „Immer erlauben“: nur in der geschützten Ansicht, mit Vorschau und
// Einrichtungsschlüssel für erweiterte Sperren.
func TestImmerErlaubenSchnittstelle(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	glasLeeren()
	h := NeuesWeb(sp, NeuerDNSFilter(sp, nil), nil).Handler()
	schluessel := einrichten(t, h)
	gruppenRegel(t, sp, "Meta", "normal", baum("meta.com"))
	glasMu.Lock()
	glasAnsicht = ""
	glasMu.Unlock()
	for _, weg := range [][2]string{{"GET", "/api/v2/erlaubnisse"}, {"POST", "/api/v2/erlaubnisse/pruefen"}, {"POST", "/api/v2/erlaubnisse"}, {"DELETE", "/api/v2/erlaubnisse/x"}} {
		if c, j := anfrage(t, h, weg[0], weg[1], map[string]any{}, nil); c != 403 || j["code"] != "privat_gesperrt" {
			t.Errorf("%v ohne geschützte Ansicht: %d %v", weg, c, j)
		}
	}
	oeffneTestAnsicht(t, h, testPasswort)
	c, v := anfrage(t, h, "POST", "/api/v2/erlaubnisse/pruefen", map[string]any{"wert": "accountscenter.meta.com"}, nil)
	if c != 200 || v["schluessel_noetig"] != false || len(v["aufgehobene_regeln"].([]any)) != 1 {
		t.Fatal(c, v)
	}
	neu := map[string]any{"wert": "accountscenter.meta.com", "erwarteter_stand": v["stand"], "vorschau_hash": "falsch"}
	if c, j := anfrage(t, h, "POST", "/api/v2/erlaubnisse", neu, nil); c != 422 {
		t.Fatal("ohne passende Vorschau gespeichert:", c, j)
	}
	neu["vorschau_hash"] = v["vorschau_hash"]
	c, j := anfrage(t, h, "POST", "/api/v2/erlaubnisse", neu, nil)
	if c != 200 || sp.Entscheide("accountscenter.meta.com").Gesperrt {
		t.Fatal(c, j)
	}
	e := j["entscheidung"].(map[string]any)
	if e["gesperrt"] != false || e["erlaubnis"].(map[string]any)["wert"] != "accountscenter.meta.com" || len(e["aufgehobene_regeln"].([]any)) != 1 {
		t.Fatal("Entscheidung nennt die Erlaubnis nicht:", e)
	}
	_, liste := anfrage(t, h, "GET", "/api/v2/erlaubnisse", nil, nil)
	eintraege := liste["erlaubnisse"].([]any)
	if len(eintraege) != 1 || len(eintraege[0].(map[string]any)["aufgehobene_regeln"].([]any)) != 1 {
		t.Fatal(liste)
	}
	id := eintraege[0].(map[string]any)["id"].(string)

	// Ausnahme einer Sperre: die Vorschau sagt, ob sie diese Sperre überhaupt betrifft.
	regel := neueV2Regel(t, sp, "instagram.com", "key", true)
	c, v = anfrage(t, h, "POST", "/api/v2/erlaubnisse/pruefen", map[string]any{"wert": "help.instagram.com", "regel_id": regel.ID}, nil)
	if c != 200 || v["schluessel_noetig"] != true || len(v["aufgehobene_regeln"].([]any)) != 1 {
		t.Fatal(c, v)
	}
	if c, v := anfrage(t, h, "POST", "/api/v2/erlaubnisse/pruefen", map[string]any{"wert": "beispiel.org", "regel_id": regel.ID}, nil); c != 200 || len(v["aufgehobene_regeln"].([]any)) != 0 {
		t.Fatal(c, v)
	}
	if c, _ := anfrage(t, h, "POST", "/api/v2/erlaubnisse/pruefen", map[string]any{"wert": "beispiel.org", "regel_id": "unbekannt"}, nil); c != 404 {
		t.Fatal(c)
	}

	// Erweiterte Sperre: erst mit dem Einrichtungsschlüssel.
	c, v = anfrage(t, h, "POST", "/api/v2/erlaubnisse/pruefen", map[string]any{"wert": "*.instagram.com"}, nil)
	if c != 200 || v["schluessel_noetig"] != true {
		t.Fatal(c, v)
	}
	neu = map[string]any{"wert": "*.instagram.com", "erwarteter_stand": v["stand"], "vorschau_hash": v["vorschau_hash"]}
	if c, _ := anfrage(t, h, "POST", "/api/v2/erlaubnisse", neu, nil); c != 403 {
		t.Fatal("erweiterte Sperre ohne Schlüssel aufgehoben:", c)
	}
	time.Sleep(1100 * time.Millisecond)
	neu["schluessel"] = schluessel
	if c, j := anfrage(t, h, "POST", "/api/v2/erlaubnisse", neu, nil); c != 200 || sp.Entscheide("www.instagram.com").Gesperrt {
		t.Fatal(c, j)
	}

	if c, _ := anfrage(t, h, "DELETE", "/api/v2/erlaubnisse/"+id, map[string]any{"erwarteter_stand": 0}, nil); c != 409 {
		t.Fatal("veralteter Stand angenommen", c)
	}
	if c, j := anfrage(t, h, "DELETE", "/api/v2/erlaubnisse/"+id, map[string]any{"erwarteter_stand": sp.Stand()}, nil); c != 200 {
		t.Fatal(c, j)
	}
	if !sp.Entscheide("accountscenter.meta.com").Gesperrt {
		t.Fatal("Entfernen wirkt nicht")
	}
}

// Die Browser-Erweiterung kennt nur Ausnahmen mit Subdomains: „Immer erlauben“ wird dort
// so genau wie möglich übertragen und nie breiter als im DNS-Filter.
func TestImmerErlaubenFuerURLSperren(t *testing.T) {
	regel := Eintrag{Art: "url", Wert: "https://www.example.com/shorts", Subdomains: true}
	fall := func(a Erlaubnis) (Eintrag, bool) { return urlRegelMitErlaubnissen(regel, []Erlaubnis{a}) }
	if _, ok := fall(Erlaubnis{Wert: "example.com", Subdomains: true}); ok {
		t.Error("ganzer Baum erlaubt, Sperre bleibt")
	}
	if e, ok := fall(Erlaubnis{Wert: "m.www.example.com", Subdomains: true}); !ok || len(e.Ausnahmen) != 1 || e.Ausnahmen[0].Wert != "m.www.example.com" {
		t.Error("tiefere Erlaubnis nicht als Ausnahme übertragen", e)
	}
	if e, ok := fall(Erlaubnis{Wert: "www.example.com"}); !ok || len(e.Ausnahmen) != 0 {
		t.Error("Erlaubnis ohne Subdomains zu breit übertragen", e)
	}
	regel.Subdomains = false
	if _, ok := fall(Erlaubnis{Wert: "www.example.com"}); ok {
		t.Error("genau passende Erlaubnis, Sperre bleibt")
	}
	if e, ok := fall(Erlaubnis{Wert: "andere.example"}); !ok || len(e.Ausnahmen) != 0 {
		t.Error("fremde Erlaubnis übertragen", e)
	}
}
