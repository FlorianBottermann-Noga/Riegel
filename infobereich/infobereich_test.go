package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestOptionen(t *testing.T) {
	o, err := liesOptionen(nil)
	if err != nil || o.web != standardAdresse || o.hintergrund || o.pruefen {
		t.Fatalf("Vorgabe: %+v %v", o, err)
	}
	o, err = liesOptionen([]string{"--hintergrund", "--web", "127.0.0.1:9000"})
	if err != nil || !o.hintergrund || o.web != "127.0.0.1:9000" {
		t.Fatalf("Angaben: %+v %v", o, err)
	}
	for _, falsch := range [][]string{{"--web"}, {"--web", "192.168.0.2:8053"}, {"--web", "beispiel.de:80"}, {"--irgendwas"}} {
		if _, err := liesOptionen(falsch); err == nil {
			t.Errorf("%v sollte abgelehnt werden", falsch)
		}
	}
}

func TestRiegelTitel(t *testing.T) {
	for _, ja := range []string{"Riegel", "Übersicht · Riegel", "Datenschutz · Einstellungen · Riegel"} {
		if !istRiegelTitel(ja) {
			t.Errorf("%q nicht erkannt", ja)
		}
	}
	for _, nein := range []string{"", "Riegel – Microsoft Edge", "Übersicht · Riegel - Persönlich - Microsoft Edge", "Riegelbau"} {
		if istRiegelTitel(nein) {
			t.Errorf("%q fälschlich erkannt", nein)
		}
	}
}

// Die eingebetteten Symbole müssen für jede Skalierung von 100 bis 400 % ein eigenes Bild haben.
func TestSymboleVollstaendig(t *testing.T) {
	for _, datei := range []string{"riegel-hell.ico", "riegel-dunkel.ico", "riegel-warnung-hell.ico", "riegel-warnung-dunkel.ico"} {
		ico, err := os.ReadFile(datei)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range []int{16, 20, 24, 28, 32, 36, 40, 48, 56, 64} {
			bild, err := waehleBild(ico, g)
			if err != nil {
				t.Fatalf("%s %d: %v", datei, g, err)
			}
			if !bytes.HasPrefix(bild, []byte("\x89PNG\r\n\x1a\n")) {
				t.Fatalf("%s %d: kein PNG", datei, g)
			}
			if b := int(binary.BigEndian.Uint32(bild[16:])); b != g {
				t.Errorf("%s: für %d px gewählt: %d px", datei, g, b)
			}
		}
	}
	if _, err := os.Stat("riegel.ico"); err != nil {
		t.Fatal("riegel.ico für den Startmenü-Eintrag fehlt")
	}
}

func TestWaehleBild(t *testing.T) {
	ico := func(breiten ...int) []byte {
		var b bytes.Buffer
		binary.Write(&b, binary.LittleEndian, [3]uint16{0, 1, uint16(len(breiten))})
		beginn := 6 + 16*len(breiten)
		for i, w := range breiten {
			e := make([]byte, 16)
			e[0] = byte(w % 256)
			binary.LittleEndian.PutUint32(e[8:], 1)
			binary.LittleEndian.PutUint32(e[12:], uint32(beginn+i))
			b.Write(e)
		}
		for _, w := range breiten {
			b.WriteByte(byte(w % 256))
		}
		return b.Bytes()
	}
	d := ico(32, 16, 256, 48)
	for groesse, erwartet := range map[int]byte{1: 16, 16: 16, 17: 32, 33: 48, 100: 0, 300: 0} {
		bild, err := waehleBild(d, groesse)
		if err != nil || len(bild) != 1 || bild[0] != erwartet {
			t.Errorf("%d px: %v %v", groesse, bild, err)
		}
	}
	weit, innen := ico(16), ico(16)
	binary.LittleEndian.PutUint32(weit[6+12:], 0xFFFF) // Bild hinter dem Dateiende
	binary.LittleEndian.PutUint32(innen[6+12:], 2)     // Bild im Verzeichnis
	for _, kaputt := range [][]byte{nil, []byte("PNG"), ico(16)[:20], weit, innen} {
		if _, err := waehleBild(kaputt, 16); err == nil {
			t.Errorf("kaputte Datei angenommen: %x", kaputt)
		}
	}
}

