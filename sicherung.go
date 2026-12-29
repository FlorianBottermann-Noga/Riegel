package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

// Sicherung als Datei: alle Daten von Riegel in einer Datei, die man in der Oberfläche
// herunterlädt und auf einem anderen oder neu eingerichteten Rechner wieder hochlädt.
//
// Aufbau: eine Zeile JSON (sicherungKopf), danach ein gepacktes tar-Archiv, verschlüsselt mit
// AES-256-GCM. Schlüssel und Nonce leitet Argon2id aus dem Passwort und einem zufälligen Salz ab;
// jede Sicherung hat ein eigenes Salz. Die Kopfzeile ist mitgeprüft. Verschlüsselt ist sie, weil
// sie Zugänge und geheime Adressen enthält und leicht in einem fremden Ordner landet.
//
// Übernehmen geschieht in zwei Schritten: legeUebernahmeBereit prüft alles und legt die Daten
// neben die bisherigen, vollendeUebernahme tauscht sie beim nächsten Start aus. So schreibt kein
// laufender Teil von Riegel mehr in die alten Daten, und ein Stromausfall lässt nichts halb.

const (
	sicherungFormat = 1
	// maxSicherung begrenzt die Datei, maxSicherungOffen ihren entpackten Inhalt.
	maxSicherung      = 64 << 20
	maxSicherungOffen = 512 << 20
	maxSicherungKopf  = 1 << 10

	uebernahmeOrdner = "uebernahme"
	uebernahmeTemp   = ".uebernahme-*"
	kopplungDatei    = "lokal-agent.json"
)

var (
	errSicherungPasswort  = errors.New("Das Passwort passt nicht zu dieser Sicherung, oder die Datei ist beschädigt.")
	errSicherungUngueltig = errors.New("Das ist keine Sicherung von Riegel, oder die Datei ist beschädigt.")
	errSicherungZuGross   = errors.New("Die Sicherung ist zu groß für eine Datei. Nimm den Weg über den USB-Stick, siehe Anleitung.")
)

type sicherungKopf struct {
	Format   int       `json:"riegel_sicherung"`
	Version  string    `json:"version"`
	Erstellt time.Time `json:"erstellt"`
	Salz     []byte    `json:"salz"`
}

func sicherungAEAD(passwort string, salz []byte) (cipher.AEAD, []byte, error) {
	const schluessel, nonce = 32, 12
	k := argon2.IDKey([]byte(passwort), salz, argonZeit, argonSpeicher, argonThreads, schluessel+nonce)
	block, err := aes.NewCipher(k[:schluessel])
	if err != nil {
		return nil, nil, err
	}
	a, err := cipher.NewGCM(block)
	return a, k[schluessel:], err
}

// sicherungErlaubt nennt die Dateien, die zu einer Sicherung gehören. Alles andere lehnt das
// Übernehmen ab; damit kann auch kein Name aus dem Datenordner herausführen.
func sicherungErlaubt(name string) bool {
	if name == "sainfra.json" || name == kopplungDatei {
		return true
	}
	tag, ok := strings.CutPrefix(name, "verlauf/")
	return ok && verlaufDateiMuster.MatchString(tag)
}

// abbild liefert den gespeicherten Zustand ohne die Anmeldungen dieses Rechners.
func (s *Speicher) abbild() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	z := s.z
	z.Sitzungen = nil
	return json.MarshalIndent(z, "", "  ")
}

// begrenzt bricht ab, sobald mehr als rest Bytes geschrieben würden.
type begrenzt struct {
	bytes.Buffer
	rest int
}

func (b *begrenzt) Write(p []byte) (int, error) {
	if b.rest -= len(p); b.rest < 0 {
		return 0, errSicherungZuGross
	}
	return b.Buffer.Write(p)
}

