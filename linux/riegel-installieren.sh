#!/bin/sh
# =====================================================================
#  Riegel für Linux installieren, aktualisieren oder entfernen
#
#  Aus dem entpackten Paket starten:
#    sudo ./riegel-installieren.sh
#      Neu: richtet Riegel ein. Programm unter /opt/sainfra, Daten unter /var/lib/sainfra,
#      Systemdienste sainfra-core (Webfilter, eigenes Konto „sainfra“) und sainfra-agent
#      (gesperrte Namen in /etc/hosts für diesen Rechner), Freigabe von TCP 8853 in ufw oder
#      firewalld, falls aktiv, und ein Eintrag „Riegel“ im Anwendungsmenü.
#      Vorhanden: aktualisiert Riegel. Vorher sichert es Programm und Daten unter
#      /var/lib/sainfra/Altbestand. Startet das neue Riegel nicht, stellt es den vorigen
#      Stand selbst wieder her.
#    sudo ./riegel-installieren.sh --zurueck
#      stellt den Stand vor der letzten Aktualisierung wieder her.
#    sudo ./riegel-installieren.sh --entfernen [--daten-loeschen]
#      nimmt Riegel wieder vom Rechner. Die Daten bleiben, außer mit --daten-loeschen.
#    sudo ./riegel-installieren.sh --sichern ORDNER
#      Umzug: legt in ORDNER (etwa auf einem USB-Stick) einen Ordner „Riegel-Sicherung-…“ mit
#      allen Daten an.
#    sudo ./riegel-installieren.sh --uebernehmen ORDNER
#      Umzug: ersetzt die Daten von Riegel auf diesem Rechner durch die neueste Sicherung aus
#      ORDNER, auch wenn sie von einem Windows-Rechner stammt.
#  --bestaetigt beantwortet Rückfragen mit Ja.
#
#  Nach der Installation liegt dieses Skript auch unter /opt/sainfra/riegel-installieren.sh.
# =====================================================================
set -eu

PROGRAMM_ORDNER=/opt/sainfra
PROGRAMM=$PROGRAMM_ORDNER/sainfra
INSTALLIERTES_SKRIPT=$PROGRAMM_ORDNER/riegel-installieren.sh
# Fest im Programm hinterlegt (Dienstlogs), deshalb nicht einstellbar.
DATEN=/var/lib/sainfra
CORE=$DATEN/Core
AGENT=$DATEN/Agent
ALTBESTAND=$DATEN/Altbestand
KOPPLUNG=$CORE/lokal-agent.json
KONTO=sainfra
# 127.0.0.53 und 127.0.0.54 belegt oft systemd-resolved.
FILTER=127.0.0.153:53
WEB=127.0.0.1:8053
DOH_PORT=8853
UNITS=/etc/systemd/system
CORE_DIENST=sainfra-core
AGENT_DIENST=sainfra-agent
MENUE=/usr/share/applications/riegel.desktop
SYMBOL=/usr/share/icons/hicolor/scalable/apps/riegel.svg
HOSTS=/etc/hosts
HIER=$(cd "$(dirname "$0")" && pwd)

ENTFERNEN=0
DATEN_LOESCHEN=0
ZURUECK=0
BESTAETIGT=0
SICHERN=
UEBERNEHMEN=
ANGABEN=$*
while [ "$#" -gt 0 ]; do
	arg=$1
	shift
	case "$arg" in
	--sichern | --uebernehmen)
		if [ "$#" -eq 0 ] || [ -z "$1" ]; then
			printf 'Nach %s fehlt der Ordner, etwa der USB-Stick.\n' "$arg" >&2
			exit 2
		fi
		if [ "$arg" = --sichern ]; then SICHERN=$1; else UEBERNEHMEN=$1; fi
		shift
		;;
	--entfernen) ENTFERNEN=1 ;;
	--daten-loeschen) DATEN_LOESCHEN=1 ;;
	--zurueck) ZURUECK=1 ;;
	--bestaetigt) BESTAETIGT=1 ;;
	-h | --hilfe | --help)
		sed -n '3,26p' "$0" | sed 's/^# \{0,2\}//'
		exit 0
		;;
	*)
		printf 'Unbekannte Angabe: %s (Hilfe: --hilfe)\n' "$arg" >&2
		exit 2
		;;
	esac
