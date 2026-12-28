package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"golang.org/x/crypto/acme"
)

// Das Zertifikat für den Zugang stammt von Let's Encrypt. Das iPhone vertraut ihm ohne
// weiteren Schritt. Den Besitz des Namens belegt ein TXT-Eintrag bei DuckDNS (DNS-01);
// dafür muss im Router kein weiterer Port offen sein. Ein Konto mit E-Mail-Adresse ist nicht nötig.
// Mit einem Android-Gerät gilt das Zertifikat auch für *.<Name>: Jedes Android-Gerät hat einen
// eigenen Namen darunter. So stehen diese Namen nicht in den öffentlichen Zertifikatsprotokollen.
// DuckDNS hält nur einen TXT-Eintrag; die beiden Prüfungen laufen deshalb nacheinander.

var (
	acmeVerzeichnis = "https://acme-v02.api.letsencrypt.org/directory"
	acmeWartezeit   = 60 * time.Second // bis der TXT-Eintrag bei allen DuckDNS-Servern angekommen ist
)

// dohDienste: Adressen der beteiligten Dienste, beim Start festgelegt (in Tests nachgestellt).
type dohDienste struct {
	acme, duck string
	warte      time.Duration
}

func standardDienste() dohDienste {
	return dohDienste{acme: acmeVerzeichnis, duck: duckdnsURL, warte: acmeWartezeit}
}

const (
	dohMaxWartezeit = 24 * time.Hour
	acmeZeitlimit   = 10 * time.Minute
)

// erneuern: Ein Drittel der Laufzeit vor Ablauf wird ein neues Zertifikat beantragt.
func erneuern(c *x509.Certificate, jetzt time.Time) bool {
	laufzeit := c.NotAfter.Sub(c.NotBefore)
	return c.NotAfter.Sub(jetzt) <= laufzeit/3
}

func (d *DoH) setzeZertStand(text string, laeuft bool) {
	d.zMu.Lock()
	d.zStand = dohZertStand{Zeit: time.Now().UTC().Truncate(time.Second), Ergebnis: text, Laeuft: laeuft}
	d.zMu.Unlock()
}

func (d *DoH) zertifikatPflege(ctx context.Context) {
	t := time.NewTicker(dohZertPruefung)
	defer t.Stop()
	for {
		d.pruefeZertifikat(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-d.anstoss:
		}
	}
}

// pruefeZertifikat beantragt ein Zertifikat, wenn keines für den aktuellen Namen vorliegt oder
// das vorhandene bald abläuft. Nach Fehlern wartet es erst eine, dann bis zu 24 Stunden.
func (d *DoH) pruefeZertifikat(ctx context.Context) {
	e, u := d.sp.DoH(), d.sp.Anschluss()
	if !e.Aktiv {
		return
	}
	name := duckdnsName(u.Endpunkt)
	if name == "" || u.DuckDNSToken == "" {
		d.setzeZertStand("Für das Zertifikat braucht Riegel oben einen DuckDNS-Namen mit Token.", false)
		return
	}
	jetzt := time.Now()
	android := e.brauchtAndroid()
	if c := d.zert.Load(); c != nil && d.zertifikatName() == u.Endpunkt && !erneuern(c.Leaf, jetzt) &&
		(!android || d.zertifikatFuerAndroid()) {
		return
	}
	d.zMu.Lock()
	warten := jetzt.Before(d.naechster)
	d.zMu.Unlock()
	if warten {
		return
	}
	konto, err := d.acmeKonto()
	if err != nil {
		d.setzeZertStand("Kontoschlüssel für Let's Encrypt nicht speicherbar.", false)
		return
	}
	d.setzeZertStand("Zertifikat wird bei Let's Encrypt beantragt. Das dauert etwa zwei Minuten.", true)
	log.Printf("DoH: beantrage Zertifikat für %s", u.Endpunkt)
	z, err := beantrageZertifikat(ctx, d.dienste, konto, u.Endpunkt, name, u.DuckDNSToken, android)
	if err == nil {
		_, err = d.sp.AendereDoH(func(neu *DoHEinstellung) error {
			neu.Zertifikat = z
			return nil
		})
	}
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		d.zMu.Lock()
		d.naechster = time.Now().Add(d.wartezeit)
		d.wartezeit = min(2*d.wartezeit, dohMaxWartezeit)
		d.zMu.Unlock()
		log.Printf("DoH: Zertifikat nicht erhalten: %v", err)
		d.setzeZertStand("Zertifikat nicht erhalten: "+kuerze(err.Error(), 240), false)
		return
	}
	d.zMu.Lock()
	d.wartezeit = dohErsteWartezeit
	d.zMu.Unlock()
	d.ladeZertifikat(z)
	log.Printf("DoH: Zertifikat für %s erhalten", u.Endpunkt)
	d.setzeZertStand("Zertifikat erhalten.", false)
}

func kuerze(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + " …"
	}
	return s
}

// acmeKonto liefert den gespeicherten Kontoschlüssel oder legt einen an.
func (d *DoH) acmeKonto() (*ecdsa.PrivateKey, error) {
	if k, err := leseECSchluessel(d.sp.DoH().ACMEKonto); err == nil {
		return k, nil
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	p, err := pemECSchluessel(k)
	if err != nil {
		return nil, err
	}
	if _, err := d.sp.AendereDoH(func(e *DoHEinstellung) error {
		e.ACMEKonto = p
		return nil
	}); err != nil {
		return nil, err
	}
	return k, nil
}

func pemECSchluessel(k *ecdsa.PrivateKey) (string, error) {
	der, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})), nil
}

