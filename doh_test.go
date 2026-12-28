package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"encoding/xml"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/crypto/acme"
)

const dohTestName = "riegeltest.duckdns.org"
const dohTestDuckToken = "01234567-89ab-cdef-0123-456789abcdef"

// testUpstream beantwortet A-Fragen mit 203.0.113.7. "gross.example" ist über UDP abgeschnitten.
func testUpstream(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", pc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	antwort := func(tcp bool) dns.HandlerFunc {
		return func(w dns.ResponseWriter, r *dns.Msg) {
			m := new(dns.Msg)
			m.SetReply(r)
			if r.Question[0].Name == "gross.example." && !tcp {
				m.Truncated = true
			} else if r.Question[0].Qtype == dns.TypeA {
				rr, _ := dns.NewRR(r.Question[0].Name + " 300 IN A 203.0.113.7")
				m.Answer = append(m.Answer, rr)
			}
			_ = w.WriteMsg(m)
		}
	}
	u := &dns.Server{PacketConn: pc, Handler: antwort(false)}
	tc := &dns.Server{Listener: ln, Handler: antwort(true)}
	go func() { _ = u.ActivateAndServe() }()
	go func() { _ = tc.ActivateAndServe() }()
	t.Cleanup(func() { _ = u.Shutdown(); _ = tc.Shutdown() })
	return pc.LocalAddr().String()
}

func dohTestUmgebung(t *testing.T, aktiv bool, port int) (*Speicher, *DoH, DoHGeraet) {
	t.Helper()
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	neueV2Regel(t, sp, "dundle.com", "key", true)
	token, err := neuerDoHToken()
	if err != nil {
		t.Fatal(err)
	}
	g := DoHGeraet{ID: "geraet1", Name: "iPhone", Token: token, Erstellt: time.Now().UTC()}
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error {
		e.Aktiv, e.Port, e.Geraete = aktiv, port, []DoHGeraet{g}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f := NeuerDNSFilter(sp, []string{testUpstream(t)})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return sp, NeuerDoH(ctx, sp, f), g
}

func dohFrage(t *testing.T, name string) []byte {
	t.Helper()
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), dns.TypeA)
	m.Id = 0
	b, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func dohAntwortLesen(t *testing.T, rec *httptest.ResponseRecorder) *dns.Msg {
	t.Helper()
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/dns-message" {
		t.Fatalf("Antwort %d %q: %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	m := new(dns.Msg)
	if err := m.Unpack(rec.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestDoHBeantwortetNurBekannteGeraete(t *testing.T) {
	_, d, g := dohTestUmgebung(t, false, 0)
	frage := dohFrage(t, "www.dundle.com")

	// Ohne oder mit falscher geheimer Adresse: nichts.
	for _, pfad := range []string{"/", "/dns-query", "/dns-query/", "/dns-query/falsch", "/api/status", "/dns-query/" + g.Token + "x"} {
		rec := httptest.NewRecorder()
		d.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, pfad+"?dns="+base64.RawURLEncoding.EncodeToString(frage), nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: %d", pfad, rec.Code)
		}
	}

	// GET: gesperrte Subdomain bekommt wie im Heimnetz 127.0.0.1.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, dohPfad+g.Token+"?dns="+base64.RawURLEncoding.EncodeToString(frage), nil)
	req.RemoteAddr = "203.0.113.50:40000"
	d.ServeHTTP(rec, req)
	a := dohAntwortLesen(t, rec)
	if len(a.Answer) != 1 || a.Answer[0].(*dns.A).A.String() != "127.0.0.1" {
		t.Fatalf("gesperrt: %v", a)
	}
	if s, ok := d.GeraetStand(g.ID); !ok || s.Anfragen != 1 || s.Weg != "internet" {
		t.Fatalf("Stand nach Mobilfunk-Anfrage: %+v %v", s, ok)
	}

	// POST: Erlaubtes kommt vom Upstream; Zwischenspeicher-Dauer folgt der TTL, höchstens eine Minute.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, dohPfad+g.Token, bytes.NewReader(dohFrage(t, "example.net")))
	req.Header.Set("Content-Type", "application/dns-message")
	req.RemoteAddr = "192.168.1.30:40000"
	d.ServeHTTP(rec, req)
	a = dohAntwortLesen(t, rec)
	if len(a.Answer) != 1 || a.Answer[0].(*dns.A).A.String() != "203.0.113.7" || rec.Header().Get("Cache-Control") != "max-age=60" {
		t.Fatalf("erlaubt: %v %q", a, rec.Header().Get("Cache-Control"))
	}
	if s, _ := d.GeraetStand(g.ID); s.Anfragen != 2 || s.Weg != "heimnetz" {
		t.Fatalf("Stand nach Heimnetz-Anfrage: %+v", s)
	}

	// Über UDP abgeschnittene Antworten holt der Zugang über TCP vollständig.
	rec = httptest.NewRecorder()
	d.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, dohPfad+g.Token+"?dns="+base64.RawURLEncoding.EncodeToString(dohFrage(t, "gross.example")), nil))
	if a = dohAntwortLesen(t, rec); a.Truncated || len(a.Answer) != 1 {
		t.Fatalf("abgeschnitten: %v", a)
	}

	// Falsche Form: kein DNS, falscher Typ, falsche Methode, zu groß.
	for _, fall := range []struct {
		methode, typ string
		inhalt       []byte
		code         int
	}{
		{http.MethodPost, "application/json", frage, http.StatusUnsupportedMediaType},
		{http.MethodPost, "application/dns-message", []byte("kein dns"), http.StatusBadRequest},
		{http.MethodPost, "application/dns-message", make([]byte, dohMaxNachricht+1), http.StatusBadRequest},
		{http.MethodPut, "application/dns-message", frage, http.StatusMethodNotAllowed},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(fall.methode, dohPfad+g.Token, bytes.NewReader(fall.inhalt))
		req.Header.Set("Content-Type", fall.typ)
		d.ServeHTTP(rec, req)
		if rec.Code != fall.code {
			t.Fatalf("%s %s: %d statt %d", fall.methode, fall.typ, rec.Code, fall.code)
		}
	}
	rec = httptest.NewRecorder()
	d.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, dohPfad+g.Token+"?dns=%%%", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("kaputtes GET: %d", rec.Code)
	}
	// Abgewiesen zählt nur, was an eine Geräteadresse ging: falsche Geheimnisse (3) und falsche Form (5).
	if st := d.Status(); st.Anfragen != 3 || st.Abgewiesen != 8 || st.Kontakt == nil || st.KontaktWeg != "internet" {
		t.Fatalf("Anfragen: %+v", st)
	}
}

