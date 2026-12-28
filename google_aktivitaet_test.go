package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakePortability bildet die Teile der Data Portability API nach, die Riegel benutzt.
type fakePortability struct {
	endet        int64 // refresh_token_expires_in
	einmalig     bool
	vorbedingung bool // Abruf in den letzten 24 Stunden
	verbraucht   bool // einmaliger Abruf schon geholt
	zustand      string
	archiv       []byte
	archivSrv    *httptest.Server
	starts       []map[string]any
	wiederholt   int
	zurueck      int
	n            int
	mitZugang    int // Archiv-Downloads mit Authorization-Kopf
}

func (f *fakeGoogle) portability(rw http.ResponseWriter, r *http.Request, p string) {
	switch {
	case r.Method == "POST" && p == "accessType:check":
		a := map[string][]string{"timeBasedResources": googleAktivRessourcen, "oneTimeResources": {}}
		if f.dp.einmalig {
			a["timeBasedResources"], a["oneTimeResources"] = []string{}, googleAktivRessourcen
		}
		_ = json.NewEncoder(rw).Encode(a)
	case r.Method == "POST" && p == "portabilityArchive:initiate":
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		f.dp.starts = append(f.dp.starts, m)
		switch {
		case f.dp.vorbedingung:
			rw.WriteHeader(400)
			_, _ = rw.Write([]byte(`{"error":{"code":400,"message":"Requested resources have already been exported within the last 24 hours.","status":"FAILED_PRECONDITION"}}`))
		case f.dp.verbraucht:
			rw.WriteHeader(429)
			_, _ = rw.Write([]byte(`{"error":{"code":429,"message":"Requested resources have already been exported. Please call ResetAuthorization and re-authorize.","status":"RESOURCE_EXHAUSTED"}}`))
		default:
			f.dp.n++
			_ = json.NewEncoder(rw).Encode(map[string]string{"archiveJobId": fmt.Sprintf("job-%d", f.dp.n), "accessType": "ACCESS_TYPE_TIME_BASED"})
		}
	case r.Method == "GET" && strings.HasPrefix(p, "archiveJobs/") && strings.HasSuffix(p, "/portabilityArchiveState"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "archiveJobs/"), "/portabilityArchiveState")
		if id == "weg" {
			f.fehler(rw, 404, "notFound")
			return
		}
		a := map[string]any{"state": f.dp.zustand, "name": p}
		if f.dp.zustand == "COMPLETE" {
			a["urls"] = []string{f.dp.archivSrv.URL + "/archiv/" + id + "?Signature=abc"}
		}
		_ = json.NewEncoder(rw).Encode(a)
	case r.Method == "POST" && strings.HasPrefix(p, "archiveJobs/") && strings.HasSuffix(p, ":retry"):
		f.dp.wiederholt++
		_ = json.NewEncoder(rw).Encode(map[string]string{"archiveJobId": strings.TrimSuffix(strings.TrimPrefix(p, "archiveJobs/"), ":retry") + "-r"})
	case r.Method == "POST" && p == "authorization:reset":
		f.dp.zurueck++
		_, _ = rw.Write([]byte("{}"))
	default:
		f.fehler(rw, 400, "badRequest")
	}
}

// Der Tag vor heute, 10 Uhr Ortszeit, plus i Minuten.
func gesternUm(i int) time.Time {
	j := time.Now().AddDate(0, 0, -1)
	return time.Date(j.Year(), j.Month(), j.Day(), 10, i, 0, 0, time.Local)
}

