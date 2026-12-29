package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sicherungTestPasswort = "sicherung-test-passwort"

// sicherungTestbestand richtet Riegel ein: Passwort, Schlüssel, eine erweiterte Sperre, ein Gerät
// und ein Tag Verlauf.
func sicherungTestbestand(t *testing.T, sp *Speicher) (schluessel, tag string) {
	t.Helper()
	schluessel, err := NeuerSchluessel()
	if err != nil {
		t.Fatal(err)
	}
	hash, err := HashSchluessel(schluessel)
	if err != nil {
		t.Fatal(err)
	}
	passwort, err := HashPasswort(sicherungTestPasswort)
	if err != nil {
		t.Fatal(err)
	}
	if err := sp.SetzeHash(hash); err != nil {
		t.Fatal(err)
	}
	if err := sp.SetzeKonto(Konto{PasswortHash: passwort, Erstellt: time.Now()}, false); err != nil {
		t.Fatal(err)
	}
	sp.mu.Lock()
	sp.z.Eintraege = []Eintrag{{ID: "regel1", UrsprungID: "regel1", Art: "domain", Wert: "gesperrt.example", Subdomains: true,
		Schutz: "key", SchluesselRef: "master", Aktiv: true}}
	sp.z.DoH = &DoHEinstellung{Geraete: []DoHGeraet{{ID: "geraet1", Name: "Testhandy", Art: "ios", Token: "geheime-testadresse"}}}
	sp.z.Verlauf = &VerlaufEinstellung{An: true, Monate: 6}
	sp.z.Stand = 7
	err = sp.sichern()
	sp.neuAufbauen()
	sp.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	tag = time.Now().AddDate(0, 0, -1).Format(verlaufTagFormat)
	if err := os.MkdirAll(filepath.Join(sp.Ordner(), "verlauf"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sp.Ordner(), "verlauf", tag+".jsonl"), []byte("{\"w\":\"besucht.example\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return schluessel, tag
}

func sicherungTestSpeicher(t *testing.T) *Speicher {
	t.Helper()
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return sp
}

func ordnerNamen(t *testing.T, ordner string) string {
	t.Helper()
	e, err := os.ReadDir(ordner)
	if err != nil {
		t.Fatal(err)
	}
	var n []string
	for _, x := range e {
		n = append(n, x.Name())
	}
	return strings.Join(n, " ")
}

// Herunterladen, auf einem frischen Rechner hochladen, neu starten: Alles ist wieder da.
func TestSicherungAufFrischemRechnerUebernehmen(t *testing.T) {
	alt, wAlt, hAlt := lokaleSitzungTest(t)
	schluessel, tag := sicherungTestbestand(t, alt)
	wAlt.verlauf = NeuerVerlauf(alt)
	if err := alt.LokaleAgentKopplung(filepath.Join(alt.Ordner(), kopplungDatei), "http://127.0.0.1:8053"); err != nil {
		t.Fatal(err)
	}
	sitzung := lokalAnfrage(t, hAlt, "POST", "/api/lokal/sitzung", struct{}{}, nil, nil).Result().Cookies()
	if r := lokalAnfrage(t, hAlt, "POST", "/api/sicherung", map[string]string{"passwort": sicherungTestPasswort}, nil, nil); r.Code != 401 {
		t.Fatalf("Ohne Anmeldung: %d", r.Code)
	}
	if r := lokalAnfrage(t, hAlt, "POST", "/api/sicherung", map[string]string{"passwort": "falsches-passwort"}, sitzung, nil); r.Code != 403 {
		t.Fatalf("Falsches Passwort: %d", r.Code)
	}
	clear(wAlt.anmeldeFehl)
	r := lokalAnfrage(t, hAlt, "POST", "/api/sicherung", map[string]string{"passwort": sicherungTestPasswort}, sitzung, nil)
	if r.Code != 200 || !strings.Contains(r.Header().Get("Content-Disposition"), ".riegel") {
		t.Fatalf("Herunterladen: %d %s", r.Code, r.Body)
	}
	datei := r.Body.Bytes()
	for _, geheim := range []string{"geheime-testadresse", "gesperrt.example", "besucht.example", "argon2id"} {
		if bytes.Contains(datei, []byte(geheim)) {
			t.Fatalf("%q steht lesbar in der Datei", geheim)
		}
	}

	neu, wNeu, hNeu := lokaleSitzungTest(t)
	neustarts := 0
	wNeu.neustart = func() { neustarts++ }
	frisch := lokalAnfrage(t, hNeu, "POST", "/api/lokal/sitzung", struct{}{}, nil, nil).Result().Cookies()
	hoch := func(d []byte, passwort string, cookies []*http.Cookie) *httptest.ResponseRecorder {
		return lokalAnfrage(t, hNeu, "POST", uebernehmenPfad, map[string]any{"datei": d, "passwort": passwort}, cookies, nil)
	}
	if r := hoch(datei, sicherungTestPasswort, nil); r.Code != 401 {
		t.Fatalf("Hochladen ohne Anmeldung: %d", r.Code)
	}
	if r := hoch(datei, "falsches-passwort", frisch); r.Code != 422 || neustarts != 0 {
		t.Fatalf("Falsches Passwort: %d", r.Code)
	}
	if n := ordnerNamen(t, neu.Ordner()); n != "sainfra.json" {
		t.Fatalf("Reste nach einem Fehler: %s", n)
	}
	if r := hoch(datei, sicherungTestPasswort, frisch); r.Code != 200 || neustarts != 1 {
		t.Fatalf("Übernehmen: %d %s", r.Code, r.Body)
	}
	if neu.Eingerichtet() {
		t.Fatal("Die Daten wechseln erst beim Neustart")
	}

	if fertig, err := vollendeUebernahme(neu.Ordner()); err != nil || !fertig {
		t.Fatal(fertig, err)
	}
	danach, err := LadeSpeicher(neu.Ordner())
	if err != nil {
		t.Fatal(err)
	}
	if n := ordnerNamen(t, neu.Ordner()); n != "lokal-agent.json sainfra.json verlauf" {
		t.Fatalf("Datenordner: %s", n)
	}
	if e := danach.Eintraege(); len(e) != 1 || e[0].Wert != "gesperrt.example" || e[0].Schutz != "key" {
		t.Fatalf("Sperren: %+v", e)
	}
	if g := danach.z.DoH.Geraete; len(g) != 1 || g[0].Token != "geheime-testadresse" {
		t.Fatalf("Geräte: %+v", g)
	}
	if ok, _ := PruefeSchluessel(schluessel, danach.MasterHash()); !ok {
		t.Fatal("Der Einrichtungsschlüssel gilt nicht mehr")
	}
	k, _ := danach.Konto()
	if ok, _ := PruefePasswort(sicherungTestPasswort, k.PasswortHash); !ok {
		t.Fatal("Das Passwort gilt nicht mehr")
	}
	if danach.OeffentlicherSchluessel() != alt.OeffentlicherSchluessel() {
		t.Fatal("Signaturschlüssel verloren")
	}
	if len(danach.z.Sitzungen) != 0 {
		t.Fatal("Alte Anmeldungen gelten weiter")
	}
	if b, err := os.ReadFile(filepath.Join(neu.Ordner(), "verlauf", tag+".jsonl")); err != nil || !strings.Contains(string(b), "besucht.example") {
		t.Fatalf("Verlauf: %q %v", b, err)
	}
	if fertig, err := vollendeUebernahme(neu.Ordner()); err != nil || fertig {
		t.Fatal("Ein weiterer Start übernimmt noch einmal", fertig, err)
	}
}

// Ist Riegel schon eingerichtet, höbe eine ältere Sicherung sonst erweiterte Sperren auf.
func TestSicherungBrauchtEinrichtungsschluessel(t *testing.T) {
	sp, w, h := lokaleSitzungTest(t)
	schluessel, _ := sicherungTestbestand(t, sp)
	datei, err := ErstelleSicherung(sp, nil, sicherungTestPasswort, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	sp.mu.Lock()
	sp.z.Stand = 40
	sp.mu.Unlock()
	sitzung := lokalAnfrage(t, h, "POST", "/api/lokal/sitzung", struct{}{}, nil, nil).Result().Cookies()
	fremd, _ := NeuerSchluessel()
	for _, s := range []string{"", fremd} {
		clear(w.fehlversuch)
		if r := lokalAnfrage(t, h, "POST", uebernehmenPfad, map[string]any{"datei": datei, "passwort": sicherungTestPasswort, "schluessel": s}, sitzung, nil); r.Code != 403 {
			t.Fatalf("Schlüssel %q: %d", s, r.Code)
		}
	}
	if _, err := os.Stat(filepath.Join(sp.Ordner(), uebernahmeOrdner)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("Ohne Schlüssel bereitgelegt")
	}
	clear(w.fehlversuch)
	if r := lokalAnfrage(t, h, "POST", uebernehmenPfad, map[string]any{"datei": datei, "passwort": sicherungTestPasswort, "schluessel": schluessel}, sitzung, nil); r.Code != 200 {
		t.Fatalf("Mit Schlüssel: %d %s", r.Code, r.Body)
	}
	if _, err := vollendeUebernahme(sp.Ordner()); err != nil {
		t.Fatal(err)
	}
	danach, err := LadeSpeicher(sp.Ordner())
	if err != nil {
		t.Fatal(err)
	}
	if danach.Stand() != 41 {
		t.Fatalf("Stand %d: Der Agent lehnt ältere Listen ab", danach.Stand())
	}
}

func TestSicherungOhnePasswort(t *testing.T) {
	sp, _, h := lokaleSitzungTest(t)
	sitzung := lokalAnfrage(t, h, "POST", "/api/lokal/sitzung", struct{}{}, nil, nil).Result().Cookies()
	if err := sp.SetzeHash("x"); err != nil {
		t.Fatal(err)
	}
	if r := lokalAnfrage(t, h, "POST", "/api/sicherung", map[string]string{"passwort": ""}, sitzung, nil); r.Code != http.StatusConflict {
		t.Fatalf("Ohne festgelegtes Passwort: %d", r.Code)
	}
}

func TestSicherungBeschaedigtOderZuNeu(t *testing.T) {
	sp := sicherungTestSpeicher(t)
	sicherungTestbestand(t, sp)
	datei, err := ErstelleSicherung(sp, nil, sicherungTestPasswort, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	neuer := bytes.Replace(datei, []byte(`"version":"`+version+`"`), []byte(`"version":"99.0.0"`), 1)
	kopf := bytes.Replace(datei, []byte(`"version":"`+version+`"`), []byte(`"version":"5.0.0"`), 1)
	gekippt := bytes.Clone(datei)
	gekippt[len(gekippt)-20] ^= 1
	ziel := sicherungTestSpeicher(t)
	for name, f := range map[string]struct {
		datei []byte
		text  string
	}{
		"leer":           {nil, "keine Sicherung"},
		"fremde Datei":   {[]byte("{}\nHallo"), "keine Sicherung"},
		"neuere Version": {neuer, "zuerst Riegel aktualisieren"},
		"anderer Kopf":   {kopf, "beschädigt"},
		"abgeschnitten":  {datei[:len(datei)-1], "beschädigt"},
		"gekippt":        {gekippt, "beschädigt"},
	} {
		if err := legeUebernahmeBereit(ziel, f.datei, sicherungTestPasswort); err == nil || !strings.Contains(err.Error(), f.text) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := ordnerNamen(t, ziel.Ordner()); n != "sainfra.json" {
		t.Fatalf("Reste: %s", n)
	}
}

func TestSicherungNurBekannteDateien(t *testing.T) {
	for _, name := range []string{"../sainfra.json", "/etc/passwd", "verlauf/../sainfra.json", "sainfra.log", "verlauf/2026-01-01.txt", `verlauf\2026-01-01.jsonl`, "uebernahme/sainfra.json"} {
		var b bytes.Buffer
		gz := gzip.NewWriter(&b)
		tw := tar.NewWriter(gz)
		_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Size: 1})
		_, _ = tw.Write([]byte("x"))
		_ = tw.Close()
		_ = gz.Close()
		if err := entpackeSicherung(b.Bytes(), t.TempDir()); !errors.Is(err, errSicherungUngueltig) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Bricht der Austausch ab, macht der nächste Start mit dem Rest weiter.
func TestUebernahmeNachAbbruchFortsetzen(t *testing.T) {
	alt := sicherungTestSpeicher(t)
	_, tag := sicherungTestbestand(t, alt)
	v := NeuerVerlauf(alt)
	datei, err := ErstelleSicherung(alt, v, sicherungTestPasswort, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	neu := sicherungTestSpeicher(t)
	if err := legeUebernahmeBereit(neu, datei, sicherungTestPasswort); err != nil {
		t.Fatal(err)
	}
	// Stromausfall, nachdem der Verlauf schon am Ziel war.
	if err := os.Rename(filepath.Join(neu.Ordner(), uebernahmeOrdner, "verlauf"), filepath.Join(neu.Ordner(), "verlauf")); err != nil {
		t.Fatal(err)
	}
	if fertig, err := vollendeUebernahme(neu.Ordner()); err != nil || !fertig {
		t.Fatal(fertig, err)
	}
	danach, err := LadeSpeicher(neu.Ordner())
	if err != nil || len(danach.Eintraege()) != 1 {
		t.Fatal("Sperren fehlen", err)
	}
	if _, err := os.Stat(filepath.Join(neu.Ordner(), "verlauf", tag+".jsonl")); err != nil {
		t.Fatal(err)
	}
}

func TestVersionNeuer(t *testing.T) {
	for _, f := range []struct {
		a, b string
		neu  bool
	}{{"5.4.0", "5.4.0", false}, {"5.10.0", "5.9.9", true}, {"5.4.0", "5.10.0", false}, {"6.0.0", "5.4.0-dev", true}, {"5.4.0-dev", "5.4.0", false}, {"", "5.4.0", false}} {
		if versionNeuer(f.a, f.b) != f.neu {
			t.Errorf("versionNeuer(%q, %q)", f.a, f.b)
		}
	}
}

// Nach dem Übernehmen einer Sicherung schreibt der Webfilter eine andere Kopplung. Der laufende
// Agent wechselt von selbst zu ihr, auch mit einer Liste im Zwischenspeicher.
func TestAgentFolgtNeuerKopplung(t *testing.T) {
	zentrale := func(wert string) (*Speicher, string) {
		sp := sicherungTestSpeicher(t)
		sp.mu.Lock()
		sp.z.Eintraege = []Eintrag{{ID: "r", UrsprungID: "r", Art: "domain", Wert: wert, Schutz: "normal", Aktiv: true}}
		sp.z.Stand = 5
		sp.neuAufbauen()
		sp.mu.Unlock()
		w := NeuesWeb(sp, NeuerDNSFilter(sp, nil), nil)
		srv := httptest.NewServer(w.Handler())
		t.Cleanup(srv.Close)
		w.localHost = strings.TrimPrefix(srv.URL, "http://")
		return sp, srv.URL
	}
	erste, ersteURL := zentrale("erste.example")
	zweite, zweiteURL := zentrale("zweite.example")
	ordner := t.TempDir()
	kopplung, hosts := filepath.Join(ordner, kopplungDatei), filepath.Join(ordner, "hosts")
	if err := os.WriteFile(hosts, []byte("127.0.0.1 localhost\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := erste.LokaleAgentKopplung(kopplung, ersteURL); err != nil {
		t.Fatal(err)
	}
	warte := func(name string) {
		t.Helper()
		for ende := time.Now().Add(15 * time.Second); time.Now().Before(ende); time.Sleep(20 * time.Millisecond) {
			if b, _ := os.ReadFile(hosts); strings.Contains(string(b), name) {
				return
			}
		}
		b, _ := os.ReadFile(hosts)
		t.Fatalf("%s fehlt in der Hosts-Datei: %s", name, b)
	}
	ctx, stop := context.WithCancel(context.Background())
	fertig := make(chan error, 1)
	go func() {
		fertig <- starteAgent(ctx, agentOptionen{hostsDatei: hosts, daten: filepath.Join(ordner, "agent"), kopplung: kopplung,
			kopplungFolgen: true, intervall: time.Hour, takt: 20 * time.Millisecond})
	}()
	warte("erste.example")
	if err := zweite.LokaleAgentKopplung(kopplung, zweiteURL); err != nil {
		t.Fatal(err)
	}
	warte("zweite.example")
	stop()
	if err := <-fertig; err != nil {
		t.Fatal(err)
	}
	var k BrowserKonfig
	if b, err := os.ReadFile(filepath.Join(ordner, "agent", "geraet-v2.json")); err != nil || json.Unmarshal(b, &k) != nil || k.URL != zweiteURL {
		t.Fatalf("Gespeicherte Kopplung: %+v %v", k, err)
	}
}
