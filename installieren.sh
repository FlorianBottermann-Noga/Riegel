#!/bin/sh
# =====================================================================
#  Riegel mit einem Befehl installieren oder aktualisieren (Linux)
#
#    curl -fsSL https://raw.githubusercontent.com/FlorianBottermann-Noga/Riegel/main/installieren.sh | sudo sh
#
#  Lädt die neueste veröffentlichte Version von GitHub, vergleicht ihre Prüfsumme (SHA-256)
#  mit der Angabe von GitHub und startet den Installer aus dem Paket. Ist Riegel schon
#  installiert, sichert er den bisherigen Stand und aktualisiert ihn.
#  Alles Weitere steht in docs/installation.md.
# =====================================================================
set -eu

fehler() {
	echo "Riegel: $*" >&2
	exit 1
}

hole() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL --retry 2 -o "$2" "$1"
	else
		wget -q -O "$2" "$1"
	fi
}

# Name, Prüfsumme und Adresse des Linux-Pakets aus der Antwort von GitHub, ohne jq.
paket_aus() {
	tr ',{}' '[\n*]' <"$1" | awk '
		function wert(zeile) {
			sub(/^[ \t]*"[a-z_]+"[ \t]*:[ \t]*"/, "", zeile)
			sub(/"[ \t\r\]]*$/, "", zeile)
			return zeile
		}
		/^[ \t]*"name"[ \t]*:/ { name = wert($0); summe = "" }
		/^[ \t]*"digest"[ \t]*:/ { summe = wert($0) }
		/^[ \t]*"browser_download_url"[ \t]*:/ {
			if (name ~ /^Riegel-[0-9][0-9.]*-Linux\.tar\.gz$/) { print name, summe, wert($0); exit }
		}'
}

# Alles steht in einer Funktion: Bricht der Download dieses Skripts ab, läuft nichts davon.
haupt() {
	# RIEGEL_QUELLE nutzt nur die automatische Prüfung.
	quelle=${RIEGEL_QUELLE:-https://api.github.com/repos/FlorianBottermann-Noga/Riegel/releases/latest}

	[ "$(uname -s)" = Linux ] || fehler "Dieser Befehl ist für Linux. Für Windows steht einer in der Anleitung."
	case "$(uname -m)" in
	x86_64 | amd64) ;;
	*) fehler "Das fertige Paket gibt es nur für Rechner mit Intel oder AMD (64 Bit)." ;;
	esac
	[ "$(id -u)" = 0 ] || fehler "Bitte mit sudo starten."
	[ -d /run/systemd/system ] || fehler "Riegel braucht ein Linux mit systemd."
	command -v curl >/dev/null 2>&1 || command -v wget >/dev/null 2>&1 || fehler "Es fehlt curl oder wget."
	for werkzeug in awk sha256sum tar gzip mktemp; do
		command -v "$werkzeug" >/dev/null 2>&1 || fehler "Es fehlt $werkzeug."
	done

	ordner=$(mktemp -d)
	trap 'rm -rf "$ordner"' EXIT
	trap 'exit 1' HUP INT TERM

	hole "$quelle" "$ordner/version.json" ||
		fehler "GitHub ist nicht erreichbar oder nimmt gerade keine Anfragen an. Bitte später noch einmal versuchen."
	angaben=$(paket_aus "$ordner/version.json")
	[ -n "$angaben" ] || fehler "Keine veröffentlichte Version für Linux gefunden."
	name=${angaben%% *}
	rest=${angaben#* }
	soll=${rest%% *}
	adresse=${rest#* }
	case "$soll" in
	sha256:*) soll=${soll#sha256:} ;;
	*) fehler "GitHub nennt keine Prüfsumme für $name. Es wurde nichts installiert." ;;
	esac

	echo "Lade $name …"
	hole "$adresse" "$ordner/paket.tar.gz" || fehler "Der Download ist fehlgeschlagen. Es wurde nichts installiert."
	ist=$(sha256sum "$ordner/paket.tar.gz")
	[ "${ist%% *}" = "$soll" ] || fehler "Die Prüfsumme stimmt nicht. Es wurde nichts installiert."
	echo "Prüfsumme stimmt."

	mkdir "$ordner/paket"
	tar xzf "$ordner/paket.tar.gz" -C "$ordner/paket" --no-same-owner
	sh "$ordner/paket/riegel-installieren.sh" </dev/null
}

haupt