func testAktivArchiv(t *testing.T) []byte {
	t.Helper()
	zeit := func(i int) string { return gesternUm(i).UTC().Format("2006-01-02T15:04:05.000Z") }
	dateien := map[string]string{
		"Portability/My Activity/Search/MyActivity.json": `[
 {"header":"Search","title":"Searched for riegel filter","titleUrl":"https://www.google.com/search?q=riegel+filter","time":"` + zeit(1) + `","products":["Search"]},
 {"header":"Search","title":"Visited Beispielseite","titleUrl":"https://www.google.com/url?q=https://example.org/seite%3Fsession%3Dgeheim%26q%3Dx&usg=AOv","time":"` + zeit(2) + `","products":["Search"]},
 {"header":"Image Search","title":"Viewed Bild","time":"` + zeit(3) + `","products":["Image Search"]},
 {"header":"Search","title":"kaputt","time":"gestern"}
]`,
		"Portability/My Activity/YouTube/MyActivity.json": "\ufeff" + `[
 {"header":"YouTube","title":"Watched Lernvideo","titleUrl":"https://www.youtube.com/watch?v=abc123&t=30s","subtitles":[{"name":"Kanal","url":"https://www.youtube.com/channel/x"}],"time":"` + zeit(4) + `","products":["YouTube"]},
 {"header":"YouTube","title":"Searched for go\ttutorial","titleUrl":"https://www.youtube.com/results?search_query=go+tutorial","time":"` + zeit(5) + `","products":["YouTube"]}
]`,
		"Portability/Chrome/History.json": `{"Browser History":[
 {"title":"Beispiel","url":"https://user:pw@example.com/a?session=geheim&q=suche#frag","time_usec":` + fmt.Sprint(gesternUm(6).UnixMicro()) + `,"client_id":"c1"},
 {"title":"riegel - Google Suche","url":"https://www.google.com/search?q=doppelt","time_usec":` + fmt.Sprint(gesternUm(7).UnixMicro()) + `},
 {"title":"Datei","url":"file:///C:/geheim.txt","time_usec":` + fmt.Sprint(gesternUm(8).UnixMicro()) + `},
 "Your data is encrypted and cannot be exported"
]}`,
		"Portability/My Activity/Search/MyActivity.html": "<html><body>Searched for riegel</body></html>",
		"Portability/archive_browser.html":               "<html></html>",
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, inhalt := range dateien {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(inhalt))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func googleAktivTestWeb(t *testing.T) (*Speicher, *Web, http.Handler, *fakeGoogle) {
	t.Helper()
	sp, web, h, f := googleTestWeb(t)
	f.dp.endet = 7 * 24 * 3600
	f.dp.zustand = "IN_PROGRESS"
	f.dp.archiv = testAktivArchiv(t)
	f.dp.archivSrv = httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("Authorization") != "" {
			f.dp.mitZugang++
		}
		_, _ = rw.Write(f.dp.archiv)
	}))
	t.Cleanup(f.dp.archivSrv.Close)
	web.google.laden = f.dp.archivSrv.Client()
	if c, _ := anfrage(t, h, "POST", "/api/google/zugang", map[string]string{"client_id": testGoogleClient, "client_secret": testGoogleSchluessel}, nil); c != 200 {
		t.Fatal("Zugang:", c)
	}
	if err := sp.SetzeVerlaufEinstellungen(VerlaufEinstellung{An: true, Monate: 3}); err != nil {
		t.Fatal(err)
	}
	web.verlauf.Anwenden()
	return sp, web, h, f
}

func googleAktivVerbindenTest(t *testing.T, h http.Handler, f *fakeGoogle, bereiche ...string) (int, map[string]any) {
	t.Helper()
	c, j := anfrage(t, h, "POST", "/api/google/verbinden", map[string]string{"passwort": testPasswort, "art": "aktivitaeten"}, nil)
	if c != 200 {
		t.Fatal("Verbinden:", c, j)
	}
	u, _ := url.Parse(j["url"].(string))
	q := u.Query()
	if bereiche == nil {
		for _, r := range googleAktivRessourcen {
			bereiche = append(bereiche, googleAktivBereich(r))
		}
	}
	f.mu.Lock()
	f.challenge, f.code, f.bereich = q.Get("code_challenge"), "code-"+q.Get("state")[:6], strings.Join(bereiche, " ")
	f.mu.Unlock()
	return anfrage(t, h, "POST", "/api/google/rueckruf", map[string]string{"state": q.Get("state"), "code": f.code}, nil)
}

func aktivAntwort(t *testing.T, h http.Handler) map[string]any {
	t.Helper()
	_, j := anfrage(t, h, "GET", "/api/google", nil, nil)
	a, ok := j["aktivitaeten"].(map[string]any)
	if !ok {
		t.Fatal("ohne aktivitaeten:", j)
	}
	return a
}

