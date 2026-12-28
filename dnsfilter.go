package main

import (
	"context"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
)

// DNSFilter beantwortet Anfragen für gesperrte Domains mit 0.0.0.0 bzw. :: und
// leitet alle anderen an die Upstream-Server weiter. Lokale Namen (fritz.box …)
// gehen an den Router, damit dessen Oberfläche weiter erreichbar bleibt.
type DNSFilter struct {
	speicher     *Speicher
	upstreams    atomic.Pointer[[]string]
	router       atomic.Value  // string: IP des Routers oder ""
	routerPort   string        // 53; nur in Tests anders
	wiederholung time.Duration // Abstand der Startversuche bei belegtem Port; nur in Tests kürzer
	udp, tcp     *dns.Client

	anfragen         atomic.Uint64
	gesperrt         atomic.Uint64
	fehler           atomic.Value // string: warum der Filter nicht läuft
	aktiv            atomic.Bool
	dnsAus           atomic.Bool
	pruefZiele       atomic.Pointer[dnsPruefZiele]
	gesundheitsToken string
	pruefAdresse     atomic.Value // string: IP, unter der die Weboberfläche erreichbar ist
	pauseBis         atomic.Value // time.Time: bis dahin ruhen die Sperren
	unterwegsMu      sync.Mutex
	unterwegs        map[string]bool // lokale Anfragen, die gerade beim Router liegen (Schleifenschutz)
}

const sperrTTL = 10 // Sekunden – kurz, damit Entsperren schnell wirkt

// erlaubtTTL begrenzt, wie lange Geräte eine erlaubte Antwort zwischenspeichern dürfen. Eine neue
// Sperre, etwa aus dem Verlauf, wirkt damit nach spätestens einer Minute auch auf Geräten, die den
// Namen kurz vorher noch aufgelöst haben. Bestehende Verbindungen bleiben davon unberührt.
const erlaubtTTL = 60 * time.Second

// pruefName beantwortet nur Riegel. Lädt ein Gerät darüber ein Bild, fragt es nachweislich
// bei Riegel an – das funktioniert auch hinter Docker und bei IPv6.
const pruefName = "sainfra-pruefung.home.arpa"

func NeuerDNSFilter(sp *Speicher, upstreams []string) *DNSFilter {
	f := &DNSFilter{
		speicher:         sp,
		gesundheitsToken: neueID(),
		udp:              &dns.Client{Net: "udp", Timeout: 2 * time.Second},
		tcp:              &dns.Client{Net: "tcp", Timeout: 3 * time.Second},
		routerPort:       "53",
		wiederholung:     time.Minute,
		unterwegs:        map[string]bool{},
	}
	f.SetzeUpstreams(upstreams)
	f.fehler.Store("")
	f.pruefAdresse.Store("")
	f.router.Store("")
	f.pauseBis.Store(time.Time{})
	return f
}

// SetzePause lässt die Sperren bis zum genannten Zeitpunkt ruhen (Nullwert: keine Pause).
func (f *DNSFilter) SetzePause(bis time.Time) { f.pauseBis.Store(bis) }

// Pausiert liefert, ob die Sperren gerade ruhen, und bis wann.
func (f *DNSFilter) Pausiert() (bool, time.Time) {
	bis, _ := f.pauseBis.Load().(time.Time)
	return time.Now().Before(bis), bis
}

func (f *DNSFilter) SetzeUpstreams(u []string) {
	kopie := append([]string(nil), u...)
	f.upstreams.Store(&kopie)
}

func (f *DNSFilter) Upstreams() []string { return *f.upstreams.Load() }

// SetzeRouter legt fest, wohin lokale Namen wie fritz.box weitergeleitet werden.
func (f *DNSFilter) SetzeRouter(ip string) {
	if p := net.ParseIP(ip); p != nil {
		f.router.Store(p.String())
	} else {
		f.router.Store("")
	}
}

func (f *DNSFilter) Router() string { r, _ := f.router.Load().(string); return r }

// SetzePruefAdresse merkt sich die IP der Weboberfläche (aus --adresse oder dem Aufruf im Browser).
func (f *DNSFilter) SetzePruefAdresse(ip string) {
	if p := net.ParseIP(ip); p != nil && !p.IsLoopback() && !p.IsUnspecified() {
		f.pruefAdresse.Store(p.String())
	}
}

