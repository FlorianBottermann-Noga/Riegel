package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnschlussEingaben(t *testing.T) {
	for _, gut := range []string{"meinname.duckdns.org", " MeinName.DuckDNS.org. "} {
		if e, err := pruefeEndpunkt(gut); err != nil || e != "meinname.duckdns.org" {
			t.Errorf("%q: %q %v", gut, e, err)
		}
	}
	for _, schlecht := range []string{"", "localhost", "192.168.178.20", "93.184.216.34", "heim.example.org", "a.b.duckdns.org", "a b.duckdns.org", "-x.duckdns.org"} {
		if _, err := pruefeEndpunkt(schlecht); err == nil {
			t.Errorf("%q angenommen", schlecht)
		}
	}
	if duckdnsName("meinname.duckdns.org") != "meinname" || duckdnsName("a.b.duckdns.org") != "" || duckdnsName("example.org") != "" {
		t.Fatal("DuckDNS-Name falsch erkannt")
	}
}

func TestDuckDNSAktualisierung(t *testing.T) {
	var abfrage string
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		abfrage = r.URL.RawQuery
		if r.URL.Query().Get("token") == "00000000-0000-0000-0000-000000000001" {
			_, _ = rw.Write([]byte("OK"))
			return
		}
		_, _ = rw.Write([]byte("KO"))
	}))
	defer srv.Close()
	if err := duckdnsAktualisieren(context.Background(), srv.URL+"/update", "meinname", "00000000-0000-0000-0000-000000000001"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(abfrage, "domains=meinname") || !strings.Contains(abfrage, "ip=") {
		t.Fatalf("Abfrage: %s", abfrage)
	}
	if duckdnsAktualisieren(context.Background(), srv.URL+"/update", "meinname", "00000000-0000-0000-0000-000000000002") == nil {
		t.Fatal("abgelehnte Aktualisierung als Erfolg gewertet")
	}
}

// Eine Installation mit WireGuard-Tunnel behält Name und Token; die Tunneldaten samt
// privatem Serverschlüssel verschwinden beim nächsten Speichern aus sainfra.json.
func TestAnschlussUebernimmtWireGuardEinstellung(t *testing.T) {
	dir := t.TempDir()
	alt := `{"version":2,"regeln_v2":[],"eintraege":"","stand":1,"einstellungen":{},
	"unterwegs":{"aktiv":true,"endpunkt":"meinname.duckdns.org","port":51820,"netz":"10.77.0.0/24",
	"server_privat":"GEHEIM-SERVER","server_oeffentlich":"OEFFENTLICH","duckdns_token":"00000000-0000-0000-0000-000000000001",
	"geraete":[{"id":"g1","name":"iPhone","adresse":"10.77.0.2","privat":"GEHEIM-GERAET","oeffentlich":"X"}]}}`
	if err := os.WriteFile(filepath.Join(dir, "sainfra.json"), []byte(alt), 0o600); err != nil {
		t.Fatal(err)
	}
	sp, err := LadeSpeicher(dir)
	if err != nil {
		t.Fatal(err)
	}
	if a := sp.Anschluss(); a.Endpunkt != "meinname.duckdns.org" || a.DuckDNSToken != "00000000-0000-0000-0000-000000000001" {
		t.Fatalf("Anschluss nicht übernommen: %+v", a)
	}
	if _, err := sp.AendereAnschluss(func(*AnschlussEinstellung) error { return nil }); err != nil {
		t.Fatal(err)
	}
	roh, err := os.ReadFile(filepath.Join(dir, "sainfra.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(roh), "GEHEIM") || strings.Contains(string(roh), "51820") {
		t.Fatalf("Tunneldaten nach dem Speichern noch vorhanden: %s", roh)
	}
	var z struct {
		Unterwegs map[string]any `json:"unterwegs"`
	}
	if err := json.Unmarshal(roh, &z); err != nil || z.Unterwegs["endpunkt"] != "meinname.duckdns.org" {
		t.Fatalf("Anschluss nicht gespeichert: %v %v", z.Unterwegs, err)
	}
}

func TestAnschlussAPI(t *testing.T) {
	altDuck := duckdnsURL
	duckdnsURL = "http://127.0.0.1:1/update" // kein Aufruf des echten Dienstes
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	glasLeeren()
	f := NeuerDNSFilter(sp, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := NeuesWeb(sp, f, &Konfig{sp: sp, f: f})
	w.localHost = "127.0.0.1:8053"
	w.anschluss = NeuerAnschluss(ctx, sp)
	w.doh = NeuerDoH(ctx, sp, f)
	duckdnsURL = altDuck
	h := w.Handler()
	lokal := map[string]string{"Host": "127.0.0.1:8053"}

	if c, _ := anfrage(t, h, "GET", "/api/anschluss", nil, lokal); c != 401 {
		t.Fatalf("ohne Anmeldung: %d", c)
	}
	legeKontoAn(t, h)
	for _, kaputt := range []map[string]any{
		{"endpunkt": "192.168.178.20"},
		{"endpunkt": ""},
		{"endpunkt": "meinname.duckdns.org", "duckdns_token": "falsch"},
		{"endpunkt": "meinname.duckdns.org", "aktiv": true}, // WireGuard-Schalter gibt es nicht mehr
	} {
		if c, _ := anfrage(t, h, "POST", "/api/anschluss", kaputt, lokal); c < 400 {
			t.Errorf("%v angenommen: %d", kaputt, c)
		}
	}
	c, j := anfrage(t, h, "POST", "/api/anschluss", map[string]any{"endpunkt": "MeinName.duckdns.org", "duckdns_token": "00000000-0000-0000-0000-00000000000A"}, lokal)
	if c != 200 || j["endpunkt"] != "meinname.duckdns.org" {
		t.Fatalf("Speichern: %d %v", c, j)
	}
	if duck := j["duckdns"].(map[string]any); duck["token_gesetzt"] != true || duck["name"] != "meinname" {
		t.Fatalf("DuckDNS: %v", duck)
	}
	if sp.Anschluss().DuckDNSToken != "00000000-0000-0000-0000-00000000000a" {
		t.Fatalf("Token: %q", sp.Anschluss().DuckDNSToken)
	}
	// Ohne Token-Feld bleibt der Token; ein gespeicherter Token wird nie wieder ausgeliefert.
	if c, j := anfrage(t, h, "POST", "/api/anschluss", map[string]any{"endpunkt": "meinname.duckdns.org"}, lokal); c != 200 || strings.Contains(strings.ToLower(jsonText(j)), "00000000-0000") {
		t.Fatalf("Name ändern: %d %v", c, j)
	}
	if sp.Anschluss().DuckDNSToken == "" {
		t.Fatal("Token ohne Angabe gelöscht")
	}
	if c, j := anfrage(t, h, "GET", "/api/anschluss", nil, lokal); c != 200 || strings.Contains(strings.ToLower(jsonText(j)), "00000000-0000") {
		t.Fatalf("GET: %d %v", c, j)
	}
	if c, _ := anfrage(t, h, "POST", "/api/anschluss", map[string]any{"endpunkt": "meinname.duckdns.org", "duckdns_token": ""}, lokal); c != 200 || sp.Anschluss().DuckDNSToken != "" {
		t.Fatalf("Token entfernen: %d", c)
	}
	for _, alt := range []string{"/api/unterwegs", "/api/v2/agent/unterwegs"} {
		if c, _ := anfrage(t, h, "GET", alt, nil, lokal); c < 400 {
			t.Errorf("%s noch erreichbar: %d", alt, c)
		}
	}
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
