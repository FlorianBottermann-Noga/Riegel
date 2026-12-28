package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

// kurzRegel legt eine Sperre für eine ganze Website mit Minuten für „Kurz erlauben“ an.
func kurzRegel(t *testing.T, s *Speicher, wert, schutz string, minuten int) Eintrag {
	t.Helper()
	e, err := s.RegelAendern(s.Stand(), Eintrag{Art: "domain", Wert: wert, Schutz: schutz, Subdomains: true,
		Aktiv: true, KurzMinuten: minuten}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func kurzGesperrt(s *Speicher, name string, jetzt time.Time) bool {
	return s.policy.Load().entscheide(name, false, jetzt, false).Gesperrt
}

// Öffnen verbraucht die Minuten des Tages, Schließen schreibt den Rest gut, am nächsten Tag
// gibt es die Minuten neu.
func TestKurzErlaubenTagesMinuten(t *testing.T) {
	dir := t.TempDir()
	sp, _ := LadeSpeicher(dir)
	r := kurzRegel(t, sp, "instagram.com", "normal", 5)
	jetzt := time.Date(2026, 12, 19, 12, 0, 0, 0, time.Local)

	st, err := sp.KurzOeffnen(sp.Stand(), r.ID, jetzt)
	if err != nil || !st.Bis.Equal(jetzt.Add(5*time.Minute)) {
		t.Fatal(st, err)
	}
	for _, name := range []string{"instagram.com", "www.instagram.com"} {
		if kurzGesperrt(sp, name, jetzt.Add(time.Minute)) {
			t.Errorf("%s während der kurzen Öffnung gesperrt", name)
		}
		if !kurzGesperrt(sp, name, jetzt.Add(5*time.Minute)) {
			t.Errorf("%s nach Ablauf nicht wieder gesperrt", name)
		}
	}
	d := sp.policy.Load().entscheide("www.instagram.com", false, jetzt.Add(time.Minute), false)
	if len(d.Kurz) != 1 || d.Kurz[0].ID != r.ID || !d.Kurz[0].Bis.Equal(st.Bis) {
		t.Fatalf("Entscheidung nennt die kurze Öffnung nicht: %+v", d)
	}
	// Zweimal öffnen verlängert nichts.
	if st2, err := sp.KurzOeffnen(sp.Stand(), r.ID, jetzt.Add(time.Minute)); err != nil || !st2.Bis.Equal(st.Bis) {
		t.Fatal("erneutes Öffnen verlängert das Fenster:", st2, err)
	}
	// Nach zwei Minuten wieder sperren: drei Minuten bleiben für heute.
	if _, err := sp.KurzSchliessen(sp.Stand(), r.ID, jetzt.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !kurzGesperrt(sp, "instagram.com", jetzt.Add(2*time.Minute+time.Second)) {
		t.Fatal("„Wieder sperren“ wirkt nicht sofort")
	}
	rest, _ := kurzRest(r, sp.KurzStaende()[r.ID], jetzt.Add(3*time.Minute))
	if rest != 180 {
		t.Fatalf("Restsekunden: %d, erwartet 180", rest)
	}
	st, err = sp.KurzOeffnen(sp.Stand(), r.ID, jetzt.Add(3*time.Minute))
	if err != nil || !st.Bis.Equal(jetzt.Add(6*time.Minute)) {
		t.Fatal("Rest nicht nutzbar:", st, err)
	}
	if _, err := sp.KurzOeffnen(sp.Stand(), r.ID, jetzt.Add(10*time.Minute)); !errors.Is(err, ErrKurzVerbraucht) {
		t.Fatal("verbrauchte Minuten erneut geöffnet:", err)
	}
	// Am nächsten Tag gibt es die Minuten wieder.
	morgen := jetzt.Add(24 * time.Hour)
	if rest, _ := kurzRest(r, sp.KurzStaende()[r.ID], morgen); rest != 300 {
		t.Fatalf("neuer Tag: %d Sekunden", rest)
	}
	if st, err := sp.KurzOeffnen(sp.Stand(), r.ID, morgen); err != nil || !st.Bis.Equal(morgen.Add(5*time.Minute)) {
		t.Fatal(st, err)
	}
	// Der Stand übersteht einen Neustart.
	sp2, err := LadeSpeicher(dir)
	if err != nil {
		t.Fatal(err)
	}
	if kurzGesperrt(sp2, "instagram.com", morgen.Add(time.Minute)) {
		t.Fatal("offenes Fenster nach Neustart verloren")
	}
}

// Ohne Minuten, deaktiviert oder für einzelne Adressen lässt sich nichts kurz öffnen.
func TestKurzErlaubenNurFuerGanzeWebsites(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	ohne := neueV2Regel(t, sp, "example.org", "normal", true)
	if _, err := sp.KurzOeffnen(sp.Stand(), ohne.ID, time.Now()); !errors.Is(err, ErrKurzNichtErlaubt) {
		t.Fatal("Sperre ohne Minuten geöffnet:", err)
	}
	if _, err := sp.KurzOeffnen(sp.Stand(), "unbekannt", time.Now()); !errors.Is(err, ErrNichtGefunden) {
		t.Fatal(err)
	}
	if _, err := sp.KurzOeffnen(0, ohne.ID, time.Now()); !errors.Is(err, ErrKonflikt) {
		t.Fatal("veralteter Stand angenommen:", err)
	}
	for _, m := range []int{-5, 7, 120} {
		x := ohne
		x.KurzMinuten = m
		if _, err := sp.RegelAendern(sp.Stand(), x, false, false); err == nil {
			t.Errorf("%d Minuten angenommen", m)
		}
	}
	if _, err := sp.RegelAendern(sp.Stand(), Eintrag{Art: "url", Wert: "https://example.net/a", Schutz: "normal",
		KurzMinuten: 5}, false, false); err == nil {
		t.Fatal("Kurz erlauben für eine einzelne Adresse angenommen")
	}
	if _, err := sp.RegelAendern(sp.Stand(), Eintrag{Art: "gruppe", Wert: "Meta", Bezeichnung: "Meta", Schutz: "normal",
		Subdomains: true, Aktiv: true, Ziele: []Ziel{baum("meta.com")}, KurzMinuten: 5}, false, false); err == nil {
		t.Fatal("Kurz erlauben für eine Gruppe angenommen")
	}
}

// Mehr Minuten schwächen eine erweiterte Sperre und brauchen den Einrichtungsschlüssel;
// weniger Minuten, Öffnen und Schließen nicht. Löschen räumt den Stand auf.
func TestKurzErlaubenErweiterteSperre(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	r := kurzRegel(t, sp, "instagram.com", "key", 0)
	mehr := r
	mehr.KurzMinuten = 5
	if !schwaechtRegel(r, mehr, false) {
		t.Fatal("mehr Minuten gelten nicht als Schwächung")
	}
	if _, err := sp.RegelAendern(sp.Stand(), mehr, false, false); !errors.Is(err, ErrMaster) {
		t.Fatal("Minuten ohne Schlüssel erhöht:", err)
	}
	r, err := sp.RegelAendern(sp.Stand(), mehr, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sp.KurzOeffnen(sp.Stand(), r.ID, time.Now()); err != nil {
		t.Fatal("Öffnen braucht keinen Schlüssel:", err)
	}
	if kurzGesperrt(sp, "www.instagram.com", time.Now()) {
		t.Fatal("erweiterte Sperre nicht kurz geöffnet")
	}
	if _, err := sp.KurzSchliessen(sp.Stand(), r.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !kurzGesperrt(sp, "www.instagram.com", time.Now()) {
		t.Fatal("nicht wieder gesperrt")
	}
	// Weniger Minuten schließen ein offenes Fenster und brauchen keinen Schlüssel.
	if _, err := sp.KurzOeffnen(sp.Stand(), r.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	weniger := r
	weniger.KurzMinuten = 0
	if schwaechtRegel(r, weniger, false) {
		t.Fatal("weniger Minuten gelten als Schwächung")
	}
	if _, err := sp.RegelAendern(sp.Stand(), weniger, false, false); err != nil {
		t.Fatal(err)
	}
	if !kurzGesperrt(sp, "www.instagram.com", time.Now()) || len(sp.KurzStaende()) != 0 {
		t.Fatal("ohne Minuten bleibt die Sperre offen:", sp.KurzStaende())
	}

	n := kurzRegel(t, sp, "example.org", "normal", 10)
	if _, err := sp.KurzOeffnen(sp.Stand(), n.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.RegelAendern(sp.Stand(), n, true, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := sp.KurzStaende()[n.ID]; ok {
		t.Fatal("gelöschte Sperre hinterlässt ein Zeitfenster")
	}
}

// Agenten mit Hosts-Datei bekommen das Fenster über die signierte Richtlinie; der DNS-Filter
// begrenzt die Gültigkeit seiner Antworten auf das Ende des Fensters.
func TestKurzErlaubenAgentUndDNS(t *testing.T) {
	up := testDNSServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		a, _ := dns.NewRR(r.Question[0].Name + " 3600 IN A 203.0.113.7")
		m.Answer = append(m.Answer, a)
		_ = w.WriteMsg(m)
	})
	sp, _ := LadeSpeicher(t.TempDir())
	r := kurzRegel(t, sp, "instagram.com", "normal", 5)
	neueV2Regel(t, sp, "example.net", "normal", true)
	g, token, _ := sp.GeraetKoppeln("Hosts-Test", "hosts")
	k := BrowserKonfig{URL: "http://127.0.0.1", ID: g.ID, Token: token, Zentrale: sp.OeffentlicherSchluessel()}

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
	if a := frage("www.instagram.com"); len(a.Answer) != 1 || strings.Contains(a.Answer[0].String(), "203.0.113.7") {
		t.Fatal("Ausgangslage nicht gesperrt:", a)
	}

	jetzt := time.Now()
	if _, err := sp.KurzOeffnen(sp.Stand(), r.ID, jetzt); err != nil {
		t.Fatal(err)
	}
	a := frage("www.instagram.com")
	if len(a.Answer) != 1 || !strings.Contains(a.Answer[0].String(), "203.0.113.7") {
		t.Fatal("kurz geöffnet, aber nicht aufgelöst:", a)
	}
	if ttl := a.Answer[0].Header().Ttl; ttl > 300 || ttl == 0 {
		t.Fatalf("Gültigkeit %d s reicht über das Fenster hinaus", ttl)
	}
	if a := frage("example.net"); strings.Contains(a.String(), "203.0.113.7") {
		t.Fatal("andere Sperre mitgeöffnet")
	}
	// Auch sonst gilt eine erlaubte Antwort höchstens eine Minute, damit neue Sperren schnell wirken.
	if a := frage("example.org"); len(a.Answer) != 1 || a.Answer[0].Header().Ttl > 60 || a.Answer[0].Header().Ttl == 0 {
		t.Fatal("erlaubte Antwort zu lange gültig:", a)
	}

	p, err := pruefeHostsPolicy(sp.SignierteGeraetePolicy(g.ID), k, 0)
	if err != nil {
		t.Fatal(err)
	}
	enthalten := func(hosts []string, name string) bool {
		for _, h := range hosts {
			if h == name {
				return true
			}
		}
		return false
	}
	if h := p.hosts(jetzt.Add(time.Minute)); enthalten(h, "instagram.com") || !enthalten(h, "example.net") {
		t.Fatal("Hosts-Agent: offenes Fenster nicht übernommen", h)
	}
	if h := p.hosts(jetzt.Add(6 * time.Minute)); !enthalten(h, "instagram.com") {
		t.Fatal("Hosts-Agent: nach Ablauf nicht wieder gesperrt", h)
	}
}

// Die Schnittstelle: nur in der geschützten Ansicht; mehr Minuten für eine erweiterte Sperre
// nur mit dem Einrichtungsschlüssel, Öffnen und Schließen ohne.
func TestKurzErlaubenSchnittstelle(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	glasLeeren()
	h := NeuesWeb(sp, NeuerDNSFilter(sp, nil), nil).Handler()
	schluessel := einrichten(t, h)
	r := kurzRegel(t, sp, "instagram.com", "key", 0)
	glasMu.Lock()
	glasAnsicht = ""
	glasMu.Unlock()
	for _, m := range []string{"POST", "DELETE"} {
		if c, j := anfrage(t, h, m, "/api/v2/regeln/"+r.ID+"/kurz", map[string]any{"erwarteter_stand": sp.Stand()}, nil); c != 403 || j["code"] != "privat_gesperrt" {
			t.Errorf("%s ohne geschützte Ansicht: %d %v", m, c, j)
		}
	}
	oeffneTestAnsicht(t, h, testPasswort)
	if c, _ := anfrage(t, h, "POST", "/api/v2/regeln/"+r.ID+"/kurz", map[string]any{"erwarteter_stand": sp.Stand()}, nil); c != 422 {
		t.Fatal("Sperre ohne Minuten geöffnet:", c)
	}
	aendern := map[string]any{"erwarteter_stand": sp.Stand(), "kurz_minuten": 5}
	if c, _ := anfrage(t, h, "PATCH", "/api/v2/regeln/"+r.ID, aendern, nil); c != 403 {
		t.Fatal("Minuten einer erweiterten Sperre ohne Schlüssel erhöht:", c)
	}
	time.Sleep(1100 * time.Millisecond)
	aendern["schluessel"] = schluessel
	if c, j := anfrage(t, h, "PATCH", "/api/v2/regeln/"+r.ID, aendern, nil); c != 200 {
		t.Fatal(c, j)
	}
	_, liste := anfrage(t, h, "GET", "/api/v2/regeln", nil, nil)
	regel := liste["regeln"].([]any)[0].(map[string]any)
	if regel["kurz_minuten"] != float64(5) || regel["kurz_rest_s"] != float64(300) || regel["kurz_bis"] != nil {
		t.Fatal("Liste zeigt Kurz erlauben nicht:", regel)
	}
	c, j := anfrage(t, h, "POST", "/api/v2/regeln/"+r.ID+"/kurz", map[string]any{"erwarteter_stand": sp.Stand()}, nil)
	if c != 200 || j["kurz"].(map[string]any)["bis"] == nil || j["entscheidung"].(map[string]any)["gesperrt"] != false {
		t.Fatal(c, j)
	}
	if sp.Entscheide("www.instagram.com").Gesperrt {
		t.Fatal("nicht geöffnet")
	}
	c, j = anfrage(t, h, "DELETE", "/api/v2/regeln/"+r.ID+"/kurz", map[string]any{"erwarteter_stand": sp.Stand()}, nil)
	if c != 200 || j["kurz"].(map[string]any)["bis"] != nil || !sp.Entscheide("www.instagram.com").Gesperrt {
		t.Fatal(c, j)
	}
	if c, _ := anfrage(t, h, "POST", "/api/v2/regeln/"+r.ID+"/kurz", map[string]any{"erwarteter_stand": 0}, nil); c != 409 {
		t.Fatal("veralteter Stand angenommen:", c)
	}
}

// Ein Fenster über Mitternacht bleibt wie zugesagt offen. Der Teil seit Mitternacht zählt aber
// schon für den neuen Tag: Danach gibt es nur noch den Rest, nicht noch einmal alle Minuten.
func TestKurzErlaubenUeberMitternacht(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	r := kurzRegel(t, sp, "instagram.com", "key", 60)
	abend := time.Date(2026, 12, 28, 23, 50, 0, 0, time.Local)
	mitternacht := time.Date(2026, 12, 29, 0, 0, 0, 0, time.Local)

	st, err := sp.KurzOeffnen(sp.Stand(), r.ID, abend)
	if err != nil || !st.Bis.Equal(abend.Add(time.Hour)) {
		t.Fatal(st, err)
	}
	if kurzGesperrt(sp, "instagram.com", mitternacht.Add(49*time.Minute)) {
		t.Fatal("das zugesagte Fenster endet vor seiner Zeit")
	}
	// Während das Fenster am neuen Tag noch läuft, zeigt der Rest schon den neuen Tag.
	if rest, bis := kurzRest(r, sp.KurzStaende()[r.ID], mitternacht.Add(30*time.Minute)); rest != 600 || !bis.Equal(st.Bis) {
		t.Fatalf("Rest am neuen Tag: %d Sekunden, offen bis %s", rest, bis)
	}
	// Danach bleiben am neuen Tag zehn Minuten, nicht wieder sechzig.
	danach := mitternacht.Add(50*time.Minute + time.Second)
	st, err = sp.KurzOeffnen(sp.Stand(), r.ID, danach)
	if err != nil || !st.Bis.Equal(danach.Add(10*time.Minute)) {
		t.Fatalf("zweites Fenster am neuen Tag: %+v, %v", st, err)
	}
	if _, err := sp.KurzOeffnen(sp.Stand(), r.ID, st.Bis.Add(time.Second)); !errors.Is(err, ErrKurzVerbraucht) {
		t.Fatal("am neuen Tag mehr als die Tagesminuten:", err)
	}
	// Am Tag darauf gibt es wieder alle Minuten.
	if rest, _ := kurzRest(r, sp.KurzStaende()[r.ID], mitternacht.Add(24*time.Hour+time.Minute)); rest != 3600 {
		t.Fatalf("übernächster Tag: %d Sekunden", rest)
	}
}

// Wird ein Fenster über Mitternacht am neuen Tag vorzeitig geschlossen, zählt nur die Zeit
// seit Mitternacht bis zum Schließen.
func TestKurzErlaubenUeberMitternachtGeschlossen(t *testing.T) {
	sp, _ := LadeSpeicher(t.TempDir())
	r := kurzRegel(t, sp, "instagram.com", "normal", 60)
	mitternacht := time.Date(2026, 12, 29, 0, 0, 0, 0, time.Local)
	if _, err := sp.KurzOeffnen(sp.Stand(), r.ID, mitternacht.Add(-10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.KurzSchliessen(sp.Stand(), r.ID, mitternacht.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if rest, _ := kurzRest(r, sp.KurzStaende()[r.ID], mitternacht.Add(6*time.Minute)); rest != 55*60 {
		t.Fatalf("Rest nach dem Schließen: %d Sekunden, erwartet %d", rest, 55*60)
	}
}