done

melde() { printf '%s\n' "$*"; }
warne() { printf 'Warnung: %s\n' "$*" >&2; }
fehler() {
	printf 'Fehler: %s\n' "$*" >&2
	exit 1
}

frage() {
	[ "$BESTAETIGT" -eq 1 ] && return 0
	if [ ! -r /dev/tty ]; then
		fehler "Keine Rückfrage möglich. Mit --bestaetigt ausführen."
	fi
	printf '%s (j/n) ' "$1"
	read -r antwort </dev/tty || antwort=n
	case "$antwort" in j* | J*) return 0 ;; *) return 1 ;; esac
}

# Liest einen Wert aus „sainfra version --json“ (eine Zeile, ohne jq).
lies_build() {
	"$1" version --json 2>/dev/null | sed -n "s/.*\"$2\":\"\([^\"]*\)\".*/\1/p"
}

warte_bereit() {
	i=0
	while [ "$i" -lt "$1" ]; do
		if "$PROGRAMM" gesundheit "$WEB" >/dev/null 2>&1; then return 0; fi
		sleep 1
		i=$((i + 1))
	done
	return 1
}

schreibe_dienste() {
	cat >"$UNITS/$CORE_DIENST.service" <<EOF
# Eingerichtet von riegel-installieren.sh
[Unit]
Description=Riegel: Webfilter für die Geräte der Familie
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=$KONTO
Group=$KONTO
ExecStart=$PROGRAMM core --daten $CORE --dns $FILTER --web $WEB --agent-kopplung $KOPPLUNG
Restart=always
RestartSec=5
# Port 53 für den Filter und das Heimnetz, ohne Administratorrechte.
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
ReadWritePaths=$CORE

[Install]
WantedBy=multi-user.target
EOF
	cat >"$UNITS/$AGENT_DIENST.service" <<EOF
# Eingerichtet von riegel-installieren.sh
[Unit]
Description=Riegel: gesperrte Namen für diesen Rechner
After=$CORE_DIENST.service
Wants=$CORE_DIENST.service

[Service]
Type=simple
ExecStart=$PROGRAMM agent --kopplung $KOPPLUNG --kopplung-folgen --daten $AGENT --intervall 30s
Restart=always
RestartSec=5
ProtectHome=yes
PrivateTmp=yes

[Install]
WantedBy=multi-user.target
EOF
	systemctl daemon-reload
}

richte_ordner_ein() {
	if ! id "$KONTO" >/dev/null 2>&1; then
		shell=$(command -v nologin || printf /bin/false)
		useradd --system --home-dir "$DATEN" --no-create-home --shell "$shell" "$KONTO"
	fi
	install -d -m 0755 -o root -g root "$DATEN"
	install -d -m 0700 -o "$KONTO" -g "$KONTO" "$CORE"
	install -d -m 0700 -o root -g root "$AGENT"
	# Daten aus einer früheren Installation gehören dem Webfilter-Konto.
	chown -R "$KONTO:$KONTO" "$CORE"
}

starte_dienste() {
	systemctl start "$CORE_DIENST"
	warte_bereit 120 || fehler "Der Webfilter meldet sich nicht unter http://$WEB."
	i=0
	while [ ! -f "$KOPPLUNG" ] && [ "$i" -lt 60 ]; do
		sleep 1
		i=$((i + 1))
	done
	[ -f "$KOPPLUNG" ] || fehler "Der Webfilter hat keine Kopplung für diesen Rechner geschrieben."
	systemctl start "$AGENT_DIENST"
}

halte_dienste_an() {
	systemctl stop "$AGENT_DIENST" "$CORE_DIENST" 2>/dev/null || true
}