// testCA stellt Zertifikate aus, wie es später Let's Encrypt tut.
type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	der  []byte
}

func neueTestCA(t *testing.T) *testCA {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	vorlage := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Riegel Test-CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, vorlage, vorlage, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	return &testCA{cert: c, key: k, der: der}
}

func (ca *testCA) stelleAus(t *testing.T, pub any, namen []string, gueltig time.Duration) []byte {
	t.Helper()
	vorlage := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), DNSNames: namen,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(gueltig),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, vorlage, ca.cert, pub, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func freierTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestDoHZugangNurUeberHTTPSMitEigenemNamen(t *testing.T) {
	ca := neueTestCA(t)
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der := ca.stelleAus(t, &k.PublicKey, []string{dohTestName}, 90*24*time.Hour)
	schluessel, _ := pemECSchluessel(k)
	kette := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})) + string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.der}))

	port := freierTCPPort(t)
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	neueV2Regel(t, sp, "dundle.com", "key", true)
	token, _ := neuerDoHToken()
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error {
		e.Aktiv, e.Port = true, port
		e.Geraete = []DoHGeraet{{ID: "g", Name: "iPhone", Token: token}}
		e.Zertifikat = DoHZertifikat{Name: dohTestName, Kette: kette, Schluessel: schluessel}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := NeuerDoH(ctx, sp, NeuerDNSFilter(sp, []string{testUpstream(t)}))
	for ende := time.Now().Add(3 * time.Second); !d.Status().Aktiv && time.Now().Before(ende); {
		time.Sleep(10 * time.Millisecond)
	}
	if st := d.Status(); !st.Aktiv || st.ZertName != dohTestName || st.GueltigBis == nil {
		t.Fatalf("Zugang läuft nicht: %+v", st)
	}
	adresse := "127.0.0.1:" + strconv.Itoa(port)
	pool := x509.NewCertPool()
	pool.AddCert(ca.cert)

	// Mit dem Namen: HTTP/2 wie beim iPhone.
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		TLSClientConfig:   &tls.Config{RootCAs: pool},
		ForceAttemptHTTP2: true,
		DialContext: func(ctx context.Context, netz, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, netz, adresse)
		},
	}}
	url := dohAdresse(dohTestName, port, DoHGeraet{Token: token}) + "?dns=" + base64.RawURLEncoding.EncodeToString(dohFrage(t, "dundle.com"))
	res, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ProtoMajor != 2 {
		t.Fatalf("über HTTPS: %d %s", res.StatusCode, res.Proto)
	}
	m := new(dns.Msg)
	if err := m.Unpack(body); err != nil || len(m.Answer) != 1 || m.Answer[0].(*dns.A).A.String() != "127.0.0.1" {
		t.Fatalf("gesperrt über HTTPS: %v %v", m, err)
	}
	if st := d.Status(); st.Kontakt == nil || st.KontaktWeg != "heimnetz" {
		t.Fatalf("Verbindung nicht vermerkt: %+v", st)
	}

	// Ohne Namen (Scanner per IP-Adresse), mit fremdem Namen oder ohne TLS: kein Verbindungsaufbau.
	for _, name := range []string{"", "andere.example"} {
		c, err := tls.Dial("tcp", adresse, &tls.Config{ServerName: name, InsecureSkipVerify: true}) // #nosec G402 -- prüft gerade die Abweisung
		if err == nil {
			c.Close()
			t.Fatalf("Verbindung mit Name %q angenommen", name)
		}
	}
	res, err = (&http.Client{Timeout: 2 * time.Second}).Get("http://" + adresse + dohPfad + token)
	if err == nil && res.StatusCode == http.StatusOK {
		t.Fatal("unverschlüsselte Anfrage beantwortet")
	}
	if err == nil {
		res.Body.Close()
	}

	// „OPTIONS *“ beantwortet Riegel wie alles Unbekannte mit 404.
	roh := func(cfg *tls.Config, anfrage string) (string, error) {
		c, err := tls.DialWithDialer(&net.Dialer{Timeout: 3 * time.Second}, "tcp", adresse, cfg)
		if err != nil {
			return "", err
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err := io.WriteString(c, anfrage); err != nil {
			return "", err
		}
		zeile := make([]byte, 12)
		_, err = io.ReadFull(c, zeile)
		return string(zeile), err
	}
	cache := &einSitzungsCache{}
	if zeile, err := roh(&tls.Config{ServerName: dohTestName, RootCAs: pool, NextProtos: []string{"http/1.1"}, ClientSessionCache: cache},
		"OPTIONS * HTTP/1.1\r\nHost: "+dohTestName+"\r\n\r\n"); err != nil || zeile != "HTTP/1.1 404" {
		t.Fatalf("OPTIONS *: %q %v", zeile, err)
	}
	// Eine fortgesetzte TLS-Sitzung mit fremdem Namen kommt nicht bis zum HTTP-Server.
	if cache.sitzung() == nil {
		t.Fatal("keine TLS-Sitzung zum Fortsetzen erhalten")
	}
	if zeile, err := roh(&tls.Config{ServerName: "andere.example", InsecureSkipVerify: true, NextProtos: []string{"http/1.1"}, ClientSessionCache: cache}, // #nosec G402 -- prüft gerade die Abweisung
		"GET "+dohPfad+token+" HTTP/1.1\r\nHost: andere.example\r\n\r\n"); err == nil {
		t.Fatalf("fortgesetzte Sitzung mit fremdem Namen beantwortet: %q", zeile)
	}

	// Ausschalten schließt den Port.
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error { e.Aktiv = false; return nil }); err != nil {
		t.Fatal(err)
	}
	d.Anwenden()
	for ende := time.Now().Add(3 * time.Second); time.Now().Before(ende); time.Sleep(10 * time.Millisecond) {
		if c, err := net.DialTimeout("tcp", adresse, 200*time.Millisecond); err != nil {
			return
		} else {
			c.Close()
		}
	}
	t.Fatal("Port nach dem Ausschalten noch offen")
}

