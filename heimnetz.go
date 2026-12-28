package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
)

// HeimnetzEinstellung: Der DNS-Filter dieses Rechners steht zusätzlich anderen Geräten im
// Heimnetz zur Verfügung – direkt als DNS-Server (Port 53) oder als Upstream eines bereits
// vorhandenen Heimnetz-DNS (z. B. CoreDNS oder Pi-hole) auf einem anderen Port. Verwaltet
// wird weiterhin nur auf diesem Rechner.
type HeimnetzEinstellung struct {
	Adresse string `json:"adresse"`          // IP:Port, an dem der Filter im Heimnetz lauscht
	Router  string `json:"router,omitempty"` // Router für lokale Namen wie speedport.ip oder fritz.box
}

// Heimnetz betreibt den zusätzlichen Listener. Er nutzt dieselben Regeln wie der lokale Filter.
type Heimnetz struct {
	f            *DNSFilter
	ctx          context.Context
	wiederholung time.Duration // Abstand der Startversuche bei belegtem Port; nur in Tests kürzer

	mu      sync.Mutex
	adresse string
	stop    context.CancelFunc

	aktiv    atomic.Bool
	fehler   atomic.Value // string
	anfragen atomic.Uint64
}

func NeuesHeimnetz(ctx context.Context, f *DNSFilter) *Heimnetz {
	h := &Heimnetz{f: f, ctx: ctx, wiederholung: 30 * time.Second}
	h.fehler.Store("")
	return h
}

// ServeDNS zählt Heimnetz-Anfragen und beantwortet sie mit denselben Regeln wie lokal.
func (h *Heimnetz) ServeDNS(w dns.ResponseWriter, r *dns.Msg) {
	h.anfragen.Add(1)
	h.f.bediene(w, r, true)
}

// HeimnetzStatus beschreibt den Listener für Oberfläche und Tests.
type HeimnetzStatus struct {
	Adresse  string `json:"adresse"`
	Aktiv    bool   `json:"aktiv"`
	Fehler   string `json:"fehler,omitempty"`
	Anfragen uint64 `json:"anfragen"`
}

func (h *Heimnetz) Status() HeimnetzStatus {
	h.mu.Lock()
	adresse := h.adresse
	h.mu.Unlock()
	fehler, _ := h.fehler.Load().(string)
	return HeimnetzStatus{Adresse: adresse, Aktiv: h.aktiv.Load(), Fehler: fehler, Anfragen: h.anfragen.Load()}
}

// Setze schaltet den Listener auf eine neue Adresse um; "" schaltet ihn aus.
func (h *Heimnetz) Setze(adresse string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if adresse == h.adresse && (adresse == "" || h.stop != nil) {
		return
	}
	if h.stop != nil {
		h.stop()
		h.stop = nil
	}
	h.adresse = adresse
	h.aktiv.Store(false)
	h.fehler.Store("")
	if adresse == "" {
		return
	}
	ctx, stop := context.WithCancel(h.ctx)
	h.stop = stop
	go h.betreibe(ctx, adresse)
}

// betreibe hält UDP und TCP offen. Ist der Port belegt oder fällt ein Server aus, versucht
// es der Listener in Abständen erneut, bis die Einstellung wechselt.
func (h *Heimnetz) betreibe(ctx context.Context, adresse string) {
	gemeldet := ""
	for {
		u, uFehler, err := starteDNSServer(adresse, "udp", h)
		var t *dns.Server
		var tFehler <-chan error
		if err == nil {
			t, tFehler, err = starteDNSServer(adresse, "tcp", h)
			if err != nil {
				_ = u.Shutdown()
			}
		}
		if err == nil {
			h.fehler.Store("")
			h.aktiv.Store(true)
			log.Printf("Heimnetz: DNS-Filter lauscht auf %s", adresse)
			gemeldet = ""
			select {
			case <-ctx.Done():
			case err = <-uFehler:
			case err = <-tFehler:
			}
			h.aktiv.Store(false)
			_ = u.Shutdown()
			_ = t.Shutdown()
			if ctx.Err() != nil {
				return
			}
			log.Printf("Heimnetz: Listener auf %s ausgefallen: %v", adresse, err)
		}
		text := heimnetzFehlerText(adresse, err)
		h.fehler.Store(text)
		if text != gemeldet {
			log.Printf("Heimnetz: %s kann nicht geöffnet werden: %v (neuer Versuch alle %s)", adresse, err, h.wiederholung)
			gemeldet = text
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(h.wiederholung):
		}
	}
}

