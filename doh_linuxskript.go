package main

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
)

// Linux-Rechner bekommen kein Profil, sondern ein kurzes Skript. Es stellt Firefox und die
// Chromium-Browser (Chrome, Chromium, Brave, Edge) per Richtlinie auf die geheime Adresse des
// Geräts um, gesperrt und ohne Ausweichen auf die normale Namensauflösung. Andere Programme
// bleiben unberührt. Das Skript legt einen Befehl an, der alles wieder zurücknimmt.

// dohLinuxEntfernen heißt der Befehl auf dem Linux-Rechner, der die Einrichtung zurücknimmt.
const dohLinuxEntfernen = "riegel-browser-entfernen"

// reSichereDoHAdresse: Die Adresse steht in einfachen Anführungszeichen im Skript und in JSON.
var reSichereDoHAdresse = regexp.MustCompile(`^https://[a-z0-9.-]+(:[0-9]{1,5})?/dns-query/[A-Za-z0-9_-]{1,64}$`)

// dohLinuxAdresse ist die kurzlebige Adresse im Befehl, unter der der Rechner sein Skript lädt.
func dohLinuxAdresse(host string, port int, code string) string {
	return dohBasis(host, port) + dohLinuxPfad + code
}

// dohLinuxBefehle sind die Befehle zum Kopieren: mit curl und, wo curl fehlt, mit wget.
func dohLinuxBefehle(adresse string) (curl, wget string) {
	return "curl -fsSL " + adresse + " | sudo sh", "wget -qO- " + adresse + " | sudo sh"
}

// dohLinuxSkript erzeugt das Einrichtungsskript für einen Linux-Rechner.
func dohLinuxSkript(host string, port int, g DoHGeraet) ([]byte, error) {
	adresse := dohAdresse(host, port, g)
	if !reSichereDoHAdresse.MatchString(adresse) {
		return nil, errors.New("unerwartete Adresse")
	}
	s := strings.ReplaceAll(dohLinuxVorlage, "@ADRESSE@", adresse)
	s = strings.ReplaceAll(s, "@ENTFERNEN@", dohLinuxEntfernen)
	return []byte(s), nil
}

func schreibeLinuxSkript(rw http.ResponseWriter, host string, port int, g DoHGeraet) error {
	skript, err := dohLinuxSkript(host, port, g)
	if err != nil {
		return err
	}
	rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
	rw.Header().Set("Cache-Control", "no-store")
	rw.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = rw.Write(skript)
	return nil
}