// einSitzungsCache gibt dieselbe TLS-Sitzung für jeden Namen heraus, wie ein Angreifer, der eine
// Sitzung für den eigenen Namen mit einem anderen Namen fortsetzt.
type einSitzungsCache struct {
	mu sync.Mutex
	s  *tls.ClientSessionState
}

func (c *einSitzungsCache) Get(string) (*tls.ClientSessionState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.s, c.s != nil
}

func (c *einSitzungsCache) Put(_ string, s *tls.ClientSessionState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s != nil {
		c.s = s
	}
}

func (c *einSitzungsCache) sitzung() *tls.ClientSessionState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.s
}

func TestDoHProfil(t *testing.T) {
	g := DoHGeraet{ID: "abc123", Name: "iPhone <Sohn> & Co", Token: "geheim_TOKEN-1"}
	p := string(dohProfil(dohTestName, 8443, g))
	dec := xml.NewDecoder(strings.NewReader(p))
	dec.Strict = true
	for {
		if _, err := dec.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("kein gültiges XML: %v\n%s", err, p)
		}
	}
	for _, muss := range []string{
		"<string>com.apple.dnsSettings.managed</string>",
		"<key>DNSProtocol</key>", "<string>HTTPS</string>",
		"<string>https://" + dohTestName + ":8443/dns-query/geheim_TOKEN-1</string>",
		"iPhone &lt;Sohn&gt; &amp; Co",
		"<key>PayloadRemovalDisallowed</key>",
	} {
		if !strings.Contains(p, muss) {
			t.Fatalf("Profil ohne %q:\n%s", muss, p)
		}
	}
	if strings.Contains(p, "com.apple.security.root") || strings.Contains(p, "OnDemandRules") {
		t.Fatal("Profil darf kein eigenes Zertifikat und keine Netzausnahmen enthalten")
	}
	uuid := regexp.MustCompile(`^[0-9A-F]{8}-[0-9A-F]{4}-4[0-9A-F]{3}-[89AB][0-9A-F]{3}-[0-9A-F]{12}$`)
	if a, b := profilUUID("abc123", "dns"), profilUUID("abc123", "dns"); a != b || !uuid.MatchString(a) || a == profilUUID("abc123", "profil") {
		t.Fatalf("UUID: %s %s", a, b)
	}
	if got := dohAdresse(dohTestName, 443, g); got != "https://"+dohTestName+"/dns-query/geheim_TOKEN-1" {
		t.Fatalf("Port 443: %s", got)
	}
	if got := dohProfilAdresse(dohTestName, 443, "CODE"); got != "https://"+dohTestName+"/profil/CODE" {
		t.Fatalf("Profiladresse: %s", got)
	}
	if e := (DoHEinstellung{Port: 8853}); e.portAussen() != 443 || e.port() != 8853 {
		t.Fatalf("Vorgaben: außen %d, innen %d", e.portAussen(), e.port())
	}
	if e := (DoHEinstellung{PortAussen: 8443}); e.portAussen() != 8443 {
		t.Fatalf("eigener Port außen: %d", e.portAussen())
	}
	for _, p := range []int{0, 53, 80, 1023, 65536} {
		if pruefeDoHPort(p) == nil {
			t.Errorf("Port %d angenommen", p)
		}
	}
	if pruefeDoHPort(443) != nil || pruefeDoHPort(8443) != nil {
		t.Fatal("übliche Ports abgelehnt")
	}
}

func TestDoHProfilUeberCode(t *testing.T) {
	sp, d, g := dohTestUmgebung(t, false, 0)
	if _, err := sp.AendereAnschluss(func(u *AnschlussEinstellung) error { u.Endpunkt = dohTestName; return nil }); err != nil {
		t.Fatal(err)
	}
	laden := func(methode, code string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(methode, dohProfilPfad+code, nil)
		req.RemoteAddr = "203.0.113.50:40000"
		d.ServeHTTP(rec, req)
		return rec
	}
	alt, _, err := d.ProfilCode(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	code, bis, err := d.ProfilCode(g.ID)
	if err != nil || code == alt || time.Until(bis) > dohProfilGueltig || time.Until(bis) < dohProfilGueltig-time.Minute {
		t.Fatalf("Code: %q %v %v", code, bis, err)
	}
	if _, ok := d.GeraetStand(g.ID); ok {
		t.Fatal("Stand vor dem Laden")
	}
	rec := laden(http.MethodGet, code)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/x-apple-aspen-config" ||
		!strings.Contains(rec.Body.String(), "<string>https://"+dohTestName+"/dns-query/"+g.Token+"</string>") {
		t.Fatalf("Profil: %d %v\n%s", rec.Code, rec.Header(), rec.Body.String())
	}
	if s, ok := d.GeraetStand(g.ID); !ok || s.Profil.IsZero() || s.Anfragen != 0 {
		t.Fatalf("Stand nach dem Laden: %+v", s)
	}
	if rec := laden(http.MethodGet, code); rec.Code != 200 {
		t.Fatalf("zweites Laden innerhalb der Frist: %d", rec.Code)
	}
	// Der ältere Code ist ersetzt; fremde Codes, andere Methoden und abgelaufene Codes gelten nicht.
	for _, fall := range []struct{ methode, code string }{
		{http.MethodGet, alt}, {http.MethodGet, ""}, {http.MethodGet, "falsch"}, {http.MethodPost, code},
	} {
		if rec := laden(fall.methode, fall.code); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), g.Token) {
			t.Fatalf("%s %q: %d", fall.methode, fall.code, rec.Code)
		}
	}
	d.statMu.Lock()
	for k, c := range d.codes {
		c.bis = time.Now().Add(-time.Second)
		d.codes[k] = c
	}
	d.statMu.Unlock()
	if rec := laden(http.MethodGet, code); rec.Code != http.StatusNotFound {
		t.Fatalf("abgelaufener Code: %d", rec.Code)
	}
	// Ein entferntes Gerät bekommt auch mit frischem Code kein Profil mehr.
	code, _, _ = d.ProfilCode(g.ID)
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error { e.Geraete = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	if rec := laden(http.MethodGet, code); rec.Code != http.StatusNotFound {
		t.Fatalf("entferntes Gerät: %d", rec.Code)
	}
	if st := d.Status(); st.Abgewiesen != 6 || st.KontaktWeg != "internet" {
		t.Fatalf("Status: %+v", st)
	}
}

