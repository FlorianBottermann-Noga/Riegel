package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Kopplung mit Google Drive: Riegel lädt den Verlauf aller Geräte alle 10 Minuten als Textdatei
// je Tag in einen Ordner des eigenen Google Drive. Der Zugang ist
// eine eigene OAuth-Anwendung des Nutzers („Desktop-App“ in der Google Cloud Console) mit dem
// Bereich drive.file: Riegel sieht und ändert nur Dateien, die es selbst angelegt hat.
// Anmeldung im Browser dieses Rechners mit PKCE; Google leitet zurück an die Oberfläche
// (127.0.0.1). Siehe docs/verlauf.md.

var (
	googleAnmeldeURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenURL    = "https://oauth2.googleapis.com/token"
	googleWiderrufURL = "https://oauth2.googleapis.com/revoke"
	googleDriveURL    = "https://www.googleapis.com/drive/v3"
	googleUploadURL   = "https://www.googleapis.com/upload/drive/v3"
)

const (
	googleBereich       = "https://www.googleapis.com/auth/drive.file"
	googleOrdnerVorgabe = "Verlauf"
	googleOrdnerTyp     = "application/vnd.google-apps.folder"
	googleTakt          = 10 * time.Minute
	googleMaxJeLauf     = 120 // Uploads je Abgleich; der Rest folgt beim nächsten
	googleStartDauer    = 15 * time.Minute
	// Scheitert das Hochladen so lange, warnt der Infobereich.
	googleWarnung = 6 * time.Hour
)

var (
	reGoogleClientID   = regexp.MustCompile(`^[0-9]{4,30}-[a-z0-9]{8,64}\.apps\.googleusercontent\.com$`)
	reGoogleSchluessel = regexp.MustCompile(`^[A-Za-z0-9_-]{10,100}$`)
)

// GoogleEinstellung liegt im Zustand. Schlüssel und Refresh-Token verlassen Riegel nie über die
// Oberfläche.
type GoogleEinstellung struct {
	ClientID     string                 `json:"client_id,omitempty"`
	Schluessel   string                 `json:"client_secret,omitempty"`
	RefreshToken string                 `json:"refresh_token,omitempty"`
	Konto        string                 `json:"konto,omitempty"` // E-Mail-Adresse, nur zur Anzeige
	Ordner       string                 `json:"ordner,omitempty"`
	OrdnerID     string                 `json:"ordner_id,omitempty"`
	Dateien      map[string]GoogleDatei `json:"dateien,omitempty"` // Tag → hochgeladene Datei
	// Beendet: Google hat die Verbindung von sich aus beendet (etwa nach 7 Tagen im Teststatus).
	// Bleibt bis zum neuen Verbinden oder Trennen und lässt den Infobereich warnen.
	Beendet time.Time `json:"beendet,omitzero"`
	// Aktiv ist die zweite Verbindung für Suchen, YouTube und Chrome-Verlauf
	// (google_aktivitaet.go). Google erlaubt sie nicht zusammen mit drive.file.
	Aktiv GoogleAktivEinstellung `json:"aktivitaeten,omitzero"`
}

type GoogleDatei struct {
	ID    string    `json:"id"`
	Stand time.Time `json:"stand"` // Zeitpunkt des letzten Hochladens
}

func googleDateiName(tag string) string { return "riegel-verlauf-" + tag + ".txt" }

// googleOrdnerName prüft den Namen des Ordners in Google Drive.
func googleOrdnerName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return googleOrdnerVorgabe, nil
	}
	if len([]rune(s)) > 80 || strings.ContainsFunc(s, unicode.IsControl) {
		return "", errors.New("Bitte einen Ordnernamen mit höchstens 80 Zeichen wählen.")
	}
	return s, nil
}

func (s *Speicher) Google() GoogleEinstellung {
	s.mu.Lock()
	defer s.mu.Unlock()
	var e GoogleEinstellung
	if s.z.Google != nil {
		e = *s.z.Google
		e.Dateien = maps.Clone(e.Dateien)
		e.Aktiv.Ressourcen = slices.Clone(e.Aktiv.Ressourcen)
	}
	if e.Ordner == "" {
		e.Ordner = googleOrdnerVorgabe
	}
	return e
}

