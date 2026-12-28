package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/net/publicsuffix"
)

// Verlauf hält fest, welche Websites die Geräte unter „Meine Geräte“ aufgerufen haben: Gerät,
// Website (registrierbare Domain), erste und letzte Anfrage eines Besuchs, Zahl der Anfragen
// und ob die Website gesperrt war. Gespeichert wird nur auf diesem Rechner, eine Datei je Tag
// im Ordner „verlauf“ neben sainfra.json. Riegel sieht nur Namen, keine Seiten innerhalb einer
// Website und keine Inhalte. Die Dauer ist geschätzt: Ein Besuch endet, wenn das Gerät
// verlaufLuecke lang nichts mehr zu dieser Website gefragt hat.
// Siehe docs/verlauf.md.

const (
	verlaufLuecke        = 10 * time.Minute
	verlaufMaxOffen      = 5000 // gleichzeitig offene Besuche; darüber verwirft Riegel neue
	verlaufMaxNamen      = 8    // Namen je Besuch, etwa www.youtube.com und m.youtube.com
	verlaufTagFormat     = "2006-01-02"
	verlaufStandardFrist = 3
)

// Wählbare Fristen in Monaten, nach denen Riegel den Verlauf löscht.
var verlaufFristen = []int{3, 6, 9, 12}

