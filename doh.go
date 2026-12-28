package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
)

// Verschlüsselte Namensauflösung (DNS über HTTPS, RFC 8484) für Geräte ohne App: Das iPhone
// erhält ein Profil, Linux- und Windows-Rechner Richtlinien für ihre Browser, ein Chromebook eine
// Seite für seine Einstellung „Sicheres DNS verwenden“, jeweils mit einer geheimen Adresse je Gerät.
// Android-Geräte nutzen ihre Einstellung „Privates DNS“, also DNS über TLS (RFC 7858) auf Port 853;
// sie erkennt Riegel an einem eigenen Namen je Gerät unter dem DuckDNS-Namen. Die Geräte lösen
// Namen dann über diesen Rechner auf, zu Hause wie unterwegs. Von außen erreichbar ist nur dieser
// Zugang, nicht die Verwaltung. Wer die geheime Adresse nicht kennt, bekommt keine Antwort.

const (
	dohPortVorgabe    = 8853 // 8443 ist oft schon belegt, etwa von Docker
	dohPortAussen     = 443  // so erreichen die Geräte den Router; er leitet auf den Port dieses Rechners weiter
	dohMaxGeraete     = 20
	dohPfad           = "/dns-query/"
	dohProfilPfad     = "/profil/"
	dohLinuxPfad      = "/linux/"
	dohWindowsPfad    = "/windows/"
	dohChromebookPfad = "/c/" // kurz, weil man den Link am Chromebook abtippt
	dohAndroidPfad    = "/a/"
	dohDoTPortAussen  = 853 // fest: Android fragt „Privates DNS“ immer auf diesem Port an
	dohProfilGueltig  = 15 * time.Minute
	dohCodeZeichen    = 10                                // etwa 50 Bit; kurz genug zum Abtippen, gilt nur 15 Minuten
	dohCodeAlphabet   = "abcdefghjkmnpqrstuvwxyz23456789" // ohne leicht verwechselbare Zeichen
	dohMaxNachricht   = 4096
	dohGleichzeitig   = 64
	dohTokenBytes     = 32
	dohWiederholung   = 30 * time.Second
	dohZertPruefung   = 6 * time.Hour
	dohErsteWartezeit = time.Hour

	dohHandshakeZeit      = 10 * time.Second
	dohMaxHandshakes      = 128
	dohHandshakesJeAdr    = 8   // gleichzeitige Handshakes je Adresse im Internet
	dohMaxVerbindungen    = 512 // offene Verbindungen für DNS über HTTPS und die Einrichtung
	dohVerbindungenJeAdr  = 32
	dohMaxDoTVerbindungen = 64
	dohDoTJeGeraet        = 4  // mehr braucht ein Android-Gerät nicht; eine weitere schließt die älteste
	dohDoTGleichzeitig    = 16 // Fragen je Verbindung, die zugleich beantwortet werden
	dohJeGeraet           = 16 // Fragen je Gerät, die zugleich beantwortet werden
	dohDoTLeerlauf        = 2 * time.Minute
	dohNachLaden          = 2 * time.Minute  // so lange gilt ein Code noch, nachdem das Gerät die Einrichtung geladen hat
	dohFehlFenster        = 10 * time.Minute // Fehlversuche mit Codes zählen so lange
	dohFehlJeAdr          = 20
	dohFehlGesamt         = 1000
	dohPruefName          = "riegel-pruefung" // deckt das Zertifikat Namen unter dem DuckDNS-Namen ab?
)

type DoHGeraet struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Art      string    `json:"art,omitempty"` // leer: iPhone oder iPad; "linux", "windows": Browser-Richtlinien; "chromebook"; "android", "android-tablet"
	Token    string    `json:"token"`
	DoT      string    `json:"dot,omitempty"` // nur Android: „Privates DNS“ heißt <DoT>.<DuckDNS-Name>
	Erstellt time.Time `json:"erstellt"`
}

const (
	dohArtLinux         = "linux"
	dohArtWindows       = "windows"
	dohArtChromebook    = "chromebook"
	dohArtAndroid       = "android"
	dohArtAndroidTablet = "android-tablet"
)

// dohArt ist die Geräteart für Oberfläche und Schnittstelle.
func (g DoHGeraet) dohArt() string {
	switch g.Art {
	case dohArtLinux, dohArtWindows, dohArtChromebook, dohArtAndroid, dohArtAndroidTablet:
		return g.Art
	}
	return "ios"
}

// einrichtungsArt fasst Arten mit derselben Einrichtung zusammen: Smartphone und Tablet mit
// Android richten sich gleich ein.
func einrichtungsArt(art string) string {
	if art == dohArtAndroidTablet {
		return dohArtAndroid
	}
	return art
}

func (g DoHGeraet) istAndroid() bool { return einrichtungsArt(g.dohArt()) == dohArtAndroid }

// dohDoTName ist der Name, den man am Android-Gerät unter „Privates DNS“ einträgt.
func dohDoTName(host string, g DoHGeraet) string {
	return g.DoT + "." + strings.ToLower(host)
}

// brauchtAndroid: Mit einem Android-Gerät muss das Zertifikat auch die Namen der Geräte abdecken.
func (e DoHEinstellung) brauchtAndroid() bool {
	for _, g := range e.Geraete {
		if g.istAndroid() {
			return true
		}
	}
	return false
}

// DoHZertifikat ist das Serverzertifikat für den öffentlichen Namen des Anschlusses.
type DoHZertifikat struct {
	Name       string `json:"name,omitempty"`
	Kette      string `json:"kette,omitempty"`      // PEM, Serverzertifikat zuerst
	Schluessel string `json:"schluessel,omitempty"` // PEM, privat
}

