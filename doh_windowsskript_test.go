package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDoHWindowsBefehlUndSkript(t *testing.T) {
	g := DoHGeraet{ID: "abc123", Name: "PC Tochter", Art: dohArtWindows, Token: "geheim_TOKEN-1"}
	s, err := dohWindowsSkript(dohTestName, 443, g)
	if err != nil {
		t.Fatal(err)
	}
	for _, muss := range []string{
		"$adresse = 'https://" + dohTestName + "/dns-query/geheim_TOKEN-1'",
		`SOFTWARE\Policies\Microsoft\Edge`, `SOFTWARE\Policies\Google\Chrome`, `SOFTWARE\Policies\BraveSoftware\Brave`,
		`SOFTWARE\Policies\Mozilla\Firefox\DNSOverHTTPS`, "'DnsOverHttpsMode' 'String' 'secure'", "'Fallback' 'DWord' 0",
		"Uninstall\\RiegelBrowser", dohWindowsName, "Start-Process powershell.exe -Verb RunAs",
	} {
		if !bytes.Contains(s, []byte(muss)) {
			t.Fatalf("Skript ohne %q", muss)
		}
	}
	if bytes.Contains(s, []byte("@ADRESSE@")) || bytes.Contains(s, []byte("@ENTFERNEN")) || bytes.Contains(s, []byte("@NAME@")) ||
		bytes.Contains(s, []byte("PC Tochter")) {
		t.Fatal("Platzhalter oder Gerätename im Skript")
	}
	// Windows-Zeilenenden, und das eingebettete Skript endet vor der Zeile mit '@.
	if bytes.Count(s, []byte("\n")) != bytes.Count(s, []byte("\r\n")) || !bytes.Contains(s, []byte("neu starten.'\r\n'@, $utf8)")) {
		t.Fatal("Zeilenenden oder eingebettetes Skript stimmen nicht")
	}
	for _, schlecht := range []DoHGeraet{{Token: "a'b"}, {Token: "a b"}, {Token: "$(id)"}, {Token: ""}} {
		if _, err := dohWindowsSkript(dohTestName, 443, schlecht); err == nil {
			t.Errorf("Token %q angenommen", schlecht.Token)
		}
	}
	if b := dohWindowsBefehl(dohWindowsAdresse(dohTestName, 443, "CODE")); b != "[Net.ServicePointManager]::SecurityProtocol='Tls12'; irm https://"+dohTestName+"/windows/CODE | iex" {
		t.Fatalf("Befehl: %q", b)
	}
}

func TestDoHWindowsSkriptNurFuerWindowsGeraete(t *testing.T) {
	sp, d, ios := dohTestUmgebung(t, false, 0)
	pc := DoHGeraet{ID: "geraet2", Name: "PC", Art: dohArtWindows, Token: "windows_TOKEN-2"}
	linux := DoHGeraet{ID: "geraet3", Name: "Laptop", Art: dohArtLinux, Token: "linux_TOKEN-3"}
	if _, err := sp.AendereDoH(func(e *DoHEinstellung) error { e.Geraete = append(e.Geraete, pc, linux); return nil }); err != nil {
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
	code, _, err := d.ProfilCode(pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, falsch := range []string{dohProfilPfad, dohLinuxPfad} {
		if rec := laden(falsch + code); rec.Code != http.StatusNotFound {
			t.Fatalf("%s für Windows-Gerät: %d", falsch, rec.Code)
		}
	}
	rec := laden(dohWindowsPfad + strings.ToUpper(code))
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain; charset=utf-8") ||
		!strings.Contains(rec.Body.String(), "https://"+dohTestName+"/dns-query/"+pc.Token) {
		t.Fatalf("Skript: %d %v", rec.Code, rec.Header())
	}
	if s, ok := d.GeraetStand(pc.ID); !ok || s.Profil.IsZero() {
		t.Fatalf("Stand nach dem Laden: %+v", s)
	}
	for _, g := range []DoHGeraet{ios, linux} {
		c, _, _ := d.ProfilCode(g.ID)
		if rec := laden(dohWindowsPfad + c); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), g.Token) {
			t.Fatalf("Windows-Skript für %s: %d", g.Name, rec.Code)
		}
	}
}

