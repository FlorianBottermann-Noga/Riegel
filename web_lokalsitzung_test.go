package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func lokaleSitzungTest(t *testing.T) (*Speicher, *Web, http.Handler) {
	t.Helper()
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := NeuesWeb(sp, NeuerDNSFilter(sp, nil), nil)
	w.localHost = "127.0.0.1:8053"
	return sp, w, w.Handler()
}

func lokalAnfrage(t *testing.T, h http.Handler, method, path string, body any, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, "http://127.0.0.1:8053"+path, bytes.NewReader(data))
	r.RemoteAddr = "127.0.0.1:12345"
	r.Header.Set("X-SAInfra", "1")
	r.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		r.AddCookie(c)
	}
	for k, v := range headers {
		if k == "Host" {
			r.Host = v
		} else {
			r.Header.Set(k, v)
		}
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	return out
}

func TestLokaleSitzungOhneLoginMitPrivaterListe(t *testing.T) {
	sp, w, h := lokaleSitzungTest(t)
	if r := lokalAnfrage(t, h, "GET", "/api/konto", nil, nil, nil); r.Code != 401 {
		t.Fatal(r.Code, r.Body.String())
	}
	r := lokalAnfrage(t, h, "POST", "/api/lokal/sitzung", map[string]any{}, nil, nil)
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	cookies := r.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("Sitzung nicht geschuetzt")
	}
	k, ok := sp.Konto()
	if !ok || !k.LokalerStart || k.PasswortHash == "" {
		t.Fatal("Kein sicherer Startzustand")
	}
	if r := lokalAnfrage(t, h, "GET", "/api/konto", nil, cookies, nil); r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := lokalAnfrage(t, h, "GET", "/api/v2/regeln", nil, cookies, nil); r.Code != 403 {
		t.Fatal("Private Liste ohne Passwort", r.Code)
	}
	if r := lokalAnfrage(t, h, "POST", "/api/filteransicht/oeffnen", map[string]string{"passwort": ""}, cookies, nil); r.Code == 200 {
		t.Fatal("Leeres Startpasswort akzeptiert")
	}
	password := "local-privacy-test-password-2026!"
	r = lokalAnfrage(t, h, "POST", "/api/konto/passwort", map[string]string{"alt": "", "neu": password}, cookies, nil)
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	k, _ = sp.Konto()
	if k.LokalerStart {
		t.Fatal("Erste Festlegung nicht beendet")
	}
	if r := lokalAnfrage(t, h, "POST", "/api/konto/passwort", map[string]string{"alt": "", "neu": "another-private-password-2026!"}, cookies, nil); r.Code == 200 {
		t.Fatal("Passwort ohne bisheriges Passwort ersetzt")
	}
	// Ein falscher Versuch aktiviert die bestehende kurze Bremse; fuer den
	// folgenden korrekten Versuch setzen wir nur diese Testuhr zurueck.
	w.anmeldeMu.Lock()
	w.anmeldeFehl = map[string]anmeldeVersuch{}
	w.anmeldeMu.Unlock()
	r = lokalAnfrage(t, h, "POST", "/api/filteransicht/oeffnen", map[string]string{"passwort": password}, cookies, nil)
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
}

func TestLokaleSitzungErhaeltBestehendesKonto(t *testing.T) {
	sp, _, h := lokaleSitzungTest(t)
	hash, err := HashPasswort("existing-privacy-password-2026!")
	if err != nil {
		t.Fatal(err)
	}
	if err := sp.SetzeKonto(Konto{PasswortHash: hash}, true); err != nil {
		t.Fatal(err)
	}
	r := lokalAnfrage(t, h, "POST", "/api/lokal/sitzung", map[string]any{}, nil, nil)
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	k, _ := sp.Konto()
	if k.PasswortHash != hash || k.LokalerStart {
		t.Fatal("Bestehendes Konto veraendert")
	}
	cookies := r.Result().Cookies()
	if r := lokalAnfrage(t, h, "GET", "/api/v2/regeln", nil, cookies, nil); r.Code != 403 {
		t.Fatal("Liste nach Auto-Login offen")
	}
	r = lokalAnfrage(t, h, "POST", "/api/filteransicht/oeffnen", map[string]string{"passwort": "existing-privacy-password-2026!"}, cookies, nil)
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	var grant struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &grant); err != nil {
		t.Fatal(err)
	}
	newSession := lokalAnfrage(t, h, "POST", "/api/lokal/sitzung", map[string]any{}, nil, nil).Result().Cookies()
	if r := lokalAnfrage(t, h, "GET", "/api/v2/regeln", nil, newSession, map[string]string{filterAnsichtHeader: grant.Token}); r.Code != 403 {
		t.Fatal("Private Freigabe auf neue lokale Sitzung uebertragen")
	}
}

func TestLokaleSitzungGrenzen(t *testing.T) {
	_, _, h := lokaleSitzungTest(t)
	for _, headers := range []map[string]string{{"X-SAInfra": ""}, {"Origin": "https://evil.example"}, {"Host": "evil.example:8053"}} {
		if r := lokalAnfrage(t, h, "POST", "/api/lokal/sitzung", map[string]any{}, nil, headers); r.Code != 403 {
			t.Fatal(headers, r.Code, r.Body.String())
		}
	}
}

func TestErstePasswortfestlegungIstAtomar(t *testing.T) {
	sp, _, _ := lokaleSitzungTest(t)
	if err := sp.SetzeKonto(Konto{PasswortHash: "vorher", LokalerStart: true}, true); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	result := make(chan error, 2)
	for _, hash := range []string{"neu-eins", "neu-zwei"} {
		wg.Add(1)
		go func(hash string) { defer wg.Done(); result <- sp.ErsetzePasswort("vorher", hash) }(hash)
	}
	wg.Wait()
	close(result)
	ok := 0
	for err := range result {
		if err == nil {
			ok++
		} else if err != errPasswortGeaendert {
			t.Fatal(err)
		}
	}
	if ok != 1 {
		t.Fatal("Konkurrierende Festlegungen", ok)
	}
}