func TestZertifikatErneuern(t *testing.T) {
	jetzt := time.Now()
	c := &x509.Certificate{NotBefore: jetzt.Add(-60 * 24 * time.Hour), NotAfter: jetzt.Add(30 * 24 * time.Hour)}
	if !erneuern(c, jetzt) {
		t.Fatal("30 von 90 Tagen übrig: erneuern")
	}
	c.NotAfter = jetzt.Add(31 * 24 * time.Hour)
	if erneuern(c, jetzt) {
		t.Fatal("31 von 91 Tagen übrig: noch nicht")
	}
	c = &x509.Certificate{NotBefore: jetzt.Add(-20 * 24 * time.Hour), NotAfter: jetzt.Add(25 * 24 * time.Hour)}
	if erneuern(c, jetzt) {
		t.Fatal("45-Tage-Zertifikat mit 25 Tagen Rest: noch nicht")
	}
}

// fakeACME spielt Let's Encrypt nach (RFC 8555): Konto, Auftrag, DNS-01-Prüfung, Ausstellung.
// Ein Auftrag gilt für den Namen allein oder zusätzlich für *.Name (Android); jede Prüfung
// verlangt ihren eigenen Wert im einen TXT-Eintrag, wie bei DuckDNS.
type fakeACME struct {
	t           *testing.T
	ca          *testCA
	srv         *httptest.Server
	txt         func() string
	konto       func() *ecdsa.PrivateKey
	mu          sync.Mutex
	nonce       int
	namen       []string
	gueltig     map[int]bool
	ausgestellt bool
	fehler      string
	cert        []byte
	aufrufe     int
}

func neuesFakeACME(t *testing.T, txt func() string, konto func() *ecdsa.PrivateKey) *fakeACME {
	f := &fakeACME{t: t, ca: neueTestCA(t), txt: txt, konto: konto, gueltig: map[int]bool{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.bediene))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeACME) alleGueltig() bool {
	for i := range f.namen {
		if !f.gueltig[i] {
			return false
		}
	}
	return len(f.namen) > 0
}

func (f *fakeACME) bediene(rw http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.aufrufe++
	f.nonce++
	rw.Header().Set("Replay-Nonce", "n"+strconv.Itoa(f.nonce))
	basis := f.srv.URL
	antworte := func(code int, v any) {
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(code)
		_ = json.NewEncoder(rw).Encode(v)
	}
	if r.URL.Path == "/dir" {
		antworte(200, map[string]any{"newNonce": basis + "/nonce", "newAccount": basis + "/konto", "newOrder": basis + "/auftrag",
			"revokeCert": basis + "/widerruf", "keyChange": basis + "/schluessel", "meta": map[string]any{"termsOfService": basis + "/agb"}})
		return
	}
	if r.URL.Path == "/nonce" {
		rw.WriteHeader(200)
		return
	}
	var jws struct{ Payload string }
	_ = json.NewDecoder(r.Body).Decode(&jws)
	nutz, _ := base64.RawURLEncoding.DecodeString(jws.Payload)
	auftrag := func() map[string]any {
		status := "pending"
		if f.alleGueltig() {
			status = "ready"
		}
		var ids []any
		var pruefungen []string
		for i, n := range f.namen {
			ids = append(ids, map[string]string{"type": "dns", "value": n})
			pruefungen = append(pruefungen, basis+"/pruefung/"+strconv.Itoa(i))
		}
		o := map[string]any{"identifiers": ids, "authorizations": pruefungen, "finalize": basis + "/abschluss"}
		if f.ausgestellt {
			status, o["certificate"] = "valid", basis+"/zertifikat"
		}
		o["status"] = status
		return o
	}
	nummer := func(prefix string) (int, bool) {
		i, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, prefix))
		return i, err == nil && strings.HasPrefix(r.URL.Path, prefix) && i >= 0 && i < len(f.namen)
	}
	switch {
	case r.URL.Path == "/konto":
		rw.Header().Set("Location", basis+"/konto/1")
		antworte(201, map[string]any{"status": "valid"})
	case r.URL.Path == "/auftrag":
		var in struct {
			Identifiers []struct{ Type, Value string }
		}
		_ = json.Unmarshal(nutz, &in)
		var namen []string
		for _, id := range in.Identifiers {
			namen = append(namen, id.Value)
		}
		if !slices.Equal(namen, []string{dohTestName}) && !slices.Equal(namen, []string{dohTestName, "*." + dohTestName}) {
			antworte(400, map[string]any{"type": "urn:ietf:params:acme:error:rejectedIdentifier", "detail": "falscher Name"})
			return
		}
		f.namen, f.gueltig, f.ausgestellt = namen, map[int]bool{}, false
		rw.Header().Set("Location", basis+"/auftrag/1")
		antworte(201, auftrag())
	case r.URL.Path == "/auftrag/1":
		rw.Header().Set("Location", basis+"/auftrag/1")
		antworte(200, auftrag())
	case strings.HasPrefix(r.URL.Path, "/pruefung/"):
		i, ok := nummer("/pruefung/")
		if !ok {
			antworte(404, map[string]any{"type": "urn:ietf:params:acme:error:malformed", "detail": "unbekannt"})
			return
		}
		status := "pending"
		if f.gueltig[i] {
			status = "valid"
		}
		n := strconv.Itoa(i)
		z := map[string]any{"status": status, "identifier": map[string]string{"type": "dns", "value": strings.TrimPrefix(f.namen[i], "*.")},
			"challenges": []any{
				map[string]string{"type": "http-01", "url": basis + "/http/" + n, "token": "t" + n, "status": "pending"},
				map[string]string{"type": "dns-01", "url": basis + "/dns/" + n, "token": "tok" + n, "status": "pending"},
			}}
		if strings.HasPrefix(f.namen[i], "*.") {
			z["wildcard"] = true
			z["challenges"] = z["challenges"].([]any)[1:] // für *.Name gibt es nur DNS-01
		}
		antworte(200, z)
	case strings.HasPrefix(r.URL.Path, "/dns/"):
		i, ok := nummer("/dns/")
		token := "tok" + strconv.Itoa(i)
		daumen, _ := acme.JWKThumbprint(&f.konto().PublicKey)
		s := sha256.Sum256([]byte(token + "." + daumen))
		if !ok || f.fehler != "" || f.txt() != base64.RawURLEncoding.EncodeToString(s[:]) {
			antworte(403, map[string]any{"type": "urn:ietf:params:acme:error:unauthorized", "detail": "TXT-Eintrag passt nicht"})
			return
		}
		f.gueltig[i] = true
		antworte(200, map[string]any{"type": "dns-01", "url": basis + r.URL.Path, "token": token, "status": "valid"})
	case r.URL.Path == "/abschluss":
		var in struct{ CSR string }
		_ = json.Unmarshal(nutz, &in)
		roh, _ := base64.RawURLEncoding.DecodeString(in.CSR)
		csr, err := x509.ParseCertificateRequest(roh)
		if err != nil || !f.alleGueltig() || !slices.Equal(csr.DNSNames, f.namen) {
			antworte(403, map[string]any{"type": "urn:ietf:params:acme:error:badCSR", "detail": "CSR abgelehnt"})
			return
		}
		f.cert = f.ca.stelleAus(f.t, csr.PublicKey, csr.DNSNames, 90*24*time.Hour)
		f.ausgestellt = true
		rw.Header().Set("Location", basis+"/auftrag/1")
		antworte(200, auftrag())
	case r.URL.Path == "/zertifikat":
		rw.Header().Set("Content-Type", "application/pem-certificate-chain")
		_, _ = rw.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.cert}))
		_, _ = rw.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.ca.der}))
	default:
		antworte(404, map[string]any{"type": "urn:ietf:params:acme:error:malformed", "detail": "unbekannt"})
	}
}

