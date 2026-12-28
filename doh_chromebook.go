package main

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"html"
	"net/http"
	"strings"
)

// Ein Chromebook bekommt weder Profil noch Skript: ChromeOS bringt die Einstellung „Sicheres DNS
// verwenden“ selbst mit. Unter /c/<Code> zeigt Riegel kurzzeitig eine schlichte Seite mit der
// geheimen Adresse des Geräts zum Kopieren und den Schritten in den Einstellungen. Festsetzen lässt
// sich die Einstellung auf einem privaten Chromebook nicht; das kann nur die Geräteverwaltung von
// Google.

// dohChromebookAdresse ist der kurzlebige Link, den man am Chromebook in Chrome eingibt.
func dohChromebookAdresse(host string, port int, code string) string {
	return dohBasis(host, port) + dohChromebookPfad + code
}

func cspHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return "'sha256-" + base64.StdEncoding.EncodeToString(h[:]) + "'"
}

// dohSeiteCSP erlaubt nur das eingebettete Stylesheet und Skript der Einrichtungsseiten für
// Chromebook und Android.
var dohSeiteCSP = "default-src 'none'; style-src " + cspHash(dohSeiteStil) + "; script-src " + cspHash(dohSeiteSkript) +
	"; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// dohChromebookSeite erzeugt die Seite für genau ein Chromebook.
func dohChromebookSeite(host string, port int, g DoHGeraet) ([]byte, error) {
	adresse := dohAdresse(host, port, g)
	if !reSichereDoHAdresse.MatchString(adresse) {
		return nil, errors.New("unerwartete Adresse")
	}
	s := strings.ReplaceAll(dohChromebookVorlage, "@ADRESSE@", adresse)
	s = strings.ReplaceAll(s, "@NAME@", html.EscapeString(g.Name))
	s = strings.ReplaceAll(s, "@STIL@", dohSeiteStil)
	return []byte(strings.ReplaceAll(s, "@SKRIPT@", dohSeiteSkript)), nil
}

func schreibeChromebookSeite(rw http.ResponseWriter, host string, port int, g DoHGeraet) error {
	seite, err := dohChromebookSeite(host, port, g)
	if err != nil {
		return err
	}
	schreibeEinrichtungsseite(rw, seite)
	return nil
}

// schreibeEinrichtungsseite liefert eine Einrichtungsseite ohne Zwischenspeicher und fremde Quellen.
func schreibeEinrichtungsseite(rw http.ResponseWriter, seite []byte) {
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	rw.Header().Set("Content-Security-Policy", dohSeiteCSP)
	rw.Header().Set("Cache-Control", "no-store")
	rw.Header().Set("Referrer-Policy", "no-referrer")
	rw.Header().Set("X-Content-Type-Options", "nosniff")
	rw.Header().Set("X-Robots-Tag", "noindex")
	_, _ = rw.Write(seite)
}

const dohChromebookVorlage = `<!DOCTYPE html>
<html lang="de">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<meta name="color-scheme" content="light dark">
<title>Riegel für dieses Chromebook</title>
<style>@STIL@</style>
</head>
<body>
<main>
<p class="marke">Riegel</p>
<h1>Riegel für „@NAME@“</h1>
<p>Mit dieser Einstellung fragt das Chromebook Namen bei Riegel zu Hause nach, im WLAN und unterwegs. Gesperrte Seiten lädt es dann nicht.</p>
<ol>
<li><strong>Adresse kopieren</strong>
<div class="zeile"><input id="adresse" readonly value="@ADRESSE@" aria-label="Geheime Adresse dieses Chromebooks" spellcheck="false"><button id="kopieren" type="button">Kopieren</button></div>
<p id="kopiert" class="klein" role="status"></p></li>
<li><strong>Einstellungen öffnen:</strong> unten rechts auf die Uhr klicken, dann auf das Zahnrad.</li>
<li><strong>Oben ins Suchfeld „DNS“ eingeben</strong> und „Sicheres DNS verwenden“ öffnen.</li>
<li><strong>„Sicheres DNS verwenden“ einschalten,</strong> „Benutzerdefiniert“ wählen und die Adresse mit Strg + V in das Feld einfügen.</li>
<li><strong>Prüfen:</strong> eine Seite öffnen, zum Beispiel wikipedia.org. Lädt sie, ist das Chromebook eingerichtet.</li>
</ol>
<p class="klein">Lädt das Chromebook keine Seiten mehr, etwa weil der Rechner zu Hause aus ist: in den Einstellungen „Sicheres DNS verwenden“ ausschalten.</p>
<p class="klein">Diese Seite enthält die geheime Adresse dieses Chromebooks. Sie gehört nur auf dieses Gerät. Bitte die Seite danach schließen.</p>
</main>
<script>@SKRIPT@</script>
</body>
</html>
`

const dohSeiteStil = `:root{color-scheme:light dark;--bg:#f6f6f4;--fl:#fff;--rand:#dcdcd8;--text:#1e1e1c;--leise:#62625e;--knopf:#2b2b29;--knopf-text:#fff}
@media (prefers-color-scheme:dark){:root{--bg:#1b1b1a;--fl:#252524;--rand:#3a3a38;--text:#ececea;--leise:#a3a39f;--knopf:#ececea;--knopf-text:#1b1b1a}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--text);font:16px/1.5 system-ui,"Segoe UI",Roboto,sans-serif}
main{max-width:640px;margin:0 auto;padding:40px 20px}
.marke{margin:0 0 4px;color:var(--leise);font-size:13px;letter-spacing:.02em}
h1{margin:0 0 12px;font-size:24px;font-weight:600;line-height:1.25}
ol{margin:24px 0;padding:0;list-style:none;counter-reset:s}
li{counter-increment:s;position:relative;margin:0 0 12px;padding:14px 16px 14px 52px;background:var(--fl);border:1px solid var(--rand);border-radius:10px}
li::before{content:counter(s);position:absolute;left:16px;top:14px;width:24px;height:24px;border-radius:50%;border:1px solid var(--rand);text-align:center;font-size:13px;line-height:22px;color:var(--leise)}
.zeile{display:flex;gap:8px;margin-top:10px}
input{flex:1;min-width:0;padding:9px 10px;border:1px solid var(--rand);border-radius:8px;background:var(--bg);color:var(--text);font:13px/1.4 ui-monospace,Consolas,monospace}
button{padding:9px 16px;border:0;border-radius:8px;background:var(--knopf);color:var(--knopf-text);font:inherit;font-weight:600;cursor:pointer}
button:focus-visible,input:focus-visible{outline:2px solid var(--text);outline-offset:2px}
.klein{color:var(--leise);font-size:14px}
li .klein{margin:6px 0 0}
li .klein:empty{display:none}
@media (max-width:480px){main{padding:24px 16px}.zeile{flex-direction:column}}`

const dohSeiteSkript = `(function(){var f=document.getElementById("adresse"),k=document.getElementById("kopieren"),m=document.getElementById("kopiert");
function ok(){m.textContent="Kopiert. Jetzt die Einstellungen öffnen.";}
function alt(){f.focus();f.select();try{if(document.execCommand("copy")){ok();return;}}catch(e){}m.textContent="Bitte markieren und kopieren.";}
f.addEventListener("focus",function(){f.select();});
k.addEventListener("click",function(){if(navigator.clipboard&&navigator.clipboard.writeText){navigator.clipboard.writeText(f.value).then(ok,alt);}else{alt();}});})();`
