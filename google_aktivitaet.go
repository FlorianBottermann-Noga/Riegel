package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Suchen, YouTube und Chrome-Verlauf aus dem eigenen Google-Konto. Riegel sieht über den Filter
// nur Websites; Google kennt dazu die Suchbegriffe und, mit Chrome-Synchronisierung, jede Seite.
// Riegel holt sie über die Data Portability API einmal am Tag mit Zeitfilter und legt sie in den
// Verlauf (verlauf_aktivitaet.go). Google erlaubt diese Bereiche nicht zusammen mit anderen;
// deshalb ist es eine zweite Verbindung mit eigenem Refresh-Token, über denselben Zugang
// (Client) wie Google Drive. Siehe docs/verlauf.md.

var googlePortabilityURL = "https://dataportability.googleapis.com/v1"

// Was Riegel holt. Die Namen entsprechen eins zu eins den OAuth-Bereichen.
var googleAktivRessourcen = []string{"myactivity.search", "myactivity.youtube", "chrome.history"}

const (
	// Google erlaubt einen Abruf je 24 Stunden; fünf Minuten Abstand gegen Uhrabweichungen.
	googleAktivAbstand = 24*time.Hour + 5*time.Minute
	// Danach holt Riegel auch außerhalb der Nachtstunden, etwa wenn der Rechner aus war.
	googleAktivSpaetestens = 47 * time.Hour
	googleAktivStartTage   = 7         // der erste Abruf reicht so weit zurück
	googleAktivUeberlapp   = time.Hour // Abrufe überlappen; Doppelte fallen beim Speichern weg
	googleAktivMaxVersuche = 3         // Google erlaubt drei Wiederholungen eines Auftrags
	googleAktivMaxDauer    = 8 * 24 * time.Hour
	googleAktivMaxArchiv   = 256 << 20 // Bytes je heruntergeladenem Archiv
	googleAktivMaxDatei    = 128 << 20 // Bytes je entpackter Datei
	// Scheitert das Holen so lange, warnt der Infobereich.
	googleAktivWarnung = 30 * time.Hour
)

