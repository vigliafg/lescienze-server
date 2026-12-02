#!/usr/bin/env bash
# Installa lescienze su Raspberry Pi (o qualsiasi Linux con systemd).
#
#   sudo ./deploy/install-pi.sh --db /percorso/library.db \
#        --iso /media/usb/LESCIENZE_COMPLETO.iso \
#        --user famiglia
#
# La password viene chiesta a terminale e salvata in /etc/lescienze.env
# (0600 root), così non compare nella lista dei processi.
set -euo pipefail

PREFIX=/opt/lescienze
ENV_FILE=/etc/lescienze.env
UNIT=/etc/systemd/system/lescienze.service
SERVICE_USER=lescienze
HERE=$(cd "$(dirname "$0")" && pwd)

DB=""
ISO=""
PDF_DIR=""
HOST=0.0.0.0
PORT=8765
AUTH_USER=""
AUTH_PASS=""
BINARY=""
COVERS=""

usage() {
  cat <<EOF
Uso: sudo $0 --db PERCORSO [opzioni]

  --db PERCORSO       database library.db (obbligatorio)
  --iso PERCORSO      immagine ISO con i PDF
  --pdf-dir PERCORSO  cartella con i PDF, alternativa all'ISO
  --covers PERCORSO   cartella delle copertine (default: dedotta)
  --host INDIRIZZO    default 0.0.0.0 (LAN); usa 127.0.0.1 dietro proxy
  --port PORTA         default 8765
  --user NOME         utente Basic Auth; se --host non è locale è obbligatorio
  --pass PASSWORD     password; se manca viene chiesta a terminale
  --binary PERCORSO   eseguibile da installare (default: ./lescienze)
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --db) DB=${2:-}; shift 2 ;;
    --iso) ISO=${2:-}; shift 2 ;;
    --pdf-dir) PDF_DIR=${2:-}; shift 2 ;;
    --covers) COVERS=${2:-}; shift 2 ;;
    --host) HOST=${2:-}; shift 2 ;;
    --port) PORT=${2:-}; shift 2 ;;
    --user) AUTH_USER=${2:-}; shift 2 ;;
    --pass) AUTH_PASS=${2:-}; shift 2 ;;
    --binary) BINARY=${2:-}; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "argomento sconosciuto: $1" >&2; usage; exit 2 ;;
  esac
done

if [ "$(id -u)" -ne 0 ]; then
  echo "serve root: usa sudo $0 ..." >&2
  exit 1
fi

case "$(uname -m)" in
  aarch64|arm64|x86_64|amd64) ;;
  *) echo "architettura non supportata: $(uname -m)" >&2; exit 1 ;;
esac

if [ -z "$DB" ]; then
  echo "manca --db" >&2
  usage
  exit 1
fi
[ -f "$DB" ] || { echo "database non trovato: $DB" >&2; exit 1; }
[ -n "$ISO" ] && [ ! -f "$ISO" ] && { echo "ISO non trovata: $ISO" >&2; exit 1; }
[ -n "$PDF_DIR" ] && [ ! -d "$PDF_DIR" ] && { echo "cartella PDF non trovata: $PDF_DIR" >&2; exit 1; }

if [ -z "$BINARY" ]; then
  if [ -x "$HERE/lescienze" ]; then
    BINARY="$HERE/lescienze"
  elif [ -x "$HERE/../bin/lescienze" ]; then
    BINARY="$HERE/../bin/lescienze"
  else
    echo "eseguibile non trovato: passa --binary" >&2
    exit 1
  fi
fi
[ -x "$BINARY" ] || { echo "eseguibile non eseguibile: $BINARY" >&2; exit 1; }

LOCAL_HOST=0
case "$HOST" in 127.0.0.1|localhost|::1) LOCAL_HOST=1 ;; esac
if [ "$LOCAL_HOST" -eq 0 ] && [ -z "$AUTH_USER" ]; then
  echo "con --host $HOST serve --user (e password): l'archivio sarebbe aperto a tutti" >&2
  exit 1
fi
if [ -n "$AUTH_USER" ] && [ -z "$AUTH_PASS" ]; then
  printf 'Password per %s: ' "$AUTH_USER"
  stty -echo 2>/dev/null || true
  read -r AUTH_PASS
  stty echo 2>/dev/null || true
  echo
  [ -n "$AUTH_PASS" ] || { echo "password vuota" >&2; exit 1; }
fi

echo "== utente e cartelle"
if ! getent group "$SERVICE_USER" >/dev/null 2>&1; then
  groupadd --system "$SERVICE_USER"
fi
if ! id "$SERVICE_USER" >/dev/null 2>&1; then
  useradd --system --gid "$SERVICE_USER" --home "$PREFIX" --shell /usr/sbin/nologin "$SERVICE_USER"
fi
install -d -m 0755 "$PREFIX"
install -d -o root -g "$SERVICE_USER" -m 0750 "$PREFIX/data"

echo "== binario"
install -o root -g root -m 0755 "$BINARY" "$PREFIX/lescienze"
install -o root -g root -m 0644 "$HERE/systemd/lescienze.service" "$UNIT"
if [ -f "$HERE/../packaging/server/LEGGIMI-SERVER.txt" ]; then
  install -o root -g root -m 0644 "$HERE/../packaging/server/LEGGIMI-SERVER.txt" "$PREFIX/LEGGIMI-SERVER.txt"
fi

echo "== database"
# Il database è aperto in sola lettura: lo copio se è su un percorso
# diverso, così il servizio non dipende da un mount temporaneo.
if [ "$(readlink -f "$DB")" != "$(readlink -f "$PREFIX/data/library.db" 2>/dev/null || echo)" ]; then
  install -o root -g "$SERVICE_USER" -m 0640 "$DB" "$PREFIX/data/library.db"
else
  echo "già in posizione"
fi

{
  echo "# Generato da install-pi.sh — non modificare a mano senza motivo."
  echo "LESCIENZE_DB=$PREFIX/data/library.db"
  [ -n "$ISO" ] && echo "LESCIENZE_ISO=$ISO"
  [ -n "$PDF_DIR" ] && echo "LESCIENZE_PDF_DIR=$PDF_DIR"
  [ -n "$COVERS" ] && echo "LESCIENZE_COVERS=$COVERS"
  echo "LESCIENZE_HOST=$HOST"
  echo "LESCIENZE_PORT=$PORT"
  [ -n "$AUTH_USER" ] && echo "LESCIENZE_USER=$AUTH_USER"
  [ -n "$AUTH_PASS" ] && echo "LESCIENZE_PASS=$AUTH_PASS"
} > "$ENV_FILE"
chown root:root "$ENV_FILE"
chmod 0600 "$ENV_FILE"

echo "== servizio"
systemctl daemon-reload
systemctl enable --now lescienze.service

sleep 2
if curl -fsS "http://127.0.0.1:$PORT/api/health" >/dev/null 2>&1; then
  echo "OK: servizio attivo su http://127.0.0.1:$PORT"
else
  echo "il servizio non risponde; controlla: journalctl -u lescienze -n 50" >&2
  exit 1
fi

cat <<EOF

Fatto.
  URL LAN          http://$(hostname -I 2>/dev/null | awk '{print $1}'):$PORT
  Configurazione   $ENV_FILE (0600 root)
  Log              journalctl -u lescienze -f

Per installare la PWA su iPhone/iPad o su Android serve HTTPS: vedi
$HERE/https/Caddyfile e docs/raspberry-pi.md.
EOF
