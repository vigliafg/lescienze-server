#!/usr/bin/env bash
# Prepara (e, con PUBLISH=1, pubblica) una release del codice.
#
#   ./scripts/release.sh              # test, build, archivi, checksum
#   PUBLISH=1 ./scripts/release.sh    # crea anche la release GitHub (bozza)
#
# Il pacchetto media (database, copertine, ISO) non è gestito qui: vedi
# docs/distribuzione.md.
set -euo pipefail

cd "$(dirname "$0")/.."
VERSION=$(cat VERSION)
TAG="v$VERSION"

echo "== versione $VERSION"
if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  if [ -n "$(git status --porcelain)" ]; then
    echo "attenzione: ci sono modifiche non committate" >&2
  fi
fi

echo "== vet e test"
go vet ./...
go test ./...

echo "== archivi"
make dist VERSION="$VERSION"

echo "== checksum"
(cd dist && sha256sum -c SHA256SUMS)

echo
echo "Pronto: go/dist/"
ls -lh dist

if [ "${PUBLISH:-0}" != "1" ]; then
  echo
  echo "Per pubblicare: PUBLISH=1 $0  (crea una bozza con gh)"
  exit 0
fi

command -v gh >/dev/null || { echo "serve GitHub CLI (gh)" >&2; exit 1; }
sed "s/__VERSION__/$VERSION/g" packaging/release-notes.md > /tmp/lescienze-release-notes.md
gh release create "$TAG" \
  dist/*.tar.gz dist/*.zip dist/SHA256SUMS \
  --title "Le Scienze $VERSION" \
  --notes-file /tmp/lescienze-release-notes.md \
  --draft
echo "Bozza creata per $TAG: controllala e pubblicala."
