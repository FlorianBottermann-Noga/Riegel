package main

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// Hinweis nennt etwas, das Aufmerksamkeit braucht, bevor Geräte keine Seiten mehr laden. Die
// Übersicht und das Symbol im Infobereich zeigen ihn (docs/infobereich.md). Ein Hinweis ist ein
// kurzer Satz ohne Namen, Adressen oder Schlüssel: Die Schnittstelle antwortet ohne Anmeldung,
// aber nur auf diesem Rechner.
type Hinweis struct {
	Art  string `json:"art"`
	Text string `json:"text"`
	Ziel string `json:"ziel,omitempty"` // Seite der Oberfläche, etwa "geraete/zugang"
}

const (
	// Riegel erneuert das Zertifikat etwa 30 Tage vor Ablauf. Bleiben weniger als 14 Tage,
	// ist die Erneuerung mehrfach gescheitert.
	zertifikatWarnung = 14 * 24 * time.Hour
	// DuckDNS darf kurz ausfallen. Erst nach einer Stunde ohne Erfolg lohnt ein Hinweis.
	duckdnsWarnung = time.Hour
)

// hinweise sammelt den aktuellen Stand. mitFilter prüft zusätzlich, ob der Webfilter selbst
// antwortet; die Übersicht zeigt das schon an anderer Stelle.
func (w *Web) hinweise(ctx context.Context, jetzt time.Time, mitFilter bool) []Hinweis {
	out := []Hinweis{}
	if mitFilter {
		if err := w.dns.bereit(ctx); err != nil {
			out = append(out, Hinweis{Art: "filter", Text: "Der Webfilter auf diesem Rechner antwortet nicht.", Ziel: "geraete/rechner"})
		}
	}
	if w.heimnetz != nil {
		if s := w.heimnetz.Status(); s.Adresse != "" && s.Fehler != "" {
			out = append(out, Hinweis{Art: "heimnetz", Text: "Der Filter für das Heimnetz läuft nicht.", Ziel: "geraete/heimnetz"})
		}
	}
	if w.google != nil {
		const ziel = "verlauf/einstellungen"
		e := w.sp.Google()
		switch {
		case e.RefreshToken == "" && !e.Beendet.IsZero():
			out = append(out, Hinweis{Art: "google", Text: "Google hat die Verbindung zu Google Drive beendet. Bitte neu verbinden.", Ziel: ziel})
		case e.RefreshToken != "" && w.sp.VerlaufEinstellungen().An:
			if seit := w.google.Stand().FehlerSeit; !seit.IsZero() && jetzt.Sub(seit) >= googleWarnung {
				out = append(out, Hinweis{Art: "google", Text: "Riegel kann den Verlauf seit über 6 Stunden nicht in Google Drive hochladen.", Ziel: ziel})
			}
		}
		switch a := e.Aktiv; {
		case a.RefreshToken == "" && !a.Beendet.IsZero():
			out = append(out, Hinweis{Art: "google", Text: "Google hat den Zugriff auf Suchen und Chrome-Verlauf beendet. Bitte neu verbinden.", Ziel: ziel})
		case a.RefreshToken != "" && w.sp.VerlaufEinstellungen().An:
			if seit := w.google.AktivStand().FehlerSeit; !seit.IsZero() && jetzt.Sub(seit) >= googleAktivWarnung {
				out = append(out, Hinweis{Art: "google", Text: "Riegel kann Suchen und Chrome-Verlauf seit über einem Tag nicht von Google holen.", Ziel: ziel})
			}
		}
	}
	if w.doh == nil || !w.sp.DoH().Aktiv {
		return out
	}
	const ziel = "geraete/zugang"
	s := w.doh.Status()
	if s.Fehler != "" {
		out = append(out, Hinweis{Art: "zugang", Text: "Der Zugang für deine Geräte läuft nicht.", Ziel: ziel})
	}
	switch {
	case s.GueltigBis == nil:
		// Während der ersten Beantragung (etwa zwei Minuten) ist das kein Fehler.
		if !s.Zertifikat.Laeuft && s.Zertifikat.Ergebnis != "" {
			out = append(out, Hinweis{Art: "zertifikat", Text: "Für deine Geräte fehlt das Zertifikat.", Ziel: ziel})
		}
	case !s.GueltigBis.After(jetzt):
		out = append(out, Hinweis{Art: "zertifikat", Text: "Das Zertifikat für deine Geräte ist abgelaufen.", Ziel: ziel})
	case s.GueltigBis.Sub(jetzt) < zertifikatWarnung:
		tage := int((s.GueltigBis.Sub(jetzt) + 24*time.Hour - 1) / (24 * time.Hour))
		wann := fmt.Sprintf("in %d Tagen", tage)
		if tage == 1 {
			wann = "in einem Tag"
		}
		out = append(out, Hinweis{Art: "zertifikat", Text: "Das Zertifikat für deine Geräte läuft " + wann + " ab.", Ziel: ziel})
	}
	if s.GueltigBis != nil && !s.Android && w.sp.DoH().brauchtAndroid() && !s.Zertifikat.Laeuft &&
		s.Zertifikat.Ergebnis != "" && s.Zertifikat.Ergebnis != "Zertifikat erhalten." {
		out = append(out, Hinweis{Art: "zertifikat", Text: "Für Android fehlt das Zertifikat.", Ziel: ziel})
	}
	if a := w.sp.Anschluss(); w.anschluss != nil && duckdnsName(a.Endpunkt) != "" && a.DuckDNSToken != "" {
		if seit := w.anschluss.DuckDNS().FehlerSeit; !seit.IsZero() && jetzt.Sub(seit) >= duckdnsWarnung {
			out = append(out, Hinweis{Art: "duckdns", Text: "Riegel kann deinen DuckDNS-Namen seit über einer Stunde nicht aktualisieren.", Ziel: ziel})
		}
	}
	return out
}

// hinweiseHolen ist für das Symbol im Infobereich gedacht und prüft auch den Webfilter.
func (w *Web) hinweiseHolen(rw http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2500*time.Millisecond)
	defer cancel()
	json200(rw, map[string]any{"hinweise": w.hinweise(ctx, time.Now(), true)})
}
