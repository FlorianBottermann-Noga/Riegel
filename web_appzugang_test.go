package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Nach einem Speicherfehler bleibt alles beim Alten; erst eine gespeicherte Sperre widerruft
// die Sitzungen der automatischen Anmeldung.
func TestAppZugangSpeicherAtomar(t *testing.T) {
	s, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetzeKonto(Konto{PasswortHash: "lokaler-testhash"}, true); err != nil {
		t.Fatal(err)
	}
	if err = s.NeueSitzung("alter-schluessel", time.Hour, false); err != nil {
		t.Fatal(err)
	}
	original := s.pfad
	s.pfad = filepath.Join(original, "fehlt", "zustand.json")
	if err = s.appSichern(); err == nil || s.appGesichert() || !s.PruefeSitzung("alter-schluessel") {
		t.Fatal("Unvollständige Sperre nach Speicherfehler")
	}
	s.pfad = original
	if err = s.appSichern(); err != nil {
		t.Fatal(err)
	}
	if !s.appGesichert() || s.PruefeSitzung("alter-schluessel") {
		t.Fatal("Frühere automatische Sitzung nach Sperre erhalten")
	}
	neu, err := LadeSpeicher(s.Ordner())
	if err != nil || !neu.appGesichert() {
		t.Fatal("Sperre nach Neustart", err)
	}
}

