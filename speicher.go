package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

type Eintrag struct {
	AnfrageHash   string    `json:"anfrage_hash,omitempty"`
	Festgehalten  int       `json:"festgehalten,omitempty"`
	ID            string    `json:"id"`
	Art           string    `json:"art"` // "domain" oder "app"
	Wert          string    `json:"wert"`
	Erstellt      time.Time `json:"erstellt"`
	Subdomains    bool      `json:"subdomains"`
	Schutz        string    `json:"schutz"`
	Aktiv         bool      `json:"aktiv"`
	UrsprungID    string    `json:"ursprung_id"`
	SchluesselRef string    `json:"schluessel_ref,omitempty"`
	Geaendert     time.Time `json:"geaendert"`
	PfadModus     string    `json:"pfad_modus,omitempty"`
	QueryModus    string    `json:"query_modus,omitempty"`
	Ziele         []Ziel    `json:"ziele,omitempty"`
	Ausnahmen     []Ziel    `json:"ausnahmen,omitempty"`
	KatalogStand  string    `json:"katalog_stand,omitempty"`
	Bezeichnung   string    `json:"bezeichnung,omitempty"`
	Idempotenz    string    `json:"idempotenz,omitempty"`
	// KurzMinuten erlaubt eine ganze Website jeden Tag so viele Minuten lang (0 = nie).
	KurzMinuten int `json:"kurz_minuten,omitempty"`
}

// Erlaubnis ist ein Eintrag der Liste „Immer erlauben“: eine Domain, auf Wunsch mit allen
// Subdomains. Sie gilt vor jeder Sperre, egal ob einzeln, als Gruppe oder aus einem Feed.
type Erlaubnis struct {
	ID         string    `json:"id"`
	Wert       string    `json:"wert"`
	Subdomains bool      `json:"subdomains"`
	Erstellt   time.Time `json:"erstellt"`
}

func (e Erlaubnis) Ziel() Ziel { return Ziel{Typ: "domain", Wert: e.Wert, Subdomains: e.Subdomains} }

type zustand struct {
	AppGeschuetzt  bool                       `json:"app_geschuetzt,omitempty"`
	Korrekturen    []Korrektur                `json:"korrekturen,omitempty"`
	BrowserGeraete []BrowserGeraet            `json:"browser_geraete,omitempty"`
	Feeds          []FeedStand                `json:"feeds,omitempty"`
	Version        int                        `json:"version"`
	MasterHash     string                     `json:"master_hash,omitempty"`
	MasterHerkunft string                     `json:"master_herkunft,omitempty"`
	MasterErneuert time.Time                  `json:"master_erneuert,omitempty"` // zuletzt ein neuer Einrichtungsschlüssel
	KeyPauseBis    time.Time                  `json:"key_pause_bis,omitempty"`
	Gruppen        []Gruppe                   `json:"gruppen,omitempty"`
	Freigaben      map[string]KatalogFreigabe `json:"katalog_freigaben,omitempty"`
	SchluesselHash string                     `json:"schluessel_hash,omitempty"`
	Eintraege      []Eintrag                  `json:"regeln_v2"`
	// Liste „Immer erlauben“: gilt vor allen Sperren.
	Erlaubnisse []Erlaubnis `json:"erlaubnisse,omitempty"`
	// „Kurz erlauben“: geöffnete Zeitfenster und Tagesverbrauch je Sperre (Schlüssel: Regel-ID).
	Kurz      map[string]KurzStand `json:"kurz,omitempty"`
	Downgrade string               `json:"eintraege"`
	// Stand zählt jede Änderung hoch – Agenten lehnen ältere Listen ab.
	Stand uint64 `json:"stand"`
	// Ed25519-Schlüssel, mit dem die Sperrliste für Agenten signiert wird.
	Signatur string `json:"signatur_schluessel,omitempty"`
	// In der Oberfläche gespeicherte Einstellungen (haben Vorrang vor Umgebungsvariablen).
	Einstellungen Einstellungen `json:"einstellungen"`
	// Heimnetz-Anschluss: dieselben Sperren für andere Geräte im Heimnetz (nil = aus).
	Heimnetz *HeimnetzEinstellung `json:"heimnetz,omitempty"`
	// Öffentlicher Name des Anschlusses (DuckDNS). Der Schlüssel "unterwegs" stammt aus der Zeit
	// des WireGuard-Tunnels und bleibt, damit vorhandene Einstellungen erhalten bleiben.
	Anschluss *AnschlussEinstellung `json:"unterwegs,omitempty"`
	// Geräte ohne App: verschlüsselte Namensauflösung (DoH) über den öffentlichen Namen (nil = nie eingerichtet).
	DoH *DoHEinstellung `json:"doh,omitempty"`
	// Das Adminkonto und seine Anmeldesitzungen (nur Hashes der Sitzungsschlüssel).
	Konto     *Konto           `json:"konto,omitempty"`
	Sitzungen []SitzungEintrag `json:"sitzungen,omitempty"`
	// Pause der Sperren bis zu diesem Zeitpunkt (Nullwert: keine Pause).
	PauseBis time.Time `json:"pause_bis,omitempty"`
	// Verlauf der Geräte unter „Meine Geräte“ (nil = aus, Frist 3 Monate).
	Verlauf *VerlaufEinstellung `json:"verlauf,omitempty"`
	// Kopplung mit Google Drive für den Verlauf (Zugang, Refresh-Token, Ordner).
	Google *GoogleEinstellung `json:"google,omitempty"`
}