// Gesperrt: Der Umgehungsschutz gilt immer – auch in der Pause.
func (f *DNSFilter) Gesperrt(name string) bool {
	g, _, _ := f.pruefe(name)
	return g
}

// pruefe meldet, ob name gesperrt ist, ob eine Erlaubnis, Ausnahme oder kurze Öffnung
// gegriffen hat und bis wann eine kurze Öffnung gilt. „Immer erlauben“ und „Kurz erlauben“
// heben den Umgehungsschutz nicht auf.
func (f *DNSFilter) pruefe(name string) (gesperrt, ausgenommen bool, kurzBis time.Time) {
	if umgehungsschutz.Enthaelt(name) {
		return true, false, time.Time{}
	}
	p, _ := f.Pausiert()
	d := f.speicher.policy.Load().entscheide(name, p, time.Now(), true)
	return d.Gesperrt, d.ausgenommen, d.kurzBis
}

// kappeTTL begrenzt die Gültigkeit einer Antwort auf bis, etwa das Ende einer kurzen Öffnung,
// damit Geräte den Namen danach nicht aus ihrem Zwischenspeicher weiter auflösen.
func kappeTTL(m *dns.Msg, bis time.Time) {
	rest := uint32(1)
	if s := (time.Until(bis) + time.Second - 1) / time.Second; s > 1 { // aufgerundet
		rest = uint32(s)
	}
	for _, teil := range [][]dns.RR{m.Answer, m.Ns, m.Extra} {
		for _, rr := range teil {
			if _, opt := rr.(*dns.OPT); !opt && rr.Header().Ttl > rest {
				rr.Header().Ttl = rest
			}
		}
	}
}

// istLokal erkennt Namen, die nur der Router kennt, und private Rückwärtsauflösungen.
func istLokal(name string) bool {
	for _, zone := range []string{"fritz.box", "lan", "home.arpa", "speedport.ip", "localdomain", "local",
		"10.in-addr.arpa", "168.192.in-addr.arpa", "d.f.ip6.arpa", "8.e.f.ip6.arpa", "9.e.f.ip6.arpa", "a.e.f.ip6.arpa", "b.e.f.ip6.arpa"} {
		if name == zone || strings.HasSuffix(name, "."+zone) {
			return true
		}
	}
	// 172.16.0.0/12
	if strings.HasSuffix(name, ".172.in-addr.arpa") {
		teile := strings.Split(strings.TrimSuffix(name, ".172.in-addr.arpa"), ".")
		if n, err := strconv.Atoi(teile[len(teile)-1]); err == nil && n >= 16 && n <= 31 {
			return true
		}
	}
	return false
}

func (f *DNSFilter) ServeDNS(w dns.ResponseWriter, r *dns.Msg) { f.bediene(w, r, false) }

// fuerDraussen liefert eine Kopie der Frage mit eigener, zufälliger Kennung. Die Kennung des
// Geräts geht nie nach draußen: Über DNS über HTTPS ist sie nach RFC 8484 meist 0, und eine
// vorhersagbare Kennung macht es leichter, dem Filter eine gefälschte Antwort unterzuschieben.
// Die Antwort an das Gerät trägt wieder dessen Kennung.
func fuerDraussen(r *dns.Msg) *dns.Msg {
	frage := r.Copy()
	frage.Id = dns.Id()
	return frage
}

