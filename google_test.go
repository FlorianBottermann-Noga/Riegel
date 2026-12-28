package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
)

const (
	testGoogleClient     = "123456789012-abcdefghijklmnop0123456789.apps.googleusercontent.com"
	testGoogleSchluessel = "GOCSPX-geheimer_Schluessel-1"
)

type fakeDatei struct {
	name, typ, inhalt string
	eltern            []string
	papierkorb        bool
	uploads           int
}

// fakeGoogle bildet die Teile von OAuth und Drive nach, die Riegel benutzt.
type fakeGoogle struct {
	mu         sync.Mutex
	srv        *httptest.Server
	challenge  string // aus der Anmeldeadresse, prüft code_verifier
	code       string
	bereich    string // Antwort auf den Code-Tausch
	ohneToken  bool   // kein Refresh-Token liefern
	refresh    map[string]bool
	zugang     map[string]bool
	dateien    map[string]*fakeDatei
	n          int
	widerrufen []string
	apiAus     bool // Drive API nicht aktiviert
	dp         fakePortability
}

func neuesFakeGoogle(t *testing.T) *fakeGoogle {
	f := &fakeGoogle{bereich: googleBereich, refresh: map[string]bool{}, zugang: map[string]bool{}, dateien: map[string]*fakeDatei{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.bedienen))
	t.Cleanup(f.srv.Close)
	alt := []string{googleAnmeldeURL, googleTokenURL, googleWiderrufURL, googleDriveURL, googleUploadURL, googlePortabilityURL}
	googleAnmeldeURL, googleTokenURL, googleWiderrufURL = f.srv.URL+"/auth", f.srv.URL+"/token", f.srv.URL+"/revoke"
	googleDriveURL, googleUploadURL, googlePortabilityURL = f.srv.URL+"/drive/v3", f.srv.URL+"/upload/drive/v3", f.srv.URL+"/dp/v1"
	t.Cleanup(func() {
		googleAnmeldeURL, googleTokenURL, googleWiderrufURL, googleDriveURL, googleUploadURL, googlePortabilityURL = alt[0], alt[1], alt[2], alt[3], alt[4], alt[5]
	})
	return f
}

func (f *fakeGoogle) fehler(rw http.ResponseWriter, code int, grund string) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(code)
	_ = json.NewEncoder(rw).Encode(map[string]any{"error": map[string]any{"code": code, "message": grund, "errors": []map[string]string{{"reason": grund}}}})
}

func (f *fakeGoogle) neueID() string { f.n++; return fmt.Sprintf("id%d", f.n) }

