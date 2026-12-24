#!/bin/sh
# Builds the Windows ARM64 programs into dist/. Needs only Go 1.26 or newer.
set -eu
cd "$(dirname "$0")"
V=${1:-0.3.1}
export CGO_ENABLED=0 GOOS=windows GOARCH=${GOARCH:-arm64}
mkdir -p dist
go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$V" -o dist/scx3200.exe ./cmd/scx3200
go build -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui -X main.version=$V" -o dist/SCX-3200.exe ./cmd/scx3200