// Einstellungen aus älteren Versionen. Die frühere Angabe „protokoll“ (Liste der letzten
// DNS-Fragen) gibt es nicht mehr; eine Datei mit ihr lädt weiter, beim nächsten Speichern
// fällt sie weg.
type Einstellungen struct {
	Adresse  string   `json:"adresse,omitempty"`  // IPv4 dieses Rechners im Heimnetz
	Adresse6 string   `json:"adresse6,omitempty"` // IPv6 (ULA) dieses Rechners
	Router   string   `json:"router,omitempty"`   // IP des Routers (für fritz.box & Co.)
	Anbieter string   `json:"anbieter,omitempty"` // quad9, cloudflare, google, eigener
	Upstream []string `json:"upstream,omitempty"` // nur bei „eigener“
}

var ErrNichtGefunden = errors.New("Eintrag nicht gefunden.")

// Speicher hält Sperrliste und Schlüssel-Hash und schreibt sie atomar in eine JSON-Datei.
type Speicher struct {
	mu       sync.Mutex
	dohMu    sync.Mutex // reiht AendereDoH ein, damit keine Änderung eine andere überschreibt
	googleMu sync.Mutex // dasselbe für AendereGoogle
	pfad     string
	z        zustand
	policy   atomic.Pointer[PolicySnapshot]
	// lokalerAgent ist die Gerätekopplung des Durchsetzungsdienstes dieses Rechners.
	lokalerAgent atomic.Value // string
}

func (s *Speicher) LokalerAgent() string {
	id, _ := s.lokalerAgent.Load().(string)
	return id
}

func LadeSpeicher(verzeichnis string) (*Speicher, error) {
	if err := os.MkdirAll(verzeichnis, 0o700); err != nil {
		return nil, err
	}
	s := &Speicher{
		pfad: filepath.Join(verzeichnis, "sainfra.json"),
		z:    zustand{Version: 2, Downgrade: "Riegel ab Version 5: kein Weg zurück zu älteren Programmen"},
	}
	daten, err := os.ReadFile(s.pfad)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := dekodiereZustand(daten, &s.z); err != nil {
			return nil, errors.New("sainfra.json ist beschädigt: " + err.Error())
		}
	}
	if s.z.Signatur != "" {
		seed, err := base64.StdEncoding.DecodeString(s.z.Signatur)
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, errors.New("sainfra.json: ungültiger Signaturschlüssel; Original unverändert lassen")
		}
	}
	if err := pruefeRegelbestand(s.z); err != nil {
		return nil, err
	}
	if s.z.Signatur == "" {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		s.z.Signatur = base64.StdEncoding.EncodeToString(priv.Seed())
		if err := s.sichern(); err != nil {
			return nil, err
		}
	}
	s.neuAufbauen()
	return s, nil
}