firewall_auf() {
	if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q '^Status: active'; then
		ufw allow "$DOH_PORT/tcp" comment 'Riegel: iPhone, iPad und Computer' >/dev/null
		printf 'ufw: TCP %s freigegeben' "$DOH_PORT"
	elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
		firewall-cmd --quiet --permanent --add-port="$DOH_PORT/tcp"
		firewall-cmd --quiet --reload
		printf 'firewalld: TCP %s freigegeben' "$DOH_PORT"
	else
		printf 'keine aktive Firewall gefunden'
	fi
}

firewall_zu() {
	if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "^$DOH_PORT/tcp"; then
		ufw delete allow "$DOH_PORT/tcp" >/dev/null || true
	fi
	if command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1 &&
		firewall-cmd --permanent --query-port="$DOH_PORT/tcp" >/dev/null 2>&1; then
		firewall-cmd --quiet --permanent --remove-port="$DOH_PORT/tcp" || true
		firewall-cmd --quiet --reload || true
	fi
}

richte_menue_ein() {
	if [ -f "$HIER/riegel.svg" ]; then
		install -D -m 0644 "$HIER/riegel.svg" "$SYMBOL"
	fi
	install -d -m 0755 "$(dirname "$MENUE")"
	cat >"$MENUE" <<EOF
[Desktop Entry]
Type=Application
Name=Riegel
Comment=Webfilter für die Geräte der Familie
Exec=xdg-open http://$WEB
Icon=riegel
Terminal=false
Categories=Network;Settings;
EOF
	chmod 0644 "$MENUE"
	if [ "$HIER/riegel-installieren.sh" != "$INSTALLIERTES_SKRIPT" ]; then
		install -m 0755 "$HIER/riegel-installieren.sh" "$INSTALLIERTES_SKRIPT"
	fi
}

