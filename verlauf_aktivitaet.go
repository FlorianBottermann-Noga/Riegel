package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Aktivitäten aus dem eigenen Google-Konto: Suchen bei Google und YouTube, angesehene Videos
// und besuchte Seiten in Chrome. Riegel holt sie einmal am Tag (google_aktivitaet.go) und legt
// sie je Tag in „JJJJ-MM-TT.google.jsonl“ neben die Besuche. Frist und „Ganzen Verlauf löschen“
// gelten für beide Dateien. Siehe docs/verlauf.md.

const (
	verlaufAktivMaxText = 300  // Zeichen eines Suchbegriffs oder Titels
	verlaufAktivMaxURL  = 1000 // Zeichen einer Adresse
)

// Arten einer Aktivität.
const (
	aktivSuche        = "suche"         // Google-Suche
	aktivYouTubeSuche = "youtube-suche" // Suche auf YouTube
	aktivVideo        = "video"         // angesehenes Video
	aktivSeite        = "seite"         // besuchte Seite
	aktivSonst        = "aktivitaet"    // anderes, etwa ein angesehenes Bild
)

// VerlaufAktivitaet ist eine Zeile in der Google-Datei eines Tages.
type VerlaufAktivitaet struct {
	Zeit   time.Time `json:"t"`
	Art    string    `json:"a"`
	Quelle string    `json:"q"`           // google, youtube oder chrome
	Text   string    `json:"x,omitempty"` // Suchbegriff oder Titel
	URL    string    `json:"u,omitempty"`
}

func (a VerlaufAktivitaet) schluessel() string {
	return a.Zeit.UTC().Format(time.RFC3339) + "\x00" + a.Art + "\x00" + a.Text + "\x00" + a.URL
}

func (v *Verlauf) aktivDatei(tag string) string {
	return filepath.Join(v.ordner, tag+".google.jsonl")
}

// SchreibeAktivitaeten fügt Aktivitäten in die Dateien ihrer Tage ein. Doppelte (gleiche Zeit,
// Art, Text und Adresse) fallen weg, denn aufeinanderfolgende Abrufe überlappen. Tage vor der
// Frist und in der Zukunft übergeht Riegel. Liefert die Zahl der neuen Einträge.
func (v *Verlauf) SchreibeAktivitaeten(liste []VerlaufAktivitaet) (int, error) {
	jeTag := map[string][]VerlaufAktivitaet{}
	morgen := verlaufTag(v.jetzt().AddDate(0, 0, 1))
	grenze := v.grenze()
	for _, a := range liste {
		tag := verlaufTag(a.Zeit)
		if tag < grenze || tag > morgen {
			continue
		}
		jeTag[tag] = append(jeTag[tag], a)
	}
	v.dateiMu.Lock()
	defer v.dateiMu.Unlock()
	if len(jeTag) > 0 {
		if err := os.MkdirAll(v.ordner, 0o700); err != nil {
			return 0, err
		}
	}
	neu := 0
	var fehler []error
	for _, tag := range slices.Sorted(func(yield func(string) bool) {
		for t := range jeTag {
			if !yield(t) {
				return
			}
		}
	}) {
		alt, err := v.aktivLesen(tag)
		if err != nil {
			fehler = append(fehler, err)
			continue
		}
		da := make(map[string]bool, len(alt))
		for _, a := range alt {
			da[a.schluessel()] = true
		}
		alle, dazu := alt, 0
		for _, a := range jeTag[tag] {
			if k := a.schluessel(); !da[k] {
				da[k] = true
				alle = append(alle, a)
				dazu++
			}
		}
		if dazu == 0 {
			continue
		}
		sort.SliceStable(alle, func(i, j int) bool { return alle[i].Zeit.Before(alle[j].Zeit) })
		var b bytes.Buffer
		for _, a := range alle {
			zeile, err := json.Marshal(a)
			if err != nil {
				continue
			}
			b.Write(zeile)
			b.WriteByte('\n')
		}
		if err := dateiErsetzen(v.aktivDatei(tag), b.Bytes()); err != nil {
			fehler = append(fehler, err)
			continue
		}
		neu += dazu
	}
	return neu, errors.Join(fehler...)
}

