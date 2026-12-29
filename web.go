package main

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webDateien embed.FS

// ausstehend hält einen neu erzeugten Schlüssel nur im Arbeitsspeicher, bis er bestätigt ist.
type ausstehend struct {
	schluessel string
	token      string // bindet die Einrichtung an den Browser, der sie begonnen hat
	bis        time.Time
}

const einrichtungsCookie = "sainfra_einrichtung"

type Web struct {
	zugang          appZugang
	filterMu        sync.Mutex
	filterFreigaben map[string]filterFreigabe
	localHost       string
	browserMu       sync.Mutex
	browserStaende  map[string]BrowserStatus
	feedMu          sync.Mutex
	feedPruef       sync.Mutex
	feedOffen       *FeedVorschlag
	sp              *Speicher
	dns             *DNSFilter
	konfig          *Konfig
	heimnetz        *Heimnetz    // Sperren für andere Geräte im Heimnetz
	anschluss       *Anschluss   // DuckDNS-Name des Heimanschlusses
	doh             *DoH         // verschlüsselte Namensauflösung für iPhone, iPad, Chromebook, Linux und weitere Windows-PCs
	verlauf         *Verlauf     // besuchte Websites der Geräte unter „Meine Geräte“
	google          *GoogleDrive // lädt den Verlauf in das eigene Google Drive
	googleMu        sync.Mutex
	googleStart     *googleAnmeldung // laufende Anmeldung bei Google
	aktualisierung  aktualisierungStand
	neustart        func() // beendet Riegel nach dem Übernehmen einer Sicherung; der Dienst startet neu

	mu          sync.Mutex
	einrichtung *ausstehend // erster Schlüssel (vor der Einrichtung)
	wechsel     *ausstehend // neuer Einrichtungsschlüssel, bis er bestätigt ist

	anmeldeMu   sync.Mutex
	anmeldeFehl map[string]anmeldeVersuch // IP → Fehlversuche bei der Anmeldung
	pruefMu     sync.Mutex                // höchstens eine Schlüsselprüfung gleichzeitig
	fehlMu      sync.Mutex
	fehlversuch map[string]time.Time // IP → letzter Fehlversuch
}

func init() {
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
	_ = mime.AddExtensionType(".mjs", "text/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".wasm", "application/wasm")
}

// NeuesWeb liefert die Verwaltung. Sie ist nur auf diesem Rechner unter localHost erreichbar.
func NeuesWeb(sp *Speicher, f *DNSFilter, k *Konfig) *Web {
	if k == nil {
		k = NeueKonfig(sp, f, Grundwerte{Upstream: f.Upstreams()})
	}
	return &Web{localHost: "127.0.0.1:8053", sp: sp, dns: f, konfig: k, fehlversuch: map[string]time.Time{}, anmeldeFehl: map[string]anmeldeVersuch{}}
}

func (w *Web) Handler() http.Handler {
	mux := http.NewServeMux()
	statisch, _ := fs.Sub(webDateien, "web")
	mux.Handle("GET /", http.FileServerFS(statisch))

	mux.HandleFunc("GET /api/status", w.status)
	mux.HandleFunc("GET /api/bereit", w.bereitschaft)
	mux.HandleFunc("GET /api/hinweise", w.hinweiseHolen)
	mux.HandleFunc("GET /api/einrichtung", w.einrichtungHolen)
	mux.HandleFunc("POST /api/einrichtung", w.einrichtungAbschliessen)
	mux.HandleFunc("GET /api/schluessel", w.schluesselStand)
	mux.HandleFunc("POST /api/schluessel/neu", w.wechselStarten)
	mux.HandleFunc("POST /api/schluessel/bestaetigen", w.wechselBestaetigen)
	w.regelRouten(mux)
	w.erlaubnisRouten(mux)
	w.feedRouten(mux)
	w.browserRouten(mux)
	w.korrekturRouten(mux)
	w.kontoRouten(mux)
	w.sicherungRouten(mux)
	w.aktualisierungRouten(mux)
	w.filterPrivatRouten(mux)
	w.schutzRouten(mux)
	w.lokaleRouten(mux)
	w.appZugangRouten(mux)
	w.verlaufRouten(mux)
	w.googleRouten(mux)
	return w.schutz(mux)
}

// schutz: Sicherheits-Header, Schutz vor DNS-Rebinding und Cross-Site-Anfragen.
func (w *Web) schutz(next http.Handler) http.Handler {
	verwaltung := w.appZugangsGrenze(w.apiSchutz(next))
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !w.lokaleGrenze(rw, r) {
			return
		}
		h := rw.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		verwaltung.ServeHTTP(rw, r)
	})
}

