#!/usr/bin/env bash
# Builds troy for every supported system into dist/, one archive per target, with checksums.
# Needs only Go: there is no cgo, so every target builds on any machine.
#
#   Scripts/dist.sh                 all targets
#   Scripts/dist.sh linux/arm64     one or more chosen targets
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

VERSION="$(tr -d '[:space:]' < VERSION)"
TARGETS=("$@")
if [ ${#TARGETS[@]} -eq 0 ]; then
    TARGETS=(darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64)
fi

rm -rf dist
mkdir -p dist

for target in "${TARGETS[@]}"; do
    os="${target%/*}"
    arch="${target#*/}"
    name="troy-$VERSION-$os-$arch"
    stage="dist/$name"
    binary="troy"
    [ "$os" = "windows" ] && binary="troy.exe"

    echo "==> $target"
    mkdir -p "$stage"
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags "-s -w" -o "$stage/$binary" ./cmd/troy
    cp LICENSE README.md README.ko.md "$stage/"

    if [ "$os" = "windows" ]; then
        cp Scripts/install.ps1 "$stage/"
        (cd dist && zip -q -r "$name.zip" "$name")
    else
        cp Scripts/install.sh "$stage/"
        # The icon of the launcher install.sh makes on macOS.
        [ "$os" = "darwin" ] && cp Resources/Troy.icns "$stage/"
        tar -C dist -czf "dist/$name.tar.gz" "$name"
    fi
    rm -rf "$stage"
done

(cd dist && sha256sum * > SHA256SUMS)
ls -l dist