// Ein Hinweis erscheint erst nach zwei Abfragen, die Mitteilung kommt einmal je neuem Hinweis,
// und „Riegel antwortet nicht“ erst nach drei Minuten Stille.
func TestWaechter(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC)
	w := neuerWaechter(t0)
	zert := hinweis{Art: "zertifikat", Text: "Das Zertifikat läuft in 9 Tagen ab.", Ziel: "geraete/zugang"}
	duck := hinweis{Art: "duckdns", Text: "DuckDNS klappt nicht."}
	schritt := func(minuten int, liste []hinweis, err error) (anzeige, string) {
		return w.abfrage(t0.Add(time.Duration(minuten)*time.Minute), liste, err)
	}
	if a, m := schritt(0, nil, nil); a.warnung || a.tip != "Riegel" || m != "" {
		t.Fatalf("Ohne Hinweise: %+v %q", a, m)
	}
	if a, m := schritt(1, []hinweis{zert}, nil); a.warnung || m != "" {
		t.Fatalf("Einmal gemeldet: %+v %q", a, m)
	}
	a, m := schritt(2, []hinweis{zert}, nil)
	if !a.warnung || m != zert.Text || a.ziel != zert.Ziel || a.tip != "Riegel: "+zert.Text {
		t.Fatalf("Zweimal gemeldet: %+v %q", a, m)
	}
	if a, m := schritt(3, []hinweis{zert}, nil); !a.warnung || m != "" {
		t.Fatalf("Keine zweite Mitteilung: %+v %q", a, m)
	}
	schritt(4, []hinweis{zert, duck}, nil)
	if a, m := schritt(5, []hinweis{zert, duck}, nil); m != duck.Text || !strings.HasPrefix(a.tip, "Riegel: 2 Hinweise.") {
		t.Fatalf("Neuer zweiter Hinweis: %+v %q", a, m)
	}
	if a, m := schritt(6, nil, nil); a.warnung || a.tip != "Riegel" || m != "" {
		t.Fatalf("Erledigt: %+v %q", a, m)
	}
	// Kurz nicht erreichbar: nichts ändert sich. Nach drei Minuten Stille: Warnung.
	nichtDa := errors.New("verbindung abgelehnt")
	if a, m := schritt(7, nil, nichtDa); a.warnung || m != "" {
		t.Fatalf("Kurze Lücke: %+v %q", a, m)
	}
	if a, _ := schritt(8, nil, nichtDa); a.warnung {
		t.Fatalf("Nach zwei Minuten Stille: %+v", a)
	}
	a, m = schritt(9, nil, nichtDa)
	if !a.warnung || !strings.Contains(m, "antwortet nicht") {
		t.Fatalf("Nach drei Minuten Stille: %+v %q", a, m)
	}
	if a, m := schritt(10, nil, nil); a.warnung || m != "" {
		t.Fatalf("Wieder erreichbar: %+v %q", a, m)
	}
	// Ein Hinweis, der wiederkommt, meldet sich erneut.
	schritt(11, []hinweis{zert}, nil)
	if _, m := schritt(12, []hinweis{zert}, nil); m != zert.Text {
		t.Fatalf("Wiederkehrender Hinweis: %q", m)
	}
	// Direkt nach dem Start ist der Webfilter oft noch nicht bereit.
	w = neuerWaechter(t0)
	if a, _ := w.abfrage(t0.Add(2*time.Minute), nil, nichtDa); a.warnung {
		t.Fatal("Warnung kurz nach dem Start")
	}
}

func TestKuerzeTip(t *testing.T) {
	lang := "Riegel: " + strings.Repeat("Zertifikat für deine Geräte läuft bald ab 😀 ", 4)
	k := kuerzeTip(lang)
	if n := len(utf16.Encode([]rune(k))); n > tipLaenge || !strings.HasSuffix(k, "…") {
		t.Fatalf("%d Zeichen: %q", n, k)
	}
	if kuerzeTip("Riegel") != "Riegel" {
		t.Fatal("Kurzer Text verändert")
	}
}

func TestHoleHinweise(t *testing.T) {
	antwort, status := `{"hinweise":[{"art":"zertifikat","text":"Läuft ab.","ziel":"geraete/zugang"}]}`, 200
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/hinweise" || r.Method != http.MethodGet {
			http.NotFound(rw, r)
			return
		}
		rw.WriteHeader(status)
		_, _ = io.WriteString(rw, antwort)
	}))
	web := strings.TrimPrefix(srv.URL, "http://")
	l, err := holeHinweise(web)
	if err != nil || len(l) != 1 || l[0].Art != "zertifikat" || l[0].Ziel != "geraete/zugang" {
		t.Fatalf("%v %v", l, err)
	}
	// Ältere Version ohne Hinweise oder fremde Antwort: erreichbar, aber ohne Hinweis.
	for _, c := range []struct {
		status  int
		antwort string
	}{{404, "404 page not found"}, {200, "kein JSON"}, {200, `{"anders":1}`}, {503, `{"fehler":"x"}`}} {
		status, antwort = c.status, c.antwort
		if l, err := holeHinweise(web); err != nil || len(l) != 0 {
			t.Fatalf("%d %q: %v %v", c.status, c.antwort, l, err)
		}
	}
	srv.Close()
	if _, err := holeHinweise(web); err == nil {
		t.Fatal("Geschlossener Port gilt als erreichbar")
	}
}
