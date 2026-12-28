package main

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Ein vergessenes Adminpasswort legt man am Rechner selbst mit dem Einrichtungsschlüssel neu
// fest. Ein falscher Schlüssel ändert nichts, alte Sitzungen enden, die anfragende App ist
// danach angemeldet – bei gesperrter App als Administration.
func TestPasswortZuruecksetzenMitEinrichtungsschluessel(t *testing.T) {
	sp, w, h := lokaleSitzungTest(t)
	w.dns.dnsAus.Store(true)
	call := func(method, path string, body any, cookies []*http.Cookie) *http.Response {
		t.Helper()
		return lokalAnfrage(t, h, method, path, body, cookies, nil).Result()
	}
	bremseLoesen := func() {
		w.fehlMu.Lock()
		clear(w.fehlversuch)
		w.fehlMu.Unlock()
		w.anmeldeMu.Lock()
		clear(w.anmeldeFehl)
		w.anmeldeMu.Unlock()
	}
	schluessel, err := NeuerSchluessel()
	if err != nil {
		t.Fatal(err)
	}
	altPass, neuPass := "altes-admin-passwort", "neues-admin-passwort"

	sitzung := call("POST", "/api/lokal/sitzung", struct{}{}, nil).Cookies()
	if r := call("POST", "/api/konto/zuruecksetzen", map[string]string{"schluessel": schluessel, "neu": neuPass}, nil); r.StatusCode != http.StatusConflict {
		t.Fatalf("Zurücksetzen ohne festgelegtes Passwort: %d", r.StatusCode)
	}
	if r := call("POST", "/api/konto/passwort", map[string]string{"alt": "", "neu": altPass}, sitzung); r.StatusCode != 200 {
		t.Fatalf("Passwort festlegen: %d", r.StatusCode)
	}
	if r := call("POST", "/api/konto/zuruecksetzen", map[string]string{"schluessel": schluessel, "neu": neuPass}, nil); r.StatusCode != http.StatusConflict {
		t.Fatalf("Zurücksetzen ohne Einrichtungsschlüssel: %d", r.StatusCode)
	}
	hash, err := HashSchluessel(schluessel)
	if err != nil {
		t.Fatal(err)
	}
	if err := sp.SetzeHash(hash); err != nil {
		t.Fatal(err)
	}
	if r := call("POST", "/api/app/sperren", struct{}{}, sitzung); r.StatusCode != 200 {
		t.Fatalf("App sperren: %d", r.StatusCode)
	}
	admin := call("POST", "/api/app/entsperren", map[string]string{"passwort": altPass}, nil).Cookies()
	if len(admin) == 0 {
		t.Fatal("Anmeldung mit dem alten Passwort fehlgeschlagen")
	}

	// Nur von diesem Rechner, nur mit dem richtigen Schlüssel, nur mit einem gültigen Passwort.
	fremd := lokalAnfrage(t, h, "POST", "/api/konto/zuruecksetzen", map[string]string{"schluessel": schluessel, "neu": neuPass}, nil,
		map[string]string{"Host": "192.168.1.20:8053"})
	if fremd.Code == 200 {
		t.Fatal("Zurücksetzen über einen fremden Host angenommen")
	}
	falsch, _ := NeuerSchluessel()
	if r := call("POST", "/api/konto/zuruecksetzen", map[string]string{"schluessel": falsch, "neu": neuPass}, nil); r.StatusCode != http.StatusForbidden || len(r.Cookies()) != 0 {
		t.Fatalf("Falscher Schlüssel: %d", r.StatusCode)
	}
	bremseLoesen()
	if r := call("POST", "/api/konto/zuruecksetzen", map[string]string{"schluessel": schluessel, "neu": "kurz"}, nil); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("Zu kurzes Passwort: %d", r.StatusCode)
	}
	if r := call("POST", "/api/konto/zuruecksetzen", map[string]string{"schluessel": schluessel, "neu": neuPass, "extra": "x"}, nil); r.StatusCode < 400 {
		t.Fatalf("Unbekanntes Feld: %d", r.StatusCode)
	}
	if k, _ := sp.Konto(); func() bool { ok, _ := PruefePasswort(altPass, k.PasswortHash); return !ok }() {
		t.Fatal("Passwort ohne gültigen Schlüssel geändert")
	}

	r := call("POST", "/api/konto/zuruecksetzen", map[string]string{"schluessel": "  " + schluessel + " ", "neu": neuPass}, nil)
	if r.StatusCode != 200 || len(r.Cookies()) == 0 {
		t.Fatalf("Zurücksetzen mit richtigem Schlüssel: %d", r.StatusCode)
	}
	neu := r.Cookies()
	if info := appHTTPTestState(t, lokalAnfrage(t, h, "GET", "/api/app/zugang", nil, neu, nil)); info.Role != appAdmin {
		t.Fatalf("Nach dem Zurücksetzen nicht angemeldet: %q", info.Role)
	}
	if info := appHTTPTestState(t, lokalAnfrage(t, h, "GET", "/api/app/zugang", nil, admin, nil)); info.Role != appGesperrt {
		t.Fatalf("Alte Sitzung gilt nach dem Zurücksetzen noch: %q", info.Role)
	}
	if !sp.appGesichert() {
		t.Fatal("Zurücksetzen hat die App-Sperre aufgehoben")
	}
	bremseLoesen()
	if r := call("POST", "/api/app/entsperren", map[string]string{"passwort": altPass}, nil); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("Altes Passwort gilt noch: %d", r.StatusCode)
	}
	bremseLoesen()
	if r := call("POST", "/api/app/entsperren", map[string]string{"passwort": neuPass}, nil); r.StatusCode != 200 {
		t.Fatalf("Neues Passwort gilt nicht: %d", r.StatusCode)
	}
	if sp.MasterHash() != hash {
		t.Fatal("Zurücksetzen hat den Einrichtungsschlüssel verändert")
	}
}

