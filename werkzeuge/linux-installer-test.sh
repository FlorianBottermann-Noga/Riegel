#!/bin/bash
# CI: prüft linux/riegel-installieren.sh auf einem Runner mit systemd: Neuinstallation, Rückweg nach
# Fehler, Aktualisierung, Wiederholung, Zurück, Entfernen mit bleibenden Daten, Neuinstallation auf
# diesen Daten, Sichern auf einen USB-Stick (FAT), Entfernen samt Daten, Neuinstallation auf einem
# leeren Rechner und Übernehmen vom Stick, dazu denselben Umzug mit der Datei aus der Oberfläche.
# Mit aktiver ufw. Eine Kopie der Sicherung bleibt im Ordner
# „umzug“. Mit UMZUG_VON=ORDNER prüft der Test nur, ob Riegel die Sicherung aus ORDNER übernimmt;
# so prüft die CI den Umzug von Windows.
# Nur für GitHub-Runner gedacht; verändert Dienste, Benutzer, /etc/hosts und die Firewall.
#   werkzeuge/linux-installer-test.sh PAKET_ALT PAKET_NEU COMMIT_ALT COMMIT_NEU
set -euo pipefail
[ -n "${CI:-}" ] || { echo "Dieser Test verändert den Rechner und läuft nur in der CI." >&2; exit 1; }
ALT=$(realpath "$1")
NEU=$(realpath "$2")
COMMIT_ALT=$3
COMMIT_NEU=$4
UMZUG=$PWD/umzug
MERKE=${UMZUG_VON:-$UMZUG}/merke.json
STICK=/mnt/riegel-stick
DATEN=/var/lib/sainfra

