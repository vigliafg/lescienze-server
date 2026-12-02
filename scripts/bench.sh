#!/usr/bin/env bash
# Misura ricerca full-text e streaming PDF su un server lescienze già avviato.
#
#   ./scripts/bench.sh                       # http://127.0.0.1:8765
#   ./scripts/bench.sh https://lescienze.local
#   AUTH=famiglia:segreta ./scripts/bench.sh http://192.168.1.10:8765
#
# Stampa mediana/min/max del tempo di risposta HTTP e il tempo misurato dal
# server (took_ms). Utile per confrontare un Raspberry Pi con il riferimento.
set -euo pipefail

BASE=${1:-http://127.0.0.1:8765}
REPS=${REPS:-7}
CURL=(curl -sS --max-time 30)
[ -n "${AUTH:-}" ] && CURL+=(-u "$AUTH")

command -v python3 >/dev/null || { echo "serve python3" >&2; exit 1; }

stats() {
  python3 - "$@" <<'PY'
import statistics, sys
v = sorted(float(x) for x in sys.argv[1:])
print(f"mediana {statistics.median(v)*1000:7.1f} ms   min {v[0]*1000:7.1f}   max {v[-1]*1000:7.1f}")
PY
}

echo "server: $BASE"
echo

echo "== ricerca (misura HTTP sul client)"
i=0
for q in perche energia cancro relativita "intelligenza artificiale"; do
  i=$((i+1))
  times=()
  took=""
  for _ in $(seq "$REPS"); do
    t=$("${CURL[@]}" -o /tmp/lescienze-bench.json -w '%{time_total}' \
        -G "$BASE/api/search" --data-urlencode "q=$q" --data "per=20")
    times+=("$t")
    [ -z "$took" ] && took=$(python3 -c 'import json;print(json.load(open("/tmp/lescienze-bench.json")).get("took_ms",""))' 2>/dev/null || true)
  done
  printf '%-26s %s' "$q" "$(stats "${times[@]}")"
  [ -n "$took" ] && printf '   server %s ms' "$took"
  printf '\n'
done
rm -f /tmp/lescienze-bench.json

echo
echo "== PDF (Range e lettura completa)"
pdf_size=$("${CURL[@]}" -o /dev/null -w '%{size_download}' -H 'Range: bytes=0-65535' "$BASE/pdf/1")
t=$("${CURL[@]}" -o /dev/null -w '%{time_total}' -H 'Range: bytes=0-65535' "$BASE/pdf/1")
printf 'prime 64 KB      %s   (%s byte)\n' "$(stats "$t")" "$pdf_size"

t=$("${CURL[@]}" -o /dev/null -w '%{time_total}' -H 'Range: bytes=1000000-1128639' "$BASE/pdf/1")
printf '128 KB al centro %s\n' "$(stats "$t")"

t=$("${CURL[@]}" -o /dev/null -w '%{time_total}' "$BASE/pdf/1")
size=$("${CURL[@]}" -o /dev/null -w '%{size_download}' "$BASE/pdf/1")
printf 'PDF completo     %s   (%s byte)\n' "$(stats "$t")" "$size"

echo
echo "== avvio a freddo e memoria"
t=$("${CURL[@]}" -o /dev/null -w '%{time_total}' "$BASE/api/health")
printf 'health           %s\n' "$t"
if systemctl is-active --quiet lescienze 2>/dev/null; then
  systemctl show lescienze -p MemoryCurrent -p CPUUsageNSec -p ActiveEnterTimestamp
fi
