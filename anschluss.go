package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Anschluss: der öffentliche Name des Heimanschlusses bei DuckDNS. Unter ihm erreichen iPhone
// und iPad den Zugang ohne App; Riegel hält ihn auf der aktuellen Adresse des Anschlusses.

const duckdnsEndung = ".duckdns.org"

// AnschlussEinstellung liegt aus Kompatibilität unter dem JSON-Schlüssel "unterwegs". Felder
// des entfallenen WireGuard-Tunnels werden beim Laden übergangen und nicht mehr geschrieben.
type AnschlussEinstellung struct {
	Endpunkt     string `json:"endpunkt,omitempty"` // öffentlicher Name, z. B. meinname.duckdns.org
	DuckDNSToken string `json:"duckdns_token,omitempty"`
}

var reHostname = regexp.MustCompile(`^(?i)[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
var reDuckToken = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func pruefeEndpunkt(s string) (string, error) {
	s = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
	if s == "" {
		return "", errors.New("Bitte den Namen deines Heimanschlusses angeben, z. B. meinname.duckdns.org.")
	}
	if len(s) > 253 || !reHostname.MatchString(s) || duckdnsName(s) == "" {
		return "", errors.New("Bitte einen DuckDNS-Namen wie meinname.duckdns.org angeben.")
	}
	return s, nil
}

// duckdnsName liefert den DuckDNS-Namen ohne Endung, wenn der Endpunkt eine DuckDNS-Adresse ist.
func duckdnsName(endpunkt string) string {
	if !strings.HasSuffix(endpunkt, duckdnsEndung) {
		return ""
	}
	name := strings.TrimSuffix(endpunkt, duckdnsEndung)
	if name == "" || strings.Contains(name, ".") {
		return ""
	}
	return name
}

// --- Speicher ---

func (s *Speicher) Anschluss() AnschlussEinstellung {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.z.Anschluss == nil {
		return AnschlussEinstellung{}
	}
	return *s.z.Anschluss
}

// AendereAnschluss ändert die Einstellung atomar; schlägt fn fehl, bleibt alles unverändert.
func (s *Speicher) AendereAnschluss(fn func(*AnschlussEinstellung) error) (AnschlussEinstellung, error) {
	a := s.Anschluss()
	if err := fn(&a); err != nil {
		return AnschlussEinstellung{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	alt := s.z.Anschluss
	neu := a
	s.z.Anschluss = &neu
	if err := s.sichern(); err != nil {
		s.z.Anschluss = alt
		return AnschlussEinstellung{}, err
	}
	return a, nil
}

// --- DuckDNS ---

var duckdnsURL = "https://www.duckdns.org/update"

type duckdnsStand struct {
	Zeit     time.Time `json:"zeit"`
	Ergebnis string    `json:"ergebnis"`
	// FehlerSeit: erster Fehlschlag seit dem letzten Erfolg (null, solange es klappt).
	FehlerSeit time.Time `json:"fehler_seit,omitzero"`
}

// duckdnsAktualisieren meldet die öffentliche IPv4 dieses Anschlusses an DuckDNS. Die Adresse
// erkennt DuckDNS selbst; IPv4 erzwingen wir, weil die Portfreigabe im Router für IPv4 gilt.
func duckdnsAktualisieren(ctx context.Context, dienst, name, token string) error {
	return duckdnsAufruf(ctx, dienst, url.Values{"domains": {name}, "token": {token}, "ip": {""}})
}

// duckdnsTXT setzt den TXT-Eintrag des Namens, mit dem Let's Encrypt den Besitz prüft;
// ein leerer Wert löscht ihn wieder.
func duckdnsTXT(ctx context.Context, dienst, name, token, wert string) error {
	q := url.Values{"domains": {name}, "token": {token}, "txt": {wert}}
	if wert == "" {
		q.Set("txt", "geloescht")
		q.Set("clear", "true")
	}
	return duckdnsAufruf(ctx, dienst, q)
}

func duckdnsAufruf(ctx context.Context, dienst string, q url.Values) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dienst+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	client := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, _, adresse string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp4", adresse)
		},
	}}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("DuckDNS nicht erreichbar")
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 64))
	if res.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "OK" {
		return errors.New("DuckDNS lehnt die Aktualisierung ab (Name oder Token prüfen)")
	}
	return nil
}

// Anschluss hält den DuckDNS-Namen aktuell, solange der Zugang für iPhone und iPad an ist.
type Anschluss struct {
	sp      *Speicher
	duckURL string // beim Start aus duckdnsURL übernommen

	mu      sync.Mutex
	duck    duckdnsStand
	anstoss chan struct{}
}

func NeuerAnschluss(ctx context.Context, sp *Speicher) *Anschluss {
	a := &Anschluss{sp: sp, duckURL: duckdnsURL, anstoss: make(chan struct{}, 1)}
	go a.duckdnsPflege(ctx)
	return a
}

// Anwenden meldet den Namen sofort neu, etwa nach einer Änderung von Name oder Token.
func (a *Anschluss) Anwenden() {
	select {
	case a.anstoss <- struct{}{}:
	default:
	}
}

func (a *Anschluss) DuckDNS() duckdnsStand {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.duck
}

func (a *Anschluss) duckdnsPflege(ctx context.Context) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		e := a.sp.Anschluss()
		if name := duckdnsName(e.Endpunkt); a.sp.DoH().Aktiv && name != "" && e.DuckDNSToken != "" {
			c, cancel := context.WithTimeout(ctx, 30*time.Second)
			err := duckdnsAktualisieren(c, a.duckURL, name, e.DuckDNSToken)
			cancel()
			stand := duckdnsStand{Zeit: time.Now().UTC(), Ergebnis: "aktuell"}
			a.mu.Lock()
			if err != nil {
				stand.Ergebnis = err.Error()
				stand.FehlerSeit = a.duck.FehlerSeit
				if stand.FehlerSeit.IsZero() {
					stand.FehlerSeit = stand.Zeit
				}
			}
			a.duck = stand
			a.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-a.anstoss:
		}
	}
}
