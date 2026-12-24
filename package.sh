#!/bin/sh
# Builds the program and packs download/SCX3200-ARM64.zip. Needs Go and zip.
set -eu
cd "$(dirname "$0")"
./build.sh
T=$(mktemp -d)
R=$T/SCX3200-ARM64
mkdir -p "$R" download
cp dist/scx3200.exe README.md LEIAME.md LICENSE "$R/"
cp -r launchers/English launchers/Portugues "$R/"
(cd "$R" && sha256sum scx3200.exe > SHA256SUMS.txt)
(cd "$T" && zip -qrX SCX3200-ARM64.zip SCX3200-ARM64)
mv "$T/SCX3200-ARM64.zip" download/SCX3200-ARM64.zip
sha256sum download/SCX3200-ARM64.zip