// powershell führt einen Befehl in Windows PowerShell 5.1 aus, mit UTF-8 auf der Konsole.
func powershell(t *testing.T, env []string, befehl string) string {
	t.Helper()
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-Command", "[Console]::OutputEncoding = [Text.Encoding]::UTF8; "+befehl)
	// Ohne PSModulePath: Aus PowerShell 7 geerbt, lädt Windows PowerShell 5.1 sonst falsche Module.
	for _, e := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(e), "PSMODULEPATH=") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, env...)
	aus, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("PowerShell: %v\n%s", err, aus)
	}
	return string(aus)
}

// TestDoHWindowsSkriptRichtetBrowserEin lädt das Skript wie am echten PC mit „irm … | iex“ und
// schreibt in einen Testzweig unter HKCU: Einrichten, Wiederholen und Zurücknehmen.
func TestDoHWindowsSkriptRichtetBrowserEin(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("PowerShell-Skript für Windows")
	}
	g := DoHGeraet{ID: "abc123", Name: "PC", Art: dohArtWindows, Token: "geheim_TOKEN-1"}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if err := schreibeWindowsSkript(rw, dohTestName, 443, g); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	adresse := "https://" + dohTestName + "/dns-query/geheim_TOKEN-1"
	reg := fmt.Sprintf(`HKCU:\Software\RiegelTest-%d-%d`, os.Getpid(), time.Now().UnixNano())
	daten := filepath.Join(t.TempDir(), "Browser")
	env := []string{"RIEGEL_TEST_REG=" + reg, "RIEGEL_TEST_DATEN=" + daten}
	t.Cleanup(func() {
		_ = exec.Command("powershell.exe", "-NoProfile", "-Command", "Remove-Item -LiteralPath '"+reg+"' -Recurse -Force -ErrorAction SilentlyContinue").Run()
	})

	// Vorher gesetzte Werte, die das Zurücknehmen wiederherstellen bzw. stehen lassen muss.
	powershell(t, env, `$r = $env:RIEGEL_TEST_REG
New-Item -Path "$r\SOFTWARE\Policies\Google\Chrome" -Force | Out-Null
New-ItemProperty -LiteralPath "$r\SOFTWARE\Policies\Google\Chrome" -Name DnsOverHttpsMode -PropertyType String -Value off | Out-Null
New-Item -Path "$r\SOFTWARE\Policies\Microsoft\Edge" -Force | Out-Null
New-ItemProperty -LiteralPath "$r\SOFTWARE\Policies\Microsoft\Edge" -Name HomepageLocation -PropertyType String -Value 'https://example.org/' | Out-Null`)

	lies := func() map[string]map[string]string {
		t.Helper()
		aus := powershell(t, env, `$r = $env:RIEGEL_TEST_REG
$e = [ordered]@{}
foreach ($p in 'SOFTWARE\Policies\Microsoft\Edge', 'SOFTWARE\Policies\Google\Chrome', 'SOFTWARE\Policies\BraveSoftware\Brave', 'SOFTWARE\Policies\Chromium', 'SOFTWARE\Policies\Mozilla\Firefox\DNSOverHTTPS', 'SOFTWARE\Policies\Mozilla', 'SOFTWARE\Policies\BraveSoftware', 'SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\RiegelBrowser') {
	if (Test-Path -LiteralPath "$r\$p") {
		$k = Get-Item -LiteralPath "$r\$p"
		$v = [ordered]@{}
		foreach ($n in $k.GetValueNames()) { $v[$n] = [string]$k.GetValue($n) }
		$e[$p] = $v
	}
}
$e | ConvertTo-Json -Depth 4 -Compress`)
		var stand map[string]map[string]string
		if err := json.Unmarshal([]byte(strings.TrimSpace(aus)), &stand); err != nil {
			t.Fatalf("Registry lesen: %v\n%s", err, aus)
		}
		return stand
	}

	for lauf := 1; lauf <= 2; lauf++ {
		aus := powershell(t, env, dohWindowsBefehl(srv.URL+"/windows/code"))
		if !strings.Contains(aus, "fragen Namen jetzt bei Riegel zu Hause nach") || !strings.Contains(aus, "Zurücknehmen: Einstellungen › Apps › „"+dohWindowsName+"“") {
			t.Fatalf("Lauf %d, Ausgabe:\n%s", lauf, aus)
		}
		st := lies()
		for _, p := range []string{`SOFTWARE\Policies\Microsoft\Edge`, `SOFTWARE\Policies\Google\Chrome`, `SOFTWARE\Policies\BraveSoftware\Brave`, `SOFTWARE\Policies\Chromium`} {
			if st[p]["DnsOverHttpsMode"] != "secure" || st[p]["DnsOverHttpsTemplates"] != adresse {
				t.Fatalf("Lauf %d, %s: %v", lauf, p, st[p])
			}
		}
		ff := st[`SOFTWARE\Policies\Mozilla\Firefox\DNSOverHTTPS`]
		if ff["Enabled"] != "1" || ff["Locked"] != "1" || ff["Fallback"] != "0" || ff["ProviderURL"] != adresse {
			t.Fatalf("Lauf %d, Firefox: %v", lauf, ff)
		}
		app := st[`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\RiegelBrowser`]
		if app["DisplayName"] != dohWindowsName || !strings.Contains(app["UninstallString"], filepath.Join(daten, "entfernen.ps1")) {
			t.Fatalf("Lauf %d, Apps-Eintrag: %v", lauf, app)
		}
		if st[`SOFTWARE\Policies\Microsoft\Edge`]["HomepageLocation"] != "https://example.org/" {
			t.Fatalf("Lauf %d: fremder Edge-Wert verändert", lauf)
		}
	}
	if aus := powershell(t, env, "(Get-Acl -LiteralPath $env:RIEGEL_TEST_DATEN).AreAccessRulesProtected"); strings.TrimSpace(aus) != "True" {
		t.Fatalf("Ordnerrechte erben noch: %q", aus)
	}
	skript, err := os.ReadFile(filepath.Join(daten, "entfernen.ps1"))
	if err != nil || !bytes.HasPrefix(skript, []byte("\xef\xbb\xbf")) {
		t.Fatalf("entfernen.ps1 ohne UTF-8-BOM: %v", err)
	}

	aus := powershell(t, env, `& (Join-Path $env:RIEGEL_TEST_DATEN 'entfernen.ps1')`)
	if !strings.Contains(aus, "wieder ohne Riegel") {
		t.Fatalf("Zurücknehmen, Ausgabe:\n%s", aus)
	}
	st := lies()
	want := map[string]map[string]string{
		`SOFTWARE\Policies\Microsoft\Edge`: {"HomepageLocation": "https://example.org/"},
		`SOFTWARE\Policies\Google\Chrome`:  {"DnsOverHttpsMode": "off"},
	}
	if !jsonGleich(st, want) {
		t.Fatalf("nach dem Zurücknehmen: %v", st)
	}
	if _, err := os.Stat(daten); !os.IsNotExist(err) {
		t.Fatalf("Datenordner nicht entfernt: %v", err)
	}
}