type DoHEinstellung struct {
	Aktiv      bool          `json:"aktiv"`
	Port       int           `json:"port,omitempty"`        // auf diesem Rechner
	PortAussen int           `json:"port_aussen,omitempty"` // am Router, steht in den Profilen
	Geraete    []DoHGeraet   `json:"geraete,omitempty"`
	Zertifikat DoHZertifikat `json:"zertifikat,omitzero"`
	ACMEKonto  string        `json:"acme_konto,omitempty"` // PEM, privater Kontoschlüssel bei Let's Encrypt
}

func (e DoHEinstellung) port() int {
	if e.Port > 0 {
		return e.Port
	}
	return dohPortVorgabe
}

// portAussen ist der Port in der Adresse der Profile. Ein iPhone erreichte beim ersten Test
// einen Zugang auf 8853 nicht; 443 ist der übliche Port für DNS über HTTPS. Der Router nimmt
// ihn an und leitet ihn auf port() weiter, damit auf diesem Rechner kein belegter Port nötig ist.
func (e DoHEinstellung) portAussen() int {
	if e.PortAussen > 0 {
		return e.PortAussen
	}
	return dohPortAussen
}

// pruefeDoHPort: 443 oder ein Port ab 1024, damit kein Systemdienst verdrängt wird.
func pruefeDoHPort(p int) error {
	if p == 443 || (p >= 1024 && p <= 65535) {
		return nil
	}
	return errors.New("Bitte Port 443 oder einen Port von 1024 bis 65535 angeben.")
}