# Wie MischeHosts im Programm: nur der eigene Abschnitt geht; fehlt die Endmarke, nur dessen erste Zeile.
entferne_hosts_abschnitt() {
	[ -f "$HOSTS" ] || return 0
	grep -Eq '^[[:space:]]*# >>> (SlowAutomatics Infrastructure|Riegel)' "$HOSTS" || return 0
	neu=$(mktemp)
	awk '
		function anfang(z) { return z ~ /^[ \t]*# >>> (SlowAutomatics Infrastructure|Riegel)/ }
		function ende(z) { return z ~ /^[ \t]*# <<< (SlowAutomatics Infrastructure|Riegel)/ }
		{ zeile[NR] = $0 }
		END {
			for (i = 1; i <= NR; i++) {
				if (anfang(zeile[i])) {
					for (j = i + 1; j <= NR; j++) if (ende(zeile[j])) { i = j; break }
					continue
				}
				print zeile[i]
			}
		}' "$HOSTS" >"$neu"
	# In die bestehende Datei schreiben: Rechte bleiben erhalten.
	cat "$neu" >"$HOSTS"
	rm -f "$neu" "$HOSTS.sainfra-sicherung"
	return 0
}

entferne_riegel() {
	for d in "$AGENT_DIENST" "$CORE_DIENST"; do
		systemctl disable --now "$d" >/dev/null 2>&1 || true
		rm -f "$UNITS/$d.service"
	done
	systemctl daemon-reload
	entferne_hosts_abschnitt
	firewall_zu
	rm -f "$MENUE" "$SYMBOL"
	rm -rf "$PROGRAMM_ORDNER"
	if [ "${1:-}" = daten ]; then
		rm -rf "$DATEN"
		if id "$KONTO" >/dev/null 2>&1; then userdel "$KONTO" 2>/dev/null || true; fi
	fi
}

stelle_wieder_her() {
	ordner=$1
	melde "Stelle den Stand aus $ordner wieder her …"
	halte_dienste_an
	install -m 0755 "$ordner/programm/sainfra" "$PROGRAMM"
	for teil in Core Agent; do
		if [ -d "$ordner/daten/$teil" ]; then
			rm -rf "${DATEN:?}/$teil"
			cp -a "$ordner/daten/$teil" "$DATEN/$teil"
		fi
	done
	for d in "$CORE_DIENST" "$AGENT_DIENST"; do
		if [ -f "$ordner/dienste/$d.service" ]; then cp "$ordner/dienste/$d.service" "$UNITS/$d.service"; fi
	done
	systemctl daemon-reload
	starte_dienste
	melde "Wiederhergestellt: Riegel $(lies_build "$PROGRAMM" version)."
}

neueste_sicherung() {
	[ -d "$ALTBESTAND" ] || return 0
	# Die Namen tragen Datum und Uhrzeit; die letzte passende ist die neueste.
	neueste=
	for o in "$ALTBESTAND"/Riegel-Aktualisierung-*; do
		if [ -x "$o/programm/sainfra" ]; then neueste=$o; fi
	done
	[ -z "$neueste" ] || printf '%s\n' "$neueste"
}

# ----------------------------- Vorprüfung -----------------------------
[ "$(id -u)" -eq 0 ] || fehler "Bitte mit Administratorrechten starten: sudo $0 $ANGABEN"
[ -d /run/systemd/system ] || fehler "Riegel braucht systemd als Dienstverwaltung."

# ------------------- Umzug: Sichern und Übernehmen -------------------
# Eine Sicherung für den Umzug ist ein Ordner „Riegel-Sicherung-<Datum>-<Uhrzeit>“. Darin liegen der
# Datenordner Core, die Prüfsumme jeder Datei (SHA256SUMS) und sicherung.json mit Version und
# System. Der Installer für Windows schreibt und liest dasselbe Format. Der Ordner Agent fehlt mit
# Absicht: Er ist ein Zwischenspeicher, den Riegel auf dem neuen Rechner neu anlegt.
pruefsummen() {
	(cd "$1" && find Core -type f -exec sha256sum {} + | LC_ALL=C sort)
}

lies_angabe() { sed -n "s/.*\"$2\":\"\([^\"]*\)\".*/\1/p" "$1/sicherung.json"; }

finde_umzugssicherung() {
	if [ -f "$1/sicherung.json" ]; then
		printf '%s\n' "$1"
		return 0
	fi
	# Die Namen tragen Datum und Uhrzeit; die letzte vollständige ist die neueste.
	gefunden=
	for o in "$1"/Riegel-Sicherung-*; do
		if [ -f "$o/sicherung.json" ]; then gefunden=$o; fi
	done
	[ -z "$gefunden" ] || printf '%s\n' "$gefunden"
}

if [ -n "$SICHERN" ]; then
	if [ ! -x "$PROGRAMM" ] || [ ! -f "$CORE/sainfra.json" ]; then
		fehler "Riegel ist auf diesem Rechner nicht installiert oder hat noch keine Daten."
	fi
	[ -d "$SICHERN" ] || fehler "$SICHERN gibt es nicht. Ist der Stick eingehängt?"
	ordner=${SICHERN%/}/Riegel-Sicherung-$(date +%Y%m%d-%H%M%S)
	liefen=
	for d in "$CORE_DIENST" "$AGENT_DIENST"; do
		if systemctl is-active --quiet "$d"; then liefen="$liefen $d"; fi
	done
	FERTIG=1
	# shellcheck disable=SC2317,SC2329 # läuft über trap
	nach_dem_sichern() {
		[ "$FERTIG" -eq 1 ] || rm -rf "$ordner"
		# shellcheck disable=SC2086 # Liste von Dienstnamen
		[ -z "$liefen" ] || systemctl start $liefen
	}
	trap nach_dem_sichern EXIT
	melde "Halte Riegel kurz an und kopiere die Daten …"
	halte_dienste_an
	mkdir "$ordner"
	FERTIG=0
	chmod 0700 "$ordner" 2>/dev/null || true
	# Ohne Besitzer und Rechte: Die kennt ein USB-Stick meist nicht.
	cp -R "$CORE" "$ordner/Core"
	pruefsummen "$DATEN" >"$ordner/SHA256SUMS"
	sync
	[ "$(pruefsummen "$ordner")" = "$(cat "$ordner/SHA256SUMS")" ] || fehler "Sichern nicht gelungen: Die Kopie stimmt nicht mit den Daten überein."
	# Zuletzt: Nur eine vollständige Sicherung hat sicherung.json.
	printf '{"version":"%s","commit":"%s","system":"linux","erstellt":"%s"}\n' \
		"$(lies_build "$PROGRAMM" version)" "$(lies_build "$PROGRAMM" commit)" "$(date '+%d.%m.%Y %H:%M')" >"$ordner/sicherung.json"
	sync
	FERTIG=1
	melde ""
	melde "Fertig: $(wc -l <"$ordner/SHA256SUMS") Dateien gesichert und geprüft."
	melde "  Sicherung: $ordner"
	melde "  Sie enthält Schlüssel, Zugänge und den Verlauf. Gib den Stick nicht aus der Hand."
	melde "  Was du ab jetzt in Riegel änderst, steht nicht darin."
	if [ "$(stat -c %d "$ordner")" = "$(stat -c %d "$DATEN")" ]; then
		warne "Die Sicherung liegt auf derselben Festplatte wie Riegel. Beim Formatieren geht sie verloren. Nimm einen USB-Stick."
	fi
	exit 0
fi

if [ -n "$UEBERNEHMEN" ]; then
	if [ ! -x "$PROGRAMM" ] || [ ! -f "$UNITS/$CORE_DIENST.service" ]; then
		fehler "Bitte zuerst Riegel auf diesem Rechner installieren."
	fi
	[ -d "$UEBERNEHMEN" ] || fehler "$UEBERNEHMEN gibt es nicht. Ist der Stick eingehängt?"
	ordner=$(finde_umzugssicherung "${UEBERNEHMEN%/}")
	[ -n "$ordner" ] || fehler "Keine vollständige Sicherung von Riegel in $UEBERNEHMEN gefunden."
	version_sicherung=$(lies_angabe "$ordner" version)
	version_hier=$(lies_build "$PROGRAMM" version)
	[ -n "$version_sicherung" ] || fehler "Die Sicherung ist beschädigt. Es wurde nichts verändert."
	# Eine ältere Version kennt neuere Einstellungen nicht und verlöre sie beim ersten Speichern.
	if [ "$(printf '%s\n%s\n' "${version_sicherung%%-*}" "${version_hier%%-*}" | sort -V | tail -n 1)" != "${version_hier%%-*}" ]; then
		fehler "Die Sicherung stammt aus Riegel $version_sicherung, installiert ist $version_hier. Bitte zuerst Riegel aktualisieren."
	fi
	soll=$(LC_ALL=C sort "$ordner/SHA256SUMS" 2>/dev/null || true)
	if [ ! -f "$ordner/Core/sainfra.json" ] || [ "$(pruefsummen "$ordner")" != "$soll" ] ||
		[ -n "$(find "$ordner/Core" ! -type f ! -type d)" ]; then
		fehler "Die Sicherung ist unvollständig oder beschädigt. Es wurde nichts verändert."
	fi
	melde "Sicherung: $ordner"
	melde "  vom $(lies_angabe "$ordner" erstellt), Riegel $version_sicherung, $(printf '%s\n' "$soll" | wc -l) Dateien, vollständig"
	melde "Sperrliste, Passwort, Geräte, Einstellungen und Verlauf auf diesem Rechner werden dadurch ersetzt."
	frage "Sicherung übernehmen?" || {
		melde "Abgebrochen. Es wurde nichts verändert."
		exit 0
	}
	bisher=$ALTBESTAND/Vor-Uebernahme-$(date +%Y%m%d-%H%M%S)
	# Ersetzt die Daten des Webfilters. Der Agent beginnt ohne Zwischenspeicher: Sonst lehnte er
	# eine Sperrliste ab, die älter ist als seine letzte.
	setze_daten() {
		halte_dienste_an
		rm -rf "$CORE"
		cp -R "$1" "$CORE"
		# Ein USB-Stick kennt keine Rechte: Alles gehört danach nur dem Webfilter-Konto.
		find "$CORE" -type d -exec chmod 0700 {} +
		find "$CORE" -type f -exec chmod 0600 {} +
		rm -f "$AGENT/geraet-v2.json" "$AGENT/policy-v2.json"
		richte_ordner_ein
	}
	PHASE=vorbereitung
	# shellcheck disable=SC2317,SC2329 # läuft über trap
	nimm_uebernahme_zurueck() {
		code=$?
		[ "$code" -ne 0 ] || return 0
		if [ "$PHASE" = tausch ]; then
			warne "Übernehmen nicht gelungen. Stelle die bisherigen Daten wieder her …"
			setze_daten "$bisher/Core"
		fi
		if (starte_dienste); then
			warne "Riegel läuft wieder mit den bisherigen Daten."
		else
			warne "Riegel startet nicht. Die bisherigen Daten liegen unter $bisher"
		fi
	}
	trap nimm_uebernahme_zurueck EXIT
	halte_dienste_an
	install -d -m 0700 "$ALTBESTAND" "$bisher"
	cp -a "$CORE" "$bisher/Core"
	PHASE=tausch
	setze_daten "$ordner/Core"
	[ "$(pruefsummen "$DATEN")" = "$soll" ] || fehler "Die Daten kamen nicht vollständig an."
	melde "Starte Riegel …"
	starte_dienste
	trap - EXIT
	melde ""
	melde "Fertig: Riegel läuft mit den Daten aus der Sicherung."
	melde "  Oberfläche: http://$WEB (nur auf diesem Rechner). Es gilt das Passwort aus der Sicherung."
	melde "  Router:     Prüfe, ob die Portfreigaben (443, für Android auch 853) auf diesen Rechner zeigen."
	melde "  Bisherige Daten dieses Rechners: $bisher"
	exit 0
fi

# ----------------------------- Zurück -----------------------------
if [ "$ZURUECK" -eq 1 ]; then
	sicherung=$(neueste_sicherung)
	[ -n "$sicherung" ] || fehler "Keine Sicherung einer Aktualisierung gefunden."
	melde "Sicherung: $sicherung"
	melde "Änderungen seit der Aktualisierung gehen dabei verloren."
	frage "Vorige Version wiederherstellen?" || {
		melde "Abgebrochen. Es wurde nichts verändert."
		exit 0
	}
	stelle_wieder_her "$sicherung"
	exit 0
fi

# ----------------------------- Entfernen -----------------------------
if [ "$ENTFERNEN" -eq 1 ]; then
	if [ ! -e "$PROGRAMM" ] && [ ! -f "$UNITS/$CORE_DIENST.service" ]; then
		melde "Riegel ist auf diesem Rechner nicht installiert."
		if [ "$DATEN_LOESCHEN" -eq 1 ] && [ -d "$DATEN" ] && frage "Übrige Daten unter $DATEN löschen?"; then
			entferne_riegel daten
			melde "Daten gelöscht."
		fi
		exit 0
	fi
	melde "Riegel wird von diesem Rechner entfernt. Die Sperren gelten hier dann nicht mehr,"
	melde "und deine Geräte erreichen Riegel unterwegs nicht mehr."
	[ "$DATEN_LOESCHEN" -eq 0 ] || melde "Auch Sperrliste, Einstellungen, Schlüssel und Sicherungen werden gelöscht."
	frage "Riegel entfernen?" || {
		melde "Abgebrochen. Es wurde nichts verändert."
		exit 0
	}
	if [ "$DATEN_LOESCHEN" -eq 1 ]; then entferne_riegel daten; else entferne_riegel; fi
	melde ""
	melde "Fertig: Riegel ist entfernt."
	if [ "$DATEN_LOESCHEN" -eq 0 ] && [ -d "$DATEN" ]; then
		melde "  Die Daten liegen weiter unter $DATEN. Eine neue Installation übernimmt sie."
		melde "  Ganz löschen: sudo $0 --entfernen --daten-loeschen"
	fi
	exit 0
fi

# ----------------------------- Paket prüfen -----------------------------
NEU=$HIER/sainfra
[ -f "$NEU" ] || fehler "sainfra fehlt neben diesem Skript ($HIER). Bitte das Skript aus dem entpackten Paket starten."
[ "$NEU" != "$PROGRAMM" ] || fehler "Bitte das Skript aus dem entpackten Paket starten, nicht aus $PROGRAMM_ORDNER."
chmod 0755 "$NEU"
VERSION_NEU=$(lies_build "$NEU" version)
COMMIT_NEU=$(lies_build "$NEU" commit)
STAND_NEU=$(lies_build "$NEU" arbeitsbaum)
[ -n "$COMMIT_NEU" ] || fehler "sainfra aus dem Paket startet nicht. Passt das Paket zu diesem Rechner ($(uname -m))?"
case "$VERSION_NEU" in [0-4].*) fehler "Dieses Paket ($VERSION_NEU) ist kein Riegel ab Version 5." ;; esac
[ "$STAND_NEU" = sauber ] || fehler "Dieses Paket ($VERSION_NEU, $STAND_NEU) ist kein geprüfter Riegel-Build."
KURZ_NEU=$(printf '%s' "$COMMIT_NEU" | cut -c1-12)

# ----------------------------- Neu einrichten -----------------------------
if [ ! -e "$PROGRAMM" ] && [ ! -f "$UNITS/$CORE_DIENST.service" ]; then
	DATEN_VORHER=0
	[ -d "$DATEN" ] && DATEN_VORHER=1
	KONTO_VORHER=0
	[ -f "$CORE/sainfra.json" ] && KONTO_VORHER=1
	ZURUECKNEHMEN=1
	# shellcheck disable=SC2317,SC2329 # läuft über trap
	nimm_zurueck() {
		code=$?
		if [ "$ZURUECKNEHMEN" -eq 1 ] && [ "$code" -ne 0 ]; then
			warne "Einrichtung nicht gelungen. Nehme die angefangene Einrichtung zurück …"
			if [ "$DATEN_VORHER" -eq 1 ]; then entferne_riegel || true; else entferne_riegel daten || true; fi
		fi
	}
	trap nimm_zurueck EXIT
	melde "Richte Riegel $VERSION_NEU neu ein (Commit $KURZ_NEU) …"
	richte_ordner_ein
	install -d -m 0755 "$PROGRAMM_ORDNER"
	install -m 0755 "$NEU" "$PROGRAMM"
	schreibe_dienste
	systemctl enable "$CORE_DIENST" "$AGENT_DIENST" >/dev/null 2>&1
	melde "Starte Riegel …"
	starte_dienste
	[ "$(lies_build "$PROGRAMM" commit)" = "$COMMIT_NEU" ] || fehler "Das eingerichtete Programm meldet einen anderen Stand."
	ZURUECKNEHMEN=0
	trap - EXIT
	firewall=$(firewall_auf) || firewall="nicht freigegeben, bitte TCP $DOH_PORT selbst freigeben"
	richte_menue_ein || warne "Eintrag im Anwendungsmenü nicht eingerichtet."
	melde ""
	melde "Fertig: Riegel $VERSION_NEU ist eingerichtet (Commit $KURZ_NEU)."
	melde "  Oberfläche: http://$WEB (nur auf diesem Rechner, auch im Anwendungsmenü unter Riegel)."
	if [ "$KONTO_VORHER" -eq 1 ]; then
		melde "              Die vorhandenen Daten sind übernommen, es gilt dein bisheriges Passwort."
	else
		melde "              Dort legst du das Adminpasswort fest."
		melde "  Umzug:      Eine Sicherung vom alten Rechner übernimmst du mit"
		melde "              sudo $INSTALLIERTES_SKRIPT --uebernehmen ORDNER"
	fi
	melde "  Firewall:   $firewall"
	melde "  Daten:      $DATEN"
	melde "  Entfernen:  sudo $INSTALLIERTES_SKRIPT --entfernen"
	exit 0
fi

# ----------------------------- Aktualisieren -----------------------------
[ -e "$PROGRAMM" ] || fehler "Unvollständige Installation: Dienst $CORE_DIENST vorhanden, aber $PROGRAMM fehlt. Bitte zuerst mit --entfernen aufräumen."
VERSION_ALT=$(lies_build "$PROGRAMM" version)
COMMIT_ALT=$(lies_build "$PROGRAMM" commit)
melde "Installiert: ${VERSION_ALT:-unbekannt} (Commit $(printf '%s' "${COMMIT_ALT:-unbekannt}" | cut -c1-12))"
melde "Paket:       $VERSION_NEU (Commit $KURZ_NEU)"
if [ "$COMMIT_ALT" = "$COMMIT_NEU" ]; then
	[ -f "$MENUE" ] || richte_menue_ein || true
	melde "Diese Version ist bereits installiert. Es wurde nichts verändert."
	exit 0
fi

ordner=$ALTBESTAND/Riegel-Aktualisierung-$(date +%Y%m%d-%H%M%S)
# Vor dem Austausch: bei einem Fehler nur die Dienste wieder starten. Danach: alles zurück.
PHASE=vorbereitung
# shellcheck disable=SC2317,SC2329 # läuft über trap
nimm_aktualisierung_zurueck() {
	code=$?
	[ "$code" -ne 0 ] || return 0
	case "$PHASE" in
	vorbereitung)
		warne "Aktualisierung abgebrochen, bevor etwas ersetzt wurde. Die bisherige Version läuft weiter."
		systemctl start "$CORE_DIENST" "$AGENT_DIENST" || true
		;;
	tausch)
		warne "Aktualisierung nicht gelungen. Stelle die vorige Version wieder her …"
		(stelle_wieder_her "$ordner") || warne "Wiederherstellen nicht vollständig. Sicherung: $ordner"
		;;
	esac
}
trap nimm_aktualisierung_zurueck EXIT
melde "Halte die Dienste an …"
halte_dienste_an
melde "Sichere Programm und Daten …"
install -d -m 0700 "$ALTBESTAND"
mkdir -p "$ordner/programm" "$ordner/daten" "$ordner/dienste"
cp -a "$PROGRAMM" "$ordner/programm/sainfra"
for teil in Core Agent; do
	if [ -d "$DATEN/$teil" ]; then cp -a "$DATEN/$teil" "$ordner/daten/$teil"; fi