func (f *fakeGoogle) bedienen(rw http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := r.URL.Path
	rw.Header().Set("Content-Type", "application/json")
	switch {
	case p == "/token":
		_ = r.ParseForm()
		if r.PostForm.Get("client_id") != testGoogleClient || r.PostForm.Get("client_secret") != testGoogleSchluessel {
			rw.WriteHeader(401)
			_, _ = io.WriteString(rw, `{"error":"invalid_client"}`)
			return
		}
		switch r.PostForm.Get("grant_type") {
		case "authorization_code":
			sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
			if r.PostForm.Get("code") != f.code || base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge ||
				r.PostForm.Get("redirect_uri") != "http://127.0.0.1:8053/" {
				rw.WriteHeader(400)
				_, _ = io.WriteString(rw, `{"error":"invalid_grant"}`)
				return
			}
			rt, at := "refresh-1", "zugang-1"
			a := map[string]any{"expires_in": 3599, "scope": f.bereich}
			if strings.Contains(f.bereich, "dataportability") {
				rt, at = "refresh-a", "zugang-a"
				if f.dp.endet > 0 {
					a["refresh_token_expires_in"] = f.dp.endet
				}
			}
			a["access_token"] = at
			if !f.ohneToken {
				a["refresh_token"] = rt
				f.refresh[rt] = true
			}
			f.zugang[at] = true
			_ = json.NewEncoder(rw).Encode(a)
		case "refresh_token":
			if !f.refresh[r.PostForm.Get("refresh_token")] {
				rw.WriteHeader(400)
				_, _ = io.WriteString(rw, `{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`)
				return
			}
			if r.PostForm.Get("refresh_token") == "refresh-a" {
				f.zugang["zugang-a2"] = true
				_ = json.NewEncoder(rw).Encode(map[string]any{"access_token": "zugang-a2", "expires_in": 3599})
				return
			}
			f.zugang["zugang-2"] = true
			_ = json.NewEncoder(rw).Encode(map[string]any{"access_token": "zugang-2", "expires_in": 3599, "scope": googleBereich})
		}
		return
	case p == "/revoke":
		_ = r.ParseForm()
		f.widerrufen = append(f.widerrufen, r.PostForm.Get("token"))
		delete(f.refresh, r.PostForm.Get("token"))
		return
	}
	if !f.zugang[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")] {
		f.fehler(rw, 401, "authError")
		return
	}
	if f.apiAus {
		f.fehler(rw, 403, "accessNotConfigured")
		return
	}
	if strings.HasPrefix(p, "/dp/v1/") {
		f.portability(rw, r, strings.TrimPrefix(p, "/dp/v1/"))
		return
	}
	id := ""
	if i := strings.Index(p, "/files/"); i >= 0 {
		id = p[i+len("/files/"):]
	}
	d := f.dateien[id]
	switch {
	case p == "/drive/v3/about":
		_, _ = io.WriteString(rw, `{"user":{"emailAddress":"ich@example.org"}}`)
	case r.Method == "POST" && p == "/drive/v3/files":
		var m map[string]string
		_ = json.NewDecoder(r.Body).Decode(&m)
		id := f.neueID()
		f.dateien[id] = &fakeDatei{name: m["name"], typ: m["mimeType"]}
		_ = json.NewEncoder(rw).Encode(map[string]string{"id": id})
	case d == nil && id != "":
		f.fehler(rw, 404, "notFound")
	case r.Method == "GET" && strings.HasPrefix(p, "/drive/v3/files/"):
		_ = json.NewEncoder(rw).Encode(map[string]any{"id": id, "name": d.name, "trashed": d.papierkorb})
	case r.Method == "PATCH" && strings.HasPrefix(p, "/drive/v3/files/"):
		var m map[string]string
		_ = json.NewDecoder(r.Body).Decode(&m)
		d.name = m["name"]
		_ = json.NewEncoder(rw).Encode(map[string]string{"id": id})
	case r.Method == "DELETE":
		delete(f.dateien, id)
		rw.WriteHeader(204)
	case r.Method == "PATCH" && strings.HasPrefix(p, "/upload/drive/v3/files/"):
		b, _ := io.ReadAll(r.Body)
		d.inhalt = string(b)
		d.uploads++
		_ = json.NewEncoder(rw).Encode(map[string]any{"id": id, "trashed": d.papierkorb})
	case r.Method == "POST" && p == "/upload/drive/v3/files":
		_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		mr := multipart.NewReader(r.Body, params["boundary"])
		teil, _ := mr.NextPart()
		var m struct {
			Name    string   `json:"name"`
			Parents []string `json:"parents"`
		}
		_ = json.NewDecoder(teil).Decode(&m)
		teil, _ = mr.NextPart()
		b, _ := io.ReadAll(teil)
		id := f.neueID()
		f.dateien[id] = &fakeDatei{name: m.Name, eltern: m.Parents, inhalt: string(b), uploads: 1}
		_ = json.NewEncoder(rw).Encode(map[string]string{"id": id})
	default:
		f.fehler(rw, 400, "badRequest")
	}
}

// inhalt liefert die Dateien im Ordner mit diesem Namen: Dateiname → Datei.
func (f *fakeGoogle) inhalt(ordner string) (string, map[string]*fakeDatei) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, d := range f.dateien {
		if d.typ == googleOrdnerTyp && d.name == ordner && !d.papierkorb {
			drin := map[string]*fakeDatei{}
			for _, x := range f.dateien {
				if len(x.eltern) == 1 && x.eltern[0] == id {
					c := *x
					drin[x.name] = &c
				}
			}
			return id, drin
		}
	}
	return "", nil
}

