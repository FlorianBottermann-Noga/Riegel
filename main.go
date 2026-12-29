// Riegel – Websites und Apps im Heimnetz und auf Geräten sperren.
// Normale und erweiterte Regeln; geschützte Änderungen benötigen den Master.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // Zeitzonen auch im schlanken Container (TZ=Europe/Berlin)

	"github.com/kardianos/service"
)

const hilfe = `Riegel %s – Websites auf allen Geräten der Familie sperren.

Installiert wird Riegel mit dem Installer im Paket (siehe docs/installation.md).

Verwendung:
  sainfra                      Filter mit Weboberfläche auf diesem Rechner starten
  sainfra lokal [--daten PFAD] [--web 127.0.0.1:8053] [--dns aus|127.0.0.53:53]
                [--upstream LISTE] [--agent-kopplung PFAD]
  sainfra core [Optionen wie lokal]
                               Webfilter als Dienst (so richtet ihn der Installer ein)
  sainfra agent --kopplung PFAD [Optionen]
                               Durchsetzung auf diesem Rechner: Namensauflösungsregel (Windows)
                               oder Hosts-Datei synchron halten
  sainfra gesundheit [127.0.0.1:8053]
                               prüfen, ob Riegel bereit ist
  sainfra version [--json]
  sainfra browser-installieren --konfig PFAD
                               Chrome-/Edge-URL-Agent für das angemeldete Betriebssystemkonto koppeln

Optionen „agent“:
  --kopplung PFAD     Kopplungsdatei, die der Webfilter mit --agent-kopplung schreibt
  --kopplung-folgen   Kopplungsdatei ist maßgeblich (lokale Kopplung durch den Webfilter-Dienst)
  --daten PFAD        Ordner für den Zustand der Durchsetzung
  --intervall DAUER   Abgleich-Intervall (Standard: 5m, mindestens 30s)
  --hosts-datei PFAD  Hosts-Datei (Standard: Systemvorgabe)
  --nrpt IP           Windows: gesperrte Domains samt Subdomains per Namensauflösungsregel an den
                      lokalen DNS-Filter unter IP leiten
  --einmal            nur einmal abgleichen und beenden
`

func main() {
	log.SetFlags(log.Ldate | log.Ltime)
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"lokal"}
	}
	var err error
	if strings.HasPrefix(args[0], "chrome-extension://") {
		if err := browserHost(args[0], os.Stdin, os.Stdout); err != nil {
			log.Print(err)
			os.Exit(1)
		}
		return
	}
	switch args[0] {
	case "lokal", "core":
		err = starteDienst(args[0], args[1:])
	case "browser-installieren":
		err = browserInstallieren(args[1:])
	case "agent":
		err = starteDienst("agent", args[1:])
	case "gesundheit":
		err = gesundheit(args[1:])
	case "version", "--version", "-v":
		if len(args) > 1 && args[1] == "--json" {
			err = json.NewEncoder(os.Stdout).Encode(buildInformation())
		} else {
			b := buildInformation()
			fmt.Printf("%s %s – Commit %s (%s)\n", produktName, version, b.Commit, b.Arbeitsbaum)
		}
	case "hilfe", "help", "-h", "--help":
		fmt.Printf(hilfe, version)
	default:
		fmt.Printf(hilfe, version)
		os.Exit(2)
	}
	if err != nil {
		log.Printf("Fehler: %v", err)
		os.Exit(1)
	}
}

// --- Konfiguration ---

// filterOptionen: Webfilter und Oberfläche auf diesem Rechner (lokal und core).
type filterOptionen struct {
	daten, web, dns, upstream, agentKopplung string
}

type agentOptionen struct {
	hostsDatei, daten, kopplung, nrpt string
	intervall                         time.Duration
	takt                              time.Duration // Abstand der Runden; 0 = 5 Sekunden, nur in Tests kürzer
	einmal, kopplungFolgen            bool
}

func parseAgent(args []string) (agentOptionen, error) {
	var o agentOptionen
	fs := flag.NewFlagSet("agent", flag.ContinueOnError)
	fs.StringVar(&o.kopplung, "kopplung", "", "")
	fs.StringVar(&o.hostsDatei, "hosts-datei", standardHostsDatei(), "")
	fs.StringVar(&o.daten, "daten", "", "")
	fs.DurationVar(&o.intervall, "intervall", 5*time.Minute, "")
	fs.BoolVar(&o.einmal, "einmal", false, "")
	fs.StringVar(&o.nrpt, "nrpt", "", "")
	fs.BoolVar(&o.kopplungFolgen, "kopplung-folgen", false, "")
	fs.Usage = func() { fmt.Printf(hilfe, version) }
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if o.kopplung == "" {
		return o, errors.New("--kopplung fehlt: Pfad der Kopplungsdatei, die der Webfilter schreibt")
	}
	if o.nrpt != "" {
		ip := net.ParseIP(o.nrpt)
		if ip == nil || !ip.IsLoopback() {
			return o, errors.New("--nrpt verlangt eine numerische Loopback-Adresse")
		}
	}
	if o.intervall < 30*time.Second {
		o.intervall = 30 * time.Second
	}
	if o.daten == "" {
		o.daten = standardDatenordner()
	}
	abs, err := filepath.Abs(o.daten)
	if err != nil {
		return o, err
	}
	o.daten = abs
	return o, nil
}

