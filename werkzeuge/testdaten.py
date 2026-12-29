"""Legt über die Weboberfläche einen Testbestand an und prüft ihn nach einer Aktualisierung.

Die Installer-Prüfungen der CI legen ihn mit einer älteren Version an und prüfen ihn nach
Aktualisierung, Rückweg, Zurück, Neuinstallation auf den vorhandenen Daten und Umzug.
„herunterladen“ und „hochladen“ gehen den Weg der Oberfläche: Sicherung als Datei holen und auf
einem frisch installierten Riegel übernehmen.
„ergaenzen“ schreibt bei angehaltenem Webfilter direkt in dessen Datenordner, was sich ohne
echten DuckDNS-Namen und ohne Google nicht über die Oberfläche anlegen lässt.
Alle Werte sind Testwerte; es werden keine echten Daten verarbeitet.
"""
import argparse
import base64
import datetime
import http.cookiejar
import json
import os
import time
import urllib.error
import urllib.request

PASSWORT = "Testdaten-Passwort-2026!"
REGELN = [("testdaten-normal.example", "normal"), ("testdaten-erweitert.example", "key")]
GERAET = {"id": "testdaten0001", "name": "Testhandy", "art": "android", "token": "testdaten-token-ohne-funktion",
          "dot": "testdaten0001", "erstellt": "2026-12-01T10:00:00Z"}
VERLAUF = {"an": True, "monate": 6}
GOOGLE = {"client_id": "testdaten.apps.googleusercontent.com", "ordner": "Testdaten"}
BESUCHT = "besucht.example"

parser = argparse.ArgumentParser()
parser.add_argument("modus", choices=["anlegen", "ergaenzen", "pruefen", "herunterladen", "hochladen"])
parser.add_argument("--basis", default="http://127.0.0.1:8053")
parser.add_argument("--heimnetz", action="store_true", help="Heimnetz-Anschluss auf Port 5300 einrichten bzw. prüfen")
parser.add_argument("--core", help="Nur ergaenzen: Datenordner des angehaltenen Webfilters")
parser.add_argument("--datei", help="Nur herunterladen und hochladen: die Sicherung")
parser.add_argument("--merke", required=True, help="Datei, in der anlegen festhält, was pruefen erwartet")
parser.add_argument("--warten", type=float, default=90)
args = parser.parse_args()

opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))


def api(pfad, daten=None, methode=None, ansicht="", lies=json.load):
    headers = {"Content-Type": "application/json", "X-SAInfra": "1"}
    if ansicht:
        headers["X-SAInfra-Ansicht"] = ansicht
    body = None if daten is None else json.dumps(daten).encode()
    req = urllib.request.Request(args.basis + pfad, data=body, headers=headers, method=methode)
    try:
        with opener.open(req, timeout=30) as antwort:
            return lies(antwort)
    except urllib.error.HTTPError as fehler:
        raise RuntimeError(f"{methode or ('POST' if body else 'GET')} {pfad}: {fehler.code} {fehler.read()[:300]!r}") from None


def warte_bereit():
    ende, letzter = time.time() + args.warten, None
    while time.time() < ende:
        try:
            if api("/api/bereit").get("bereit") is True:
                return
        except (OSError, RuntimeError, ValueError) as fehler:
            letzter = fehler
        time.sleep(0.5)
    raise RuntimeError(f"Riegel nicht bereit: {letzter}")


def ergaenzen(core):
    """Gerät, Verlauf und Google-Zugang; ohne eingeschalteten Zugang, damit nichts nach draußen fragt."""
    pfad = os.path.join(core, "sainfra.json")
    with open(pfad, encoding="utf-8") as datei:
        zustand = json.load(datei)
    zustand.update(doh={"aktiv": False, "geraete": [GERAET]}, verlauf=VERLAUF, google=GOOGLE)
    with open(pfad, "w", encoding="utf-8") as datei:
        json.dump(zustand, datei, ensure_ascii=False, indent=2)
    tag = (datetime.date.today() - datetime.timedelta(days=1)).isoformat()
    ordner = os.path.join(core, "verlauf")
    # Ohne mode=0o700: Unter Windows dürfte sonst nur der Ersteller hinein, nicht der Webfilter.
    os.makedirs(ordner, exist_ok=True)
    tagesdatei = os.path.join(ordner, tag + ".jsonl")
    with open(tagesdatei, "w", encoding="utf-8", newline="\n") as datei:
        datei.write(json.dumps({"g": GERAET["id"], "w": BESUCHT, "von": tag + "T12:00:00Z",
                                "bis": tag + "T12:05:00Z", "n": 3}) + "\n")
    if hasattr(os, "chown"):  # Linux: Die neuen Dateien gehören wie sainfra.json dem Dienstkonto.
        os.chmod(ordner, 0o700)
        besitz = os.stat(pfad)
        for neu in (ordner, tagesdatei):
            os.chown(neu, besitz.st_uid, besitz.st_gid)
    with open(args.merke, encoding="utf-8") as datei:
        erwartet = json.load(datei)
    erwartet["verlauf_tag"] = tag
    with open(args.merke, "w", encoding="utf-8") as datei:
        json.dump(erwartet, datei)
    print("Testbestand ergänzt: Gerät, Verlauf und Google-Zugang.")


