package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	markeAnfang = "# >>> SlowAutomatics Infrastructure – automatisch verwaltet, bitte nicht von Hand ändern"
	markeEnde   = "# <<< SlowAutomatics Infrastructure"
	// Abschnitte früherer Riegel-Versionen werden beim nächsten Schreiben ersetzt.
	altMarkeAnfang = "# >>> Riegel"
	altMarkeEnde   = "# <<< Riegel"
)

func istAbschnittAnfang(zeile string) bool {
	z := strings.TrimSpace(zeile)
	return strings.HasPrefix(z, "# >>> SlowAutomatics Infrastructure") || strings.HasPrefix(z, altMarkeAnfang)
}

func istAbschnittEnde(zeile string) bool {
	z := strings.TrimSpace(zeile)
	return strings.HasPrefix(z, markeEnde) || strings.HasPrefix(z, altMarkeEnde)
}

// istEigeneHostsZeile erkennt eine Zeile, wie MischeHosts sie schreibt: „0.0.0.0 name“ oder
// „:: name“.
func istEigeneHostsZeile(zeile string) bool {
	f := strings.Fields(zeile)
	return len(f) == 2 && (f[0] == "0.0.0.0" || f[0] == "::")
}

func standardHostsDatei() string {
	if runtime.GOOS == "windows" {
		root := os.Getenv("SystemRoot")
		if root == "" {
			root = `C:\Windows`
		}
		return filepath.Join(root, "System32", "drivers", "etc", "hosts")
	}
	return "/etc/hosts"
}

// MischeHosts ersetzt den Abschnitt von Riegel in einer Hosts-Datei und lässt alles andere unverändert.
// Hosts-Dateien bilden nur explizit gelieferte Hosts ab; Domainbäume bleiben teilweise.
func MischeHosts(alt string, domains []string) string {
	nl := "\n"
	if strings.Contains(alt, "\r\n") || (alt == "" && runtime.GOOS == "windows") {
		nl = "\r\n"
	}
	zeilen := strings.Split(strings.ReplaceAll(alt, "\r\n", "\n"), "\n")
	behalten := make([]string, 0, len(zeilen))
	for i := 0; i < len(zeilen); i++ {
		if !istAbschnittAnfang(zeilen[i]) {
			behalten = append(behalten, zeilen[i])
			continue
		}
		ende := -1
		for j := i + 1; j < len(zeilen) && !istAbschnittAnfang(zeilen[j]); j++ {
			if istAbschnittEnde(zeilen[j]) {
				ende = j
				break
			}
		}
		if ende < 0 {
			// Die Endmarke fehlt, etwa nach einer Änderung von Hand. Riegel verwirft dann die
			// Anfangsmarke und die direkt folgenden Zeilen, die so aussehen, wie Riegel sie
			// schreibt. Sonst blieben diese Websites auf diesem Rechner für immer gesperrt.
			// Ab der ersten anderen Zeile bleibt alles stehen.
			ende = i
			for ende+1 < len(zeilen) && istEigeneHostsZeile(zeilen[ende+1]) {
				ende++
			}
		}
		i = ende
	}
	// Leerzeilen am Ende entfernen, damit sich nichts aufstaut.
	for len(behalten) > 0 && strings.TrimSpace(behalten[len(behalten)-1]) == "" {
		behalten = behalten[:len(behalten)-1]
	}
	var b strings.Builder
	for _, z := range behalten {
		b.WriteString(z + nl)
	}
	if len(domains) > 0 {
		if len(behalten) > 0 {
			b.WriteString(nl)
		}
		b.WriteString(markeAnfang + nl)
		for _, name := range domains {
			b.WriteString("0.0.0.0 " + name + nl)
			b.WriteString(":: " + name + nl)
		}
		b.WriteString(markeEnde + nl)
	}
	return b.String()
}

// hostsHatAbschnitt meldet, ob die Hosts-Datei einen eigenen (oder alten Riegel-)Abschnitt enthält.
// So bleibt eine fremde Hosts-Datei unangetastet, solange nichts zu schreiben oder zu entfernen ist.
func hostsHatAbschnitt(pfad string) bool {
	b, err := os.ReadFile(pfad)
	if err != nil {
		return false
	}
	for _, z := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if istAbschnittAnfang(z) {
			return true
		}
	}
	return false
}

// WendeAufHostsAn schreibt die Domains in die Hosts-Datei, falls sich etwas geändert hat.
func WendeAufHostsAn(pfad string, domains []string) (bool, error) {
	altBytes, err := os.ReadFile(pfad)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	alt := string(altBytes)
	neu := MischeHosts(alt, domains)
	if neu == alt {
		return false, nil
	}
	// Einmalige Sicherung des Originals.
	sicherung := pfad + ".sainfra-sicherung"
	if _, err := os.Stat(sicherung); errors.Is(err, os.ErrNotExist) && len(altBytes) > 0 {
		_ = os.WriteFile(sicherung, altBytes, 0o644)
	}
	// Direkt in die bestehende Datei schreiben: Rechte und ACLs bleiben erhalten.
	if err := os.WriteFile(pfad, []byte(neu), 0o644); err != nil {
		return false, err
	}
	leereDNSCache()
	return true, nil
}

func leereDNSCache() {
	var cmds [][]string
	switch runtime.GOOS {
	case "windows":
		cmds = [][]string{{"ipconfig", "/flushdns"}}
	case "darwin":
		cmds = [][]string{{"dscacheutil", "-flushcache"}, {"killall", "-HUP", "mDNSResponder"}}
	case "linux":
		cmds = [][]string{{"resolvectl", "flush-caches"}}
	}
	for _, c := range cmds {
		_ = exec.Command(c[0], c[1:]...).Run()
	}
}

// Kennung ist ein kurzer, lesbarer Fingerabdruck des Zentralen-Schlüssels.
func Kennung(zentraleB64 string) string {
	pub, _ := base64.StdEncoding.DecodeString(zentraleB64)
	h := sha256.Sum256(pub)
	x := strings.ToUpper(hex.EncodeToString(h[:6]))
	return x[0:4] + "-" + x[4:8] + "-" + x[8:12]
}
