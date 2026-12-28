package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type FeedQuelle struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	URL    string `json:"url"`
	Format string `json:"format"`
	Lizenz string `json:"lizenz"`
}

var feedQuellen = []FeedQuelle{
	{ID: "hagezi-nsfw", Name: "HaGeZi Adult-Pilot", URL: "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/wildcard/nsfw.txt", Format: "wildcard", Lizenz: "GPL-3.0"},
	{ID: "hagezi-gambling", Name: "HaGeZi Gambling-Pilot (mini)", URL: "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/wildcard/gambling.mini.txt", Format: "wildcard", Lizenz: "GPL-3.0"},
}

type FeedStand struct {
	PaketStand  uint64    `json:"paket_stand,omitempty"`
	QuelleID    string    `json:"quelle_id"`
	Hash        string    `json:"hash"`
	Version     string    `json:"version"`
	Lizenz      string    `json:"lizenz"`
	Abruf       time.Time `json:"abruf"`
	Ziele       []Ziel    `json:"ziele"`
	Quarantaene []string  `json:"quarantaene"`
	Verworfen   int       `json:"verworfen"`
	Automatisch bool      `json:"automatisch"`
}

func findeFeed(id string) (FeedQuelle, bool) {
	for _, q := range feedQuellen {
		if q.ID == id {
			return q, true
		}
	}
	return FeedQuelle{}, false
}

func oeffentlicheIP(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() {
		return false
	}
	for _, p := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001:db8::/32", "64:ff9b::/96"} {
		if netip.MustParsePrefix(p).Contains(a) {
			return false
		}
	}
	return true
}

func feedHTTPClient() *http.Client {
	dial := &net.Dialer{Timeout: 8 * time.Second}
	transport := &http.Transport{
		Proxy: nil, DisableCompression: true, TLSHandshakeTimeout: 8 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			if host != "raw.githubusercontent.com" || port != "443" {
				return nil, errors.New("Feed-Ziel ist nicht freigegeben.")
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, errors.New("Feed-Auflösung fehlgeschlagen.")
			}
			for _, ip := range ips {
				if !oeffentlicheIP(ip.IP) {
					return nil, errors.New("Private Feed-Zieladresse abgewiesen.")
				}
			}
			var last error
			for _, ip := range ips {
				conn, err := dial.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
				if err == nil {
					return conn, nil
				}
				last = err
			}
			return nil, last
		},
	}
	return &http.Client{Transport: transport, Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 || req.URL.Scheme != "https" || req.URL.Host != "raw.githubusercontent.com" || req.URL.User != nil {
				return errors.New("Nicht freigegebenes Redirectziel.")
			}
			return nil
		}}
}

func LadeFeed(ctx context.Context, q FeedQuelle) (FeedStand, error) {
	known, ok := findeFeed(q.ID)
	if !ok || q != known {
		return FeedStand{}, errors.New("Nur konfigurierte Feedquellen sind zulässig.")
	}
	u, _ := url.Parse(q.URL)
	if u.Scheme != "https" {
		return FeedStand{}, errors.New("HTTPS erforderlich.")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, q.URL, nil)
	if err != nil {
		return FeedStand{}, err
	}
	client := feedHTTPClient()
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return FeedStand{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Encoding") != "" {
		return FeedStand{}, errors.New("Feed-Abruf fehlgeschlagen oder unerwartet komprimiert.")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, (24<<20)+1))
	if err != nil || len(b) > 24<<20 {
		return FeedStand{}, errors.New("Feed unvollständig oder zu groß.")
	}
	return ParseFeed(q, b)
}

func ParseFeed(q FeedQuelle, b []byte) (FeedStand, error) {
	h := sha256.Sum256(b)
	out := FeedStand{QuelleID: q.ID, Hash: hex.EncodeToString(h[:]), Lizenz: q.Lizenz, Abruf: time.Now().UTC(),
		Ziele: []Ziel{}, Quarantaene: []string{}}
	if len(b) == 0 || len(b) > 24<<20 || b[len(b)-1] != '\n' {
		return out, errors.New("Leerer, abgeschnittener oder zu großer Feed.")
	}
	s := bufio.NewScanner(strings.NewReader(string(b)))
	s.Buffer(make([]byte, 4096), 8192)
	count, expected := 0, -1
	lizenzOK := false
	seen := map[string]bool{}
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if strings.HasPrefix(line, "# Number of entries: ") {
			expected, _ = strconv.Atoi(strings.TrimPrefix(line, "# Number of entries: "))
		}
		if strings.HasPrefix(line, "# Version: ") {
			out.Version = strings.TrimPrefix(line, "# Version: ")
		}
		if line == "# License: https://github.com/hagezi/dns-blocklists/blob/main/LICENSE" {
			lizenzOK = true
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		count++
		if count > 1000000 {
			return out, errors.New("Feed überschreitet eine Million Einträge.")
		}
		z := Ziel{Typ: "domain", Wert: line}
		var err error
		switch q.Format {
		case "wildcard":
			if !strings.HasPrefix(line, "*.") {
				err = errors.New("erwartetes *.domain-Format fehlt")
			}
		case "hosts":
			fields := strings.Fields(line)
			if len(fields) != 2 || (fields[0] != "0.0.0.0" && fields[0] != "127.0.0.1" && fields[0] != "::") {
				err = errors.New("nicht unterstützte Hosts-Zeile")
			} else {
				z.Wert = fields[1]
			}
		default:
			return out, errors.New("Nicht unterstütztes Feedformat.")
		}
		if err == nil {
			z, err = NormalisiereZiel(z)
		}
		for _, geschuetzt := range []string{"amazonaws.com", "cloudfront.net", "google.com", "microsoft.com", "paypal.com", "profamilia.de", "liebesleben.de", "kinderschutz-zentren.org"} {
			if z.Wert == geschuetzt {
				err = errors.New("gemeinsame Infrastruktur oder geschütztes Hilfsangebot")
			}
		}
		if err != nil {
			out.Verworfen++
			if len(out.Quarantaene) < 100 {
				out.Quarantaene = append(out.Quarantaene, fmt.Sprintf("Zeile %d: %s", count, err))
			}
			continue
		}
		key := z.Wert + strconv.FormatBool(z.Subdomains)
		if !seen[key] {
			out.Ziele = append(out.Ziele, z)
			seen[key] = true
		}
	}
	if err := s.Err(); err != nil {
		return out, err
	}
	if expected != count || out.Version == "" || !lizenzOK || q.Lizenz != "GPL-3.0" || len(out.Ziele) == 0 {
		return out, errors.New("Feed-Metadaten, Lizenz, Eintragszahl oder Inhalt ungültig; letzter gültiger Stand bleibt aktiv.")
	}
	return out, nil
}