func neuerDoHToken() (string, error) {
	b := make([]byte, dohTokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func tokenSchluessel(token string) string {
	s := sha256.Sum256([]byte(token))
	return hex.EncodeToString(s[:])
}

// --- Speicher ---

func (s *Speicher) DoH() DoHEinstellung {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.z.DoH == nil {
		return DoHEinstellung{Port: dohPortVorgabe}
	}
	e := *s.z.DoH
	e.Geraete = append([]DoHGeraet(nil), e.Geraete...)
	return e
}

// AendereDoH ändert die Einstellung atomar; schlägt fn fehl, bleibt alles unverändert.
// Änderungen laufen nacheinander: Holt etwa das Zertifikat im Hintergrund seinen Stand,
// während ein Gerät hinzukommt, geht keins von beiden verloren. fn darf den Speicher
// nicht selbst aufrufen.
func (s *Speicher) AendereDoH(fn func(*DoHEinstellung) error) (DoHEinstellung, error) {
	s.dohMu.Lock()
	defer s.dohMu.Unlock()
	e := s.DoH()
	if err := fn(&e); err != nil {
		return DoHEinstellung{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	alt := s.z.DoH
	neu := e
	s.z.DoH = &neu
	if err := s.sichern(); err != nil {
		s.z.DoH = alt
		return DoHEinstellung{}, err
	}
	return e, nil
}

// --- Betrieb ---

type dohGeraetStand struct {
	Gesehen  time.Time `json:"gesehen"`
	Anfragen uint64    `json:"anfragen"`
	Weg      string    `json:"weg"`    // "heimnetz" oder "internet"
	Profil   time.Time `json:"profil"` // Profil oder Skript zuletzt über einen Code geladen
}

// dohProfilCode erlaubt kurz, die Einrichtung eines Geräts über den öffentlichen Zugang zu
// laden: das Profil für iPhone und iPad oder das Skript für Linux und Windows.
type dohProfilCode struct {
	geraet string
	bis    time.Time
}

type dohFehl struct {
	anzahl int
	seit   time.Time
}

type dohZertStand struct {
	Zeit     time.Time `json:"zeit"`
	Ergebnis string    `json:"ergebnis"`
	Laeuft   bool      `json:"laeuft"`
}

// DoH betreibt den Zugang und hält sein Zertifikat aktuell.
type DoH struct {
	sp  *Speicher
	f   *DNSFilter
	ctx context.Context

	geraete  atomic.Pointer[map[string]DoHGeraet] // Hash des Tokens → Gerät
	dotNamen atomic.Pointer[map[string]DoHGeraet] // Name für „Privates DNS“ (ohne DuckDNS-Namen) → Android-Gerät
	zert     atomic.Pointer[tls.Certificate]
	zName    atomic.Value // string: Name, für den das Zertifikat gilt
	sem      chan struct{}

	mu   sync.Mutex
	port int
	stop context.CancelFunc

	aktiv      atomic.Bool
	fehler     atomic.Value // string
	anfragen   atomic.Uint64
	abgewiesen atomic.Uint64 // Anfragen an /dns-query/ oder einen Einrichtungspfad, die nicht beantwortet wurden

	statMu     sync.Mutex
	stat       map[string]*dohGeraetStand
	kontakt    time.Time // letzte Verbindung mit dem eigenen Namen, auch ohne gültige Anfrage
	kontaktWeg string
	codes      map[string]dohProfilCode // Hash des Codes → Gerät
	fehl       map[string]dohFehl       // Fehlversuche mit Codes je Adresse im Internet
	fehlAlle   dohFehl

	platzMu  sync.Mutex
	jeGeraet map[string]chan struct{} // Geräte-ID → Plätze für gleichzeitige Fragen
	dotOffen map[string][]*tls.Conn   // Geräte-ID → offene DoT-Verbindungen, älteste zuerst

	dienste dohDienste
	verlauf atomic.Pointer[Verlauf]

	zMu       sync.Mutex
	zStand    dohZertStand
	naechster time.Time
	wartezeit time.Duration
	anstoss   chan struct{}
}

func NeuerDoH(ctx context.Context, sp *Speicher, f *DNSFilter) *DoH {
	d := &DoH{sp: sp, f: f, ctx: ctx, sem: make(chan struct{}, dohGleichzeitig), dienste: standardDienste(),
		stat: map[string]*dohGeraetStand{}, codes: map[string]dohProfilCode{}, fehl: map[string]dohFehl{},
		jeGeraet: map[string]chan struct{}{}, dotOffen: map[string][]*tls.Conn{}, anstoss: make(chan struct{}, 1), wartezeit: dohErsteWartezeit}
	d.fehler.Store("")
	d.zName.Store("")
	leer, leerDoT := map[string]DoHGeraet{}, map[string]DoHGeraet{}
	d.geraete.Store(&leer)
	d.dotNamen.Store(&leerDoT)
	d.Anwenden()
	go d.zertifikatPflege(ctx)
	return d
}

// Anwenden übernimmt Geräte, Zertifikat und Port aus der gespeicherten Einstellung. Eine
// Wartezeit nach einem fehlgeschlagenen Zertifikatsantrag bleibt bestehen.
func (d *DoH) Anwenden() {
	e := d.sp.DoH()
	m := make(map[string]DoHGeraet, len(e.Geraete))
	dot := map[string]DoHGeraet{}
	for _, g := range e.Geraete {
		m[tokenSchluessel(g.Token)] = g
		if g.istAndroid() && g.DoT != "" {
			dot[g.DoT] = g
		}
	}
	d.geraete.Store(&m)
	d.dotNamen.Store(&dot)
	d.ladeZertifikat(e.Zertifikat)
	port := 0
	if e.Aktiv {
		port = e.port()
	}
	d.setzePort(port)
	d.stosseAn()
}

// ZertifikatNeuVersuchen hebt die Wartezeit auf, etwa nach einem neuen Namen oder Token.
func (d *DoH) ZertifikatNeuVersuchen() {
	d.zMu.Lock()
	d.naechster = time.Time{}
	d.wartezeit = dohErsteWartezeit
	d.zMu.Unlock()
	d.stosseAn()
}

func (d *DoH) stosseAn() {
	select {
	case d.anstoss <- struct{}{}:
	default:
	}
}

// ladeZertifikat übernimmt ein gespeichertes Zertifikat, wenn es lesbar ist.
func (d *DoH) ladeZertifikat(z DoHZertifikat) {
	if z.Kette == "" || z.Schluessel == "" {
		d.zert.Store(nil)
		d.zName.Store("")
		return
	}
	c, err := tls.X509KeyPair([]byte(z.Kette), []byte(z.Schluessel))
	if err != nil || c.Leaf == nil {
		log.Printf("DoH: gespeichertes Zertifikat nicht lesbar: %v", err)
		d.zert.Store(nil)
		d.zName.Store("")
		return
	}
	d.zert.Store(&c)
	d.zName.Store(z.Name)
}

func (d *DoH) zertifikatName() string { n, _ := d.zName.Load().(string); return n }

// zertifikatFuer liefert das Zertifikat nur für den eigenen Namen und die Namen eingerichteter
// Android-Geräte. Wer per IP-Adresse oder mit einem fremden Namen anfragt, etwa ein Scanner,
// bekommt keinen Verbindungsaufbau.
func (d *DoH) zertifikatFuer(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	c := d.zert.Load()
	if c == nil {
		return nil, errors.New("noch kein Zertifikat")
	}
	name := strings.ToLower(strings.TrimSuffix(hello.ServerName, "."))
	if name != strings.ToLower(d.zertifikatName()) {
		if _, ok := d.dotGeraet(name); !ok || c.Leaf.VerifyHostname(name) != nil {
			return nil, errors.New("unbekannter Name")
		}
	}
	if hello.Conn != nil {
		d.merkeKontakt(adresseIP(hello.Conn.RemoteAddr()))
	}
	return c, nil
}

// dotGeraet findet das Android-Gerät zum Namen <DoT>.<DuckDNS-Name>.
func (d *DoH) dotGeraet(name string) (DoHGeraet, bool) {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	teil, rest, ok := strings.Cut(name, ".")
	if !ok || teil == "" || rest == "" || rest != strings.ToLower(d.zertifikatName()) {
		return DoHGeraet{}, false
	}
	m := d.dotNamen.Load()
	if m == nil {
		return DoHGeraet{}, false
	}
	g, ok := (*m)[teil]
	return g, ok
}

// zertifikatFuerAndroid: Deckt das Zertifikat auch die Namen der Android-Geräte ab?
func (d *DoH) zertifikatFuerAndroid() bool {
	c := d.zert.Load()
	return c != nil && d.zertifikatName() != "" && c.Leaf.VerifyHostname(dohPruefName+"."+d.zertifikatName()) == nil
}

func adresseIP(a net.Addr) net.IP {
	if t, ok := a.(*net.TCPAddr); ok {
		return t.IP
	}
	return nil
}

func (d *DoH) setzePort(port int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if port == d.port && (port == 0 || d.stop != nil) {
		return
	}
	if d.stop != nil {
		d.stop()
		d.stop = nil
	}
	d.port = port
	d.aktiv.Store(false)
	d.fehler.Store("")
	if port == 0 {
		return
	}
	ctx, stop := context.WithCancel(d.ctx)
	d.stop = stop
	go d.betreibe(ctx, port)
}

// betreibe hält den Zugang offen. Ist der Port belegt, versucht es der Zugang in Abständen
// erneut, bis die Einstellung wechselt.
func (d *DoH) betreibe(ctx context.Context, port int) {
	adresse := ":" + strconv.Itoa(port)
	for {
		ln, err := net.Listen("tcp", adresse)
		if err == nil {
			cfg := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: d.zertifikatFuer,
				NextProtos: []string{"h2", "http/1.1", "dot"}}
			v := &dohVerteiler{roh: ln, conns: make(chan net.Conn), ende: make(chan struct{}),
				offen: map[net.Conn]string{}, zaehler: neuerZaehler()}
			srv := &http.Server{
				Handler:           d,
				TLSConfig:         cfg.Clone(), // nur damit Serve HTTP/2 einrichtet; den Handshake macht verteile
				ReadHeaderTimeout: 5 * time.Second,
				ReadTimeout:       10 * time.Second,
				WriteTimeout:      10 * time.Second,
				IdleTimeout:       2 * time.Minute,
				MaxHeaderBytes:    8 << 10,
				ErrorLog:          log.New(io.Discard, "", 0), // abgewiesene Scanner nicht protokollieren
				ConnState: func(c net.Conn, s http.ConnState) {
					if s == http.StateClosed || s == http.StateHijacked {
						v.gibFrei(c)
					}
				},
				DisableGeneralOptionsHandler: true, // „OPTIONS *“ bekommt wie alles Unbekannte 404
			}
			ende := make(chan struct{})
			go func() {
				select {
				case <-ctx.Done():
					_ = srv.Close()
					_ = v.Close()
				case <-ende:
				}
			}()
			go d.verteile(ctx, v, cfg)
			d.fehler.Store("")
			d.aktiv.Store(true)
			log.Printf("DoH: Zugang für deine Geräte lauscht auf TCP %d", port)
			err = srv.Serve(v)
			close(ende)
			_ = v.Close()
			d.aktiv.Store(false)
			if ctx.Err() != nil {
				return
			}
			log.Printf("DoH: Zugang auf TCP %d ausgefallen: %v", port, err)
		}
		d.fehler.Store(dohFehlerText(port, err))
		select {
		case <-ctx.Done():
			return
		case <-time.After(dohWiederholung):
		}
	}
}

// dohVerteiler reicht Verbindungen nach dem TLS-Handshake an den HTTP-Server weiter. Android-Geräte
// sprechen DNS über TLS ohne HTTP; ihre Verbindungen erkennt verteile am Namen des Geräts.
type dohVerteiler struct {
	roh    net.Listener
	conns  chan net.Conn
	ende   chan struct{}
	einmal sync.Once

	mu      sync.Mutex
	offen   map[net.Conn]string // an den HTTP-Server gegebene Verbindungen → Adresse für den Zähler
	zaehler *dohZaehler
}

// uebergib gibt eine Verbindung an den HTTP-Server, solange die Grenzen für offene Verbindungen
// nicht erreicht sind. Der HTTP-Server meldet über ConnState, wenn sie wieder zu ist.
func (v *dohVerteiler) uebergib(c net.Conn, adr string) {
	v.mu.Lock()
	if !v.zaehler.belege(adr, dohMaxVerbindungen, dohVerbindungenJeAdr) {
		v.mu.Unlock()
		_ = c.Close()
		return
	}
	v.offen[c] = adr
	v.mu.Unlock()
	select {
	case v.conns <- c:
	case <-v.ende:
		_ = c.Close()
		v.gibFrei(c)
	}
}

func (v *dohVerteiler) gibFrei(c net.Conn) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if adr, ok := v.offen[c]; ok {
		delete(v.offen, c)
		v.zaehler.gibFrei(adr)
	}
}

// dohZaehler begrenzt Verbindungen insgesamt und je Adresse. Adressen aus dem Heimnetz zählen nur
// insgesamt: Leitet der Router Anfragen aus dem Heimnetz zurück, kommen alle Geräte von seiner Adresse.
type dohZaehler struct {
	mu     sync.Mutex
	gesamt int
	je     map[string]int
}

func neuerZaehler() *dohZaehler { return &dohZaehler{je: map[string]int{}} }

func (z *dohZaehler) belege(adr string, max, maxJe int) bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.gesamt >= max || (adr != "" && z.je[adr] >= maxJe) {
		return false
	}
	z.gesamt++
	if adr != "" {
		z.je[adr]++
	}
	return true
}

func (z *dohZaehler) gibFrei(adr string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.gesamt--
	if adr != "" {
		if z.je[adr]--; z.je[adr] <= 0 {
			delete(z.je, adr)
		}
	}
}

// grenzAdresse ist der Schlüssel für die Grenzen je Adresse: die IPv4-Adresse oder das /64-Netz
// einer IPv6-Adresse, das ein Anschluss meist ganz bekommt. Leer für Adressen aus dem Heimnetz.
func grenzAdresse(ip net.IP) string {
	if ip == nil || wegVon(ip) == "heimnetz" {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.Mask(net.CIDRMask(64, 128)).String()
}

func (v *dohVerteiler) Accept() (net.Conn, error) {
	select {
	case c := <-v.conns:
		return c, nil
	case <-v.ende:
		return nil, net.ErrClosed
	}
}

func (v *dohVerteiler) Close() error {
	v.einmal.Do(func() { close(v.ende) })
	return v.roh.Close()
}

func (v *dohVerteiler) Addr() net.Addr { return v.roh.Addr() }

// verteile nimmt Verbindungen an, führt den TLS-Handshake und gibt sie je nach Namen an den
// HTTP-Server (DNS über HTTPS, Einrichtung) oder an bedieneDoT (Android).
//
// Grenzen: Halbfertige Handshakes und offene Verbindungen sind insgesamt und je Adresse im Internet
// begrenzt, damit wenige Absender den Zugang nicht für alle Geräte belegen können.
func (d *DoH) verteile(ctx context.Context, v *dohVerteiler, cfg *tls.Config) {
	defer v.Close()
	handshakes := neuerZaehler()
	dot := make(chan struct{}, dohMaxDoTVerbindungen)
	for {
		c, err := v.roh.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return
			}
			time.Sleep(50 * time.Millisecond) // etwa zu viele offene Dateien: kurz warten
			continue
		}
		adr := grenzAdresse(adresseIP(c.RemoteAddr()))
		if !handshakes.belege(adr, dohMaxHandshakes, dohHandshakesJeAdr) {
			_ = c.Close()
			continue
		}
		go func() {
			tc := tls.Server(c, cfg)
			_ = c.SetDeadline(time.Now().Add(dohHandshakeZeit))
			err := tc.HandshakeContext(ctx)
			handshakes.gibFrei(adr)
			if err != nil {
				_ = c.Close()
				return
			}
			_ = c.SetDeadline(time.Time{})
			// Eine fortgesetzte TLS-Sitzung fragt zertifikatFuer nicht: Der Name zählt trotzdem.
			name := strings.ToLower(strings.TrimSuffix(tc.ConnectionState().ServerName, "."))
			if g, ok := d.dotGeraet(name); ok {
				select {
				case dot <- struct{}{}:
					d.bedieneDoT(ctx, tc, g)
					<-dot
				default:
				}
				_ = tc.Close()
				return
			}
			if name == "" || name != strings.ToLower(d.zertifikatName()) {
				_ = tc.Close()
				return
			}
			v.uebergib(tc, adr)
		}()
	}
}

