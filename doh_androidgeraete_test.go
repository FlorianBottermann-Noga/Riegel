package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestDoHAndroidSeite(t *testing.T) {
	g := DoHGeraet{ID: "abc123", Name: `Tablet <Anna>`, Art: dohArtAndroidTablet, Token: "geheim_TOKEN-1", DoT: "k7q4m2xd9p"}
	s, err := dohAndroidSeite(dohTestName, g)
	if err != nil {
		t.Fatal(err)
	}
	seite := string(s)
	for _, muss := range []string{`value="k7q4m2xd9p.` + dohTestName + `"`, "„Tablet &lt;Anna&gt;“", "Privates DNS", `<html lang="de">`} {
		if !strings.Contains(seite, muss) {
			t.Fatalf("Seite ohne %q", muss)
		}
	}
	if regexp.MustCompile(`@[A-Z]+@`).MatchString(seite) || strings.Contains(seite, "<Anna>") || strings.Contains(seite, g.Token) {
		t.Fatal("Platzhalter, ungeschützter Gerätename oder geheime Adresse in der Seite")
	}
	if regexp.MustCompile(`(?i)<(link|img|iframe)\b|\ssrc=|\shref=|url\(`).MatchString(seite) {
		t.Fatal("Seite lädt fremde Inhalte")
	}
	for _, schlecht := range []DoHGeraet{
		{Art: dohArtAndroid, DoT: ""}, {Art: dohArtAndroid, DoT: "kurz"}, {Art: dohArtAndroid, DoT: `"><b>x</b>`},
		{Art: dohArtAndroid, DoT: "GROSS12345"}, {Art: dohArtChromebook, DoT: "k7q4m2xd9p"},
	} {
		if _, err := dohAndroidSeite(dohTestName, schlecht); err == nil {
			t.Errorf("%+v angenommen", schlecht)
		}
	}
	if einrichtungsArt(dohArtAndroidTablet) != dohArtAndroid || einrichtungsArt(dohArtChromebook) != dohArtChromebook {
		t.Fatal("Smartphone und Tablet teilen sich die Einrichtung nicht")
	}
	if a := dohAndroidAdresse(dohTestName, 443, "code"); a != "https://"+dohTestName+"/a/code" {
		t.Fatalf("Link: %q", a)
	}
}

func TestDoHAndroidSeiteNurFuerAndroid(t *testing.T) {
	sp, d, ios := dohTestUmgebung(t, false, 0)
	tablet := DoHGeraet{ID: "geraet2", Name: "Tablet", Art: dohArtAndroidTablet, Token: "tablet_TOKEN-2", DoT: "abcdefghij"}
	cb := DoHGeraet{ID: "geraet3", Name: "Chromebook", Art: dohArtChromebook, Token: "chromebook_TOKEN-3"}
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error { e.Geraete = append(e.Geraete, tablet, cb); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.AendereAnschluss(func(u *AnschlussEinstellung) error { u.Endpunkt = dohTestName; return nil }); err != nil {
		t.Fatal(err)
	}
	d.Anwenden()
	laden := func(pfad string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, pfad, nil)
		req.RemoteAddr = "203.0.113.50:40000"
		d.ServeHTTP(rec, req)
		return rec
	}
	code, _, err := d.ProfilCode(tablet.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, falsch := range []string{dohProfilPfad, dohLinuxPfad, dohWindowsPfad, dohChromebookPfad} {
		if rec := laden(falsch + code); rec.Code != http.StatusNotFound {
			t.Fatalf("%s für Android: %d", falsch, rec.Code)
		}
	}
	rec := laden(dohAndroidPfad + code)
	if rec.Code != 200 || rec.Header().Get("Content-Security-Policy") != dohSeiteCSP || rec.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(rec.Body.String(), "abcdefghij."+dohTestName) {
		t.Fatalf("Seite: %d %v", rec.Code, rec.Header())
	}
	if s, ok := d.GeraetStand(tablet.ID); !ok || s.Profil.IsZero() {
		t.Fatalf("Stand nach dem Laden: %+v", s)
	}
	for _, g := range []DoHGeraet{ios, cb} {
		c, _, _ := d.ProfilCode(g.ID)
		if rec := laden(dohAndroidPfad + c); rec.Code != http.StatusNotFound {
			t.Fatalf("Android-Seite für %s: %d", g.Name, rec.Code)
		}
	}
}

// dotFrage schickt eine Anfrage mit vorangestellter Länge (RFC 7858).
func dotFrage(t *testing.T, c net.Conn, id uint16, name string) {
	t.Helper()
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), dns.TypeA)
	m.Id = id
	roh, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(binary.BigEndian.AppendUint16(nil, uint16(len(roh)))); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(roh); err != nil {
		t.Fatal(err)
	}
}

