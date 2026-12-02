#!/usr/bin/env bash
# Build the distributable archives for every supported platform.
#
#   ./packaging/build-dist.sh            # uses VERSION from ./VERSION
#   VERSION=0.2.0 ./packaging/build-dist.sh
#
# Requires the binaries produced by `make cross`. Output goes to dist/ and
# contains one archive per platform plus SHA256SUMS.
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT=$(pwd)
VERSION=${VERSION:-$(cat VERSION)}
DIST="$ROOT/dist"
BIN="$ROOT/bin"

DESKTOP_TARGETS="linux/amd64 linux/arm64 windows/amd64 darwin/amd64 darwin/arm64"
SERVER_TARGETS="linux/amd64 linux/arm64"

rm -rf "$DIST"
mkdir -p "$DIST"

stage() {
  local os=$1 arch=$2 kind=$3
  local dir
  dir=$(mktemp -d)
  local exe="lescienze"
  local src="$BIN/lescienze-$os-$arch"
  if [ "$os" = windows ]; then
    exe="lescienze.exe"
    src="$src.exe"
  fi

  cp "$src" "$dir/$exe"

  if [ "$kind" = desktop ]; then
    cp "$ROOT/packaging/LEGGIMI.txt" "$dir/LEGGIMI.txt"
    case "$os" in
      linux)
        cp "$ROOT/packaging/linux/avvia-lescienze.sh" "$dir/avvia-lescienze.sh"
        chmod 0755 "$dir/avvia-lescienze.sh"
        ;;
      darwin)
        cp "$ROOT/packaging/darwin/avvia-lescienze.command" "$dir/avvia-lescienze.command"
        chmod 0755 "$dir/avvia-lescienze.command"
        ;;
      windows)
        cp "$ROOT/packaging/windows/avvia-lescienze.bat" "$dir/avvia-lescienze.bat"
        ;;
    esac
  else
    cp "$ROOT/packaging/server/LEGGIMI-SERVER.txt" "$dir/LEGGIMI-SERVER.txt"
    cp "$ROOT/packaging/server/lescienze.env.example" "$dir/lescienze.env.example"
    install -m 0755 "$ROOT/deploy/install-pi.sh" "$dir/install-pi.sh"
    mkdir -p "$dir/systemd" "$dir/https" "$dir/scripts" "$dir/docs"
    cp "$ROOT/deploy/systemd/lescienze.service" "$dir/systemd/"
    cp "$ROOT/deploy/https/Caddyfile" "$dir/https/"
    install -m 0755 "$ROOT/scripts/bench.sh" "$dir/scripts/"
    install -m 0755 "$ROOT/scripts/acceptance.py" "$dir/scripts/"
    cp "$ROOT"/docs/*.md "$dir/docs/"
    cp "$ROOT/README.md" "$ROOT/LICENSE" "$dir/"
  fi

  echo "$dir"
}

for t in $DESKTOP_TARGETS; do
  os=${t%/*}; arch=${t#*/}
  src="$BIN/lescienze-$os-$arch"
  [ "$os" = windows ] && src="$src.exe"
  if [ ! -f "$src" ]; then
    echo "manca $src: esegui prima 'make cross'" >&2
    exit 1
  fi
  dir=$(stage "$os" "$arch" desktop)
  base="lescienze-$VERSION-$os-$arch"
  if [ "$os" = windows ]; then
    (cd "$dir" && zip -q -r "$DIST/$base.zip" .)
  else
    tar -C "$dir" -czf "$DIST/$base.tar.gz" .
  fi
  rm -rf "$dir"
  echo "creato $base"
done

for t in $SERVER_TARGETS; do
  os=${t%/*}; arch=${t#*/}
  dir=$(stage "$os" "$arch" server)
  base="lescienze-server-$VERSION-$os-$arch"
  tar -C "$dir" -czf "$DIST/$base.tar.gz" .
  rm -rf "$dir"
  echo "creato $base"
done

(cd "$DIST" && sha256sum ./*.tar.gz ./*.zip > SHA256SUMS)
echo
echo "Archivi in $DIST:"
ls -lh "$DIST"