// dotAnmelden merkt sich eine DoT-Verbindung eines Geräts. Hat das Gerät schon dohDoTJeGeraet
// Verbindungen, schließt es die älteste: Ein Gerät, das neu verbindet, kommt immer an die Reihe.
func (d *DoH) dotAnmelden(id string, c *tls.Conn) {
	d.platzMu.Lock()
	defer d.platzMu.Unlock()
	offen := append(d.dotOffen[id], c)
	for len(offen) > dohDoTJeGeraet {
		_ = offen[0].Close()
		offen = offen[1:]
	}
	d.dotOffen[id] = offen
}

func (d *DoH) dotAbmelden(id string, c *tls.Conn) {
	d.platzMu.Lock()
	defer d.platzMu.Unlock()
	offen := d.dotOffen[id][:0:0]
	for _, o := range d.dotOffen[id] {
		if o != c {
			offen = append(offen, o)
		}
	}
	if len(offen) == 0 {
		delete(d.dotOffen, id)
	} else {
		d.dotOffen[id] = offen
	}
}

// geraetPlatz liefert die Plätze eines Geräts für gleichzeitige Fragen.
func (d *DoH) geraetPlatz(id string) chan struct{} {
	d.platzMu.Lock()
	defer d.platzMu.Unlock()
	p := d.jeGeraet[id]
	if p == nil {
		p = make(chan struct{}, dohJeGeraet)
		d.jeGeraet[id] = p
	}
	return p
}

