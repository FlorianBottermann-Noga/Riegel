package main

import (
	"net/http"
	"time"
)

type FeedVorschlag struct {
	Feed  FeedStand
	Stand uint64
	Bis   time.Time
}

func (w *Web) feedRouten(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v2/feeds", w.feedsHolen)
	mux.HandleFunc("POST /api/v2/feeds/pruefen", w.feedPruefen)
	mux.HandleFunc("POST /api/v2/feeds/uebernehmen", w.feedUebernehmen)
}

func (w *Web) feedsHolen(rw http.ResponseWriter, r *http.Request) {
	w.sp.mu.Lock()
	defer w.sp.mu.Unlock()
	out := []map[string]any{}
	for _, f := range w.sp.z.Feeds {
		out = append(out, map[string]any{"quelle_id": f.QuelleID, "hash": f.Hash, "version": f.Version,
			"abruf": f.Abruf, "anzahl": len(f.Ziele), "verworfen": f.Verworfen, "automatisch": f.Automatisch, "paket_stand": f.PaketStand})
	}
	json200(rw, map[string]any{"quellen": feedQuellen, "staende": out, "stand": w.sp.z.Stand})
}

func (w *Web) feedPruefen(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"quelle_id"`
	}
	if !liesStrikt(rw, r, &in) {
		return
	}
	if !w.feedPruef.TryLock() {
		fehler(rw, http.StatusTooManyRequests, "Eine Feedprüfung läuft bereits.")
		return
	}
	defer w.feedPruef.Unlock()
	q, ok := findeFeed(in.ID)
	if !ok {
		fehler(rw, http.StatusUnprocessableEntity, "Unbekannte Quelle.")
		return
	}
	stand := w.sp.Stand()
	f, err := LadeFeed(r.Context(), q)
	if err != nil {
		fehler(rw, http.StatusBadGateway, "Feedprüfung fehlgeschlagen. Der letzte gültige Stand bleibt aktiv: "+err.Error())
		return
	}
	w.sp.mu.Lock()
	var old []Ziel
	for _, v := range w.sp.z.Feeds {
		if v.QuelleID == f.QuelleID {
			old = v.Ziele
		}
	}
	w.sp.mu.Unlock()
	_, entfernt := erhalteZiele(old, f.Ziele)
	_, hinzu := erhalteZiele(f.Ziele, old)
	w.feedMu.Lock()
	w.feedOffen = &FeedVorschlag{Feed: f, Stand: stand, Bis: time.Now().Add(10 * time.Minute)}
	w.feedMu.Unlock()
	beispiele := f.Ziele[:min(25, len(f.Ziele))]
	json200(rw, map[string]any{"quelle": q, "stand": stand, "hash": f.Hash, "version": f.Version,
		"anzahl": len(f.Ziele), "hinzu": hinzu, "entfernt": entfernt,
		"verworfen": f.Verworfen, "quarantaene": f.Quarantaene, "beispiele": beispiele,
		"hinweis": "Erweiterte Ursprünge halten entfernte Ziele fest. Diese können nur mit dem Einrichtungsschlüssel freigegeben werden."})
}

func (w *Web) feedUebernehmen(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Hash        string `json:"hash"`
		Stand       uint64 `json:"erwarteter_stand"`
		Bestaetigt  bool   `json:"bestaetigt"`
		Freigeben   bool   `json:"entfernungen_freigeben"`
		Automatisch bool   `json:"automatisch"`
		Schluessel  string `json:"schluessel"`
	}
	if !liesStrikt(rw, r, &in) {
		return
	}
	w.feedMu.Lock()
	p := w.feedOffen
	w.feedMu.Unlock()
	if p == nil || p.Feed.Hash != in.Hash || p.Stand != in.Stand || time.Now().After(p.Bis) || !in.Bestaetigt {
		regelFehler(rw, ErrKonflikt)
		return
	}
	master := false
	if in.Freigeben {
		if !w.masterKorrekt(rw, r, in.Schluessel) {
			return
		}
		master = true
	}
	f := p.Feed
	f.Automatisch = in.Automatisch
	if err := w.sp.FeedUebernehmen(in.Stand, f, in.Freigeben, master); err != nil {
		regelFehler(rw, err)
		return
	}
	w.feedMu.Lock()
	if w.feedOffen == p {
		w.feedOffen = nil
	}
	w.feedMu.Unlock()
	json200(rw, map[string]any{"ok": true, "stand": w.sp.Stand()})
}