if args.modus == "ergaenzen":
    ergaenzen(args.core)
    raise SystemExit

def herunterladen(pfad):
    inhalt = api("/api/sicherung", {"passwort": PASSWORT}, lies=lambda antwort: antwort.read())
    assert BESUCHT.encode() not in inhalt and REGELN[0][0].encode() not in inhalt, "Sicherung ist nicht verschlüsselt"
    with open(pfad, "wb") as datei:
        datei.write(inhalt)
    print(f"Sicherung heruntergeladen: {len(inhalt)} Bytes.")


def hochladen(pfad):
    """Auf einem frischen Riegel; danach beendet es sich, und die Dienstverwaltung startet es neu."""
    assert api("/api/start")["eingerichtet"] is False, "Riegel ist schon eingerichtet"
    with open(pfad, "rb") as datei:
        inhalt = base64.b64encode(datei.read()).decode()
    api("/api/sicherung/uebernehmen", {"datei": inhalt, "passwort": PASSWORT, "schluessel": ""})
    ende = time.time() + args.warten
    while time.time() < ende:
        try:
            if api("/api/start")["eingerichtet"] and api("/api/bereit").get("bereit") is True:
                print("Sicherung übernommen, Riegel ist neu gestartet.")
                return
        except (OSError, RuntimeError, ValueError):
            pass
        time.sleep(0.5)
    raise RuntimeError("Riegel ist nach dem Übernehmen nicht wieder da")


warte_bereit()
start = api("/api/start")
if args.modus in ("herunterladen", "hochladen"):
    api("/api/lokal/sitzung", {})
    (herunterladen if args.modus == "herunterladen" else hochladen)(args.datei)
    raise SystemExit

if args.modus == "anlegen":
    # Wie beim ersten Öffnen auf dem Rechner: lokale Sitzung, dann das Adminpasswort festlegen.
    api("/api/lokal/sitzung", {})
    api("/api/konto/passwort", {"neu": PASSWORT})
    schluessel = api("/api/einrichtung")["schluessel"]
    api("/api/einrichtung", {"schluessel": schluessel})
    for wert, schutz in REGELN:
        vorschau = api("/api/v2/ziele/pruefen", {"ziel_typ": "domain", "wert": wert, "subdomains": True})
        api("/api/v2/regeln", {**vorschau["ziel"], "erwarteter_stand": vorschau["stand"],
                               "vorschau_hash": vorschau["vorschau_hash"], "schutz": schutz,
                               "bestaetigt": True})
    erwartet = {"heimnetz": ""}
    if args.heimnetz:
        adressen = api("/api/heimnetz").get("adressen") or []
        assert adressen, "Keine private IPv4-Adresse für den Heimnetz-Anschluss gefunden"
        erwartet["heimnetz"] = adressen[0] + ":5300"
        api("/api/heimnetz", {"adresse": erwartet["heimnetz"]})
    with open(args.merke, "w", encoding="utf-8") as datei:
        json.dump(erwartet, datei)
    print("Testbestand angelegt" + (f", Heimnetz-Anschluss {erwartet['heimnetz']}" if args.heimnetz else "") + ".")
else:
    assert start.get("konto") is True, start
    api("/api/lokal/sitzung", {})
    if api("/api/app/zugang").get("rolle") != "admin":
        api("/api/app/entsperren", {"passwort": PASSWORT})
    status = api("/api/status")
    assert status.get("eingerichtet") is True, status
    ansicht = api("/api/filteransicht/oeffnen", {"passwort": PASSWORT})["token"]
    regeln = {r["wert"]: r for r in api("/api/v2/regeln?limit=100", ansicht=ansicht)["regeln"]}
    for wert, schutz in REGELN:
        assert wert in regeln, (wert, sorted(regeln))
        assert regeln[wert]["schutz"] == schutz and regeln[wert]["aktiv"] is True, regeln[wert]
    with open(args.merke, encoding="utf-8") as datei:
        erwartet = json.load(datei)
    heimnetz = api("/api/heimnetz")
    assert heimnetz["gespeichert"]["adresse"] == erwartet["heimnetz"], heimnetz
    if tag := erwartet.get("verlauf_tag"):
        geraete = [(g["id"], g["name"], g["art"]) for g in api("/api/doh")["geraete"]]
        assert geraete == [(GERAET["id"], GERAET["name"], GERAET["art"])], geraete
        frist = api("/api/verlauf/einstellungen", ansicht=ansicht)
        assert {k: frist[k] for k in VERLAUF} == VERLAUF, frist
        google = api("/api/google", ansicht=ansicht)
        assert {k: google[k] for k in GOOGLE} == GOOGLE, google
        besuche = api("/api/verlauf?tag=" + tag, ansicht=ansicht)["besuche"]
        assert [(b["geraet"], b["website"]) for b in besuche] == [(GERAET["id"], BESUCHT)], besuche
    print(f"Testbestand vollständig: {len(REGELN)} Regeln" + (", Heimnetz-Anschluss" if erwartet["heimnetz"] else "")
          + (", Gerät, Verlauf und Google-Zugang" if tag else "") + ".")