// bedieneDoT beantwortet DNS über TLS (RFC 7858) für ein Android-Gerät: Nachrichten mit
// vorangestellter Länge, mehrere Fragen auf einer Verbindung, auch gleichzeitig (RFC 7766).
func (d *DoH) bedieneDoT(ctx context.Context, c *tls.Conn, g DoHGeraet) {
	stopp := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stopp()
	d.dotAnmelden(g.ID, c)
	defer d.dotAbmelden(g.ID, c)
	platz := d.geraetPlatz(g.ID)
	ip := adresseIP(c.RemoteAddr())
	name := c.ConnectionState().ServerName
	var schreibMu sync.Mutex
	var laufend sync.WaitGroup
	defer laufend.Wait()
	gleichzeitig := make(chan struct{}, dohDoTGleichzeitig)
	kopf := make([]byte, 2)
	for {
		_ = c.SetReadDeadline(time.Now().Add(dohDoTLeerlauf))
		if _, err := io.ReadFull(c, kopf); err != nil {
			return
		}
		n := int(binary.BigEndian.Uint16(kopf))
		if n == 0 || n > dohMaxNachricht {
			d.abgewiesen.Add(1)
			return
		}
		roh := make([]byte, n)
		if _, err := io.ReadFull(c, roh); err != nil {
			return
		}
		frage := new(dns.Msg)
		if frage.Unpack(roh) != nil {
			d.abgewiesen.Add(1)
			return
		}
		// Ein entferntes Gerät bekommt auch auf einer offenen Verbindung keine Antwort mehr.
		if aktuell, ok := d.dotGeraet(name); !ok || aktuell.ID != g.ID {
			d.abgewiesen.Add(1)
			return
		}
		select {
		case gleichzeitig <- struct{}{}:
		case <-ctx.Done():
			return
		}
		laufend.Add(1)
		go func() {
			defer laufend.Done()
			defer func() { <-gleichzeitig }()
			select {
			case platz <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-platz }()
			select {
			case d.sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			antwort := d.beantworteGeraet(frage, ip, g.ID)
			<-d.sem
			d.merke(g.ID, ip)
			gepackt, err := antwort.Pack()
			if err != nil || len(gepackt) > 0xffff {
				m := new(dns.Msg)
				m.SetRcode(frage, dns.RcodeServerFailure)
				if gepackt, err = m.Pack(); err != nil {
					return
				}
			}
			puffer := make([]byte, 2+len(gepackt))
			binary.BigEndian.PutUint16(puffer, uint16(len(gepackt)))
			copy(puffer[2:], gepackt)
			schreibMu.Lock()
			defer schreibMu.Unlock()
			_ = c.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := c.Write(puffer); err != nil {
				_ = c.Close()
			}
		}()
	}
}

func dohFehlerText(port int, err error) string {
	s := err.Error()
	if strings.Contains(s, "address already in use") || strings.Contains(s, "Only one usage") {
		return "TCP-Port " + strconv.Itoa(port) + " ist schon belegt. Einen anderen Port wählen."
	}
	if strings.Contains(s, "permission denied") || strings.Contains(s, "access permissions") {
		return "Keine Berechtigung für TCP-Port " + strconv.Itoa(port) + ". Einen Port ab 1024 wählen."
	}
	return "Der Zugang konnte nicht starten: " + s
}

// ServeHTTP beantwortet DNS-Anfragen nach RFC 8484 unter /dns-query/<geheime Adresse> und
// liefert kurzzeitig die Einrichtung eines Geräts: unter /profil/<Code> das Profil für iPhone
// und iPad (QR-Code), unter /linux/<Code> und /windows/<Code> das Skript für einen Rechner, unter
// /c/<Code> die Seite für ein Chromebook und unter /a/<Code> die Seite für ein Android-Gerät.
func (d *DoH) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	d.merkeKontakt(remoteIP(r))
	if code, ok := strings.CutPrefix(r.URL.Path, dohProfilPfad); ok {
		d.liefereEinrichtung(rw, r, code, "ios")
		return
	}
	if code, ok := strings.CutPrefix(r.URL.Path, dohLinuxPfad); ok {
		d.liefereEinrichtung(rw, r, code, dohArtLinux)
		return
	}
	if code, ok := strings.CutPrefix(r.URL.Path, dohWindowsPfad); ok {
		d.liefereEinrichtung(rw, r, code, dohArtWindows)
		return
	}
	if code, ok := strings.CutPrefix(r.URL.Path, dohChromebookPfad); ok {
		d.liefereEinrichtung(rw, r, code, dohArtChromebook)
		return
	}
	if code, ok := strings.CutPrefix(r.URL.Path, dohAndroidPfad); ok {
		d.liefereEinrichtung(rw, r, code, dohArtAndroid)
		return
	}
	token, ok := strings.CutPrefix(r.URL.Path, dohPfad)
	if !ok {
		http.NotFound(rw, r)
		return
	}
	g, ok := (*d.geraete.Load())[tokenSchluessel(token)]
	if !ok || token == "" || len(token) > 64 {
		d.abgewiesen.Add(1)
		http.NotFound(rw, r)
		return
	}
	beantwortet := false
	defer func() {
		if !beantwortet {
			d.abgewiesen.Add(1)
		}
	}()
	var roh []byte
	var err error
	switch r.Method {
	case http.MethodGet:
		q := strings.TrimRight(r.URL.Query().Get("dns"), "=")
		if q == "" || len(q) > base64.RawURLEncoding.EncodedLen(dohMaxNachricht) {
			http.Error(rw, "", http.StatusBadRequest)
			return
		}
		roh, err = base64.RawURLEncoding.DecodeString(q)
	case http.MethodPost:
		if typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); typ != "application/dns-message" {
			http.Error(rw, "", http.StatusUnsupportedMediaType)
			return
		}
		roh, err = io.ReadAll(http.MaxBytesReader(rw, r.Body, dohMaxNachricht))
	default:
		rw.Header().Set("Allow", "GET, POST")
		http.Error(rw, "", http.StatusMethodNotAllowed)
		return
	}
	frage := new(dns.Msg)
	if err != nil || frage.Unpack(roh) != nil {
		http.Error(rw, "", http.StatusBadRequest)
		return
	}
	platz := d.geraetPlatz(g.ID)
	select {
	case platz <- struct{}{}:
		defer func() { <-platz }()
	default:
		http.Error(rw, "", http.StatusServiceUnavailable)
		return
	}
	select {
	case d.sem <- struct{}{}:
		defer func() { <-d.sem }()
	default:
		http.Error(rw, "", http.StatusServiceUnavailable)
		return
	}
	ip := remoteIP(r)
	antwort := d.beantworteGeraet(frage, ip, g.ID)
	d.merke(g.ID, ip)
	gepackt, err := antwort.Pack()
	if err != nil {
		http.Error(rw, "", http.StatusInternalServerError)
		return
	}
	beantwortet = true
	rw.Header().Set("Content-Type", "application/dns-message")
	rw.Header().Set("Cache-Control", "max-age="+strconv.Itoa(int(kleinsteTTL(antwort))))
	_, _ = rw.Write(gepackt)
}