// ErstelleSicherung packt Einstellungen, Sperren, Geräte und Verlauf in eine verschlüsselte Datei.
func ErstelleSicherung(sp *Speicher, v *Verlauf, passwort string, jetzt time.Time) ([]byte, error) {
	inhalt := &begrenzt{rest: maxSicherung - maxSicherungKopf - 64}
	gz := gzip.NewWriter(inhalt)
	tw := tar.NewWriter(gz)
	offen := int64(0)
	dazu := func(name string, daten []byte) error {
		if offen += int64(len(daten)); offen > maxSicherungOffen {
			return errSicherungZuGross
		}
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o600, Size: int64(len(daten)), ModTime: jetzt}); err != nil {
			return err
		}
		_, err := tw.Write(daten)
		return err
	}
	zustand, err := sp.abbild()
	if err != nil {
		return nil, err
	}
	if err := dazu("sainfra.json", zustand); err != nil {
		return nil, err
	}
	// Mit der Kopplung bleibt die Durchsetzung auf dem Rechner dieselbe; ohne sie legt Riegel eine neue an.
	switch b, err := os.ReadFile(filepath.Join(sp.Ordner(), kopplungDatei)); {
	case err == nil:
		if err := dazu(kopplungDatei, b); err != nil {
			return nil, err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	if v != nil {
		if err := v.jedeDatei(func(name string, daten []byte) error { return dazu("verlauf/"+name, daten) }); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}

	k := sicherungKopf{Format: sicherungFormat, Version: version, Erstellt: jetzt.UTC().Truncate(time.Second), Salz: make([]byte, 16)}
	if _, err := rand.Read(k.Salz); err != nil {
		return nil, err
	}
	kopf, err := json.Marshal(k)
	if err != nil {
		return nil, err
	}
	kopf = append(kopf, '\n')
	aead, nonce, err := sicherungAEAD(passwort, k.Salz)
	if err != nil {
		return nil, err
	}
	return aead.Seal(bytes.Clone(kopf), nonce, inhalt.Bytes(), kopf), nil
}

// jedeDatei schreibt die offenen Besuche weg und reicht jede Datei des Verlaufs weiter. Solange
// ändert Riegel nichts am Verlauf.
func (v *Verlauf) jedeDatei(fn func(name string, daten []byte) error) error {
	v.Sichern()
	v.dateiMu.Lock()
	defer v.dateiMu.Unlock()
	tage, err := v.dateien()
	if err != nil {
		return err
	}
	for _, tag := range tage {
		for _, pfad := range []string{v.datei(tag), v.aktivDatei(tag)} {
			daten, err := os.ReadFile(pfad)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err == nil {
				err = fn(filepath.Base(pfad), daten)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// oeffneSicherung prüft Kopf und Passwort und liefert das gepackte Archiv.
func oeffneSicherung(datei []byte, passwort string) (sicherungKopf, []byte, error) {
	var k sicherungKopf
	ende := bytes.IndexByte(datei[:min(len(datei), maxSicherungKopf)], '\n')
	if ende < 0 || json.Unmarshal(datei[:ende], &k) != nil || k.Format < 1 {
		return k, nil, errSicherungUngueltig
	}
	// Eine ältere Version kennt neuere Einstellungen nicht und verlöre sie beim ersten Speichern.
	if k.Format > sicherungFormat || versionNeuer(k.Version, version) {
		return k, nil, fmt.Errorf("Die Sicherung stammt aus Riegel %.20s, installiert ist %s. Bitte zuerst Riegel aktualisieren.", k.Version, version)
	}
	if len(k.Salz) != 16 {
		return k, nil, errSicherungUngueltig
	}
	aead, nonce, err := sicherungAEAD(passwort, k.Salz)
	if err != nil {
		return k, nil, err
	}
	inhalt, err := aead.Open(nil, nonce, datei[ende+1:], datei[:ende+1])
	if err != nil {
		return k, nil, errSicherungPasswort
	}
	return k, inhalt, nil
}

// versionNeuer vergleicht Versionen wie 5.10.1; Zusätze wie „-dev“ zählen nicht.
func versionNeuer(a, b string) bool {
	teile := func(v string) (t [3]int) {
		v, _, _ = strings.Cut(v, "-")
		for i, s := range strings.SplitN(v, ".", 3) {
			t[i], _ = strconv.Atoi(s)
		}
		return t
	}
	x, y := teile(a), teile(b)
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

// legeUebernahmeBereit prüft eine Sicherung und legt ihre Daten in den Ordner „uebernahme“ neben
// die bisherigen. Bis zum nächsten Start gilt weiter der bisherige Stand; bei einem Fehler ändert
// sich nichts.
func legeUebernahmeBereit(sp *Speicher, datei []byte, passwort string) error {
	_, inhalt, err := oeffneSicherung(datei, passwort)
	if err != nil {
		return err
	}
	ordner, err := os.MkdirTemp(sp.Ordner(), uebernahmeTemp)
	if err != nil {
		return err
	}
	defer os.RemoveAll(ordner)
	if err := os.Mkdir(filepath.Join(ordner, "verlauf"), 0o700); err != nil {
		return err
	}
	if err := entpackeSicherung(inhalt, ordner); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(ordner, "sainfra.json")); err != nil {
		return errSicherungUngueltig
	}
	// Derselbe Weg wie beim Start: Was hier lädt, lädt auch danach.
	neu, err := LadeSpeicher(ordner)
	if err != nil {
		return fmt.Errorf("Riegel kann mit dieser Sicherung nicht starten: %w", err)
	}
	if k, ok := neu.Konto(); !ok || k.LokalerStart || !neu.Eingerichtet() {
		return errSicherungUngueltig
	}
	if err := neu.bereiteUebernahmeVor(sp.Stand()); err != nil {
		return err
	}
	ziel := filepath.Join(sp.Ordner(), uebernahmeOrdner)
	if err := os.RemoveAll(ziel); err != nil {
		return err
	}
	return os.Rename(ordner, ziel)
}

func entpackeSicherung(inhalt []byte, ordner string) error {
	gz, err := gzip.NewReader(bytes.NewReader(inhalt))
	if err != nil {
		return errSicherungUngueltig
	}
	grenze := &io.LimitedReader{R: gz, N: maxSicherungOffen + 16<<20} // dazu die Kopfblöcke des Archivs
	tr := tar.NewReader(bufio.NewReader(grenze))
	gesehen := map[string]bool{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil || h.Typeflag != tar.TypeReg || !sicherungErlaubt(h.Name) || gesehen[h.Name] {
			return errSicherungUngueltig
		}
		gesehen[h.Name] = true
		f, err := os.OpenFile(filepath.Join(ordner, filepath.FromSlash(h.Name)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		n, err := io.Copy(f, tr)
		if err == nil && n != h.Size {
			err = errSicherungUngueltig
		}
		if err == nil {
			err = f.Sync()
		}
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
	}
}

// bereiteUebernahmeVor beendet alle Anmeldungen und zählt den Stand über den bisherigen hinaus:
// Die Durchsetzung auf diesem Rechner nimmt keine Sperrliste an, die älter ist als ihre letzte.
func (s *Speicher) bereiteUebernahmeVor(bisher uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.z.Sitzungen = nil
	s.z.Stand = max(s.z.Stand, bisher) + 1
	return s.sichern()
}

// vollendeUebernahme tauscht die Daten gegen eine bereitgelegte Sicherung aus. Sie läuft beim
// Start, bevor Riegel seine Daten lädt. Jeder Schritt verschiebt einen Teil; nach einem Abbruch
// macht der nächste Start mit dem Rest weiter. sainfra.json kommt zuletzt.
func vollendeUebernahme(daten string) (bool, error) {
	reste, _ := filepath.Glob(filepath.Join(daten, uebernahmeTemp))
	for _, r := range reste {
		_ = os.RemoveAll(r)
	}
	von := filepath.Join(daten, uebernahmeOrdner)
	if _, err := os.Stat(von); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	for _, name := range []string{"verlauf", kopplungDatei, "sainfra.json"} {
		quelle, ziel := filepath.Join(von, name), filepath.Join(daten, name)
		if _, err := os.Stat(quelle); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return false, err
		}
		if name == "verlauf" {
			if err := os.RemoveAll(ziel); err != nil {
				return false, err
			}
		}
		if err := os.Rename(quelle, ziel); err != nil {
			return false, err
		}
	}
	return true, os.RemoveAll(von)
}
