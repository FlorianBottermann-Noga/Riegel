package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHostsV2KopplungPauseUndOffline(t *testing.T) {
	s, _ := LadeSpeicher(t.TempDir())
	neueV2Regel(t, s, "www.example.org", "normal", false)
	neueV2Regel(t, s, "example.net", "key", true)
	if err := s.SetzeRegelPause(time.Now().Add(time.Hour), false); err != nil {
		t.Fatal(err)
	}
	g, token, _ := s.GeraetKoppeln("Hosts-Test", "hosts")
	w := NeuesWeb(s, NeuerDNSFilter(s, []string{"9.9.9.9:53"}), nil)
	server := lokalerTestServer(t, w)
	dir := t.TempDir()
	k := BrowserKonfig{URL: server.URL, ID: g.ID, Token: token, Zentrale: s.OeffentlicherSchluessel()}
	b, _ := json.Marshal(k)
	pfad := filepath.Join(dir, "kopplung.json")
	if err := os.WriteFile(pfad, b, 0o600); err != nil {
		t.Fatal(err)
	}
	o := agentOptionen{kopplung: pfad, daten: dir, hostsDatei: filepath.Join(dir, "hosts"), intervall: time.Minute, einmal: true}
	if err := AgentV2(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	hosts, _ := os.ReadFile(o.hostsDatei)
	if strings.Contains(string(hosts), "www.example.org") || !strings.Contains(string(hosts), "example.net") || strings.Contains(string(hosts), "www.example.net") {
		t.Fatal("pause or exact export mismatch", string(hosts))
	}
	p, err := pruefeHostsPolicy(s.SignierteGeraetePolicy(g.ID), k, 0)
	if err != nil || len(p.hosts(time.Now().Add(2*time.Hour))) != 2 {
		t.Fatal("offline pause expiry not represented", err)
	}
	if w.browserBereit() {
		t.Fatal("hosts status incorrectly enabled URL rules")
	}
	w.browserMu.Lock()
	status := w.browserStaende[g.ID]
	w.browserMu.Unlock()
	if !hatFaehigkeit(status, "domain_tree_partial") || status.Hash == "" {
		t.Fatal("authenticated capability acknowledgement missing")
	}
	server.Close()
	if err := AgentV2(context.Background(), o); err == nil {
		t.Fatal("offline run must report network failure")
	}
	after, _ := os.ReadFile(o.hostsDatei)
	if string(after) != string(hosts) {
		t.Fatal("network failure erased last valid hosts")
	}
}

// Das Protokoll des Agenten nennt einen Fehler, der bleibt, einmal und nicht in jeder Runde;
// die Namensauflösungsregel nur, wenn sich die Namensräume geändert haben.
func TestAgentProtokollNurBeiWechsel(t *testing.T) {
	var m fehlerMelder
	weg := errors.New("Zentrale nicht erreichbar oder HTTPS-Zertifikat nicht vertrauenswürdig.")
	var zeilen []string
	for _, err := range []error{nil, nil, weg, weg, weg, errors.New("Hosts-Datei gesperrt"), weg, nil, nil, weg} {
		if z := m.melde(err); z != "" {
			zeilen = append(zeilen, z)
		}
	}
	soll := []string{weg.Error(), "Hosts-Datei gesperrt", weg.Error(), "Wieder in Ordnung.", weg.Error()}
	if strings.Join(zeilen, "|") != strings.Join(soll, "|") {
		t.Fatalf("Zeilen im Protokoll:\n%q\nerwartet:\n%q", zeilen, soll)
	}

	for _, f := range []struct {
		kennung, angewendet string
		seit                time.Duration
		setzen, melden      bool
	}{
		{"a.example", "\x00", 0, true, true},                      // erster Lauf
		{"a.example", "a.example", 5 * time.Second, false, false}, // unverändert, gerade gesetzt
		{"a.example", "a.example", time.Minute, true, false},      // jede Minute neu, ohne Zeile
		{"a.example\nb.example", "a.example", time.Second, true, true},
		{"", "a.example", time.Second, true, true}, // Regel entfernen
	} {
		if setzen, melden := nrptFaellig(f.kennung, f.angewendet, f.seit); setzen != f.setzen || melden != f.melden {
			t.Errorf("%q nach %q, %s: setzen %v, melden %v", f.kennung, f.angewendet, f.seit, setzen, melden)
		}
	}
}

// protokollMitschnitt fängt das Protokoll für die Dauer eines Tests ab.
type protokollMitschnitt struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (p *protokollMitschnitt) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buf.Write(b)
}

