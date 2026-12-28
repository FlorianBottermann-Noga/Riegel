package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestSchluessel(t *testing.T) {
	format := regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{5}(-[0-9A-HJKMNP-TV-Z]{5}){4}$`)
	gesehen := map[string]bool{}
	for i := 0; i < 200; i++ {
		k, err := NeuerSchluessel()
		if err != nil || !format.MatchString(k) {
			t.Fatalf("ungültiger Schlüssel %q (%v)", k, err)
		}
		if gesehen[k] {
			t.Fatal("doppelter Schlüssel")
		}
		gesehen[k] = true
	}
	k, _ := NeuerSchluessel()
	h, err := HashSchluessel(k)
	if err != nil || !strings.HasPrefix(h, "$argon2id$v=19$") || strings.Contains(h, k) {
		t.Fatalf("Hash: %q %v", h, err)
	}
	for _, eingabe := range []string{k, strings.ToLower(k), strings.ReplaceAll(k, "-", ""), " " + strings.ReplaceAll(k, "-", " ") + " "} {
		if ok, err := PruefeSchluessel(eingabe, h); !ok || err != nil {
			t.Errorf("Schlüssel %q sollte passen (%v)", eingabe, err)
		}
	}
	anders, _ := NeuerSchluessel()
	if ok, _ := PruefeSchluessel(anders, h); ok {
		t.Error("fremder Schlüssel darf nicht passen")
	}
	if NormalisiereSchluessel("o0-il1") != "00111" {
		t.Error("Verwechslungskorrektur fehlt")
	}
	if GleicherSchluessel("", "") {
		t.Error("leere Schlüssel dürfen nicht gleich sein")
	}
}

func TestSperrliste(t *testing.T) {
	l := NeueSperrliste([]string{"tiktok.com", "youtubei.googleapis.com"})
	for name, soll := range map[string]bool{
		"tiktok.com": true, "TIKTOK.COM.": true, "m.tiktok.com": true, "a.b.tiktok.com": true,
		"nottiktok.com": false, "tiktok.com.evil.org": false, "com": false,
		"youtubei.googleapis.com": true, "googleapis.com": false, "maps.googleapis.com": false,
	} {
		if l.Enthaelt(name) != soll {
			t.Errorf("Enthaelt(%q) = %v, erwartet %v", name, !soll, soll)
		}
	}
}

func TestMischeHosts(t *testing.T) {
	alt := "127.0.0.1 localhost\n::1 localhost\n"
	neu := MischeHosts(alt, []string{"tiktok.com"})
	if !strings.HasPrefix(neu, alt) || !strings.Contains(neu, "0.0.0.0 tiktok.com\n") || !strings.Contains(neu, ":: tiktok.com\n") || strings.Contains(neu, "www.tiktok.com") {
		t.Fatalf("unerwartet:\n%s", neu)
	}
	if MischeHosts(neu, []string{"tiktok.com"}) != neu {
		t.Error("nicht idempotent")
	}
	zwei := MischeHosts(neu, []string{"a.de", "b.de"})
	if strings.Contains(zwei, "tiktok") || strings.Count(zwei, "# >>> SlowAutomatics Infrastructure") != 1 {
		t.Errorf("Abschnitt nicht ersetzt:\n%s", zwei)
	}
	if MischeHosts(zwei, nil) != alt {
		t.Errorf("leere Liste sollte Abschnitt entfernen:\n%q", MischeHosts(zwei, nil))
	}
	kaputt := "127.0.0.1 localhost\n# >>> Riegel\n0.0.0.0 alt.de\n10.0.0.5 nas\n"
	if k := MischeHosts(kaputt, nil); k != "127.0.0.1 localhost\n10.0.0.5 nas\n" {
		t.Errorf("fehlende Endmarke: nur die eigenen Zeilen dürfen gehen:\n%s", k)
	}
	// Abschnitt einer früheren Riegel-Version wird vollständig ersetzt.
	altbestand := "127.0.0.1 localhost\n# >>> Riegel – automatisch verwaltet\n0.0.0.0 alt.de\n# <<< Riegel\n10.0.0.5 nas\n"
	if k := MischeHosts(altbestand, []string{"neu.de"}); strings.Contains(k, "alt.de") || strings.Contains(k, "Riegel") || !strings.Contains(k, "10.0.0.5 nas") || !strings.Contains(k, "0.0.0.0 neu.de") {
		t.Errorf("Altabschnitt nicht ersetzt:\n%s", k)
	}
	crlf := "127.0.0.1 localhost\r\n"
	if c := MischeHosts(crlf, []string{"x.de"}); strings.Count(c, "\r\n") != strings.Count(c, "\n") {
		t.Error("CRLF nicht beibehalten")
	}
}

// Fehlt die Endmarke, verwirft Riegel die Anfangsmarke und die direkt folgenden eigenen Zeilen.
// Sonst blieben die Websites des alten Abschnitts für immer gesperrt. Fremde Zeilen davor
// und danach bleiben, auch solche, die wie eigene aussehen, aber nicht direkt folgen.
func TestMischeHostsOhneEndmarke(t *testing.T) {
	davor := "127.0.0.1 localhost\n0.0.0.0 fremd-davor.example\n"
	danach := "10.0.0.5 nas\n0.0.0.0 fremd-danach.example\n:: auch-fremd.example\n"
	eigene := "0.0.0.0 alt.example\n:: alt.example\n0.0.0.0 www.alt.example\n:: www.alt.example\n"
	kaputt := davor + markeAnfang + "\n" + eigene + danach
	if k := MischeHosts(kaputt, nil); k != davor+danach {
		t.Fatalf("ohne Endmarke, nichts zu sperren:\n%s", k)
	}
	neu := MischeHosts(kaputt, []string{"neu.example"})
	if neu != davor+danach+"\n"+markeAnfang+"\n0.0.0.0 neu.example\n:: neu.example\n"+markeEnde+"\n" {
		t.Fatalf("ohne Endmarke, neuer Abschnitt:\n%s", neu)
	}
	if MischeHosts(neu, []string{"neu.example"}) != neu {
		t.Fatal("nicht idempotent")
	}
	// Eine Leerzeile oder ein Kommentar beendet den Abschnitt ohne Endmarke.
	for _, trenner := range []string{"\n", "# eigener Kommentar\n"} {
		mit := davor + markeAnfang + "\n" + eigene + trenner + "0.0.0.0 bleibt.example\n"
		if k := MischeHosts(mit, nil); strings.Contains(k, "alt.example") || !strings.Contains(k, "0.0.0.0 bleibt.example\n") || !strings.HasPrefix(k, davor) {
			t.Fatalf("Trenner %q:\n%s", trenner, k)
		}
	}
	// Ein Abschnitt ohne Endmarke vor einem vollständigen: Was dazwischen fremd ist, bleibt.
	doppelt := davor + markeAnfang + "\n0.0.0.0 alt.example\n10.0.0.5 nas\n" + markeAnfang + "\n0.0.0.0 zwei.example\n" + markeEnde + "\n192.168.1.9 drucker\n"
	if k := MischeHosts(doppelt, nil); k != davor+"10.0.0.5 nas\n192.168.1.9 drucker\n" {
		t.Fatalf("zwei Abschnitte, der erste ohne Endmarke:\n%s", k)
	}
	// Die abgeschnittene Datei: Anfangsmarke und eigene Zeilen bis zum Ende.
	crlf := strings.ReplaceAll(davor, "\n", "\r\n")
	if k := MischeHosts(crlf+markeAnfang+"\r\n0.0.0.0 alt.example\r\n:: alt.example", nil); k != crlf {
		t.Fatalf("abgeschnitten:\n%q", k)
	}
}

// --- Web-API ---

func neueTestumgebung(t *testing.T) (*Speicher, http.Handler) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	glasLeeren()
	return sp, NeuesWeb(sp, NeuerDNSFilter(sp, nil), nil).Handler()
}

// setzeTestEinstellungen legt gespeicherte Einstellungen ab, wie sie eine Übernahme mitbringt.
func setzeTestEinstellungen(sp *Speicher, e Einstellungen) {
	sp.mu.Lock()
	sp.z.Einstellungen = e
	sp.mu.Unlock()
}

// lokalerTestServer startet die Verwaltung auf einem freien Loopback-Port.
func lokalerTestServer(t *testing.T, w *Web) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	w.localHost = srv.Listener.Addr().String()
	srv.Config.Handler = w.Handler()
	srv.Start()
	t.Cleanup(srv.Close)
	return srv
}

// Ein kleiner „Test-Browser“: Cookies aus Antworten werden bei weiteren Anfragen mitgeschickt.
var (
	glasMu      sync.Mutex
	glas        = map[string]string{}
	glasAnsicht string
)

func glasLeeren() {
	glasMu.Lock()
	glas = map[string]string{}
	glasAnsicht = ""
	glasMu.Unlock()
}

func keks(name string) string {
	glasMu.Lock()
	defer glasMu.Unlock()
	return name + "=" + glas[name]
}

func anfrage(t *testing.T, h http.Handler, methode, pfad string, daten any, kopf map[string]string) (int, map[string]any) {
	t.Helper()
	var body *strings.Reader
	if daten != nil {
		b, _ := json.Marshal(daten)
		body = strings.NewReader(string(b))
	} else {
		body = strings.NewReader("")
	}
	r := httptest.NewRequest(methode, pfad, body)
	r.Host = "127.0.0.1:8053"
	r.RemoteAddr = "127.0.0.1:12345"
	if methode != http.MethodGet {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-SAInfra", "1")
	}
	if _, eigene := kopf["Cookie"]; !eigene {
		glasMu.Lock()
		for n, v := range glas {
			r.AddCookie(&http.Cookie{Name: n, Value: v})
		}
		glasMu.Unlock()
	}
	glasMu.Lock()
	if glasAnsicht != "" {
		r.Header.Set(filterAnsichtHeader, glasAnsicht)
	}
	glasMu.Unlock()
	for k, v := range kopf {
		if v == "" {
			r.Header.Del(k)
		} else {
			r.Header.Set(k, v)
		}
	}
	if k, ok := kopf["Host"]; ok {
		r.Host = k
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	glasMu.Lock()
	for _, c := range w.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(glas, c.Name)
		} else {
			glas[c.Name] = c.Value
		}
	}
	glasMu.Unlock()
	return w.Code, out
}

const testPasswort = "ein-gutes-passwort"

// legeKontoAn geht den Weg der Oberfläche beim ersten Öffnen auf diesem Rechner: lokale Sitzung,
// dann das Adminpasswort festlegen.
func legeKontoAn(t *testing.T, h http.Handler) {
	t.Helper()
	if c, j := anfrage(t, h, "POST", "/api/lokal/sitzung", map[string]any{}, nil); c != 200 || j["passwort_festgelegt"] != false {
		t.Fatalf("Lokale Sitzung: %d %v", c, j)
	}
	if c, j := anfrage(t, h, "POST", "/api/konto/passwort", map[string]string{"neu": testPasswort}, nil); c != 200 {
		t.Fatalf("Passwort festlegen: %d %v", c, j)
	}
	oeffneTestAnsicht(t, h, testPasswort)
}

func oeffneTestAnsicht(t *testing.T, h http.Handler, passwort string) string {
	t.Helper()
	c, j := anfrage(t, h, "POST", "/api/filteransicht/oeffnen", map[string]string{"passwort": passwort}, nil)
	if c != 200 {
		t.Fatalf("Ansicht öffnen: %d %v", c, j)
	}
	token, _ := j["token"].(string)
	glasMu.Lock()
	glasAnsicht = token
	glasMu.Unlock()
	return token
}

// einrichten: Konto anlegen und Schlüssel bestätigen; liefert den Schlüssel.
func einrichten(t *testing.T, h http.Handler) string {
	t.Helper()
	legeKontoAn(t, h)
	_, j := anfrage(t, h, "GET", "/api/einrichtung", nil, nil)
	k, _ := j["schluessel"].(string)
	if c, _ := anfrage(t, h, "POST", "/api/einrichtung", map[string]string{"schluessel": k}, nil); c != 200 {
		t.Fatalf("Einrichtung: %d", c)
	}
	return k
}

// sperreUeberAPI legt wie die Oberfläche eine Sperre für eine ganze Website an: Ziel prüfen,
// dann speichern.
func sperreUeberAPI(t *testing.T, h http.Handler, wert, schutz string) (int, map[string]any) {
	t.Helper()
	ziel := map[string]any{"ziel_typ": "domain", "wert": wert, "subdomains": true}
	c, p := anfrage(t, h, "POST", "/api/v2/ziele/pruefen", ziel, nil)
	if c != 200 {
		return c, p
	}
	ziel["erwarteter_stand"], ziel["vorschau_hash"] = p["stand"], p["vorschau_hash"]
	ziel["schutz"], ziel["bestaetigt"] = schutz, schutz == "key"
	return anfrage(t, h, "POST", "/api/v2/regeln", ziel, nil)
}

// entsperreUeberAPI löscht eine Sperre; eine erweiterte braucht den Einrichtungsschlüssel.
func entsperreUeberAPI(t *testing.T, h http.Handler, sp *Speicher, id, schluessel string) int {
	t.Helper()
	c, _ := anfrage(t, h, "DELETE", "/api/v2/regeln/"+id, map[string]any{"erwarteter_stand": sp.Stand(), "schluessel": schluessel}, nil)
	return c
}

// /api/status nennt das Betriebssystem der Zentrale. Angaben, die niemand liest (Zahl der
// Sperren, das anfragende Gerät, Prüfadresse und Prüfname), stehen nicht mehr darin.
func TestStatusFelder(t *testing.T) {
	_, h := neueTestumgebung(t)
	einrichten(t, h)
	c, j := anfrage(t, h, "GET", "/api/status", nil, nil)
	if c != 200 || j["system"] != runtime.GOOS {
		t.Fatalf("Status: %d %v", c, j)
	}
	dnsTeil, _ := j["dns"].(map[string]any)
	for _, feld := range []string{"eingerichtet", "filter_health", "version", "build", "kennung", "hinweise", "pause"} {
		if _, da := j[feld]; !da {
			t.Errorf("Feld %q fehlt", feld)
		}
	}
	for _, feld := range []string{"aktiv", "fehler", "anfragen", "gesperrt"} {
		if _, da := dnsTeil[feld]; !da {
			t.Errorf("Feld dns.%s fehlt", feld)
		}
	}
	for _, feld := range []string{"eintraege", "geraet"} {
		if _, da := j[feld]; da {
			t.Errorf("Feld %q noch da", feld)
		}
	}
	for _, feld := range []string{"adresse", "pruefung"} {
		if _, da := dnsTeil[feld]; da {
			t.Errorf("Feld dns.%s noch da", feld)
		}
	}
}

// Die Oberfläche lädt nur von Riegel selbst: keine fremde Quelle, kein WebAssembly. Bilder aus
// data:-Adressen bleiben erlaubt, so zeigt die Geräteseite den QR-Code.
func TestOberflaecheLaedtNurVonRiegel(t *testing.T) {
	_, h := neueTestumgebung(t)
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Host, r.RemoteAddr = "127.0.0.1:8053", "127.0.0.1:12345"
	h.ServeHTTP(rec, r)
	csp := rec.Header().Get("Content-Security-Policy")
	if rec.Code != http.StatusOK {
		t.Fatalf("Startseite: %d", rec.Code)
	}
	for _, teil := range []string{"default-src 'self'", "img-src 'self' data:;", "script-src 'self';", "style-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, teil) {
			t.Errorf("%q fehlt in %q", teil, csp)
		}
	}
	for _, teil := range []string{"http:", "https:", "wasm", "unsafe", "*"} {
		if strings.Contains(csp, teil) {
			t.Errorf("%q steht in %q", teil, csp)
		}
	}
}

func TestAblauf(t *testing.T) {
	sp, h := neueTestumgebung(t)

	if c, j := anfrage(t, h, "GET", "/api/start", nil, nil); c != 200 || j["konto"] != false || j["angemeldet"] != false {
		t.Fatalf("Start: %d %v", c, j)
	}
	if c, _ := anfrage(t, h, "GET", "/api/status", nil, nil); c != http.StatusUnauthorized {
		t.Fatalf("ohne Anmeldung darf nichts erreichbar sein: %d", c)
	}
	legeKontoAn(t, h)
	if c, j := anfrage(t, h, "GET", "/api/status", nil, nil); c != 200 || j["eingerichtet"] != false {
		t.Fatalf("Status: %d %v", c, j)
	}
	if c, _ := sperreUeberAPI(t, h, "tiktok.com", "key"); c != http.StatusPreconditionRequired {
		t.Fatalf("Sperren vor Einrichtung sollte scheitern: %d", c)
	}
	_, j := anfrage(t, h, "GET", "/api/einrichtung", nil, nil)
	schluessel := j["schluessel"].(string)
	if _, j2 := anfrage(t, h, "GET", "/api/einrichtung", nil, nil); j2["schluessel"] != schluessel {
		t.Fatal("bis zur Bestätigung muss derselbe Schlüssel angezeigt werden")
	}
	// Ein anderer Browser (angemeldet, aber ohne Einrichtungs-Cookie) bekommt ihn nicht zu sehen
	nurSitzung := map[string]string{"Cookie": keks(sitzungsCookie)}
	if c, j3 := anfrage(t, h, "GET", "/api/einrichtung", nil, nurSitzung); c != http.StatusConflict || j3["schluessel"] != nil {
		t.Fatalf("fremder Browser: %d %v", c, j3)
	}
	if c, _ := anfrage(t, h, "POST", "/api/einrichtung", map[string]string{"schluessel": schluessel}, nurSitzung); c != http.StatusConflict {
		t.Fatalf("Abschluss ohne Cookie: %d", c)
	}
	anderer, _ := NeuerSchluessel()
	if c, _ := anfrage(t, h, "POST", "/api/einrichtung", map[string]string{"schluessel": anderer}, nil); c != 400 {
		t.Fatalf("falsche Bestätigung: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/einrichtung", map[string]string{"schluessel": strings.ToLower(schluessel)}, nil); c != 200 {
		t.Fatalf("Einrichtung: %d", c)
	}
	if c, _ := anfrage(t, h, "GET", "/api/einrichtung", nil, nil); c != http.StatusConflict {
		t.Fatalf("Schlüssel darf nach Einrichtung nicht mehr abrufbar sein: %d", c)
	}

	// Erweitert sperren geht ohne Schlüssel.
	c, e := sperreUeberAPI(t, h, "example.org", "key")
	regel, _ := e["regel"].(map[string]any)
	if c != 200 || regel["wert"] != "example.org" || regel["schutz"] != "key" {
		t.Fatalf("Sperren: %d %v", c, e)
	}
	id := regel["id"].(string)
	if c, e := sperreUeberAPI(t, h, "tiktok.com", "key"); c != 200 {
		t.Fatalf("zweite Sperre: %d %v", c, e)
	}
	if !sp.Entscheide("v16.tiktok.com").Gesperrt || !sp.Entscheide("www.example.org").Gesperrt {
		t.Fatal("Sperrliste unvollständig")
	}

	// Entsperren nur mit Schlüssel
	if c := entsperreUeberAPI(t, h, sp, id, ""); c != 403 || !sp.Entscheide("example.org").Gesperrt {
		t.Fatalf("ohne Schlüssel: %d", c)
	}
	time.Sleep(1100 * time.Millisecond)
	if c := entsperreUeberAPI(t, h, sp, id, anderer); c != 403 {
		t.Fatalf("falscher Schlüssel: %d", c)
	}
	if c := entsperreUeberAPI(t, h, sp, id, schluessel); c != http.StatusTooManyRequests {
		t.Fatalf("direkt nach Fehlversuch muss gebremst werden: %d", c)
	}
	time.Sleep(2100 * time.Millisecond) // zweiter Fehlversuch: zwei Sekunden Bremse
	if c := entsperreUeberAPI(t, h, sp, id, schluessel); c != 200 {
		t.Fatalf("Entsperren: %d", c)
	}
	if sp.Entscheide("example.org").Gesperrt {
		t.Fatal("example.org sollte frei sein")
	}

	// Neuer Einrichtungsschlüssel ohne den bisherigen: gilt erst nach dem Abtippen,
	// ein schon gezeigter erscheint nie wieder, danach 30 Tage Pause.
	if c, j := anfrage(t, h, "GET", "/api/schluessel", nil, nil); c != 200 || j["moeglich"] != true {
		t.Fatalf("Stand vor dem ersten neuen Schlüssel: %d %v", c, j)
	}
	_, w1 := anfrage(t, h, "POST", "/api/schluessel/neu", map[string]string{}, nil)
	erster, _ := w1["schluessel"].(string)
	_, w2 := anfrage(t, h, "POST", "/api/schluessel/neu", map[string]string{}, nil)
	neu, _ := w2["schluessel"].(string)
	if erster == "" || neu == "" || erster == neu || neu == schluessel {
		t.Fatalf("Neuer Schlüssel: %v %v", w1, w2)
	}
	if c, _ := anfrage(t, h, "POST", "/api/schluessel/bestaetigen", map[string]string{"schluessel": erster}, nil); c != 400 {
		t.Fatalf("ein ersetzter Schlüssel darf nicht gelten: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/schluessel/bestaetigen", map[string]string{"schluessel": strings.ToLower(strings.ReplaceAll(neu, "-", ""))}, nil); c != 200 {
		t.Fatalf("Bestätigen: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/schluessel/bestaetigen", map[string]string{"schluessel": neu}, nil); c != 400 {
		t.Fatalf("zweites Bestätigen: %d", c)
	}
	c, j = anfrage(t, h, "GET", "/api/schluessel", nil, nil)
	ab, _ := time.Parse(time.RFC3339, fmt.Sprint(j["ab"]))
	if c != 200 || j["moeglich"] != false || ab.Sub(time.Now()) < 29*24*time.Hour || ab.Sub(time.Now()) > 30*24*time.Hour {
		t.Fatalf("Countdown nach dem neuen Schlüssel: %d %v", c, j)
	}
	if c, j := anfrage(t, h, "POST", "/api/schluessel/neu", map[string]string{}, nil); c != http.StatusConflict || !strings.Contains(fmt.Sprint(j["fehler"]), "erst wieder ab") {
		t.Fatalf("zweiter neuer Schlüssel innerhalb von 30 Tagen: %d %v", c, j)
	}
	zweite := sp.Eintraege()[0].ID
	time.Sleep(1100 * time.Millisecond)
	if c := entsperreUeberAPI(t, h, sp, zweite, schluessel); c != 403 {
		t.Fatalf("der bisherige Schlüssel darf nicht mehr gelten: %d", c)
	}
	time.Sleep(1100 * time.Millisecond)
	if c := entsperreUeberAPI(t, h, sp, zweite, neu); c != 200 {
		t.Fatalf("neuer Einrichtungsschlüssel: %d", c)
	}

	// Neu laden: Zustand bleibt erhalten
	sp2, err := LadeSpeicher(filepath.Dir(sp.pfad))
	if err != nil {
		t.Fatalf("Neu laden: %v", err)
	}
	if !sp2.Eingerichtet() || len(sp2.Eintraege()) != 0 || !sp2.NaechsterSchluessel().Equal(sp.NaechsterSchluessel()) {
		t.Fatalf("Neu laden: %v %v %d", err, sp2.Eingerichtet(), len(sp2.Eintraege()))
	}
}

func TestSchluesselFrist(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	alt, _ := HashSchluessel("AAAAA-AAAAA-AAAAA-AAAAA-AAAAA")
	if err := sp.SetzeHash(alt); err != nil {
		t.Fatal(err)
	}
	if !sp.NaechsterSchluessel().IsZero() {
		t.Fatal("vor dem ersten neuen Schlüssel gibt es keine Frist")
	}
	jetzt := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	if err := sp.ErneuereSchluessel("hash-1", jetzt); err != nil {
		t.Fatal(err)
	}
	if sp.MasterHash() != "hash-1" || sp.z.SchluesselHash != "hash-1" || sp.z.MasterHerkunft != "erneuert" {
		t.Fatalf("neuer Schlüssel nicht übernommen: %+v", sp.z.MasterHerkunft)
	}
	if err := sp.ErneuereSchluessel("hash-2", jetzt.Add(schluesselFrist-time.Minute)); !errors.Is(err, ErrSchluesselFrist) {
		t.Fatalf("vor Ablauf der 30 Tage: %v", err)
	}
	if sp.MasterHash() != "hash-1" {
		t.Fatal("Frist: der Schlüssel darf sich nicht ändern")
	}
	if !sp.NaechsterSchluessel().Equal(jetzt.Add(schluesselFrist)) {
		t.Fatalf("Countdown: %v", sp.NaechsterSchluessel())
	}
	if err := sp.ErneuereSchluessel("hash-2", jetzt.Add(schluesselFrist)); err != nil || sp.MasterHash() != "hash-2" {
		t.Fatalf("nach 30 Tagen: %v", err)
	}
}

func TestSchutz(t *testing.T) {
	_, h := neueTestumgebung(t)
	if c, _ := anfrage(t, h, "POST", "/api/lokal/sitzung", map[string]string{}, map[string]string{"X-SAInfra": ""}); c != 403 {
		t.Errorf("ohne X-SAInfra: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/lokal/sitzung", map[string]string{}, map[string]string{"Content-Type": "text/plain"}); c != 403 {
		t.Errorf("ohne JSON: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/lokal/sitzung", map[string]string{}, map[string]string{"Origin": "https://boese.example"}); c != 403 {
		t.Errorf("fremder Origin: %d", c)
	}
	if c, _ := anfrage(t, h, "GET", "/api/start", nil, map[string]string{"Host": "boese.example.com"}); c != 403 {
		t.Errorf("DNS-Rebinding: %d", c)
	}
	for _, host := range []string{"127.0.0.1:8053", "localhost:8053"} {
		if c, _ := anfrage(t, h, "GET", "/api/start", nil, map[string]string{"Host": host}); c != 200 {
			t.Errorf("Host %s sollte erlaubt sein: %d", host, c)
		}
	}
	// Die Verwaltung ist nur auf diesem Rechner erreichbar, nicht über Namen im Heimnetz.
	for _, host := range []string{"sainfra:8053", "pi.fritz.box", "[fd00::5]:8053", "sainfra.home.arpa", "127.0.0.1:8054"} {
		if c, _ := anfrage(t, h, "GET", "/api/start", nil, map[string]string{"Host": host}); c != 403 {
			t.Errorf("Host %s sollte abgelehnt werden: %d", host, c)
		}
	}
}

// --- DNS ---

// DNS needs the same numeric port for UDP and TCP. Windows reserves different
// ephemeral ranges per protocol; a UDP-only free-port probe is insufficient.
func belegeDNSPort(t *testing.T, host string) (net.PacketConn, string) {
	t.Helper()
	for attempt := 0; attempt < 64; attempt++ {
		port := "0"
		if attempt >= 8 {
			// A Windows runner can reserve a whole ephemeral range for TCP.
			// Probe independent user ports as well, always binding both protocols.
			port = strconv.Itoa(16000 + rand.IntN(30000))
		}
		udp, err := net.ListenPacket("udp", net.JoinHostPort(host, port))
		if err != nil {
			if port == "0" {
				t.Fatal(err)
			}
			continue
		}
		address := udp.LocalAddr().String()
		tcp, err := net.Listen("tcp", address)
		if err == nil {
			tcp.Close()
			return udp, address
		}
		udp.Close()
	}
	t.Fatal("Kein gleichzeitig verfügbarer UDP-/TCP-Testport")
	return nil, ""
}
func freierPort(t *testing.T) string {
	l, address := belegeDNSPort(t, "127.0.0.1")
	defer l.Close()
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func TestDNSFilter(t *testing.T) {
	// Falscher Upstream: beantwortet alles mit 203.0.113.7
	upPort := freierPort(t)
	up := &dns.Server{Addr: "127.0.0.1:" + upPort, Net: "udp", Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		if r.Question[0].Qtype == dns.TypeA {
			rr, _ := dns.NewRR(r.Question[0].Name + " 300 IN A 203.0.113.7")
			m.Answer = append(m.Answer, rr)
		}
		_ = w.WriteMsg(m)
	})}
	go up.ListenAndServe()
	defer up.Shutdown()

	sp, _ := LadeSpeicher(t.TempDir())
	neueV2Regel(t, sp, "example.org", "key", true)
	neueV2Regel(t, sp, "cdninstagram.com", "key", true)
	f := NeuerDNSFilter(sp, []string{"127.0.0.1:" + upPort})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	adr := "127.0.0.1:" + freierPort(t)
	f.Starte(ctx, adr)
	if !f.aktiv.Load() {
		t.Fatalf("Filter nicht aktiv: %v", f.fehler.Load())
	}
	time.Sleep(100 * time.Millisecond)

	frage := func(name string, typ uint16, netz string) *dns.Msg {
		m := new(dns.Msg)
		m.SetQuestion(dns.Fqdn(name), typ)
		a, _, err := (&dns.Client{Net: netz, Timeout: 2 * time.Second}).Exchange(m, adr)
		if err != nil {
			t.Fatalf("%s %s: %v", name, netz, err)
		}
		return a
	}
	ip := func(a *dns.Msg) string {
		if len(a.Answer) == 0 {
			return ""
		}
		switch rr := a.Answer[0].(type) {
		case *dns.A:
			return rr.A.String()
		case *dns.AAAA:
			return rr.AAAA.String()
		}
		return "?"
	}
	for _, netz := range []string{"udp", "tcp"} {
		if got := ip(frage("www.example.org", dns.TypeA, netz)); got != "0.0.0.0" {
			t.Errorf("%s gesperrt A: %q", netz, got)
		}
		if got := ip(frage("scontent.cdninstagram.com", dns.TypeAAAA, netz)); got != "::" {
			t.Errorf("%s gesperrt AAAA: %q", netz, got)
		}
		if got := ip(frage("wikipedia.org", dns.TypeA, netz)); got != "203.0.113.7" && netz == "udp" {
			t.Errorf("%s erlaubt: %q", netz, got)
		}
	}
	if a := frage("example.org", dns.TypeHTTPS, "udp"); len(a.Answer) != 0 || a.Rcode != dns.RcodeSuccess {
		t.Errorf("HTTPS-Record sollte leer sein: %v", a)
	}
	// Signalnamen (Firefox-DoH, iCloud Privat-Relay) bekommen eine negative Antwort, damit Geräte sofort umschalten.
	for _, name := range []string{"use-application-dns.net", "mask.icloud.com", "mask-h2.icloud.com", "mask-api.icloud.com"} {
		if a := frage(name, dns.TypeA, "udp"); a.Rcode != dns.RcodeNameError || len(a.Answer) != 0 {
			t.Errorf("Umgehungsschutz %s: Rcode %d, %v", name, a.Rcode, a.Answer)
		}
	}
	if f.gesperrt.Load() < 5 {
		t.Errorf("Zähler: %d", f.gesperrt.Load())
	}
}

func TestBremseParallel(t *testing.T) {
	_, h := neueTestumgebung(t)
	einrichten(t, h)
	falsch, _ := NeuerSchluessel()
	codes := make(chan int, 20)
	for i := 0; i < 20; i++ {
		go func() {
			c, _ := anfrage(t, h, "POST", "/api/pause", map[string]string{"dauer": "15m", "schluessel": falsch}, nil)
			codes <- c
		}()
	}
	geprueft := 0
	for i := 0; i < 20; i++ {
		if <-codes != http.StatusTooManyRequests {
			geprueft++
		}
	}
	if geprueft != 1 {
		t.Fatalf("%d parallele Prüfungen statt 1", geprueft)
	}
}

func TestMuster(t *testing.T) {
	l := NeueSperrliste([]string{"instagram*.fbcdn.net", "p16-tiktok*.ibyteimg.com", "ae*.alicdn.com", "x.com"})
	for name, soll := range map[string]bool{
		"instagram.fmuc2-1.fna.fbcdn.net":       true,
		"instagram-shv-01-fra3.fbcdn.net":       true,
		"scontent.xx.fbcdn.net":                 false,
		"static.xx.fbcdn.net":                   false,
		"p16-tiktok-va.ibyteimg.com":            true,
		"p16-capcut-va.ibyteimg.com":            false,
		"ae01.alicdn.com":                       true,
		"g.alicdn.com":                          false,
		"api.x.com":                             true,
		"sub.instagram.fmuc2-1.fna.fbcdn.net.x": false,
		"a.instagram.fmuc2-1.fna.fbcdn.net":     true,
	} {
		if l.Enthaelt(name) != soll {
			t.Errorf("Enthaelt(%q) = %v, erwartet %v", name, !soll, soll)
		}
	}
}

func TestCNAMEUndPruefung(t *testing.T) {
	upPort := freierPort(t)
	up := &dns.Server{Addr: "127.0.0.1:" + upPort, Net: "udp", Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		if r.Question[0].Name == "bilder.beispiel.de." {
			c, _ := dns.NewRR("bilder.beispiel.de. 300 IN CNAME img.kwcdn.com.")
			a, _ := dns.NewRR("img.kwcdn.com. 300 IN A 203.0.113.9")
			m.Answer = append(m.Answer, c, a)
		}
		_ = w.WriteMsg(m)
	})}
	go up.ListenAndServe()
	defer up.Shutdown()

	sp, _ := LadeSpeicher(t.TempDir())
	neueV2Regel(t, sp, "kwcdn.com", "key", true)
	f := NeuerDNSFilter(sp, []string{"127.0.0.1:" + upPort})
	f.SetzePruefAdresse("192.168.178.20")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	adr := "127.0.0.1:" + freierPort(t)
	f.Starte(ctx, adr)
	time.Sleep(100 * time.Millisecond)
	frage := func(name string, typ uint16) *dns.Msg {
		m := new(dns.Msg)
		m.SetQuestion(dns.Fqdn(name), typ)
		a, _, err := (&dns.Client{Timeout: 2 * time.Second}).Exchange(m, adr)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := frage("bilder.beispiel.de", dns.TypeA)
	if len(a.Answer) != 1 || a.Answer[0].(*dns.A).A.String() != "0.0.0.0" {
		t.Errorf("CNAME auf gesperrtes CDN nicht gesperrt: %v", a.Answer)
	}
	p := frage(pruefName, dns.TypeA)
	if len(p.Answer) != 1 || p.Answer[0].(*dns.A).A.String() != "192.168.178.20" {
		t.Errorf("Prüfname: %v", p.Answer)
	}
	if p6 := frage(pruefName, dns.TypeAAAA); len(p6.Answer) != 0 {
		t.Errorf("Prüfname AAAA sollte leer sein: %v", p6.Answer)
	}
}

func TestKontoUndAnmeldung(t *testing.T) {
	sp, h := neueTestumgebung(t)
	if c, _ := anfrage(t, h, "GET", "/api/v2/regeln", nil, nil); c != http.StatusUnauthorized {
		t.Fatalf("Sperrliste ohne Anmeldung: %d", c)
	}
	einrichten(t, h)
	if c, p := anfrage(t, h, "GET", "/api/v2/regeln", nil, nil); c != 200 || p["regeln"] == nil {
		t.Fatalf("Sperrliste angemeldet: %d %v", c, p)
	}
	if c, _ := anfrage(t, h, "POST", "/api/konto/passwort", map[string]string{"alt": testPasswort, "neu": "kurz"}, nil); c != 400 {
		t.Fatalf("zu kurzes Passwort: %d", c)
	}
	// Die alten Wege mit Benutzername gibt es nicht mehr.
	for _, pfad := range []string{"/api/anmelden", "/api/abmelden", "/api/konto/anlegen"} {
		if c, j := anfrage(t, h, "POST", pfad, map[string]string{"benutzer": "Zweiter", "passwort": testPasswort}, nil); c == 200 {
			t.Fatalf("%s noch erreichbar: %v", pfad, j)
		}
	}
	// Sperren und mit dem Passwort allein entsperren, mit Bremse
	if c, _ := anfrage(t, h, "POST", "/api/app/sperren", map[string]string{}, nil); c != 200 {
		t.Fatalf("Sperren: %d", c)
	}
	if c, _ := anfrage(t, h, "GET", "/api/v2/regeln", nil, nil); c == 200 {
		t.Fatal("Sperrliste nach dem Sperren der App erreichbar")
	}
	if c, _ := anfrage(t, h, "POST", "/api/app/entsperren", map[string]any{"benutzer": "jemand", "passwort": testPasswort}, nil); c != http.StatusUnprocessableEntity {
		t.Fatalf("Benutzername wird nicht mehr angenommen: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/app/entsperren", map[string]any{"passwort": "falsch-falsch"}, nil); c != 401 {
		t.Fatalf("falsches Passwort: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/app/entsperren", map[string]any{"passwort": testPasswort}, nil); c != http.StatusTooManyRequests {
		t.Fatalf("Bremse: %d", c)
	}
	time.Sleep(1100 * time.Millisecond)
	if c, _ := anfrage(t, h, "POST", "/api/app/entsperren", map[string]any{"passwort": testPasswort}, nil); c != 200 {
		t.Fatalf("Entsperren: %d", c)
	}
	if c, j := anfrage(t, h, "GET", "/api/start", nil, nil); c != 200 || j["angemeldet"] != true {
		t.Fatalf("Start angemeldet: %v", j)
	} else if _, da := j["benutzer"]; da {
		t.Fatalf("Start nennt noch einen Benutzernamen: %v", j)
	}
	// Passwort ändern
	if c, _ := anfrage(t, h, "POST", "/api/konto/passwort", map[string]string{"alt": testPasswort, "neu": "noch-besseres-passwort"}, nil); c != 200 {
		t.Fatalf("Passwort ändern: %d", c)
	}
	// Nach dem Wechsel gilt nur noch das neue Passwort.
	if c, _ := anfrage(t, h, "GET", "/api/konto", nil, nil); c == 200 {
		t.Fatal("Alte Freigabe gilt nach dem Passwortwechsel weiter")
	}
	if c, _ := anfrage(t, h, "POST", "/api/app/entsperren", map[string]any{"passwort": "noch-besseres-passwort"}, nil); c != 200 {
		t.Fatalf("Entsperren mit neuem Passwort: %d", c)
	}
	if c, _ := anfrage(t, h, "GET", "/api/konto", nil, nil); c != 200 {
		t.Fatalf("nach Passwortwechsel angemeldet: %d", c)
	}
	// Sitzungen liegen nur als Hash in der Datei
	roh, _ := os.ReadFile(sp.pfad)
	if strings.Contains(string(roh), strings.TrimPrefix(keks(sitzungsCookie), sitzungsCookie+"=")) {
		t.Fatal("Sitzungsschlüssel im Klartext gespeichert")
	}
	oeffneTestAnsicht(t, h, "noch-besseres-passwort")
	// Muster über die Oberfläche
	for _, muster := range []string{"instagram*.fbcdn.net", "*tiktok*"} {
		if c, e := anfrage(t, h, "POST", "/api/v2/ziele/pruefen", map[string]any{"ziel_typ": "domain", "wert": muster, "subdomains": true}, nil); c != http.StatusUnprocessableEntity {
			t.Fatalf("Neue Muster müssen abgewiesen werden (%s): %d %v", muster, c, e)
		}
	}
}

func TestBestehendeInstallation(t *testing.T) {
	sp, h := neueTestumgebung(t)
	k, _ := NeuerSchluessel()
	hash, _ := HashSchluessel(k)
	_ = sp.SetzeHash(hash) // Schlüssel vorhanden, aber noch kein Konto
	legeKontoAn(t, h)
	if passt, _ := PruefeSchluessel(k, sp.MasterHash()); !sp.Eingerichtet() || !passt {
		t.Fatal("Schlüssel der bestehenden Installation verloren")
	}
}

// Eine neue Pause ersetzt die laufende. Eine normale Pause kürzt dabei eine längere Pause der
// erweiterten Sperren auf ihr eigenes Ende; sonst liefe diese unsichtbar weiter, nachdem die
// Oberfläche das Ende der Pause meldet. Verlängern kann sie nur der Einrichtungsschlüssel.
func TestPauseNormalErsetztErweiterte(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	glasLeeren()
	f := NeuerDNSFilter(sp, nil)
	h := NeuesWeb(sp, f, nil).Handler()
	k := einrichten(t, h)
	neueV2Regel(t, sp, "erweitert.example.org", "key", true)
	neueV2Regel(t, sp, "normal.example.org", "normal", true)
	gesperrt := func(name string, in time.Duration) bool {
		return sp.policy.Load().entscheide(name, false, time.Now().Add(in), false).Gesperrt
	}
	pause := func() map[string]any {
		_, j := anfrage(t, h, "GET", "/api/status", nil, nil)
		return j["pause"].(map[string]any)
	}

	if c, _ := anfrage(t, h, "POST", "/api/pause", map[string]string{"dauer": "4h", "schluessel": k}, nil); c != 200 {
		t.Fatalf("erweiterte Pause: %d", c)
	}
	if gesperrt("erweitert.example.org", 3*time.Hour) || gesperrt("normal.example.org", 3*time.Hour) {
		t.Fatal("erweiterte Pause wirkt nicht")
	}
	// Normale Pause für 15 Minuten: Danach gelten alle Sperren wieder, auch die erweiterten.
	if c, _ := anfrage(t, h, "POST", "/api/pause", map[string]string{"dauer": "15m", "umfang": "normal"}, nil); c != 200 {
		t.Fatalf("normale Pause: %d", c)
	}
	if gesperrt("erweitert.example.org", 10*time.Minute) || gesperrt("normal.example.org", 10*time.Minute) {
		t.Fatal("die laufende Pause der erweiterten Sperren endet sofort statt mit der neuen Pause")
	}
	if !gesperrt("erweitert.example.org", 16*time.Minute) || !gesperrt("normal.example.org", 16*time.Minute) {
		t.Fatal("nach dem gemeldeten Ende der Pause sind Sperren noch aus")
	}
	if p := pause(); p["aktiv"] != true || p["erweitert"] != true {
		t.Fatalf("Status: %v", p)
	}
	neu, err := LadeSpeicher(sp.Ordner())
	if err != nil || !neu.policy.Load().entscheide("erweitert.example.org", false, time.Now().Add(16*time.Minute), false).Gesperrt {
		t.Fatal("nach einem Neustart ist die erweiterte Sperre länger aus als gemeldet", err)
	}
	// Eine längere normale Pause verlängert die der erweiterten Sperren nicht.
	if c, _ := anfrage(t, h, "POST", "/api/pause", map[string]string{"dauer": "4h", "umfang": "normal"}, nil); c != 200 {
		t.Fatalf("längere normale Pause: %d", c)
	}
	if gesperrt("normal.example.org", 3*time.Hour) || !gesperrt("erweitert.example.org", 16*time.Minute) || gesperrt("erweitert.example.org", 10*time.Minute) {
		t.Fatal("normale Pause hat die erweiterte verlängert oder vorzeitig beendet")
	}
	// Ohne laufende erweiterte Pause berührt eine normale Pause die erweiterten Sperren nicht.
	if c, _ := anfrage(t, h, "POST", "/api/pause/beenden", map[string]string{}, nil); c != 200 {
		t.Fatal("Pause beenden")
	}
	if c, _ := anfrage(t, h, "POST", "/api/pause", map[string]string{"dauer": "1h", "umfang": "normal"}, nil); c != 200 {
		t.Fatal("normale Pause")
	}
	if !gesperrt("erweitert.example.org", time.Minute) || gesperrt("normal.example.org", time.Minute) {
		t.Fatal("normale Pause ohne erweiterte")
	}
	if p := pause(); p["aktiv"] != true || p["erweitert"] != false {
		t.Fatalf("Status: %v", p)
	}
}

func TestPause(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	glasLeeren()
	f := NeuerDNSFilter(sp, nil)
	h := NeuesWeb(sp, f, nil).Handler()
	k := einrichten(t, h)
	neueV2Regel(t, sp, "example.org", "key", true)
	if c, _ := anfrage(t, h, "POST", "/api/pause", map[string]string{"dauer": "15m", "schluessel": "falsch"}, nil); c != 403 {
		t.Fatalf("Pause ohne richtigen Schlüssel: %d", c)
	}
	time.Sleep(1100 * time.Millisecond)
	if c, _ := anfrage(t, h, "POST", "/api/pause", map[string]string{"dauer": "15m", "schluessel": k}, nil); c != 200 {
		t.Fatalf("Pause: %d", c)
	}
	if f.Gesperrt("www.example.org") || !f.Gesperrt("use-application-dns.net") {
		t.Fatal("in der Pause: Sperren aus, Umgehungsschutz an")
	}
	if c, j := anfrage(t, h, "GET", "/api/status", nil, nil); c != 200 || j["pause"].(map[string]any)["aktiv"] != true {
		t.Fatalf("Status in Pause: %v", j)
	}
	if !sp.PauseBis().After(time.Now().Add(14 * time.Minute)) {
		t.Fatal("Pause nicht gespeichert")
	}
	// Wieder einschalten geht auch ohne geöffnete Sperrliste.
	ohneAnsicht := map[string]string{filterAnsichtHeader: ""}
	if c, _ := anfrage(t, h, "POST", "/api/pause/beenden", map[string]string{}, ohneAnsicht); c != 200 || !f.Gesperrt("www.example.org") {
		t.Fatal("Pause beenden")
	}
	// Normale Sperren pausiert, wer die Liste geöffnet hat oder das Passwort angibt.
	if c, _ := anfrage(t, h, "POST", "/api/pause", map[string]string{"dauer": "15m", "umfang": "normal"}, ohneAnsicht); c != 403 || !f.Gesperrt("www.example.org") {
		t.Fatalf("Pause ohne Liste und Passwort: %d", c)
	}
	time.Sleep(1100 * time.Millisecond)
	if c, _ := anfrage(t, h, "POST", "/api/pause", map[string]string{"dauer": "15m", "umfang": "normal", "passwort": "falsch-falsch-falsch"}, ohneAnsicht); c != 403 || !f.Gesperrt("www.example.org") {
		t.Fatalf("Pause mit falschem Passwort: %d", c)
	}
	time.Sleep(2100 * time.Millisecond) // zweiter Fehlversuch: zwei Sekunden Bremse
	if c, _ := anfrage(t, h, "POST", "/api/pause", map[string]string{"dauer": "15m", "umfang": "normal", "passwort": testPasswort}, ohneAnsicht); c != 200 {
		t.Fatalf("Pause mit Passwort: %d", c)
	}
	if _, j := anfrage(t, h, "GET", "/api/status", nil, nil); j["pause"].(map[string]any)["aktiv"] != true || j["pause"].(map[string]any)["erweitert"] != false {
		t.Fatalf("Status in normaler Pause: %v", j["pause"])
	}
	if c, _ := anfrage(t, h, "POST", "/api/pause/beenden", map[string]string{}, nil); c != 200 {
		t.Fatal("Pause beenden")
	}
	if c, _ := anfrage(t, h, "POST", "/api/pause", map[string]string{"dauer": "15m", "umfang": "normal"}, nil); c != 200 {
		t.Fatalf("Pause mit geöffneter Liste: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/pause/beenden", map[string]string{}, nil); c != 200 {
		t.Fatal("Pause beenden")
	}
	ort := time.FixedZone("x", 3600)
	if bis, _ := pauseEnde("morgen", time.Date(2026, 10, 2, 22, 0, 0, 0, ort)); bis != time.Date(2026, 10, 3, 6, 0, 0, 0, ort) {
		t.Errorf("bis morgen (abends): %v", bis)
	}
	if bis, _ := pauseEnde("morgen", time.Date(2026, 10, 3, 2, 0, 0, 0, ort)); bis != time.Date(2026, 10, 3, 6, 0, 0, 0, ort) {
		t.Errorf("bis morgen (nachts): %v", bis)
	}
	if _, ok := pauseEnde("immer", time.Now()); ok {
		t.Error("unbegrenzte Pause darf es nicht geben")
	}
}

func TestLokaleNamen(t *testing.T) {
	for name, soll := range map[string]bool{
		"fritz.box": true, "nas.fritz.box": true, "drucker.lan": true, "x.home.arpa": true,
		"20.178.168.192.in-addr.arpa": true, "5.0.0.10.in-addr.arpa": true, "1.0.20.172.in-addr.arpa": true,
		"1.0.40.172.in-addr.arpa": false, "8.8.8.8.in-addr.arpa": false, "fritz.box.example.com": false,
		"example.org": false, "1.0.0.0.0.0.0.0.0.0.0.0.0.0.d.f.ip6.arpa": true,
	} {
		if istLokal(name) != soll {
			t.Errorf("istLokal(%q) = %v, erwartet %v", name, !soll, soll)
		}
	}
}

func TestRouterWeiterleitungUndEinstellungen(t *testing.T) {
	// Falscher „Router“: kennt fritz.box
	rPort := freierPort(t)
	router := &dns.Server{Addr: "127.0.0.1:" + rPort, Net: "udp", Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		if r.Question[0].Name == "fritz.box." {
			rr, _ := dns.NewRR("fritz.box. 10 IN A 192.168.178.1")
			m.Answer = append(m.Answer, rr)
		}
		_ = w.WriteMsg(m)
	})}
	go router.ListenAndServe()
	defer router.Shutdown()

	sp, _ := LadeSpeicher(t.TempDir())
	f := NeuerDNSFilter(sp, []string{"127.0.0.1:1"})
	k := NeueKonfig(sp, f, Grundwerte{Upstream: []string{"9.9.9.9:53"}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	adr := "127.0.0.1:" + freierPort(t)
	f.Starte(ctx, adr)
	time.Sleep(100 * time.Millisecond)
	frage := func(name string) *dns.Msg {
		m := new(dns.Msg)
		m.SetQuestion(dns.Fqdn(name), dns.TypeA)
		a, _, err := (&dns.Client{Timeout: 3 * time.Second}).Exchange(m, adr)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	// Ohne Router: lokale Namen bleiben lokal (NXDOMAIN), gehen nicht nach draußen
	if a := frage("fritz.box"); a.Rcode != dns.RcodeNameError {
		t.Errorf("ohne Router: %v", a)
	}
	// Mit Router: fritz.box wird dorthin weitergeleitet
	f.routerPort = rPort
	f.SetzeRouter("127.0.0.1")
	if a := frage("fritz.box"); len(a.Answer) != 1 || a.Answer[0].(*dns.A).A.String() != "192.168.178.1" {
		t.Errorf("Weiterleitung an Router: %v", a)
	}

	// Gespeicherte Einstellungen (etwa aus einer Übernahme) gelten weiter für den Anbieter.
	setzeTestEinstellungen(sp, Einstellungen{Anbieter: "cloudflare", Router: "192.168.178.1", Adresse: "192.168.178.20"})
	k.Anwenden()
	w := k.Wirksam()
	if w.Anbieter != "cloudflare" || f.Upstreams()[0] != "1.1.1.1:53" || f.Router() != "" {
		t.Errorf("Anwenden: %+v / %v %s", w, f.Upstreams(), f.Router())
	}
}

func TestSchleifenschutz(t *testing.T) {
	// Webfilter starten
	sp, _ := LadeSpeicher(t.TempDir())
	f := NeuerDNSFilter(sp, []string{"127.0.0.1:1"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	adr := "127.0.0.1:" + freierPort(t)
	f.Starte(ctx, adr)
	// „Speedport“: schickt jede Anfrage an den Webfilter zurück (der Webfilter ist sein Upstream)
	rPort := freierPort(t)
	router := &dns.Server{Addr: "127.0.0.1:" + rPort, Net: "udp", Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		a, _, err := (&dns.Client{Timeout: 3 * time.Second}).Exchange(r, adr)
		if err != nil {
			m := new(dns.Msg)
			m.SetRcode(r, dns.RcodeServerFailure)
			_ = w.WriteMsg(m)
			return
		}
		_ = w.WriteMsg(a)
	})}
	go router.ListenAndServe()
	defer router.Shutdown()
	f.routerPort = rPort
	f.SetzeRouter("127.0.0.1")
	time.Sleep(150 * time.Millisecond)

	m := new(dns.Msg)
	m.SetQuestion("20.2.168.192.in-addr.arpa.", dns.TypePTR)
	start := time.Now()
	a, _, err := (&dns.Client{Timeout: 5 * time.Second}).Exchange(m, adr)
	if err != nil {
		t.Fatalf("keine Antwort (Schleife?): %v", err)
	}
	if a.Rcode != dns.RcodeNameError || time.Since(start) > 2*time.Second {
		t.Errorf("Schleife nicht sauber beendet: %v nach %v", dns.RcodeToString[a.Rcode], time.Since(start))
	}
}

// Die Oberfläche: alle Dateien, auf die index.html verweist, werden ausgeliefert –
// ohne Anmeldung, denn erst sie zeigt das Anmeldefenster.
func TestOberflaecheDateien(t *testing.T) {
	// Wie im Betrieb: Heimnetz, Anschluss und der Zugang für Geräte sind verdrahtet.
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	glasLeeren()
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	filter := NeuerDNSFilter(sp, nil)
	w := NeuesWeb(sp, filter, nil)
	w.heimnetz = NeuesHeimnetz(ctx, filter)
	w.anschluss = NeuerAnschluss(ctx, sp)
	w.doh = NeuerDoH(ctx, sp, filter)
	h := w.Handler()
	neu := func(methode, pfad string, koerper string) *http.Request {
		q := httptest.NewRequest(methode, pfad, strings.NewReader(koerper))
		q.Host = "127.0.0.1:8053"
		q.RemoteAddr = "127.0.0.1:12345"
		return q
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, neu("GET", "/", ""))
	if rec.Code != 200 {
		t.Fatalf("Startseite: %d", rec.Code)
	}
	seite := rec.Body.String()
	verweise := regexp.MustCompile(`(?:src|href)="([a-z0-9.-]+\.(?:js|css|svg|png|webmanifest))"`).FindAllStringSubmatch(seite, -1)
	if len(verweise) < 5 {
		t.Fatalf("zu wenige Verweise in index.html: %v", verweise)
	}
	for _, v := range verweise {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, neu("GET", "/"+v[1], ""))
		if r.Code != 200 || r.Body.Len() == 0 {
			t.Errorf("%s: %d", v[1], r.Code)
		}
	}
	for _, alt := range []string{"style.css", "X-SAInfra-Sitzung", "api/sitzung"} {
		if strings.Contains(seite, alt) {
			t.Errorf("index.html enthält noch %q", alt)
		}
	}
	js, _ := webDateien.ReadFile("web/app.js")
	for _, alt := range []string{"X-SAInfra-Sitzung", `"sitzung"`, "innerHTML"} {
		if bytes.Contains(js, []byte(alt)) {
			t.Errorf("app.js enthält noch %q", alt)
		}
	}
	// Jede Schnittstelle, die die Oberfläche aufruft, muss es geben (angemeldet geprüft,
	// denn ohne Anmeldung antwortet alles mit 401).
	einrichten(t, h)
	keksKopf := keks(sitzungsCookie)
	// Aufrufe mit Geräte-Kennung wie api("doh/geraete/" + g.id + "/qr") mit einer Beispielkennung.
	var pfade []string
	for _, m := range regexp.MustCompile(`api\("([a-z/]+)"(?: \+ [a-z.]+ \+ "(/[a-z]*)")?`).FindAllSubmatch(js, -1) {
		pfad := "/api/" + string(m[1])
		switch rest := string(m[2]); {
		case rest == "/":
			pfade = append(pfade, pfad+"beispiel/linux", pfad+"beispiel/windows")
		case rest != "":
			pfade = append(pfade, pfad+"beispiel"+rest)
		default:
			pfade = append(pfade, pfad)
		}
	}
	fehlt := func(r *httptest.ResponseRecorder) bool {
		// Nur die Antworten des Routers selbst bedeuten „gibt es nicht“; ein Handler darf 404 melden.
		return (r.Code == 404 && strings.HasPrefix(r.Body.String(), "404 page not found")) || r.Code == 405
	}
	for _, pfad := range pfade {
		r := httptest.NewRecorder()
		g := neu("GET", pfad, "")
		g.Header.Set("Cookie", keksKopf)
		h.ServeHTTP(r, g)
		r2 := httptest.NewRecorder()
		q := neu("POST", pfad, "{}")
		q.Header.Set("Cookie", keksKopf)
		q.Header.Set("X-SAInfra", "1")
		q.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(r2, q)
		if strings.Contains(r.Body.String(), `"code":"anmelden"`) || strings.Contains(r2.Body.String(), `"code":"anmelden"`) {
			t.Fatalf("%s: nicht angemeldet (%d/%d)", pfad, r.Code, r2.Code)
		}
		if fehlt(r) && fehlt(r2) {
			t.Errorf("Schnittstelle %s gibt es nicht (%d/%d)", pfad, r.Code, r2.Code)
		}
	}
}

// Die Gesundheitsprüfung muss auch mit Adminkonto funktionieren (ohne Anmeldung).
func TestGesundheitMitKonto(t *testing.T) {
	sp, f := neuerBereitschaftsFilter(t)
	glasLeeren()
	w := NeuesWeb(sp, f, nil)
	einrichten(t, w.Handler())
	if !sp.KontoVorhanden() {
		t.Fatal("kein Konto")
	}
	srv := lokalerTestServer(t, w)
	if err := gesundheit([]string{strings.TrimPrefix(srv.URL, "http://")}); err != nil {
		t.Fatalf("Healthcheck: %v", err)
	}
}

func TestDNSAufloesungUndSelbsttest(t *testing.T) {
	upPort := freierPort(t)
	up := &dns.Server{Addr: "127.0.0.1:" + upPort, Net: "udp", Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		if r.Question[0].Qtype == dns.TypeA {
			rr, _ := dns.NewRR(r.Question[0].Name + " 300 IN A 203.0.113.7")
			m.Answer = append(m.Answer, rr)
		}
		_ = w.WriteMsg(m)
	})}
	go up.ListenAndServe()
	defer up.Shutdown()

	sp, _ := LadeSpeicher(t.TempDir())
	f := NeuerDNSFilter(sp, []string{"127.0.0.1:" + upPort})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	adr := "127.0.0.1:" + freierPort(t)
	f.Starte(ctx, adr)
	time.Sleep(100 * time.Millisecond)

	frageIP := func(name string) string {
		m := new(dns.Msg)
		m.SetQuestion(dns.Fqdn(name), dns.TypeA)
		a, _, err := (&dns.Client{Net: "udp", Timeout: 2 * time.Second}).Exchange(m, adr)
		if err != nil || len(a.Answer) == 0 {
			return ""
		}
		if rr, ok := a.Answer[0].(*dns.A); ok {
			return rr.A.String()
		}
		return ""
	}

	if got := frageIP("wikipedia.org"); got != "203.0.113.7" {
		t.Fatalf("normal sollte auflösen: %q", got)
	}
	// Der Selbsttest der Oberfläche bleibt beantwortbar.
	f.SetzePruefAdresse("192.168.0.5")
	if got := frageIP(pruefName); got != "192.168.0.5" {
		t.Errorf("Selbsttest sollte beantwortet werden: %q", got)
	}
}
