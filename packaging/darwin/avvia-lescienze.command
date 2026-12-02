#!/bin/sh
# Avvia il server e apre il browser. Tutti gli argomenti sono passati a
# lescienze, quindi puoi aggiungere --iso, --host, --user, ecc.
cd "$(dirname "$0")" || exit 1
exec ./lescienze --open "$@"
