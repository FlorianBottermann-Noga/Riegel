#!/bin/bash
# CI: prüft die Installation mit einem Befehl unter Linux (installieren.sh): Ein Paket mit falscher
# oder fehlender Prüfsumme wird abgelehnt, das richtige installiert, ein zweiter Aufruf ändert nichts.
# GitHub spielt werkzeuge/release-attrappe.py nach.
# Nur für GitHub-Runner gedacht; verändert Dienste, Benutzer und /etc/hosts.
#   werkzeuge/befehl-test.sh PAKET COMMIT
set -euo pipefail
[ -n "${CI:-}" ] || { echo "Dieser Test verändert den Rechner und läuft nur in der CI." >&2; exit 1; }
PAKET=$(realpath "$1")
COMMIT=$2
PORT=8099

python3 werkzeuge/release-attrappe.py --paket "$PAKET" --art Linux --port "$PORT" 2>/dev/null &
SERVER=$!
trap 'kill "$SERVER" 2>/dev/null || true' EXIT
curl -fsS --retry 20 --retry-connrefused --retry-delay 1 -o /dev/null "http://127.0.0.1:$PORT/gut"

befehl() { curl -fsSL "http://127.0.0.1:$PORT/installieren.sh" | sudo RIEGEL_QUELLE="http://127.0.0.1:$PORT/$1" sh; }
stand() { /opt/sainfra/sainfra version --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["commit"])'; }

for fall in falsch ohne leer fehlt; do
	if befehl "$fall"; then echo "Fall $fall hätte scheitern müssen." >&2; exit 1; fi
	[ ! -e /opt/sainfra ] || { echo "Fall $fall hat etwas installiert." >&2; exit 1; }
	echo "ok: $fall abgelehnt"
done
befehl gut
[ "$(stand)" = "$COMMIT" ]
curl -fsS --max-time 5 http://127.0.0.1:8053/api/bereit | grep >/dev/null '"bereit":true'
echo "ok: mit einem Befehl installiert"
befehl gut
[ "$(stand)" = "$COMMIT" ]
echo "ok: zweiter Aufruf"
[ -z "$(find /tmp -maxdepth 2 -name paket.tar.gz 2>/dev/null)" ] || { echo "Reste in /tmp." >&2; exit 1; }
sudo /opt/sainfra/riegel-installieren.sh --entfernen --daten-loeschen --bestaetigt
echo "Installation mit einem Befehl unter Linux geprüft."
