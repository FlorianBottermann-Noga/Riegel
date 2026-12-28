"""Startet das echte Programm auf einem GitHub-Runner und prueft Bereitschaft, Herkunft und Neustart."""
import argparse
import http.cookiejar
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

parser = argparse.ArgumentParser()
parser.add_argument("--binary", required=True)
parser.add_argument("--commit", required=True)
args = parser.parse_args()

def request(opener, base, path, data=None, view=""):
    body = None if data is None else json.dumps(data).encode()
    headers = {"Content-Type": "application/json", "X-SAInfra": "1"}
    if view:
        headers["X-SAInfra-Ansicht"] = view
    req = urllib.request.Request(base + path, data=body, headers=headers)
    with opener.open(req, timeout=5) as response:
        return json.load(response)

def wait_ready(opener, base, process):
    last = None
    for _ in range(80):
        if process.poll() is not None:
            raise RuntimeError("Riegel wurde vor der Bereitschaft beendet")
        try:
            result = request(opener, base, "/api/bereit")
            if result.get("bereit") is True and result.get("dns") == "bereit":
                return
        except (OSError, ValueError) as error:
            last = error
        time.sleep(0.25)
    raise RuntimeError(f"Riegel nicht bereit: {last}")

with tempfile.TemporaryDirectory(prefix="sainfra-ci-") as directory:
    process = None
    binary = str(Path(args.binary).resolve())
    logfile = open(Path(directory) / "prozess.log", "w+", encoding="utf-8")
    try:
        info = json.loads(subprocess.check_output([binary, "version", "--json"], text=True).strip())
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        command = [binary, "lokal", "--daten", str(Path(directory) / "daten"),
                   "--web", f"127.0.0.1:{port}", "--dns", "127.0.0.1:0"]

        def start():
            return subprocess.Popen(command, stdout=logfile, stderr=logfile,
                                    env={**os.environ, "CI": "true"})

        process = start()
        base = f"http://127.0.0.1:{port}"
        assert info["commit"] == args.commit, info
        assert info["arbeitsbaum"] == "sauber", info
        assert info["version"] == Path("VERSION").read_text().strip(), info
        opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        wait_ready(opener, base, process)
        try:
            request(opener, base, "/api/status")
        except urllib.error.HTTPError as error:
            assert error.code == 401, error
        else:
            raise AssertionError("Status ohne Anmeldung erreichbar")
        with opener.open(base + "/", timeout=5) as response:
            assert b"app.js" in response.read()
        password = "SAInfra-Testpasswort-2026!"
        request(opener, base, "/api/lokal/sitzung", {})
        request(opener, base, "/api/konto/passwort", {"neu": password})
        key = request(opener, base, "/api/einrichtung")["schluessel"]
        request(opener, base, "/api/einrichtung", {"schluessel": key})
        status = request(opener, base, "/api/status")
        assert status["build"] == info, status
        assert status["dns"]["aktiv"] is True, status
        assert status["pause"]["aktiv"] is False, status
        # Pausing needs the private view, like in the web interface.
        view = request(opener, base, "/api/filteransicht/oeffnen", {"passwort": password})["token"]
        request(opener, base, "/api/pause", {"dauer": "15m", "umfang": "normal"}, view)
        process.terminate()
        process.wait(timeout=10)
        process = start()
        wait_ready(opener, base, process)
        status = request(opener, base, "/api/status")
        assert status["eingerichtet"] is True and status["pause"]["aktiv"] is True, status
        assert status["build"]["commit"] == args.commit, status
        print(f"Smoke-Test erfolgreich: {info['version']} / {info['commit']}")
    except Exception:
        logfile.flush()
        logfile.seek(0)
        print(logfile.read())
        raise
    finally:
        if process is not None and process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()
        logfile.close()
