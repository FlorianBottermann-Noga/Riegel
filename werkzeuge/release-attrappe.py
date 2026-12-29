"""CI: spielt GitHub Releases auf 127.0.0.1 nach, um installieren.sh und installieren.ps1 zu prüfen.

Packt einen Paketordner so wie ein Release und beantwortet /gut, /falsch (andere Prüfsumme),
/ohne (keine Prüfsumme), /leer (kein Paket) und /defekt (der Installer im Paket scheitert) im Aufbau der GitHub-Schnittstelle. Die
Installationsskripte liefert es wie raw.githubusercontent.com als Text aus.
"""
import argparse
import hashlib
import http.server
import io
import json
from pathlib import Path
import tarfile
import zipfile

p = argparse.ArgumentParser()
p.add_argument("--paket", required=True)
p.add_argument("--art", choices=["Windows", "Linux"], required=True)
p.add_argument("--port", type=int, required=True)
args = p.parse_args()

puffer, defekt = io.BytesIO(), io.BytesIO()
if args.art == "Windows":
    name = "Riegel-9.9.9-Windows.zip"
    with zipfile.ZipFile(puffer, "w", zipfile.ZIP_DEFLATED) as archiv:
        for datei in sorted(Path(args.paket).iterdir()):
            archiv.write(datei, datei.name)
    with zipfile.ZipFile(defekt, "w") as archiv:
        archiv.writestr("riegel-installieren.ps1", "throw 'Testfehler'")
else:
    name = "Riegel-9.9.9-Linux.tar.gz"
    with tarfile.open(fileobj=puffer, mode="w:gz") as archiv:
        for datei in sorted(Path(args.paket).iterdir()):
            archiv.add(datei, arcname=datei.name)
    with tarfile.open(fileobj=defekt, mode="w:gz") as archiv:
        skript = b"echo Testfehler >&2; exit 3\n"
        eintrag = tarfile.TarInfo("riegel-installieren.sh")
        eintrag.size = len(skript)
        archiv.addfile(eintrag, io.BytesIO(skript))
inhalt = puffer.getvalue()
summe = hashlib.sha256(inhalt).hexdigest()
summe_defekt = hashlib.sha256(defekt.getvalue()).hexdigest()
basis = f"http://127.0.0.1:{args.port}"


def antwort(digest, namen, pfad=""):
    dateien = [{"url": f"{basis}/x", "id": i, "name": n, "label": "", "uploader": {"login": "bot", "id": 1},
                "content_type": "application/octet-stream", "state": "uploaded", "size": len(inhalt),
                "digest": digest, "browser_download_url": f"{basis}/{pfad}{n}"} for i, n in enumerate(namen)]
    return json.dumps({"tag_name": "v9.9.9", "name": "Riegel 9.9.9", "assets": dateien,
                       "body": 'Text mit {Klammern}, "name": "Riegel-0.0.1-Linux.tar.gz"'}).encode()


andere = ["Riegel-9.9.9-Browser-Erweiterung.zip", "Riegel-9.9.9-Windows-ARM.zip", "Riegel-9.9.9-Raspberry-Pi.tar.gz"]
seiten = {
    "/gut": antwort("sha256:" + summe, andere + [name]),
    "/falsch": antwort("sha256:" + "0" * 64, [name]),
    "/ohne": antwort(None, [name]),
    "/leer": antwort("sha256:" + summe, andere),
    "/defekt": antwort("sha256:" + summe_defekt, [name], "defekt/"),
    "/" + name: inhalt,
    "/defekt/" + name: defekt.getvalue(),
    "/installieren.sh": Path("installieren.sh").read_bytes(),
    "/installieren.ps1": Path("installieren.ps1").read_bytes(),
}


class Antwort(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        daten = seiten.get(self.path)
        if daten is None:
            self.send_error(404)
            return
        art = "text/plain; charset=utf-8" if self.path.startswith("/installieren") else (
            "application/octet-stream" if self.path.endswith("/" + name) else "application/json; charset=utf-8")
        self.send_response(200)
        self.send_header("Content-Type", art)
        self.send_header("Content-Length", str(len(daten)))
        self.end_headers()
        self.wfile.write(daten)


http.server.ThreadingHTTPServer(("127.0.0.1", args.port), Antwort).serve_forever()
