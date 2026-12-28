"""CI: spielt GitHub Releases auf 127.0.0.1 nach, um installieren.sh und installieren.ps1 zu prüfen.

Packt einen Paketordner so wie ein Release und beantwortet /gut, /falsch (andere Prüfsumme),
/ohne (keine Prüfsumme) und /leer (kein Paket) im Aufbau der GitHub-Schnittstelle. Die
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

puffer = io.BytesIO()
if args.art == "Windows":
    name = "Riegel-9.9.9-Windows.zip"
    with zipfile.ZipFile(puffer, "w", zipfile.ZIP_DEFLATED) as archiv:
        for datei in sorted(Path(args.paket).iterdir()):
            archiv.write(datei, datei.name)
else:
    name = "Riegel-9.9.9-Linux.tar.gz"
    with tarfile.open(fileobj=puffer, mode="w:gz") as archiv:
        for datei in sorted(Path(args.paket).iterdir()):
            archiv.add(datei, arcname=datei.name)
inhalt = puffer.getvalue()
summe = hashlib.sha256(inhalt).hexdigest()
basis = f"http://127.0.0.1:{args.port}"


def antwort(digest, namen):
    dateien = [{"url": f"{basis}/x", "id": i, "name": n, "label": "", "uploader": {"login": "bot", "id": 1},
                "content_type": "application/octet-stream", "state": "uploaded", "size": len(inhalt),
                "digest": digest, "browser_download_url": f"{basis}/{n}"} for i, n in enumerate(namen)]
    return json.dumps({"tag_name": "v9.9.9", "name": "Riegel 9.9.9", "assets": dateien,
                       "body": 'Text mit {Klammern}, "name": "Riegel-0.0.1-Linux.tar.gz"'}).encode()


andere = ["Riegel-9.9.9-Browser-Erweiterung.zip", "Riegel-9.9.9-Windows-ARM.zip", "Riegel-9.9.9-Raspberry-Pi.tar.gz"]
seiten = {
    "/gut": antwort("sha256:" + summe, andere + [name]),
    "/falsch": antwort("sha256:" + "0" * 64, [name]),
    "/ohne": antwort(None, [name]),
    "/leer": antwort("sha256:" + summe, andere),
    "/" + name: inhalt,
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
            "application/octet-stream" if self.path == "/" + name else "application/json; charset=utf-8")
        self.send_response(200)
        self.send_header("Content-Type", art)
        self.send_header("Content-Length", str(len(daten)))
        self.end_headers()
        self.wfile.write(daten)


http.server.ThreadingHTTPServer(("127.0.0.1", args.port), Antwort).serve_forever()
