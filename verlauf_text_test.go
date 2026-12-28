package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

type textTestInhalt struct {
	kopf, tag, erstellt, vollstaendig string
	geraete, besuche                  [][]string
}

func liesText(t *testing.T, daten []byte) textTestInhalt {
	t.Helper()
	zeilen := strings.Split(strings.TrimSuffix(string(daten), "\n"), "\n")
	a := textTestInhalt{kopf: zeilen[0]}
	for _, z := range zeilen[1:] {
		if strings.HasPrefix(z, "#") {
			continue
		}
		f := strings.Split(z, "\t")
		switch f[0] {
		case "tag":
			a.tag = f[1]
		case "erstellt":
			a.erstellt = f[1]
		case "vollstaendig":
			a.vollstaendig = f[1]
		case "geraet":
			if len(f) != 4 {
				t.Fatalf("Gerätezeile %q", z)
			}
			a.geraete = append(a.geraete, f[1:])
		case "besuch":
			if len(f) != 7 {
				t.Fatalf("Besuchszeile %q", z)
			}
			a.besuche = append(a.besuche, f[1:])
		default:
			t.Fatalf("unbekannte Zeile %q", z)
		}
	}
	return a
}

func tagesText(t *testing.T, v *Verlauf, tag string, jetzt time.Time) textTestInhalt {
	t.Helper()
	daten, err := v.TagesText(tag, jetzt)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(daten), "geheim-token") {
		t.Fatal("Zugangsadresse eines Geräts im Text")
	}
	return liesText(t, daten)
}

// Der Text eines Tages: Geräte und alle Besuche, heute mit den offenen Besuchen, ältere Tage als
// vollständig.
func TestVerlaufTagesText(t *testing.T) {
	sp, v := verlaufTestSpeicher(t, true, 3)
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error {
		e.Geraete = []DoHGeraet{{ID: "g1", Name: "iPhone Test", Token: "geheim-token-1", Erstellt: time.Now().UTC()}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	jetzt := time.Date(2026, 12, 22, 21, 0, 0, 0, time.Local)
	v.jetzt = func() time.Time { return jetzt }
	if err := os.MkdirAll(v.ordner, 0o700); err != nil {
		t.Fatal(err)
	}
	zeile := `{"g":"g1","w":"example.org","von":"2026-12-20T10:00:00+01:00","bis":"2026-12-20T10:12:00+01:00","n":7,"h":["www.example.org"]}` + "\n"
	if err := os.WriteFile(v.datei("2026-12-20"), []byte(zeile), 0o600); err != nil {
		t.Fatal(err)
	}
	v.Anfrage("g1", "www.youtube.com.", dns.TypeA, false, false, true)
	v.Anfrage("g1", "instagram.com.", dns.TypeA, true, false, false)

	alt := tagesText(t, v, "2026-12-20", jetzt)
	if alt.kopf != "Riegel-Verlauf 1" || alt.tag != "2026-12-20" || alt.vollstaendig != "ja" {
		t.Fatalf("Kopf: %+v", alt)
	}
	if e, err := time.Parse(time.RFC3339, alt.erstellt); err != nil || !e.Equal(jetzt) {
		t.Fatal("erstellt:", alt.erstellt, err)
	}
	if got := strings.Join(alt.geraete[0], "|"); len(alt.geraete) != 1 || got != "g1|iPhone Test|ios" {
		t.Fatalf("Geräte: %v", alt.geraete)
	}
	soll := []string{time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC).In(time.Local).Format(time.TimeOnly),
		time.Date(2026, 12, 20, 9, 12, 0, 0, time.UTC).In(time.Local).Format(time.TimeOnly), "g1", "example.org", "7", "-"}
	if len(alt.besuche) != 1 || strings.Join(alt.besuche[0], "|") != strings.Join(soll, "|") {
		t.Fatalf("Besuche: %v, erwartet %v", alt.besuche, soll)
	}

	heute := tagesText(t, v, verlaufTag(jetzt), jetzt)
	if heute.vollstaendig != "nein" || len(heute.besuche) != 2 {
		t.Fatalf("heute: %+v", heute)
	}
	merkmale := map[string]string{}
	for _, b := range heute.besuche {
		merkmale[b[3]] = b[5]
	}
	if merkmale["youtube.com"] != "u" || merkmale["instagram.com"] != "s" {
		t.Fatalf("offene Besuche mit Merkmalen: %v", heute.besuche)
	}

	// geaendertNach: Nur ein später geschriebener Verlauf zählt als geändert.
	stand := time.Now().Add(-time.Hour)
	if err := os.Chtimes(v.datei("2026-12-20"), stand.Add(-time.Minute), stand.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if v.geaendertNach("2026-12-20", stand) || v.geaendertNach("2026-12-01", stand) {
		t.Fatal("unveränderter oder fehlender Tag gilt als geändert")
	}
	if err := os.Chtimes(v.datei("2026-12-20"), stand.Add(time.Minute), stand.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !v.geaendertNach("2026-12-20", stand) {
		t.Fatal("geänderter Tag nicht erkannt")
	}
}

// Namen mit Tabulator oder Zeilenumbruch zerlegen keine Zeile; Hintergrunddienste sind markiert.
func TestVerlaufText(t *testing.T) {
	von := time.Date(2026, 12, 22, 23, 55, 0, 0, time.Local)
	text := string(verlaufText("2026-12-22", von, false,
		[]verlaufGeraet{{ID: "g1", Name: "Mein\tTest\nGerät", Art: "iphone"}, {ID: "g2", Name: "  ", Art: "linux"}},
		[]VerlaufBesuch{{Geraet: "g1", Website: "apple.com", Von: von, Bis: von.Add(10 * time.Minute), Anfragen: 3, Kurz: true}},
		[]VerlaufAktivitaet{{Zeit: von.Add(time.Minute), Art: aktivSuche, Quelle: "google", Text: "riegel\tfilter"}}))
	for _, z := range []string{"geraet\tg1\tMein Test Gerät\tiphone\n", "geraet\tg2\t-\tlinux\n", "besuch\t23:55:00\t00:05:00\tg1\tapple.com\t3\tkh\n",
		"google\t23:56:00\tsuche\tgoogle\triegel filter\t-\n"} {
		if !strings.Contains(text, z) {
			t.Fatalf("Zeile %q fehlt in:\n%s", z, text)
		}
	}
}