// TestDoHWindowsSkriptFruehererOrdner: Riegel bis 5.1 legte stand.json unter ProgramData ab, wo
// jeder Benutzer Ordner anlegen kann. Das Skript übernimmt sie nur aus einem abgesicherten Ordner.
func TestDoHWindowsSkriptFruehererOrdner(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("PowerShell-Skript für Windows")
	}
	g := DoHGeraet{ID: "abc123", Name: "PC", Art: dohArtWindows, Token: "geheim_TOKEN-1"}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if err := schreibeWindowsSkript(rw, dohTestName, 443, g); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	reg := fmt.Sprintf(`HKCU:\Software\RiegelTest-%d-%d`, os.Getpid(), time.Now().UnixNano())
	t.Cleanup(func() {
		_ = exec.Command("powershell.exe", "-NoProfile", "-Command", "Remove-Item -LiteralPath '"+reg+"' -Recurse -Force -ErrorAction SilentlyContinue").Run()
	})
	basis := t.TempDir()
	daten := filepath.Join(basis, "Programme", "Riegel Browser")
	wert := func(env []string, pfad, name string) string {
		t.Helper()
		return strings.TrimSpace(powershell(t, env, `(Get-ItemProperty -LiteralPath "$env:RIEGEL_TEST_REG\`+pfad+`" -ErrorAction SilentlyContinue).`+name))
	}
	// Legt den früheren Ordner mit einer stand.json an, die beim Zurücknehmen alt wiederherstellen soll.
	frueherAnlegen := func(env []string, pfad, name, alt string, abgesichert bool) {
		t.Helper()
		skript := `$r = $env:RIEGEL_TEST_REG
New-Item -Path "$r\` + pfad + `" -Force | Out-Null
New-ItemProperty -LiteralPath "$r\` + pfad + `" -Name ` + name + ` -PropertyType String -Value 'vorher' -Force | Out-Null
$f = $env:RIEGEL_TEST_FRUEHER
New-Item -ItemType Directory -Path $f -Force | Out-Null
'{"Werte":[{"Pfad":"` + strings.ReplaceAll(pfad, `\`, `\\`) + `","Name":"` + name + `","War":true,"Art":"String","Wert":"` + alt + `"}],"Schluessel":[]}' | Set-Content -LiteralPath (Join-Path $f 'stand.json') -Encoding UTF8`
		if abgesichert {
			skript += "\n& icacls.exe $f /inheritance:r /grant:r '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-545:(OI)(CI)RX' | Out-Null"
		}
		powershell(t, env, skript)
	}
	einrichtenUndZuruecknehmen := func(env []string) {
		t.Helper()
		if aus := powershell(t, env, dohWindowsBefehl(srv.URL+"/windows/code")); !strings.Contains(aus, "fragen Namen jetzt bei Riegel zu Hause nach") {
			t.Fatalf("Einrichten, Ausgabe:\n%s", aus)
		}
		if aus := powershell(t, env, `& (Join-Path $env:RIEGEL_TEST_DATEN 'entfernen.ps1')`); !strings.Contains(aus, "wieder ohne Riegel") {
			t.Fatalf("Zurücknehmen, Ausgabe:\n%s", aus)
		}
	}

	// Abgesichert, wie ihn Riegel 5.1 hinterließ: stand.json gilt weiter, der Ordner verschwindet.
	frueher := filepath.Join(basis, "ProgramData", "Riegel", "Browser")
	env := []string{"RIEGEL_TEST_REG=" + reg, "RIEGEL_TEST_DATEN=" + daten, "RIEGEL_TEST_FRUEHER=" + frueher}
	frueherAnlegen(env, `SOFTWARE\Policies\Google\Chrome`, "DnsOverHttpsMode", "off", true)
	einrichtenUndZuruecknehmen(env)
	if w := wert(env, `SOFTWARE\Policies\Google\Chrome`, "DnsOverHttpsMode"); w != "off" {
		t.Fatalf("Wert aus dem abgesicherten früheren Ordner nicht wiederhergestellt: %q", w)
	}
	if _, err := os.Stat(filepath.Dir(frueher)); !os.IsNotExist(err) {
		t.Fatalf("früherer Ordner nicht entfernt: %v", err)
	}

	// Von irgendwem angelegt, mit geerbten Rechten: stand.json gilt nicht, der Ordner bleibt unberührt.
	fremd := filepath.Join(basis, "ProgramData2", "Riegel", "Browser")
	env = []string{"RIEGEL_TEST_REG=" + reg, "RIEGEL_TEST_DATEN=" + daten, "RIEGEL_TEST_FRUEHER=" + fremd}
	frueherAnlegen(env, `SOFTWARE\Policies\Microsoft\Edge`, "HomepageLocation", "https://boese.example/", false)
	einrichtenUndZuruecknehmen(env)
	if w := wert(env, `SOFTWARE\Policies\Microsoft\Edge`, "HomepageLocation"); w != "vorher" {
		t.Fatalf("Wert aus einem fremden Ordner übernommen: %q", w)
	}
	if _, err := os.Stat(filepath.Join(fremd, "stand.json")); err != nil {
		t.Fatalf("fremder Ordner verändert: %v", err)
	}
}