// bediene beantwortet eine Anfrage. fremd gilt für andere Geräte (Heimnetz-Anschluss und
// Zugang für deine Geräte): Sie bekommen für gesperrte Namen eine Loopback-Adresse statt 0.0.0.0. iOS 27 löst
// Namen mit 0.0.0.0, :: oder NXDOMAIN sonst über Mobilfunk bei fremden DNS-Servern erneut auf
// und lädt die Seite trotzdem; 127.0.0.1 nimmt es als gültige Antwort hin.
func (f *DNSFilter) bediene(w dns.ResponseWriter, r *dns.Msg, fremd bool) {
	// Healthchecks zählen nicht als Nutzung.
	if r.Opcode == dns.OpcodeQuery && len(r.Question) == 1 &&
		strings.EqualFold(strings.TrimSuffix(r.Question[0].Name, "."), gesundheitsName) {
		_ = w.WriteMsg(f.gesundheitsAntwort(r))
		return
	}
	f.anfragen.Add(1)
	ip := clientIP(w.RemoteAddr())

	if len(r.Question) != 1 || r.Opcode != dns.OpcodeQuery {
		m := new(dns.Msg)
		m.SetRcode(r, dns.RcodeNotImplemented)
		_ = w.WriteMsg(m)
		return
	}
	q := r.Question[0]
	name := strings.ToLower(strings.TrimSuffix(q.Name, "."))
	if name == pruefName {
		_ = w.WriteMsg(f.pruefAntwort(r))
		return
	}

	client := f.udp
	if _, ist := w.RemoteAddr().(*net.TCPAddr); ist {
		client = f.tcp
	}

	if istLokal(name) {
		// Lokale Namen nie nach draußen geben: an den Router oder „gibt es nicht“.
		// Schickt der Router die Frage zurück (Speedport & Co. mit Riegel als Upstream),
		// liegt sie schon „unterwegs“ – dann sofort „gibt es nicht“, statt endlos zu kreisen.
		// Geräte, die über das Internet fragen, erfahren nichts über Namen im Heimnetz.
		_, ueberZugang := w.(*dohSchreiber)
		if router := f.Router(); router != "" && !(ueberZugang && wegVon(ip) != "heimnetz") && f.belegeUnterwegs(name, q.Qtype) {
			antwort, _, err := client.Exchange(fuerDraussen(r), net.JoinHostPort(router, f.routerPort))
			f.gibUnterwegsFrei(name, q.Qtype)
			if err == nil && antwort != nil {
				antwort.Id = r.Id
				_ = w.WriteMsg(antwort)
				return
			}
		}
		m := new(dns.Msg)
		m.SetRcode(r, dns.RcodeNameError)
		m.RecursionAvailable = true
		_ = w.WriteMsg(m)
		return
	}

	if umgehungsschutz.Enthaelt(name) {
		// Apple (iCloud Privat-Relay) und Mozilla (automatisches DoH) erwarten für ihre
		// Signalnamen eine negative Antwort; mit 0.0.0.0 schalten Geräte erst nach Wartezeit um.
		// DoH-Anbieter bekommen bei anderen Geräten die Loopback-Sperre (siehe bediene).
		f.gesperrt.Add(1)
		vermerke(w, true, false)
		if fremd && !signalNamen.Enthaelt(name) {
			_ = w.WriteMsg(sperrAntwortFuer(r, true))
			return
		}
		m := new(dns.Msg)
		m.SetRcode(r, dns.RcodeNameError)
		m.RecursionAvailable = true
		_ = w.WriteMsg(m)
		return
	}

	gesperrt, ausgenommen, kurzBis := f.pruefe(name)
	if gesperrt {
		f.gesperrt.Add(1)
		vermerke(w, true, false)
		_ = w.WriteMsg(sperrAntwortFuer(r, fremd))
		return
	}

	if antwort := f.funktionsAntwort(r, client); antwort != nil {
		vermerke(w, false, false)
		_ = w.WriteMsg(antwort)
		return
	}
	// Nach draußen immer mit Rekursion: Fragen ohne sie könnten sonst den Zwischenspeicher eines
	// DNS-Servers im Heimnetz auslesen, also was andere Geräte zuletzt aufgerufen haben.
	nachDraussen := fuerDraussen(r)
	nachDraussen.RecursionDesired = true
	for _, up := range f.Upstreams() {
		antwort, _, err := client.Exchange(nachDraussen, up)
		if err != nil || antwort == nil {
			continue
		}
		// CNAME-Prüfung: Zeigt ein erlaubter Name auf einen gesperrten (z. B. eine eigene
		// Adresse, die auf das CDN einer gesperrten App verweist), wird er ebenfalls gesperrt.
		// Ausdrücklich erlaubte Namen („Immer erlauben“ oder Ausnahme einer Sperre) bleiben
		// erlaubt, auch wenn ihre Weiterleitung auf eine gesperrte Domain zeigt.
		if f.cnameGesperrt(antwort) != "" && !ausgenommen {
			f.gesperrt.Add(1)
			vermerke(w, true, false)
			_ = w.WriteMsg(sperrAntwortFuer(r, fremd))
			return
		}
		vermerke(w, false, !kurzBis.IsZero())
		antwort.Id = r.Id
		antwort.RecursionDesired = r.RecursionDesired
		bis := time.Now().Add(erlaubtTTL)
		if !kurzBis.IsZero() && kurzBis.Before(bis) {
			bis = kurzBis
		}
		kappeTTL(antwort, bis)
		_ = w.WriteMsg(antwort)
		return
	}
	m := new(dns.Msg)
	m.SetRcode(r, dns.RcodeServerFailure)
	_ = w.WriteMsg(m)
}