func TestGoogleAktivitaeten(t *testing.T) {
	sp, web, h, f := googleAktivTestWeb(t)
	ctx := context.Background()

	// Die Anmeldeadresse fragt nur die drei Bereiche an, ohne Google Drive.
	c, j := anfrage(t, h, "POST", "/api/google/verbinden", map[string]string{"passwort": testPasswort, "art": "aktivitaeten"}, nil)
	u, _ := url.Parse(j["url"].(string))
	if c != 200 || u.Query().Get("include_granted_scopes") != "" || strings.Contains(u.Query().Get("scope"), "drive") ||
		len(strings.Fields(u.Query().Get("scope"))) != 3 || !strings.Contains(u.Query().Get("scope"), "dataportability.chrome.history") {
		t.Fatal("Anmeldeadresse:", c, u)
	}
	if c, _ := anfrage(t, h, "POST", "/api/google/verbinden", map[string]string{"passwort": testPasswort, "art": "alles"}, nil); c != 400 {
		t.Fatal("unbekannte Art angenommen:", c)
	}
	// Ohne Häkchen: abgelehnt.
	if c, j := googleAktivVerbindenTest(t, h, f, googleBereich); c != 502 || !strings.Contains(j["fehler"].(string), "Häkchen") {
		t.Fatal("ohne Bereiche:", c, j)
	}
	if c, j := googleAktivVerbindenTest(t, h, f); c != 200 || j["aktivitaeten"].(map[string]any)["verbunden"] != true || j["verbunden"] != false {
		t.Fatal("Verbinden:", c, j)
	}
	e := sp.Google()
	if e.Aktiv.RefreshToken != "refresh-a" || len(e.Aktiv.Ressourcen) != 3 || e.Aktiv.Einmalig || e.RefreshToken != "" ||
		e.Aktiv.Bis.Before(time.Now().Add(6*24*time.Hour)) || e.Aktiv.Bis.After(time.Now().Add(8*24*time.Hour)) {
		t.Fatalf("gespeichert: %+v", e.Aktiv)
	}
	if roh := jsonText(aktivAntwort(t, h)); strings.Contains(roh, "refresh-a") || strings.Contains(roh, "zugang-a") {
		t.Fatal("Token in der Antwort:", roh)
	}
	// Den Zugang ändern geht erst nach dem Trennen.
	if c, _ := anfrage(t, h, "POST", "/api/google/zugang", map[string]string{"client_id": testGoogleClient, "client_secret": testGoogleSchluessel}, nil); c != 409 {
		t.Fatal("Zugang trotz Verbindung geändert:", c)
	}

	// Erster Abruf: die letzten sieben Tage.
	if err := web.google.AktivHolen(ctx); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	start := f.dp.starts[0]
	f.mu.Unlock()
	von, _ := time.Parse(time.RFC3339, start["startTime"].(string))
	bis, _ := time.Parse(time.RFC3339, start["endTime"].(string))
	if d := time.Since(von); d < 7*24*time.Hour-time.Minute || d > 7*24*time.Hour+time.Minute || time.Since(bis) > time.Minute || len(start["resources"].([]any)) != 3 {
		t.Fatal("Zeitraum:", start)
	}
	if a := sp.Google().Aktiv; a.Job != "job-1" || a.Gestartet.IsZero() {
		t.Fatalf("Auftrag: %+v", a)
	}
	if a := aktivAntwort(t, h); a["laeuft"] != true {
		t.Fatal("läuft nicht:", a)
	}
	// Noch nicht fertig: nichts passiert.
	if err := web.google.AktivHolen(ctx); err != nil || sp.Google().Aktiv.Job != "job-1" {
		t.Fatal(err, sp.Google().Aktiv.Job)
	}
	f.mu.Lock()
	f.dp.zustand = "COMPLETE"
	f.mu.Unlock()
	if err := web.google.AktivHolen(ctx); err != nil {
		t.Fatal(err)
	}
	tag := verlaufTag(gesternUm(0))
	liste, err := web.verlauf.Aktivitaeten(tag)
	if err != nil {
		t.Fatal(err)
	}
	soll := []VerlaufAktivitaet{
		{Art: aktivSuche, Quelle: "google", Text: "riegel filter"},
		{Art: aktivSeite, Quelle: "google", Text: "Beispielseite", URL: "https://example.org/seite?q=x"},
		{Art: aktivSonst, Quelle: "google", Text: "Bild"},
		{Art: aktivVideo, Quelle: "youtube", Text: "Lernvideo · Kanal", URL: "https://www.youtube.com/watch?v=abc123"},
		{Art: aktivYouTubeSuche, Quelle: "youtube", Text: "go tutorial"},
		{Art: aktivSeite, Quelle: "chrome", Text: "Beispiel", URL: "https://example.com/a?q=suche"},
	}
	if len(liste) != len(soll) {
		t.Fatalf("%d Einträge statt %d: %+v", len(liste), len(soll), liste)
	}
	for i, s := range soll {
		s.Zeit = gesternUm(i + 1).UTC()
		if l := liste[i]; !l.Zeit.Equal(s.Zeit) || l.Art != s.Art || l.Quelle != s.Quelle || l.Text != s.Text || l.URL != s.URL {
			t.Fatalf("Eintrag %d: %+v, erwartet %+v", i, l, s)
		}
	}
	a := sp.Google().Aktiv
	if a.Job != "" || a.Neu != 6 || !a.Verschluesselt || a.Zuletzt.IsZero() || a.Geholt.Sub(bis).Abs() > time.Second {
		t.Fatalf("nach dem Abruf: %+v", a)
	}
	f.mu.Lock()
	if f.dp.mitZugang != 0 {
		t.Error("Zugangs-Token an die Download-Adresse geschickt")
	}
	f.mu.Unlock()
	if rest, _ := filepath.Glob(filepath.Join(web.verlauf.ordner, ".google-*")); len(rest) != 0 {
		t.Fatal("Download liegt noch herum:", rest)
	}
	if aw := aktivAntwort(t, h); aw["neu"] != float64(6) || aw["verschluesselt"] != true || aw["geholt"] == nil || aw["fehler"] != "" || aw["laeuft"] != false {
		t.Fatal(aw)
	}

	// Seite „Verlauf“: neueste zuerst, mit Website.
	oeffneTestAnsicht(t, h, testPasswort)
	_, v := anfrage(t, h, "GET", "/api/verlauf?tag="+tag, nil, nil)
	glasMu.Lock()
	glasAnsicht = ""
	glasMu.Unlock()
	aus := v["aktivitaeten"].([]any)
	if len(aus) != 6 || v["google"] != true {
		t.Fatal("Verlauf:", v)
	}
	if erste := aus[0].(map[string]any); erste["quelle"] != "chrome" || erste["website"] != "example.com" {
		t.Fatal("Reihenfolge oder Website:", erste)
	}
	// Text für Google Drive: google-Zeilen, und der Tag ist vollständig.
	text, err := web.verlauf.TagesText(tag, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range []string{"vollstaendig\tja\n", "google\t10:01:00\tsuche\tgoogle\triegel filter\t-\n", "google\t10:06:00\tseite\tchrome\tBeispiel\thttps://example.com/a?q=suche\n"} {
		if !strings.Contains(string(text), z) {
			t.Fatalf("Zeile %q fehlt:\n%s", z, text)
		}
	}
	if strings.Contains(string(text), "geheim") || strings.Contains(string(text), "doppelt") {
		t.Fatal("Geheimes oder Doppeltes im Text:\n", string(text))
	}

	// Gleich danach: kein neuer Abruf.
	if err := web.google.AktivHolen(ctx); err != nil || len(f.dp.starts) != 1 {
		t.Fatal("zu früh neu geholt:", err, len(f.dp.starts))
	}
	// Zwei Tage später: ab dem Stand mit einer Stunde Überlappung; Doppelte fallen weg.
	geholt := sp.Google().Aktiv.Geholt
	_, _ = sp.AendereGoogle(func(e *GoogleEinstellung) error { e.Aktiv.Gestartet = time.Now().Add(-48 * time.Hour); return nil })
	if err := web.google.AktivHolen(ctx); err != nil {
		t.Fatal(err)
	}
	if err := web.google.AktivHolen(ctx); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	von, _ = time.Parse(time.RFC3339, f.dp.starts[1]["startTime"].(string))
	f.mu.Unlock()
	if von.Sub(geholt.Add(-time.Hour)).Abs() > time.Second {
		t.Fatal("zweiter Zeitraum beginnt", von, "statt", geholt.Add(-time.Hour))
	}
	if liste, _ := web.verlauf.Aktivitaeten(tag); len(liste) != 6 || sp.Google().Aktiv.Neu != 0 {
		t.Fatal("Doppelte gespeichert:", len(liste), sp.Google().Aktiv.Neu)
	}
	// Ist noch nicht alles geholt, ist der Tag nicht vollständig.
	_, _ = sp.AendereGoogle(func(e *GoogleEinstellung) error { e.Aktiv.Geholt = gesternUm(0); return nil })
	if text, _ := web.verlauf.TagesText(tag, time.Now()); !strings.Contains(string(text), "vollstaendig\tnein\n") {
		t.Fatal("unvollständiger Tag als vollständig gemeldet")
	}

	// Scheitert der Auftrag, wiederholt Riegel ihn.
	_, _ = sp.AendereGoogle(func(e *GoogleEinstellung) error { e.Aktiv.Gestartet = time.Now().Add(-48 * time.Hour); return nil })
	f.mu.Lock()
	f.dp.zustand = "FAILED"
	f.mu.Unlock()
	for range 2 {
		if err := web.google.AktivHolen(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if a := sp.Google().Aktiv; a.Job != "job-3-r" || a.Versuche != 1 || f.dp.wiederholt != 1 {
		t.Fatalf("Wiederholung: %+v", a)
	}
	// Ein Auftrag, den Google nicht mehr kennt, wird vergessen.
	_, _ = sp.AendereGoogle(func(e *GoogleEinstellung) error { e.Aktiv.Job = "weg"; return nil })
	if err := web.google.AktivHolen(ctx); err != nil || sp.Google().Aktiv.Job != "" {
		t.Fatal("unbekannter Auftrag:", err, sp.Google().Aktiv.Job)
	}
	// Abruf in den letzten 24 Stunden laut Google: morgen wieder.
	_, _ = sp.AendereGoogle(func(e *GoogleEinstellung) error { e.Aktiv.Gestartet = time.Now().Add(-48 * time.Hour); return nil })
	f.mu.Lock()
	f.dp.vorbedingung = true
	f.mu.Unlock()
	if err := web.google.AktivHolen(ctx); err != nil || time.Since(sp.Google().Aktiv.Gestartet) > time.Minute || sp.Google().Aktiv.Job != "" {
		t.Fatal("Vorbedingung:", err, sp.Google().Aktiv)
	}

	// Google beendet den Zugang: Riegel vergisst ihn, die Oberfläche und der Infobereich melden es.
	f.mu.Lock()
	f.dp.vorbedingung = false
	delete(f.refresh, "refresh-a")
	f.mu.Unlock()
	web.google.Vergessen()
	_, _ = sp.AendereGoogle(func(e *GoogleEinstellung) error { e.Aktiv.Gestartet = time.Now().Add(-48 * time.Hour); return nil })
	if err := web.google.AktivHolen(ctx); !errors.Is(err, errGoogleAbgemeldet) {
		t.Fatal(err)
	}
	if a := sp.Google().Aktiv; a.RefreshToken != "" || a.Beendet.IsZero() || a.Geholt.IsZero() {
		t.Fatalf("nach dem Ende: %+v", a)
	}
	if aw := aktivAntwort(t, h); aw["verbunden"] != false || !strings.Contains(aw["fehler"].(string), "neu verbinden") {
		t.Fatal(aw)
	}
	if hw := web.hinweise(ctx, time.Now(), false); hinweisArten(hw) != "google" || !strings.Contains(hw[0].Text, "Suchen und Chrome-Verlauf beendet") {
		t.Fatal("keine Warnung:", hw)
	}
	// Neu verbinden: Der Stand bleibt, der nächste Abruf setzt dort an.
	if c, j := googleAktivVerbindenTest(t, h, f); c != 200 {
		t.Fatal(c, j)
	}
	if a := sp.Google().Aktiv; a.Geholt.IsZero() || !a.Beendet.IsZero() || a.Gestartet.IsZero() == false {
		t.Fatalf("nach neuem Verbinden: %+v", a)
	}
	if hw := web.hinweise(ctx, time.Now(), false); hinweisArten(hw) != "" {
		t.Fatal("Warnung nach neuem Verbinden:", hw)
	}

	// Trennen verlangt das Passwort, setzt die Erlaubnis bei Google zurück und widerruft das
	// Token. Geholtes bleibt im Verlauf.
	if c, _ := anfrage(t, h, "POST", "/api/google/aktivitaeten/trennen", map[string]string{"passwort": "falsch"}, nil); c != 403 {
		t.Fatal("falsches Passwort:", c)
	}
	web.anmeldeMu.Lock()
	clear(web.anmeldeFehl)
	web.anmeldeMu.Unlock()
	if c, j := anfrage(t, h, "POST", "/api/google/aktivitaeten/trennen", map[string]string{"passwort": testPasswort}, nil); c != 200 || j["aktivitaeten"].(map[string]any)["verbunden"] != false {
		t.Fatal(c, j)
	}
	for i := 0; ; i++ {
		f.mu.Lock()
		fertig := f.dp.zurueck == 1 && strings.Contains(strings.Join(f.widerrufen, " "), "refresh-a")
		f.mu.Unlock()
		if fertig {
			break
		}
		if i > 200 {
			t.Fatal("nicht bei Google zurückgesetzt oder widerrufen:", f.dp.zurueck, f.widerrufen)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if liste, _ := web.verlauf.Aktivitaeten(tag); len(liste) != 6 {
		t.Fatal("Geholtes nach dem Trennen weg:", len(liste))
	}
	if text, _ := web.verlauf.TagesText(tag, time.Now()); !strings.Contains(string(text), "vollstaendig\tja\n") {
		t.Fatal("ohne Verbindung wartet der Tag nicht mehr auf Google")
	}
}

// Nur ein Abruf erlaubt („Nur einmal“): Riegel holt ihn und bittet dann, neu zu verbinden.
func TestGoogleAktivEinmalig(t *testing.T) {
	sp, web, h, f := googleAktivTestWeb(t)
	f.dp.einmalig = true
	if c, j := googleAktivVerbindenTest(t, h, f, googleAktivBereich("myactivity.search")); c != 200 {
		t.Fatal(c, j)
	}
	if a := sp.Google().Aktiv; !a.Einmalig || len(a.Ressourcen) != 1 || a.Ressourcen[0] != "myactivity.search" {
		t.Fatalf("%+v", a)
	}
	f.mu.Lock()
	f.dp.verbraucht = true
	f.mu.Unlock()
	if err := web.google.AktivHolen(context.Background()); !errors.Is(err, errGoogleAktivVerbraucht) {
		t.Fatal(err)
	}
	if a := sp.Google().Aktiv; a.RefreshToken != "" {
		t.Fatalf("%+v", a)
	}
	if aw := aktivAntwort(t, h); !strings.Contains(aw["fehler"].(string), "180 Tage") {
		t.Fatal(aw)
	}
	// Ohne Verlauf holt Riegel nichts.
	if c, j := googleAktivVerbindenTest(t, h, f); c != 200 {
		t.Fatal(c, j)
	}
	if err := sp.SetzeVerlaufEinstellungen(VerlaufEinstellung{An: false, Monate: 3}); err != nil {
		t.Fatal(err)
	}
	n := len(f.dp.starts)
	if err := web.google.AktivHolen(context.Background()); err != nil || len(f.dp.starts) != n {
		t.Fatal("trotz ausgeschaltetem Verlauf geholt:", err)
	}
}

// Scheitert das Holen über einen Tag, warnt der Infobereich.
func TestGoogleAktivWarnung(t *testing.T) {
	sp, web, h, f := googleAktivTestWeb(t)
	if c, j := googleAktivVerbindenTest(t, h, f); c != 200 {
		t.Fatal(c, j)
	}
	f.mu.Lock()
	f.apiAus = true
	f.mu.Unlock()
	if err := web.google.AktivHolen(context.Background()); err == nil {
		t.Fatal("Fehler erwartet")
	}
	if aw := aktivAntwort(t, h); !strings.Contains(aw["fehler"].(string), "Data Portability API") {
		t.Fatal(aw)
	}
	ctx := context.Background()
	if hw := web.hinweise(ctx, time.Now().Add(time.Hour), false); hinweisArten(hw) != "" {
		t.Fatal("zu früh gewarnt:", hw)
	}
	if hw := web.hinweise(ctx, time.Now().Add(googleAktivWarnung+time.Minute), false); hinweisArten(hw) != "google" || !strings.Contains(hw[0].Text, "seit über einem Tag") {
		t.Fatal("keine Warnung:", hw)
	}
	_ = sp
}

// Ein Archiv nur mit HTML: Riegel gibt den Auftrag auf und meldet es verständlich.
func TestGoogleAktivNurHTML(t *testing.T) {
	sp, web, h, f := googleAktivTestWeb(t)
	if c, j := googleAktivVerbindenTest(t, h, f); c != 200 {
		t.Fatal(c, j)
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("Portability/My Activity/Search/MyActivity.html")
	_, _ = w.Write([]byte("<html></html>"))
	_ = z.Close()
	f.mu.Lock()
	f.dp.archiv, f.dp.zustand = b.Bytes(), "COMPLETE"
	f.mu.Unlock()
	ctx := context.Background()
	_ = web.google.AktivHolen(ctx)
	if err := web.google.AktivHolen(ctx); !errors.Is(err, errGoogleAktivHTML) {
		t.Fatal(err)
	}
	if a := sp.Google().Aktiv; a.Job != "" || !a.Geholt.IsZero() {
		t.Fatalf("%+v", a)
	}
	if aw := aktivAntwort(t, h); !strings.Contains(aw["fehler"].(string), "nicht lesen") {
		t.Fatal(aw)
	}
	// Kein ZIP: ebenso.
	f.mu.Lock()
	f.dp.archiv = []byte("kein zip")
	f.mu.Unlock()
	_, _ = sp.AendereGoogle(func(e *GoogleEinstellung) error { e.Aktiv.Gestartet = time.Now().Add(-48 * time.Hour); return nil })
	_ = web.google.AktivHolen(ctx)
	if err := web.google.AktivHolen(ctx); !errors.Is(err, errGoogleAktivUnlesbar) || sp.Google().Aktiv.Job != "" {
		t.Fatal(err, sp.Google().Aktiv.Job)
	}
}

func TestGoogleAktivFaellig(t *testing.T) {
	um := func(stunde int) time.Time {
		j := time.Now().AddDate(0, 0, 3)
		return time.Date(j.Year(), j.Month(), j.Day(), stunde, 30, 0, 0, time.Local)
	}
	for _, f := range []struct {
		jetzt     time.Time
		gestartet time.Duration // vor jetzt; 0 = noch nie
		soll      bool
	}{
		{um(14), 0, true},
		{um(3), 25 * time.Hour, true},
		{um(3), 23 * time.Hour, false},
		{um(14), 25 * time.Hour, false},
		{um(14), 48 * time.Hour, true},
		{um(0), 25 * time.Hour, false},
		{um(6), 25 * time.Hour, false},
	} {
		a := GoogleAktivEinstellung{}
		if f.gestartet > 0 {
			a.Gestartet = f.jetzt.Add(-f.gestartet)
		}
		if got := aktivFaellig(a, f.jetzt); got != f.soll {
			t.Errorf("um %s, gestartet vor %s: %v, erwartet %v", f.jetzt.Format("15:04"), f.gestartet, got, f.soll)
		}
	}
}

func TestVerlaufAktivAdressen(t *testing.T) {
	for roh, soll := range map[string]string{
		"https://user:pw@example.com/a?session=x&q=such#f": "https://example.com/a?q=such",
		"https://www.youtube.com/watch?v=abc&t=10s":        "https://www.youtube.com/watch?v=abc",
		"http://shop.example/suche?Keywords=schuhe&sid=1":  "http://shop.example/suche?Keywords=schuhe",
		"https://example.org/reset?token=geheim":           "https://example.org/reset",
		"javascript:alert(1)":                              "",
		"file:///etc/passwd":                               "",
		"chrome://settings":                                "",
		"https:///ohne-host":                               "",
	} {
		if got := verlaufAktivURL(roh); got != soll {
			t.Errorf("%s → %q, erwartet %q", roh, got, soll)
		}
	}
	for roh, soll := range map[string][3]string{
		"https://www.google.de/search?q=wetter+morgen&oq=w":        {aktivSuche, "wetter morgen", ""},
		"https://www.google.com/url?q=https://a.example/x&usg=1":   {aktivSeite, "", "https://a.example/x"},
		"https://m.youtube.com/results?search_query=katzen":        {aktivYouTubeSuche, "katzen", ""},
		"https://youtu.be/abc":                                     {aktivVideo, "", "https://youtu.be/abc"},
		"https://www.youtube.com/shorts/xyz":                       {aktivVideo, "", "https://www.youtube.com/shorts/xyz"},
		"https://maps.google.com/maps?q=berlin":                    {aktivSeite, "", "https://maps.google.com/maps?q=berlin"},
		"https://www.googlewatchblog.de/search?q=nicht-von-google": {aktivSeite, "", "https://www.googlewatchblog.de/search?q=nicht-von-google"},
	} {
		art, text, ziel := verlaufAktivArt(roh)
		if [3]string{art, text, ziel} != soll {
			t.Errorf("%s → %q %q %q, erwartet %q", roh, art, text, ziel, soll)
		}
	}
	lang := strings.Repeat("ä", 400) + "\u202e\x00"
	if got := verlaufAktivText(lang); len([]rune(got)) != verlaufAktivMaxText+1 || strings.ContainsAny(got, "\u202e\x00") {
		t.Error("Text nicht gekürzt oder nicht gesäubert:", len([]rune(got)))
	}
}

// Die Google-Dateien folgen Frist und Löschen; der Stand zählt sie mit.
func TestVerlaufAktivitaetenFrist(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := sp.SetzeVerlaufEinstellungen(VerlaufEinstellung{An: true, Monate: 3}); err != nil {
		t.Fatal(err)
	}
	v := NeuerVerlauf(sp)
	v.Anwenden()
	jetzt := time.Now()
	alt := jetzt.AddDate(0, -4, 0)
	if n, err := v.SchreibeAktivitaeten([]VerlaufAktivitaet{
		{Zeit: jetzt.Add(-time.Minute), Art: aktivSuche, Quelle: "google", Text: "a"},
		{Zeit: jetzt.Add(-time.Minute), Art: aktivSuche, Quelle: "google", Text: "a"},
		{Zeit: alt, Art: aktivSuche, Quelle: "google", Text: "zu alt"},
		{Zeit: jetzt.AddDate(0, 0, 5), Art: aktivSuche, Quelle: "google", Text: "Zukunft"},
	}); err != nil || n != 1 {
		t.Fatal("neu:", n, err)
	}
	// Eine alte Datei von früher (etwa vor dem Kürzen der Frist) räumt die Frist weg.
	altTag := verlaufTag(alt)
	if err := os.WriteFile(v.aktivDatei(altTag), []byte(`{"t":"`+alt.UTC().Format(time.RFC3339)+`","a":"suche","q":"google","x":"alt"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if tage := v.Tage(); len(tage) != 1 {
		t.Fatal("Tage vor der Frist gezeigt:", tage)
	}
	if n := v.Aufraeumen(); n != 1 {
		t.Fatal("aufgeräumt:", n)
	}
	if _, err := os.Stat(v.aktivDatei(altTag)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("alte Google-Datei noch da")
	}
	// Reste eines Absturzes verschwinden beim Start.
	_ = os.WriteFile(filepath.Join(v.ordner, ".google-123.zip"), []byte("x"), 0o600)
	_ = os.WriteFile(filepath.Join(v.ordner, ".schreibt-1"), []byte("x"), 0o600)
	v2 := NeuerVerlauf(sp)
	if rest, _ := filepath.Glob(filepath.Join(v2.ordner, ".*")); len(rest) != 0 {
		t.Fatal("Reste:", rest)
	}
	if err := v2.Loeschen(); err != nil {
		t.Fatal(err)
	}
	if liste, _ := v2.Aktivitaeten(verlaufTag(jetzt.Add(-time.Minute))); len(liste) != 0 {
		t.Fatal("nach dem Löschen:", liste)
	}
}

type rundreise func(*http.Request) (*http.Response, error)

func (f rundreise) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Lässt sich ein fertiges Archiv nicht laden, zählt jeder Versuch. Nach googleAktivMaxVersuche
// gibt Riegel den Auftrag auf, statt ihn alle zehn Minuten neu zu versuchen. Die signierte
// Adresse des Archivs steht dabei in keinem Fehlertext.
func TestGoogleAktivArchivNichtLadbar(t *testing.T) {
	sp, web, h, f := googleAktivTestWeb(t)
	ctx := context.Background()
	if c, j := googleAktivVerbindenTest(t, h, f); c != 200 {
		t.Fatal(c, j)
	}
	if err := web.google.AktivHolen(ctx); err != nil || sp.Google().Aktiv.Job == "" {
		t.Fatal("Auftrag nicht begonnen:", err)
	}
	f.mu.Lock()
	f.dp.zustand = "COMPLETE"
	f.mu.Unlock()
	geladen := 0
	web.google.laden = &http.Client{Transport: rundreise(func(r *http.Request) (*http.Response, error) {
		geladen++
		if !strings.Contains(r.URL.RawQuery, "Signature=abc") {
			t.Error("Archiv ohne signierte Adresse angefragt:", r.URL)
		}
		return nil, errors.New("Netz weg")
	})}
	for i := 1; i <= googleAktivMaxVersuche; i++ {
		err := web.google.AktivHolen(ctx)
		if err == nil {
			t.Fatal("Fehler erwartet")
		}
		for _, geheim := range []string{"Signature", "abc", "/archiv/", "https://"} {
			if strings.Contains(err.Error(), geheim) {
				t.Fatalf("Fehlertext nennt die signierte Adresse (%q): %v", geheim, err)
			}
		}
		if a := sp.Google().Aktiv; a.Job == "" || a.Versuche != i {
			t.Fatalf("Versuch %d: Auftrag %q, gezählt %d", i, a.Job, a.Versuche)
		}
	}
	if roh := jsonText(aktivAntwort(t, h)); strings.Contains(roh, "Signature") || strings.Contains(roh, "/archiv/") {
		t.Fatal("signierte Adresse in der Oberfläche:", roh)
	}
	if err := web.google.AktivHolen(ctx); err == nil {
		t.Fatal("Fehler erwartet")
	}
	a := sp.Google().Aktiv
	if a.Job != "" || a.Versuche != 0 || a.RefreshToken == "" || !a.Geholt.IsZero() {
		t.Fatalf("Auftrag nach %d Versuchen nicht aufgegeben: %+v", googleAktivMaxVersuche+1, a)
	}
	// Danach wartet Riegel wie nach jedem Abruf bis zum nächsten Tag.
	if err := web.google.AktivHolen(ctx); err != nil || geladen != googleAktivMaxVersuche+1 || len(f.dp.starts) != 1 {
		t.Fatalf("nach dem Aufgeben: %v, %d Ladeversuche, %d Aufträge", err, geladen, len(f.dp.starts))
	}
}

// Ein Abbruch beim Beenden von Riegel zählt nicht als Versuch.
func TestGoogleAktivAbbruchZaehltNicht(t *testing.T) {
	sp, web, h, f := googleAktivTestWeb(t)
	if c, j := googleAktivVerbindenTest(t, h, f); c != 200 {
		t.Fatal(c, j)
	}
	if err := web.google.AktivHolen(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.dp.zustand = "COMPLETE"
	f.mu.Unlock()
	ctx, abbrechen := context.WithCancel(context.Background())
	web.google.laden = &http.Client{Transport: rundreise(func(r *http.Request) (*http.Response, error) {
		abbrechen()
		return nil, r.Context().Err()
	})}
	if err := web.google.AktivHolen(ctx); err == nil {
		t.Fatal("Fehler erwartet")
	}
	if a := sp.Google().Aktiv; a.Job == "" || a.Versuche != 0 {
		t.Fatalf("Abbruch gezählt: %+v", a)
	}
}

// Die signierte Adresse eines Archivs steht in keinem Fehlertext, auch nicht bei einem echten
// Verbindungsfehler.
func TestGoogleAktivFehlerOhneAdresse(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g := NeuesGoogleDrive(sp, NeuerVerlauf(sp))
	g.laden = &http.Client{Timeout: 5 * time.Second}
	_, _, err = g.aktivLaden(context.Background(), []string{"https://127.0.0.1:1/archiv.zip?X-Goog-Signature=GEHEIM123"}, googleAktivRessourcen)
	if err == nil {
		t.Fatal("Fehler erwartet")
	}
	for _, geheim := range []string{"GEHEIM123", "X-Goog-Signature", "archiv.zip", "https://"} {
		if strings.Contains(err.Error(), geheim) {
			t.Fatalf("Fehlertext nennt die signierte Adresse (%q): %v", geheim, err)
		}
	}
}
