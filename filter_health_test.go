package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestFilterHealthNeedsIndependentCurrentEvidence(t *testing.T) {
	s, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := NeuesWeb(s, NeuerDNSFilter(s, nil), nil)
	now := time.Now().UTC()
	if w.filterHealth(now).Angewandt != nil {
		t.Fatal("unconfirmed policy")
	}
	s.lokalerAgent.Store("lokal")
	yes := true
	st := BrowserStatus{Zeit: now, Stand: s.Stand(), Hash: s.SignierteGeraetePolicy("lokal").Hash, DNSProbe: &yes, NRPT: &yes, NRPTZeit: now}
	w.browserStaende = map[string]BrowserStatus{"lokal": st}
	if h := w.filterHealth(now); h.Angewandt == nil || !strings.Contains(h.Browser, "kein") {
		t.Fatal(h)
	}
	if w.filterHealth(now.Add(3*time.Minute)).Angewandt != nil {
		t.Fatal("expired heartbeat")
	}
	st.NRPTZeit = now.Add(-3 * time.Minute)
	w.browserStaende["lokal"] = st
	if w.filterHealth(now).Angewandt != nil {
		t.Fatal("expired Windows policy inspection")
	}
	st.Fehler = "private.example"
	st.Unterwegs = "private.example" // Feld älterer Agenten
	w.browserStaende["lokal"] = st
	body, _ := json.Marshal(w.filterHealth(now))
	if strings.Contains(string(body), "private.example") {
		t.Fatal("raw diagnostic disclosed")
	}
	// Linux und macOS: nur die Hosts-Datei, ohne Namensauflösungsregel und DNS-Probe.
	w.browserStaende["lokal"] = BrowserStatus{Zeit: now, Stand: s.Stand(), Hash: s.SignierteGeraetePolicy("lokal").Hash}
	if h := w.filterHealth(now); h.Angewandt == nil || h.NRPT != "Hosts-Datei" {
		t.Fatal("hosts mode", h)
	}
	w.browserStaende["lokal"] = BrowserStatus{Zeit: now, Stand: s.Stand(), Hash: s.SignierteGeraetePolicy("lokal").Hash, Fehler: "Hosts-Datei konnte nicht aktualisiert werden."}
	if w.filterHealth(now).Angewandt != nil {
		t.Fatal("hosts mode with error")
	}
}

// Der Grund steht so in der Oberfläche: ein Satz in einfacher Sprache je Lage, keiner, wenn
// der Dienst den aktuellen Stand bestätigt hat.
func TestFilterHealthGrundInEinfacherSprache(t *testing.T) {
	s, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := NeuesWeb(s, NeuerDNSFilter(s, nil), nil)
	now := time.Now().UTC()
	const (
		nichtGemeldet   = "Der Riegel-Dienst auf diesem Rechner hat sich noch nicht gemeldet."
		nichtNeu        = "Die neuesten Sperren sind auf diesem Rechner noch nicht bestätigt."
		nichtVollstaend = "Die Sperren sind auf diesem Rechner noch nicht vollständig bestätigt."
	)
	if g := w.filterHealth(now).Grund; g != nichtGemeldet {
		t.Fatalf("ohne Dienst: %q", g)
	}
	s.lokalerAgent.Store("lokal")
	ja, nein := true, false
	aktuell := func() BrowserStatus {
		return BrowserStatus{Zeit: now, Stand: s.Stand(), Hash: s.SignierteGeraetePolicy("lokal").Hash, DNSProbe: &ja, NRPT: &ja, NRPTZeit: now}
	}
	w.browserStaende = map[string]BrowserStatus{"lokal": aktuell()}
	if h := w.filterHealth(now); h.Grund != "" || h.Angewandt == nil {
		t.Fatalf("bestätigt: %+v", h)
	}
	if g := w.filterHealth(now.Add(3 * time.Minute)).Grund; g != nichtGemeldet {
		t.Fatalf("alte Meldung: %q", g)
	}
	neueV2Regel(t, s, "example.org", "normal", true) // neuer Stand, vom Dienst noch nicht bestätigt
	if g := w.filterHealth(now).Grund; g != nichtNeu {
		t.Fatalf("neuer Stand: %q", g)
	}
	st := aktuell()
	st.DNSProbe = &nein
	w.browserStaende["lokal"] = st
	if g := w.filterHealth(now).Grund; g != nichtVollstaend {
		t.Fatalf("Filter antwortet nicht: %q", g)
	}
	st = aktuell()
	st.Fehler = "Hosts-Datei konnte nicht aktualisiert werden."
	w.browserStaende["lokal"] = st
	if g := w.filterHealth(now).Grund; g != nichtVollstaend {
		t.Fatalf("Fehler des Dienstes: %q", g)
	}
}