func googleTestWeb(t *testing.T) (*Speicher, *Web, http.Handler, *fakeGoogle) {
	t.Helper()
	f := neuesFakeGoogle(t)
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	glasLeeren()
	web := NeuesWeb(sp, NeuerDNSFilter(sp, nil), nil)
	web.verlauf = NeuerVerlauf(sp)
	web.google = NeuesGoogleDrive(sp, web.verlauf)
	h := web.Handler()
	einrichten(t, h)
	glasMu.Lock()
	glasAnsicht = "" // Google braucht keine geschützte Ansicht
	glasMu.Unlock()
	return sp, web, h, f
}

func googleVerbindenTest(t *testing.T, h http.Handler, f *fakeGoogle) url.Values {
	t.Helper()
	c, j := anfrage(t, h, "POST", "/api/google/verbinden", map[string]string{"passwort": testPasswort}, nil)
	if c != 200 {
		t.Fatal("Verbinden:", c, j)
	}
	u, err := url.Parse(j["url"].(string))
	if err != nil || !strings.HasPrefix(j["url"].(string), googleAnmeldeURL+"?") {
		t.Fatal("Anmeldeadresse:", j["url"], err)
	}
	q := u.Query()
	f.mu.Lock()
	f.challenge, f.code = q.Get("code_challenge"), "code-"+q.Get("state")[:6]
	f.mu.Unlock()
	return q
}

