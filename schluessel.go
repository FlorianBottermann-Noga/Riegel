package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Crockford-Base32: ohne I, L, O, U – gut abschreibbar, keine Verwechslungen.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// 25 Zeichen à 5 Bit = 125 Bit Zufall.
const schluesselLaenge = 25

// Argon2id-Parameter (RFC 9106, speicherschonende Empfehlung).
const (
	argonZeit     = 3
	argonSpeicher = 64 * 1024 // KiB
	argonThreads  = 2
	argonLaenge   = 32
)

// NeuerSchluessel erzeugt einen zufälligen Schlüssel im Format XXXXX-XXXXX-XXXXX-XXXXX-XXXXX.
func NeuerSchluessel() (string, error) {
	buf := make([]byte, schluesselLaenge)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	var b strings.Builder
	for i, v := range buf {
		if i > 0 && i%5 == 0 {
			b.WriteByte('-')
		}
		b.WriteByte(crockford[v&31]) // 32 ist Zweierpotenz → keine Verzerrung
	}
	return b.String(), nil
}

// NormalisiereSchluessel entfernt Trennzeichen und korrigiert typische Verwechslungen.
func NormalisiereSchluessel(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		switch r {
		case '-', ' ', '\t', '\n', '\r', '_', '.':
			continue
		case 'O':
			r = '0'
		case 'I', 'L':
			r = '1'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// HashSchluessel liefert einen Argon2id-Hash im PHC-Format.
func HashSchluessel(schluessel string) (string, error) {
	return hashArgon(NormalisiereSchluessel(schluessel))
}

// PruefeSchluessel vergleicht einen eingegebenen Schlüssel zeitkonstant mit dem gespeicherten Hash.
func PruefeSchluessel(schluessel, phc string) (bool, error) {
	return pruefeArgon(NormalisiereSchluessel(schluessel), phc)
}

// HashPasswort und PruefePasswort: wie beim Schlüssel, aber ohne Normalisierung.
func HashPasswort(passwort string) (string, error) { return hashArgon(passwort) }

func PruefePasswort(passwort, phc string) (bool, error) { return pruefeArgon(passwort, phc) }

func hashArgon(geheimnis string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	h := argon2.IDKey([]byte(geheimnis), salt, argonZeit, argonSpeicher, argonThreads, argonLaenge)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonSpeicher, argonZeit, argonThreads, enc.EncodeToString(salt), enc.EncodeToString(h)), nil
}

func pruefeArgon(geheimnis, phc string) (bool, error) {
	teile := strings.Split(phc, "$")
	if len(teile) != 6 || teile[1] != "argon2id" {
		return false, errors.New("unbekanntes Hash-Format")
	}
	var version int
	if _, err := fmt.Sscanf(teile[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errors.New("unbekannte Argon2-Version")
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(teile[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false, errors.New("ungültige Argon2-Parameter")
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(teile[4])
	if err != nil {
		return false, err
	}
	soll, err := enc.DecodeString(teile[5])
	if err != nil {
		return false, err
	}
	ist := argon2.IDKey([]byte(geheimnis), salt, t, m, p, uint32(len(soll)))
	return subtle.ConstantTimeCompare(ist, soll) == 1, nil
}

// GleicherSchluessel vergleicht zwei Klartext-Schlüssel (für die Bestätigung beim Einrichten).
func GleicherSchluessel(a, b string) bool {
	na, nb := NormalisiereSchluessel(a), NormalisiereSchluessel(b)
	return len(na) == schluesselLaenge && subtle.ConstantTimeCompare([]byte(na), []byte(nb)) == 1
}