pruefe() {
	local text=$1
	shift
	if "$@"; then echo "ok: $text"; else
		echo "Prüfung fehlgeschlagen: $text" >&2
		exit 1
	fi
}
nicht() { ! "$@"; }
installiert() { [ "$(/opt/sainfra/sainfra version --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["commit"])')" = "$1" ]; }
aktiv() { systemctl is-active --quiet sainfra-core && systemctl is-active --quiet sainfra-agent; }
bereit() { curl -fsS --max-time 5 http://127.0.0.1:8053/api/bereit | grep >/dev/null '"bereit":true'; }
dns_antwortet() { dig +time=3 +tries=2 @127.0.0.153 example.com | grep >/dev/null 'status: '; }
hosts_gesperrt() {
	for _ in $(seq 1 90); do
		grep -q 'testdaten-normal.example' /etc/hosts && return 0
		sleep 1
	done
	return 1
}
firewall_offen() { sudo ufw status | grep >/dev/null '^8853/tcp'; }
daten() { python3 werkzeuge/testdaten.py "$1" --merke "$MERKE" ${2:+"$2"}; }
# Umzug mit der Datei aus der Oberfläche: auf einem leeren Rechner hochladen, dann wieder leeren.
umzug_als_datei() {
	installer "$NEU"
	python3 werkzeuge/testdaten.py hochladen --merke "$MERKE" --datei "$1"
	pruefe_riegel "Nach dem Hochladen der Sicherung" "$COMMIT_NEU"
	daten pruefen
	pruefe "Gesperrte Namen stehen nach dem Hochladen in /etc/hosts" hosts_gesperrt
	pruefe "Keine Reste der Übernahme" nicht sudo test -e "$DATEN/Core/uebernahme"
	installer /opt/sainfra --entfernen --daten-loeschen --bestaetigt
}
installer() { sudo "$1/riegel-installieren.sh" "${@:2}"; }
sicherungen() { sudo find "$DATEN/Altbestand" -mindepth 1 -maxdepth 1 -type d -name 'Riegel-Aktualisierung-*' 2>/dev/null | wc -l; }

pruefe_riegel() {
	local anlass=$1 commit=$2
	pruefe "$anlass: Stand $commit" installiert "$commit"
	pruefe "$anlass: beide Dienste laufen" aktiv
	pruefe "$anlass: beide Dienste starten mit dem Rechner" systemctl is-enabled --quiet sainfra-core sainfra-agent
	pruefe "$anlass: Webfilter bereit" bereit
	pruefe "$anlass: Filter antwortet auf 127.0.0.153:53" dns_antwortet
	pruefe "$anlass: Webfilter läuft unter dem Konto sainfra" test "$(ps -o user= -p "$(systemctl show -p MainPID --value sainfra-core)")" = sainfra
	pruefe "$anlass: Datenordner nur für sainfra" test "$(stat -c '%U %a' "$DATEN/Core")" = "sainfra 700"
	pruefe "$anlass: Eintrag im Anwendungsmenü" test -f /usr/share/applications/riegel.desktop
	pruefe "$anlass: Symbol" test -f /usr/share/icons/hicolor/scalable/apps/riegel.svg
	pruefe "$anlass: Skript zum Entfernen" test -x /opt/sainfra/riegel-installieren.sh
	pruefe "$anlass: ufw gibt TCP 8853 frei" firewall_offen
}

pruefe_entfernt() {
	local anlass=$1
	pruefe "$anlass: Dienste entfernt" nicht test -e /etc/systemd/system/sainfra-core.service -o -e /etc/systemd/system/sainfra-agent.service
	pruefe "$anlass: Programmordner entfernt" nicht test -e /opt/sainfra
	pruefe "$anlass: Eintrag im Anwendungsmenü entfernt" nicht test -e /usr/share/applications/riegel.desktop
	pruefe "$anlass: Hosts-Datei ohne Riegel-Abschnitt" nicht grep -q 'SlowAutomatics Infrastructure' /etc/hosts
	pruefe "$anlass: Freigabe in ufw entfernt" nicht firewall_offen
	pruefe "$anlass: Oberfläche nicht mehr erreichbar" nicht bereit
}

zeige_logs() {
	echo "--- Fehler, letzte Meldungen"
	sudo journalctl -u sainfra-core -u sainfra-agent --no-pager -n 60 || true
	sudo tail -n 40 "$DATEN/Core/sainfra.log" "$DATEN/Agent/sainfra.log" 2>/dev/null || true
}
trap 'zeige_logs' ERR

command -v dig >/dev/null || sudo apt-get install -y -qq dnsutils >/dev/null
sudo ufw --force enable >/dev/null
trap 'sudo ufw --force disable >/dev/null || true' EXIT

if [ -n "${UMZUG_VON:-}" ]; then
	echo "--- Umzug: Datei von einem anderen System hochladen"
	umzug_als_datei "$UMZUG_VON/umzug.riegel"
	echo "--- Umzug: Sicherung von einem anderen System übernehmen"
	installer "$NEU"
	installer /opt/sainfra --uebernehmen "$UMZUG_VON" --bestaetigt
	pruefe_riegel "Nach dem Umzug" "$COMMIT_NEU"
	daten pruefen
	pruefe "Gesperrte Namen stehen in /etc/hosts" hosts_gesperrt
	installer /opt/sainfra --entfernen --daten-loeschen --bestaetigt
	echo "Umzug nach Linux geprüft."
	exit 0
fi
mkdir -p "$UMZUG"

echo "--- Neuinstallation der älteren Version"
installer "$ALT"
pruefe_riegel "Nach der Neuinstallation" "$COMMIT_ALT"
daten anlegen --heimnetz
pruefe "Gesperrte Namen stehen in /etc/hosts" hosts_gesperrt
pruefe "Wiederholung meldet bereits installiert" installer "$ALT"

echo "--- Fehler nach dem Austausch: automatischer Rückweg"
pruefe "Aktualisierung meldet den Fehler" nicht sudo RIEGEL_TEST_FEHLER_NACH_TAUSCH=1 "$NEU/riegel-installieren.sh"
pruefe_riegel "Nach automatischem Rückweg" "$COMMIT_ALT"
daten pruefen

echo "--- Aktualisierung"
installer "$NEU"
pruefe_riegel "Nach der Aktualisierung" "$COMMIT_NEU"
daten pruefen
pruefe "Je Versuch eine Sicherung" test "$(sicherungen)" -eq 2
pruefe "Wiederholung meldet bereits installiert" installer "$NEU"
pruefe "Keine weitere Sicherung" test "$(sicherungen)" -eq 2

echo "--- Zurück zur vorigen Version"
installer "$NEU" --zurueck --bestaetigt
pruefe_riegel "Nach dem Zurückgehen" "$COMMIT_ALT"
daten pruefen
installer "$NEU"
pruefe_riegel "Nach erneuter Aktualisierung" "$COMMIT_NEU"

echo "--- Entfernen, Daten bleiben"
installer "$NEU" --entfernen --bestaetigt
pruefe_entfernt "Nach dem Entfernen"
pruefe "Daten und Sicherungen bleiben" sudo test -f "$DATEN/Core/sainfra.json" -a -d "$DATEN/Altbestand"
pruefe "Zweites Entfernen meldet nicht installiert" installer "$NEU" --entfernen --bestaetigt

echo "--- Neu installieren auf den vorhandenen Daten"
installer "$NEU"
pruefe_riegel "Nach der Neuinstallation auf vorhandenen Daten" "$COMMIT_NEU"
daten pruefen
pruefe "Gesperrte Namen stehen wieder in /etc/hosts" hosts_gesperrt

echo "--- Umzug: Sichern auf einen USB-Stick"
sudo systemctl stop sainfra-agent sainfra-core
sudo python3 werkzeuge/testdaten.py ergaenzen --core "$DATEN/Core" --merke "$MERKE"
sudo systemctl start sainfra-core sainfra-agent
daten pruefen
truncate -s 64M stick.img
mkfs.vfat stick.img >/dev/null
sudo mkdir -p "$STICK"
sudo mount -o loop,uid="$(id -u)" stick.img "$STICK"
installer /opt/sainfra --sichern "$STICK"
pruefe_riegel "Nach dem Sichern" "$COMMIT_NEU"
daten pruefen
cp -R "$STICK"/Riegel-Sicherung-* "$UMZUG/"
python3 werkzeuge/testdaten.py herunterladen --merke "$MERKE" --datei "$UMZUG/umzug.riegel"

echo "--- Entfernen samt Daten"
installer /opt/sainfra --entfernen --daten-loeschen --bestaetigt
pruefe_entfernt "Nach dem Entfernen samt Daten"
pruefe "Datenordner gelöscht" nicht test -e "$DATEN"
pruefe "Konto sainfra gelöscht" nicht id sainfra

echo "--- Umzug: Datei aus der Oberfläche auf einem leeren Rechner hochladen"
umzug_als_datei "$UMZUG/umzug.riegel"

echo "--- Neu installieren auf einem leeren Rechner"
installer "$NEU"
pruefe_riegel "Neu auf leerem Rechner" "$COMMIT_NEU"
pruefe "Oberfläche erreichbar" curl -fsS --max-time 5 -o /dev/null http://127.0.0.1:8053/

echo "--- Umzug: Übernehmen vom USB-Stick"
installer /opt/sainfra --uebernehmen "$STICK" --bestaetigt
pruefe_riegel "Nach dem Übernehmen" "$COMMIT_NEU"
daten pruefen
pruefe "Gesperrte Namen stehen nach dem Übernehmen in /etc/hosts" hosts_gesperrt
kaputt=$(echo "$STICK"/Riegel-Sicherung-*)
printf kaputt >"$kaputt/Core/sainfra.json"
pruefe "Beschädigte Sicherung wird abgelehnt" nicht installer /opt/sainfra --uebernehmen "$STICK" --bestaetigt
(cd "$kaputt" && find Core -type f -exec sha256sum {} + >SHA256SUMS)
pruefe "Riegel startet mit der Sicherung nicht" nicht installer /opt/sainfra --uebernehmen "$STICK" --bestaetigt
pruefe_riegel "Nach misslungenem Übernehmen" "$COMMIT_NEU"
daten pruefen
sudo umount "$STICK"
installer "$NEU" --entfernen --daten-loeschen --bestaetigt
pruefe_entfernt "Zum Schluss"
echo "Installer unter Linux geprüft."