// zielKennung unterscheidet Gruppenziele nach Art, Wert und Subdomains.
func zielKennung(z Ziel) string {
	return z.Typ + "|" + z.Wert + "|" + strconv.FormatBool(z.Subdomains)
}

// erhalteZiele adds new targets but holds removals until master-authorized.
func erhalteZiele(alt, neu []Ziel) ([]Ziel, int) {
	out := append([]Ziel(nil), neu...)
	set := map[string]bool{}
	for _, z := range neu {
		set[zielKennung(z)] = true
	}
	gehalten := 0
	for _, z := range alt {
		if !set[zielKennung(z)] {
			out = append(out, z)
			gehalten++
		}
	}
	return out, gehalten
}

func (s *Speicher) FeedUebernehmen(stand uint64, f FeedStand, freigeben, master bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if stand != s.z.Stand {
		return ErrKonflikt
	}
	if _, ok := findeFeed(f.QuelleID); !ok || len(f.Ziele) == 0 || f.Hash == "" {
		return errors.New("Ungültiger Feedstand.")
	}
	if freigeben && !master {
		return ErrMaster
	}
	alt := s.z
	neu := s.z
	neu.Feeds = append([]FeedStand(nil), alt.Feeds...)
	neu.Eintraege = append([]Eintrag(nil), alt.Eintraege...)
	index := -1
	for i, old := range neu.Feeds {
		if old.QuelleID == f.QuelleID {
			if f.PaketStand == 0 {
				f.PaketStand = old.PaketStand
			}
			index = i
		}
	}
	if index < 0 {
		neu.Feeds = append(neu.Feeds, f)
	} else {
		neu.Feeds[index] = f
	}
	for i, e := range neu.Eintraege {
		if e.Art != "gruppe" {
			continue
		}
		p, err := loeseGruppe(neu, e.Wert)
		if err != nil {
			return err
		}
		e.Ziele = p.Ziele
		if e.Schutz == "key" && !freigeben {
			e.Ziele, e.Festgehalten = erhalteZiele(alt.Eintraege[i].Ziele, p.Ziele)
		} else if e.Schutz == "key" {
			var fremde []Ziel
			for _, z := range alt.Eintraege[i].Ziele {
				betroffen := false
				for _, ref := range z.Pfad {
					betroffen = betroffen || ref == "feed:"+f.QuelleID
				}
				if !betroffen {
					fremde = append(fremde, z)
				}
			}
			e.Ziele, e.Festgehalten = erhalteZiele(fremde, p.Ziele)
		} else {
			e.Festgehalten = 0
		}
		neu.Eintraege[i] = e
	}
	neu.Stand++
	s.z = neu
	if err := s.sichern(); err != nil {
		s.z = alt
		return err
	}
	s.neuAufbauen()
	return nil
}

func (s *Speicher) FeedPflege(ctx context.Context) {
	for {
		jitter, _ := rand.Int(rand.Reader, big.NewInt(int64(time.Hour)))
		delay := 24 * time.Hour
		if jitter != nil {
			delay += time.Duration(jitter.Int64())
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		s.mu.Lock()
		feeds := append([]FeedStand(nil), s.z.Feeds...)
		s.mu.Unlock()
		for _, old := range feeds {
			if !old.Automatisch {
				continue
			}
			q, ok := findeFeed(old.QuelleID)
			if !ok {
				continue
			}
			stand := s.Stand()
			neu, err := LadeFeed(ctx, q)
			if err != nil {
				log.Printf("Feed %s: Aktualisierung fehlgeschlagen; gültiger Stand bleibt aktiv.", q.ID)
				continue
			}
			if neu.Hash == old.Hash {
				continue
			}
			_, entfernt := erhalteZiele(old.Ziele, neu.Ziele)
			_, hinzu := erhalteZiele(neu.Ziele, old.Ziele)
			if neu.Verworfen != 0 || len(old.Ziele) == 0 || entfernt*100 > len(old.Ziele)*5 || hinzu*100 > len(old.Ziele)*20 {
				log.Printf("Feed %s: Diff benötigt manuelle Prüfung (+%d/-%d, Quarantäne %d).", q.ID, hinzu, entfernt, neu.Verworfen)
				continue
			}
			neu.Automatisch = true
			if err := s.FeedUebernehmen(stand, neu, false, false); err != nil {
				log.Printf("Feed %s: Standkonflikt oder Speicherfehler; alter Stand bleibt aktiv.", q.ID)
			}
		}
	}
}