// dateiErsetzen schreibt erst eine Nachbardatei und benennt sie dann um. So liest niemand
// eine halb geschriebene Datei.
func dateiErsetzen(pfad string, daten []byte) error {
	f, err := os.CreateTemp(filepath.Dir(pfad), ".schreibt-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(daten)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp, pfad)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// aktivLesen liest die Google-Datei eines Tages. Der Aufrufer hält dateiMu.
func (v *Verlauf) aktivLesen(tag string) ([]VerlaufAktivitaet, error) {
	f, err := os.Open(v.aktivDatei(tag))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var liste []VerlaufAktivitaet
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 64<<10), 1<<20)
	for s.Scan() {
		var a VerlaufAktivitaet
		if json.Unmarshal(s.Bytes(), &a) == nil && !a.Zeit.IsZero() && a.Art != "" {
			liste = append(liste, a)
		}
	}
	return liste, s.Err()
}

// Aktivitaeten liefert die Aktivitäten eines Tages, älteste zuerst.
func (v *Verlauf) Aktivitaeten(tag string) ([]VerlaufAktivitaet, error) {
	if tag < v.grenze() {
		return nil, nil
	}
	v.dateiMu.Lock()
	defer v.dateiMu.Unlock()
	return v.aktivLesen(tag)
}

// --- Aufbereiten der Einträge aus Google ---

// verlaufAktivText säubert einen Suchbegriff oder Titel.
func verlaufAktivText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > verlaufAktivMaxText {
		s = string(r[:verlaufAktivMaxText]) + "…"
	}
	return s
}

// Parameter, die in einer Adresse bleiben: Suchbegriffe und Video-Kennungen. Alles andere fällt
// weg, denn Adressen tragen oft Anmelde- oder Rücksetz-Codes, und der Verlauf geht auf Wunsch
// auch nach Google Drive.
var verlaufAktivParameter = map[string]bool{
	"q": true, "query": true, "k": true, "keyword": true, "keywords": true, "search": true,
	"search_query": true, "searchterm": true, "s": true, "p": true, "text": true, "term": true,
	"v": true, "list": true,
}

// verlaufAktivURL kürzt eine Adresse auf das Nötige. Nur http und https; ohne Anmeldedaten und
// Sprungmarke. Liefert "", wenn die Adresse nichts taugt.
func verlaufAktivURL(roh string) string {
	u, err := url.Parse(strings.TrimSpace(roh))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	u.User, u.Fragment, u.RawFragment = nil, "", ""
	if u.RawQuery != "" {
		alt, neu := u.Query(), url.Values{}
		for k, w := range alt {
			if verlaufAktivParameter[strings.ToLower(k)] {
				neu[k] = w
			}
		}
		u.RawQuery = neu.Encode()
	}
	s := u.String()
	if r := []rune(s); len(r) > verlaufAktivMaxURL {
		s = string(r[:verlaufAktivMaxURL])
	}
	return s
}

func googleHost(host string) bool {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	return host == "google.com" || strings.HasPrefix(host, "google.")
}

func youtubeHost(host string) bool {
	host = strings.ToLower(host)
	return host == "youtube.com" || strings.HasSuffix(host, ".youtube.com") || host == "youtu.be"
}

// verlaufAktivArt ordnet eine Adresse ein: Suchen auf Google oder YouTube, ein Video oder eine
// Seite. text ist dann der Suchbegriff; ziel ist die besuchte Adresse (bei Links aus der
// Google-Suche das eigentliche Ziel).
func verlaufAktivArt(roh string) (art, text, ziel string) {
	u, err := url.Parse(strings.TrimSpace(roh))
	if err != nil || u.Host == "" {
		return aktivSonst, "", ""
	}
	q := u.Query()
	switch {
	case googleHost(u.Hostname()) && u.Path == "/search" && strings.TrimSpace(q.Get("q")) != "":
		return aktivSuche, q.Get("q"), ""
	case googleHost(u.Hostname()) && u.Path == "/url":
		z := q.Get("q")
		if z == "" {
			z = q.Get("url")
		}
		return aktivSeite, "", verlaufAktivURL(z)
	case youtubeHost(u.Hostname()) && u.Path == "/results" && strings.TrimSpace(q.Get("search_query")) != "":
		return aktivYouTubeSuche, q.Get("search_query"), ""
	case youtubeHost(u.Hostname()) && (u.Path == "/watch" || strings.HasPrefix(u.Path, "/shorts/") || u.Hostname() == "youtu.be"):
		return aktivVideo, "", verlaufAktivURL(roh)
	}
	return aktivSeite, "", verlaufAktivURL(roh)
}

