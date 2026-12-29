#!/bin/bash
# CI: prüft die Installation mit einem Befehl unter Linux (installieren.sh): Ein Paket mit falscher
# oder fehlender Prüfsumme wird abgelehnt, das richtige installiert, ein zweiter Aufruf ändert nichts.
# Danach dasselbe über die Oberfläche: Ein installiertes älteres Riegel aktualisiert sich selbst.
# GitHub spielt werkzeuge/release-attrappe.py nach.
# Nur für GitHub-Runner gedacht; verändert Dienste, Benutzer und /etc/hosts.
#   werkzeuge/befehl-test.sh PAKET COMMIT PAKET_ALT COMMIT_ALT
set -euo pipefail
[ -n "${CI:-}" ] || { echo "Dieser Test verändert den Rechner und läuft nur in der CI." >&2; exit 1; }
PAKET=$(realpath "$1")
COMMIT=$2
ALT=$(realpath "$3")
COMMIT_ALT=$4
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

# Die Dienste fragen die Attrappe statt GitHub. Zusatzdateien von systemd übersteht das Aktualisieren.
quelle() {
	for d in sainfra-core sainfra-agent; do
		sudo mkdir -p "/etc/systemd/system/$d.service.d"
		printf '[Service]\nEnvironment=RIEGEL_QUELLE=http://127.0.0.1:%s/%s\n' "$PORT" "$1" | sudo tee "/etc/systemd/system/$d.service.d/test.conf" >/dev/null
	done
	sudo systemctl daemon-reload
	sudo systemctl restart sainfra-core sainfra-agent
}
knopf() { python3 werkzeuge/aktualisierung-test.py --programm /opt/sainfra/sainfra "$@"; }
zeige_logs() { sudo tail -n 40 /var/lib/sainfra/Aktualisierung/protokoll.txt /var/lib/sainfra/Agent/sainfra.log 2>/dev/null || true; sudo journalctl -u riegel-aktualisierung -u sainfra-agent -u sainfra-core --no-pager -n 60 || true; }
trap 'zeige_logs' ERR
sudo "$ALT/riegel-installieren.sh"
quelle falsch
knopf --erwartet fehler --text "Prüfsumme stimmt nicht"
quelle defekt
knopf --erwartet fehler --text "nicht gelungen"
sudo grep -q Testfehler /var/lib/sainfra/Aktualisierung/protokoll.txt
[ "$(stand)" = "$COMMIT_ALT" ]
quelle gut
knopf --erwartet "$COMMIT"
systemctl is-active --quiet sainfra-core sainfra-agent
for _ in $(seq 1 60); do sudo test -e /var/lib/sainfra/Aktualisierung || break; sleep 1; done
if sudo test -e /var/lib/sainfra/Aktualisierung; then echo "Reste der Aktualisierung." >&2; zeige_logs; exit 1; fi
sudo rm -rf /etc/systemd/system/sainfra-core.service.d /etc/systemd/system/sainfra-agent.service.d
sudo /opt/sainfra/riegel-installieren.sh --entfernen --daten-loeschen --bestaetigt
echo "Aktualisieren über die Oberfläche unter Linux geprüft."
