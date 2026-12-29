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
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Aktualisieren über die Oberfläche. Der Webfilter läuft ohne Administratorrechte und kann sich
// nicht selbst ersetzen. Er merkt sich nur den Wunsch; der Agent dieses Rechners holt ihn ab und
// macht dann dasselbe wie der Befehl aus dem README: neueste Version bei GitHub erfragen, Paket
// laden, Prüfsumme vergleichen, Installer starten. Aus dem Wunsch übernimmt er nichts, weder
// Adresse noch Version. Wer den Webfilter übernähme, könnte so höchstens eine echte, neuere
// Version von Riegel installieren lassen.
//
// Der Installer hält beide Dienste an. Deshalb läuft er abgelöst vom Agenten und legt sein Ergebnis
// in den Ordner „Aktualisierung“; der wieder gestartete Agent liest es und räumt auf.

const (
	releaseQuelle      = "https://api.github.com/repos/FlorianBottermann-Noga/Riegel/releases/latest"
	releaseDownload    = "https://github.com/FlorianBottermann-Noga/Riegel/releases/download/"
	maxPaket           = 200 << 20
	maxPaketOffen      = 600 << 20
	aktualisierungZeit = 15 * time.Minute // danach gilt ein Lauf ohne Ergebnis als abgebrochen
	aktualisierungTakt = 5 * time.Second

	ergebnisDatei  = "ergebnis"
	protokollDatei = "protokoll.txt"
)

var (
	releaseTag    = regexp.MustCompile(`^v([0-9]+\.[0-9]+\.[0-9]+)$`)
	releaseSumme  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	releasePakete = map[string]*regexp.Regexp{
		"windows/amd64": regexp.MustCompile(`^Riegel-[0-9][0-9.]*-Windows\.zip$`),
		"linux/amd64":   regexp.MustCompile(`^Riegel-[0-9][0-9.]*-Linux\.tar\.gz$`),
	}
)

type release struct {
	Version, Name, Summe, Adresse string
}

// quelleUndDownload: RIEGEL_QUELLE nutzt nur die automatische Prüfung, und nur auf diesem Rechner.
// Die Umgebung der Dienste können nur Administratoren ändern.
func quelleUndDownload() (quelle, download string) {
	q := os.Getenv("RIEGEL_QUELLE")
	if ort := "http://127.0.0.1:"; strings.HasPrefix(q, ort) {
		if port, _, ok := strings.Cut(strings.TrimPrefix(q, ort), "/"); ok {
			return q, ort + port + "/"
		}
	}
	return releaseQuelle, releaseDownload
}

func aktualisierungClient(quelle string) *http.Client {
	return &http.Client{CheckRedirect: func(r *http.Request, bisher []*http.Request) error {
		if len(bisher) >= 5 || (r.URL.Scheme != "https" && strings.HasPrefix(quelle, "https:")) {
			return errors.New("unerwartete Weiterleitung")
		}
		return nil
	}}
}

func holeBegrenzt(ctx context.Context, c *http.Client, adresse string, grenze int64) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, adresse, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "Riegel/"+version)
	antwort, err := c.Do(r)
	if err != nil {
		return nil, err
	}
	defer antwort.Body.Close()
	if antwort.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Status %s", antwort.Status)
	}
	b, err := io.ReadAll(io.LimitReader(antwort.Body, grenze+1))
	if err == nil && int64(len(b)) > grenze {
		err = errors.New("Antwort zu groß")
	}
	return b, err
}

// neuestesRelease fragt GitHub nach der neuesten Version und ihrem Paket für dieses System.
func neuestesRelease(ctx context.Context, system string) (release, error) {
	quelle, download := quelleUndDownload()
	ctx, stopp := context.WithTimeout(ctx, 20*time.Second)
	defer stopp()
	b, err := holeBegrenzt(ctx, aktualisierungClient(quelle), quelle, 4<<20)
	if err != nil {
		log.Printf("Aktualisierung: %v", err)
		return release{}, errors.New("GitHub ist nicht erreichbar oder nimmt gerade keine Anfragen an. Bitte später noch einmal versuchen.")
	}
	return releaseAus(b, system, download)
}

func releaseAus(b []byte, system, download string) (release, error) {
	var antwort struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name    string `json:"name"`
			Digest  string `json:"digest"`
			Adresse string `json:"browser_download_url"`
		} `json:"assets"`
	}
	muster, ok := releasePakete[system]
	if !ok {
		return release{}, errors.New("Für diesen Rechner gibt es kein fertiges Paket.")
	}
	if err := json.Unmarshal(b, &antwort); err != nil {
		return release{}, errors.New("GitHub antwortet unerwartet. Bitte später noch einmal versuchen.")
	}
	tag := releaseTag.FindStringSubmatch(antwort.Tag)
	if tag == nil {
		return release{}, errors.New("Keine veröffentlichte Version gefunden.")
	}
	for _, a := range antwort.Assets {
		if !muster.MatchString(a.Name) {
			continue
		}
		if !releaseSumme.MatchString(a.Digest) {
			return release{}, errors.New("GitHub nennt keine Prüfsumme. Es wurde nichts installiert.")
		}
		if !strings.HasPrefix(a.Adresse, download) {
			return release{}, errors.New("Das Paket liegt an einer unerwarteten Adresse. Es wurde nichts installiert.")
		}
		return release{Version: tag[1], Name: a.Name, Summe: strings.TrimPrefix(a.Digest, "sha256:"), Adresse: a.Adresse}, nil
	}
	return release{}, errors.New("Keine veröffentlichte Version für diesen Rechner gefunden.")
}

