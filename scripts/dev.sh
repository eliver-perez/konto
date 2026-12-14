#!/usr/bin/env bash
#
# Arranca Konto en modo desarrollo, con recarga automática del frontend:
#
#   1. arranca la base local (scripts/dev-db.sh start) y aplica las migraciones que falten;
#   2. compila y arranca la API (http://127.0.0.1:8720) y el worker (cola de correo);
#   3. arranca Vite (http://localhost:5173), que recarga el frontend al guardar y pasa las
#      llamadas /api a la API.
#
# Abre http://localhost:5173. Con Ctrl+C se detienen la API, el worker y Vite; la base local
# sigue corriendo (se detiene con scripts/dev-db.sh stop).
#
# Los cambios en el código de Go no se recargan solos: hay que detener y volver a correr este
# script. Los correos no se envían: se escriben en .local/mail/.

set -euo pipefail

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_DIR"

DEV_BINARY="$REPO_DIR/.local/bin/konto-dev"
CONFIG_ENV_FILE="$REPO_DIR/.local/config.env"
VITE_URL="http://localhost:5173"

# Escribe un mensaje de error y termina.
fail() {
    echo "ERROR: $*" >&2
    exit 1
}

command -v go >/dev/null 2>&1 || fail "No se encontró Go. Instálalo desde https://go.dev/dl/"
command -v npm >/dev/null 2>&1 || fail "No se encontró npm. Instala Node.js LTS (brew install node)."

# --- Base local y binario ------------------------------------------------------------------

scripts/dev-db.sh start

echo "Compilando la API ..."
mkdir -p "$(dirname "$DEV_BINARY")"
go build -o "$DEV_BINARY" ./cmd/konto
"$DEV_BINARY" migrate

if [[ ! -d web/node_modules || web/package-lock.json -nt web/node_modules/.package-lock.json ]]; then
    echo "Instalando las dependencias del frontend ..."
    (cd web && npm ci)
fi

# --- Procesos ------------------------------------------------------------------------------

# La dirección de la API sale de la configuración local; Vite la usa como destino de /api.
LISTEN="$(sed -n 's/^KONTO_LISTEN=//p' "$CONFIG_ENV_FILE" | head -n 1)"
LISTEN="${LISTEN:-127.0.0.1:8720}"
export KONTO_DEV_API_URL="http://$LISTEN"

# Los enlaces de los correos (invitaciones, restablecimientos) deben abrir el frontend de Vite.
export KONTO_PUBLIC_URL="$VITE_URL"

API_PID=""
WORKER_PID=""

# Detiene la API y el worker al salir, pase lo que pase.
cleanup() {
    trap - EXIT INT TERM
    [[ -n "$API_PID" ]] && kill "$API_PID" 2>/dev/null || true
    [[ -n "$WORKER_PID" ]] && kill "$WORKER_PID" 2>/dev/null || true
    wait 2>/dev/null || true
}
trap cleanup EXIT INT TERM

"$DEV_BINARY" api &
API_PID=$!
"$DEV_BINARY" worker &
WORKER_PID=$!

# Espera a que la API responda (hasta 15 segundos). Si el proceso murió, no tiene caso seguir.
for _ in $(seq 1 75); do
    if curl --silent --fail --output /dev/null "$KONTO_DEV_API_URL/api/v1/health"; then
        break
    fi
    kill -0 "$API_PID" 2>/dev/null || fail "La API no arrancó. Revisa el mensaje de arriba."
    sleep 0.2
done

echo
echo "Konto en desarrollo: $VITE_URL (API en $KONTO_DEV_API_URL). Ctrl+C para detener."
echo

(cd web && npm run dev)