func dotAntwort(t *testing.T, c net.Conn) *dns.Msg {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var laenge [2]byte
	if _, err := io.ReadFull(c, laenge[:]); err != nil {
		t.Fatal(err)
	}
	roh := make([]byte, binary.BigEndian.Uint16(laenge[:]))
	if _, err := io.ReadFull(c, roh); err != nil {
		t.Fatal(err)
	}
	m := new(dns.Msg)
	if err := m.Unpack(roh); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestDoTFuerAndroidAufDemselbenPort(t *testing.T) {
	ca := neueTestCA(t)
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der := ca.stelleAus(t, &k.PublicKey, []string{dohTestName, "*." + dohTestName}, 90*24*time.Hour)
	schluessel, _ := pemECSchluessel(k)
	kette := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})) + string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.der}))

	port := freierTCPPort(t)
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	neueV2Regel(t, sp, "dundle.com", "key", true)
	iosToken, _ := neuerDoHToken()
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error {
		e.Aktiv, e.Port = true, port
		e.Geraete = []DoHGeraet{
			{ID: "i", Name: "iPhone", Token: iosToken},
			{ID: "a", Name: "Smartphone", Art: dohArtAndroid, Token: "android_TOKEN-1", DoT: "abcdefghij"},
		}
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
	if st := d.Status(); !st.Aktiv || !st.Android {
		t.Fatalf("Zugang läuft nicht für Android: %+v", st)
	}
	adresse := "127.0.0.1:" + strconv.Itoa(port)
	pool := x509.NewCertPool()
	pool.AddCert(ca.cert)
	verbinde := func(name string, alpn ...string) (*tls.Conn, error) {
		return tls.DialWithDialer(&net.Dialer{Timeout: 3 * time.Second}, "tcp", adresse, &tls.Config{ServerName: name, RootCAs: pool, NextProtos: alpn})
	}

	// Mit dem Namen des Geräts: DNS über TLS, zwei Anfragen hintereinander auf einer Verbindung.
	c, err := verbinde("abcdefghij."+dohTestName, "dot")
	if err != nil {
		t.Fatal(err)
	}
	dotFrage(t, c, 101, "dundle.com")
	dotFrage(t, c, 102, "dundle.com")
	ids := map[uint16]bool{}
	for range 2 {
		m := dotAntwort(t, c)
		ids[m.Id] = true
		if len(m.Answer) != 1 || m.Answer[0].(*dns.A).A.String() != "127.0.0.1" {
			t.Fatalf("gesperrt über DNS über TLS: %v", m)
		}
	}
	if !ids[101] || !ids[102] {
		t.Fatalf("Antworten passen nicht zu den Anfragen: %v", ids)
	}
	if s, ok := d.GeraetStand("a"); !ok || s.Anfragen != 2 || s.Weg != "heimnetz" {
		t.Fatalf("Stand des Android-Geräts: %+v", s)
	}
	// Eine leere Nachricht beendet die Verbindung.
	if _, err := c.Write([]byte{0, 0}); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("Verbindung nach leerer Nachricht offen")
	}
	c.Close()

	// Android ohne ALPN, wie manche Versionen: ebenfalls DNS über TLS.
	c, err = verbinde("abcdefghij." + dohTestName)
	if err != nil {
		t.Fatal(err)
	}
	dotFrage(t, c, 7, "example.org")
	if m := dotAntwort(t, c); m.Id != 7 || m.Rcode != dns.RcodeSuccess {
		t.Fatalf("ohne ALPN: %v", m)
	}
	c.Close()

	// Unbekannte oder entfernte Namen: kein Verbindungsaufbau.
	for _, name := range []string{"zzzzzzzzzz." + dohTestName, "abcdefghij.andere.example"} {
		if c, err := verbinde(name, "dot"); err == nil {
			c.Close()
			t.Fatalf("Name %q angenommen", name)
		}
	}

	// Der eigene Name bleibt beim iPhone: HTTP/2 auf demselben Port.
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		TLSClientConfig:   &tls.Config{RootCAs: pool},
		ForceAttemptHTTP2: true,
		DialContext: func(ctx context.Context, netz, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, netz, adresse)
		},
	}}
	res, err := client.Get(dohAdresse(dohTestName, port, DoHGeraet{Token: iosToken}) + "?dns=" + base64.RawURLEncoding.EncodeToString(dohFrage(t, "dundle.com")))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ProtoMajor != 2 {
		t.Fatalf("iPhone über HTTPS: %d %s", res.StatusCode, res.Proto)
	}
	// Mit dem Namen eines Android-Geräts antwortet Riegel nicht über HTTPS.
	client.Transport.(*http.Transport).TLSClientConfig.ServerName = "abcdefghij." + dohTestName
	if res, err := client.Get("https://abcdefghij." + dohTestName + dohPfad + iosToken); err == nil {
		res.Body.Close()
		t.Fatal("HTTPS mit dem Namen des Android-Geräts beantwortet")
	}

	// Mehr als dohDoTJeGeraet Verbindungen eines Geräts: Die älteste wird geschlossen.
	var verbindungen []*tls.Conn
	for i := range dohDoTJeGeraet + 1 {
		v, err := verbinde("abcdefghij."+dohTestName, "dot")
		if err != nil {
			t.Fatal(err)
		}
		defer v.Close()
		dotFrage(t, v, uint16(200+i), "example.org")
		if m := dotAntwort(t, v); m.Id != uint16(200+i) {
			t.Fatalf("Verbindung %d: %v", i, m)
		}
		verbindungen = append(verbindungen, v)
	}
	_ = verbindungen[0].SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := verbindungen[0].Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("älteste Verbindung nicht geschlossen: %v", err)
	}
	dotFrage(t, verbindungen[dohDoTJeGeraet], 300, "example.org")
	if m := dotAntwort(t, verbindungen[dohDoTJeGeraet]); m.Id != 300 {
		t.Fatalf("neueste Verbindung: %v", m)
	}

	// Gerät entfernen: sein Name gilt sofort nicht mehr, auch auf einer schon offenen Verbindung.
	offen, err := verbinde("abcdefghij."+dohTestName, "dot")
	if err != nil {
		t.Fatal(err)
	}
	defer offen.Close()
	dotFrage(t, offen, 1, "example.org")
	dotAntwort(t, offen)
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error { e.Geraete = e.Geraete[:1]; return nil }); err != nil {
		t.Fatal(err)
	}
	d.Anwenden()
	if c, err := verbinde("abcdefghij."+dohTestName, "dot"); err == nil {
		c.Close()
		t.Fatal("entferntes Android-Gerät verbindet sich weiter")
	}
	dotFrage(t, offen, 2, "example.org")
	_ = offen.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := offen.Read(make([]byte, 2)); err == nil {
		t.Fatal("entferntes Android-Gerät bekommt auf offener Verbindung weiter Antworten")
	}
}
