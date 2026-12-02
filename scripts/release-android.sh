#!/usr/bin/env bash
# Firma e confeziona l'APK release dell'app Android.
#
#   ./scripts/release-android.sh
#   PUBLISH=1 ./scripts/release-android.sh   # carica sulla release esistente
#
# La password viene chiesta a terminale se non è in
# LESCIENZE_STORE_PASSWORD. La keystore, se manca, viene creata una volta
# sola: conservala con i backup, perché senza di essa gli aggiornamenti
# non si installano sopra la versione precedente.
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT=$(pwd)
VERSION=$(cat VERSION)
ANDROID="$ROOT/android"
KEYSTORE=${LESCIENZE_KEYSTORE:-$HOME/lescienze.jks}
ALIAS=${LESCIENZE_KEY_ALIAS:-lescienze}

# Gradle 8.11 non supporta ancora Java 25: cerca una JDK 17–23.
java_ok() {
  [ -x "$1/bin/java" ] || return 1
  v=$("$1/bin/java" -version 2>&1 | sed -n 's/.*version "\([0-9][0-9]*\).*/\1/p')
  [ -n "$v" ] && [ "$v" -ge 17 ] && [ "$v" -le 23 ]
}
if ! { [ -n "${JAVA_HOME:-}" ] && java_ok "$JAVA_HOME"; }; then
  for c in "${LESCIENZE_JAVA_HOME:-}" /usr/lib/jvm/java-21-openjdk-amd64 /usr/lib/jvm/java-21-openjdk /usr/lib/jvm/java-17-openjdk-amd64; do
    if [ -n "$c" ] && java_ok "$c"; then
      export JAVA_HOME="$c"
      export PATH="$JAVA_HOME/bin:$PATH"
      break
    fi
  done
fi
if ! { [ -n "${JAVA_HOME:-}" ] && java_ok "$JAVA_HOME"; }; then
  echo "serve una JDK 17–23 (imposta JAVA_HOME o LESCIENZE_JAVA_HOME)" >&2
  exit 1
fi

if [ ! -d "$ANDROID/node_modules" ]; then
  echo "esegui prima: cd android && npm install" >&2
  exit 1
fi

SDK=${ANDROID_HOME:-${ANDROID_SDK_ROOT:-$HOME/Android/Sdk}}
export ANDROID_HOME="$SDK"
export ANDROID_SDK_ROOT="$SDK"

if [ -z "${LESCIENZE_STORE_PASSWORD:-}" ]; then
  printf 'Password keystore: '
  read -rs LESCIENZE_STORE_PASSWORD
  echo
fi
if [ -z "${LESCIENZE_KEY_PASSWORD:-}" ]; then
  LESCIENZE_KEY_PASSWORD=$LESCIENZE_STORE_PASSWORD
fi
# Gradle legge le credenziali da System.getenv: devono essere esportate.
export LESCIENZE_STORE_PASSWORD LESCIENZE_KEY_PASSWORD

if [ ! -f "$KEYSTORE" ]; then
  echo "== creo la keystore $KEYSTORE"
  keytool -genkeypair -v -keystore "$KEYSTORE" -alias "$ALIAS" \
    -keyalg RSA -keysize 4096 -validity 10000 \
    -storepass "$LESCIENZE_STORE_PASSWORD" -keypass "$LESCIENZE_KEY_PASSWORD" \
    -dname "CN=Le Scienze, OU=Famiglia, O=Le Scienze Archive, C=IT"
  chmod 600 "$KEYSTORE"
fi

export LESCIENZE_KEYSTORE="$KEYSTORE"
export LESCIENZE_KEY_ALIAS="$ALIAS"

echo "== asset e sincronizzazione"
cd "$ANDROID"
./scripts/assemble-web.sh
./node_modules/.bin/cap sync android >/dev/null

echo "== build release"
cd "$ANDROID/android"
./gradlew assembleRelease --no-daemon

APK=app/build/outputs/apk/release/app-release.apk
if [ ! -f "$APK" ]; then
  echo "APK release non trovata in $APK" >&2
  exit 1
fi

SDK=${ANDROID_HOME:-$HOME/Android/Sdk}
APKSIGNER=$(ls -d "$SDK"/build-tools/*/apksigner 2>/dev/null | sort -V | tail -1 || true)
if [ -n "$APKSIGNER" ]; then
  echo "== verifica firma"
  "$APKSIGNER" verify --print-certs "$APK"
else
  echo "avviso: apksigner non trovato, salto la verifica" >&2
fi

mkdir -p "$ROOT/dist"
OUT="$ROOT/dist/lescienze-$VERSION-android.apk"
cp "$APK" "$OUT"
echo "APK firmato: $OUT"

# Rigenera i checksum insieme agli archivi desktop già presenti.
shopt -s nullglob
FILES=("$ROOT"/dist/*.tar.gz "$ROOT"/dist/*.zip "$ROOT"/dist/*.apk)
if [ ${#FILES[@]} -eq 0 ]; then
  echo "nessun artefatto in dist/: esegui prima 'make dist'" >&2
  exit 1
fi
(cd "$ROOT/dist" && sha256sum "${FILES[@]##*/}" > SHA256SUMS)
(cd "$ROOT/dist" && sha256sum -c SHA256SUMS | tail -3)

if [ "${PUBLISH:-0}" = "1" ]; then
  command -v gh >/dev/null || { echo "serve GitHub CLI (gh)" >&2; exit 1; }
  gh release upload "v$VERSION" "$OUT" "$ROOT/dist/SHA256SUMS" --clobber
  echo "APK e checksum caricati sulla release v$VERSION"
fi