// ladePaket lädt das Paket und entpackt es, wenn die Prüfsumme stimmt.
func ladePaket(ctx context.Context, r release, ziel string) error {
	quelle, _ := quelleUndDownload()
	ctx, stopp := context.WithTimeout(ctx, 10*time.Minute)
	defer stopp()
	b, err := holeBegrenzt(ctx, aktualisierungClient(quelle), r.Adresse, maxPaket)
	if err != nil {
		log.Printf("Aktualisierung: %v", err)
		return errors.New("Der Download ist fehlgeschlagen. Es wurde nichts installiert.")
	}
	if h := sha256.Sum256(b); hex.EncodeToString(h[:]) != r.Summe {
		return errors.New("Die Prüfsumme stimmt nicht. Es wurde nichts installiert.")
	}
	if strings.HasSuffix(r.Name, ".zip") {
		err = entpackeZip(b, ziel)
	} else {
		err = entpackeTarGz(b, ziel)
	}
	if err != nil {
		log.Printf("Aktualisierung: %v", err)
		return errors.New("Das Paket lässt sich nicht entpacken. Es wurde nichts installiert.")
	}
	return nil
}

func entpackeZip(b []byte, ziel string) error {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return err
	}
	rest := int64(maxPaketOffen)
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !f.Mode().IsRegular() {
			return errors.New("unerwarteter Eintrag " + f.Name)
		}
		q, err := f.Open()
		if err != nil {
			return err
		}
		err = schreibePaketDatei(ziel, f.Name, q, &rest)
		_ = q.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func entpackeTarGz(b []byte, ziel string) error {
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	rest := int64(maxPaketOffen)
	t := tar.NewReader(gz)
	for {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
		default:
			return errors.New("unerwarteter Eintrag " + h.Name)
		}
		if err := schreibePaketDatei(ziel, h.Name, t, &rest); err != nil {
			return err
		}
	}
}