// ProfilCode legt einen Code an, mit dem das Gerät seine Einrichtung für kurze Zeit über den
// öffentlichen Zugang laden kann. Ein neuer Code ersetzt den vorigen dieses Geräts.
func (d *DoH) ProfilCode(geraet string) (string, time.Time, error) {
	code, err := neuerDoHCode()
	if err != nil {
		return "", time.Time{}, err
	}
	jetzt := time.Now()
	bis := jetzt.Add(dohProfilGueltig).UTC().Truncate(time.Second)
	d.statMu.Lock()
	defer d.statMu.Unlock()
	for k, c := range d.codes {
		if c.geraet == geraet || jetzt.After(c.bis) {
			delete(d.codes, k)
		}
	}
	d.codes[tokenSchluessel(code)] = dohProfilCode{geraet: geraet, bis: bis}
	return code, bis, nil
}

// neuerDoHCode zieht den Code gleichverteilt aus dohCodeAlphabet.
func neuerDoHCode() (string, error) {
	b := make([]byte, dohCodeZeichen)
	grenze := byte(256 - 256%len(dohCodeAlphabet))
	for i := 0; i < len(b); {
		var z [1]byte
		if _, err := rand.Read(z[:]); err != nil {
			return "", err
		}
		if z[0] < grenze {
			b[i] = dohCodeAlphabet[int(z[0])%len(dohCodeAlphabet)]
			i++
		}
	}
	return string(b), nil
}