// belegeUnterwegs liefert false, wenn dieselbe lokale Frage schon beim Router liegt.
func (f *DNSFilter) belegeUnterwegs(name string, typ uint16) bool {
	k := name + "|" + strconv.Itoa(int(typ))
	f.unterwegsMu.Lock()
	defer f.unterwegsMu.Unlock()
	if f.unterwegs[k] {
		return false
	}
	f.unterwegs[k] = true
	return true
}

func (f *DNSFilter) gibUnterwegsFrei(name string, typ uint16) {
	f.unterwegsMu.Lock()
	delete(f.unterwegs, name+"|"+strconv.Itoa(int(typ)))
	f.unterwegsMu.Unlock()
}

func (f *DNSFilter) cnameGesperrt(m *dns.Msg) string {
	for _, rr := range m.Answer {
		ziel := ""
		switch c := rr.(type) {
		case *dns.CNAME:
			ziel = c.Target
		case *dns.HTTPS:
			ziel = c.Target
		case *dns.SVCB:
			ziel = c.Target
		}
		if ziel != "" && ziel != "." && f.Gesperrt(ziel) {
			return strings.TrimSuffix(strings.ToLower(ziel), ".")
		}
	}
	return ""
}

func (f *DNSFilter) pruefAntwort(r *dns.Msg) *dns.Msg {
	m := new(dns.Msg)
	m.SetReply(r)
	m.Authoritative = true
	q := r.Question[0]
	adr, _ := f.pruefAdresse.Load().(string)
	ip := net.ParseIP(adr)
	if ip == nil {
		ip = net.IPv4(127, 0, 0, 1) // noch unbekannt: zumindest der eigene Rechner klappt
	}
	hdr := dns.RR_Header{Name: q.Name, Class: dns.ClassINET, Ttl: 0}
	switch {
	case q.Qtype == dns.TypeA && ip.To4() != nil:
		hdr.Rrtype = dns.TypeA
		m.Answer = []dns.RR{&dns.A{Hdr: hdr, A: ip.To4()}}
	case q.Qtype == dns.TypeAAAA && ip.To4() == nil:
		hdr.Rrtype = dns.TypeAAAA
		m.Answer = []dns.RR{&dns.AAAA{Hdr: hdr, AAAA: ip}}
	}
	return m
}

func clientIP(addr net.Addr) net.IP {
	switch a := addr.(type) {
	case *net.UDPAddr:
		return a.IP
	case *net.TCPAddr:
		return a.IP
	}
	return nil
}

func sperrAntwort(r *dns.Msg) *dns.Msg { return sperrAntwortFuer(r, false) }

// sperrAntwortFuer liefert 0.0.0.0/:: für diesen Rechner und 127.0.0.1/::1 für andere Geräte.
// Diesem Rechner keine Loopback-Adresse: Hier lauschen womöglich eigene Dienste auf 80/443.
func sperrAntwortFuer(r *dns.Msg, fremd bool) *dns.Msg {
	m := new(dns.Msg)
	m.SetReply(r)
	m.RecursionAvailable = true
	q := r.Question[0]
	hdr := dns.RR_Header{Name: q.Name, Class: dns.ClassINET, Ttl: sperrTTL}
	v4, v6 := net.IPv4zero, net.IPv6unspecified
	if fremd {
		v4, v6 = net.IPv4(127, 0, 0, 1), net.IPv6loopback
	}
	switch q.Qtype {
	case dns.TypeA:
		hdr.Rrtype = dns.TypeA
		m.Answer = []dns.RR{&dns.A{Hdr: hdr, A: v4.To4()}}
	case dns.TypeAAAA:
		hdr.Rrtype = dns.TypeAAAA
		m.Answer = []dns.RR{&dns.AAAA{Hdr: hdr, AAAA: v6}}
	}
	// Alle anderen Typen (HTTPS, SVCB, MX …): leere Antwort.
	return m
}