func schreibePaketDatei(ziel, name string, q io.Reader, rest *int64) error {
	name = path.Clean(name)
	if !filepath.IsLocal(filepath.FromSlash(name)) || strings.ContainsAny(name, `\:`) {
		return errors.New("unerwarteter Name " + name)
	}
	pfad := filepath.Join(ziel, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(pfad), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(pfad, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(q, *rest+1))
	if *rest -= n; err == nil && *rest < 0 {
		err = errors.New("Paket zu groß")
	}
	return errors.Join(err, f.Close())
}

// Der Installer läuft in einem kleinen Skript, das seine Meldungen und zuletzt seinen Code ablegt.
// Beide Skripte bleiben reines ASCII: Windows PowerShell 5.1 liest sie ohne BOM.
const starterLinux = `cd "$(dirname "$0")" || exit 1
sh paket/riegel-installieren.sh >protokoll.txt 2>&1 </dev/null
echo $? >ergebnis.neu
mv ergebnis.neu ergebnis
`

const starterWindows = `$ErrorActionPreference = 'Continue'
$ordner = Split-Path -Parent $MyInvocation.MyCommand.Path
$ps = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
& $ps -NoProfile -NonInteractive -ExecutionPolicy Bypass -File (Join-Path $ordner 'paket\riegel-installieren.ps1') 2>&1 |
    Out-File -LiteralPath (Join-Path $ordner 'protokoll.txt') -Encoding utf8
$code = $LASTEXITCODE
[IO.File]::WriteAllText((Join-Path $ordner 'ergebnis.neu'), [string]$code)
Move-Item -LiteralPath (Join-Path $ordner 'ergebnis.neu') -Destination (Join-Path $ordner 'ergebnis')
`

// agentAuftrag ist die Antwort des Webfilters auf die Frage des Agenten, ob es etwas zu tun gibt.
type agentAuftrag struct {
	Aktualisieren bool `json:"aktualisieren"`
}

// agentMeldung sagt dem Webfilter, wie es ausging. Fehler ist leer, wenn alles geklappt hat.
type agentMeldung struct {
	Fehler string `json:"fehler"`
}

// aktualisierer erledigt den Wunsch auf der Seite des Agenten.
type aktualisierer struct {
	ordner string // „Aktualisierung“ neben den Daten des Agenten, nur für Administratoren
	system string
	starte func(ordner string) error // startet den Installer, abgelöst vom Agenten
	jetzt  func() time.Time
	warten string // Meldung, die der Webfilter noch nicht bekommen hat
	offen  bool   // es gibt eine solche Meldung
}

func neuerAktualisierer(daten string) *aktualisierer {
	a := &aktualisierer{ordner: filepath.Join(filepath.Dir(daten), "Aktualisierung"),
		system: runtime.GOOS + "/" + runtime.GOARCH, starte: starteInstaller, jetzt: time.Now}
	if _, ok := releasePakete[a.system]; !ok {
		return nil
	}
	if runtime.GOOS == "linux" {
		if _, err := exec.LookPath("systemd-run"); err != nil {
			return nil
		}
	}
	return a
}

func (a *aktualisierer) laufe(ctx context.Context, k BrowserKonfig) {
	t := time.NewTicker(aktualisierungTakt)
	defer t.Stop()
	for {
		a.runde(ctx, k)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (a *aktualisierer) runde(ctx context.Context, k BrowserKonfig) {
	if text, fertig := a.ergebnis(); fertig {
		a.warten, a.offen = text, true
	}
	if a.offen {
		if browserAnfrage(k, "/api/v2/agent/ergebnis", agentMeldung{Fehler: a.warten}, &map[string]any{}) != nil {
			return
		}
		a.offen = false
	}
	var auftrag agentAuftrag
	if browserAnfrage(k, "/api/v2/agent/auftrag", nil, &auftrag) != nil || !auftrag.Aktualisieren {
		return
	}
	if err := a.aktualisiere(ctx); err != nil {
		log.Printf("Aktualisierung nicht gestartet: %v", err)
		a.warten, a.offen = err.Error(), true
	}
}

// ergebnis liest, was der Installer hinterlassen hat, und räumt auf. Nach einem Fehler bleibt
// sein Protokoll liegen, bis zum nächsten Versuch.
func (a *aktualisierer) ergebnis() (text string, fertig bool) {
	start, err := os.Stat(filepath.Join(a.ordner, "start"))
	if err != nil {
		return "", false
	}
	b, err := os.ReadFile(filepath.Join(a.ordner, ergebnisDatei))
	switch {
	case err == nil && strings.TrimSpace(string(b)) == "0":
		log.Printf("Aktualisierung abgeschlossen. Es läuft Riegel %s.", version)
		_ = os.RemoveAll(a.ordner)
		return "", true
	case err == nil:
		text = "Die Aktualisierung ist nicht gelungen."
	case a.jetzt().Sub(start.ModTime()) > aktualisierungZeit:
		text = "Die Aktualisierung wurde unterbrochen."
	default:
		return "", false // läuft noch
	}
	log.Printf("%s Einzelheiten: %s", text, filepath.Join(a.ordner, protokollDatei))
	eintraege, _ := os.ReadDir(a.ordner)
	for _, e := range eintraege {
		if e.Name() != protokollDatei {
			_ = os.RemoveAll(filepath.Join(a.ordner, e.Name()))
		}
	}
	return text + " Es läuft Riegel " + version + ".", true
}

func (a *aktualisierer) aktualisiere(ctx context.Context) error {
	if _, err := os.Stat(filepath.Join(a.ordner, "start")); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("Eine Aktualisierung läuft schon.")
	}
	r, err := neuestesRelease(ctx, a.system)
	if err != nil {
		return err
	}
	if !versionNeuer(r.Version, version) {
		return errors.New("Riegel ist schon auf dem neuesten Stand.")
	}
	log.Printf("Aktualisierung von Riegel %s auf %s.", version, r.Version)
	platz := errors.New("Der Ordner für die Aktualisierung lässt sich nicht anlegen. Es wurde nichts installiert.")
	if err := os.RemoveAll(a.ordner); err != nil {
		log.Printf("Aktualisierung: %v", err)
		return platz
	}
	if err := schuetzeOrdner(a.ordner); err != nil {
		log.Printf("Aktualisierung: %v", err)
		return platz
	}
	paket := filepath.Join(a.ordner, "paket")
	if err := os.Mkdir(paket, 0o700); err != nil {
		return platz
	}
	if err := ladePaket(ctx, r, paket); err != nil {
		_ = os.RemoveAll(a.ordner)
		return err
	}
	// „start“ markiert den Lauf; ohne ergebnis läuft er noch.
	err = os.WriteFile(filepath.Join(a.ordner, "start"), []byte(r.Version+"\n"), 0o600)
	if err == nil {
		err = a.starte(a.ordner)
	}
	if err != nil {
		log.Printf("Aktualisierung: %v", err)
		_ = os.RemoveAll(a.ordner)
		return errors.New("Der Installer ließ sich nicht starten. Es wurde nichts installiert.")
	}
	return nil
}