func standardDatenordner() string {
	exe, err := os.Executable()
	if err != nil {
		return "sainfra-daten"
	}
	if echt, err := filepath.EvalSymlinks(exe); err == nil {
		exe = echt
	}
	return filepath.Join(filepath.Dir(exe), "sainfra-daten")
}

func upstreamListe(s string) []string {
	var out []string
	for _, u := range strings.Split(s, ",") {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		if _, _, err := net.SplitHostPort(u); err != nil {
			u = net.JoinHostPort(strings.Trim(u, "[]"), "53")
		}
		out = append(out, u)
	}
	return out
}

// --- Ausführung (interaktiv oder als Systemdienst) ---

type programm struct {
	modus  string
	args   []string
	cancel context.CancelFunc
	fertig chan struct{}
}

func (p *programm) Start(s service.Service) error {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.fertig = make(chan struct{})
	bereit := make(chan error) // ungepuffert: Start empfängt genau einmal
	go func() {
		defer close(p.fertig)
		var err error
		switch p.modus {
		case "lokal", "core":
			err = laufeLokal(ctx, p.args, bereit)
		default:
			err = laufeAgent(ctx, p.args, bereit)
		}
		if err == nil {
			return
		}
		select {
		case bereit <- err: // Fehler beim Start → Start meldet ihn
		default:
			if errors.Is(err, errNeustart) {
				log.Printf("%v. Läuft Riegel nicht als Dienst, bitte von Hand starten.", err)
			} else {
				log.Printf("Fehler: %v", err)
			}
			os.Exit(1) // Fehler im Betrieb → beenden, die Dienstverwaltung startet neu
		}
	}()
	return <-bereit
}

func (p *programm) Stop(s service.Service) error {
	if p.cancel != nil {
		p.cancel()
		select {
		case <-p.fertig:
		case <-time.After(5 * time.Second):
		}
	}
	return nil
}

// dienstKonfig benennt den Dienst für die Dienstverwaltung. Eingerichtet werden die Dienste vom
// Installer; der Name ist für einen Dienst in einem eigenen Prozess nur eine Beschriftung.
func dienstKonfig(modus string, args []string) *service.Config {
	name := "SAInfraAgent"
	if modus == "lokal" || modus == "core" {
		name = "SAInfraCore"
	}
	return &service.Config{Name: name, DisplayName: name, Arguments: append([]string{modus}, args...)}
}

func starteDienst(modus string, args []string) error {
	// Optionen vorab prüfen, damit Tippfehler sofort auffallen.
	if modus == "lokal" || modus == "core" {
		if _, err := parseLokal(args); err != nil {
			return err
		}
	} else {
		o, err := parseAgent(args)
		if err != nil {
			return err
		}
		if o.einmal {
			if err := starteAgent(context.Background(), o); err != nil {
				return err
			}
			log.Printf("Abgleich erledigt.")
			return nil
		}
	}
	if !service.Interactive() {
		if err := logInDatei(modus); err != nil {
			return err
		}
	}
	p := &programm{modus: modus, args: args}
	s, err := service.New(p, dienstKonfig(modus, args))
	if err != nil {
		return err
	}
	return s.Run()
}

