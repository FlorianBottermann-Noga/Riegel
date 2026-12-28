package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func TestDoHLinuxBefehlUndSkript(t *testing.T) {
	g := DoHGeraet{ID: "abc123", Name: "Laptop", Art: dohArtLinux, Token: "geheim_TOKEN-1"}
	s, err := dohLinuxSkript(dohTestName, 443, g)
	if err != nil {
		t.Fatal(err)
	}
	for _, muss := range []string{
		"ADRESSE='https://" + dohTestName + "/dns-query/geheim_TOKEN-1'",
		`"DnsOverHttpsMode": "secure"`, `"Fallback": false`, `"Locked": true`,
		"/usr/local/sbin/" + dohLinuxEntfernen,
	} {
		if !bytes.Contains(s, []byte(muss)) {
			t.Fatalf("Skript ohne %q", muss)
		}
	}
	if bytes.Contains(s, []byte("@ADRESSE@")) || bytes.Contains(s, []byte("@ENTFERNEN@")) || bytes.Contains(s, []byte("Laptop")) {
		t.Fatal("Platzhalter oder Gerätename im Skript")
	}
	// Nur sichere Zeichen gelangen ins Skript.
	for _, schlecht := range []DoHGeraet{{Token: "a'b"}, {Token: "a b"}, {Token: "$(id)"}, {Token: ""}} {
		if _, err := dohLinuxSkript(dohTestName, 443, schlecht); err == nil {
			t.Errorf("Token %q angenommen", schlecht.Token)
		}
	}
	if _, err := dohLinuxSkript("x'.duckdns.org", 443, g); err == nil {
		t.Error("unsicherer Name angenommen")
	}
	curl, wget := dohLinuxBefehle(dohLinuxAdresse(dohTestName, 443, "CODE"))
	if curl != "curl -fsSL https://"+dohTestName+"/linux/CODE | sudo sh" || wget != "wget -qO- https://"+dohTestName+"/linux/CODE | sudo sh" {
		t.Fatalf("Befehle: %q %q", curl, wget)
	}
}

func TestDoHLinuxSkriptNurFuerLinuxGeraete(t *testing.T) {
	sp, d, ios := dohTestUmgebung(t, false, 0)
	linux := DoHGeraet{ID: "geraet2", Name: "Laptop", Art: dohArtLinux, Token: "linux_TOKEN-2"}
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error { e.Geraete = append(e.Geraete, linux); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.AendereAnschluss(func(u *AnschlussEinstellung) error { u.Endpunkt = dohTestName; return nil }); err != nil {
		t.Fatal(err)
	}
	laden := func(pfad string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, pfad, nil)
		req.RemoteAddr = "203.0.113.50:40000"
		d.ServeHTTP(rec, req)
		return rec
	}
	code, _, err := d.ProfilCode(linux.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rec := laden(dohProfilPfad + code); rec.Code != http.StatusNotFound {
		t.Fatalf("Profil für Linux-Gerät: %d", rec.Code)
	}
	rec := laden(dohLinuxPfad + code)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") ||
		!strings.Contains(rec.Body.String(), "https://"+dohTestName+"/dns-query/"+linux.Token) {
		t.Fatalf("Skript: %d %v", rec.Code, rec.Header())
	}
	if s, ok := d.GeraetStand(linux.ID); !ok || s.Profil.IsZero() {
		t.Fatalf("Stand nach dem Laden: %+v", s)
	}
	iosCode, _, _ := d.ProfilCode(ios.ID)
	if rec := laden(dohLinuxPfad + iosCode); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), ios.Token) {
		t.Fatalf("Skript für iPhone: %d", rec.Code)
	}
	if rec := laden(dohLinuxPfad + "falsch"); rec.Code != http.StatusNotFound {
		t.Fatalf("falscher Code: %d", rec.Code)
	}
	// Der Code ist kurz genug zum Abtippen und verträgt Großbuchstaben.
	if !regexp.MustCompile(`^[a-hjkmnp-z2-9]{10}$`).MatchString(code) {
		t.Fatalf("Code: %q", code)
	}
	if rec := laden(dohLinuxPfad + strings.ToUpper(code)); rec.Code != 200 {
		t.Fatalf("Code in Großbuchstaben: %d", rec.Code)
	}
	gesehen := map[string]bool{}
	for range 200 {
		c, err := neuerDoHCode()
		if err != nil || len(c) != dohCodeZeichen || strings.ContainsAny(c, "il1o0") || gesehen[c] {
			t.Fatalf("Code %q: %v", c, err)
		}
		gesehen[c] = true
	}
}