func (p *protokollMitschnitt) text() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buf.String()
}

func (p *protokollMitschnitt) zaehle(teil string) int { return strings.Count(p.text(), teil) }

// Ist die Zentrale länger nicht erreichbar, schreibt der Agent das einmal ins Protokoll und
// einmal, wenn sie wieder da ist. Die Sperren aus dem letzten gültigen Stand bleiben.
func TestHostsAgentMeldetZentraleEinmal(t *testing.T) {
	s, _ := LadeSpeicher(t.TempDir())
	neueV2Regel(t, s, "example.net", "key", true)
	g, token, _ := s.GeraetKoppeln("Hosts-Test", "hosts")
	w := NeuesWeb(s, NeuerDNSFilter(s, nil), nil)
	var aus atomic.Bool
	var abrufe atomic.Int32
	server := httptest.NewUnstartedServer(nil)
	w.localHost = server.Listener.Addr().String()
	zentrale := w.Handler()
	server.Config.Handler = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/agent/policy") {
			abrufe.Add(1)
		}
		if aus.Load() {
			http.Error(rw, "aus", http.StatusServiceUnavailable)
			return
		}
		zentrale.ServeHTTP(rw, r)
	})
	server.Start()
	t.Cleanup(server.Close)
	dir := t.TempDir()
	b, _ := json.Marshal(BrowserKonfig{URL: server.URL, ID: g.ID, Token: token, Zentrale: s.OeffentlicherSchluessel()})
	pfad := filepath.Join(dir, "kopplung.json")
	if err := os.WriteFile(pfad, b, 0o600); err != nil {
		t.Fatal(err)
	}
	mitschnitt := &protokollMitschnitt{}
	vorher := log.Writer()
	log.SetOutput(mitschnitt)
	t.Cleanup(func() { log.SetOutput(vorher) })

	o := agentOptionen{kopplung: pfad, daten: dir, hostsDatei: filepath.Join(dir, "hosts"), intervall: 20 * time.Millisecond, takt: 5 * time.Millisecond}
	ctx, ende := context.WithCancel(context.Background())
	fertig := make(chan error, 1)
	go func() { fertig <- AgentV2(ctx, o) }()
	warte := func(was string, bedingung func() bool) {
		t.Helper()
		for i := 0; i < 1000 && !bedingung(); i++ {
			time.Sleep(5 * time.Millisecond)
		}
		if !bedingung() {
			ende()
			<-fertig
			t.Fatalf("%s; Protokoll:\n%s", was, mitschnitt.text())
		}
	}
	warte("erster Abruf fehlt", func() bool {
		hosts, _ := os.ReadFile(o.hostsDatei)
		return strings.Contains(string(hosts), "example.net")
	})
	aus.Store(true)
	stand := abrufe.Load()
	warte("keine Abrufe bei nicht erreichbarer Zentrale", func() bool { return abrufe.Load() >= stand+5 })
	if n := mitschnitt.zaehle("V2-Hosts-Agent: Zentrale antwortet mit HTTP 503."); n != 1 {
		ende()
		<-fertig
		t.Fatalf("Fehler steht %d-mal im Protokoll:\n%s", n, mitschnitt.text())
	}
	aus.Store(false)
	warte("Rückkehr der Zentrale nicht gemeldet", func() bool { return mitschnitt.zaehle("V2-Hosts-Agent: Wieder in Ordnung.") == 1 })
	stand = abrufe.Load()
	warte("keine Abrufe nach der Rückkehr", func() bool { return abrufe.Load() >= stand+3 })
	ende()
	if err := <-fertig; err != nil {
		t.Fatal(err)
	}
	if n := mitschnitt.zaehle("V2-Hosts-Agent:"); n != 2 {
		t.Fatalf("%d Zeilen des Agenten im Protokoll, erwartet 2:\n%s", n, mitschnitt.text())
	}
	if hosts, _ := os.ReadFile(o.hostsDatei); !strings.Contains(string(hosts), "example.net") {
		t.Fatal("Sperren aus dem letzten gültigen Stand verloren")
	}
}