func TestGoogleKopplung(t *testing.T) {
	sp, web, h, f := googleTestWeb(t)

	if c, j := anfrage(t, h, "GET", "/api/google", nil, nil); c != 200 || j["zugang"] != false || j["verbunden"] != false || j["ordner"] != "Verlauf" {
		t.Fatal(c, j)
	}
	if c, _ := anfrage(t, h, "POST", "/api/google/verbinden", map[string]string{"passwort": testPasswort}, nil); c != 409 {
		t.Fatal("Verbinden ohne Zugang:", c)
	}
	for _, falsch := range []map[string]string{
		{"client_id": "123", "client_secret": testGoogleSchluessel},
		{"client_id": testGoogleClient, "client_secret": "kurz"},
		{"client_id": testGoogleClient + "\n", "client_secret": "mit leerzeichen drin"},
	} {
		if c, _ := anfrage(t, h, "POST", "/api/google/zugang", falsch, nil); c != 400 {
			t.Fatal("ungültiger Zugang angenommen:", falsch, c)
		}
	}
	if c, j := anfrage(t, h, "POST", "/api/google/zugang", map[string]string{"client_id": " " + testGoogleClient + " ", "client_secret": testGoogleSchluessel}, nil); c != 200 || j["zugang"] != true || j["client_id"] != testGoogleClient {
		t.Fatal(c, j)
	}

	// Verbinden verlangt das Passwort.
	if c, _ := anfrage(t, h, "POST", "/api/google/verbinden", map[string]string{"passwort": "falsch"}, nil); c != 403 {
		t.Fatal("falsches Passwort angenommen:", c)
	}
	web.anmeldeMu.Lock()
	clear(web.anmeldeFehl) // Bremse nach dem Fehlversuch
	web.anmeldeMu.Unlock()
	q := googleVerbindenTest(t, h, f)
	soll := map[string]string{
		"client_id": testGoogleClient, "redirect_uri": "http://127.0.0.1:8053/", "response_type": "code",
		"scope": googleBereich, "code_challenge_method": "S256", "access_type": "offline", "prompt": "consent",
	}
	for k, v := range soll {
		if q.Get(k) != v {
			t.Fatalf("%s = %q, erwartet %q", k, q.Get(k), v)
		}
	}
	if len(q.Get("state")) < 32 || len(q.Get("code_challenge")) != 43 {
		t.Fatal("state oder Prüfwert zu kurz:", q)
	}

	// Ein fremder state ändert nichts; der echte bleibt gültig.
	if c, _ := anfrage(t, h, "POST", "/api/google/rueckruf", map[string]string{"state": "fremd", "code": f.code}, nil); c != 400 {
		t.Fatal("fremder state angenommen:", c)
	}
	// Ohne Häkchen für Google Drive: abgelehnt, und der state ist verbraucht.
	f.mu.Lock()
	f.bereich = "openid"
	f.mu.Unlock()
	if c, j := anfrage(t, h, "POST", "/api/google/rueckruf", map[string]string{"state": q.Get("state"), "code": f.code}, nil); c != 502 || !strings.Contains(j["fehler"].(string), "Google Drive erlauben") {
		t.Fatal("ohne Drive-Bereich:", c, j)
	}
	if c, _ := anfrage(t, h, "POST", "/api/google/rueckruf", map[string]string{"state": q.Get("state"), "code": f.code}, nil); c != 400 {
		t.Fatal("state zweimal benutzt:", c)
	}
	// Abgebrochen bei Google.
	q = googleVerbindenTest(t, h, f)
	if c, j := anfrage(t, h, "POST", "/api/google/rueckruf", map[string]string{"state": q.Get("state"), "fehler": "access_denied"}, nil); c != 400 || !strings.Contains(j["fehler"].(string), "abgebrochen") {
		t.Fatal(c, j)
	}

	f.mu.Lock()
	f.bereich = "openid " + googleBereich
	f.mu.Unlock()
	q = googleVerbindenTest(t, h, f)
	c, j := anfrage(t, h, "POST", "/api/google/rueckruf", map[string]string{"state": q.Get("state"), "code": f.code}, nil)
	if c != 200 || j["verbunden"] != true || j["konto"] != "ich@example.org" {
		t.Fatal("Verbinden:", c, j)
	}
	if e := sp.Google(); e.RefreshToken != "refresh-1" || e.Schluessel != testGoogleSchluessel {
		t.Fatal("nicht gespeichert:", e.Konto)
	}
	// Die Oberfläche bekommt weder Schlüssel noch Token.
	r := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/google", nil)
	req.Host, req.RemoteAddr = "127.0.0.1:8053", "127.0.0.1:1"
	glasMu.Lock()
	for n, v := range glas {
		req.AddCookie(&http.Cookie{Name: n, Value: v})
	}
	glasMu.Unlock()
	h.ServeHTTP(r, req)
	if roh := r.Body.String(); r.Code != 200 || strings.Contains(roh, testGoogleSchluessel) || strings.Contains(roh, "refresh-1") || strings.Contains(roh, "zugang-1") {
		t.Fatal("Geheimnis in der Antwort:", r.Code, roh)
	}
	if c, _ := anfrage(t, h, "POST", "/api/google/zugang", map[string]string{"client_id": testGoogleClient, "client_secret": testGoogleSchluessel}, nil); c != 409 {
		t.Fatal("Zugang trotz Verbindung geändert:", c)
	}

	// Hochladen: Ordner anlegen, heute mit dem Verlauf.
	if err := sp.SetzeVerlaufEinstellungen(VerlaufEinstellung{An: true, Monate: 3}); err != nil {
		t.Fatal(err)
	}
	web.verlauf.Anwenden()
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error {
		e.Geraete = []DoHGeraet{{ID: "g1", Name: "iPhone Test", Token: "geheim-token-1", Erstellt: time.Now().UTC()}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	web.verlauf.Anfrage("g1", "www.example.org.", dns.TypeA, false, false, false)
	ctx := context.Background()
	if err := web.google.Abgleichen(ctx); err != nil {
		t.Fatal(err)
	}
	heute := googleDateiName(verlaufTag(time.Now()))
	ordnerID, drin := f.inhalt("Verlauf")
	if ordnerID == "" || len(drin) != 1 || !strings.Contains(drin[heute].inhalt, "\texample.org\t") || !strings.Contains(drin[heute].inhalt, "\tiPhone Test\t") {
		t.Fatal("nach dem ersten Abgleich:", ordnerID, drin)
	}
	if strings.Contains(drin[heute].inhalt, "geheim-token") {
		t.Fatal("Zugangsadresse des Geräts in Google Drive")
	}
	if c, j := anfrage(t, h, "GET", "/api/google", nil, nil); j["ordner_url"] != "https://drive.google.com/drive/folders/"+ordnerID || j["dateien"] != float64(1) || j["zuletzt"] == nil || j["fehler"] != "" {
		t.Fatal(c, j)
	}

	// Ein älterer Tag kommt dazu; unverändert lädt er kein zweites Mal hoch, heute schon.
	jetzt := time.Now()
	alt := verlaufTag(jetzt.AddDate(0, 0, -5))
	zeile := `{"g":"g1","w":"wikipedia.org","von":"` + jetzt.AddDate(0, 0, -5).Format(time.RFC3339) + `","bis":"` + jetzt.AddDate(0, 0, -5).Add(time.Minute).Format(time.RFC3339) + `","n":2}` + "\n"
	if err := os.MkdirAll(web.verlauf.ordner, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(web.verlauf.datei(alt), []byte(zeile), 0o600); err != nil {
		t.Fatal(err)
	}
	stand := time.Now().Add(-time.Hour)
	_ = os.Chtimes(web.verlauf.datei(alt), stand, stand)
	for range 2 {
		if err := web.google.Abgleichen(ctx); err != nil {
			t.Fatal(err)
		}
	}
	_, drin = f.inhalt("Verlauf")
	if d := drin[googleDateiName(alt)]; d == nil || d.uploads != 1 || !strings.Contains(d.inhalt, "vollstaendig\tja") || drin[heute].uploads != 3 {
		t.Fatal("älterer Tag:", d, drin[heute])
	}

	// Umbenennen über die Oberfläche benennt den Ordner in Google Drive um.
	if c, j := anfrage(t, h, "POST", "/api/google/ordner", map[string]string{"ordner": "Surfen"}, nil); c != 200 || j["ordner"] != "Surfen" {
		t.Fatal(c, j)
	}
	if c, _ := anfrage(t, h, "POST", "/api/google/ordner", map[string]string{"ordner": "a\nb"}, nil); c != 400 {
		t.Fatal("Steuerzeichen im Ordnernamen:", c)
	}
	if err := web.google.Abgleichen(ctx); err != nil {
		t.Fatal(err)
	}
	if id, _ := f.inhalt("Surfen"); id != ordnerID {
		t.Fatal("Ordner nicht umbenannt:", id)
	}

	// Liegt der Ordner im Papierkorb, entsteht ein neuer mit allen Tagen.
	f.mu.Lock()
	f.dateien[ordnerID].papierkorb = true
	f.mu.Unlock()
	if err := web.google.Abgleichen(ctx); err != nil {
		t.Fatal(err)
	}
	neuID, drin := f.inhalt("Surfen")
	if neuID == "" || neuID == ordnerID || len(drin) != 2 {
		t.Fatal("neuer Ordner:", neuID, drin)
	}

	// Eine in Google Drive gelöschte Datei entsteht neu.
	f.mu.Lock()
	for id, d := range f.dateien {
		if d.name == heute && len(d.eltern) == 1 && d.eltern[0] == neuID {
			delete(f.dateien, id)
		}
	}
	f.mu.Unlock()
	if err := web.google.Abgleichen(ctx); err != nil {
		t.Fatal(err)
	}
	if _, drin = f.inhalt("Surfen"); drin[heute] == nil {
		t.Fatal("gelöschte Datei nicht neu angelegt")
	}

	// Verlauf löschen: Ältere Tage verschwinden auch in Google Drive, heute bleibt leer stehen.
	if err := web.verlauf.Loeschen(); err != nil {
		t.Fatal(err)
	}
	if err := web.google.Abgleichen(ctx); err != nil {
		t.Fatal(err)
	}
	if _, drin = f.inhalt("Surfen"); len(drin) != 1 || drin[heute] == nil || strings.Contains(drin[heute].inhalt, "example.org") {
		t.Fatal("nach dem Löschen:", drin)
	}
	// Verlauf aus: Der leere heutige Tag verschwindet, Neues kommt nicht dazu.
	if err := sp.SetzeVerlaufEinstellungen(VerlaufEinstellung{An: false, Monate: 3}); err != nil {
		t.Fatal(err)
	}
	if err := web.google.Abgleichen(ctx); err != nil {
		t.Fatal(err)
	}
	if _, drin = f.inhalt("Surfen"); len(drin) != 0 {
		t.Fatal("Verlauf aus, aber noch Dateien:", drin)
	}

	// Trennen verlangt das Passwort und widerruft den Zugang.
	if c, _ := anfrage(t, h, "POST", "/api/google/trennen", map[string]string{"passwort": "falsch"}, nil); c != 403 {
		t.Fatal("Trennen mit falschem Passwort:", c)
	}
	web.anmeldeMu.Lock()
	clear(web.anmeldeFehl)
	web.anmeldeMu.Unlock()
	if c, j := anfrage(t, h, "POST", "/api/google/trennen", map[string]string{"passwort": testPasswort}, nil); c != 200 || j["verbunden"] != false || j["konto"] != "" {
		t.Fatal(c, j)
	}
	if e := sp.Google(); e.RefreshToken != "" || e.OrdnerID != neuID || e.ClientID != testGoogleClient {
		t.Fatal("nach dem Trennen:", e.OrdnerID)
	}
	for i := 0; ; i++ {
		f.mu.Lock()
		w := strings.Join(f.widerrufen, ",")
		f.mu.Unlock()
		if strings.Contains(w, "refresh-1") {
			break
		}
		if i > 100 {
			t.Fatal("nicht widerrufen:", w)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := web.google.Abgleichen(ctx); err != nil {
		t.Fatal("ohne Verbindung:", err)
	}
	if c, _ := anfrage(t, h, "POST", "/api/google/hochladen", map[string]any{}, nil); c != 409 {
		t.Fatal("Hochladen ohne Verbindung:", c)
	}
}

// Ohne Refresh-Token oder mit falschem Code bleibt Riegel getrennt.
func TestGoogleVerbindenScheitert(t *testing.T) {
	sp, _, h, f := googleTestWeb(t)
	if c, _ := anfrage(t, h, "POST", "/api/google/zugang", map[string]string{"client_id": testGoogleClient, "client_secret": testGoogleSchluessel}, nil); c != 200 {
		t.Fatal(c)
	}
	f.mu.Lock()
	f.ohneToken = true
	f.mu.Unlock()
	q := googleVerbindenTest(t, h, f)
	if c, j := anfrage(t, h, "POST", "/api/google/rueckruf", map[string]string{"state": q.Get("state"), "code": f.code}, nil); c != 502 || !strings.Contains(j["fehler"].(string), "dauerhaften") {
		t.Fatal(c, j)
	}
	q = googleVerbindenTest(t, h, f)
	if c, _ := anfrage(t, h, "POST", "/api/google/rueckruf", map[string]string{"state": q.Get("state"), "code": "falsch"}, nil); c != 502 {
		t.Fatal("falscher Code angenommen:", c)
	}
	if sp.Google().RefreshToken != "" {
		t.Fatal("trotz Fehler verbunden")
	}
}

// Widerruft Google den Zugang, meldet Riegel das und vergisst ihn; eine abgeschaltete Drive API
// erklärt die Oberfläche.
func TestGoogleAbgemeldet(t *testing.T) {
	sp, web, h, f := googleTestWeb(t)
	if _, err := sp.AendereGoogle(func(e *GoogleEinstellung) error {
		e.ClientID, e.Schluessel, e.RefreshToken, e.Konto = testGoogleClient, testGoogleSchluessel, "refresh-1", "ich@example.org"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.refresh["refresh-1"], f.apiAus = true, true
	f.mu.Unlock()
	if err := sp.SetzeVerlaufEinstellungen(VerlaufEinstellung{An: true, Monate: 3}); err != nil {
		t.Fatal(err)
	}
	if err := web.google.Abgleichen(context.Background()); err == nil {
		t.Fatal("Fehler erwartet")
	}
	// Warnung im Infobereich erst, wenn das Hochladen 6 Stunden scheitert.
	ctx := context.Background()
	if got := hinweisArten(web.hinweise(ctx, time.Now(), false)); got != "" {
		t.Fatal("Warnung nach einem Fehlschlag:", got)
	}
	if h := web.hinweise(ctx, time.Now().Add(googleWarnung+time.Minute), false); hinweisArten(h) != "google" || !strings.Contains(h[0].Text, "hochladen") || h[0].Ziel != "verlauf/einstellungen" {
		t.Fatal("keine Warnung nach 6 Stunden:", h)
	}
	if _, j := anfrage(t, h, "GET", "/api/google", nil, nil); !strings.Contains(j["fehler"].(string), "Drive API") || j["verbunden"] != true {
		t.Fatal(j)
	}
	f.mu.Lock()
	f.apiAus = false
	delete(f.refresh, "refresh-1")
	f.mu.Unlock()
	web.google.Vergessen() // sonst gilt das Zugangs-Token noch eine Stunde
	if err := web.google.Abgleichen(context.Background()); !errors.Is(err, errGoogleAbgemeldet) {
		t.Fatal(err)
	}
	if _, j := anfrage(t, h, "GET", "/api/google", nil, nil); j["verbunden"] != false || !strings.Contains(j["fehler"].(string), "neu verbinden") {
		t.Fatal(j)
	}
	// Von Google beendet: Der Infobereich warnt, auch nach einem Neustart, bis neu verbunden
	// oder getrennt wird.
	if h := web.hinweise(ctx, time.Now(), false); hinweisArten(h) != "google" || !strings.Contains(h[0].Text, "beendet") {
		t.Fatal("keine Warnung nach dem Ende der Verbindung:", h)
	}
	if sp.Google().Beendet.IsZero() {
		t.Fatal("Ende nicht gespeichert")
	}
	web.google.Vergessen() // wie nach einem Neustart
	if _, j := anfrage(t, h, "GET", "/api/google", nil, nil); !strings.Contains(j["fehler"].(string), "neu verbinden") {
		t.Fatal("nach dem Neustart:", j)
	}
	if c, _ := anfrage(t, h, "POST", "/api/google/trennen", map[string]string{"passwort": testPasswort}, nil); c != 200 {
		t.Fatal(c)
	}
	if got := hinweisArten(web.hinweise(ctx, time.Now(), false)); got != "" || !sp.Google().Beendet.IsZero() {
		t.Fatal("Warnung nach dem Trennen:", got)
	}
}

// Ist der Ordner mit dem Verlauf nicht lesbar, bricht der Abgleich ab. Er darf die Tage in
// Google Drive nicht für gelöscht halten und dort entfernen.
func TestGoogleAbgleichBeiLesefehler(t *testing.T) {
	sp, web, h, f := googleTestWeb(t)
	if _, err := sp.AendereGoogle(func(e *GoogleEinstellung) error {
		e.ClientID, e.Schluessel, e.RefreshToken, e.Konto = testGoogleClient, testGoogleSchluessel, "refresh-1", "ich@example.org"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.refresh["refresh-1"] = true
	f.mu.Unlock()
	if err := sp.SetzeVerlaufEinstellungen(VerlaufEinstellung{An: true, Monate: 3}); err != nil {
		t.Fatal(err)
	}
	web.verlauf.Anwenden()
	jetzt := time.Now()
	if err := os.MkdirAll(web.verlauf.ordner, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, zurueck := range []int{2, 5} {
		zeit := jetzt.AddDate(0, 0, -zurueck)
		zeile := `{"g":"g1","w":"wikipedia.org","von":"` + zeit.Format(time.RFC3339) + `","bis":"` + zeit.Add(time.Minute).Format(time.RFC3339) + `","n":2}` + "\n"
		if err := os.WriteFile(web.verlauf.datei(verlaufTag(zeit)), []byte(zeile), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	if err := web.google.Abgleichen(ctx); err != nil {
		t.Fatal(err)
	}
	_, vorher := f.inhalt("Verlauf")
	if len(vorher) != 3 || len(sp.Google().Dateien) != 3 {
		t.Fatalf("vor dem Lesefehler: %d Dateien in Google Drive, %d gemerkt", len(vorher), len(sp.Google().Dateien))
	}

	// Der Ordner ist nicht mehr lesbar: An seiner Stelle liegt eine Datei.
	weg := web.verlauf.ordner + ".weg"
	if err := os.Rename(web.verlauf.ordner, weg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(web.verlauf.ordner, []byte("kein Ordner"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := web.verlauf.TageGelesen(); err == nil {
		t.Fatal("Lesefehler nicht gemeldet")
	}
	if err := web.google.Abgleichen(ctx); !errors.Is(err, errVerlaufNichtLesbar) {
		t.Fatal("Abgleich bei nicht lesbarem Verlauf:", err)
	}
	if _, nachher := f.inhalt("Verlauf"); len(nachher) != 3 || len(sp.Google().Dateien) != 3 {
		t.Fatalf("nach dem Lesefehler: %d Dateien in Google Drive, %d gemerkt", len(nachher), len(sp.Google().Dateien))
	}
	if _, j := anfrage(t, h, "GET", "/api/google", nil, nil); !strings.Contains(j["fehler"].(string), "nicht lesbar") {
		t.Fatal("Fehler in der Oberfläche:", j["fehler"])
	}
	if err := web.verlauf.Loeschen(); err == nil {
		t.Fatal("„Ganzen Verlauf löschen“ meldet den Lesefehler nicht")
	}

	// Wieder lesbar: Der Abgleich läuft weiter, nichts ging verloren.
	if err := os.Remove(web.verlauf.ordner); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(weg, web.verlauf.ordner); err != nil {
		t.Fatal(err)
	}
	if err := web.google.Abgleichen(ctx); err != nil {
		t.Fatal(err)
	}
	if _, nachher := f.inhalt("Verlauf"); len(nachher) != 3 {
		t.Fatalf("nach der Rückkehr: %d Dateien", len(nachher))
	}
	// Ein Ordner, den es noch nicht gibt, ist dagegen leer und kein Fehler.
	if err := os.RemoveAll(web.verlauf.ordner); err != nil {
		t.Fatal(err)
	}
	if tage, err := web.verlauf.TageGelesen(); err != nil || len(tage) != 0 {
		t.Fatal("fehlender Ordner:", tage, err)
	}
}

func TestGoogleFehlerText(t *testing.T) {
	for _, f := range []struct {
		err  error
		soll string
	}{
		{googleFehlerVon(403, []byte(`{"error":{"code":403,"message":"Google Drive API has not been used in project 1 before","errors":[{"reason":"accessNotConfigured"}]}}`)), "nicht aktiviert"},
		{googleFehlerVon(403, []byte(`{"error":{"code":403,"message":"full","errors":[{"reason":"storageQuotaExceeded"}]}}`)), "voll"},
		{googleFehlerVon(403, []byte(`{"error":{"code":403,"message":"x","errors":[{"reason":"insufficientPermissions"}]}}`)), "nicht in Google Drive schreiben"},
		{googleFehlerVon(500, []byte(`kaputt`)), "Fehler: kaputt"},
		{errors.New("dial tcp: timeout"), "nicht erreichbar"},
		{errGoogleAbgemeldet, "neu verbinden"},
	} {
		if got := googleFehlerText(f.err); !strings.Contains(got, f.soll) {
			t.Errorf("%v → %q, erwartet %q", f.err, got, f.soll)
		}
	}
	if g := googleFehlerVon(400, []byte(`{"error":"invalid_grant","error_description":"weg"}`)); g.Grund != "invalid_grant" || g.Text != "weg" {
		t.Fatal(g)
	}
	if _, err := googleOrdnerName(strings.Repeat("x", 81)); err == nil {
		t.Fatal("zu langer Ordnername")
	}
	if n, err := googleOrdnerName("  "); n != "Verlauf" || err != nil {
		t.Fatal(n, err)
	}
}
