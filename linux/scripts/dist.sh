#!/usr/bin/env bash
# Build self-contained Linux release tarballs with prebuilt binaries.
#
#   ./linux/scripts/dist.sh [version]
#
# Produces dist/localcomm-<version>-linux-<arch>.tar.gz for amd64 and arm64.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
VERSION="${1:-0.2.1}"
DIST="$ROOT/dist"
mkdir -p "$DIST"

for ARCH in amd64 arm64; do
    NAME="localcomm-$VERSION-linux-$ARCH"
    OUT="$DIST/$NAME"
    rm -rf "$OUT"
    mkdir -p "$OUT/bin" "$OUT/contrib"

    echo "==> build $ARCH"
    (
        cd "$ROOT/linux"
        CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" \
            go build -trimpath -ldflags "-s -w" -o "$OUT/bin/localcommd" ./cmd/localcommd
        CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" \
            go build -trimpath -ldflags "-s -w" -o "$OUT/bin/localcomm-tray" ./cmd/localcomm-tray
    )

    cp "$ROOT/linux/contrib/localcomm.service" "$OUT/contrib/"
    cp "$ROOT/linux/contrib/localcomm-tray.service" "$OUT/contrib/"
    cp "$ROOT/linux/contrib/localcomm.desktop" "$OUT/contrib/"
    cp "$ROOT/linux/scripts/install-prebuilt.sh" "$OUT/install.sh"
    cp "$ROOT/linux/scripts/common.sh" "$OUT/common.sh"
    cp "$ROOT/linux/scripts/uninstall.sh" "$OUT/uninstall.sh"
    cp "$ROOT/README.md" "$OUT/README.md"
    cp "$ROOT/LICENSE" "$OUT/LICENSE"
    chmod +x "$OUT/install.sh" "$OUT/uninstall.sh"

    tar -C "$DIST" -czf "$DIST/$NAME.tar.gz" "$NAME"
    (cd "$DIST" && sha256sum "$NAME.tar.gz" > "$NAME.tar.gz.sha256")
    echo "    $DIST/$NAME.tar.gz"
done

echo
echo "Fatto. Su un altro PC:"
echo "  tar xzf localcomm-$VERSION-linux-amd64.tar.gz"
echo "  cd localcomm-$VERSION-linux-amd64 && ./install.sh"