// liefereEinrichtung gibt Profil, Skript oder Seite nur mit gültigem Code, nur für ein noch
// eingerichtetes Gerät und nur in der Form seiner Geräteart heraus.
//
// Nach dem ersten Laden gilt der Code nur noch dohNachLaden, damit das Gerät die Einrichtung
// notfalls ein zweites Mal öffnen kann. Wer aus dem Internet zu oft falsche Codes schickt, bekommt
// eine Weile gar keine Einrichtung mehr, auch nicht mit dem richtigen Code.
func (d *DoH) liefereEinrichtung(rw http.ResponseWriter, r *http.Request, code, art string) {
	code = strings.ToLower(code) // abgetippt auch mit Großbuchstaben
	adr := grenzAdresse(remoteIP(r))
	jetzt := time.Now()
	d.statMu.Lock()
	c, ok := d.codes[tokenSchluessel(code)]
	gesperrt := d.zuVieleFehler(adr, jetzt)
	if ok && !gesperrt && r.Method == http.MethodGet && len(code) <= 64 && !jetzt.After(c.bis) {
		if nach := jetzt.Add(dohNachLaden).UTC().Truncate(time.Second); nach.Before(c.bis) {
			c.bis = nach
			d.codes[tokenSchluessel(code)] = c
		}
	} else {
		ok = false
		if !gesperrt {
			d.merkeFehler(adr, jetzt)
		}
	}
	d.statMu.Unlock()
	if !ok {
		d.abgewiesen.Add(1)
		http.NotFound(rw, r)
		return
	}
	e, u := d.sp.DoH(), d.sp.Anschluss()
	for _, g := range e.Geraete {
		if g.ID != c.geraet || einrichtungsArt(g.dohArt()) != art || duckdnsName(u.Endpunkt) == "" {
			continue
		}
		switch art {
		case dohArtLinux:
			if schreibeLinuxSkript(rw, u.Endpunkt, e.portAussen(), g) != nil {
				d.abgewiesen.Add(1)
				http.NotFound(rw, r)
				return
			}
		case dohArtWindows:
			if schreibeWindowsSkript(rw, u.Endpunkt, e.portAussen(), g) != nil {
				d.abgewiesen.Add(1)
				http.NotFound(rw, r)
				return
			}
		case dohArtChromebook:
			if schreibeChromebookSeite(rw, u.Endpunkt, e.portAussen(), g) != nil {
				d.abgewiesen.Add(1)
				http.NotFound(rw, r)
				return
			}
		case dohArtAndroid:
			if schreibeAndroidSeite(rw, u.Endpunkt, g) != nil {
				d.abgewiesen.Add(1)
				http.NotFound(rw, r)
				return
			}
		default:
			schreibeProfil(rw, u.Endpunkt, e.portAussen(), g)
		}
		d.statMu.Lock()
		d.standVon(g.ID).Profil = time.Now().UTC().Truncate(time.Second)
		d.statMu.Unlock()
		log.Printf("DoH: Einrichtung für „%s“ geladen (%s).", g.Name, dohWegText[wegVon(remoteIP(r))])
		return
	}
	d.abgewiesen.Add(1)
	http.NotFound(rw, r)
}

// zuVieleFehler: Kam von dieser Adresse oder insgesamt aus dem Internet zuletzt zu viel Falsches?
// statMu muss gehalten werden. Adressen aus dem Heimnetz zählen nicht.
func (d *DoH) zuVieleFehler(adr string, jetzt time.Time) bool {
	if adr == "" {
		return false
	}
	if jetzt.Sub(d.fehlAlle.seit) < dohFehlFenster && d.fehlAlle.anzahl >= dohFehlGesamt {
		return true
	}
	f, ok := d.fehl[adr]
	return ok && jetzt.Sub(f.seit) < dohFehlFenster && f.anzahl >= dohFehlJeAdr
}

// merkeFehler zählt einen Fehlversuch; statMu muss gehalten werden.
func (d *DoH) merkeFehler(adr string, jetzt time.Time) {
	if adr == "" {
		return
	}
	zaehle := func(f dohFehl) dohFehl {
		if jetzt.Sub(f.seit) >= dohFehlFenster {
			f = dohFehl{seit: jetzt}
		}
		f.anzahl++
		return f
	}
	d.fehlAlle = zaehle(d.fehlAlle)
	if len(d.fehl) >= 4096 {
		for k, f := range d.fehl {
			if jetzt.Sub(f.seit) >= dohFehlFenster {
				delete(d.fehl, k)
			}
		}
	}
	if _, ok := d.fehl[adr]; ok || len(d.fehl) < 4096 {
		d.fehl[adr] = zaehle(d.fehl[adr])
	}
}

// dohWegText beschreibt den Weg einer Anfrage im Protokoll.
var dohWegText = map[string]string{"internet": "über das Internet", "heimnetz": "aus dem Heimnetz"}

func wegVon(ip net.IP) string {
	if ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return "heimnetz"
	}
	return "internet"
}

func (d *DoH) merkeKontakt(ip net.IP) {
	d.statMu.Lock()
	d.kontakt, d.kontaktWeg = time.Now().UTC().Truncate(time.Second), wegVon(ip)
	d.statMu.Unlock()
}

// standVon liefert den Stand eines Geräts; statMu muss gehalten werden.
func (d *DoH) standVon(id string) *dohGeraetStand {
	s := d.stat[id]
	if s == nil {
		s = &dohGeraetStand{}
		d.stat[id] = s
	}
	return s
}

