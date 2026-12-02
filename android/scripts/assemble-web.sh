#!/usr/bin/env bash
# Assembla www/ per Capacitor: riusa la UI web e aggiunge il livello nativo.
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT=$(pwd)
WEB="$ROOT/../web"
OUT="$ROOT/www"

rm -rf "$OUT"
mkdir -p "$OUT"

# UI condivisa con il server Go (inclusi PDF.js e le icone).
cp -r "$WEB"/. "$OUT"/
# embed.go appartiene al pacchetto Go, non agli asset dell'app.
rm -f "$OUT/embed.go"

# Livello nativo.
cp "$ROOT/app/native-api.js" "$OUT/native-api.js"
cp "$ROOT/app/native-boot.js" "$OUT/native-boot.js"
cp "$ROOT/app/native.css" "$OUT/native.css"

# Copertine: 8,4 MB, incluse nell'APK per la lettura completamente offline.
# COVERS_DIR permette di indicare una cartella diversa (es. in CI o su un
# checkout separato); il repository non le contiene.
COVERS="${COVERS_DIR:-$ROOT/../../clone/web/covers}"
if [ -d "$COVERS" ]; then
  cp -r "$COVERS" "$OUT/covers"
else
  echo "avviso: copertine non trovate in $COVERS" >&2
fi

# Inserisce il boot nativo prima di app.js e abilita le safe area iOS/Android.
python3 - "$OUT/index.html" <<'PY'
import sys
p = sys.argv[1]
s = open(p, encoding='utf-8').read()
s = s.replace('<meta name="viewport" content="width=device-width, initial-scale=1">',
              '<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">')
s = s.replace('<link rel="stylesheet" href="/style.css">',
              '<link rel="stylesheet" href="/style.css">\n<link rel="stylesheet" href="/native.css">')
s = s.replace('<script src="/app.js"></script>',
              '<script src="/native-api.js"></script>\n<script src="/native-boot.js"></script>\n<script src="/app.js"></script>')
open(p, 'w', encoding='utf-8').write(s)
PY

echo "www pronto: $(du -sh "$OUT" | cut -f1)"