// AendereGoogle ändert die Einstellung; Änderungen laufen nacheinander. fn darf den Speicher
// nicht selbst aufrufen.
func (s *Speicher) AendereGoogle(fn func(*GoogleEinstellung) error) (GoogleEinstellung, error) {
	s.googleMu.Lock()
	defer s.googleMu.Unlock()
	e := s.Google()
	if err := fn(&e); err != nil {
		return GoogleEinstellung{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	alt := s.z.Google
	neu := e
	s.z.Google = &neu
	if err := s.sichern(); err != nil {
		s.z.Google = alt
		return GoogleEinstellung{}, err
	}
	return e, nil
}

// --- Gespräch mit Google ---

type googleFehler struct {
	Status int
	Grund  string // etwa invalid_grant, notFound, insufficientPermissions
	Text   string
}

func (e *googleFehler) Error() string {
	return fmt.Sprintf("Google antwortet %d %s: %s", e.Status, e.Grund, kuerze(e.Text, 200))
}

func googleNichtGefunden(err error) bool {
	var g *googleFehler
	return errors.As(err, &g) && g.Status == http.StatusNotFound
}

var errGoogleAbgemeldet = errors.New("Google hat die Verbindung beendet")

// errVerlaufNichtLesbar: Der Ordner mit dem Verlauf ließ sich nicht lesen. Der Abgleich bricht
// dann ab, statt die Tage in Google Drive für gelöscht zu halten.
var errVerlaufNichtLesbar = errors.New("Der Verlauf auf diesem Rechner ist nicht lesbar")

// googleFehlerVon liest die beiden Fehlerformen: OAuth ({"error":"invalid_grant"}) und
// Drive ({"error":{"code":404,"message":…,"errors":[{"reason":"notFound"}]}}).
func googleFehlerVon(status int, roh []byte) *googleFehler {
	f := &googleFehler{Status: status}
	var o struct {
		Error       json.RawMessage `json:"error"`
		Description string          `json:"error_description"`
	}
	if json.Unmarshal(roh, &o) == nil && len(o.Error) > 0 {
		var kurz string
		if json.Unmarshal(o.Error, &kurz) == nil {
			f.Grund, f.Text = kurz, o.Description
			return f
		}
		var d struct {
			Message string `json:"message"`
			Status  string `json:"status"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		}
		if json.Unmarshal(o.Error, &d) == nil {
			f.Text, f.Grund = d.Message, d.Status
			if len(d.Errors) > 0 && d.Errors[0].Reason != "" {
				f.Grund = d.Errors[0].Reason
			}
			return f
		}
	}
	f.Text = string(roh)
	return f
}

func googleAnfrage(ctx context.Context, c *http.Client, methode, adresse, token, typ string, body io.Reader, ziel any) error {
	req, err := http.NewRequestWithContext(ctx, methode, adresse, body)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if typ != "" {
		req.Header.Set("Content-Type", typ)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	roh, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return googleFehlerVon(resp.StatusCode, roh)
	}
	if ziel != nil && len(roh) > 0 {
		return json.Unmarshal(roh, ziel)
	}
	return nil
}

type googleTokenAntwort struct {
	AccessToken  string `json:"access_token"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
	// Nur bei zeitlich begrenztem Zugang (Data Portability API): Sekunden bis zum Ende.
	RefreshEndet int64 `json:"refresh_token_expires_in"`
}

func googleToken(ctx context.Context, c *http.Client, werte url.Values) (googleTokenAntwort, error) {
	var a googleTokenAntwort
	err := googleAnfrage(ctx, c, http.MethodPost, googleTokenURL, "", "application/x-www-form-urlencoded",
		strings.NewReader(werte.Encode()), &a)
	if err == nil && a.AccessToken == "" {
		err = errors.New("Google hat keinen Zugang geliefert")
	}
	return a, err
}

// googleZufall liefert n zufällige Bytes als URL-sicheren Text.
func googleZufall(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// googlePKCE liefert ein zufälliges Geheimnis und seinen Prüfwert (S256).
func googlePKCE() (verifier, challenge string) {
	verifier = googleZufall(32)
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

func googleAnmeldeAdresse(clientID, redirect, state, challenge string, bereiche []string) string {
	q := url.Values{
		"client_id":             {clientID},
		"redirect_uri":          {redirect},
		"response_type":         {"code"},
		"scope":                 {strings.Join(bereiche, " ")},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"access_type":           {"offline"},
		"prompt":                {"consent"},
	}
	return googleAnmeldeURL + "?" + q.Encode()
}

// --- Abgleich ---

// GoogleDrive lädt den Verlauf hoch und hält den Ordner aktuell.
type GoogleDrive struct {
	sp      *Speicher
	verlauf *Verlauf
	client  *http.Client
	laden   *http.Client // Archive der Data Portability API, ohne Zugangsdaten
	jetzt   func() time.Time
	anstoss chan struct{}

	laufMu sync.Mutex // ein Abgleich zur Zeit

	tokMu sync.Mutex
	toks  map[string]googleZugangsToken // Refresh-Token → Zugangs-Token

	stMu       sync.Mutex
	zuletzt    time.Time
	fehlerT    string
	fehlerSeit time.Time // erster Fehlschlag seit dem letzten Erfolg
	laeuft     bool
	aktiv      googleStand // Abruf von Suchen und Chrome-Verlauf
}

type googleZugangsToken struct {
	tok string
	bis time.Time
}

func NeuesGoogleDrive(sp *Speicher, v *Verlauf) *GoogleDrive {
	return &GoogleDrive{sp: sp, verlauf: v, client: &http.Client{Timeout: 60 * time.Second},
		laden: &http.Client{Timeout: 4 * time.Minute}, jetzt: time.Now, anstoss: make(chan struct{}, 1)}
}

// Anstossen startet bald einen Abgleich, etwa nach dem Verbinden oder Löschen.
func (g *GoogleDrive) Anstossen() {
	if g == nil {
		return
	}
	select {
	case g.anstoss <- struct{}{}:
	default:
	}
}

// Pflege gleicht kurz nach dem Start, danach alle 10 Minuten und auf Anstoß ab.
func (g *GoogleDrive) Pflege(ctx context.Context) {
	t := time.NewTimer(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-g.anstoss:
			if !t.Stop() {
				select {
				case <-t.C:
				default:
				}
			}
		}
		// Erst holen, dann hochladen: So landen neue Suchen im selben Lauf in Google Drive.
		lauf, ende := context.WithTimeout(ctx, 5*time.Minute)
		if err := g.AktivHolen(lauf); err != nil && ctx.Err() == nil {
			log.Printf("Google-Aktivitäten: %v", err)
		}
		ende()
		lauf, ende = context.WithTimeout(ctx, 5*time.Minute)
		if err := g.Abgleichen(lauf); err != nil && ctx.Err() == nil {
			log.Printf("Google Drive: %v", err)
		}
		ende()
		t.Reset(googleTakt)
	}
}

type googleStand struct {
	Zuletzt    time.Time
	Fehler     string
	FehlerSeit time.Time
	Laeuft     bool
}

func (g *GoogleDrive) Stand() googleStand {
	g.stMu.Lock()
	defer g.stMu.Unlock()
	return googleStand{Zuletzt: g.zuletzt, Fehler: g.fehlerT, FehlerSeit: g.fehlerSeit, Laeuft: g.laeuft}
}

func (g *GoogleDrive) setzeStand(laeuft bool, err error) {
	g.stMu.Lock()
	defer g.stMu.Unlock()
	g.laeuft = laeuft
	if laeuft {
		return
	}
	if err == nil {
		g.zuletzt, g.fehlerT, g.fehlerSeit = g.jetzt(), "", time.Time{}
		return
	}
	g.fehlerT = googleFehlerText(err)
	if g.fehlerSeit.IsZero() {
		g.fehlerSeit = g.jetzt()
	}
}

// Vergessen löscht Stand und Zugangs-Token, etwa nach dem Trennen.
func (g *GoogleDrive) Vergessen() {
	g.tokMu.Lock()
	clear(g.toks)
	g.tokMu.Unlock()
	g.stMu.Lock()
	g.zuletzt, g.fehlerT, g.fehlerSeit = time.Time{}, "", time.Time{}
	g.stMu.Unlock()
}

// googleFehlerText übersetzt Fehler für die Oberfläche.
func googleFehlerText(err error) string {
	var g *googleFehler
	switch {
	case errors.Is(err, errGoogleAbgemeldet):
		return "Google hat die Verbindung beendet. Bitte neu verbinden."
	case errors.Is(err, errVerlaufNichtLesbar):
		return "Der Verlauf auf diesem Rechner ist gerade nicht lesbar. In Google Drive bleibt alles, wie es ist."
	case errors.As(err, &g) && (g.Grund == "accessNotConfigured" || g.Grund == "SERVICE_DISABLED" || strings.Contains(g.Text, "has not been used in project")):
		return "In der Google Cloud Console ist die Google Drive API noch nicht aktiviert."
	case errors.As(err, &g) && (g.Grund == "storageQuotaExceeded" || g.Grund == "quotaExceeded"):
		return "Dein Google Drive ist voll."
	case errors.As(err, &g) && (g.Status == http.StatusUnauthorized || g.Grund == "insufficientPermissions" || g.Grund == "PERMISSION_DENIED"):
		return "Riegel darf nicht in Google Drive schreiben. Bitte neu verbinden und den Zugriff auf Google Drive erlauben."
	case errors.As(err, &g):
		return "Google meldet einen Fehler: " + kuerze(g.Text, 160)
	default:
		return "Google ist gerade nicht erreichbar."
	}
}

func (g *GoogleDrive) merkeToken(refresh string, a googleTokenAntwort) {
	g.tokMu.Lock()
	defer g.tokMu.Unlock()
	if g.toks == nil {
		g.toks = map[string]googleZugangsToken{}
	}
	g.toks[refresh] = googleZugangsToken{tok: a.AccessToken, bis: g.jetzt().Add(time.Duration(max(a.ExpiresIn, 60)) * time.Second)}
}

// zugangsToken liefert ein gültiges Zugangs-Token für Google Drive.
func (g *GoogleDrive) zugangsToken(ctx context.Context, e GoogleEinstellung) (string, error) {
	return g.zugang(ctx, e, e.RefreshToken)
}

// zugang liefert ein gültiges Zugangs-Token zu einem Refresh-Token und erneuert es bei Bedarf.
func (g *GoogleDrive) zugang(ctx context.Context, e GoogleEinstellung, refresh string) (string, error) {
	g.tokMu.Lock()
	if t, ok := g.toks[refresh]; ok && g.jetzt().Before(t.bis.Add(-time.Minute)) {
		g.tokMu.Unlock()
		return t.tok, nil
	}
	g.tokMu.Unlock()
	a, err := googleToken(ctx, g.client, url.Values{
		"client_id": {e.ClientID}, "client_secret": {e.Schluessel},
		"refresh_token": {refresh}, "grant_type": {"refresh_token"},
	})
	var gf *googleFehler
	if errors.As(err, &gf) && (gf.Grund == "invalid_grant" || gf.Grund == "invalid_client" || gf.Grund == "unauthorized_client") {
		return "", errGoogleAbgemeldet
	}
	if err != nil {
		return "", err
	}
	g.merkeToken(refresh, a)
	return a.AccessToken, nil
}

// Verbinden tauscht den Code aus der Anmeldung gegen einen dauerhaften Zugang.
func (g *GoogleDrive) Verbinden(ctx context.Context, clientID, code, verifier, redirect string) (konto string, err error) {
	e := g.sp.Google()
	if e.ClientID != clientID {
		return "", errors.New("Der Zugang wurde inzwischen geändert. Bitte erneut verbinden.")
	}
	a, err := googleToken(ctx, g.client, url.Values{
		"client_id": {e.ClientID}, "client_secret": {e.Schluessel}, "code": {code},
		"code_verifier": {verifier}, "redirect_uri": {redirect}, "grant_type": {"authorization_code"},
	})
	if err != nil {
		var gf *googleFehler
		if errors.As(err, &gf) && gf.Grund == "invalid_client" {
			return "", errors.New("Google kennt diesen Zugang nicht. Bitte Client-ID und Clientschlüssel prüfen.")
		}
		return "", errors.New("Die Anmeldung bei Google ist nicht gelungen: " + googleFehlerText(err))
	}
	if !slices.Contains(strings.Fields(a.Scope), googleBereich) {
		g.widerrufen(a.AccessToken)
		return "", errors.New("Bitte bei Google den Zugriff auf Google Drive erlauben (Häkchen setzen) und erneut verbinden.")
	}
	if a.RefreshToken == "" {
		return "", errors.New("Google hat keinen dauerhaften Zugang geliefert. Bitte erneut verbinden.")
	}
	var about struct {
		User struct {
			Email string `json:"emailAddress"`
		} `json:"user"`
	}
	if err := googleAnfrage(ctx, g.client, http.MethodGet, googleDriveURL+"/about?fields=user(emailAddress)", a.AccessToken, "", nil, &about); err != nil {
		log.Printf("Google Drive: Konto nicht gelesen: %v", err)
	}
	if _, err := g.sp.AendereGoogle(func(x *GoogleEinstellung) error {
		if x.ClientID != clientID {
			return errors.New("Der Zugang wurde inzwischen geändert. Bitte erneut verbinden.")
		}
		x.RefreshToken, x.Konto, x.Beendet = a.RefreshToken, about.User.Email, time.Time{}
		return nil
	}); err != nil {
		g.widerrufen(a.RefreshToken)
		return "", err
	}
	g.Vergessen()
	g.merkeToken(a.RefreshToken, a)
	g.Anstossen()
	return about.User.Email, nil
}

// Trennen beendet die Kopplung. Die Dateien in Google Drive bleiben.
func (g *GoogleDrive) Trennen() error {
	var alt string
	_, err := g.sp.AendereGoogle(func(e *GoogleEinstellung) error {
		alt, e.RefreshToken, e.Konto, e.Beendet = e.RefreshToken, "", "", time.Time{}
		return nil
	})
	if err != nil {
		return err
	}
	g.Vergessen()
	if alt != "" {
		go g.widerrufen(alt)
	}
	return nil
}

// widerrufen bittet Google, ein Token ungültig zu machen. Fehler zählen nicht: Riegel hat es
// schon vergessen.
func (g *GoogleDrive) widerrufen(token string) {
	ctx, ende := context.WithTimeout(context.Background(), 15*time.Second)
	defer ende()
	if err := googleAnfrage(ctx, g.client, http.MethodPost, googleWiderrufURL, "", "application/x-www-form-urlencoded",
		strings.NewReader(url.Values{"token": {token}}.Encode()), nil); err != nil {
		log.Printf("Google Drive: Widerruf: %v", err)
	}
}

// Abgleichen lädt neue und geänderte Tage hoch und löscht Dateien für Tage, die es im Verlauf
// nicht mehr gibt (Frist, „Ganzen Verlauf löschen“). Ist der Verlauf aus, lädt es nichts hoch.
func (g *GoogleDrive) Abgleichen(ctx context.Context) error {
	g.laufMu.Lock()
	defer g.laufMu.Unlock()
	if g.sp.Google().RefreshToken == "" {
		return nil
	}
	g.setzeStand(true, nil)
	err := g.abgleichen(ctx)
	g.setzeStand(false, err)
	return err
}

func (g *GoogleDrive) abgleichen(ctx context.Context) (fehlerGesamt error) {
	e := g.sp.Google()
	tok, err := g.zugangsToken(ctx, e)
	if errors.Is(err, errGoogleAbgemeldet) {
		_, _ = g.sp.AendereGoogle(func(x *GoogleEinstellung) error {
			if x.RefreshToken == e.RefreshToken {
				x.RefreshToken, x.Konto, x.Beendet = "", "", g.jetzt()
			}
			return nil
		})
		return err
	}
	if err != nil {
		return err
	}
	ordnerID, neu, err := g.ordner(ctx, tok, e)
	if err != nil {
		return err
	}
	dateien := maps.Clone(e.Dateien)
	if dateien == nil || neu {
		dateien = map[string]GoogleDatei{}
	}
	// Was gelungen ist, bleibt gemerkt, auch wenn später etwas scheitert.
	defer func() {
		if _, err := g.sp.AendereGoogle(func(x *GoogleEinstellung) error {
			if x.ClientID != e.ClientID {
				return nil // inzwischen ein anderer Zugang: nichts übernehmen
			}
			x.OrdnerID, x.Dateien = ordnerID, dateien
			return nil
		}); err != nil && fehlerGesamt == nil {
			fehlerGesamt = err
		}
	}()

	an := g.sp.VerlaufEinstellungen().An
	jetzt := g.jetzt()
	heute, gestern := verlaufTag(jetzt), verlaufTag(jetzt.AddDate(0, 0, -1))
	// Ist der Verlauf gerade nicht lesbar, löscht Riegel nichts in Google Drive: Ein
	// Lesefehler heißt nicht, dass es die Tage nicht mehr gibt.
	vorhanden, err := g.verlauf.TageGelesen()
	if err != nil {
		return fmt.Errorf("%w: %w", errVerlaufNichtLesbar, err)
	}
	gewollt := map[string]bool{}
	for _, tag := range vorhanden {
		gewollt[tag] = true
	}
	if an {
		gewollt[heute] = true // heute immer, auch leer: zeigt, dass Riegel läuft
	}
	for tag, d := range dateien {
		if gewollt[tag] {
			continue
		}
		if err := googleAnfrage(ctx, g.client, http.MethodDelete, googleDriveURL+"/files/"+url.PathEscape(d.ID), tok, "", nil, nil); err != nil && !googleNichtGefunden(err) {
			return err
		}
		delete(dateien, tag)
	}
	if !an {
		return nil
	}
	tage := slices.Sorted(maps.Keys(gewollt))
	slices.Reverse(tage) // neueste zuerst
	n := 0
	for _, tag := range tage {
		d, da := dateien[tag]
		if da && tag != heute && tag != gestern && !g.verlauf.geaendertNach(tag, d.Stand) {
			continue
		}
		if n++; n > googleMaxJeLauf {
			break
		}
		daten, err := g.verlauf.TagesText(tag, jetzt)
		if err != nil {
			return err
		}
		id, err := g.hochladen(ctx, tok, ordnerID, tag, d.ID, daten)
		if err != nil {
			return err
		}
		dateien[tag] = GoogleDatei{ID: id, Stand: jetzt}
	}
	return nil
}

// ordner liefert den Ordner in Google Drive und legt ihn bei Bedarf an. Hat der Nutzer ihn
// gelöscht, entsteht ein neuer (neu = true); einen geänderten Namen übernimmt er.
func (g *GoogleDrive) ordner(ctx context.Context, tok string, e GoogleEinstellung) (id string, neu bool, err error) {
	if e.OrdnerID != "" {
		var f struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Trashed bool   `json:"trashed"`
		}
		err := googleAnfrage(ctx, g.client, http.MethodGet, googleDriveURL+"/files/"+url.PathEscape(e.OrdnerID)+"?fields=id,name,trashed", tok, "", nil, &f)
		switch {
		case err == nil && !f.Trashed:
			if f.Name != e.Ordner {
				body, _ := json.Marshal(map[string]string{"name": e.Ordner})
				if err := googleAnfrage(ctx, g.client, http.MethodPatch, googleDriveURL+"/files/"+url.PathEscape(e.OrdnerID)+"?fields=id", tok,
					"application/json; charset=utf-8", bytes.NewReader(body), nil); err != nil {
					return "", false, err
				}
			}
			return e.OrdnerID, false, nil
		case err != nil && !googleNichtGefunden(err):
			return "", false, err
		}
	}
	body, _ := json.Marshal(map[string]string{"name": e.Ordner, "mimeType": googleOrdnerTyp})
	var f struct {
		ID string `json:"id"`
	}
	if err := googleAnfrage(ctx, g.client, http.MethodPost, googleDriveURL+"/files?fields=id", tok,
		"application/json; charset=utf-8", bytes.NewReader(body), &f); err != nil {
		return "", false, err
	}
	if f.ID == "" {
		return "", false, errors.New("Google hat keinen Ordner angelegt")
	}
	return f.ID, true, nil
}

// hochladen ersetzt den Inhalt einer vorhandenen Datei oder legt sie im Ordner an.
func (g *GoogleDrive) hochladen(ctx context.Context, tok, ordnerID, tag, id string, daten []byte) (string, error) {
	const typ = "text/plain; charset=utf-8"
	if id != "" {
		var f struct {
			ID      string `json:"id"`
			Trashed bool   `json:"trashed"`
		}
		err := googleAnfrage(ctx, g.client, http.MethodPatch, googleUploadURL+"/files/"+url.PathEscape(id)+"?uploadType=media&fields=id,trashed",
			tok, typ, bytes.NewReader(daten), &f)
		if err == nil && !f.Trashed {
			return id, nil
		}
		if err != nil && !googleNichtGefunden(err) {
			return "", err
		}
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	meta, _ := json.Marshal(map[string]any{"name": googleDateiName(tag), "parents": []string{ordnerID}, "mimeType": "text/plain"})
	teil, _ := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/json; charset=utf-8"}})
	_, _ = teil.Write(meta)
	teil, _ = mw.CreatePart(textproto.MIMEHeader{"Content-Type": {typ}})
	_, _ = teil.Write(daten)
	_ = mw.Close()
	var f struct {
		ID string `json:"id"`
	}
	if err := googleAnfrage(ctx, g.client, http.MethodPost, googleUploadURL+"/files?uploadType=multipart&fields=id", tok,
		"multipart/related; boundary="+mw.Boundary(), &body, &f); err != nil {
		return "", err
	}
	if f.ID == "" {
		return "", errors.New("Google hat keine Datei angelegt")
	}
	return f.ID, nil
}