var reGoogleJob = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,200}$`)

func googleAktivBereich(r string) string {
	return "https://www.googleapis.com/auth/dataportability." + r
}

// GoogleAktivEinstellung ist der Stand der zweiten Verbindung.
type GoogleAktivEinstellung struct {
	RefreshToken string    `json:"refresh_token,omitempty"`
	Ressourcen   []string  `json:"ressourcen,omitempty"` // was Google erlaubt hat
	Bis          time.Time `json:"bis,omitzero"`         // so lange gilt die Erlaubnis
	Einmalig     bool      `json:"einmalig,omitempty"`   // nur ein Abruf erlaubt („Nur einmal“)
	Gestartet    time.Time `json:"gestartet,omitzero"`   // letzter Abruf bei Google begonnen
	Job          string    `json:"job,omitempty"`        // laufender Auftrag bei Google
	JobVon       time.Time `json:"job_von,omitzero"`
	JobBis       time.Time `json:"job_bis,omitzero"`
	Versuche     int       `json:"versuche,omitempty"`
	Geholt       time.Time `json:"geholt,omitzero"` // bis hierhin vollständig geholt
	Zuletzt      time.Time `json:"zuletzt,omitzero"`
	Neu          int       `json:"neu,omitempty"` // neue Einträge beim letzten Abruf
	// Chrome-Verlauf mit eigener Passphrase verschlüsselt: Google kann ihn nicht herausgeben.
	Verschluesselt bool      `json:"verschluesselt,omitempty"`
	Beendet        time.Time `json:"beendet,omitzero"`
}

var (
	errGoogleAktivVerbraucht = errors.New("Google erlaubt keinen weiteren Abruf")
	errGoogleAktivHTML       = errors.New("Google liefert die Aktivitäten nur als HTML")
	// Das Archiv taugt nicht: Riegel gibt den Auftrag auf und holt den Zeitraum morgen neu.
	errGoogleAktivUnlesbar = errors.New("Google hat ein Archiv geliefert, das Riegel nicht lesen kann")
)

// googleAktivFehlerText übersetzt Fehler beim Holen für die Oberfläche.
func googleAktivFehlerText(err error) string {
	var g *googleFehler
	switch {
	case errors.Is(err, errGoogleAbgemeldet):
		return "Google hat den Zugriff beendet. Bitte neu verbinden."
	case errors.Is(err, errGoogleAktivVerbraucht):
		return "Google erlaubt keinen weiteren Abruf. Bitte neu verbinden und „180 Tage“ wählen."
	case errors.Is(err, errGoogleAktivHTML), errors.Is(err, errGoogleAktivUnlesbar):
		return "Google liefert die Daten in einer Form, die Riegel noch nicht lesen kann."
	case errors.As(err, &g) && (g.Grund == "accessNotConfigured" || g.Grund == "SERVICE_DISABLED" || strings.Contains(g.Text, "has not been used in project")):
		return "In der Google Cloud Console ist die Data Portability API noch nicht aktiviert."
	case errors.As(err, &g) && (g.Status == http.StatusUnauthorized || g.Status == http.StatusForbidden):
		return "Google erlaubt Riegel den Zugriff nicht. Bitte neu verbinden und alle Häkchen setzen."
	case errors.As(err, &g):
		return "Google meldet einen Fehler: " + kuerze(g.Text, 160)
	case err != nil && strings.HasPrefix(err.Error(), "Google "):
		return err.Error()
	default:
		return "Google ist gerade nicht erreichbar."
	}
}

func (g *GoogleDrive) AktivStand() googleStand {
	g.stMu.Lock()
	defer g.stMu.Unlock()
	return g.aktiv
}

func (g *GoogleDrive) setzeAktivStand(laeuft bool, err error) {
	g.stMu.Lock()
	defer g.stMu.Unlock()
	g.aktiv.Laeuft = laeuft
	if laeuft {
		return
	}
	if err == nil {
		g.aktiv.Zuletzt, g.aktiv.Fehler, g.aktiv.FehlerSeit = g.jetzt(), "", time.Time{}
		return
	}
	g.aktiv.Fehler = googleAktivFehlerText(err)
	if g.aktiv.FehlerSeit.IsZero() {
		g.aktiv.FehlerSeit = g.jetzt()
	}
}

func (g *GoogleDrive) aktivVergessen() {
	g.stMu.Lock()
	g.aktiv = googleStand{}
	g.stMu.Unlock()
}

// aendereAktiv ändert den Stand der zweiten Verbindung, solange sie noch zu refresh gehört.
func (g *GoogleDrive) aendereAktiv(refresh string, fn func(*GoogleAktivEinstellung)) error {
	_, err := g.sp.AendereGoogle(func(e *GoogleEinstellung) error {
		if e.Aktiv.RefreshToken == refresh && refresh != "" {
			fn(&e.Aktiv)
		}
		return nil
	})
	return err
}

// VerbindenAktiv tauscht den Code aus der Anmeldung gegen den Zugang zu den Aktivitäten.
func (g *GoogleDrive) VerbindenAktiv(ctx context.Context, clientID, code, verifier, redirect string) error {
	e := g.sp.Google()
	if e.ClientID != clientID {
		return errors.New("Der Zugang wurde inzwischen geändert. Bitte erneut verbinden.")
	}
	a, err := googleToken(ctx, g.client, url.Values{
		"client_id": {e.ClientID}, "client_secret": {e.Schluessel}, "code": {code},
		"code_verifier": {verifier}, "redirect_uri": {redirect}, "grant_type": {"authorization_code"},
	})
	if err != nil {
		var gf *googleFehler
		if errors.As(err, &gf) && gf.Grund == "invalid_client" {
			return errors.New("Google kennt diesen Zugang nicht. Bitte Client-ID und Clientschlüssel prüfen.")
		}
		return errors.New("Die Anmeldung bei Google ist nicht gelungen: " + googleAktivFehlerText(err))
	}
	gewaehrt := strings.Fields(a.Scope)
	var ressourcen []string
	for _, r := range googleAktivRessourcen {
		if slices.Contains(gewaehrt, googleAktivBereich(r)) {
			ressourcen = append(ressourcen, r)
		}
	}
	if len(ressourcen) == 0 {
		g.widerrufen(a.AccessToken)
		return errors.New("Bitte bei Google die Häkchen für Suchen, YouTube und Chrome-Verlauf setzen und erneut verbinden.")
	}
	if a.RefreshToken == "" {
		return errors.New("Google hat keinen dauerhaften Zugang geliefert. Bitte erneut verbinden.")
	}
	// „Nur einmal“ erlaubt genau einen Abruf. Riegel holt ihn trotzdem und bittet danach um mehr.
	var art struct {
		Einmalig []string `json:"oneTimeResources"`
	}
	if err := googleAnfrage(ctx, g.client, http.MethodPost, googlePortabilityURL+"/accessType:check", a.AccessToken,
		"application/json", strings.NewReader("{}"), &art); err != nil {
		log.Printf("Google-Aktivitäten: Art des Zugangs nicht gelesen: %v", err)
	}
	jetzt := g.jetzt()
	neu := GoogleAktivEinstellung{RefreshToken: a.RefreshToken, Ressourcen: ressourcen, Einmalig: len(art.Einmalig) > 0}
	if a.RefreshEndet > 0 {
		neu.Bis = jetzt.Add(time.Duration(a.RefreshEndet) * time.Second)
	}
	var alt string
	if _, err := g.sp.AendereGoogle(func(x *GoogleEinstellung) error {
		if x.ClientID != clientID {
			return errors.New("Der Zugang wurde inzwischen geändert. Bitte erneut verbinden.")
		}
		alt = x.Aktiv.RefreshToken
		// Was schon geholt ist, bleibt: Der nächste Abruf setzt dort an.
		neu.Geholt, neu.Zuletzt, neu.Neu = x.Aktiv.Geholt, x.Aktiv.Zuletzt, x.Aktiv.Neu
		x.Aktiv = neu
		return nil
	}); err != nil {
		g.widerrufen(a.RefreshToken)
		return err
	}
	if alt != "" && alt != a.RefreshToken {
		go g.widerrufen(alt)
	}
	g.aktivVergessen()
	g.merkeToken(a.RefreshToken, a)
	g.Anstossen()
	return nil
}

// TrennenAktiv beendet die zweite Verbindung. Schon geholte Einträge bleiben im Verlauf.
func (g *GoogleDrive) TrennenAktiv() error {
	var e GoogleEinstellung
	var alt string
	_, err := g.sp.AendereGoogle(func(x *GoogleEinstellung) error {
		e, alt = *x, x.Aktiv.RefreshToken
		x.Aktiv = GoogleAktivEinstellung{}
		return nil
	})
	if err != nil {
		return err
	}
	g.aktivVergessen()
	if alt != "" {
		go func() {
			// Google soll auch die Erlaubnis und alte Archive vergessen.
			ctx, ende := context.WithTimeout(context.Background(), 20*time.Second)
			defer ende()
			if tok, err := g.zugang(ctx, e, alt); err == nil {
				if err := googleAnfrage(ctx, g.client, http.MethodPost, googlePortabilityURL+"/authorization:reset", tok,
					"application/json", strings.NewReader("{}"), nil); err != nil {
					log.Printf("Google-Aktivitäten: Zurücksetzen: %v", err)
				}
			}
			g.widerrufen(alt)
		}()
	}
	return nil
}

// aktivFaellig meldet, ob ein neuer Abruf beginnen soll: gleich nach dem Verbinden, sonst
// frühestens 24 Stunden nach dem letzten und bevorzugt nachts zwischen 1 und 6 Uhr. Dann ist
// der Vortag am Morgen vollständig.
func aktivFaellig(a GoogleAktivEinstellung, jetzt time.Time) bool {
	if a.Gestartet.IsZero() {
		return true
	}
	seit := jetzt.Sub(a.Gestartet)
	if seit < googleAktivAbstand {
		return false
	}
	h := jetzt.In(time.Local).Hour()
	return (h >= 1 && h < 6) || seit >= googleAktivSpaetestens
}

// AktivHolen führt den täglichen Abruf einen Schritt weiter: Auftrag bei Google beginnen,
// Stand abfragen oder das fertige Archiv laden. Ist der Verlauf aus, holt Riegel nichts.
func (g *GoogleDrive) AktivHolen(ctx context.Context) error {
	g.laufMu.Lock()
	defer g.laufMu.Unlock()
	e := g.sp.Google()
	if e.Aktiv.RefreshToken == "" || !g.sp.VerlaufEinstellungen().An {
		return nil
	}
	if e.Aktiv.Job == "" && !aktivFaellig(e.Aktiv, g.jetzt()) {
		return nil
	}
	g.setzeAktivStand(true, nil)
	err := g.aktivSchritt(ctx, e)
	g.setzeAktivStand(false, err)
	return err
}

func (g *GoogleDrive) aktivSchritt(ctx context.Context, e GoogleEinstellung) error {
	a := e.Aktiv
	tok, err := g.zugang(ctx, e, a.RefreshToken)
	if errors.Is(err, errGoogleAbgemeldet) {
		_ = g.aendereAktiv(a.RefreshToken, func(x *GoogleAktivEinstellung) {
			x.RefreshToken, x.Job, x.Beendet = "", "", g.jetzt()
		})
		return err
	}
	if err != nil {
		return err
	}
	if a.Job != "" {
		return g.aktivAuftrag(ctx, tok, a)
	}
	jetzt := g.jetzt()
	von := a.Geholt.Add(-googleAktivUeberlapp)
	if a.Geholt.IsZero() {
		von = jetzt.AddDate(0, 0, -googleAktivStartTage)
	}
	if grenze, err := time.ParseInLocation(verlaufTagFormat, g.verlauf.grenze(), time.Local); err == nil && von.Before(grenze) {
		von = grenze
	}
	if !von.Before(jetzt) { // etwa nach einer zurückgestellten Uhr
		von = jetzt.Add(-googleAktivUeberlapp)
	}
	body, _ := json.Marshal(map[string]any{
		"resources": a.Ressourcen,
		"startTime": von.UTC().Format(time.RFC3339),
		"endTime":   jetzt.UTC().Format(time.RFC3339),
	})
	var antwort struct {
		ID string `json:"archiveJobId"`
	}
	err = googleAnfrage(ctx, g.client, http.MethodPost, googlePortabilityURL+"/portabilityArchive:initiate", tok,
		"application/json; charset=utf-8", bytes.NewReader(body), &antwort)
	var gf *googleFehler
	switch {
	case errors.As(err, &gf) && gf.Grund == "FAILED_PRECONDITION":
		// Google zählt noch einen Abruf aus den letzten 24 Stunden: morgen wieder.
		log.Printf("Google-Aktivitäten: %v", err)
		return g.aendereAktiv(a.RefreshToken, func(x *GoogleAktivEinstellung) { x.Gestartet = jetzt })
	case errors.As(err, &gf) && gf.Status == http.StatusTooManyRequests && strings.Contains(gf.Text, "already been exported"):
		_ = g.aendereAktiv(a.RefreshToken, func(x *GoogleAktivEinstellung) {
			x.RefreshToken, x.Einmalig, x.Beendet = "", true, jetzt
		})
		return errGoogleAktivVerbraucht
	case err != nil:
		return err
	case !reGoogleJob.MatchString(antwort.ID):
		return errors.New("Google hat keinen gültigen Auftrag geliefert")
	}
	if err := g.aendereAktiv(a.RefreshToken, func(x *GoogleAktivEinstellung) {
		x.Job, x.JobVon, x.JobBis, x.Gestartet, x.Versuche = antwort.ID, von, jetzt, jetzt, 0
	}); err != nil {
		return err
	}
	g.spaeterAnstossen()
	return nil
}

// spaeterAnstossen fragt bald noch einmal nach: Kleine Archive sind oft in Minuten fertig.
func (g *GoogleDrive) spaeterAnstossen() {
	time.AfterFunc(2*time.Minute, g.Anstossen)
}

// aktivAuftrag fragt den Stand des laufenden Auftrags ab und lädt ihn, wenn er fertig ist.
func (g *GoogleDrive) aktivAuftrag(ctx context.Context, tok string, a GoogleAktivEinstellung) error {
	var z struct {
		State string   `json:"state"`
		URLs  []string `json:"urls"`
	}
	err := googleAnfrage(ctx, g.client, http.MethodGet,
		googlePortabilityURL+"/archiveJobs/"+url.PathEscape(a.Job)+"/portabilityArchiveState", tok, "", nil, &z)
	if googleNichtGefunden(err) {
		return g.aendereAktiv(a.RefreshToken, func(x *GoogleAktivEinstellung) { x.Job = "" })
	}
	if err != nil {
		return err
	}
	jetzt := g.jetzt()
	switch z.State {
	case "COMPLETE":
		neu, verschluesselt, err := g.aktivLaden(ctx, z.URLs, a.Ressourcen)
		if err != nil {
			// Unlesbares verwirft Riegel sofort. Alles andere (Netz, Datenträger) zählt als
			// Versuch; nach googleAktivMaxVersuche gibt Riegel den Auftrag auf, statt dasselbe
			// Archiv alle zehn Minuten neu zu laden. Ein Abbruch beim Beenden zählt nicht.
			if errors.Is(ctx.Err(), context.Canceled) {
				return err
			}
			aufgeben := errors.Is(err, errGoogleAktivHTML) || errors.Is(err, errGoogleAktivUnlesbar) || a.Versuche >= googleAktivMaxVersuche
			_ = g.aendereAktiv(a.RefreshToken, func(x *GoogleAktivEinstellung) {
				switch {
				case x.Job != a.Job:
				case aufgeben:
					x.Job, x.Versuche = "", 0
				default:
					x.Versuche++
				}
			})
			return err
		}
		return g.aendereAktiv(a.RefreshToken, func(x *GoogleAktivEinstellung) {
			if x.Job != a.Job {
				return
			}
			if a.JobBis.After(x.Geholt) {
				x.Geholt = a.JobBis
			}
			x.Job, x.Versuche, x.Zuletzt, x.Neu, x.Verschluesselt = "", 0, jetzt, neu, verschluesselt
		})
	case "FAILED":
		if a.Versuche >= googleAktivMaxVersuche {
			_ = g.aendereAktiv(a.RefreshToken, func(x *GoogleAktivEinstellung) { x.Job = "" })
			return errors.New("Google konnte die Daten nicht zusammenstellen. Riegel versucht es morgen wieder.")
		}
		var r struct {
			ID string `json:"archiveJobId"`
		}
		if err := googleAnfrage(ctx, g.client, http.MethodPost, googlePortabilityURL+"/archiveJobs/"+url.PathEscape(a.Job)+":retry", tok,
			"application/json", strings.NewReader("{}"), &r); err != nil {
			return err
		}
		if !reGoogleJob.MatchString(r.ID) {
			return errors.New("Google hat keinen gültigen Auftrag geliefert")
		}
		if err := g.aendereAktiv(a.RefreshToken, func(x *GoogleAktivEinstellung) { x.Job, x.Versuche = r.ID, x.Versuche+1 }); err != nil {
			return err
		}
		g.spaeterAnstossen()
		return nil
	case "CANCELLED":
		_ = g.aendereAktiv(a.RefreshToken, func(x *GoogleAktivEinstellung) { x.Job = "" })
		return errors.New("Google hat den Abruf abgebrochen. Riegel versucht es morgen wieder.")
	}
	// Läuft noch. Google braucht höchstens sieben Tage; danach gibt Riegel den Auftrag auf.
	if jetzt.Sub(a.Gestartet) > googleAktivMaxDauer {
		return g.aendereAktiv(a.RefreshToken, func(x *GoogleAktivEinstellung) { x.Job = "" })
	}
	if jetzt.Sub(a.Gestartet) < 30*time.Minute {
		g.spaeterAnstossen()
	}
	return nil
}

// aktivLaden lädt die Archive, liest sie und legt die Einträge in den Verlauf.
func (g *GoogleDrive) aktivLaden(ctx context.Context, urls []string, ressourcen []string) (neu int, verschluesselt bool, err error) {
	if len(urls) == 0 || len(urls) > 50 {
		return 0, false, fmt.Errorf("%w: keine oder zu viele Adressen", errGoogleAktivUnlesbar)
	}
	var alle []VerlaufAktivitaet
	html := false
	for _, u := range urls {
		if pu, err := url.Parse(u); err != nil || pu.Scheme != "https" || pu.Host == "" {
			return 0, false, fmt.Errorf("%w: Adresse ohne https", errGoogleAktivUnlesbar)
		}
		pfad, err := g.aktivHerunterladen(ctx, u)
		if err != nil {
			return 0, false, err
		}
		liste, v, h, err := googleAktivAuslesen(pfad, ressourcen)
		_ = os.Remove(pfad)
		if err != nil {
			return 0, false, err
		}
		alle = append(alle, liste...)
		verschluesselt = verschluesselt || v
		html = html || h
	}
	if html && len(alle) == 0 {
		return 0, verschluesselt, errGoogleAktivHTML
	}
	neu, err = g.verlauf.SchreibeAktivitaeten(alle)
	return neu, verschluesselt, err
}

// aktivHerunterladen lädt ein Archiv in eine Datei im Verlaufsordner. Die Adresse ist von Google
// signiert; Riegel schickt keinen eigenen Zugang mit.
func (g *GoogleDrive) aktivHerunterladen(ctx context.Context, adresse string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, adresse, nil)
	if err != nil {
		return "", ohneAdresse(err)
	}
	resp, err := g.laden.Do(req)
	if err != nil {
		return "", ohneAdresse(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		roh, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", googleFehlerVon(resp.StatusCode, roh)
	}
	if err := os.MkdirAll(g.verlauf.ordner, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(g.verlauf.ordner, ".google-*.zip")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, googleAktivMaxArchiv+1))
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil && n > googleAktivMaxArchiv {
		err = fmt.Errorf("%w: zu groß", errGoogleAktivUnlesbar)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// ohneAdresse nimmt die Adresse aus einem Fehler von net/http und net/url. Die Adresse eines
// Archivs ist signiert: Wer sie kennt, kann das Archiv laden. Sie gehört deshalb weder ins
// Protokoll noch in die Oberfläche.
func ohneAdresse(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("Archiv laden: %w", ue.Err)
	}
	return err
}

// googleAktivAuslesen liest ein Archiv. „Meine Aktivitäten“ kommen als JSON-Liste, der
// Chrome-Verlauf als Objekt mit „Browser History“. Andere Dateien übergeht es; HTML meldet es.
func googleAktivAuslesen(pfad string, ressourcen []string) (liste []VerlaufAktivitaet, verschluesselt, html bool, err error) {
	z, err := zip.OpenReader(pfad)
	if err != nil {
		return nil, false, false, fmt.Errorf("%w: %v", errGoogleAktivUnlesbar, err)
	}
	defer z.Close()
	if len(z.File) > 20000 {
		return nil, false, false, fmt.Errorf("%w: zu viele Dateien", errGoogleAktivUnlesbar)
	}
	ohneSuche := slices.Contains(ressourcen, "myactivity.search")
	ohneYouTube := slices.Contains(ressourcen, "myactivity.youtube")
	for _, f := range z.File {
		name := strings.ToLower(path.Base(f.Name))
		switch {
		case f.FileInfo().IsDir():
			continue
		case strings.HasSuffix(name, ".html") && strings.Contains(strings.ToLower(f.Name), "activity"):
			html = true
			continue
		case !strings.HasSuffix(name, ".json"):
			continue
		}
		if f.UncompressedSize64 > googleAktivMaxDatei {
			return nil, false, false, fmt.Errorf("%w: Datei zu groß", errGoogleAktivUnlesbar)
		}
		r, err := f.Open()
		if err != nil {
			return nil, false, false, fmt.Errorf("%w: %v", errGoogleAktivUnlesbar, err)
		}
		roh, err := io.ReadAll(io.LimitReader(r, googleAktivMaxDatei+1))
		_ = r.Close()
		if err != nil {
			return nil, false, false, fmt.Errorf("%w: %v", errGoogleAktivUnlesbar, err)
		}
		if len(roh) > googleAktivMaxDatei {
			return nil, false, false, fmt.Errorf("%w: Datei zu groß", errGoogleAktivUnlesbar)
		}
		l, v := googleAktivJSON(roh, ohneSuche, ohneYouTube)
		liste = append(liste, l...)
		verschluesselt = verschluesselt || v
	}
	return liste, verschluesselt, html, nil
}

// googleAktivJSON erkennt die Form einer JSON-Datei und liest ihre Einträge.
func googleAktivJSON(roh []byte, ohneSuche, ohneYouTube bool) (liste []VerlaufAktivitaet, verschluesselt bool) {
	roh = bytes.TrimSpace(bytes.TrimPrefix(roh, []byte("\xef\xbb\xbf")))
	var elemente []json.RawMessage
	chrome := false
	switch {
	case len(roh) > 0 && roh[0] == '[':
		if json.Unmarshal(roh, &elemente) != nil {
			return nil, false
		}
	case len(roh) > 0 && roh[0] == '{':
		var o map[string]json.RawMessage
		if json.Unmarshal(roh, &o) != nil || o["Browser History"] == nil || json.Unmarshal(o["Browser History"], &elemente) != nil {
			return nil, false
		}
		chrome = true
	default:
		return nil, false
	}
	for _, el := range elemente {
		el = bytes.TrimSpace(el)
		if len(el) == 0 || el[0] != '{' {
			// Google setzt einen Satz statt des Eintrags, wenn er verschlüsselt ist.
			verschluesselt = verschluesselt || (len(el) > 0 && el[0] == '"')
			continue
		}
		if chrome {
			var c googleChromeEintrag
			if json.Unmarshal(el, &c) == nil {
				if a, ok := c.aktivitaet(ohneSuche, ohneYouTube); ok {
					liste = append(liste, a)
				}
			}
			continue
		}
		var m googleMeinEintrag
		if json.Unmarshal(el, &m) == nil {
			if a, ok := m.aktivitaet(); ok {
				liste = append(liste, a)
			}
		}
	}
	return liste, verschluesselt
}