// Je Tag „JJJJ-MM-TT.jsonl“ (Besuche) und „JJJJ-MM-TT.google.jsonl“ (Aktivitäten aus Google).
var verlaufDateiMuster = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})(\.google)?\.jsonl$`)

func verlaufFristGueltig(m int) bool { return slices.Contains(verlaufFristen, m) }

// VerlaufEinstellung steht in sainfra.json unter „verlauf“. Ohne Eintrag ist der Verlauf aus.
type VerlaufEinstellung struct {
	An     bool `json:"an"`
	Monate int  `json:"monate"`
}

// VerlaufBesuch ist eine Zeile in der Datei eines Tages (kurze Namen halten die Dateien klein).
type VerlaufBesuch struct {
	Geraet    string    `json:"g"`
	Website   string    `json:"w"`
	Von       time.Time `json:"von"`
	Bis       time.Time `json:"bis"`
	Anfragen  int       `json:"n"`
	Gesperrt  bool      `json:"s,omitempty"`
	Kurz      bool      `json:"k,omitempty"` // erlaubt, weil „Kurz erlauben“ die Sperre geöffnet hatte
	Unterwegs bool      `json:"u,omitempty"` // erste Anfrage kam über das Internet, nicht aus dem Heimnetz
	Namen     []string  `json:"h,omitempty"`
}

type verlaufSchluessel struct {
	geraet, website string
	gesperrt        bool
}

// VerlaufStand beschreibt, was gespeichert ist.
type VerlaufStand struct {
	Tage      int    `json:"tage"`
	Bytes     int64  `json:"bytes"`
	Aeltester string `json:"aeltester,omitempty"`
	Verworfen uint64 `json:"verworfen,omitempty"`
}

type Verlauf struct {
	sp     *Speicher
	ordner string
	jetzt  func() time.Time

	an     atomic.Bool
	monate atomic.Int32

	mu        sync.Mutex
	offen     map[verlaufSchluessel]*VerlaufBesuch
	verworfen uint64

	dateiMu sync.Mutex // Schreiben und Löschen der Tagesdateien
}

func NeuerVerlauf(sp *Speicher) *Verlauf {
	v := &Verlauf{
		sp: sp, ordner: filepath.Join(sp.Ordner(), "verlauf"),
		jetzt: time.Now, offen: map[verlaufSchluessel]*VerlaufBesuch{},
	}
	v.resteEntfernen()
	v.Anwenden()
	return v
}

// Anwenden übernimmt die gespeicherte Einstellung. Beim Ausschalten schreibt Riegel die
// offenen Besuche noch weg; danach kommt nichts mehr dazu.
func (v *Verlauf) Anwenden() {
	e := v.sp.VerlaufEinstellungen()
	v.monate.Store(int32(e.Monate))
	if war := v.an.Swap(e.An); war && !e.An {
		v.Sichern()
	}
}

// Anfrage nimmt eine beantwortete Frage eines Geräts auf. Gezählt werden nur Fragen nach
// Adressen (A, AAAA, HTTPS); andere Arten stellen meist das System im Hintergrund.
func (v *Verlauf) Anfrage(geraet, name string, typ uint16, gesperrt, kurz, unterwegs bool) {
	if v == nil || !v.an.Load() || geraet == "" {
		return
	}
	switch typ {
	case dns.TypeA, dns.TypeAAAA, dns.TypeHTTPS:
	default:
		return
	}
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	website := verlaufWebsite(name)
	if website == "" {
		return
	}
	jetzt := v.jetzt().Truncate(time.Second)
	var fertig []VerlaufBesuch
	v.mu.Lock()
	k := verlaufSchluessel{geraet, website, gesperrt}
	b := v.offen[k]
	if b != nil && jetzt.Sub(b.Bis) > verlaufLuecke {
		fertig = append(fertig, *b)
		delete(v.offen, k)
		b = nil
	}
	if b == nil {
		if len(v.offen) >= verlaufMaxOffen {
			v.verworfen++
			v.mu.Unlock()
			v.schreibe(fertig)
			return
		}
		b = &VerlaufBesuch{Geraet: geraet, Website: website, Von: jetzt, Bis: jetzt, Gesperrt: gesperrt, Unterwegs: unterwegs}
		v.offen[k] = b
	}
	if jetzt.After(b.Bis) {
		b.Bis = jetzt
	}
	b.Anfragen++
	b.Kurz = b.Kurz || kurz
	if len(b.Namen) < verlaufMaxNamen && !slices.Contains(b.Namen, name) {
		b.Namen = append(b.Namen, name)
	}
	v.mu.Unlock()
	v.schreibe(fertig)
}

// verlaufWebsite liefert die Website zu einem Namen (youtube.com für i.ytimg.youtube.com) oder
// "", wenn der Name in keinen Verlauf gehört (lokale Namen, Adressen, Rückwärtsauflösung).
func verlaufWebsite(name string) string {
	if !strings.Contains(name, ".") || strings.HasSuffix(name, ".arpa") || istLokal(name) || net.ParseIP(name) != nil {
		return ""
	}
	website := verlaufGrob(name)
	if website == "" {
		return ""
	}
	// Ist das selbst eine private Endung der Liste (blogspot.com, github.io, pages.dev), dann
	// liegen darunter fremde Websites. Riegel zeigt sie einzeln; die Endung als Ganzes ließe
	// sich auch nicht sperren. Nur für den Namen der Endung selbst gibt es nichts Genaueres.
	if endung, _ := publicsuffix.PublicSuffix(website); endung == website {
		if genau, err := publicsuffix.EffectiveTLDPlusOne(name); err == nil {
			return genau
		}
	}
	return website
}

// verlaufGrob liefert die registrierbare Domain nur nach den Endungen der Registrare (ICANN).
// Private Einträge der Liste zählen hier nicht: example.s3.amazonaws.com bleibt amazonaws.com.
func verlaufGrob(name string) string {
	endung := name
	for {
		ps, icann := publicsuffix.PublicSuffix(endung)
		i := strings.IndexByte(ps, '.')
		if icann || i < 0 {
			endung = ps
			break
		}
		endung = ps[i+1:]
	}
	rest, ok := strings.CutSuffix(name, "."+endung)
	if !ok || rest == "" {
		return ""
	}
	if i := strings.LastIndexByte(rest, '.'); i >= 0 {
		rest = rest[i+1:]
	}
	return rest + "." + endung
}

// Pflege schließt Besuche, zu denen lange nichts mehr kam, und löscht stündlich, was älter
// als die Frist ist. Beim Beenden schreibt sie die offenen Besuche weg.
func (v *Verlauf) Pflege(ctx context.Context) {
	v.Aufraeumen()
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	letzte := v.jetzt()
	for {
		select {
		case <-ctx.Done():
			v.Sichern()
			return
		case <-t.C:
			v.schliesseAlte()
			if v.jetzt().Sub(letzte) >= time.Hour {
				v.Aufraeumen()
				letzte = v.jetzt()
			}
		}
	}
}

func (v *Verlauf) schliesseAlte() {
	jetzt := v.jetzt()
	var fertig []VerlaufBesuch
	v.mu.Lock()
	for k, b := range v.offen {
		if jetzt.Sub(b.Bis) > verlaufLuecke {
			fertig = append(fertig, *b)
			delete(v.offen, k)
		}
	}
	v.mu.Unlock()
	v.schreibe(fertig)
}

// Sichern schreibt alle offenen Besuche weg, etwa beim Beenden.
func (v *Verlauf) Sichern() {
	v.mu.Lock()
	fertig := make([]VerlaufBesuch, 0, len(v.offen))
	for k, b := range v.offen {
		fertig = append(fertig, *b)
		delete(v.offen, k)
	}
	v.mu.Unlock()
	v.schreibe(fertig)
}

func verlaufTag(t time.Time) string { return t.In(time.Local).Format(verlaufTagFormat) }

func (v *Verlauf) datei(tag string) string { return filepath.Join(v.ordner, tag+".jsonl") }

// schreibe hängt Besuche an die Datei ihres Anfangstages an.
func (v *Verlauf) schreibe(besuche []VerlaufBesuch) {
	if len(besuche) == 0 {
		return
	}
	sort.Slice(besuche, func(i, j int) bool { return besuche[i].Von.Before(besuche[j].Von) })
	jeTag := map[string][]byte{}
	var tage []string
	for _, b := range besuche {
		zeile, err := json.Marshal(b)
		if err != nil {
			continue
		}
		tag := verlaufTag(b.Von)
		if _, ok := jeTag[tag]; !ok {
			tage = append(tage, tag)
		}
		jeTag[tag] = append(append(jeTag[tag], zeile...), '\n')
	}
	v.dateiMu.Lock()
	defer v.dateiMu.Unlock()
	if err := os.MkdirAll(v.ordner, 0o700); err != nil {
		log.Printf("Verlauf: Ordner nicht anlegbar: %v", err)
		return
	}
	grenze := v.grenze()
	for _, tag := range tage {
		if tag < grenze {
			continue
		}
		f, err := os.OpenFile(v.datei(tag), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			log.Printf("Verlauf: %v", err)
			continue
		}
		if _, err := f.Write(jeTag[tag]); err != nil {
			log.Printf("Verlauf: %v", err)
		}
		_ = f.Close()
	}
}

// grenze ist der erste Tag, der noch im Verlauf bleibt.
func (v *Verlauf) grenze() string {
	jetzt := v.jetzt().In(time.Local)
	heute := time.Date(jetzt.Year(), jetzt.Month(), jetzt.Day(), 0, 0, 0, 0, time.Local)
	monate := int(v.monate.Load())
	if !verlaufFristGueltig(monate) {
		monate = verlaufStandardFrist
	}
	return heute.AddDate(0, -monate, 0).Format(verlaufTagFormat)
}

var errVerlaufKeinOrdner = errors.New("an der Stelle des Verlaufsordners liegt kein Ordner")

// dateien liefert die Tage mit einer Datei, aufsteigend. Einen Ordner, den es noch nicht gibt,
// liest es als leer. Jeder andere Lesefehler kommt zurück: „Kein Tag“ und „nicht lesbar“ sind
// verschieden, sonst löschte der Abgleich mit Google Drive dort alle Tage.
//
// „Gibt es noch nicht“ gilt nur, wenn der Datenordner da ist und an der Stelle nichts liegt.
// Das prüft Riegel selbst, statt sich auf den Fehler beim Lesen zu verlassen: Je nach System
// sieht eine Datei an dieser Stelle oder ein fehlender Datenordner (etwa ein Laufwerk, das
// gerade nicht da ist) sonst aus wie ein leerer oder noch nicht angelegter Ordner.
func (v *Verlauf) dateien() ([]string, error) {
	info, err := os.Stat(v.ordner)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if daten, datenErr := os.Stat(filepath.Dir(v.ordner)); datenErr != nil || !daten.IsDir() {
			return nil, err
		}
		return nil, nil
	case err != nil:
		return nil, err
	case !info.IsDir():
		return nil, errVerlaufKeinOrdner
	}
	eintraege, err := os.ReadDir(v.ordner)
	if err != nil {
		return nil, err
	}
	var tage []string
	for _, e := range eintraege {
		if m := verlaufDateiMuster.FindStringSubmatch(e.Name()); m != nil && e.Type().IsRegular() {
			tage = append(tage, m[1])
		}
	}
	sort.Strings(tage)
	return slices.Compact(tage), nil
}

// tagEntfernen löscht beide Dateien eines Tages. Der Aufrufer hält dateiMu.
func (v *Verlauf) tagEntfernen(tag string) error {
	var fehler []error
	for _, p := range []string{v.datei(tag), v.aktivDatei(tag)} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			fehler = append(fehler, err)
		}
	}
	return errors.Join(fehler...)
}

// resteEntfernen räumt halb geschriebene Dateien und Downloads auf, die ein Absturz
// hinterlassen hat.
func (v *Verlauf) resteEntfernen() {
	eintraege, err := os.ReadDir(v.ordner)
	if err != nil {
		return
	}
	for _, e := range eintraege {
		if n := e.Name(); e.Type().IsRegular() && (strings.HasPrefix(n, ".schreibt-") || strings.HasPrefix(n, ".google-")) {
			_ = os.Remove(filepath.Join(v.ordner, n))
		}
	}
}

// Aufraeumen löscht die Tage vor der Frist und liefert, wie viele Tage es waren. Ihre Dateien
// in Google Drive entfernt der nächste Abgleich.
func (v *Verlauf) Aufraeumen() int {
	v.dateiMu.Lock()
	defer v.dateiMu.Unlock()
	grenze, n := v.grenze(), 0
	tage, err := v.dateien()
	if err != nil {
		log.Printf("Verlauf: %v", err)
	}
	for _, tag := range tage {
		if tag >= grenze {
			break
		}
		if err := v.tagEntfernen(tag); err == nil {
			n++
		} else {
			log.Printf("Verlauf: %v", err)
		}
	}
	return n
}

// Loeschen entfernt den ganzen Verlauf, auch die offenen Besuche. Die Dateien in Google Drive
// entfernt der nächste Abgleich.
func (v *Verlauf) Loeschen() error {
	v.mu.Lock()
	clear(v.offen)
	v.verworfen = 0
	v.mu.Unlock()
	var fehler []error
	v.dateiMu.Lock()
	tage, err := v.dateien()
	if err != nil {
		fehler = append(fehler, err)
	}
	for _, tag := range tage {
		if err := v.tagEntfernen(tag); err != nil {
			fehler = append(fehler, err)
		}
	}
	v.dateiMu.Unlock()
	return errors.Join(fehler...)
}

// Tag liefert alle Besuche eines Tages: die geschriebenen und die noch offenen.
func (v *Verlauf) Tag(tag string) ([]VerlaufBesuch, error) {
	var besuche []VerlaufBesuch
	if tag >= v.grenze() {
		v.dateiMu.Lock()
		f, err := os.Open(v.datei(tag))
		if err == nil {
			s := bufio.NewScanner(f)
			s.Buffer(make([]byte, 64<<10), 1<<20)
			for s.Scan() {
				var b VerlaufBesuch
				if json.Unmarshal(s.Bytes(), &b) == nil && b.Website != "" {
					besuche = append(besuche, b)
				}
			}
			err = s.Err()
			_ = f.Close()
		}
		v.dateiMu.Unlock()
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	v.mu.Lock()
	for _, b := range v.offen {
		if verlaufTag(b.Von) == tag {
			k := *b
			k.Namen = slices.Clone(b.Namen)
			besuche = append(besuche, k)
		}
	}
	v.mu.Unlock()
	return besuche, nil
}

// Tage liefert die Tage mit Einträgen, aufsteigend, heute eingeschlossen, solange ein Besuch
// läuft. Ist der Ordner nicht lesbar, fehlen die gespeicherten Tage; wer daraus etwas löscht,
// nimmt TageGelesen.
func (v *Verlauf) Tage() []string {
	tage, _ := v.TageGelesen()
	return tage
}

// TageGelesen liefert dasselbe wie Tage und dazu den Fehler, wenn der Ordner nicht lesbar war.
func (v *Verlauf) TageGelesen() ([]string, error) {
	grenze := v.grenze()
	v.dateiMu.Lock()
	tage, err := v.dateien()
	tage = slices.DeleteFunc(tage, func(t string) bool { return t < grenze })
	v.dateiMu.Unlock()
	v.mu.Lock()
	for _, b := range v.offen {
		if t := verlaufTag(b.Von); !slices.Contains(tage, t) {
			tage = append(tage, t)
		}
	}
	v.mu.Unlock()
	sort.Strings(tage)
	if tage == nil {
		tage = []string{} // in JSON eine leere Liste, kein null
	}
	return tage, err
}

func (v *Verlauf) Stand() VerlaufStand {
	v.dateiMu.Lock()
	tage, _ := v.dateien()
	var s VerlaufStand
	for _, tag := range tage {
		for _, p := range []string{v.datei(tag), v.aktivDatei(tag)} {
			if info, err := os.Stat(p); err == nil {
				s.Bytes += info.Size()
			}
		}
	}
	v.dateiMu.Unlock()
	s.Tage = len(tage)
	if len(tage) > 0 {
		s.Aeltester = tage[0]
	}
	v.mu.Lock()
	s.Verworfen = v.verworfen
	v.mu.Unlock()
	return s
}

// VerlaufEinstellungen liefert die gespeicherte Einstellung; ohne Eintrag ist der Verlauf aus.
func (s *Speicher) VerlaufEinstellungen() VerlaufEinstellung {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.z.Verlauf == nil {
		return VerlaufEinstellung{Monate: verlaufStandardFrist}
	}
	e := *s.z.Verlauf
	if !verlaufFristGueltig(e.Monate) {
		e.Monate = verlaufStandardFrist
	}
	return e
}

func (s *Speicher) SetzeVerlaufEinstellungen(e VerlaufEinstellung) error {
	if !verlaufFristGueltig(e.Monate) {
		return errors.New("Bitte 3, 6, 9 oder 12 Monate wählen.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	alt := s.z.Verlauf
	s.z.Verlauf = &e
	if err := s.sichern(); err != nil {
		s.z.Verlauf = alt
		return err
	}
	return nil
}

// Dienste, die Apps und Systeme im Hintergrund fragen: Anmeldung beim Hersteller, Inhalte
// ausliefern (CDN), Zertifikate prüfen, Werbung und Messung. Der Verlauf blendet sie zunächst
// aus; „Alle Anfragen zeigen“ zeigt sie. Die Liste ist bewusst kurz und eine Schätzung.
// Abfragen über verlaufIstHintergrund.
var verlaufHintergrund = map[string]bool{
	// Apple
	"apple.com": true, "icloud.com": true, "icloud-content.com": true, "apple-cloudkit.com": true,
	"apple-dns.net": true, "aaplimg.com": true, "cdn-apple.com": true, "mzstatic.com": true,
	// Google
	"googleapis.com": true, "gstatic.com": true, "googleusercontent.com": true, "gvt1.com": true,
	"gvt2.com": true, "ggpht.com": true, "googlevideo.com": true, "ytimg.com": true, "pki.goog": true,
	"google-analytics.com": true, "googletagmanager.com": true, "googletagservices.com": true,
	"googlesyndication.com": true, "googleadservices.com": true, "doubleclick.net": true,
	"app-measurement.com": true, "crashlytics.com": true, "firebaseio.com": true, "2mdn.net": true,
	// Microsoft
	"msftconnecttest.com": true, "msftncsi.com": true, "msedge.net": true, "windowsupdate.com": true,
	"azureedge.net": true, "trafficmanager.net": true, "akadns.net": true, "bing.net": true,
	// Mozilla
	"mozilla.net": true, "mozaws.net": true, "mozgcp.net": true,
	// Auslieferung (CDN)
	"akamai.net": true, "akamaiedge.net": true, "akamaihd.net": true, "akamaized.net": true,
	"edgekey.net": true, "edgesuite.net": true, "cloudfront.net": true, "fastly.net": true,
	"fastly-edge.com": true, "fastlylb.net": true, "jsdelivr.net": true, "unpkg.com": true,
	"fbcdn.net": true, "cdninstagram.com": true, "twimg.com": true, "scdn.co": true,
	"media-amazon.com": true, "ssl-images-amazon.com": true,
	// Zertifikate
	"digicert.com": true, "lencr.org": true, "sectigo.com": true, "globalsign.com": true,
	"usertrust.com": true, "entrust.net": true,
	// Werbung und Messung
	"facebook.net": true, "scorecardresearch.com": true, "adnxs.com": true, "amazon-adsystem.com": true,
	"criteo.com": true, "criteo.net": true, "taboola.com": true, "outbrain.com": true,
	"hotjar.com": true, "sentry.io": true, "nr-data.net": true, "branch.io": true,
	"appsflyer.com": true, "adjust.com": true, "onesignal.com": true,
	// Riegel selbst (DuckDNS-Name des Anschlusses)
	"duckdns.org": true,
}

// verlaufIstHintergrund sagt, ob eine Website zu einem Hintergrunddienst gehört. Die Liste
// nennt registrierbare Domains; einzeln gezeigte Websites unter einer privaten Endung
// (d123.cloudfront.net, fonts.googleapis.com) gehören zu ihrer Domain.
func verlaufIstHintergrund(website string) bool {
	return verlaufHintergrund[website] || verlaufHintergrund[verlaufGrob(website)]
}