done
for d in "$CORE_DIENST" "$AGENT_DIENST"; do
	if [ -f "$UNITS/$d.service" ]; then cp "$UNITS/$d.service" "$ordner/dienste/$d.service"; fi
done
melde "Sicherung: $ordner"

PHASE=tausch
melde "Ersetze das Programm …"
richte_ordner_ein
install -m 0755 "$NEU" "$PROGRAMM"
[ -z "${RIEGEL_TEST_FEHLER_NACH_TAUSCH:-}" ] || fehler "Testfehler nach dem Austausch (nur CI)."
schreibe_dienste
systemctl enable "$CORE_DIENST" "$AGENT_DIENST" >/dev/null 2>&1
melde "Starte Riegel …"
starte_dienste
[ "$(lies_build "$PROGRAMM" commit)" = "$COMMIT_NEU" ] || fehler "Nach dem Austausch meldet das Programm einen anderen Stand."
PHASE=fertig
trap - EXIT
firewall=$(firewall_auf) || firewall="nicht freigegeben, bitte TCP $DOH_PORT selbst freigeben"
richte_menue_ein || warne "Eintrag im Anwendungsmenü nicht eingerichtet."
melde ""
melde "Fertig: Riegel $VERSION_NEU läuft (Commit $KURZ_NEU)."
melde "  Oberfläche:  http://$WEB (nur auf diesem Rechner)"
melde "  Firewall:    $firewall"
melde "  Sicherung:   $ordner"
melde "  Zurück zur vorigen Version: sudo $INSTALLIERTES_SKRIPT --zurueck"
