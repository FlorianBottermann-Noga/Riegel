package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// Der Verlauf eines Tages als Text, so wie Riegel ihn in Google Drive ablegt (google.go).
// Siehe docs/verlauf.md.
//
// Aufbau (UTF-8, Felder durch Tabulator getrennt, Zeiten in Ortszeit dieses Rechners):
//
//	Riegel-Verlauf 1
//	# Erklärung der Spalten
//	tag           JJJJ-MM-TT
//	erstellt      RFC 3339 mit Zeitzone
//	vollstaendig  ja | nein
//	geraet        Kennung, Name, Art
//	besuch        von (HH:MM:SS), bis, Kennung des Geräts, Website, Anfragen, Merkmale
//	google        Zeit (HH:MM:SS), Art, Quelle, Suchbegriff oder Titel, Adresse
//
// Merkmale: s gesperrt, k kurz geöffnet, u unterwegs, h Hintergrunddienst, - keine. Ist „bis“
// kleiner als „von“, endet der Besuch am nächsten Tag.
//
// google-Zeilen kommen aus dem eigenen Google-Konto (verlauf_aktivitaet.go). Art: suche,
// youtube-suche, video, seite, aktivitaet. Quelle: google, youtube, chrome. „vollstaendig“
// ist erst „ja“, wenn auch sie für den ganzen Tag geholt sind.

const verlaufTextKopf = "Riegel-Verlauf 1"

func verlaufAnsichtVon(b VerlaufBesuch) verlaufAnsicht {
	return verlaufAnsicht{
		Geraet: b.Geraet, Website: b.Website, Von: b.Von, Bis: b.Bis, DauerS: int64(b.Bis.Sub(b.Von) / time.Second),
		Anfragen: b.Anfragen, Gesperrt: b.Gesperrt, Kurz: b.Kurz, Unterwegs: b.Unterwegs, Namen: b.Namen,
		Hintergrund: verlaufIstHintergrund(b.Website),
	}
}

func verlaufGeraeteVon(sp *Speicher) []verlaufGeraet {
	geraete := []verlaufGeraet{}
	for _, g := range sp.DoH().Geraete {
		geraete = append(geraete, verlaufGeraet{ID: g.ID, Name: g.Name, Art: g.dohArt()})
	}
	return geraete
}

func (v *Verlauf) hatOffene(tag string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, b := range v.offen {
		if verlaufTag(b.Von) == tag {
			return true
		}
	}
	return false
}

// geaendertNach meldet, ob der Verlauf eines Tages nach t noch geschrieben wurde.
func (v *Verlauf) geaendertNach(tag string, t time.Time) bool {
	for _, p := range []string{v.datei(tag), v.aktivDatei(tag)} {
		if fi, err := os.Stat(p); err == nil && fi.ModTime().After(t) {
			return true
		}
	}
	return false
}

// TagesText liefert den Verlauf eines Tages als Text, heute mit den offenen Besuchen.
func (v *Verlauf) TagesText(tag string, jetzt time.Time) ([]byte, error) {
	besuche, err := v.Tag(tag)
	if err != nil {
		return nil, err
	}
	aktiv, err := v.Aktivitaeten(tag)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(besuche, func(i, j int) bool { return besuche[i].Von.Before(besuche[j].Von) })
	vollstaendig := tag < verlaufTag(jetzt) && !v.hatOffene(tag) && v.aktivGeholt(tag)
	return verlaufText(tag, jetzt, vollstaendig, verlaufGeraeteVon(v.sp), besuche, aktiv), nil
}

// aktivGeholt meldet, ob die Aktivitäten aus Google den ganzen Tag abdecken. Ohne Verbindung
// fehlt nichts.
func (v *Verlauf) aktivGeholt(tag string) bool {
	a := v.sp.Google().Aktiv
	if a.RefreshToken == "" {
		return true
	}
	t, err := time.ParseInLocation(verlaufTagFormat, tag, time.Local)
	return err == nil && !a.Geholt.Before(t.AddDate(0, 0, 1))
}

// verlaufText baut den Text eines Tages, siehe Aufbau oben.
func verlaufText(tag string, jetzt time.Time, vollstaendig bool, geraete []verlaufGeraet, besuche []VerlaufBesuch, aktiv []VerlaufAktivitaet) []byte {
	var b strings.Builder
	jaNein := map[bool]string{true: "ja", false: "nein"}
	fmt.Fprintf(&b, "%s\n", verlaufTextKopf)
	b.WriteString("# Verlauf aller Geräte unter „Meine Geräte“, Felder durch Tabulator getrennt, Zeiten in Ortszeit.\n")
	b.WriteString("# besuch: von, bis, Gerät, Website, Anfragen, Merkmale (s gesperrt, k kurz geöffnet, u unterwegs, h Hintergrunddienst, - keine).\n")
	b.WriteString("# Riegel sieht nur Websites, keine einzelnen Seiten. Die Dauer ist geschätzt: Ein Besuch endet nach 10 Minuten ohne Anfrage.\n")
	b.WriteString("# google: Zeit, Art (suche, youtube-suche, video, seite, aktivitaet), Quelle (google, youtube, chrome), Suchbegriff oder Titel, Adresse. Aus dem Google-Konto, einmal am Tag geholt.\n")
	fmt.Fprintf(&b, "tag\t%s\n", tag)
	fmt.Fprintf(&b, "erstellt\t%s\n", jetzt.In(time.Local).Truncate(time.Second).Format(time.RFC3339))
	fmt.Fprintf(&b, "vollstaendig\t%s\n", jaNein[vollstaendig])
	for _, g := range geraete {
		fmt.Fprintf(&b, "geraet\t%s\t%s\t%s\n", textFeld(g.ID), textFeld(g.Name), textFeld(g.Art))
	}
	for _, x := range besuche {
		m := ""
		for _, f := range []struct {
			an bool
			z  string
		}{{x.Gesperrt, "s"}, {x.Kurz, "k"}, {x.Unterwegs, "u"}, {verlaufIstHintergrund(x.Website), "h"}} {
			if f.an {
				m += f.z
			}
		}
		if m == "" {
			m = "-"
		}
		fmt.Fprintf(&b, "besuch\t%s\t%s\t%s\t%s\t%d\t%s\n", x.Von.In(time.Local).Format(time.TimeOnly),
			x.Bis.In(time.Local).Format(time.TimeOnly), textFeld(x.Geraet), textFeld(x.Website), x.Anfragen, m)
	}
	for _, a := range aktiv {
		fmt.Fprintf(&b, "google\t%s\t%s\t%s\t%s\t%s\n", a.Zeit.In(time.Local).Format(time.TimeOnly),
			textFeld(a.Art), textFeld(a.Quelle), textFeld(a.Text), textFeld(a.URL))
	}
	return []byte(b.String())
}

// textFeld hält Tabulatoren und Zeilenumbrüche aus einem Feld.
func textFeld(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return ' '
		}
		return r
	}, s)
	if s = strings.TrimSpace(s); s == "" {
		return "-"
	}
	return s
}