// fakeDuckDNS merkt sich den TXT-Eintrag wie DuckDNS.
type fakeDuckDNS struct {
	mu      sync.Mutex
	txt     string
	gesetzt []string
}

func (f *fakeDuckDNS) bediene(rw http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("domains") != "riegeltest" || q.Get("token") != dohTestDuckToken {
		_, _ = io.WriteString(rw, "KO")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case q.Get("clear") == "true":
		f.txt = ""
		f.gesetzt = append(f.gesetzt, "gelöscht")
	case q.Has("txt"):
		f.txt = q.Get("txt")
		f.gesetzt = append(f.gesetzt, f.txt)
	}
	_, _ = io.WriteString(rw, "OK")
}

func (f *fakeDuckDNS) aktuell() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.txt
}

func TestDoHHoltZertifikatUeberDuckDNS(t *testing.T) {
	duck := &fakeDuckDNS{}
	duckSrv := httptest.NewServer(http.HandlerFunc(duck.bediene))
	defer duckSrv.Close()

	ordner := t.TempDir()
	sp, err := LadeSpeicher(ordner)
	if err != nil {
		t.Fatal(err)
	}
	konto := func() *ecdsa.PrivateKey {
		k, err := leseECSchluessel(sp.DoH().ACMEKonto)
		if err != nil {
			t.Fatalf("Kontoschlüssel fehlt: %v", err)
		}
		return k
	}
	le := neuesFakeACME(t, duck.aktuell, konto)
	dctx, dcancel := context.WithCancel(context.Background())
	defer dcancel()
	d := &DoH{sp: sp, f: NeuerDNSFilter(sp, nil), ctx: dctx, sem: make(chan struct{}, 1),
		dienste: dohDienste{acme: le.srv.URL + "/dir", duck: duckSrv.URL + "/update"},
		stat:    map[string]*dohGeraetStand{}, anstoss: make(chan struct{}, 1), wartezeit: dohErsteWartezeit}
	d.fehler.Store("")
	d.zName.Store("")
	ctx := context.Background()

	// Ohne DuckDNS-Name und Token: kein Versuch, aber ein klarer Hinweis.
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error { e.Aktiv, e.Port = true, freierTCPPort(t); return nil }); err != nil {
		t.Fatal(err)
	}
	d.pruefeZertifikat(ctx)
	if st := d.Status(); !strings.Contains(st.Zertifikat.Ergebnis, "DuckDNS") || le.aufrufe != 0 {
		t.Fatalf("ohne DuckDNS: %+v, %d Aufrufe", st, le.aufrufe)
	}

	// Falscher Token: Fehler anzeigen und erst nach der Wartezeit erneut versuchen.
	if _, err := sp.AendereAnschluss(func(u *AnschlussEinstellung) error {
		u.Endpunkt, u.DuckDNSToken = dohTestName, "ffffffff-ffff-ffff-ffff-ffffffffffff"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d.pruefeZertifikat(ctx)
	if st := d.Status(); !strings.Contains(st.Zertifikat.Ergebnis, "nicht erhalten") || st.Zertifikat.Laeuft || st.ZertName != "" {
		t.Fatalf("falscher Token: %+v", st)
	}
	vorher := le.aufrufe
	d.pruefeZertifikat(ctx)
	if le.aufrufe != vorher {
		t.Fatal("erneuter Versuch vor Ablauf der Wartezeit")
	}

	// Richtiger Token: TXT setzen, prüfen lassen, Zertifikat speichern, TXT wieder löschen.
	if _, err := sp.AendereAnschluss(func(u *AnschlussEinstellung) error { u.DuckDNSToken = dohTestDuckToken; return nil }); err != nil {
		t.Fatal(err)
	}
	d.Anwenden()
	vorher = le.aufrufe
	d.pruefeZertifikat(ctx)
	if le.aufrufe != vorher {
		t.Fatal("Anwenden allein hebt die Wartezeit nicht auf")
	}
	d.ZertifikatNeuVersuchen()
	d.pruefeZertifikat(ctx)
	st := d.Status()
	if st.Zertifikat.Ergebnis != "Zertifikat erhalten." || st.ZertName != dohTestName || st.GueltigBis == nil {
		t.Fatalf("Zertifikat: %+v", st)
	}
	if len(duck.gesetzt) != 2 || duck.gesetzt[1] != "gelöscht" || duck.aktuell() != "" {
		t.Fatalf("TXT-Verlauf: %v", duck.gesetzt)
	}
	gespeichert := sp.DoH().Zertifikat
	if gespeichert.Name != dohTestName || !strings.Contains(gespeichert.Schluessel, "PRIVATE KEY") || strings.Count(gespeichert.Kette, "BEGIN CERTIFICATE") != 2 {
		t.Fatalf("gespeichert: %+v", gespeichert.Name)
	}
	if _, err := d.zertifikatFuer(&tls.ClientHelloInfo{ServerName: dohTestName}); err != nil {
		t.Fatal(err)
	}

	// Frisches Zertifikat: keine neue Anfrage. Nach einem Neustart wird es wieder geladen.
	vorher = le.aufrufe
	d.pruefeZertifikat(ctx)
	if le.aufrufe != vorher {
		t.Fatal("frisches Zertifikat erneut beantragt")
	}
	if d.zertifikatFuerAndroid() {
		t.Fatal("Zertifikat ohne Android deckt schon *.Name ab")
	}

	// Erstes Android-Gerät: neues Zertifikat auch für *.Name, beide Prüfungen nacheinander über
	// den einen TXT-Eintrag. Danach gilt es für den Namen des Geräts, aber nicht für fremde Namen.
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error {
		e.Geraete = append(e.Geraete, DoHGeraet{ID: "a", Name: "Tablet", Art: dohArtAndroidTablet, Token: "t", DoT: "abcdefghij"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d.Anwenden()
	vorher = len(duck.gesetzt)
	d.pruefeZertifikat(ctx)
	if st := d.Status(); st.Zertifikat.Ergebnis != "Zertifikat erhalten." || !d.zertifikatFuerAndroid() || !st.Android {
		t.Fatalf("Zertifikat für Android: %+v", st)
	}
	if neu := duck.gesetzt[vorher:]; len(neu) != 3 || neu[0] == neu[1] || neu[2] != "gelöscht" || duck.aktuell() != "" {
		t.Fatalf("TXT-Verlauf für Android: %v", neu)
	}
	if _, err := d.zertifikatFuer(&tls.ClientHelloInfo{ServerName: "abcdefghij." + dohTestName}); err != nil {
		t.Fatalf("Name des Android-Geräts: %v", err)
	}
	for _, fremd := range []string{"zzzzzzzzzz." + dohTestName, "abcdefghij.andere.example", "abcdefghij"} {
		if _, err := d.zertifikatFuer(&tls.ClientHelloInfo{ServerName: fremd}); err == nil {
			t.Fatalf("fremder Name %q angenommen", fremd)
		}
	}
	vorher = le.aufrufe
	d.pruefeZertifikat(ctx)
	if le.aufrufe != vorher {
		t.Fatal("Zertifikat für Android erneut beantragt")
	}

	sp2, err := LadeSpeicher(ordner)
	if err != nil {
		t.Fatal(err)
	}
	d2ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := sp2.AendereDoH(func(e *DoHEinstellung) error { e.Aktiv = false; return nil }); err != nil {
		t.Fatal(err)
	}
	d2 := NeuerDoH(d2ctx, sp2, NeuerDNSFilter(sp2, nil))
	if d2.Status().ZertName != dohTestName {
		t.Fatalf("nach Neustart: %+v", d2.Status())
	}
}

// Gleichzeitige Änderungen, etwa Zertifikat im Hintergrund und neues Gerät, verlieren nichts.
func TestAendereDoHGleichzeitig(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const n = 40
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := sp.AendereDoH(func(e *DoHEinstellung) error {
				if i%4 == 0 {
					e.ACMEKonto = fmt.Sprint("konto ", i)
					return nil
				}
				e.Geraete = append(e.Geraete, DoHGeraet{ID: fmt.Sprint("g", i), Name: fmt.Sprint("Gerät ", i)})
				return nil
			}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if g := len(sp.DoH().Geraete); g != n-n/4 {
		t.Fatalf("%d von %d Geräten übrig", g, n-n/4)
	}
}

func TestDoHAPI(t *testing.T) {
	// Kein Aufruf echter Dienste: DuckDNS und Let's Encrypt zeigen auf einen geschlossenen Port.
	altDuck, altACME := duckdnsURL, acmeVerzeichnis
	duckdnsURL, acmeVerzeichnis = "http://127.0.0.1:1/update", "http://127.0.0.1:1/dir"
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	glasLeeren()
	f := NeuerDNSFilter(sp, nil)
	ctx, cancel := context.WithCancel(context.Background())
	w := NeuesWeb(sp, f, &Konfig{sp: sp, f: f})
	w.localHost = "127.0.0.1:8053"
	w.anschluss = NeuerAnschluss(ctx, sp)
	w.doh = NeuerDoH(ctx, sp, f)
	h := w.Handler()
	lokal := map[string]string{"Host": "127.0.0.1:8053"}
	defer cancel()
	duckdnsURL, acmeVerzeichnis = altDuck, altACME // die Dienste haben ihre Adressen beim Start übernommen

	if c, _ := anfrage(t, h, "GET", "/api/doh", nil, lokal); c != 401 {
		t.Fatalf("ohne Anmeldung: %d", c)
	}
	legeKontoAn(t, h)
	if c, j := anfrage(t, h, "GET", "/api/doh", nil, lokal); c != 200 || j["aktiv"] != false || j["port"] != float64(dohPortVorgabe) {
		t.Fatalf("GET: %d %v", c, j)
	}
	if c, _ := anfrage(t, h, "POST", "/api/doh", map[string]any{"aktiv": true}, lokal); c != 400 {
		t.Fatalf("ohne DuckDNS eingeschaltet: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/doh/geraete", map[string]string{"name": "iPhone"}, lokal); c != 400 {
		t.Fatalf("Gerät vor dem Einschalten: %d", c)
	}
	// Name und Token des Anschlusses speichern.
	if c, j := anfrage(t, h, "POST", "/api/anschluss", map[string]any{"endpunkt": dohTestName, "duckdns_token": dohTestDuckToken}, lokal); c != 200 || j["endpunkt"] != dohTestName {
		t.Fatalf("Anschluss: %d %v", c, j)
	}
	if c, _ := anfrage(t, h, "POST", "/api/doh", map[string]any{"aktiv": true, "port": 80}, lokal); c != 400 {
		t.Fatalf("Port 80: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/doh", map[string]any{"aktiv": true, "port_aussen": 80}, lokal); c != 400 {
		t.Fatalf("Port 80 im Router: %d", c)
	}
	port := freierTCPPort(t)
	c, j := anfrage(t, h, "POST", "/api/doh", map[string]any{"aktiv": true, "port": port}, lokal)
	if c != 200 || j["aktiv"] != true || j["port"] != float64(port) || j["port_aussen"] != float64(443) || j["endpunkt"] != dohTestName {
		t.Fatalf("Einschalten: %d %v", c, j)
	}
	c, j = anfrage(t, h, "POST", "/api/doh", map[string]any{"aktiv": true, "port": port, "port_aussen": 8443}, lokal)
	if c != 200 || j["port"] != float64(port) || j["port_aussen"] != float64(8443) {
		t.Fatalf("Port im Router: %d %v", c, j)
	}
	if c, _ := anfrage(t, h, "POST", "/api/doh/geraete", map[string]string{"name": "<script>"}, lokal); c != 400 {
		t.Fatalf("ungültiger Name: %d", c)
	}
	c, j = anfrage(t, h, "POST", "/api/doh/geraete", map[string]string{"name": "iPhone Sohn"}, lokal)
	id, _ := j["id"].(string)
	if c != 200 || id == "" || j["token"] != nil {
		t.Fatalf("Gerät: %d %v", c, j)
	}
	if c, j := anfrage(t, h, "GET", "/api/doh", nil, lokal); c != 200 || len(j["geraete"].([]any)) != 1 || strings.Contains(fmt.Sprint(j), sp.DoH().Geraete[0].Token) {
		t.Fatalf("Gerät in der Übersicht (ohne Token): %d %v", c, j)
	}

	profil := func(id string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/doh/geraete/"+id+"/profil", nil)
		r.Host, r.RemoteAddr = "127.0.0.1:8053", "127.0.0.1:12345"
		glasMu.Lock()
		for n, v := range glas {
			r.AddCookie(&http.Cookie{Name: n, Value: v})
		}
		glasMu.Unlock()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	rec := profil(id)
	token := sp.DoH().Geraete[0].Token
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/x-apple-aspen-config" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "Riegel-iPhone-Sohn.mobileconfig") ||
		!strings.Contains(rec.Body.String(), "https://"+dohTestName+":8443/dns-query/"+token) {
		t.Fatalf("Profil: %d %v\n%s", rec.Code, rec.Header(), rec.Body.String())
	}
	// QR-Code: kurzlebige Adresse über den Port im Router, ohne die geheime Adresse selbst.
	c, j = anfrage(t, h, "POST", "/api/doh/geraete/"+id+"/qr", map[string]any{}, lokal)
	adresse, _ := j["adresse"].(string)
	bild, _ := j["bild"].(string)
	if c != 200 || !strings.HasPrefix(adresse, "https://"+dohTestName+":8443/profil/") || strings.Contains(adresse, token) ||
		!strings.HasPrefix(bild, "data:image/png;base64,") || j["bis"] == nil {
		t.Fatalf("QR-Code: %d %v", c, j)
	}
	qrRec := httptest.NewRecorder()
	w.doh.ServeHTTP(qrRec, httptest.NewRequest(http.MethodGet, strings.TrimPrefix(adresse, "https://"+dohTestName+":8443"), nil))
	if qrRec.Code != 200 || !strings.Contains(qrRec.Body.String(), token) {
		t.Fatalf("Profil über den QR-Code: %d", qrRec.Code)
	}
	if c, j := anfrage(t, h, "GET", "/api/doh", nil, lokal); c != 200 {
		t.Fatalf("GET nach dem Laden: %d", c)
	} else if g := j["geraete"].([]any)[0].(map[string]any); g["profil_geladen"] == nil || g["gesehen"] != nil {
		t.Fatalf("Stand nach dem Laden: %v", g)
	}
	if c, _ := anfrage(t, h, "POST", "/api/doh/geraete/unbekannt/qr", map[string]any{}, lokal); c != 404 {
		t.Fatalf("QR-Code für unbekanntes Gerät: %d", c)
	}
	// Linux-Laptop: Befehl mit kurzlebiger Adresse statt QR-Code und Profil.
	if c, _ := anfrage(t, h, "POST", "/api/doh/geraete", map[string]string{"name": "Laptop", "art": "blackberry"}, lokal); c != 400 {
		t.Fatalf("unbekannte Geräteart: %d", c)
	}
	c, j = anfrage(t, h, "POST", "/api/doh/geraete", map[string]string{"name": "Laptop", "art": "linux"}, lokal)
	linuxID, _ := j["id"].(string)
	if c != 200 || linuxID == "" || j["art"] != "linux" {
		t.Fatalf("Linux-Gerät: %d %v", c, j)
	}
	linuxToken := sp.DoH().Geraete[1].Token
	if c, _ := anfrage(t, h, "POST", "/api/doh/geraete/"+linuxID+"/qr", map[string]any{}, lokal); c != 409 {
		t.Fatalf("QR-Code für Linux-Gerät: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/doh/geraete/"+id+"/linux", map[string]any{}, lokal); c != 409 {
		t.Fatalf("Linux-Befehl für iPhone: %d", c)
	}
	if rec := profil(linuxID); rec.Code != 404 {
		t.Fatalf("Profil für Linux-Gerät: %d", rec.Code)
	}
	c, j = anfrage(t, h, "POST", "/api/doh/geraete/"+linuxID+"/linux", map[string]any{}, lokal)
	befehl, _ := j["befehl"].(string)
	linuxAdresse, _ := j["adresse"].(string)
	if c != 200 || !strings.HasPrefix(linuxAdresse, "https://"+dohTestName+":8443/linux/") || befehl != "curl -fsSL "+linuxAdresse+" | sudo sh" ||
		j["befehl_wget"] != "wget -qO- "+linuxAdresse+" | sudo sh" || j["entfernen"] != "sudo riegel-browser-entfernen" ||
		j["bis"] == nil || strings.Contains(fmt.Sprint(j), linuxToken) {
		t.Fatalf("Linux-Befehl: %d %v", c, j)
	}
	skriptRec := httptest.NewRecorder()
	w.doh.ServeHTTP(skriptRec, httptest.NewRequest(http.MethodGet, strings.TrimPrefix(linuxAdresse, "https://"+dohTestName+":8443"), nil))
	if skriptRec.Code != 200 || !strings.Contains(skriptRec.Body.String(), "https://"+dohTestName+":8443/dns-query/"+linuxToken) {
		t.Fatalf("Skript über den Befehl: %d", skriptRec.Code)
	}
	if c, j := anfrage(t, h, "GET", "/api/doh", nil, lokal); c != 200 {
		t.Fatalf("GET mit Linux-Gerät: %d", c)
	} else if g := j["geraete"].([]any)[1].(map[string]any); g["art"] != "linux" || g["profil_geladen"] == nil {
		t.Fatalf("Linux-Gerät in der Übersicht: %v", g)
	} else if g := j["geraete"].([]any)[0].(map[string]any); g["art"] != "ios" {
		t.Fatalf("iPhone in der Übersicht: %v", g)
	}
	// Chromebook: ein Link zu einer Seite mit der geheimen Adresse statt Befehl oder Profil.
	c, j = anfrage(t, h, "POST", "/api/doh/geraete", map[string]string{"name": "Chromebook", "art": "chromebook"}, lokal)
	cbID, _ := j["id"].(string)
	if c != 200 || cbID == "" || j["art"] != "chromebook" {
		t.Fatalf("Chromebook: %d %v", c, j)
	}
	cbToken := sp.DoH().Geraete[2].Token
	if c, _ := anfrage(t, h, "POST", "/api/doh/geraete/"+cbID+"/linux", map[string]any{}, lokal); c != 409 {
		t.Fatalf("Linux-Befehl für Chromebook: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/doh/geraete/"+linuxID+"/chromebook", map[string]any{}, lokal); c != 409 {
		t.Fatalf("Chromebook-Link für Linux-Gerät: %d", c)
	}
	c, j = anfrage(t, h, "POST", "/api/doh/geraete/"+cbID+"/chromebook", map[string]any{}, lokal)
	cbAdresse, _ := j["adresse"].(string)
	if c != 200 || !strings.HasPrefix(cbAdresse, "https://"+dohTestName+":8443/c/") || j["abtippen"] != nil ||
		j["bis"] == nil || strings.Contains(fmt.Sprint(j), cbToken) {
		t.Fatalf("Chromebook-Link: %d %v", c, j)
	}
	seiteRec := httptest.NewRecorder()
	w.doh.ServeHTTP(seiteRec, httptest.NewRequest(http.MethodGet, strings.TrimPrefix(cbAdresse, "https://"+dohTestName+":8443"), nil))
	if seiteRec.Code != 200 || !strings.Contains(seiteRec.Body.String(), "https://"+dohTestName+":8443/dns-query/"+cbToken) {
		t.Fatalf("Seite über den Link: %d", seiteRec.Code)
	}
	if c, j := anfrage(t, h, "GET", "/api/doh", nil, lokal); c != 200 {
		t.Fatalf("GET mit Chromebook: %d", c)
	} else if g := j["geraete"].([]any)[2].(map[string]any); g["art"] != "chromebook" || g["profil_geladen"] == nil {
		t.Fatalf("Chromebook in der Übersicht: %v", g)
	}
	// Android: ein eigener Name für „Privates DNS“ und ein QR-Code mit Link zur Seite zum Kopieren.
	c, j = anfrage(t, h, "POST", "/api/doh/geraete", map[string]string{"name": "Tablet", "art": "android-tablet"}, lokal)
	androidID, _ := j["id"].(string)
	if c != 200 || androidID == "" || j["art"] != "android-tablet" {
		t.Fatalf("Android-Tablet: %d %v", c, j)
	}
	androidGeraet := sp.DoH().Geraete[3]
	if !regexp.MustCompile(`^[a-z0-9]{10}$`).MatchString(androidGeraet.DoT) || androidGeraet.DoT == "" {
		t.Fatalf("Kennung für Privates DNS: %q", androidGeraet.DoT)
	}
	if c, _ := anfrage(t, h, "POST", "/api/doh/geraete/"+cbID+"/android", map[string]any{}, lokal); c != 409 {
		t.Fatalf("Android-Seite für Chromebook: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/doh/geraete/"+androidID+"/chromebook", map[string]any{}, lokal); c != 409 {
		t.Fatalf("Chromebook-Link für Android: %d", c)
	}
	c, j = anfrage(t, h, "POST", "/api/doh/geraete/"+androidID+"/android", map[string]any{}, lokal)
	androidAdresse, _ := j["adresse"].(string)
	qrBild, _ := j["bild"].(string)
	if c != 200 || j["dot_name"] != androidGeraet.DoT+"."+dohTestName || !strings.HasPrefix(androidAdresse, "https://"+dohTestName+":8443/a/") ||
		!strings.HasPrefix(qrBild, "data:image/png;base64,") || j["bereit"] != false || j["port_dot"] != float64(853) ||
		strings.Contains(fmt.Sprint(j), androidGeraet.Token) {
		t.Fatalf("Android-Einrichtung: %d %v", c, j)
	}
	seiteRec = httptest.NewRecorder()
	w.doh.ServeHTTP(seiteRec, httptest.NewRequest(http.MethodGet, strings.TrimPrefix(androidAdresse, "https://"+dohTestName+":8443"), nil))
	if seiteRec.Code != 200 || !strings.Contains(seiteRec.Body.String(), `value="`+androidGeraet.DoT+"."+dohTestName+`"`) ||
		strings.Contains(seiteRec.Body.String(), androidGeraet.Token) {
		t.Fatalf("Android-Seite über den Link: %d", seiteRec.Code)
	}
	if c, _ := anfrage(t, h, "POST", "/api/doh/geraete/"+androidID+"/entfernen", map[string]any{}, lokal); c != 200 {
		t.Fatalf("Android entfernen: %d", c)
	}
	if _, ok := w.doh.dotGeraet(androidGeraet.DoT + "." + dohTestName); ok {
		t.Fatal("entferntes Android-Gerät behält seinen Namen")
	}
	if c, _ := anfrage(t, h, "POST", "/api/doh/geraete/"+cbID+"/entfernen", map[string]any{}, lokal); c != 200 {
		t.Fatalf("Chromebook entfernen: %d", c)
	}
	if c, _ := anfrage(t, h, "POST", "/api/doh/geraete/"+linuxID+"/entfernen", map[string]any{}, lokal); c != 200 {
		t.Fatalf("Linux-Gerät entfernen: %d", c)
	}
	if rec := profil("unbekannt"); rec.Code != 404 {
		t.Fatalf("unbekanntes Profil: %d", rec.Code)
	}
	if c, _ := anfrage(t, h, "POST", "/api/doh/geraete/"+id+"/entfernen", map[string]any{}, lokal); c != 200 || len(sp.DoH().Geraete) != 0 {
		t.Fatalf("Entfernen: %d", c)
	}
	if rec := profil(id); rec.Code != 404 {
		t.Fatalf("Profil nach dem Entfernen: %d", rec.Code)
	}
	if _, ok := (*w.doh.geraete.Load())[tokenSchluessel(token)]; ok {
		t.Fatal("entferntes Gerät wird weiter beantwortet")
	}
}