// Der vollständige Handler: Die Sperre gilt für alle Browser, Anmeldung nur mit dem
// Adminpasswort, Dienste behalten ihren eigenen Zugang, ein Neustart verwirft Freigaben.
func TestAppSperreSchuetztVerwaltung(t *testing.T) {
	sp, w, h := lokaleSitzungTest(t)
	w.dns.dnsAus.Store(true)
	call := func(method, path string, body any, cookies []*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		return lokalAnfrage(t, h, method, path, body, cookies, nil)
	}
	adminPass := "private-admin-passphrase"
	owner := appHTTPTestOK(t, call("POST", "/api/lokal/sitzung", struct{}{}, nil)).Result().Cookies()
	if r := call("POST", "/api/app/sperren", struct{}{}, owner); r.Code != http.StatusConflict {
		t.Fatalf("Sperre ohne Adminpasswort: %d", r.Code)
	}
	appHTTPTestOK(t, call("POST", "/api/konto/passwort", map[string]string{"alt": "", "neu": adminPass}, owner))
	other := appHTTPTestOK(t, call("POST", "/api/lokal/sitzung", struct{}{}, nil)).Result().Cookies()
	for _, headers := range []map[string]string{{"Origin": "https://other.example"}, {"X-SAInfra": ""}} {
		if r := lokalAnfrage(t, h, "POST", "/api/app/sperren", struct{}{}, owner, headers); !appHTTPDenied(r.Code) {
			t.Fatalf("App-Sperre ohne Herkunftsprüfung: %d", r.Code)
		}
	}
	appHTTPTestOK(t, call("GET", "/api/konto", nil, owner))
	appHTTPTestOK(t, call("POST", "/api/app/sperren", struct{}{}, owner))
	geschuetzt := []struct{ method, path string }{
		{"GET", "/api/konto"},
		{"HEAD", "/api/konto"},
		{"POST", "/api/konto/passwort"},
		{"POST", "/api/filteransicht/oeffnen"},
		{"POST", "/api/v2/regeln"},
		{"GET", "/api/v2/regeln"},
		{"GET", "/api/doh"},
		{"GET", "/api/anschluss"},
	}
	for _, c := range [][]*http.Cookie{nil, owner, other} {
		if info := appHTTPTestState(t, call("GET", "/api/app/zugang", nil, c)); info.Role != "gesperrt" {
			t.Fatalf("Gesperrte App zeigt Rolle %q", info.Role)
		}
		for _, route := range geschuetzt {
			if r := call(route.method, route.path, struct{}{}, c); !appHTTPDenied(r.Code) {
				t.Errorf("%s %s: geschützter Aufruf beantwortet mit %d", route.method, route.path, r.Code)
			}
		}
	}
	// Persönliche Konten und Textschutz gibt es nicht mehr.
	for _, route := range []struct{ method, path string }{{"GET", "/api/app/benutzer"}, {"POST", "/api/app/benutzer"}, {"GET", "/api/bibliothek/status"}, {"GET", "/_texte/v1/ner/config.json"}, {"GET", "/dokument-leser"}} {
		if r := call(route.method, route.path, struct{}{}, owner); r.Code == 200 {
			t.Errorf("%s %s noch erreichbar", route.method, route.path)
		}
	}

	// Andere Anmeldewege öffnen eine gesperrte App nicht.
	for route, body := range map[string]any{
		"/api/lokal/sitzung": struct{}{},
		"/api/anmelden":      map[string]string{"passwort": adminPass},
	} {
		r := call("POST", route, body, nil)
		if info := appHTTPTestState(t, call("GET", "/api/app/zugang", nil, r.Result().Cookies())); info.Role != "gesperrt" {
			t.Fatalf("Veralteter Anmeldeweg %s erhielt %q", route, info.Role)
		}
	}
	// Einen Benutzernamen gibt es nicht mehr; Zusatzfelder weist Riegel zurück.
	if r := call("POST", "/api/app/entsperren", map[string]string{"benutzer": "Büro", "passwort": adminPass}, nil); r.Code != http.StatusUnprocessableEntity || len(r.Result().Cookies()) != 0 {
		t.Fatalf("Kontoname mit Adminpasswort: %d", r.Code)
	}
	if r := call("POST", "/api/app/entsperren", map[string]string{"passwort": "falsches-Passwort-1"}, nil); r.Code != 401 || len(r.Result().Cookies()) != 0 {
		t.Fatalf("Falsches Passwort: %d", r.Code)
	}
	w.anmeldeMu.Lock()
	clear(w.anmeldeFehl)
	w.anmeldeMu.Unlock()

	// DNS, Regelverteilung und Bereitschaft laufen unabhängig von der Oberfläche.
	if r := call("GET", "/api/bereit", nil, nil); r.Code != 200 {
		t.Errorf("Bereitschaft bei gesperrter App: %d", r.Code)
	}
	_, token, err := sp.GeraetKoppeln("Test-Dienst", "hosts")
	if err != nil {
		t.Fatal(err)
	}
	mitDienst := map[string]string{"Authorization": "Bearer " + token}
	appHTTPTestOK(t, lokalAnfrage(t, h, "GET", "/api/v2/agent/policy", nil, nil, mitDienst))
	if r := lokalAnfrage(t, h, "GET", "/api/konto", nil, nil, mitDienst); !appHTTPDenied(r.Code) {
		t.Errorf("Dienstzugang erhielt Einstellungen: %d", r.Code)
	}

	r := appHTTPTestOK(t, call("POST", "/api/app/entsperren", map[string]string{"passwort": adminPass}, nil))
	admin := r.Result().Cookies()
	if len(admin) != 1 || !admin[0].HttpOnly || admin[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("Kein geschütztes Sitzungscookie")
	}
	if state := appHTTPTestState(t, call("GET", "/api/app/zugang", nil, admin)); state.Role != "admin" {
		t.Errorf("Admin nach Anmeldung: %+v", state)
	}
	appHTTPTestOK(t, call("GET", "/api/konto", nil, admin))
	if state, err := os.ReadFile(sp.pfad); err != nil || strings.Contains(string(state), adminPass) || strings.Contains(string(state), admin[0].Value) {
		t.Fatal("Zugangsdaten im Klartext oder Speicherfehler")
	}

	// Ein Neustart verwirft die interaktive Freigabe.
	reloaded, err := LadeSpeicher(sp.Ordner())
	if err != nil {
		t.Fatal(err)
	}
	restarted := NeuesWeb(reloaded, NeuerDNSFilter(reloaded, nil), nil)
	restarted.localHost = w.localHost
	h = restarted.Handler()
	if state := appHTTPTestState(t, call("GET", "/api/app/zugang", nil, admin)); state.Role != "gesperrt" {
		t.Errorf("Neustart behielt interaktive Freigabe: %+v", state)
	}
	if r := call("GET", "/api/konto", nil, admin); !appHTTPDenied(r.Code) {
		t.Errorf("Admin-Sitzung nach Neustart wiederverwendbar: %d", r.Code)
	}

	// Ein geändertes Adminpasswort entzieht bereits ausgegebenen Admin-Cookies ihre Rolle.
	h = w.Handler()
	admin = appHTTPTestOK(t, call("POST", "/api/app/entsperren", map[string]string{"passwort": adminPass}, nil)).Result().Cookies()
	appHTTPTestOK(t, call("POST", "/api/konto/passwort", map[string]string{"alt": adminPass, "neu": "frisches-Adminpasswort-314"}, admin))
	if state := appHTTPTestState(t, call("GET", "/api/app/zugang", nil, admin)); state.Role != "gesperrt" {
		t.Fatalf("Alte Sitzung nach Passwortwechsel: %+v", state)
	}
}

func appHTTPDenied(code int) bool {
	return code == http.StatusUnauthorized || code == http.StatusForbidden || code == http.StatusLocked
}

func appHTTPTestOK(t *testing.T, r *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	t.Helper()
	if r.Code < 200 || r.Code >= 300 {
		t.Fatalf("Unerwarteter HTTP-Status %d: %s", r.Code, r.Body.String())
	}
	return r
}

type appHTTPState struct {
	Role string `json:"rolle"`
	ID   string `json:"konto_id"`
}

func appHTTPTestState(t *testing.T, r *httptest.ResponseRecorder) appHTTPState {
	t.Helper()
	appHTTPTestOK(t, r)
	var result appHTTPState
	if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}