func leseECSchluessel(s string) (*ecdsa.PrivateKey, error) {
	b, _ := pem.Decode([]byte(s))
	if b == nil || b.Type != "EC PRIVATE KEY" {
		return nil, errors.New("kein Schlüssel")
	}
	return x509.ParseECPrivateKey(b.Bytes)
}

// beantrageZertifikat holt bei Let's Encrypt ein Zertifikat für host (= name.duckdns.org), mit
// android auch für *.host.
func beantrageZertifikat(ctx context.Context, dienste dohDienste, konto *ecdsa.PrivateKey, host, duckName, duckToken string, android bool) (DoHZertifikat, error) {
	namen := []string{host}
	if android {
		namen = append(namen, "*."+host)
	}
	ctx, cancel := context.WithTimeout(ctx, acmeZeitlimit)
	defer cancel()
	c := &acme.Client{Key: konto, DirectoryURL: dienste.acme, UserAgent: "Riegel/" + version}
	if _, err := c.Register(ctx, &acme.Account{}, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return DoHZertifikat{}, acmeFehler("Konto", err)
	}
	order, err := c.AuthorizeOrder(ctx, acme.DomainIDs(namen...))
	if err != nil {
		return DoHZertifikat{}, acmeFehler("Auftrag", err)
	}
	txtGesetzt := false
	defer func() {
		if txtGesetzt {
			cctx, ccancel := context.WithTimeout(context.Background(), 30*time.Second)
			if err := duckdnsTXT(cctx, dienste.duck, duckName, duckToken, ""); err != nil {
				log.Printf("DoH: TXT-Eintrag bei DuckDNS nicht gelöscht: %v", err)
			}
			ccancel()
		}
	}()
	for _, url := range order.AuthzURLs {
		z, err := c.GetAuthorization(ctx, url)
		if err != nil {
			return DoHZertifikat{}, acmeFehler("Prüfung", err)
		}
		if z.Status == acme.StatusValid {
			continue
		}
		var ch *acme.Challenge
		for _, k := range z.Challenges {
			if k.Type == "dns-01" {
				ch = k
			}
		}
		if ch == nil {
			return DoHZertifikat{}, errors.New("Let's Encrypt bietet keine Prüfung über DNS an")
		}
		wert, err := c.DNS01ChallengeRecord(ch.Token)
		if err != nil {
			return DoHZertifikat{}, err
		}
		if err := duckdnsTXT(ctx, dienste.duck, duckName, duckToken, wert); err != nil {
			return DoHZertifikat{}, err
		}
		warte := dienste.warte
		if txtGesetzt {
			warte += dienste.warte / 2 // der vorige Eintrag kann bei Let's Encrypt noch zwischengespeichert sein
		}
		txtGesetzt = true
		select {
		case <-ctx.Done():
			return DoHZertifikat{}, ctx.Err()
		case <-time.After(warte):
		}
		if _, err := c.Accept(ctx, ch); err != nil {
			return DoHZertifikat{}, acmeFehler("Prüfung", err)
		}
		if _, err := c.WaitAuthorization(ctx, z.URI); err != nil {
			return DoHZertifikat{}, acmeFehler("Prüfung des Namens", err)
		}
	}
	if _, err := c.WaitOrder(ctx, order.URI); err != nil {
		return DoHZertifikat{}, acmeFehler("Auftrag", err)
	}
	schluessel, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return DoHZertifikat{}, err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: namen}, schluessel)
	if err != nil {
		return DoHZertifikat{}, err
	}
	kette, _, err := c.CreateOrderCert(ctx, order.FinalizeURL, csr, true)
	if err != nil {
		return DoHZertifikat{}, acmeFehler("Ausstellung", err)
	}
	if len(kette) == 0 {
		return DoHZertifikat{}, errors.New("Let's Encrypt lieferte kein Zertifikat")
	}
	blatt, err := x509.ParseCertificate(kette[0])
	if err != nil || blatt.VerifyHostname(host) != nil || !schluessel.PublicKey.Equal(blatt.PublicKey) ||
		(android && blatt.VerifyHostname(dohPruefName+"."+host) != nil) {
		return DoHZertifikat{}, errors.New("Let's Encrypt lieferte ein unpassendes Zertifikat")
	}
	var b strings.Builder
	for _, der := range kette {
		b.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	}
	p, err := pemECSchluessel(schluessel)
	if err != nil {
		return DoHZertifikat{}, err
	}
	return DoHZertifikat{Name: host, Kette: b.String(), Schluessel: p}, nil
}

func acmeFehler(schritt string, err error) error {
	var ae *acme.Error
	if errors.As(err, &ae) && ae.Detail != "" {
		return fmt.Errorf("Let's Encrypt (%s): %s", schritt, ae.Detail)
	}
	var ae2 *acme.AuthorizationError
	if errors.As(err, &ae2) {
		return fmt.Errorf("Let's Encrypt konnte den Namen nicht bestätigen: %v", ae2)
	}
	return fmt.Errorf("Let's Encrypt (%s): %v", schritt, err)
}
