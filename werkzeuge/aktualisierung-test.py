"""CI: aktualisiert ein installiertes Riegel wie in der Oberfläche: suchen, starten, Ergebnis abwarten.

„--erwartet fehler“ verlangt eine Meldung mit dem Text aus --text, und die alte Version läuft weiter.
Sonst ist --erwartet der Commit, der danach installiert sein und antworten muss.
"""
import argparse
import http.cookiejar
import json
import subprocess
import time
import urllib.error
import urllib.request

p = argparse.ArgumentParser()
p.add_argument("--programm", required=True)
p.add_argument("--erwartet", required=True)
p.add_argument("--text", default="")
args = p.parse_args()
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))


def api(pfad, daten=None):
    body = None if daten is None else json.dumps(daten).encode()
    req = urllib.request.Request("http://127.0.0.1:8053" + pfad, data=body, headers={"Content-Type": "application/json", "X-SAInfra": "1"})
    try:
        with opener.open(req, timeout=40) as antwort:
            return json.load(antwort)
    except urllib.error.HTTPError as fehler:
        raise RuntimeError(f"{pfad}: {fehler.code} {fehler.read()[:300]!r}") from None


def commit():
    return json.loads(subprocess.check_output([args.programm, "version", "--json"]))["commit"]


def warte(text, frage, sekunden):
    ende, letzter = time.time() + sekunden, None
    while time.time() < ende:
        try:
            if (wert := frage()):
                return wert
        except (OSError, RuntimeError, ValueError) as fehler:
            letzter = fehler
        time.sleep(1)
    raise SystemExit(f"Nicht eingetreten: {text} ({letzter})")


vorher = commit()
warte("lokale Sitzung", lambda: api("/api/lokal/sitzung", {}), 60)
warte("der Agent meldet sich", lambda: api("/api/aktualisierung")["moeglich"], 60)
gefunden = api("/api/aktualisierung/suchen", {})
assert gefunden["neuer"] is True and gefunden["neueste"] == "9.9.9", gefunden
api("/api/aktualisierung/starten", {})
if args.erwartet == "fehler":
    fehler = warte("Fehlermeldung", lambda: api("/api/aktualisierung")["fehler"], 240)
    assert args.text in fehler, fehler
    assert commit() == vorher
    print(f"ok: abgelehnt mit „{fehler}“")
else:
    warte("neuer Stand", lambda: commit() == args.erwartet and api("/api/bereit")["bereit"], 300)
    # Der neue Agent räumt auf, sobald der Installer fertig ist, und kann danach wieder aktualisieren.
    warte("der neue Agent meldet sich", lambda: api("/api/aktualisierung")["moeglich"], 90)
    assert api("/api/aktualisierung")["fehler"] == ""
    print("ok: über die Oberfläche aktualisiert")