func (w *Web) apiSchutz(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			rw.Header().Set("Cache-Control", "no-store")
			if r.Method != http.MethodGet {
				// Eigener Header + JSON erzwingen einen CORS-Preflight, den Riegel nie erlaubt.
				if r.Header.Get("X-SAInfra") != "1" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
					fehler(rw, http.StatusForbidden, "Anfrage abgelehnt.")
					return
				}
				if o := r.Header.Get("Origin"); o != "" && !strings.HasSuffix(o, "://"+r.Host) {
					fehler(rw, http.StatusForbidden, "Anfrage abgelehnt.")
					return
				}
				r.Body = http.MaxBytesReader(rw, r.Body, maxAnfrage(r))
			}
			// Ohne Anmeldung ist nur das Nötigste erreichbar.
			if !appZugangOeffentlich(r) && !oeffentlich[r.Method+" "+r.URL.Path] && !w.angemeldet(r) && !(browserAgentPfad(r.URL.Path) && w.browserAuth(r) != "") {
				rw.Header().Set("Content-Type", "application/json; charset=utf-8")
				rw.WriteHeader(http.StatusUnauthorized)
				_, _ = rw.Write([]byte(`{"fehler":"Bitte melde dich an.","code":"anmelden"}`))
				return
			}
			if !w.filterPrivatGrenze(rw, r) {
				return
			}
		}
		next.ServeHTTP(rw, r)
	})
}

var lokaleEndungen = []string{".local", ".lan", ".home", ".home.arpa", ".internal", ".localdomain", ".fritz.box", ".box", ".localhost"}

// --- API ---

func (w *Web) status(rw http.ResponseWriter, r *http.Request) {
	pausiert, pauseBis := w.dns.Pausiert()
	json200(rw, map[string]any{
		"eingerichtet":  w.sp.Eingerichtet(),
		"filter_health": w.filterHealth(time.Now()),
		"version":       version,
		"build":         buildInformation(),
		"system":        runtime.GOOS, // Betriebssystem der Zentrale: windows, linux oder darwin
		"kennung":       Kennung(w.sp.OeffentlicherSchluessel()),
		"dns": map[string]any{
			"aktiv":    w.dns.aktiv.Load(),
			"fehler":   w.dns.fehler.Load(),
			"anfragen": w.dns.anfragen.Load(),
			"gesperrt": w.dns.gesperrt.Load(),
		},
		"hinweise": w.hinweise(r.Context(), time.Now(), false),
		"pause":    map[string]any{"aktiv": pausiert, "bis": pauseBis, "erweitert": time.Now().Before(w.sp.policy.Load().keyPause)},
	})
}