func (s *Speicher) privaterSchluessel() ed25519.PrivateKey {
	seed, err := base64.StdEncoding.DecodeString(s.z.Signatur)
	if err != nil || len(seed) != ed25519.SeedSize {
		panic("sainfra.json: ungültiger Signaturschlüssel")
	}
	return ed25519.NewKeyFromSeed(seed)
}

func (s *Speicher) OeffentlicherSchluessel() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return base64.StdEncoding.EncodeToString(s.privaterSchluessel().Public().(ed25519.PublicKey))
}

func (s *Speicher) Eingerichtet() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.z.SchluesselHash != ""
}

func (s *Speicher) SetzeHash(hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	alt := s.z
	s.z.SchluesselHash = hash
	if s.z.MasterHash == "" {
		s.z.MasterHash = hash
		s.z.MasterHerkunft = "einrichtung"
	}
	if err := s.sichern(); err != nil {
		s.z = alt
		return err
	}
	return nil
}

// schluesselFrist: So lange nach einem neuen Einrichtungsschlüssel gibt es keinen weiteren.
const schluesselFrist = 30 * 24 * time.Hour

var ErrSchluesselFrist = errors.New("Einen neuen Schlüssel gibt es erst nach 30 Tagen wieder.")

// NaechsterSchluessel sagt, ab wann es wieder einen neuen Einrichtungsschlüssel gibt.
// Die Nullzeit heißt: sofort.
func (s *Speicher) NaechsterSchluessel() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.z.MasterErneuert.IsZero() {
		return time.Time{}
	}
	return s.z.MasterErneuert.Add(schluesselFrist)
}

// ErneuereSchluessel ersetzt den Einrichtungsschlüssel, ohne den bisherigen zu kennen.
// Das geht höchstens einmal in 30 Tagen; danach gilt nur noch der neue Schlüssel.
func (s *Speicher) ErneuereSchluessel(hash string, jetzt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.z.MasterErneuert.IsZero() && jetzt.Before(s.z.MasterErneuert.Add(schluesselFrist)) {
		return ErrSchluesselFrist
	}
	alt := s.z
	s.z.SchluesselHash, s.z.MasterHash = hash, hash
	s.z.MasterHerkunft, s.z.MasterErneuert = "erneuert", jetzt.UTC()
	if err := s.sichern(); err != nil {
		s.z = alt
		return err
	}
	return nil
}

func (s *Speicher) Einstellungen() Einstellungen {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.z.Einstellungen
	e.Upstream = append([]string(nil), e.Upstream...)
	return e
}

// Heimnetz liefert den gespeicherten Heimnetz-Anschluss (leere Adresse = aus).
func (s *Speicher) Heimnetz() HeimnetzEinstellung {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.z.Heimnetz == nil {
		return HeimnetzEinstellung{}
	}
	return *s.z.Heimnetz
}

func (s *Speicher) SetzeHeimnetz(h HeimnetzEinstellung) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	alt := s.z.Heimnetz
	if h.Adresse == "" {
		s.z.Heimnetz = nil
	} else {
		s.z.Heimnetz = &h
	}
	if err := s.sichern(); err != nil {
		s.z.Heimnetz = alt
		return err
	}
	return nil
}

func (s *Speicher) Eintraege() []Eintrag {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Eintrag, len(s.z.Eintraege))
	copy(out, s.z.Eintraege)
	return out
}

func (s *Speicher) neuAufbauen() {
	s.policy.Store(bauePolicy(s.z))
}

// sichern schreibt atomar: temporäre Datei, fsync, umbenennen.
func (s *Speicher) sichern() error {
	daten, err := json.MarshalIndent(s.z, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.pfad), ".sainfra-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(daten); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmp.Name(), 0o600)
	return os.Rename(tmp.Name(), s.pfad)
}

func neueID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
