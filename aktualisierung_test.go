package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testPaket(t *testing.T, dateien map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for name, inhalt := range dateien {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Size: int64(len(inhalt)), Mode: 0o755}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(inhalt))
	}
	_ = tw.Close()
	_ = gz.Close()
	return b.Bytes()
}

// githubAttrappe beantwortet /<fall> wie die Schnittstelle von GitHub und liefert das Paket.
func githubAttrappe(t *testing.T, tag string, paket []byte, summe string) {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/release" {
			_, _ = rw.Write(paket)
			return
		}
		_ = json.NewEncoder(rw).Encode(map[string]any{"tag_name": tag, "assets": []map[string]any{
			{"name": "Riegel-9.9.9-Raspberry-Pi.tar.gz", "digest": summe, "browser_download_url": srv.URL + "/falsch"},
			{"name": "Riegel-9.9.9-Linux.tar.gz", "digest": summe, "browser_download_url": srv.URL + "/paket"},
		}})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RIEGEL_QUELLE", srv.URL+"/release")
}

func TestReleaseAusAngaben(t *testing.T) {
	const gut = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	angaben := func(tag, name, digest, adresse string) []byte {
		b, _ := json.Marshal(map[string]any{"tag_name": tag, "assets": []map[string]any{{"name": name, "digest": digest, "browser_download_url": adresse}}})
		return b
	}
	adresse := releaseDownload + "v5.6.0/Riegel-5.6.0-Windows.zip"
	r, err := releaseAus(angaben("v5.6.0", "Riegel-5.6.0-Windows.zip", gut, adresse), "windows/amd64", releaseDownload)
	if err != nil || r.Version != "5.6.0" || r.Adresse != adresse || "sha256:"+r.Summe != gut {
		t.Fatal(r, err)
	}
	for name, f := range map[string]struct {
		b      []byte
		system string
	}{
		"anderes System":     {angaben("v5.6.0", "Riegel-5.6.0-Windows.zip", gut, adresse), "linux/amd64"},
		"kein Paket dafür":   {angaben("v5.6.0", "Riegel-5.6.0-Windows.zip", gut, adresse), "darwin/arm64"},
		"ohne Prüfsumme":     {angaben("v5.6.0", "Riegel-5.6.0-Windows.zip", "", adresse), "windows/amd64"},
		"fremde Adresse":     {angaben("v5.6.0", "Riegel-5.6.0-Windows.zip", gut, "https://example.org/Riegel-5.6.0-Windows.zip"), "windows/amd64"},
		"unverschlüsselt":    {angaben("v5.6.0", "Riegel-5.6.0-Windows.zip", gut, strings.Replace(adresse, "https", "http", 1)), "windows/amd64"},
		"seltsame Version":   {angaben("v5.6.0; rm", "Riegel-5.6.0-Windows.zip", gut, adresse), "windows/amd64"},
		"keine Angaben":      {[]byte("{}"), "windows/amd64"},
		"keine JSON-Antwort": {[]byte("<html>"), "windows/amd64"},
	} {
		if r, err := releaseAus(f.b, f.system, releaseDownload); err == nil {
			t.Errorf("%s angenommen: %+v", name, r)
		}
	}
}

func TestReleaseQuelleNurLokalAenderbar(t *testing.T) {
	for _, q := range []string{"", "https://example.org/x", "http://example.org/x", "http://127.0.0.1:80", "http://127.0.0.1.example.org:80/x"} {
		t.Setenv("RIEGEL_QUELLE", q)
		if a, b := quelleUndDownload(); a != releaseQuelle || b != releaseDownload {
			t.Errorf("%q: %s %s", q, a, b)
		}
	}
}