func heimnetzFehlerText(adresse string, err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "address already in use") || strings.Contains(s, "Only one usage"):
		return adresse + " ist schon belegt, etwa von einem DNS-Container. Einen anderen Port wählen und den vorhandenen DNS-Server dorthin weiterleiten lassen."
	case strings.Contains(s, "permission denied") || strings.Contains(s, "access permissions"):
		return "Kein Zugriff auf " + adresse + ": Ein anderes Programm hält diesen Port für alle Adressen. Einen anderen Port wählen."
	case strings.Contains(s, "assign requested address") || strings.Contains(s, "not valid in its context"):
		return "Die Adresse von " + adresse + " ist auf diesem Rechner gerade nicht vorhanden (Netzwerk getrennt?). Neuer Versuch läuft."
	}
	return "Heimnetz-Anschluss konnte nicht starten: " + s
}

// starteDNSServer startet einen DNS-Server und meldet, sobald er lauscht. Spätere Fehler
// (Server beendet) kommen über den zurückgegebenen Kanal.
func starteDNSServer(adresse, netz string, handler dns.Handler) (*dns.Server, <-chan error, error) {
	srv := &dns.Server{Addr: adresse, Net: netz, Handler: handler}
	bereit := make(chan struct{})
	srv.NotifyStartedFunc = func() { close(bereit) }
	fehler := make(chan error, 1)
	go func() {
		err := srv.ListenAndServe()
		if err == nil {
			err = errors.New("Server beendet")
		}
		fehler <- err
	}()
	select {
	case <-bereit:
		return srv, fehler, nil
	case err := <-fehler:
		return nil, nil, err
	}
}

// heimnetzAdressen liefert die privaten IPv4-Adressen dieses Rechners, sortiert.
func heimnetzAdressen() []string {
	var out []string
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() {
				continue
			}
			out = append(out, n.IP.To4().String())
		}
	}
	sort.Strings(out)
	return out
}

// bevorzugteHeimnetzAdresse ist die Adresse, über die dieser Rechner ins Internet geht –
// in aller Regel die im Heimnetz. Es wird dafür nichts gesendet.
func bevorzugteHeimnetzAdresse(adressen []string) string {
	if c, err := net.Dial("udp4", "9.9.9.9:53"); err == nil {
		lokal := c.LocalAddr().(*net.UDPAddr).IP.String()
		c.Close()
		for _, a := range adressen {
			if a == lokal {
				return a
			}
		}
	}
	if len(adressen) > 0 {
		return adressen[0]
	}
	return ""
}

// portFrei prüft, ob dieser Rechner an ip:port UDP öffnen kann (z. B. Port 53 schon belegt?).
func portFrei(ip string, port int) bool {
	c, err := net.ListenPacket("udp", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// PruefeHeimnetz validiert die Einstellung aus der Oberfläche. adressen sind die privaten
// Adressen dieses Rechners; nur an ihnen darf der Filter lauschen.
func PruefeHeimnetz(e HeimnetzEinstellung, adressen []string) (HeimnetzEinstellung, error) {
	e.Adresse, e.Router = strings.TrimSpace(e.Adresse), strings.TrimSpace(e.Router)
	if e.Adresse == "" {
		return HeimnetzEinstellung{}, nil
	}
	host, port, err := net.SplitHostPort(e.Adresse)
	if err != nil {
		return e, errors.New("Adresse bitte als IP:Port angeben, z. B. 192.168.178.20:53.")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return e, errors.New("Port bitte als Zahl von 1 bis 65535 angeben.")
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil || !ip.IsPrivate() {
		return e, errors.New("Bitte eine private IPv4-Adresse dieses Rechners im Heimnetz angeben.")
	}
	bekannt := false
	for _, a := range adressen {
		if a == ip.To4().String() {
			bekannt = true
		}
	}
	if !bekannt {
		return e, fmt.Errorf("%s gehört nicht zu diesem Rechner. Verfügbar: %s.", ip, strings.Join(adressen, ", "))
	}
	e.Adresse = net.JoinHostPort(ip.To4().String(), strconv.Itoa(n))
	if e.Router != "" {
		r := net.ParseIP(e.Router)
		if r == nil || r.To4() == nil || !r.IsPrivate() || r.Equal(ip) {
			return e, errors.New("Router bitte als private IPv4-Adresse angeben, z. B. 192.168.178.1.")
		}
		e.Router = r.To4().String()
	}
	return e, nil
}
