"""Erstellt Download-Pakete mit Herkunft und SHA-256-Pruefsummen."""
import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import tarfile
import zipfile

root = Path("dist")
output = root / "pakete"
output.mkdir(exist_ok=True)
info = json.loads(subprocess.check_output([str((root / "linux-x64" / "sainfra").resolve()),
                                         "version", "--json"], text=True))
assert info["arbeitsbaum"] == "sauber", info
assert len(info["commit"]) == 40, info
metadata = {**info, "quelle": "https://github.com/FlorianBottermann-Noga/Riegel/commit/" + info["commit"]}
# Klare Namen: Riegel-<Version>-Windows.zip und Riegel-<Version>-Linux.tar.gz kommen ins Release,
# die übrigen Plattformen und die Browser-Erweiterung nur in den Lauf von Riegel CI. Den Commit
# nennen BUILD-INFO.json und `sainfra version` in jedem Paket.
namen = {
    "windows-x64": "Windows",
    "linux-x64": "Linux",
    "windows-arm64": "Windows-ARM",
    "linux-arm64-raspberry-pi": "Raspberry-Pi",
    "linux-armv7-raspberry-pi-32bit": "Raspberry-Pi-32-Bit",
    "macos-apple-silicon": "macOS-Apple-Silicon",
    "macos-intel": "macOS-Intel",
}
for platform in sorted(root.iterdir()):
    if not platform.is_dir() or platform == output:
        continue
    (platform / "BUILD-INFO.json").write_text(json.dumps(metadata, indent=2) + "\n", encoding="utf-8")
    shutil.copyfile("README.md", platform / "README.md")
    shutil.copyfile("LICENSE", platform / "LICENSE")
    shutil.copytree("docs", platform / "docs", dirs_exist_ok=True)
    shutil.copytree("lizenzen", platform / "lizenzen", dirs_exist_ok=True)
    if platform.name.startswith("windows-"):
        # Installieren, aktualisieren, entfernen (siehe docs/installation.md)
        shutil.copyfile("windows/riegel-installieren.ps1", platform / "riegel-installieren.ps1")
        shutil.copyfile("windows/Riegel installieren.cmd", platform / "Riegel installieren.cmd")
    if platform.name.startswith("linux-"):
        shutil.copyfile("linux/riegel-installieren.sh", platform / "riegel-installieren.sh")
        (platform / "riegel-installieren.sh").chmod(0o755)
        shutil.copyfile("web/icon.svg", platform / "riegel.svg")
    name = f"Riegel-{info['version']}-{namen[platform.name]}"
    if platform.name.startswith("windows-"):
        with zipfile.ZipFile(output / (name + ".zip"), "w", zipfile.ZIP_DEFLATED) as archive:
            for file in sorted(platform.rglob("*")):
                if file.is_file():
                    archive.write(file, file.relative_to(platform))
    else:
        with tarfile.open(output / (name + ".tar.gz"), "w:gz") as archive:
            for file in sorted(platform.iterdir()):
                archive.add(file, arcname=file.name)
(output / "BUILD-INFO.json").write_text(json.dumps(metadata, indent=2) + "\n", encoding="utf-8")
with zipfile.ZipFile(output / f"Riegel-{info['version']}-Browser-Erweiterung.zip", "w", zipfile.ZIP_DEFLATED) as archive:
    for file in sorted(Path("browser").iterdir()):
        archive.write(file, "browser/" + file.name)
    archive.write("docs/browser.md", "ANLEITUNG.md")
    archive.write(output / "BUILD-INFO.json", "BUILD-INFO.json")
checksums = []
for file in sorted(output.iterdir()):
    if file.is_file() and file.name != "SHA256SUMS":
        digest = hashlib.sha256(file.read_bytes()).hexdigest()
        checksums.append(f"{digest}  {file.name}")
(output / "SHA256SUMS").write_text("\n".join(checksums) + "\n", encoding="utf-8")
print("\n".join(checksums))