func TestPaketNurInDenOrdner(t *testing.T) {
	for _, name := range []string{"../boese", "/etc/boese", "a/../../boese", `..\boese`, "C:boese"} {
		ziel := filepath.Join(t.TempDir(), "paket")
		if err := entpackeTarGz(testPaket(t, map[string]string{name: "x"}), ziel); err == nil {
			t.Errorf("tar %q angenommen", name)
		}
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		f, _ := z.Create(name)
		_, _ = f.Write([]byte("x"))
		_ = z.Close()
		if err := entpackeZip(b.Bytes(), ziel); err == nil {
			t.Errorf("zip %q angenommen", name)
		}
	}
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeSymlink, Name: "docs", Linkname: "/etc"})
	_ = tw.Close()
	_ = gz.Close()
	if err := entpackeTarGz(b.Bytes(), t.TempDir()); err == nil {
		t.Error("Verknüpfung angenommen")
	}
}

// Vom Klick bis zum Ergebnis: Nur der Agent dieses Rechners bekommt den Auftrag, und zwar einmal.
func TestAktualisierungVomKlickBisZumErgebnis(t *testing.T) {
	sp, w, _ := lokaleSitzungTest(t)
	srv := httptest.NewServer(w.Handler())
	defer srv.Close()
	w.localHost = strings.TrimPrefix(srv.URL, "http://")
	h := w.Handler()
	call := func(method, pfad string, body any, cookies []*http.Cookie) (int, map[string]any) {
		t.Helper()
		r := lokalAnfrage(t, h, method, pfad, body, cookies, map[string]string{"Host": w.localHost})
		var j map[string]any
		_ = json.Unmarshal(r.Body.Bytes(), &j)
		return r.Code, j
	}
	kopplung := filepath.Join(t.TempDir(), kopplungDatei)
	if err := sp.LokaleAgentKopplung(kopplung, srv.URL); err != nil {
		t.Fatal(err)
	}
	k, err := ladeGeraeteKopplung(kopplung, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	fremd, token, err := sp.GeraetKoppeln("Anderer Rechner", "hosts")
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := call("GET", "/api/aktualisierung", nil, nil); c != 401 {
		t.Fatal("ohne Anmeldung:", c)
	}
	sitzung := lokalAnfrage(t, h, "POST", "/api/lokal/sitzung", struct{}{}, nil, map[string]string{"Host": w.localHost}).Result().Cookies()
	if c, _ := call("POST", "/api/aktualisierung/starten", struct{}{}, sitzung); c != 409 {
		t.Fatal("ohne Agent angenommen:", c)
	}

	paket := testPaket(t, map[string]string{"riegel-installieren.sh": "echo", "docs/x.md": "x"})
	summe := sha256.Sum256(paket)
	githubAttrappe(t, "v99.0.0", paket, "sha256:"+hex.EncodeToString(summe[:]))
	a := &aktualisierer{ordner: filepath.Join(t.TempDir(), "Aktualisierung"), system: "linux/amd64", jetzt: time.Now}
	gestartet := 0
	a.starte = func(ordner string) error {
		gestartet++
		for _, n := range []string{"start", "paket/riegel-installieren.sh", "paket/docs/x.md"} {
			if _, err := os.Stat(filepath.Join(ordner, filepath.FromSlash(n))); err != nil {
				t.Error(err)
			}
		}
		return nil
	}
	ctx := context.Background()
	a.runde(ctx, k)
	if c, j := call("GET", "/api/aktualisierung", nil, sitzung); c != 200 || j["moeglich"] != true || j["laeuft"] != false || gestartet != 0 {
		t.Fatal(c, j, gestartet)
	}
	if c, _ := call("POST", "/api/aktualisierung/starten", struct{}{}, sitzung); c != 200 {
		t.Fatal(c)
	}
	if err := browserAnfrage(BrowserKonfig{URL: srv.URL, ID: fremd.ID, Token: token}, "/api/v2/agent/auftrag", nil, &agentAuftrag{}); err == nil {
		t.Fatal("ein anderer Rechner bekommt den Auftrag")
	}
	a.runde(ctx, k)
	a.runde(ctx, k)
	if _, j := call("GET", "/api/aktualisierung", nil, sitzung); gestartet != 1 || j["laeuft"] != true || j["fehler"] != "" {
		t.Fatal(gestartet, j)
	}

	// Der Installer meldet einen Fehler: Der Grund steht in der Oberfläche, das Protokoll bleibt.
	for n, inhalt := range map[string]string{protokollDatei: "Testfehler", ergebnisDatei: "1\r\n"} {
		if err := os.WriteFile(filepath.Join(a.ordner, n), []byte(inhalt), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a.runde(ctx, k)
	if _, j := call("GET", "/api/aktualisierung", nil, sitzung); j["laeuft"] != false || !strings.Contains(j["fehler"].(string), "nicht gelungen") {
		t.Fatal(j)
	}
	if n := ordnerNamen(t, a.ordner); n != protokollDatei {
		t.Fatal("Reste:", n)
	}

	// Noch einmal, diesmal mit Erfolg: alles aufgeräumt, der alte Fehler ist weg.
	call("POST", "/api/aktualisierung/starten", struct{}{}, sitzung)
	a.runde(ctx, k)
	if err := os.WriteFile(filepath.Join(a.ordner, ergebnisDatei), []byte("0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.runde(ctx, k)
	if _, j := call("GET", "/api/aktualisierung", nil, sitzung); gestartet != 2 || j["fehler"] != "" || j["laeuft"] != false {
		t.Fatal(gestartet, j)
	}
	if _, err := os.Stat(a.ordner); !os.IsNotExist(err) {
		t.Fatal("Ordner bleibt liegen", err)
	}
}

func TestAktualisierungStartetNichtsBeiFehlern(t *testing.T) {
	paket := testPaket(t, map[string]string{"riegel-installieren.sh": "echo"})
	h := sha256.Sum256(paket)
	richtig := "sha256:" + hex.EncodeToString(h[:])
	for name, f := range map[string]struct{ tag, summe, text string }{
		"falsche Prüfsumme": {"v99.0.0", "sha256:" + strings.Repeat("0", 64), "Prüfsumme stimmt nicht"},
		"keine Prüfsumme":   {"v99.0.0", "", "keine Prüfsumme"},
		"gleiche Version":   {"v" + version, richtig, "neuesten Stand"},
		"ältere Version":    {"v5.0.0", richtig, "neuesten Stand"},
	} {
		t.Run(name, func(t *testing.T) {
			githubAttrappe(t, f.tag, paket, f.summe)
			a := &aktualisierer{ordner: filepath.Join(t.TempDir(), "Aktualisierung"), system: "linux/amd64", jetzt: time.Now,
				starte: func(string) error { t.Error("Installer gestartet"); return nil }}
			if err := a.aktualisiere(context.Background()); err == nil || !strings.Contains(err.Error(), f.text) {
				t.Fatal(err)
			}
			if _, err := os.Stat(a.ordner); !os.IsNotExist(err) {
				t.Fatal("Reste", err)
			}
		})
	}
}

func TestAktualisierungUnterbrochen(t *testing.T) {
	a := &aktualisierer{ordner: t.TempDir(), jetzt: time.Now}
	if err := os.WriteFile(filepath.Join(a.ordner, "start"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, fertig := a.ergebnis(); fertig {
		t.Fatal("ein laufender Installer gilt als fertig")
	}
	if err := a.aktualisiere(context.Background()); err == nil {
		t.Fatal("zweiter Lauf neben dem ersten")
	}
	a.jetzt = func() time.Time { return time.Now().Add(aktualisierungZeit + time.Minute) }
	if text, fertig := a.ergebnis(); !fertig || !strings.Contains(text, "unterbrochen") {
		t.Fatal(text, fertig)
	}
}

func TestStarterSkripteSindASCII(t *testing.T) {
	for _, s := range []string{starterLinux, starterWindows} {
		for _, r := range s {
			if r > 126 {
				t.Fatalf("Zeichen %q", r)
			}
		}
	}
}
