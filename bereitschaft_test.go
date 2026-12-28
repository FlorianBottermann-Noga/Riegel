package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func neuerBereitschaftsFilter(t *testing.T) (*Speicher, *DNSFilter) {
	t.Helper()
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := NeuerDNSFilter(sp, nil)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	f.Starte(ctx, "127.0.0.1:0")
	if !f.aktiv.Load() {
		t.Fatalf("DNS-Start: %v", f.fehler.Load())
	}
	return sp, f
}

func TestBereitschaftUDPundTCP(t *testing.T) {
	_, f := neuerBereitschaftsFilter(t)
	if err := f.bereit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.anfragen.Load() != 0 {
		t.Fatal("Healthchecks dürfen keine Nutzungsdaten erzeugen")
	}
}

func TestBereitschaftFehlendesTCP(t *testing.T) {
	// Ein belegter TCP-Port darf nicht als vollständig aktiver Filter gelten.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := NeuerDNSFilter(sp, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.Starte(ctx, ln.Addr().String())
	if f.aktiv.Load() {
		t.Fatal("Filter meldet sich trotz fehlendem TCP als aktiv")
	}
	if err := f.bereit(ctx); err == nil {
		t.Fatal("fehlendes TCP muss die Bereitschaft verhindern")
	}
}

func TestDNSFilterStartetNachFreigabeDesPorts(t *testing.T) {
	// Ein anderer DNS-Server hält den Port; gibt er ihn frei, übernimmt der Filter ohne Neustart.
	halter, adresse := belegeDNSPort(t, "127.0.0.1")
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := NeuerDNSFilter(sp, nil)
	f.wiederholung = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.Starte(ctx, adresse)
	if f.aktiv.Load() {
		t.Fatal("Filter meldet sich trotz belegtem Port als aktiv")
	}
	halter.Close()
	for ende := time.Now().Add(5 * time.Second); !f.aktiv.Load() && time.Now().Before(ende); {
		time.Sleep(10 * time.Millisecond)
	}
	if !f.aktiv.Load() {
		t.Fatalf("Filter startet nach Freigabe nicht: %v", f.fehler.Load())
	}
	if fehler, _ := f.fehler.Load().(string); fehler != "" {
		t.Fatalf("Fehlertext bleibt stehen: %s", fehler)
	}
}

func TestBereitschaftPrueftLaufendenTCPDienst(t *testing.T) {
	_, f := neuerBereitschaftsFilter(t)
	// Ein Socket, der keine DNS-Antwort liefert: das Aktiv-Flag allein reicht nicht.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	f.pruefZiele.Store(&dnsPruefZiele{UDP: f.pruefZiele.Load().UDP, TCP: ln.Addr().String()})
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if err := f.bereit(ctx); err == nil || !strings.Contains(err.Error(), "TCP") {
		t.Fatalf("fehlende TCP-Antwort nicht erkannt: %v", err)
	}
}

func TestBereitschaftErkenntAndereInstanz(t *testing.T) {
	_, f := neuerBereitschaftsFilter(t)
	_, andere := neuerBereitschaftsFilter(t)
	f.pruefZiele.Store(andere.pruefZiele.Load())
	if err := f.bereit(context.Background()); err == nil {
		t.Fatal("Antwort einer anderen Riegel-Instanz akzeptiert")
	}
}

func TestBereitschaftAPI(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := NeuerDNSFilter(sp, nil)
	srv := lokalerTestServer(t, NeuesWeb(sp, f, nil))
	adresse := strings.TrimPrefix(srv.URL, "http://")
	if err := gesundheit([]string{adresse}); err == nil {
		t.Fatal("HTTP läuft, DNS fehlt: Healthcheck darf nicht erfolgreich sein")
	}
	f.Starte(context.Background(), "aus")
	if err := gesundheit([]string{adresse}); err != nil {
		t.Fatalf("bewusst gewählter Webbetrieb ohne DNS: %v", err)
	}
	resp, err := http.Get(srv.URL + "/api/bereit")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("Bereitschaft darf nicht aus einem Cache kommen")
	}
}

func TestGesundheitLehntFalscheAntwortAb(t *testing.T) {
	for _, inhalt := range []string{`{}`, `{"bereit":false}`, `{"bereit":"true"}`, "<html>OK</html>"} {
		t.Run(inhalt, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(inhalt))
			}))
			defer srv.Close()
			if err := gesundheit([]string{strings.TrimPrefix(srv.URL, "http://")}); err == nil {
				t.Fatal("HTTP 200 ohne echte Bereitschaft akzeptiert")
			}
		})
	}
}

func TestLokalePruefAdresse(t *testing.T) {
	for eingabe, erwartet := range map[string]string{
		":53":               "127.0.0.1:53",
		"0.0.0.0:8053":      "127.0.0.1:8053",
		"[::]:53":           "[::1]:53",
		"192.0.2.1:53":      "192.0.2.1:53",
		"[fe80::1%eth0]:53": "[fe80::1%eth0]:53",
	} {
		if got := lokalePruefAdresse(eingabe); got != erwartet {
			t.Errorf("%s: %s, erwartet %s", eingabe, got, erwartet)
		}
	}
}