// beantworteGeraet beantwortet die Frage eines Geräts und nimmt sie in den Verlauf auf.
func (d *DoH) beantworteGeraet(frage *dns.Msg, ip net.IP, geraet string) *dns.Msg {
	m, w := d.beantworteMit(frage, ip)
	if v := d.verlauf.Load(); v != nil && w.entschieden && len(frage.Question) == 1 {
		q := frage.Question[0]
		v.Anfrage(geraet, q.Name, q.Qtype, w.gesperrt, w.kurz, wegVon(ip) == "internet")
	}
	return m
}

// SetzeVerlauf verbindet den Zugang mit dem Verlauf (nil: nichts aufnehmen).
func (d *DoH) SetzeVerlauf(v *Verlauf) { d.verlauf.Store(v) }

// beantworteMit nutzt dieselben Regeln wie der Heimnetz-Anschluss (Sperrantwort 127.0.0.1).
// Erlaubtes fragt der Filter über UDP nach; ist die Antwort zu groß, ein zweites Mal über TCP.
func (d *DoH) beantworteMit(frage *dns.Msg, ip net.IP) (*dns.Msg, *dohSchreiber) {
	w := &dohSchreiber{remote: &net.UDPAddr{IP: ip}}
	d.f.bediene(w, frage, true)
	if w.msg != nil && w.msg.Truncated {
		t := &dohSchreiber{remote: &net.TCPAddr{IP: ip}}
		d.f.bediene(t, frage, true)
		if t.msg != nil {
			w = t
		}
	}
	if w.msg == nil {
		m := new(dns.Msg)
		m.SetRcode(frage, dns.RcodeServerFailure)
		return m, w
	}
	return w.msg, w
}

func kleinsteTTL(m *dns.Msg) uint32 {
	kleinste := uint32(0)
	erste := true
	for _, rr := range append(append([]dns.RR(nil), m.Answer...), m.Ns...) {
		if ttl := rr.Header().Ttl; erste || ttl < kleinste {
			kleinste, erste = ttl, false
		}
	}
	return kleinste
}

func (d *DoH) merke(id string, ip net.IP) {
	d.anfragen.Add(1)
	d.statMu.Lock()
	defer d.statMu.Unlock()
	s := d.standVon(id)
	s.Gesehen = time.Now().UTC().Truncate(time.Second)
	s.Anfragen++
	s.Weg = wegVon(ip)
}

// GeraetStand liefert, wann ein Gerät zuletzt gefragt hat und auf welchem Weg.
func (d *DoH) GeraetStand(id string) (dohGeraetStand, bool) {
	d.statMu.Lock()
	defer d.statMu.Unlock()
	s, ok := d.stat[id]
	if !ok {
		return dohGeraetStand{}, false
	}
	return *s, true
}

type DoHStatus struct {
	Aktiv      bool         `json:"aktiv"`
	Port       int          `json:"port"`
	Fehler     string       `json:"fehler,omitempty"`
	Anfragen   uint64       `json:"anfragen"`
	Abgewiesen uint64       `json:"abgewiesen"`
	Kontakt    *time.Time   `json:"kontakt,omitempty"`
	KontaktWeg string       `json:"kontakt_weg,omitempty"`
	Zertifikat dohZertStand `json:"zertifikat"`
	ZertName   string       `json:"zertifikat_name,omitempty"`
	GueltigBis *time.Time   `json:"gueltig_bis,omitempty"`
	Android    bool         `json:"android"` // das Zertifikat deckt auch die Namen der Android-Geräte ab
}

func (d *DoH) Status() DoHStatus {
	d.mu.Lock()
	port := d.port
	d.mu.Unlock()
	fehler, _ := d.fehler.Load().(string)
	d.zMu.Lock()
	stand := d.zStand
	d.zMu.Unlock()
	s := DoHStatus{Aktiv: d.aktiv.Load(), Port: port, Fehler: fehler, Anfragen: d.anfragen.Load(), Abgewiesen: d.abgewiesen.Load(), Zertifikat: stand}
	d.statMu.Lock()
	if !d.kontakt.IsZero() {
		k := d.kontakt
		s.Kontakt, s.KontaktWeg = &k, d.kontaktWeg
	}
	d.statMu.Unlock()
	if c := d.zert.Load(); c != nil {
		bis := c.Leaf.NotAfter.UTC()
		s.ZertName, s.GueltigBis = d.zertifikatName(), &bis
		s.Android = d.zertifikatFuerAndroid()
	}
	return s
}

// dohSchreiber nimmt die Antwort des Filters entgegen, statt sie über ein Netz zu senden.
type dohSchreiber struct {
	remote net.Addr
	msg    *dns.Msg
	// Für den Verlauf: Der Filter hat entschieden (nicht bei lokalen Namen oder Prüfnamen).
	entschieden, gesperrt, kurz bool
}

// vermerke hält bei Fragen über den Zugang fest, wie der Filter entschieden hat.
func vermerke(w dns.ResponseWriter, gesperrt, kurz bool) {
	if s, ok := w.(*dohSchreiber); ok {
		s.entschieden, s.gesperrt, s.kurz = true, gesperrt, kurz
	}
}

func (w *dohSchreiber) LocalAddr() net.Addr       { return &net.TCPAddr{} }
func (w *dohSchreiber) RemoteAddr() net.Addr      { return w.remote }
func (w *dohSchreiber) WriteMsg(m *dns.Msg) error { w.msg = m; return nil }
func (w *dohSchreiber) Write(b []byte) (int, error) {
	m := new(dns.Msg)
	if err := m.Unpack(b); err != nil {
		return 0, err
	}
	w.msg = m
	return len(b), nil
}
func (w *dohSchreiber) Close() error        { return nil }
func (w *dohSchreiber) TsigStatus() error   { return nil }
func (w *dohSchreiber) TsigTimersOnly(bool) {}
func (w *dohSchreiber) Hijack()             {}