func normIP(ip net.IP) string {
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.String()
}

// Starte lauscht auf UDP und TCP. Schlägt das fehl (z. B. Port 53 belegt), läuft
// der Rest von Riegel weiter, die Oberfläche zeigt den Grund an und
// der Filter versucht es jede Minute erneut – etwa wenn ein anderer DNS-Server den Port freigibt.
func (f *DNSFilter) Starte(ctx context.Context, adresse string) {
	if adresse == "" || adresse == "aus" {
		f.dnsAus.Store(true)
		f.fehler.Store("DNS-Filter ist ausgeschaltet (--dns aus).")
		return
	}
	if f.versuche(ctx, adresse, true) {
		return
	}
	go func() {
		t := time.NewTicker(f.wiederholung)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if f.versuche(ctx, adresse, false) {
					return
				}
			}
		}
	}()
}

// versuche öffnet UDP und TCP; protokollieren steuert, ob ein Fehlschlag ins Log geht
// (beim ersten Versuch ja, bei den stillen Wiederholungen nicht).
func (f *DNSFilter) versuche(ctx context.Context, adresse string, protokollieren bool) bool {
	var ausgefallen atomic.Bool
	starte := func(netz string) (*dns.Server, error) {
		srv := &dns.Server{Addr: adresse, Net: netz, Handler: f}
		bereit := make(chan struct{})
		srv.NotifyStartedFunc = func() { close(bereit) }
		fehler := make(chan error, 1)
		go func() { fehler <- srv.ListenAndServe() }()
		select {
		case <-bereit:
		case err := <-fehler:
			return nil, err
		}
		// Läuft. Spätere Fehler protokollieren und den Status korrigieren.
		go func() {
			if err := <-fehler; ctx.Err() == nil {
				ausgefallen.Store(true)
				log.Printf("DNS-Filter (%s) beendet: %v", netz, err)
				f.aktiv.Store(false)
				f.fehler.Store("DNS-Filter ist ausgefallen.")
			}
		}()
		return srv, nil
	}
	u, err := starte("udp")
	if err != nil {
		f.fehler.Store(dnsFehlerText(adresse, err))
		if protokollieren {
			log.Printf("DNS-Filter konnte nicht starten: %v (neuer Versuch jede Minute)", err)
		}
		return false
	}
	t, err := starte("tcp")
	if err != nil {
		_ = u.Shutdown()
		f.fehler.Store("DNS über TCP ist nicht verfügbar: " + dnsFehlerText(adresse, err))
		if protokollieren {
			log.Printf("DNS-Filter konnte TCP nicht starten: %v (neuer Versuch jede Minute)", err)
		}
		return false
	}
	f.pruefZiele.Store(&dnsPruefZiele{
		UDP: lokalePruefAdresse(u.PacketConn.LocalAddr().String()),
		TCP: lokalePruefAdresse(t.Listener.Addr().String()),
	})
	f.fehler.Store("")
	f.aktiv.Store(true)
	if ausgefallen.Load() {
		f.aktiv.Store(false)
	}
	log.Printf("DNS-Filter lauscht auf %s (Upstream: %s)", adresse, strings.Join(f.Upstreams(), ", "))
	go func() {
		<-ctx.Done()
		f.aktiv.Store(false)
		_ = u.Shutdown()
		if t != nil {
			_ = t.Shutdown()
		}
	}()
	return true
}

func dnsFehlerText(adresse string, err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "address already in use") || strings.Contains(s, "Only one usage"):
		return "Port 53 ist belegt (" + adresse + "). Unter Linux meist systemd-resolved – siehe Anleitung."
	case strings.Contains(s, "permission denied") || strings.Contains(s, "access permissions"):
		return "Keine Berechtigung für Port 53. Riegel als Administrator/root bzw. als Dienst starten."
	}
	return "DNS-Filter konnte nicht starten: " + s
}