// googleMeinEintrag ist ein Eintrag aus „Meine Aktivitäten“ (Suche, YouTube).
type googleMeinEintrag struct {
	Header    string   `json:"header"`
	Title     string   `json:"title"`
	TitleURL  string   `json:"titleUrl"`
	Time      string   `json:"time"`
	Products  []string `json:"products"`
	Subtitles []struct {
		Name string `json:"name"`
	} `json:"subtitles"`
}

// Englische Vorsilben, mit denen Google die Titel beginnt. In anderen Sprachen bleibt der
// Titel, wie er ist.
var googleTitelVorsilben = []string{"Searched for ", "Watched ", "Visited ", "Viewed "}

func (e googleMeinEintrag) aktivitaet() (VerlaufAktivitaet, bool) {
	t, err := time.Parse(time.RFC3339Nano, e.Time)
	if err != nil || (e.Title == "" && e.TitleURL == "") {
		return VerlaufAktivitaet{}, false
	}
	titel := e.Title
	for _, p := range googleTitelVorsilben {
		titel = strings.TrimPrefix(titel, p)
	}
	a := VerlaufAktivitaet{Zeit: t.UTC(), Quelle: "google"}
	yt := slices.ContainsFunc(e.Products, func(p string) bool { return strings.EqualFold(p, "YouTube") })
	if e.TitleURL == "" {
		a.Art, a.Text = aktivSonst, titel
	} else {
		art, text, ziel := verlaufAktivArt(e.TitleURL)
		a.Art, a.URL = art, ziel
		switch art {
		case aktivSuche, aktivYouTubeSuche:
			a.Text = text
		default:
			a.Text = titel
		}
		if u, err := url.Parse(e.TitleURL); err == nil && youtubeHost(u.Hostname()) {
			yt = true
		}
	}
	if yt {
		a.Quelle = "youtube"
		if a.Art == aktivVideo && len(e.Subtitles) > 0 && strings.TrimSpace(e.Subtitles[0].Name) != "" {
			a.Text += " · " + e.Subtitles[0].Name
		}
	}
	a.Text = verlaufAktivText(a.Text)
	return a, a.Text != "" || a.URL != ""
}

// googleChromeEintrag ist ein Eintrag aus dem Chrome-Verlauf.
type googleChromeEintrag struct {
	Title    string      `json:"title"`
	URL      string      `json:"url"`
	TimeUsec json.Number `json:"time_usec"`
}

// aktivitaet wandelt einen Chrome-Eintrag. Suchen auf Google und YouTube übergeht es, wenn
// „Meine Aktivitäten“ sie schon liefert (ohne), sonst zählen sie als Suche aus Chrome.
func (e googleChromeEintrag) aktivitaet(ohneSuche, ohneYouTube bool) (VerlaufAktivitaet, bool) {
	us, err := e.TimeUsec.Int64()
	if err != nil || us <= 0 {
		return VerlaufAktivitaet{}, false
	}
	if verlaufAktivURL(e.URL) == "" {
		return VerlaufAktivitaet{}, false
	}
	art, text, ziel := verlaufAktivArt(e.URL)
	switch {
	case art == aktivSuche && ohneSuche, (art == aktivYouTubeSuche || art == aktivVideo) && ohneYouTube:
		return VerlaufAktivitaet{}, false
	}
	a := VerlaufAktivitaet{Zeit: time.UnixMicro(us).UTC(), Art: art, Quelle: "chrome", URL: ziel}
	if art == aktivSuche || art == aktivYouTubeSuche {
		a.Text = verlaufAktivText(text)
	} else {
		a.Text = verlaufAktivText(e.Title)
	}
	return a, true
}