// dohLinuxVorlage läuft mit sh (auch dash) als root. RIEGEL_WURZEL dient nur den Tests: Dann
// schreibt das Skript unter diesen Ordner und prüft weder root noch die Erreichbarkeit.
const dohLinuxVorlage = `#!/bin/sh
# Riegel: Firefox und Chrome auf diesem Linux-Rechner über den Webfilter zu Hause leiten.
# Erzeugt von Riegel für genau ein Gerät. Das Skript enthält dessen geheime Adresse.
# Zurücknehmen: sudo @ENTFERNEN@
set -eu

ADRESSE='@ADRESSE@'
W="${RIEGEL_WURZEL:-}"
if [ -z "$W" ] && [ "$(id -u)" -ne 0 ]; then
	echo "Bitte mit sudo starten." >&2
	exit 1
fi
umask 022
BASIS="$W/var/lib/riegel"
LISTE="$BASIS/dateien"
mkdir -p "$BASIS/sicherung"
touch "$LISTE"
: > "$LISTE.neu"
FEHLER=0

# schreibe ZIEL: Inhalt von stdin, für alle lesbar, nur für root schreibbar.
schreibe() {
	mkdir -p "$(dirname "$1")"
	cat > "$1.riegel-neu"
	chmod 644 "$1.riegel-neu"
	mv -f "$1.riegel-neu" "$1"
	printf '%s\n' "$1" >> "$LISTE.neu"
}

sicherung() {
	printf '%s/sicherung/%s' "$BASIS" "$(printf '%s' "${1#"$W"}" | tr '/' '_')"
}

# Chrome, Chromium, Brave, Edge: eigene Datei im Ordner für verbindliche Richtlinien.
chromium() {
	printf '{\n  "DnsOverHttpsMode": "secure",\n  "DnsOverHttpsTemplates": "%s"\n}\n' "$ADRESSE" |
		schreibe "$1/policies/managed/riegel.json"
}

# Firefox liest nur eine policies.json. Eine vorhandene wird gesichert und ergänzt.
firefox() {
	ziel="$1"
	sich="$(sicherung "$ziel")"
	if [ -f "$ziel" ] && ! grep -qxF "$ziel" "$LISTE"; then
		cp -p "$ziel" "$sich"
	fi
	if [ -f "$sich" ]; then
		if ! command -v python3 >/dev/null 2>&1; then
			echo "Riegel: $ziel gibt es schon; zum Ergänzen fehlt python3. Firefox bleibt unverändert." >&2
			FEHLER=1
			return 0
		fi
		if ! python3 - "$sich" "$ADRESSE" > "$BASIS/policies.json" <<'PY'
import json, sys
with open(sys.argv[1], encoding="utf-8") as f:
    daten = json.load(f)
if not isinstance(daten, dict) or not isinstance(daten.setdefault("policies", {}), dict):
    sys.exit(1)
daten["policies"]["DNSOverHTTPS"] = {"Enabled": True, "ProviderURL": sys.argv[2], "Locked": True, "Fallback": False}
json.dump(daten, sys.stdout, indent=2, ensure_ascii=False)
print()
PY
		then
			echo "Riegel: $ziel ließ sich nicht ergänzen. Firefox bleibt unverändert." >&2
			FEHLER=1
			return 0
		fi
		schreibe "$ziel" < "$BASIS/policies.json"
		rm -f "$BASIS/policies.json"
	else
		printf '{\n  "policies": {\n    "DNSOverHTTPS": {\n      "Enabled": true,\n      "ProviderURL": "%s",\n      "Locked": true,\n      "Fallback": false\n    }\n  }\n}\n' "$ADRESSE" |
			schreibe "$ziel"
	fi
}

for ordner in /etc/opt/chrome /etc/chromium /etc/brave /etc/opt/edge; do
	chromium "$W$ordner"
done
if [ -d "$W/etc/chromium-browser" ]; then
	chromium "$W/etc/chromium-browser"
fi
if [ -d "$W/var/snap/chromium" ]; then
	chromium "$W/var/snap/chromium/current"
fi

firefox "$W/etc/firefox/policies/policies.json"
if [ -d "$W/etc/firefox-esr" ] || [ -d "$W/usr/lib/firefox-esr" ]; then
	firefox "$W/etc/firefox-esr/policies/policies.json"
fi
for app in "$W"/var/lib/flatpak/app/org.mozilla.firefox/*/*/; do
	[ -d "$app" ] || continue
	zweig="$(basename "$app")"
	arch="$(basename "$(dirname "$app")")"
	firefox "$W/var/lib/flatpak/extension/org.mozilla.firefox.systemconfig/$arch/$zweig/policies/policies.json"
done

sort -u "$LISTE" "$LISTE.neu" > "$LISTE.tmp"
mv -f "$LISTE.tmp" "$LISTE"
rm -f "$LISTE.neu"

mkdir -p "$W/usr/local/sbin"
cat > "$W/usr/local/sbin/@ENTFERNEN@" <<'ENDE'
#!/bin/sh
# Riegel: nimmt die Einstellungen für Firefox und Chrome zurück, die die Einrichtung geschrieben hat.
set -eu
W="${RIEGEL_WURZEL:-}"
if [ -z "$W" ] && [ "$(id -u)" -ne 0 ]; then
	echo "Bitte mit sudo starten: sudo @ENTFERNEN@" >&2
	exit 1
fi
BASIS="$W/var/lib/riegel"
if [ -f "$BASIS/dateien" ]; then
	while IFS= read -r ziel; do
		[ -n "$ziel" ] || continue
		sich="$BASIS/sicherung/$(printf '%s' "${ziel#"$W"}" | tr '/' '_')"
		if [ -f "$sich" ]; then
			mv -f "$sich" "$ziel"
		else
			rm -f "$ziel"
		fi
	done < "$BASIS/dateien"
fi
rm -rf "$BASIS"
rm -f "$W/usr/local/sbin/@ENTFERNEN@"
echo "Riegel: Firefox und Chrome fragen wieder ohne Riegel nach. Bitte die Browser neu starten."
ENDE
chmod 755 "$W/usr/local/sbin/@ENTFERNEN@"

ERREICHBAR=""
if [ -z "$W" ]; then
	PRUEFUNG="$ADRESSE?dns=AAABAAABAAAAAAAAA3d3dwdleGFtcGxlA2NvbQAAAQAB"
	if command -v curl >/dev/null 2>&1; then
		curl -fsS -o /dev/null --max-time 15 "$PRUEFUNG" && ERREICHBAR=ja || ERREICHBAR=nein
	elif command -v wget >/dev/null 2>&1; then
		wget -q -O /dev/null -T 15 "$PRUEFUNG" && ERREICHBAR=ja || ERREICHBAR=nein
	fi
fi

echo
echo "Riegel: Firefox und Chrome fragen Namen jetzt bei Riegel zu Hause nach, auch unterwegs."
echo "Bitte Firefox und Chrome einmal ganz schließen und wieder öffnen."
if [ "$ERREICHBAR" = ja ]; then
	echo "Prüfung: Riegel ist von diesem Rechner aus erreichbar."
elif [ "$ERREICHBAR" = nein ]; then
	echo "Achtung: Riegel ist von diesem Rechner aus gerade nicht erreichbar. Solange laden Firefox und Chrome keine Seiten."
fi
echo "Zurücknehmen: sudo @ENTFERNEN@"
exit "$FEHLER"
`