// einrichtungHolen zeigt den neuen Schlüssel – aber nur dem Browser, der die Einrichtung begonnen hat.
func (w *Web) einrichtungHolen(rw http.ResponseWriter, r *http.Request) {
	if w.sp.Eingerichtet() {
		fehler(rw, http.StatusConflict, "Riegel ist bereits eingerichtet. Der Schlüssel wird nicht erneut angezeigt.")
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.einrichtung != nil {
		if c, err := r.Cookie(einrichtungsCookie); err != nil || !gleich(c.Value, w.einrichtung.token) {
			fehler(rw, http.StatusConflict, "Die Einrichtung wurde bereits in einem anderen Browser begonnen. "+
				"Bitte dort abschließen – oder Riegel neu starten, um von vorn zu beginnen.")
			return
		}
	} else {
		k, err := NeuerSchluessel()
		if err != nil {
			fehler(rw, http.StatusInternalServerError, "Schlüssel konnte nicht erzeugt werden.")
			return
		}
		w.einrichtung = &ausstehend{schluessel: k, token: neueID() + neueID()}
		log.Printf("Einrichtung begonnen von %s.", remoteIP(r))
	}
	http.SetCookie(rw, &http.Cookie{
		Name: einrichtungsCookie, Value: w.einrichtung.token, Path: "/api/",
		MaxAge: 86400, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil,
	})
	json200(rw, map[string]string{"schluessel": w.einrichtung.schluessel})
}

func gleich(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

type schluesselEingabe struct {
	Schluessel string `json:"schluessel"`
}

func (w *Web) einrichtungAbschliessen(rw http.ResponseWriter, r *http.Request) {
	var in schluesselEingabe
	if !lies(rw, r, &in) {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.sp.Eingerichtet() {
		fehler(rw, http.StatusConflict, "Riegel ist bereits eingerichtet.")
		return
	}
	c, err := r.Cookie(einrichtungsCookie)
	if w.einrichtung == nil || err != nil || !gleich(c.Value, w.einrichtung.token) {
		fehler(rw, http.StatusConflict, "Die Einrichtung wurde in einem anderen Browser begonnen.")
		return
	}
	if !GleicherSchluessel(in.Schluessel, w.einrichtung.schluessel) {
		fehler(rw, http.StatusBadRequest, "Der Schlüssel stimmt nicht überein. Bitte genau so eingeben, wie er oben steht.")
		return
	}
	hash, err := HashSchluessel(w.einrichtung.schluessel)
	if err == nil {
		err = w.sp.SetzeHash(hash)
	}
	if err != nil {
		log.Printf("Einrichtung: %v", err)
		fehler(rw, http.StatusInternalServerError, "Speichern fehlgeschlagen.")
		return
	}
	w.einrichtung = nil // Klartext vergessen
	http.SetCookie(rw, &http.Cookie{Name: einrichtungsCookie, Value: "", Path: "/api/", MaxAge: -1})
	log.Printf("Einrichtung abgeschlossen von %s.", remoteIP(r))
	json200(rw, map[string]bool{"ok": true})
}

// schluesselStand sagt, ab wann es wieder einen neuen Einrichtungsschlüssel gibt.
func (w *Web) schluesselStand(rw http.ResponseWriter, r *http.Request) {
	json200(rw, schluesselAntwort(w.sp.NaechsterSchluessel(), time.Now()))
}

func schluesselAntwort(naechster, jetzt time.Time) map[string]any {
	if !naechster.After(jetzt) {
		return map[string]any{"moeglich": true}
	}
	return map[string]any{"moeglich": false, "ab": naechster.UTC().Format(time.RFC3339)}
}

// wechselStarten zeigt einen neuen Einrichtungsschlüssel – ohne den bisherigen, aber nur
// einmal in 30 Tagen. Er gilt erst, wenn er abgetippt ist. Jeder Aufruf erzeugt einen
// anderen Schlüssel; ein schon gezeigter erscheint nie wieder.
func (w *Web) wechselStarten(rw http.ResponseWriter, r *http.Request) {
	if !w.eingerichtetOderFehler(rw) {
		return
	}
	if ab := w.sp.NaechsterSchluessel(); ab.After(time.Now()) {
		fehler(rw, http.StatusConflict, "Einen neuen Schlüssel gibt es erst wieder ab "+ab.Local().Format("02.01.2006, 15:04")+" Uhr.")
		return
	}
	k, err := NeuerSchluessel()
	if err != nil {
		fehler(rw, http.StatusInternalServerError, "Schlüssel konnte nicht erzeugt werden.")
		return
	}
	w.mu.Lock()
	w.wechsel = &ausstehend{schluessel: k, bis: time.Now().Add(30 * time.Minute)}
	w.mu.Unlock()
	log.Printf("Neuer Einrichtungsschlüssel angezeigt (von %s).", remoteIP(r))
	json200(rw, map[string]string{"schluessel": k})
}

func (w *Web) wechselBestaetigen(rw http.ResponseWriter, r *http.Request) {
	var in schluesselEingabe
	if !lies(rw, r, &in) {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.wechsel == nil || time.Now().After(w.wechsel.bis) {
		w.wechsel = nil
		fehler(rw, http.StatusBadRequest, "Bitte den neuen Schlüssel noch einmal anzeigen lassen.")
		return
	}
	if !GleicherSchluessel(in.Schluessel, w.wechsel.schluessel) {
		fehler(rw, http.StatusBadRequest, "Das ist nicht der neue Schlüssel. Bitte genau abtippen.")
		return
	}
	hash, err := HashSchluessel(w.wechsel.schluessel)
	jetzt := time.Now()
	if err == nil {
		err = w.sp.ErneuereSchluessel(hash, jetzt)
	}
	switch {
	case errors.Is(err, ErrSchluesselFrist):
		w.wechsel = nil
		fehler(rw, http.StatusConflict, err.Error())
		return
	case err != nil:
		log.Printf("Neuer Einrichtungsschlüssel: %v", err)
		fehler(rw, http.StatusInternalServerError, "Speichern fehlgeschlagen.")
		return
	}
	w.wechsel = nil // Klartext vergessen
	log.Printf("Neuer Einrichtungsschlüssel gilt (von %s).", remoteIP(r))
	json200(rw, schluesselAntwort(w.sp.NaechsterSchluessel(), jetzt))
}

// --- Hilfen ---

func (w *Web) eingerichtetOderFehler(rw http.ResponseWriter) bool {
	if !w.sp.Eingerichtet() {
		fehler(rw, http.StatusPreconditionRequired, "Riegel ist noch nicht eingerichtet.")
		return false
	}
	return true
}

// masterKorrekt prüft den Einrichtungsschlüssel. Pro Gerät ist höchstens ein Versuch pro
// Sekunde möglich, und Argon2 läuft immer nur einmal gleichzeitig. Wer falsche Schlüssel
// schickt, kann so weder raten noch die Prüfung für andere blockieren.
func (w *Web) masterKorrekt(rw http.ResponseWriter, r *http.Request, eingabe string) bool {
	return w.pruefeHash(rw, r, eingabe, w.sp.MasterHash())
}

func (w *Web) pruefeHash(rw http.ResponseWriter, r *http.Request, eingabe, hash string) bool {
	ip := normIP(remoteIP(r))
	// Zeitpunkt VOR der Prüfung festhalten: parallele Anfragen desselben Geräts werden abgewiesen.
	w.fehlMu.Lock()
	if t, ok := w.fehlversuch[ip]; ok && time.Since(t) < time.Second {
		w.fehlMu.Unlock()
		fehler(rw, http.StatusTooManyRequests, "Bitte kurz warten und erneut versuchen.")
		return false
	}
	if len(w.fehlversuch) > 1024 {
		w.fehlversuch = map[string]time.Time{}
	}
	w.fehlversuch[ip] = time.Now()
	w.fehlMu.Unlock()

	ok := false
	if len(NormalisiereSchluessel(eingabe)) == schluesselLaenge {
		if !w.pruefMu.TryLock() {
			fehler(rw, http.StatusTooManyRequests, "Bitte kurz warten; eine Schlüsselprüfung läuft bereits.")
			return false
		}
		var err error
		ok, err = PruefeSchluessel(eingabe, hash)
		w.pruefMu.Unlock()
		if err != nil {
			log.Printf("Schlüsselprüfung: %v", err)
		}
	}
	if !ok {
		w.fehlMu.Lock()
		w.fehlversuch[ip] = time.Now() // Sperrfrist ab Ende der Prüfung
		w.fehlMu.Unlock()
		log.Printf("Falscher Schlüssel von %s.", ip)
		time.Sleep(500 * time.Millisecond)
		fehler(rw, http.StatusForbidden, "Der Schlüssel ist falsch.")
		return false
	}
	w.fehlMu.Lock()
	delete(w.fehlversuch, ip) // richtiger Schlüssel: keine Wartezeit für den nächsten Schritt
	w.fehlMu.Unlock()
	return true
}

func lies(rw http.ResponseWriter, r *http.Request, ziel any) bool {
	if err := json.NewDecoder(r.Body).Decode(ziel); err != nil {
		fehler(rw, http.StatusBadRequest, "Ungültige Anfrage.")
		return false
	}
	return true
}

func json200(rw http.ResponseWriter, v any) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(rw).Encode(v)
}

func fehler(rw http.ResponseWriter, code int, text string) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(code)
	_ = json.NewEncoder(rw).Encode(map[string]string{"fehler": text})
}

func remoteIP(r *http.Request) net.IP {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		h = r.RemoteAddr
	}
	return net.ParseIP(h)
}
