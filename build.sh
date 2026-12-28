#!/bin/sh
# Baut sieben Plattformen; Versionsquelle ist VERSION, Herkunft wird eingebettet.
set -eu
cd "$(dirname "$0")"
VERSION=$(tr -d '\r\n' < VERSION)
BUILD_COMMIT=${BUILD_COMMIT:-$(git rev-parse HEAD 2>/dev/null || printf unbekannt)}
BUILD_TIME=${BUILD_TIME:-$(git show -s --format=%cI HEAD 2>/dev/null || printf unbekannt)}
if [ -z "${BUILD_STATE:-}" ]; then
  BUILD_STATE=unbekannt
  if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    BUILD_STATE=sauber
    [ -z "$(git status --porcelain)" ] || BUILD_STATE=geaendert
  fi
fi
export VERSION BUILD_COMMIT BUILD_TIME BUILD_STATE
# Fester Ausgabeordner direkt unter diesem Skript.
rm -rf ./dist
mkdir -p dist
baue() {
  ext=""; [ "$1" != windows ] || ext=".exe"
  mkdir -p "dist/$3"
  CGO_ENABLED=0 GOOS=$1 GOARCH=$2 GOARM=${4:-} go build -trimpath \
    -ldflags="-s -w -X main.buildCommit=$BUILD_COMMIT -X main.buildTime=$BUILD_TIME -X main.buildState=$BUILD_STATE" \
    -o "dist/$3/sainfra$ext" .
  echo "  dist/$3/sainfra$ext"
  if [ "$1" = windows ]; then
    # Riegel im Infobereich: eigenes Fensterprogramm ohne Konsole (docs/infobereich.md).
    CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go build -trimpath -ldflags="-s -w -H=windowsgui" \
      -o "dist/$3/Riegel.exe" ./infobereich
    cp infobereich/riegel.ico "dist/$3/riegel.ico"
    echo "  dist/$3/Riegel.exe"
  fi
}
echo "Baue Riegel $VERSION ($BUILD_COMMIT, $BUILD_STATE) …"
baue windows amd64 windows-x64
baue windows arm64 windows-arm64
baue darwin arm64 macos-apple-silicon
baue darwin amd64 macos-intel
baue linux amd64 linux-x64
baue linux arm64 linux-arm64-raspberry-pi
baue linux arm linux-armv7-raspberry-pi-32bit 7