// TestDoHLinuxSkriptRichtetBrowserEin führt das Skript mit allen vorhandenen Shells unter einem
// Testordner aus: Einrichten, Wiederholen und Zurücknehmen.
func TestDoHLinuxSkriptRichtetBrowserEin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Shell-Skript für Linux")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 fehlt")
	}
	g := DoHGeraet{ID: "abc123", Name: "Laptop", Art: dohArtLinux, Token: "geheim_TOKEN-1"}
	skript, err := dohLinuxSkript(dohTestName, 443, g)
	if err != nil {
		t.Fatal(err)
	}
	adresse := "https://" + dohTestName + "/dns-query/geheim_TOKEN-1"
	shells := 0
	for _, shell := range []string{"sh", "dash", "bash"} {
		pfad, err := exec.LookPath(shell)
		if err != nil {
			continue
		}
		shells++
		t.Run(shell, func(t *testing.T) {
			if out, err := exec.Command(pfad, "-n", "-c", string(skript)).CombinedOutput(); err != nil {
				t.Fatalf("Syntax: %v\n%s", err, out)
			}
			w := t.TempDir()
			leg := func(rel, inhalt string) {
				t.Helper()
				p := filepath.Join(w, rel)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if inhalt != "" {
					if err := os.WriteFile(p, []byte(inhalt), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			alt := "{\"policies\": {\"DisableTelemetry\": true}}\n"
			leg("etc/firefox/policies/policies.json", alt)
			leg("etc/chromium-browser/x", "")
			leg("var/snap/chromium/x", "")
			leg("usr/lib/firefox-esr/x", "")
			leg("var/lib/flatpak/app/org.mozilla.firefox/x86_64/stable/active/x", "")
			lauf := func(datei string, stdin []byte) string {
				t.Helper()
				var cmd *exec.Cmd
				if datei == "" {
					cmd = exec.Command(pfad)
					cmd.Stdin = bytes.NewReader(stdin)
				} else {
					cmd = exec.Command(pfad, datei)
				}
				cmd.Env = append(os.Environ(), "RIEGEL_WURZEL="+w)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s: %v\n%s", datei, err, out)
				}
				return string(out)
			}
			liesJSON := func(rel string) map[string]any {
				t.Helper()
				b, err := os.ReadFile(filepath.Join(w, rel))
				if err != nil {
					t.Fatal(err)
				}
				var m map[string]any
				if err := json.Unmarshal(b, &m); err != nil {
					t.Fatalf("%s: %v\n%s", rel, err, b)
				}
				return m
			}
			pruefe := func() {
				t.Helper()
				for _, rel := range []string{"etc/opt/chrome", "etc/chromium", "etc/brave", "etc/opt/edge", "etc/chromium-browser", "var/snap/chromium/current"} {
					m := liesJSON(rel + "/policies/managed/riegel.json")
					if m["DnsOverHttpsMode"] != "secure" || m["DnsOverHttpsTemplates"] != adresse {
						t.Fatalf("%s: %v", rel, m)
					}
					if i, err := os.Stat(filepath.Join(w, rel, "policies/managed/riegel.json")); err != nil || i.Mode().Perm() != 0o644 {
						t.Fatalf("%s: Rechte %v", rel, i.Mode())
					}
				}
				doh := map[string]any{"Enabled": true, "ProviderURL": adresse, "Locked": true, "Fallback": false}
				ff := liesJSON("etc/firefox/policies/policies.json")["policies"].(map[string]any)
				if ff["DisableTelemetry"] != true || !jsonGleich(ff["DNSOverHTTPS"], doh) {
					t.Fatalf("Firefox: %v", ff)
				}
				for _, rel := range []string{"etc/firefox-esr/policies/policies.json", "var/lib/flatpak/extension/org.mozilla.firefox.systemconfig/x86_64/stable/policies/policies.json"} {
					if p := liesJSON(rel)["policies"].(map[string]any); len(p) != 1 || !jsonGleich(p["DNSOverHTTPS"], doh) {
						t.Fatalf("%s: %v", rel, p)
					}
				}
				if b, err := os.ReadFile(filepath.Join(w, "var/lib/riegel/sicherung/_etc_firefox_policies_policies.json")); err != nil || string(b) != alt {
					t.Fatalf("Sicherung: %q %v", b, err)
				}
			}
			out := lauf("", skript)
			if !strings.Contains(out, "sudo "+dohLinuxEntfernen) || strings.Contains(out, "Achtung") {
				t.Fatalf("Ausgabe:\n%s", out)
			}
			pruefe()
			lauf("", skript) // Wiederholen: die Sicherung bleibt die ursprüngliche Datei
			pruefe()
			entfernen := filepath.Join(w, "usr/local/sbin", dohLinuxEntfernen)
			if i, err := os.Stat(entfernen); err != nil || i.Mode().Perm() != 0o755 {
				t.Fatalf("Befehl zum Zurücknehmen: %v", err)
			}
			lauf(entfernen, nil)
			if b, err := os.ReadFile(filepath.Join(w, "etc/firefox/policies/policies.json")); err != nil || string(b) != alt {
				t.Fatalf("Firefox nach dem Zurücknehmen: %q %v", b, err)
			}
			for _, rel := range []string{"etc/opt/chrome/policies/managed/riegel.json", "etc/firefox-esr/policies/policies.json",
				"var/lib/flatpak/extension/org.mozilla.firefox.systemconfig/x86_64/stable/policies/policies.json", "var/lib/riegel", "usr/local/sbin/" + dohLinuxEntfernen} {
				if _, err := os.Stat(filepath.Join(w, rel)); !os.IsNotExist(err) {
					t.Fatalf("%s nach dem Zurücknehmen: %v", rel, err)
				}
			}
		})
	}
	if shells == 0 {
		t.Skip("keine Shell gefunden")
	}
}

// Eine kaputte policies.json bleibt unverändert; das Skript meldet den Fehler.
func TestDoHLinuxSkriptLaesstKaputteFirefoxDateiStehen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Shell-Skript für Linux")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh fehlt")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 fehlt")
	}
	skript, err := dohLinuxSkript(dohTestName, 443, DoHGeraet{Token: "geheim_TOKEN-1"})
	if err != nil {
		t.Fatal(err)
	}
	w := t.TempDir()
	ff := filepath.Join(w, "etc/firefox/policies/policies.json")
	if err := os.MkdirAll(filepath.Dir(ff), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ff, []byte("{kaputt"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh)
	cmd.Stdin = bytes.NewReader(skript)
	cmd.Env = append(os.Environ(), "RIEGEL_WURZEL="+w)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "ließ sich nicht ergänzen") {
		t.Fatalf("erwartet Fehler: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(ff); string(b) != "{kaputt" {
		t.Fatalf("Firefox-Datei verändert: %q", b)
	}
	if _, err := os.Stat(filepath.Join(w, "etc/opt/chrome/policies/managed/riegel.json")); err != nil {
		t.Fatalf("Chrome trotzdem eingerichtet: %v", err)
	}
}

func jsonGleich(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}