// laufeLokal startet Webfilter, Oberfläche, Heimnetz-Anschluss und den Zugang für Geräte.
func laufeLokal(ctx context.Context, args []string, bereit chan<- error) error {
	o, err := parseLokal(args)
	if err != nil {
		return err
	}
	if fertig, err := vollendeUebernahme(o.daten); err != nil {
		return fmt.Errorf("Sicherung konnte nicht übernommen werden: %w", err)
	} else if fertig {
		log.Printf("Riegel läuft jetzt mit den Daten aus der Sicherung.")
	}
	sp, err := LadeSpeicher(o.daten)
	if err != nil {
		return err
	}
	filter := NeuerDNSFilter(sp, upstreamListe(o.upstream))
	filter.SetzePause(sp.PauseBis())
	konfig := &Konfig{sp: sp, f: filter, grund: Grundwerte{Upstream: upstreamListe(o.upstream)}}
	konfig.Anwenden()
	filter.Starte(ctx, o.dns)
	go sp.FeedPflege(ctx)

	ln, err := net.Listen("tcp", o.web)
	if err != nil {
		return fmt.Errorf("Weboberfläche kann %s nicht öffnen: %w", o.web, err)
	}
	if o.agentKopplung != "" {
		// Kopplung für den Durchsetzungsdienst dieses Rechners (SAInfraAgent) bereitstellen.
		if err := sp.LokaleAgentKopplung(o.agentKopplung, "http://"+ln.Addr().String()); err != nil {
			return fmt.Errorf("Kopplung für die Durchsetzung nicht schreibbar: %w", err)
		}
	}
	web := NeuesWeb(sp, filter, konfig)
	// Heimnetz-Anschluss: dieselben Sperren für Geräte, deren DNS über diesen Rechner läuft.
	web.heimnetz = NeuesHeimnetz(ctx, filter)
	web.heimnetz.Setze(sp.Heimnetz().Adresse)
	// Meine Geräte: verschlüsselte Namensauflösung über den DuckDNS-Namen des Anschlusses.
	web.anschluss = NeuerAnschluss(ctx, sp)
	web.doh = NeuerDoH(ctx, sp, filter)
	// Verlauf der Geräte unter „Meine Geräte“: nur auf diesem Rechner, aus, bis er eingeschaltet wird.
	web.verlauf = NeuerVerlauf(sp)
	web.doh.SetzeVerlauf(web.verlauf)
	go web.verlauf.Pflege(ctx)
	// Auf Wunsch lädt Riegel den Verlauf in das eigene Google Drive.
	web.google = NeuesGoogleDrive(sp, web.verlauf)
	go web.google.Pflege(ctx)
	web.localHost = ln.Addr().String()
	srv := &http.Server{
		Handler:           web.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	neustart := make(chan struct{})
	web.neustart = sync.OnceFunc(func() { close(neustart) })
	beendet := make(chan struct{})
	go func() {
		defer close(beendet)
		select {
		case <-ctx.Done():
		case <-neustart:
		}
		sctx, c := context.WithTimeout(context.Background(), 3*time.Second)
		defer c()
		_ = srv.Shutdown(sctx) // wartet auf laufende Antworten
	}()

	url := "http://" + ln.Addr().String()
	log.Printf("Riegel %s – Datenordner: %s", version, o.daten)
	log.Printf("Weboberfläche: %s", url)
	if !sp.Eingerichtet() {
		log.Printf("Noch nicht eingerichtet – bitte die Weboberfläche öffnen.")
		if service.Interactive() && os.Getenv("CI") == "" {
			oeffneBrowser(url)
		}
	}
	bereit <- nil
	err = srv.Serve(ln)
	web.verlauf.Sichern()
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-beendet
	select {
	case <-neustart:
		return errNeustart
	default:
		return nil
	}
}

// errNeustart beendet Riegel, damit es mit den Daten aus einer Sicherung neu startet.
var errNeustart = errors.New("Neustart mit den Daten aus der Sicherung")

func laufeAgent(ctx context.Context, args []string, bereit chan<- error) error {
	o, err := parseAgent(args)
	if err != nil {
		return err
	}
	// Den Ordner der lokalen Durchsetzung (--kopplung-folgen) schützt die Windows-Installation wie den Core-Ordner.
	if !service.Interactive() && !o.kopplungFolgen {
		if err := schuetzeOrdner(o.daten); err != nil {
			return err
		}
	}
	bereit <- nil
	return starteAgent(ctx, o)
}

// Dienstlogs liegen im geschützten Komponentenordner der Installation.
func logInDatei(modus string) error {
	_, root := systemPfade()
	if modus == "core" {
		root = filepath.Join(root, "Core")
	}
	if modus == "agent" {
		root = filepath.Join(root, "Agent")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	path := filepath.Join(root, "sainfra.log")
	if st, err := os.Stat(path); err == nil && st.Size() > 1<<20 {
		_ = os.Remove(path + ".alt")
		if err := os.Rename(path, path+".alt"); err != nil {
			return err
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("Dienstlog nicht verfügbar: %w", err)
	}
	log.SetOutput(io.MultiWriter(file, os.Stderr))
	return nil
}

func oeffneBrowser(url string) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		c = exec.Command("open", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	_ = c.Start()
}

// Systempfade: nur Administratoren dürfen dort schreiben. Das Programm läuft als Dienst mit
// höchsten Rechten – läge es in einem für alle beschreibbaren Ordner, könnte jeder es austauschen.
func systemPfade() (programm, daten string) {
	switch runtime.GOOS {
	case "windows":
		pf, pd := os.Getenv("ProgramFiles"), os.Getenv("ProgramData")
		if pf == "" {
			pf = `C:\Program Files`
		}
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pf, "SlowAutomatics Infrastructure", "sainfra.exe"), filepath.Join(pd, "SlowAutomatics Infrastructure")
	case "darwin":
		return "/Library/Application Support/SlowAutomatics Infrastructure/sainfra", "/Library/Application Support/SlowAutomatics Infrastructure/daten"
	default:
		return "/opt/sainfra/sainfra", "/var/lib/sainfra"
	}
}

// gesundheit prüft Weboberfläche und aktiviertes DNS über UDP/TCP.
func gesundheit(args []string) error {
	ziel := "127.0.0.1:8053"
	if len(args) > 0 {
		ziel = args[0]
	}
	ziel = lokalePruefAdresse(ziel)
	c := &http.Client{Timeout: 4 * time.Second}
	resp, err := c.Get("http://" + ziel + "/api/bereit")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Riegel ist nicht bereit: Status %s", resp.Status)
	}
	var antwort struct {
		Bereit bool `json:"bereit"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&antwort); err != nil {
		return fmt.Errorf("ungültige Bereitschaftsantwort: %w", err)
	}
	if !antwort.Bereit {
		return errors.New("Riegel ist nicht bereit")
	}
	return nil
}