// Ohne App-Sperre meldet das Zurücksetzen die anfragende App an und beendet andere Sitzungen.
func TestPasswortZuruecksetzenOhneAppSperre(t *testing.T) {
	sp, _, h := lokaleSitzungTest(t)
	schluessel, _ := NeuerSchluessel()
	hash, _ := HashSchluessel(schluessel)
	if err := sp.SetzeHash(hash); err != nil {
		t.Fatal(err)
	}
	alt := lokalAnfrage(t, h, "POST", "/api/lokal/sitzung", struct{}{}, nil, nil).Result().Cookies()
	appHTTPTestOK(t, lokalAnfrage(t, h, "POST", "/api/konto/passwort", map[string]string{"alt": "", "neu": "erstes-passwort-1"}, alt, nil))
	r := lokalAnfrage(t, h, "POST", "/api/konto/zuruecksetzen", map[string]string{"schluessel": schluessel, "neu": "zweites-passwort-2"}, nil, nil)
	appHTTPTestOK(t, r)
	if len(r.Result().Cookies()) == 0 {
		t.Fatal("Keine neue Sitzung nach dem Zurücksetzen")
	}
	if sp.PruefeSitzung(alt[0].Value) {
		t.Fatal("Alte Sitzung gilt nach dem Zurücksetzen noch")
	}
	k, _ := sp.Konto()
	if ok, _ := PruefePasswort("zweites-passwort-2", k.PasswortHash); !ok {
		t.Fatal("Neues Passwort nicht gespeichert")
	}
}

// Die Bremse nach einem falschen Passwort gilt auch für gleichzeitige Anfragen: Von vielen
// zugleich gestellten Versuchen prüft Riegel genau einen, alle anderen warten.
func TestPasswortBremseGiltAuchGleichzeitig(t *testing.T) {
	_, _, h := privateUmgebung(t)
	glasMu.Lock()
	kekse := make(map[string]string, len(glas))
	for n, v := range glas {
		kekse[n] = v
	}
	glasMu.Unlock()
	versuch := func(i int) int {
		r := httptest.NewRequest("POST", "/api/filteransicht/oeffnen", strings.NewReader(`{"passwort":"falsches-passwort-`+strconv.Itoa(i)+`"}`))
		r.Host = "127.0.0.1:8053"
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-SAInfra", "1")
		for n, v := range kekse {
			r.AddCookie(&http.Cookie{Name: n, Value: v})
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}
	const anzahl = 12
	codes := make([]int, anzahl)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = versuch(i)
		}()
	}
	wg.Wait()
	geprueft, gebremst := 0, 0
	for _, c := range codes {
		switch c {
		case http.StatusForbidden:
			geprueft++
		case http.StatusTooManyRequests:
			gebremst++
		}
	}
	if geprueft != 1 || gebremst != anzahl-1 {
		t.Fatalf("gleichzeitige Versuche: %d geprüft, %d gebremst, Antworten %v", geprueft, gebremst, codes)
	}
	// Auch das richtige Passwort wartet, solange die Bremse läuft.
	if c, _ := anfrage(t, h, "POST", "/api/filteransicht/oeffnen", map[string]string{"passwort": testPasswort}, nil); c != http.StatusTooManyRequests {
		t.Fatalf("richtiges Passwort während der Wartezeit: %d", c)
	}
}
