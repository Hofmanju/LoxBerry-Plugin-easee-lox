#!/bin/bash
# Baut das Plugin-ZIP fuer LoxBerry: Go-Programm vorkompiliert fuer
# arm64 (Pi 4/5 mit 64-Bit-System), armhf (32-Bit-Raspberry-Pi-OS) und amd64.
# Aufruf: ./build.sh            -> dist/easeelox-<version>.zip
set -euo pipefail
cd "$(dirname "$0")"
VERSION="$(sed -n 's/^VERSION=//p' plugin.cfg | head -1)"
OUT=dist
STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT

echo "Easee-Lox $VERSION"
(cd daemon && go test ./...)

mkdir -p "$STAGE/easeelox/bin"
build() { # $1=GOARCH $2=Name $3=GOARM
  echo "  baue $2"
  (cd daemon && CGO_ENABLED=0 GOOS=linux GOARCH="$1" GOARM="${3:-}" \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" \
    -o "$STAGE/easeelox/bin/easeelox-$2" ./cmd/easeelox)
}
build arm64 arm64
build arm armhf 6
build amd64 amd64

cp -r plugin.cfg postroot.sh preupgrade.sh LICENSE THIRD-PARTY-NOTICES.md README.md \
  config icons templates uninstall sudoers webfrontend "$STAGE/easeelox/"
sed -i "s/const UI_BUILD = 'dev'/const UI_BUILD = '$VERSION'/" "$STAGE/easeelox/webfrontend/htmlauth/index.cgi"
grep -q "UI_BUILD = '$VERSION'" "$STAGE/easeelox/webfrontend/htmlauth/index.cgi"
mkdir -p "$OUT"
rm -f "$OUT/easeelox-$VERSION.zip"
(cd "$STAGE" && zip -qr9 - easeelox) > "$OUT/easeelox-$VERSION.zip"
ls -l "$OUT/easeelox-$VERSION.zip"
